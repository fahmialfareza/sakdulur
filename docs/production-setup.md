# Deployment and configuration

Two apps: the Go API (`apps/backend-go`, Railway) and the frontend (`apps/frontend`, Cloudflare Pages: static files
and a small Worker, `edge/worker.ts`). Browsers only talk to the frontend; its Worker forwards API calls (BFF) and
keeps the session in httpOnly cookies.

```
browser ──► frontend (Cloudflare)  ──BACKEND_URL──►  Go API (Railway) ──► Postgres, Redis
               │  X-Client-IP + X-BFF-Secret             │
               └── Google sign-in redirects the browser to BACKEND_PUBLIC_URL/api/auth/google/start
```

## Go API environment (`apps/backend-go`)

| Variable | Required | Production value / notes |
| --- | --- | --- |
| `APP_ENV` | prod | `production` — the server refuses to start if anything below marked "prod" is missing or unsafe; also JSON logs, HSTS, gin release mode |
| `DATABASE_URL` | yes | Postgres connection string |
| `JWT_SECRET` | yes | ≥ 32 random characters (`openssl rand -base64 48`). Rotating it signs everyone out |
| `PORT` | no | Set by Railway |
| `APP_BASE_URL` | prod | Frontend origin, `https://…` — used in email links and after Google sign-in |
| `API_BASE_URL` | prod | This API's public origin, `https://…` — Google OAuth callback |
| `ALLOWED_ORIGINS` | prod | Frontend origin(s), comma-separated, no path. Production: `https://sakdulur.com,tauri://localhost,http://tauri.localhost` (the last two are the desktop and mobile apps, which call the API directly) |
| `BFF_SHARED_SECRET` | prod | ≥ 32 random characters, **same value as the frontend's** |
| `TRUSTED_PROXIES` / `CLIENT_IP_HEADER` | prod (one) | For requests that do not come through the frontend. If unsure on Railway use `TRUSTED_PROXIES=none` |
| `REDIS_URL` | prod | Rate limits and caching are off without it |
| `RESEND_API_KEY` | prod | Transactional email (verification, reset, invites) |
| `EMAIL_FROM` | recommended | e.g. `Sakdulur <noreply@sakdulur.com>` on a domain verified in Resend |
| `CLOUDINARY_URL` | for photos | `cloudinary://key:secret@cloud`; without it production rejects photo uploads |
| `VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY` | optional | Web Push notifications on the website. Generate once with `go run . -vapid-keys` (in `apps/backend-go`) and never rotate casually: browsers would have to turn notifications on again |
| `VAPID_SUBJECT` | with VAPID | Contact for the push services, e.g. `mailto:support@sakdulur.com` |
| `APNS_KEY_ID`, `APNS_TEAM_ID`, `APNS_PRIVATE_KEY`, `APNS_TOPIC` | iOS app push | APNs key from Apple Developer > Keys (Apple Push Notifications service, Sandbox & Production, team scoped); topic `com.fahmialfareza.sakdulur` |
| `FCM_SERVICE_ACCOUNT_JSON` | Android app push | Firebase service account JSON of the project whose `google-services.json` the Android app ships |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | optional | Enables "Continue with Google". Authorized redirect URI: `${API_BASE_URL}/api/auth/google/callback` |
| `MOBILE_APP_SCHEME` | desktop/mobile apps | `com.fahmialfareza.sakdulur` — Google sign-in started in the app returns through this URL scheme |
| `APPLE_CLIENT_IDS` | Sign in with Apple | Accepted token audiences: the app id `com.fahmialfareza.sakdulur` (iPhone/Mac sheet) and the Services ID below |
| `APPLE_SERVICES_ID` | Sign in with Apple | Services ID for the web flow (website, Windows/Linux/Android apps), e.g. `com.fahmialfareza.sakdulur.web`; return URL `https://api.sakdulur.com/api/auth/apple/callback` |
| `APPLE_TEAM_ID`, `APPLE_KEY_ID`, `APPLE_PRIVATE_KEY` | Sign in with Apple | "Sign in with Apple" key (.p8, newlines as `\n`); used to revoke Apple tokens on account deletion |
| `GEMINI_API_KEY`, `GROQ_API_KEY` | optional | AI assistant; tried in this order, each on when its key is set. Use a **paid** Gemini key for real family data (the free tier may use prompts to improve Google's products) |
| `AI_GEMINI_MODELS`, `AI_GROQ_MODELS` | optional | Comma-separated models per provider, tried in order (defaults in `.env.example`) |
| `LANGFUSE_PUBLIC_KEY`, `LANGFUSE_SECRET_KEY` | optional | Langfuse v4 tracing of assistant calls (models, tokens, latency, fallbacks, tool names; no message text). Off when empty. `LANGFUSE_BASE_URL` defaults to `https://cloud.langfuse.com`; `LANGFUSE_TRACING_ENVIRONMENT` defaults to `APP_ENV` |
| `AI_PROVIDER_TIMEOUT`, `AI_DAILY_LIMIT` | optional | Timeout per model call (default `25s`; a question may make several, within 55s overall) and questions per user per day (default `100`) |
| `NEW_RELIC_ENABLED`, `NEW_RELIC_APP_NAME`, `NEW_RELIC_LICENSE_KEY` | optional | APM / error tracking |
| `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS` | optional | Pool size (defaults 20 / 10) |
| `TREE_DEBUG` | no | `1` for debug logs on tree endpoints |
| `UPLOAD_DIR` | dev only | Local photo storage when Cloudinary is not set (served at `/uploads`) |

## Frontend environment (`apps/frontend`)

`NEXT_PUBLIC_*` values are inlined at **build** time, so set them where the build runs (the deploy workflow's
repository secrets or variables). The others are read at runtime: set them in the Pages project (Settings > Variables
and Secrets, Production).

| Variable | Where | Notes |
| --- | --- | --- |
| `BACKEND_URL` | runtime (required) | Go API URL reachable from the Worker, e.g. `https://api.familytree.example` |
| `BACKEND_PUBLIC_URL` | runtime | Go API URL for browsers (Google sign-in); defaults to `BACKEND_URL` |
| `BFF_SHARED_SECRET` | runtime secret | Same value as the API's |
| `NEXT_PUBLIC_APP_URL` | build (required) | This site's origin: `https://sakdulur.com`. Used for canonical URLs, hreflang, sitemap, structured data and `llms.txt` |
| `NEXT_PUBLIC_CONTACT_EMAIL` | build | Footer and legal pages (default `fahmialfareza97@gmail.com`) |
| `NEXT_PUBLIC_OPERATOR_NAME` | build | Named in the Privacy Policy and Terms (default `Fahmi Alfareza`) |
| `NEXT_PUBLIC_IMAGE_HOSTS` | build | Extra image origins for the CSP (Cloudinary is built in) |
| `NEXT_PUBLIC_GOOGLE_SITE_VERIFICATION`, `NEXT_PUBLIC_BING_SITE_VERIFICATION` | build (optional) | Verification codes from Google Search Console / Bing Webmaster Tools (the `content` of their meta tag) |
| `NEXT_PUBLIC_SENTRY_DSN` | build (optional) | Sentry DSN for browser reports (errors, traces, replays on error, logs). Sent through `/api/monitoring`, so the CSP needs no change. Unset = off |
| `SENTRY_DSN` | runtime (optional) | A DSN the Worker's Sentry tunnel (`/api/monitoring`) accepts, besides `NEXT_PUBLIC_SENTRY_DSN` |
| `NEXT_PUBLIC_SENTRY_ENVIRONMENT` | build (optional) | Sentry environment (default `production`) |
| `SENTRY_ORG`, `SENTRY_PROJECT`, `SENTRY_AUTH_TOKEN` | build (optional) | Upload source maps during the build; the release is the commit (`GITHUB_SHA` in the deploy workflow) |
| `IOS_APP_IDS` | runtime (mobile) | `<TeamID>.com.fahmialfareza.sakdulur`; serves `/.well-known/apple-app-site-association` |
| `ANDROID_APP_PACKAGE`, `ANDROID_CERT_SHA256` | runtime (mobile) | Package name and signing fingerprints; serves `/.well-known/assetlinks.json` |

**Language:** the account's language (applied at sign-in), then the `NEXT_LOCALE` cookie, then the visitor's
country (Indonesia → Indonesian, Spanish-speaking countries → Spanish, elsewhere → English), then the browser's Accept-Language. The country comes from
the zone's Transform Rule "Visitor country for the site's language pick" (Rules > Transform Rules > Request Header,
free plan): on `sakdulur.com` / `www.sakdulur.com` it sets `x-sakdulur-country` to `ip.src.country`, overwriting any
value the browser sent; `edge/worker.ts` falls back to `request.cf.country` and `CF-IPCountry`. Changing the language while signed in saves it on the
account (migration 00008).

Local development needs none of these: both apps fall back to `http://localhost:3000` / `http://localhost:4000`.

## Cloudflare Pages

Since 2026-11-02 the frontend runs on the Cloudflare Pages project `sakdulur` (before: the `sakdulur` Worker, Workers
Builds), and since 2026-11-05 without a Next.js server: OpenNext's Worker used about 19 ms of CPU a request (the free
plan allows 10, and requests over it were stopped). `www.sakdulur.com` is a zone Redirect Rule (301 to the apex), not
part of the project. `pnpm --filter frontend build:pages` (`apps/frontend/scripts/build-pages.mjs`) builds
`apps/frontend/.pages/`:

- static files (free and unlimited, listed in `_routes.json` with their headers in `_headers`): the prerendered `/en`,
  `/id/...` pages, guides, `robots.txt`, `sitemap.xml`, `llms.txt`, icons and OG image (byte for byte Next's HTML), their
  `/_next/static` code, `public/`, `404.html`, and the app under `/app-shell/` (`apps/native`, `vite build --mode web`)
- `_worker.js`: `edge/worker.ts`, bundled by wrangler with `NEXT_PUBLIC_APP_URL` and `NEXT_PUBLIC_SENTRY_DSN` compiled
  in: plain URLs like `/` (language pick, then the static page), the app's paths (the app shell, after the signed-out
  redirect), `/api/proxy`, `/api/session/*`, `/auth/{google,apple}/complete`, `/api/locale`, `/api/monitoring`,
  `/api/healthz`, `/uploads/*`, `/.well-known/*`, and the 404 page for anything else

- Deploys: `.github/workflows/deploy-frontend.yml` on pushes to `main` (`apps/frontend/**`). It needs the
  `CLOUDFLARE_API_TOKEN` secret (Cloudflare Pages: Edit), the `CLOUDFLARE_ACCOUNT_ID` variable, the build-time
  `NEXT_PUBLIC_*` / `SENTRY_ORG` / `SENTRY_PROJECT` values as repository variables, and `SENTRY_AUTH_TOKEN`.
- Pages project (direct upload, production branch `main`): compatibility date `2026-10-01` (the Worker needs no
  `nodejs_compat`), and the runtime variables above (`BACKEND_URL`, `BACKEND_PUBLIC_URL`, `BFF_SHARED_SECRET`, `SENTRY_DSN`, the mobile
  ones) under Settings > Variables and Secrets.
- Locally: `pnpm --filter frontend preview:pages` (http://localhost:8788), with the Worker's variables passed as
  `--binding BACKEND_URL=http://localhost:4000 --binding BFF_SHARED_SECRET=...` and the API's `APP_BASE_URL` set
  to that origin.
- Rollback (while the old Worker exists): remove `sakdulur.com` from the Pages project's custom domains and add it
  back to the Worker (Settings > Domains & Routes).

## Going live checklist

1. **Back up production** (`gh workflow run "Weekly Postgres Backup"`) and confirm the dump in R2.
2. Set every "prod" variable above on Railway, plus `APP_ENV=production`, and the frontend variables in Cloudflare.
   Generate secrets with `openssl rand -base64 48`.
3. Resend: verify the sending domain; set `EMAIL_FROM` on it.
4. Google (optional): create an OAuth client (Web), add the redirect URI above, set the two variables.
5. Merge to `main` (Railway deploys the API; migrations 00002–00004 run on startup under an advisory lock),
   then deploy the frontend (`pnpm --filter frontend deploy`).
6. Smoke test: `/healthz`, `/readyz`, sign in with a family account, open the tree, sign up a new account
   (check the email arrives), invite someone.
7. Tell the family: everyone is signed out once (old tokens are rejected) and should add an email to their
   account (Account → Email) so they can reset passwords and accept invites.

## SEO and AI search

- Public pages have a URL per language: `/en`, `/id`, `/es`, `/en/privacy`, `/id/terms`, `/es/guides`, ... (hreflang + self canonical;
  `x-default` is the English URL). The plain `/`, `/privacy` and `/terms` pick the language per visitor and point
  their canonical to that language's URL. Old `?lang=en|id|es` URLs redirect (301) to these. Everything under
  `/app`, `/auth`, `/invite` and `/api` is disallowed in `robots.txt`.
- Landing page carries JSON-LD (Organization, WebSite, WebApplication, FAQPage). `/llms.txt` summarizes Sakdulur for
  AI assistants. `robots.txt` explicitly allows AI crawlers (GPTBot, OAI-SearchBot, ClaudeBot, PerplexityBot,
  Google-Extended, ...) on public pages.
- **Cloudflare:** check Security → Bots / AI Crawl Control and keep "Block AI bots" and the managed robots.txt
  **off**, otherwise Cloudflare blocks the AI crawlers the site invites (it is on by default for some new domains).
- After launch: add `sakdulur.com` to Google Search Console and Bing Webmaster Tools (set the verification env vars
  above), submit `https://sakdulur.com/sitemap.xml` (resubmit after URL changes), and test the landing page in Google's Rich Results Test.
- **Guides** (`/en/guides`, `/id/guides/<slug>`): content in `apps/frontend/src/lib/guides-content.ts`, slugs in
  `src/lib/guides.ts`. To add one, add its slug and both languages' content; the sitemap, middleware, `llms.txt`,
  the landing page and the guides index pick it up. Each guide has Article, BreadcrumbList and FAQPage JSON-LD.
- **IndexNow:** the key file `apps/frontend/public/<key>.txt` proves ownership; `.github/workflows/indexnow.yml`
  sends every sitemap URL to IndexNow (Bing, Copilot, Yandex, ...) once the deploy of a push to `main` that touches
  public pages is live. The app's translations (`apps/frontend/messages/**`) don't trigger it, since they mostly
  change app screens and resending unchanged pages weakens the pings: after changing public-page wording there, or
  after a deploy it missed, run `gh workflow run IndexNow` (or `node apps/frontend/scripts/indexnow.mjs`).

## Admin dashboard

`https://sakdulur.com/admin` shows platform totals, sign-ups and people added per day, active users, the newest
accounts, the largest trees and system status (database, Redis, email, sign-in providers, AI providers). It is
only for accounts with `users.role = 'admin'`; everyone else gets a 404. To make someone an admin:
`UPDATE users SET role = 'admin' WHERE email = 'you@example.com';` (they need to reload).

## Mobile apps

The desktop and mobile apps (`apps/native`, Tauri 2: macOS, Windows, Linux, iOS, Android) show the production
site in a native window. They open on `/app` (signed-out users get the app-only `/welcome` screen instead of the
landing page), do Google sign-in in the system browser with a deep link back, and save downloads natively. Setup
and release steps are in [`apps/native/README.md`](../apps/native/README.md). Migration 00006 adds the Apple
columns to `users`.

## Operations

- **Health**: `GET /healthz` (process up) and `GET /readyz` (Postgres + Redis). The Docker image has a HEALTHCHECK.
- **Migrations**: SQL files in `apps/backend-go/internal/migrations`, applied on startup. Roll back one step with
  `go run github.com/pressly/goose/v3/cmd/goose@v3.29.0 -dir internal/migrations postgres "$DATABASE_URL" down`.
- **Backups**: weekly dumps kept 8 weeks (`docs/postgres-backup.md`). Practice a restore
  into a scratch database with `scripts/restore-postgres.sh` every few months.
- **Monitoring**: with New Relic enabled, alert on error rate, p95 latency and 5xx; add an uptime check on `/readyz`.
- **Staging**: run a second Railway environment and Worker with their own database, secrets and URLs before
  shipping risky changes.
- **Dependencies**: Dependabot opens weekly PRs (Go, npm) and monthly ones (Actions, Docker); CI runs lint, types,
  build, Go tests against Postgres + Redis, staticcheck and govulncheck.
