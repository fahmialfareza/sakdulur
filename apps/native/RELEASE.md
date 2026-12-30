# Releasing the Sakdulur apps

Store builds run on GitHub Actions, one workflow per store, started from your terminal. Android, Windows and Linux
run on GitHub-hosted runners; iPhone and Mac run on this Mac by default (see [Self-hosted Mac runner](#self-hosted-mac-runner)). Like Malanghub, a release goes to testers first: iPhone and Mac builds land in
**TestFlight**, Android builds in Play's **Internal testing**. Promote a tested build to the stores from App Store
Connect and Play Console.

| Store | Workflow | Status |
| --- | --- | --- |
| Google Play | `native-android-play-store.yml` | first release |
| App Store (iPhone) | `native-ios-app-store.yml` | first release |
| Mac App Store | `native-macos-app-store.yml` | first release |
| Microsoft Store | `native-windows-msix.yml` | planned for 2026-11-01, not verified yet |
| Snap Store | `native-linux-snapcraft.yml` + `snap/snapcraft.yaml` | planned for 2026-11-01, not verified yet |

## Commands

```bash
pnpm release android 100   # build 100 = version 1.0.0; 101 = 1.0.1, 110 = 1.1.0
pnpm release ios 100
pnpm release macos 100
pnpm release windows 100
pnpm release linux 100
```

The build number is the store build (Android `versionCode`, Apple `CFBundleVersion`) and must go up with every
upload; the version is derived from it (`scripts/set-release-version.mjs`, applied in CI only, so the repo stays at
0.1.0). Watch a run with `gh run list --workflow <file> --limit 5`.

Overrides:

```bash
SAKDULUR_RELEASE_REF=main pnpm release ios 101          # branch to build (default: current branch)
SAKDULUR_ANDROID_TRACK=alpha pnpm release android 101           # Closed testing instead of Internal testing
SAKDULUR_IOS_EXPORT_METHOD=release-testing pnpm release ios 101   # IPA artifact only, no upload
SAKDULUR_SNAP_CHANNEL=edge pnpm release linux 101
SAKDULUR_MACOS_RUNNER=github pnpm release ios 101     # iPhone/Mac job on a GitHub-hosted Mac, not this one
```

Release notes (Play) come from `fastlane/metadata/android/<locale>/changelogs/<build>.txt`, falling back to
`default.txt`; write `<build>.txt` for each release before running it, in every locale folder: `en-US`, `id`,
`es-419` and `es-ES` (the two Spanish ones are identical). App Store What's New reuses them (`es-419` → `es-MX`). Android goes to Internal testing and is rolled out to its testers at once. While the app is still a draft in Play
Console (nothing rolled out on any track yet), Play only accepts draft releases: use
`SAKDULUR_ANDROID_STATUS=draft` and roll it out in Play Console.

## Self-hosted Mac runner

`native-ios-app-store.yml` and `native-macos-app-store.yml` have a `macos_runner` input: `self-hosted` (default; the
release Mac, runner labels `self-hosted` + `release-mac`) or `github` (`macos-26`). Self-hosted jobs don't use
Actions minutes (GitHub-hosted Macs count about ten times Linux). For `ios` and `macos`, `pnpm release`:

1. starts the runner in `/Volumes/Reza PM9A1/actions-runner/sakdulur` (or `SAKDULUR_RUNNER_DIR`) if it isn't running
   (log path printed),
2. dispatches the workflow with `macos_runner=self-hosted`,
3. follows the run with `gh run watch` until it ends,
4. stops the runner again, also on Ctrl+C (unless another iPhone/Mac release run still needs it).

Keep the Terminal open until it finishes. The runner runs from Terminal, not as a launchd service: it lives on the
external SSD, which macOS doesn't let background services read. For a run started from the workflow's "Run workflow"
form, start it by hand (`cd` into the folder, `./run.sh`, Ctrl+C when done).

What the jobs do to this Mac, and undo in an `always()` cleanup step:

- Certificates go into a temporary keychain (random password) in the job's temp folder, added in front of the
  keychain list and removed afterwards; the default keychain and the login keychain aren't changed. Signing uses
  that keychain's certificate by its SHA-1, because the login keychain holds other "Apple Distribution" copies.
- Xcode is picked per job with `DEVELOPER_DIR` (no `sudo xcode-select`): the one `xcode-select -p` points to, or the
  newest `/Applications/Xcode*.app`. iOS needs the iOS 26 SDK or newer.
- The iOS profile is copied into `~/Library/Developer/Xcode/UserData/Provisioning Profiles` and
  `~/Library/MobileDevice/Provisioning Profiles` only where it isn't already; only those copies are removed.
- The App Store Connect key is written to `~/.appstoreconnect/private_keys` only if it isn't there; only a key the
  run wrote is removed.
- No caches (pnpm, Rust) are restored or saved on this Mac. `dtolnay/rust-toolchain` installs the `stable` toolchain
  and targets with rustup and makes `stable` the default.

Setup (once): download `actions-runner-osx-arm64-*.tar.gz` from <https://github.com/actions/runner/releases> (check
its SHA-256), extract it into `/Volumes/Reza PM9A1/actions-runner/sakdulur`, and register it (repository admin):

```bash
TOKEN=$(gh api -X POST repos/fahmialfareza/sakdulur/actions/runners/registration-token -q .token)
./config.sh --unattended --url https://github.com/fahmialfareza/sakdulur \
  --token "$TOKEN" --name <mac-name> --labels release-mac --work _work
ln -sfn "$PWD/_work" ~/.sakdulur-runner-work
```

Then set `"workFolder"` in the runner's `.runner` file to `/Users/<you>/.sakdulur-runner-work`: the runner doesn't
quote the work folder path, so a space (`Reza PM9A1`) breaks every `run:` step. This is also why the workflows keep
`actions/checkout@v4`. The Mac needs Xcode (with the iOS 26 SDK or newer); the jobs install Node, pnpm and Rust.

## When a store approves the app

Set its `live: true` in `apps/frontend/src/lib/stores.ts` and deploy the site. That turns on, for that store: the
badge on the landing and download pages (until then "Coming soon", never a link to a 404), the download banner for
its system, `downloadUrl`/`installUrl`/`sameAs` in the structured data, `llms.txt`, the web manifest's
`related_applications` (Play, App Store), and Safari's Smart App Banner plus App Links tags (App Store, Play).

## GitHub secrets

`Settings > Secrets and variables > Actions`, or `gh secret set NAME < file`. Base64 a file with
`base64 < file | tr -d '\n'`.

Every store (the app's own build, `.env.example`; all optional, the defaults are production):

| Name | Kind | Value |
| --- | --- | --- |
| `SAKDULUR_API_URL` | variable | The Go API, default `https://api.sakdulur.com` (its `ALLOWED_ORIGINS` must list `tauri://localhost` and `http://tauri.localhost`) |
| `SAKDULUR_SITE_URL` | variable | The website, default `https://sakdulur.com` (invite links, Privacy/Terms) |
| `SENTRY_NATIVE_DSN` | secret | Sentry DSN; the website's project works (events are tagged `app:native` vs `app:web`); unset = no reports |
| `SENTRY_ORG`, `SENTRY_NATIVE_PROJECT` | variables | Sentry organization and project slug (the same as the website's, if shared), for source maps |
| `SENTRY_AUTH_TOKEN` | secret | Uploads source maps (release `sakdulur-app@<version>`); unset = no upload |

Android (Google Play):

| Name | Value |
| --- | --- |
| `ANDROID_KEYSTORE_BASE64` | base64 of `sakdulur-upload-key.jks` (iCloud `Reza/Projects/Sakdulur/Credentials`) |
| `ANDROID_KEYSTORE_PASSWORD` | from `sakdulur-upload-key.txt` next to it |
| `ANDROID_KEY_ALIAS` | `sakdulur-upload` |
| `GOOGLE_PLAY_SERVICE_ACCOUNT_JSON` | Play Console service account key (JSON) with release access to the app |
| `GOOGLE_SERVICES_JSON_BASE64` | base64 of the Firebase project's `google-services.json` (iCloud `Reza/Projects/Sakdulur/Credentials`), for push notifications; written to `gen/android/app/` (git-ignored, the repository is public) |

Apple (App Store and Mac App Store):

| Name | Value |
| --- | --- |
| `APPLE_TEAM_ID` | `7FCMB3QMK7` |
| `APPLE_DISTRIBUTION_CERTIFICATE_BASE64` / `_PASSWORD` | "Apple Distribution: Fahmi Alfareza" exported from Keychain as `.p12` |
| `APPLE_KEYCHAIN_PASSWORD` | any strong value; only `verify-release-secrets.yml` uses it (the release jobs make a random one) |
| `IOS_PROVISIONING_PROFILE_BASE64` | iOS **App Store** profile for `com.fahmialfareza.sakdulur` (`.mobileprovision`), made after Push Notifications was enabled on the App ID (the app's `aps-environment` entitlement) |
| `MACOS_PROVISIONING_PROFILE_BASE64` | **Mac App Store** profile for `com.fahmialfareza.sakdulur` (`.provisionprofile`) |
| `MACOS_APP_SIGNING_IDENTITY` | `Apple Distribution: Fahmi Alfareza (7FCMB3QMK7)` |
| `MACOS_INSTALLER_CERTIFICATE_BASE64` / `_PASSWORD` | "3rd Party Mac Developer Installer: Fahmi Alfareza" as `.p12` |
| `MACOS_INSTALLER_SIGNING_IDENTITY` | `3rd Party Mac Developer Installer: Fahmi Alfareza (7FCMB3QMK7)` |
| `APP_STORE_CONNECT_KEY_ID` / `_ISSUER_ID` | App Store Connect API key (`Users and Access > Integrations`) |
| `APP_STORE_CONNECT_PRIVATE_KEY_BASE64` | base64 of its `AuthKey_<KEY_ID>.p8` |
| `APP_STORE_CONNECT_APPLE_ID` | numeric Apple ID of the Sakdulur app record (iPhone and Mac share one record) |

Windows: `SAKDULUR_WINDOWS_IDENTITY_NAME`, `SAKDULUR_WINDOWS_PUBLISHER`,
`SAKDULUR_WINDOWS_PUBLISHER_DISPLAY_NAME` (Partner Center > Product identity); optional `WINDOWS_PFX_BASE64` /
`WINDOWS_PFX_PASSWORD` to sign the artifact for sideload tests. Partner Center steps, listing text and reviewer
notes: `store/microsoft-store.md`.

Linux (2026-11-01): `SNAPCRAFT_STORE_CREDENTIALS` from
`snapcraft export-login --snaps sakdulur --acls package_upload,package_release -`.

## First release, store by store

### Google Play

1. Play Console: create the app "Sakdulur" (default language Indonesian, app, free). Package name comes from the
   first upload: `com.fahmialfareza.sakdulur`.
2. Upload the first AAB by hand (Play doesn't accept API uploads before that): Testing > Internal testing > create a
   release, upload `Sakdulur-1.0.0-100.aab` (iCloud `Reza/Projects/Sakdulur/Builds`), and roll it out to a tester
   list. Let Play manage the app signing key (Play App Signing).
3. New personal developer accounts need **12 testers opted in for 14 days of Closed testing** before production
   access; Internal testing doesn't count toward it. Start a Closed testing track early (promote the same build
   there, or `SAKDULUR_ANDROID_TRACK=alpha`), add the testers' Google accounts and share the opt-in link.
4. Fill in the store listing, content rating, target audience (13+), and Data safety (below).
5. Setup > API access: link a Google Cloud service account, grant it release permission for the app, and save its
   JSON key as `GOOGLE_PLAY_SERVICE_ACCOUNT_JSON`. If an upload fails with "Android Developer API has not been used",
   enable the Google Play Android Developer API in that Cloud project.
6. Later builds: `pnpm release android 101`.

### App Store and Mac App Store

1. Certificates (already in this Mac's keychain): Apple Distribution, and 3rd Party Mac Developer Installer.
2. Apple Developer > Profiles: create an **App Store Connect** profile for iOS and a **Mac App Store Connect**
   profile for macOS, both for `com.fahmialfareza.sakdulur` (Sign in with Apple is already on the App ID).
3. App Store Connect > Apps > New app: platforms iOS and macOS, bundle ID `com.fahmialfareza.sakdulur`, SKU
   `sakdulur`. Copy its numeric Apple ID into `APP_STORE_CONNECT_APPLE_ID`.
4. Create an API key (role App Manager) for the upload secrets.
5. TestFlight > Internal Testing: create a group, add yourself (and other team members), and turn on automatic
   distribution so every processed build reaches them.
6. `pnpm release ios 100` and `pnpm release macos 100`. Builds show up in TestFlight after processing (~10–30 min).
7. When a build is ready: fill in the listing, App Privacy (below), age rating and review notes (below), pick the
   build, and submit for review.

The Mac App Store build is sandboxed (`src-tauri/Entitlements.appstore.plist`: network, user-selected files (exports go through the Save panel; App Review rejected 1.1.4 for the Downloads folder entitlement), Sign in with
Apple) and built for Apple silicon and Intel. Its minimum is macOS 13, because the Sign in with Apple code is built
for macOS 13.

## App review notes (Apple guideline 4.2)

> Sakdulur is a private family tree app. Its screens are part of the app (not a website shown in a window) and work
> offline with the trees seen before. It uses native features: Sign in with Apple through the system sheet (Face ID /
> Touch ID), Google sign-in in an ASWebAuthenticationSession sheet inside the app (the system browser on other platforms),
> exports (PNG, Excel, GEDCOM, account data) saved to Files / Photos, or through the Save panel on the Mac, with native progress notices, the share
> sheet for invitation links, and its own start screen.
>
> Demo account: `<email>` / `<password>` (has a sample tree with several generations).

Create the demo account before submitting, with a small sample tree, and keep it signed out of other devices.

## Privacy answers (from the privacy policy)

No tracking, no advertising, no data sold. Data is encrypted in transit. Users can delete their account in the app
(Account page) or request deletion by email; deletion is described at https://sakdulur.com/privacy (section 6).

App Store "App Privacy", all **linked to the user**, used for **App Functionality** only, no tracking:

- Contact info: name, email address; phone number and physical address (entered for relatives).
- User content: photos, other user content (family tree details, notes).
- Identifiers: user ID.
- Diagnostics: crash data, performance data, other diagnostic data (Sentry in the app, with screen recordings of
  an error masked; server monitoring).

Plus, **not linked**: usage data (product interaction), from Cloudflare's cookieless visit statistics.

Google Play "Data safety", collected (none shared), required for the app to work, encrypted in transit, deletable:

- Personal info: name, email address, user IDs, address, phone number.
- Photos and videos: photos.
- App activity: other user-generated content; app interactions (anonymous visit statistics).
- App info and performance: crash logs, diagnostics (Sentry in the app; server monitoring).

## Icons

`pnpm icons` regenerates every icon from `app-icon.png` and then strips the alpha channel from the iOS icons
(`scripts/ios-icons-opaque.swift`); App Store rejects icons with one, and the iOS workflow checks it. It also rewrites
`icons/icon.icns` with identical images; discard that change if the images didn't change.

## OTA updates (frontend only)

Store builds include `tauri-plugin-ota` (`src-tauri/vendor/tauri-plugin-ota`, copied from `my-code/ota-server`). It
downloads newer frontend files from `ota.sakdulur.com` in the background and switches to them silently on the next
launch, on every platform. Rust code, plugins, capabilities and `tauri.conf.json` changes still need a store release.

```bash
pnpm ota:production --runtime 1.0.1   # build the frontend, sign, publish
pnpm ota:preview --runtime 1.0.1
```

- `--runtime` must be the version of the store builds the update is for (derived from the build number, e.g. build
  101 = 1.0.1). Updates only reach builds of that exact version.
- Build with production settings (`.env.production` with the same values CI uses). `ota publish` refuses a build that
  points at localhost or a private IP.
- Updates are signed with `~/.config/sakdulur/ota-keys/private-key.pem` (release Mac only; keep a copy in the password
  manager). The public key is `plugins.ota.publicKey` in `tauri.conf.json`.
- `src/main.tsx` confirms the frontend after the first render (`confirmOtaUpdate`); an update that never gets there is
  rolled back on the next launch.
- History and rollback: `ota list --channel production`, `ota rollback --channel production --platform ios --runtime 1.0.1`.

