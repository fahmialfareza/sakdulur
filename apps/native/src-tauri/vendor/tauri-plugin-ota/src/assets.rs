//! The asset provider the app runs with: files of the active OTA update
//! first, the bundled (compiled-in) files otherwise. The page's origin stays
//! the same (`tauri://localhost`, `http://tauri.localhost`, or the app's own
//! loopback server), so localStorage, IndexedDB and logins are kept.

use std::borrow::Cow;
use std::collections::HashMap;
use std::path::PathBuf;
use std::sync::{Arc, OnceLock};

use tauri::utils::assets::{AssetKey, AssetsIter, CspHash};
use tauri::{Assets, Runtime};

/// What this launch serves. Set once by the plugin's setup, before any page
/// loads, and never changed while the app runs (updates apply next launch).
#[derive(Default)]
pub struct Active {
    pub id: Option<String>,
    /// `/path` → file on disk, or `None` for "same as the bundled file".
    pub files: HashMap<String, Option<PathBuf>>,
    /// `/path.html` → inline script hashes of the updated page.
    pub csp: HashMap<String, Vec<String>>,
}

pub struct OtaAssets<R: Runtime> {
    pub(crate) embedded: Arc<dyn Assets<R>>,
    pub(crate) active: Arc<OnceLock<Active>>,
}

fn key(path: &str) -> String {
    format!("/{path}")
}

impl Active {
    pub fn from_installed(u: &crate::store::Installed, store: &crate::store::Store) -> Self {
        Active {
            id: Some(u.id.clone()),
            files: u
                .files
                .iter()
                .map(|(p, h)| (key(p), h.as_ref().map(|h| store.file_path(h))))
                .collect(),
            csp: u.csp.iter().map(|(p, v)| (key(p), v.clone())).collect(),
        }
    }
}

impl<R: Runtime> Assets<R> for OtaAssets<R> {
    fn get(&self, key: &AssetKey) -> Option<Cow<'_, [u8]>> {
        let Some(active) = self.active.get().filter(|a| a.id.is_some()) else {
            return self.embedded.get(key);
        };
        match active.files.get(key.as_ref()) {
            Some(Some(path)) => match std::fs::read(path) {
                Ok(bytes) => Some(Cow::Owned(bytes)),
                Err(e) => {
                    // Checked at launch; if it vanished since, the bundled
                    // copy is the best we have.
                    log::error!("OTA file {} unreadable: {e}", path.display());
                    self.embedded.get(key)
                }
            },
            Some(None) => self.embedded.get(key),
            // Not part of this update (removed in it): let Tauri fall back
            // to index.html, as it would for any unknown path.
            None => None,
        }
    }

    fn iter(&self) -> Box<AssetsIter<'_>> {
        self.embedded.iter()
    }

    fn csp_hashes(&self, html_path: &AssetKey) -> Box<dyn Iterator<Item = CspHash<'_>> + '_> {
        let embedded = self.embedded.csp_hashes(html_path);
        match self.active.get().and_then(|a| a.csp.get(html_path.as_ref())) {
            Some(extra) => Box::new(embedded.chain(extra.iter().map(|h| CspHash::Script(h.as_str())))),
            None => embedded,
        }
    }
}

/// Stands in for the real provider for the instant it is swapped out.
pub(crate) struct NoAssets;

impl<R: Runtime> Assets<R> for NoAssets {
    fn get(&self, _: &AssetKey) -> Option<Cow<'_, [u8]>> {
        None
    }
    fn iter(&self) -> Box<AssetsIter<'_>> {
        Box::new(std::iter::empty())
    }
    fn csp_hashes(&self, _: &AssetKey) -> Box<dyn Iterator<Item = CspHash<'_>> + '_> {
        Box::new(std::iter::empty())
    }
}
