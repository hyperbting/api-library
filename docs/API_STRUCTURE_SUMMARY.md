# API Structure Summary - Dev vs Prod

A condensed reference for other AI systems: the api-library API structure, dev/prod differences, and how to tell them apart.

## Core Facts

- Go backend (Fiber v3) for the Unity game "Lettuce Make Money" (LMM).
- All API routes are versioned under `/api/<version>` (e.g., `/api/v99`).
- Same Docker image is shared by the public and admin Cloud Run services; they differ only by configuration (env vars).
- Differences are config-driven (feature flags/env vars), not code changes.

## Directory Layout (map for navigation)

```
api-library/
├── admin/          # Frontend Vue.js admin panel (sources)
├── internal/       # Feature domains: app, config, route, cmd, quest, auth, user, bond, gem, pet, iap, news, account, adminui...
├── pkg/            # Shared packages: platform_helper, session, totphelper, validator
├── docs/           # Documentation (api-library-architecture.html)
├── config.yaml     # App config (version, admin flags, client version, ads, firebase, db...)
├── dev.py          # Local dev runner (air live reload; admin API + panel ON)
├── deploy.py       # Deployment: public | admin | all
└── PROJECT_STRUCTURE.md
```

## Dev vs Prod

| Aspect | Development (`dev.py`) | Production public service | Production admin service |
|---|---|---|---|
| Admin API routes | ON (`ADMIN_ENABLED=true`) | OFF | ON (`ADMIN_ENABLED=true`) |
| Embedded panel at `/admin` | ON (`ADMIN_PANEL_ENABLED=true`) | OFF | ON (when `ADMIN_PANEL_ENABLED=true`) |
| Config | `config.yaml` + env defaults; dev.py sets admin flags | Admin flags forced OFF for public deploy | Admin flags set per service |
| Live reload | `air` (local, builds `tmp/main` or `tmp/main.exe`) | Cloud Run managed (no reload) | Cloud Run managed |
| Auth for admin routes | Firebase token + admin role | N/A | Firebase token + admin role |

## Auth / Authorization Summary

- **Public API**: Firebase ID token (email/password, Google, or custom token) on feature routes; no admin role needed.
- **Admin API**: Firebase ID token + admin role required (via `RequireSignInProvider` + `RequireAdmin` middleware).
- **Panel**: Same as admin API (token + admin role).
- Admin-only player/dev endpoints (e.g., `/api/<v>/quests/admin/reset`, `/save/admin/reset`, `/gems/admin/...`) require the admin role.

## Route Groups (all under `/api/<version>` unless noted)

Public (feature) routes:
- `/auth/login`, `/auth/register` (register opt-in)
- `/news` (GET)
- `/quests/progress`, `/quests/complete-step` (+ admin-only `/quests/admin/reset`)
- `/save/load`, `/save/sync` (+ admin-only `/save/admin/reset`)
- `/gems/`, `/gems/spend`, `/gems/boost/consume`, `/ads/reward`, `/iap/purchase`
- `/redeem/use`
- `/pets` (GET), `/pets/admin/change`
- `/bond`, `/bond/report`, `/bond/visit`, `/bond/admin/set`
- Webhooks: `GET /webhooks/admob/ssv` (public callback)
- `GET /healthz`, `GET /version` (public; on Cloud Run, `/version` is the entrypoint)

Admin routes (require admin role; mounted at `/api/<version>/admin`):
- `POST /admin/register` (when enabled), `GET /admin/me`, `GET /admin/info`, `GET /admin/catalogs`
- `GET/PUT/POST /admin/quests/...`, `/admin/news/...`, `/admin/gems/...`, `/admin/iap/orders`, `/admin/bond`, `/admin/accounts`, `/admin/pets/...`

Panel routes: embedded Vue app served under `/admin` when `ADMIN_PANEL_ENABLED=true`.

## Config Switches (env vars, see config.yaml)

- `ADMIN_ENABLED` / `ADMIN_PANEL_ENABLED` / `ADMIN_REGISTER_EMAIL` / `ADMIN_LOGIN_GOOGLE` / `ADMIN_LOGIN_EMAIL` / `ADMIN_ACCEPT_CUSTOM_TOKEN`
- `ADMIN_WEB_API_KEY`, `ADMIN_WEB_AUTH_DOMAIN`, `ADMIN_WEB_APP_ID` (panel Firebase web config)
- `CLIENT_MIN_VERSION`, `CLIENT_LATEST_VERSION`, `ADS_SSV_AD_UNITS`, `ADS_REQUIRE_SSV`

## Deployment Commands

- Public: `python deploy.py public` (or `make deploy`)
- Admin: `python deploy.py admin` (or `make deploy-admin`)
- All: `python deploy.py all` (or `make deploy-all`)
- Dev: `python dev.py` (needs `air`)

## Where to Look In Code

- Route registration: `internal/route/route.go`, `internal/route/route_firebase.go`, `internal/route/route_webhook.go`
- Entry points: `internal/cmd/api/main.go`, `internal/cmd/gcp_cloud_run/`
- Config loading: `internal/config/`
- Admin middleware: `internal/auth` (`RequireSignInProvider`, `RequireAdmin`)

## Key File

Full analysis: `API_STRUCTURE_ANALYSIS.md` in this directory (`docs/`).
