//! The background update check: ask the server, verify, download what's new,
//! and stage it for the next launch. Runs once per launch on its own thread
//! and never touches what the current launch is serving.

use std::collections::{BTreeMap, HashMap};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use tauri::utils::assets::AssetKey;
use tauri::{Assets, Runtime};

use crate::manifest::{sha256_base64url, verify_signature, Manifest};
use crate::store::{Installed, State, Store};
use crate::Config;

const MAX_MANIFEST_BYTES: u64 = 2 * 1024 * 1024;
const MAX_FILE_BYTES: u64 = 256 * 1024 * 1024;

pub struct Checker<R: Runtime> {
    pub config: Config,
    pub runtime_version: String,
    pub store: Arc<Store>,
    pub state: Arc<Mutex<State>>,
    pub embedded: Arc<dyn Assets<R>>,
}

impl<R: Runtime> Checker<R> {
    pub fn run(&self) {
        let result = match self.check() {
            Ok(Some(id)) => {
                log::info!("OTA update {id} downloaded; it applies on the next launch");
                format!("downloaded {id}")
            }
            Ok(None) => {
                log::debug!("OTA: no update");
                "no update".to_string()
            }
            Err(e) => {
                log::warn!("OTA check failed: {e}");
                format!("failed: {e}")
            }
        };
        // For support: the outcome of the last check, next to state.json.
        let stamp = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map(|d| d.as_secs())
            .unwrap_or(0);
        let _ = std::fs::create_dir_all(&self.store.root);
        let _ = std::fs::write(self.store.root.join("last-check.txt"), format!("{stamp} {result}\n"));
    }

    fn agent(&self) -> ureq::Agent {
        ureq::Agent::config_builder()
            .timeout_global(Some(Duration::from_secs(120)))
            .http_status_as_error(false)
            .build()
            .into()
    }

    fn check(&self) -> Result<Option<String>, String> {
        let current = {
            let s = self.state.lock().map_err(|e| e.to_string())?;
            s.next.as_ref().or(s.active.as_ref()).map(|u| u.id.clone())
        };
        let agent = self.agent();
        let mut req = agent
            .get(&self.config.url)
            .header("expo-platform", std::env::consts::OS)
            .header("expo-runtime-version", &self.runtime_version)
            .header("expo-channel-name", &self.config.channel)
            .header("expo-protocol-version", "1")
            .header("accept", "application/expo+json,application/json");
        if self.config.public_key.is_some() {
            req = req.header(
                "expo-expect-signature",
                format!("sig, keyid=\"{}\", alg=\"rsa-v1_5-sha256\"", self.config.key_id),
            );
        }
        if let Some(id) = &current {
            req = req.header("expo-current-update-id", id);
        }
        let mut res = req.call().map_err(|e| e.to_string())?;
        match res.status().as_u16() {
            204 => return Ok(None),
            200 => {}
            s => return Err(format!("server answered {s}")),
        }
        let signature = res
            .headers()
            .get("expo-signature")
            .and_then(|v| v.to_str().ok())
            .map(str::to_owned);
        let body = res
            .body_mut()
            .with_config()
            .limit(MAX_MANIFEST_BYTES)
            .read_to_vec()
            .map_err(|e| e.to_string())?;

        match &self.config.public_key {
            Some(pem) => verify_signature(&body, signature.as_deref(), pem, &self.config.key_id)
                .map_err(|e| e.to_string())?,
            None => log::warn!("OTA: no publicKey configured, accepting an unsigned update"),
        }
        let manifest = Manifest::parse(&body).map_err(|e| e.to_string())?;
        if !self.state.lock().map_err(|e| e.to_string())?.wants(&manifest, &self.runtime_version) {
            return Ok(None);
        }

        let files = self.fetch_files(&agent, &manifest)?;
        let installed = Installed::from_manifest(&manifest, files);
        let mut state = self.state.lock().map_err(|e| e.to_string())?;
        if !state.wants(&manifest, &self.runtime_version) {
            return Ok(None);
        }
        state.next = Some(installed);
        self.store.save(&state).map_err(|e| e.to_string())?;
        self.store.cleanup(&state);
        Ok(Some(manifest.id))
    }

    /// Downloads the files that differ from both the bundled app and the
    /// local store, verifying each one's hash.
    fn fetch_files(
        &self,
        agent: &ureq::Agent,
        manifest: &Manifest,
    ) -> Result<BTreeMap<String, Option<String>>, String> {
        let mut out = BTreeMap::new();
        let mut downloaded: HashMap<&str, ()> = HashMap::new();
        for f in &manifest.files {
            let bundled = self.embedded.get(&AssetKey::from(f.path.as_str()));
            if bundled.as_deref().map(sha256_base64url).as_deref() == Some(f.hash.as_str()) {
                out.insert(f.path.clone(), None);
                continue;
            }
            if !self.store.file_path(&f.hash).is_file() && !downloaded.contains_key(f.hash.as_str()) {
                if f.size > MAX_FILE_BYTES {
                    return Err(format!("{} is too large", f.path));
                }
                let mut res = agent.get(&f.url).call().map_err(|e| format!("{}: {e}", f.path))?;
                if res.status().as_u16() != 200 {
                    return Err(format!("{}: server answered {}", f.path, res.status()));
                }
                let data = res
                    .body_mut()
                    .with_config()
                    .limit(f.size + 1)
                    .read_to_vec()
                    .map_err(|e| format!("{}: {e}", f.path))?;
                if sha256_base64url(&data) != f.hash {
                    return Err(format!("{}: hash mismatch", f.path));
                }
                self.store.put_file(&f.hash, &data).map_err(|e| e.to_string())?;
                downloaded.insert(&f.hash, ());
            }
            out.insert(f.path.clone(), Some(f.hash.clone()));
        }
        Ok(out)
    }
}
