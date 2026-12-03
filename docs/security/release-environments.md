# Release environments

Jobs that hold signing, store, deploy or production-database secrets run in a GitHub Environment:

| Environment | Workflows | Secrets |
|---|---|---|
| `release` | `native-android-play-store`, `native-ios-app-store`, `native-macos-app-store`, `native-windows-msix`, `native-linux-snapcraft` | Android keystore and Play service account, Apple certificates, profiles and App Store Connect key, Windows identity and PFX, Snapcraft credentials, `SENTRY_AUTH_TOKEN`, `SENTRY_NATIVE_DSN` |
| `production-web` | `deploy-frontend` | `CLOUDFLARE_API_TOKEN`, `CLOUDFLARE_ACCOUNT_ID`, `SENTRY_AUTH_TOKEN` |
| `backup` | `postgres-backup` | `DATABASE_URL`, `R2_*` |
| `store-reviews` | `store-reviews` (weekly, read-only) | `GOOGLE_PLAY_SERVICE_ACCOUNT_JSON`, `APP_STORE_CONNECT_*`, `MS_STORE_*`, `DISCORD_REVIEWS_WEBHOOK_URL` |

An environment that does not exist yet is created on the first run with no rules, and repository secrets keep working until they are moved. To make the gate real, for each environment:

1. In **Settings → Environments**, open it and set **Deployment branches and tags** to **Selected branches**, with `main` only.
2. Optional for `release`: add yourself under **Required reviewers**. Every store upload will then wait for an approval click. `store-reviews` has its own environment so the weekly job never waits. Where the stores allow it, give it read-only keys (Play: view-only; App Store Connect: Customer Support role) rather than copies of the upload keys.
3. Under **Environment secrets**, add the secrets listed above. Then delete the repository-level copies from **Settings → Secrets and variables → Actions**, so a workflow on any other branch cannot read them.

Once that is done, a release dispatched from a branch other than `main` fails before any secret is exposed. To ship from a branch on purpose, merge it first.

After moving or rotating a secret, run **Actions → Verify release secrets**. It decodes each `release` secret the way the release jobs do, then checks the signing identities, App Store profiles, keystore, App Store Connect key, Play service account and Snapcraft credentials. It makes read-only API calls only and builds or uploads nothing.
