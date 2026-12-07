//! On-disk state, in `<app data>/ota/`:
//!
//!   state.json      which update is active, previous and staged (`next`)
//!   files/<hash>    downloaded files, named by sha256 (base64url)
//!
//! An update moves through: downloaded → `next` → (next launch) `active`,
//! unconfirmed → confirmed once the page calls `ready`. A launch that never
//! confirms is treated as a crash: the following launch marks the update bad
//! and goes back to the previous confirmed update, or the bundled files.

use serde::{Deserialize, Serialize};
use std::collections::{BTreeMap, BTreeSet};
use std::fs;
use std::io::Write;
use std::path::{Path, PathBuf};

use crate::manifest::Manifest;

/// One update as installed: every path of the new frontend and where its
/// bytes come from.
#[derive(Debug, Clone, Deserialize, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Installed {
    pub id: String,
    pub created_at: String,
    pub runtime_version: String,
    /// Path → file. `None`: identical to the bundled file, served from it.
    pub files: BTreeMap<String, Option<String>>,
    #[serde(default)]
    pub csp: BTreeMap<String, Vec<String>>,
}

impl Installed {
    pub fn from_manifest(m: &Manifest, files: BTreeMap<String, Option<String>>) -> Self {
        Installed {
            id: m.id.clone(),
            created_at: m.created_at.clone(),
            runtime_version: m.runtime_version.clone(),
            files,
            csp: m.csp.clone(),
        }
    }

    fn hashes(&self) -> impl Iterator<Item = &String> {
        self.files.values().flatten()
    }
}

#[derive(Debug, Default, Clone, Deserialize, Serialize, PartialEq)]
pub struct State {
    pub active: Option<Installed>,
    pub previous: Option<Installed>,
    pub next: Option<Installed>,
    /// The page called `ready` while `active` was running.
    pub confirmed: bool,
    /// Launches of `active` so far without a `ready`.
    pub attempts: u32,
    /// Updates that failed to start; never installed again.
    #[serde(default)]
    pub bad: Vec<String>,
}

const MAX_BAD: usize = 20;

impl State {
    /// Decides what this launch runs. Called once at startup, before any
    /// page loads.
    pub fn on_launch(&mut self, runtime_version: &str, files_exist: impl Fn(&Installed) -> bool) {
        // A new binary from the store makes every earlier update obsolete.
        for slot in [&mut self.active, &mut self.previous, &mut self.next] {
            if slot.as_ref().is_some_and(|u| u.runtime_version != runtime_version) {
                *slot = None;
            }
        }
        if self.active.is_none() {
            self.confirmed = false;
            self.attempts = 0;
        }

        if let Some(next) = self.next.take() {
            if self.confirmed {
                self.previous = self.active.take();
            }
            self.active = Some(next);
            self.confirmed = false;
            self.attempts = 0;
        }

        if self.active.is_some() && !self.confirmed {
            if self.attempts >= 1 {
                // The last launch never reached `ready`.
                let failed = self.active.take().expect("checked");
                log::warn!("OTA update {} did not start; rolling back", failed.id);
                self.mark_bad(failed.id);
                self.active = self.previous.take();
                self.confirmed = self.active.is_some();
                self.attempts = 0;
            } else {
                self.attempts += 1;
            }
        }

        if let Some(active) = &self.active {
            if !files_exist(active) {
                log::warn!("OTA update {} is missing files; using the bundled app", active.id);
                self.active = None;
                self.confirmed = false;
                self.attempts = 0;
            }
        }
    }

    pub fn on_ready(&mut self) {
        if self.active.is_some() {
            self.confirmed = true;
            self.attempts = 0;
        }
    }

    pub fn mark_bad(&mut self, id: String) {
        if !self.bad.contains(&id) {
            self.bad.push(id);
        }
        if self.bad.len() > MAX_BAD {
            self.bad.drain(..self.bad.len() - MAX_BAD);
        }
    }

    /// Whether a manifest from the server should be downloaded.
    pub fn wants(&self, m: &Manifest, runtime_version: &str) -> bool {
        if m.runtime_version != runtime_version || self.bad.contains(&m.id) {
            return false;
        }
        let newest = [&self.next, &self.active]
            .into_iter()
            .flatten()
            .map(|u| (&u.id, &u.created_at))
            .max_by(|a, b| a.1.cmp(b.1));
        match newest {
            Some((id, created_at)) => id != &m.id && m.created_at.as_str() > created_at.as_str(),
            None => true,
        }
    }

    pub fn referenced_hashes(&self) -> BTreeSet<String> {
        [&self.active, &self.previous, &self.next]
            .into_iter()
            .flatten()
            .flat_map(|u| u.hashes().cloned())
            .collect()
    }
}

pub struct Store {
    pub root: PathBuf,
}

impl Store {
    pub fn new(app_data: &Path) -> Self {
        Store { root: app_data.join("ota") }
    }

    pub fn files_dir(&self) -> PathBuf {
        self.root.join("files")
    }

    pub fn file_path(&self, hash: &str) -> PathBuf {
        self.files_dir().join(hash)
    }

    pub fn load(&self) -> State {
        fs::read(self.root.join("state.json"))
            .ok()
            .and_then(|b| serde_json::from_slice(&b).ok())
            .unwrap_or_default()
    }

    /// Atomic: write a temp file, then rename over the old state.
    pub fn save(&self, state: &State) -> std::io::Result<()> {
        fs::create_dir_all(&self.root)?;
        let tmp = self.root.join("state.json.tmp");
        let mut f = fs::File::create(&tmp)?;
        f.write_all(&serde_json::to_vec(state).map_err(std::io::Error::other)?)?;
        f.sync_all()?;
        fs::rename(tmp, self.root.join("state.json"))
    }

    pub fn has_all_files(&self, u: &Installed) -> bool {
        u.hashes().all(|h| self.file_path(h).is_file())
    }

    /// Stores verified bytes under their hash (temp file, then rename).
    pub fn put_file(&self, hash: &str, data: &[u8]) -> std::io::Result<()> {
        fs::create_dir_all(self.files_dir())?;
        let tmp = self.files_dir().join(format!("{hash}.tmp"));
        fs::write(&tmp, data)?;
        fs::rename(tmp, self.file_path(hash))
    }

    /// Deletes files no installed update uses.
    pub fn cleanup(&self, state: &State) {
        let keep = state.referenced_hashes();
        let Ok(entries) = fs::read_dir(self.files_dir()) else { return };
        for e in entries.flatten() {
            let name = e.file_name().to_string_lossy().to_string();
            if !keep.contains(&name) {
                let _ = fs::remove_file(e.path());
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn upd(id: &str, at: &str) -> Installed {
        Installed {
            id: id.into(),
            created_at: at.into(),
            runtime_version: "1.0.0".into(),
            files: BTreeMap::from([("index.html".into(), Some(format!("h-{id}")))]),
            csp: BTreeMap::new(),
        }
    }
    fn manifest(id: &str, at: &str, rtv: &str) -> Manifest {
        Manifest { id: id.into(), created_at: at.into(), runtime_version: rtv.into(), files: vec![], csp: BTreeMap::new() }
    }
    const OK: fn(&Installed) -> bool = |_| true;

    #[test]
    fn staged_update_becomes_active_and_confirms() {
        let mut s = State { next: Some(upd("a", "1")), ..Default::default() };
        s.on_launch("1.0.0", OK);
        assert_eq!(s.active.as_ref().unwrap().id, "a");
        assert!(!s.confirmed);
        s.on_ready();
        s.on_launch("1.0.0", OK);
        assert_eq!(s.active.as_ref().unwrap().id, "a");
        assert!(s.confirmed);
    }

    #[test]
    fn crash_rolls_back_to_previous_and_marks_bad() {
        let mut s = State { active: Some(upd("a", "1")), confirmed: true, next: Some(upd("b", "2")), ..Default::default() };
        s.on_launch("1.0.0", OK); // runs b, no ready
        assert_eq!(s.active.as_ref().unwrap().id, "b");
        s.on_launch("1.0.0", OK); // b never confirmed
        assert_eq!(s.active.as_ref().unwrap().id, "a");
        assert!(s.confirmed);
        assert_eq!(s.bad, vec!["b".to_string()]);
        assert!(!s.wants(&manifest("b", "2", "1.0.0"), "1.0.0"));
    }

    #[test]
    fn crash_without_previous_uses_bundle() {
        let mut s = State { next: Some(upd("a", "1")), ..Default::default() };
        s.on_launch("1.0.0", OK);
        s.on_launch("1.0.0", OK);
        assert!(s.active.is_none());
        assert_eq!(s.bad, vec!["a".to_string()]);
    }

    #[test]
    fn new_binary_drops_old_updates() {
        let mut s = State { active: Some(upd("a", "1")), confirmed: true, ..Default::default() };
        s.on_launch("2.0.0", OK);
        assert!(s.active.is_none());
        assert!(!s.confirmed);
    }

    #[test]
    fn missing_files_fall_back_to_bundle() {
        let mut s = State { active: Some(upd("a", "1")), confirmed: true, ..Default::default() };
        s.on_launch("1.0.0", |_| false);
        assert!(s.active.is_none());
    }

    #[test]
    fn wants_only_newer_matching_updates() {
        let s = State { active: Some(upd("a", "2026-01-02")), confirmed: true, ..Default::default() };
        assert!(s.wants(&manifest("b", "2026-01-03", "1.0.0"), "1.0.0"));
        assert!(!s.wants(&manifest("a", "2026-01-02", "1.0.0"), "1.0.0"));
        assert!(!s.wants(&manifest("c", "2026-01-01", "1.0.0"), "1.0.0"));
        assert!(!s.wants(&manifest("d", "2026-01-05", "9.9.9"), "1.0.0"));
        assert!(State::default().wants(&manifest("x", "0", "1.0.0"), "1.0.0"));
    }

    #[test]
    fn store_roundtrip_and_cleanup() {
        let dir = tempfile::tempdir().unwrap();
        let store = Store::new(dir.path());
        store.put_file("h-a", b"x").unwrap();
        store.put_file("h-old", b"y").unwrap();
        let s = State { active: Some(upd("a", "1")), confirmed: true, ..Default::default() };
        store.save(&s).unwrap();
        assert_eq!(store.load(), s);
        assert!(store.has_all_files(s.active.as_ref().unwrap()));
        store.cleanup(&s);
        assert!(store.file_path("h-a").exists());
        assert!(!store.file_path("h-old").exists());
    }
}
