//! Over-the-air updates of a Tauri app's bundled web files (HTML, JS, CSS,
//! assets), from our self-hosted OTA server (`ota-server/worker`). The Rust
//! binary never changes; stores still ship those.
//!
//! - Silent: the check runs in the background after launch, a new update is
//!   downloaded and verified, and it applies on the next launch. No UI.
//! - Safe: manifests must be signed with the app's key (RSA-SHA256, checked
//!   against `publicKey`), every file is hash-checked, and an update whose
//!   page never calls `ready` is rolled back on the following launch.
//! - Same origin: files are served through Tauri's own asset provider, so
//!   local data and logins stay.
//!
//! ```ignore
//! let mut context = tauri::generate_context!();
//! let ota = tauri_plugin_ota::wrap(&mut context);
//! tauri::Builder::default()
//!     .plugin(tauri_plugin_ota::init(ota))
//!     .run(context)
//! ```
//!
//! and in the page, once it has rendered:
//! `window.__TAURI_INTERNALS__.invoke("plugin:ota|ready")`.

mod assets;
mod check;
mod manifest;
mod store;

use std::sync::{Arc, Mutex, OnceLock};
use std::time::Duration;

use serde::{Deserialize, Serialize};
use tauri::plugin::{Builder, TauriPlugin};
use tauri::{Assets, Context, Manager, Runtime};

use assets::{Active, NoAssets, OtaAssets};
use store::{State, Store};

/// `plugins.ota` in tauri.conf.json.
#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Config {
    /// e.g. `https://ota.malanghub.com/app/manifest`
    pub url: String,
    #[serde(default = "default_channel")]
    pub channel: String,
    /// PEM (SPKI) public key; updates must be signed with its private key.
    /// Leave out only for apps that accept unsigned updates.
    pub public_key: Option<String>,
    #[serde(default = "default_key_id")]
    pub key_id: String,
    /// Defaults to the app version. Bump it (or the version) whenever the
    /// native side changes: Rust code, plugins, capabilities.
    pub runtime_version: Option<String>,
    /// Seconds after launch before checking, to stay out of startup's way.
    #[serde(default = "default_delay")]
    pub check_delay_seconds: u64,
    #[serde(default = "default_true")]
    pub enabled: bool,
}

fn default_channel() -> String {
    "production".into()
}
fn default_key_id() -> String {
    "main".into()
}
fn default_delay() -> u64 {
    5
}
fn default_true() -> bool {
    true
}

/// Created by [`wrap`], consumed by [`init`].
pub struct Ota<R: Runtime> {
    embedded: Arc<dyn Assets<R>>,
    active: Arc<OnceLock<Active>>,
}

/// Puts the OTA asset provider in front of the bundled files. Call before
/// building the app, then pass the result to [`init`].
pub fn wrap<R: Runtime>(context: &mut Context<R>) -> Ota<R> {
    let embedded: Arc<dyn Assets<R>> = Arc::from(context.set_assets(Box::new(NoAssets)));
    let active = Arc::new(OnceLock::new());
    context.set_assets(Box::new(OtaAssets { embedded: embedded.clone(), active: active.clone() }));
    Ota { embedded, active }
}

struct PluginState {
    store: Arc<Store>,
    state: Arc<Mutex<State>>,
    active_id: Option<String>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Current {
    /// The running update, or null for the bundled files.
    update_id: Option<String>,
    runtime_version: String,
    channel: String,
}

/// The page has started fine: keep this update.
#[tauri::command]
fn ready<R: Runtime>(app: tauri::AppHandle<R>) -> Result<(), String> {
    let Some(ps) = app.try_state::<PluginState>() else { return Ok(()) };
    let mut state = ps.state.lock().map_err(|e| e.to_string())?;
    if !state.confirmed && state.active.is_some() {
        state.on_ready();
        ps.store.save(&state).map_err(|e| e.to_string())?;
    }
    Ok(())
}

#[tauri::command]
fn current<R: Runtime>(app: tauri::AppHandle<R>) -> Result<Current, String> {
    let config = app.try_state::<Config>().ok_or("OTA is not configured")?;
    Ok(Current {
        update_id: app.try_state::<PluginState>().and_then(|ps| ps.active_id.clone()),
        runtime_version: runtime_version(&config, &app),
        channel: config.channel.clone(),
    })
}

fn runtime_version<R: Runtime>(config: &Config, app: &tauri::AppHandle<R>) -> String {
    config
        .runtime_version
        .clone()
        .unwrap_or_else(|| app.package_info().version.to_string())
}

pub fn init<R: Runtime>(ota: Ota<R>) -> TauriPlugin<R, Option<Config>> {
    Builder::<R, Option<Config>>::new("ota")
        .invoke_handler(tauri::generate_handler![ready, current])
        .setup(move |app, api| {
            let active = ota.active.clone();
            let Some(config) = api.config().clone() else {
                log::warn!("OTA disabled: no plugins.ota in tauri.conf.json");
                let _ = active.set(Active::default());
                return Ok(());
            };
            app.manage(config.clone());

            // Dev builds load the dev server, not bundled files.
            if !config.enabled || tauri::is_dev() {
                let _ = active.set(Active::default());
                return Ok(());
            }

            let data_dir = match app.path().app_data_dir() {
                Ok(d) => d,
                Err(e) => {
                    log::error!("OTA disabled, no app data dir: {e}");
                    let _ = active.set(Active::default());
                    return Ok(());
                }
            };
            let store = Arc::new(Store::new(&data_dir));
            let rtv = runtime_version(&config, app);
            let mut state = store.load();
            state.on_launch(&rtv, |u| store.has_all_files(u));
            if let Err(e) = store.save(&state) {
                // Without saved state a crash couldn't be rolled back, so
                // run the bundled files this time.
                log::error!("OTA state not writable ({e}); using the bundled app");
                let _ = active.set(Active::default());
                return Ok(());
            }
            let current = state.active.as_ref().map(|u| Active::from_installed(u, &store)).unwrap_or_default();
            let active_id = current.id.clone();
            let _ = active.set(current);
            if let Some(id) = &active_id {
                log::info!("OTA: running update {id}");
            }

            let state = Arc::new(Mutex::new(state));
            app.manage(PluginState { store: store.clone(), state: state.clone(), active_id });

            let checker = check::Checker {
                config: config.clone(),
                runtime_version: rtv,
                store,
                state,
                embedded: ota.embedded.clone(),
            };
            let delay = Duration::from_secs(config.check_delay_seconds);
            std::thread::Builder::new()
                .name("ota-check".into())
                .spawn(move || {
                    std::thread::sleep(delay);
                    checker.run();
                })?;
            Ok(())
        })
        .build()
}
