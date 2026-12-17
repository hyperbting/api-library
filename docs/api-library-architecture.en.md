# api-library architecture (machine-readable context)

Purpose: context for an AI agent working on this repo. Plain text, no images. Facts below were read from the source at the commit in `Source`. Statements marked `[inferred]` are not stated in code or docs.

## Source

- repo: `github.com/hyperbting/api-library`
- branch: `master`
- commit: `0545b1c` (2026-12-15)
- language/runtime: Go 1.26.9, deps vendored
- go module name: `api-library`

## One-paragraph summary

Go backend of the Unity game "Lettuce Make Money". HTTP framework Fiber v3. Data store Firestore (Firebase Admin SDK). Runs on Google Cloud Run, GCP project `additive-idle-simulation`, region `us-central1`. One container image is deployed as two Cloud Run services: `api-library` (public game API) and `api-library-admin` (game API + `/admin` API + embedded Vue admin panel). Clients authenticate with Firebase Auth and send a Firebase ID token. There is no Redis on Cloud Run: all state is in Firestore.

## Paired project

- Unity client repo: `../Additive-Idle-Simulation` (override with env `LMM_UNITY_PROJECT`).
- Contract changes (DTOs, endpoints, quest catalog version) must change both repos.
- Quest catalog is exported from Unity assets into `internal/quest/data/quests.json`.
- Unity `Tools/publish_build.py` calls the admin news API with a Firebase custom token; requires `ADMIN_ACCEPT_CUSTOM_TOKEN=true` on the admin service.

## Commands

- `make check` / `make test`: build, vet, tests.
- `python dev.py` (or `dev.bat` / `dev.sh`): local run with live reload via `air`; `.air.toml` builds `./internal/cmd/gcp_cloud_run`.
- `python deploy.py public|admin|all [--dry-run]`: see "Deployment".

## Components

| id | kind | what | notes |
|---|---|---|---|
| unity_client | client | Unity game app | signs in with Firebase Auth, calls public service |
| admin_panel | client | Vue 3 + PrimeVue + Vite SPA, source `admin/` | built into `internal/adminui/dist`, embedded in the Go binary, served by admin service |
| firebase_auth | managed | Firebase Authentication | issues ID tokens; admin panel sign-in: email/password and/or Google |
| svc_public | Cloud Run | service `api-library` | game API only; all `ADMIN_*` forced off by deploy.py |
| svc_admin | Cloud Run | service `api-library-admin` | same image digest as svc_public; `ADMIN_ENABLED=true`, optional panel |
| cloud_build | CI | `cloudbuild.yaml` builds `Dockerfile.GCPCloudRun` | image `us-central1-docker.pkg.dev/additive-idle-simulation/api/api-library`, tags `:latest` and `:<git hash>` |
| firestore | managed DB | Firestore | only data store on Cloud Run |
| google_play_api | external | Android Publisher API | verifies IAP receipts; package default `com.steadyshellshock.lettucemakemoney` (env `PLAY_PACKAGE_NAME`) |
| admob | external | AdMob rewarded ads | calls the SSV callback route |

## Edges (from -> to : purpose)

- unity_client -> firebase_auth : sign in, get ID token
- unity_client -> svc_public : HTTPS API calls with Firebase ID token (primary flow)
- admin_panel -> firebase_auth : sign in
- admin_panel -> svc_admin : `/api/{v}/admin/*` calls
- svc_admin -> admin_panel : serves the embedded panel files
- svc_public -> firestore : read/write
- svc_admin -> firestore : read/write
- svc_public -> google_play_api : verify IAP receipt
- admob -> svc_public : `GET /api/{v}/webhooks/admob/ssv` callback
- cloud_build -> svc_public : deploy image
- cloud_build -> svc_admin : deploy same image digest

## Entry points

| path | used by | status |
|---|---|---|
| `internal/cmd/gcp_cloud_run` | `Dockerfile.GCPCloudRun`, `.air.toml`, deploy.py | the deployed server; builds `app.FirebaseContainer`, calls `route.RegisterFirebaseCloudFunctionRoutes` |
| `internal/cmd/api` | `Dockerfile`, `docker-compose.yml` | not deployed by deploy.py; builds `app.Container` (PostgreSQL, Redis, Elasticsearch), calls `route.RegisterRoutes`; Meta payment webhook lives only here |
| `internal/cmd/cronjob` | `Dockerfile.Cronjob` | `main()` is empty |

## Layers inside the deployed server (request flows top to bottom)

1. Entry: `internal/cmd/gcp_cloud_run/main.go` -> `config.LoadConfig()` -> `app.NewFirebaseContainer()` (dependency container, `internal/app/app_firebase_only.go`).
2. Routing: `internal/route/route_firebase.go`, Fiber v3. Route groups are mounted only when their handler is non-nil and config switches allow.
3. Middleware:
   - `clientver.Middleware(cfg.Client.MinVersion)` on the whole `/api/{v}` group: client below min version -> HTTP 426.
   - `FirebaseAuthMw`: verifies Firebase ID token.
   - `auth.RequireSignInProvider(...)`: admin routes only; allowed providers follow `ADMIN_LOGIN_EMAIL`, `ADMIN_LOGIN_GOOGLE`, `ADMIN_ACCEPT_CUSTOM_TOKEN`.
   - `auth.RequireAdmin(auth.FirestoreAdminChecker(...))`: admin role from Firestore `users/{uid}.UserRoles` contains `"admin"`.
   - `userLimiter(n)`: per-user requests/minute, key = uid; `authLimiter(n, onlyFailures)`: per-client-IP. Both in-memory, so limits are per Cloud Run instance.
4. Feature modules, each `handler -> service -> repository`: see "Modules".
5. Shared: `internal/grant` (per-user reward ledger), `internal/item` (item catalog), embedded catalogs.
6. Data/external: Firestore, Firebase Auth, Google Play API, AdMob.

## Modules (`internal/<name>`)

| module | group | purpose | uses grant |
|---|---|---|---|
| quest | progress | quest progress, complete step, catalog from `data/quests.json` | yes |
| save | progress | save snapshot load/sync | yes |
| gem | economy | server-owned gem balance, spend, boosts, ad rewards, warp allowance | yes |
| gacha | economy | pet/accessory draws, pool `data/pool.json`, spends gems | yes |
| iap | economy | store purchase delivery, Google Play verification | yes |
| redeem | economy | redeem codes | yes |
| adssv | economy | AdMob server-side verification callback | no |
| pet | pets | owned-pet list rebuilt from grant ledger; admin changes | yes |
| bond | pets | pets' hearts, story reports, daily visit | yes |
| news | content | news items; dev items visible to admins only | no |
| user | account | email/password login/register, stateless JWT access tokens | no |
| account | account | admin lists: the Users page (Firestore `users` + Firebase Auth links, roles) and the older linked-players list (Firebase Auth) | no |
| apiinfo | content | `/admin/info` and `/admin/catalogs`: build, revision, catalog versions | no |

Cross-module dependencies: `gem` gets a warp gate from `quest`; `gacha` gets a lesson gate from `quest` and spends from the `gem` document; `gem` optionally requires `adssv` verification.

Other packages: `auth`, `clientver`, `config`, `buildinfo` (commit stamped via `-ldflags -X api-library/internal/buildinfo.Commit=<hash>`), `adminui`, `route`, `app`. Present but not wired into the deployed server: `friend`, `presence`, `purchase`, `infrastructure` (Postgres/Redis/ES), `platform/meta`, `pkg/platform_helper/{meta,photon,pico}`, `pkg/ubike-data-adaptor`. `pkg/platform_helper/photon` is not imported anywhere.

## grant ledger (invariants)

- Location: `users/{uid}/private/grants`, one document per user, max 500 grants.
- A grant is created once and is idempotent by ID (e.g. IAP grant ID `iap:<orderId>`).
- The client applies a grant, then reports it claimed with its next save snapshot (`save` module).
- Redeem throttle: 10 failed attempts per hour, counted on the grants document (no Redis).

## Catalogs (embedded, validated at boot)

- `internal/quest/data/quests.json` (from Unity)
- `internal/item/data/items.json`
- `internal/gacha/data/pool.json`
- An invalid catalog fails startup.

## Firestore layout

| path | owner module | client access (firestore.rules) |
|---|---|---|
| `users/{uid}` | user, auth (roles in `UserRoles`) | owner may read; no client writes |
| `users/{uid}/private/quests` | quest | none |
| `users/{uid}/private/save` | save | none |
| `users/{uid}/private/grants` | grant (many modules) | none |
| `users/{uid}/private/gems` | gem | none |
| `users/{uid}/private/gacha` | gacha | none |
| `users/{uid}/private/bond` | bond | none |
| `iapOrders/{orderId}` | iap | none |
| `redeemCodes/*` | redeem | none |
| `news/*` | news | none |
| `adSsv/*` | adssv | none |

All writes go through Cloud Run with the Admin SDK, which bypasses security rules.

## HTTP routes (deployed server)

`{v}` = `app.version` (config default `v99`). Auth column: `fb` = `FirebaseAuthMw`; `admin` = `RequireAdmin`; `-` = none.

| method | path | auth | limit/min | handler |
|---|---|---|---|---|
| GET | `/version` | - | - | status, commit, min/latest client version |
| POST | `/api/{v}/auth/login` | - | 10 per IP (failures only) | user.LoginEmailPassword |
| POST | `/api/{v}/auth/register` | - | 5 per IP | user.RegisterEmailPassword (only if `app.register_enabled`) |
| GET | `/api/{v}/quests/progress` | fb | - | quest |
| POST | `/api/{v}/quests/complete-step` | fb | - | quest |
| POST | `/api/{v}/quests/admin/reset` | fb+admin | - | quest (own progress) |
| GET | `/api/{v}/news` | fb | - | news |
| GET | `/api/{v}/save/load` | fb | - | save |
| POST | `/api/{v}/save/sync` | fb | - | save |
| POST | `/api/{v}/save/admin/reset` | fb+admin | - | save (own snapshot) |
| POST | `/api/{v}/redeem/use` | fb | - | redeem |
| GET/POST | `/api/{v}/redeem/admin/codes` | fb+admin | - | redeem list/create |
| POST | `/api/{v}/redeem/admin/codes/disable` | fb+admin | - | redeem |
| GET | `/api/{v}/gems` | fb | 60 | gem state |
| POST | `/api/{v}/gems/spend` | fb | 20 | gem |
| POST | `/api/{v}/gems/boost/consume` | fb | 30 | gem |
| POST | `/api/{v}/ads/reward` | fb | 30 | gem.AdReward |
| GET | `/api/{v}/webhooks/admob/ssv` | - (signature) | - | adssv (only if `ads.ssv_ad_units` set) |
| POST | `/api/{v}/iap/purchase` | fb | 10 | iap |
| GET | `/api/{v}/gacha` | fb | 60 | gacha state |
| POST | `/api/{v}/gacha/draw` | fb | 20 | gacha |
| POST | `/api/{v}/gacha/admin/free` | fb+admin | - | gacha |
| GET | `/api/{v}/pets` | fb | 60 | pet |
| POST | `/api/{v}/pets/admin/change` | fb+admin | 30 | pet (own pets) |
| GET | `/api/{v}/bond` | fb | 60 | bond (503 if `bond.enabled=false`) |
| POST | `/api/{v}/bond/report` | fb | 60 | bond |
| POST | `/api/{v}/bond/visit` | fb | 10 | bond (once per account per server day) |
| POST | `/api/{v}/bond/admin/set` | fb+admin | 30 | bond (own pets) |

Admin routes, mounted only when `admin.enabled=true`. Group `/api/{v}/admin` middleware: `FirebaseAuthMw` + `RequireSignInProvider` + `RequireAdmin`.

| method | path | handler |
|---|---|---|
| POST | `/api/{v}/admin/register` | public, 5/min per IP; needs `admin.register_email` and `admin.login_email`; creates sign-in account only, no role |
| GET | `/api/{v}/admin/me` | uid + sign-in provider |
| GET | `/api/{v}/admin/info` | apiinfo |
| GET | `/api/{v}/admin/catalogs` | apiinfo |
| GET | `/api/{v}/admin/quests/catalog` | quest |
| GET/PUT | `/api/{v}/admin/quests/progress` | quest (any uid) |
| POST | `/api/{v}/admin/quests/progress/reset` | quest |
| POST | `/api/{v}/admin/quests/reset` | quest (whole user) |
| GET/POST | `/api/{v}/admin/news` | news list/save |
| POST | `/api/{v}/admin/news/delete` | news |
| GET | `/api/{v}/admin/gems/user` | gem |
| POST | `/api/{v}/admin/gems/gift` | gem, 30/min |
| GET | `/api/{v}/admin/iap/orders` | iap |
| GET | `/api/{v}/admin/accounts` | account, 30/min |
| GET | `/api/{v}/admin/users` | account: every `users` document with its Firebase Auth links and roles; `?pageToken=&pageSize=&search=&role=&registered=true`, 30/min |
| PUT | `/api/{v}/admin/users/{uid}` | account: replace `UserRoles` (known roles only; not your own admin role), 30/min |
| GET/PUT | `/api/{v}/admin/bond` | bond (any uid), PUT 30/min |
| GET | `/api/{v}/admin/pets/user` | pet |
| POST | `/api/{v}/admin/pets/change` | pet, 30/min |

Embedded panel: served at `/admin`, `/admin/*` and `/admin/config.json` (root path, not under `/api/{v}`) when `admin.panel_enabled=true` (needs `ADMIN_WEB_API_KEY`, `ADMIN_WEB_AUTH_DOMAIN`, `ADMIN_WEB_APP_ID`).

## Configuration

- Load order: `config.yaml`, then `config.local.yaml` (merged), then environment variables.
- Env mapping (viper `AutomaticEnv`, `.` -> `_`): key `admin.enabled` -> env `ADMIN_ENABLED`; `client.min_version` -> `CLIENT_MIN_VERSION`.
- `config.yaml` holds development values only. Do not copy its secrets into other places.

| key / env | default | effect |
|---|---|---|
| `app.version` | `v99` | API path prefix `/api/{v}` |
| `app.register_enabled` | true | mounts `/auth/register` |
| `app.allow_dev_session_key` | - | local runs only: allow the public dev session key |
| `CLIENT_MIN_VERSION` | `1.0` | below -> 426 on every `/api/{v}` call |
| `CLIENT_LATEST_VERSION` | empty | shown by `/version` |
| `ADS_SSV_AD_UNITS` | empty | non-empty mounts the AdMob SSV callback |
| `ADS_REQUIRE_SSV` | false | `/ads/reward` pays only after the SSV callback |
| `BOND_ENABLED` | true | false -> bond player routes return 503 |
| `ADMIN_ENABLED` | false | mounts `/api/{v}/admin/*` |
| `ADMIN_PANEL_ENABLED` | false | serves the panel (needs `ADMIN_ENABLED`) |
| `ADMIN_REGISTER_EMAIL` | false | mounts `/admin/register` |
| `ADMIN_LOGIN_EMAIL` | true | admin accepts email/password sign-in |
| `ADMIN_LOGIN_GOOGLE` | false | admin accepts Google sign-in |
| `ADMIN_ACCEPT_CUSTOM_TOKEN` | false | admin accepts custom-token sessions |
| `firebase.use_firestore` | true | without it no game routes are mounted |
| `firebase.use_storage` | false | Cloud Storage bucket handle |
| `SESSION_SECRET_KEY` | public dev key | if left at the dev key, email login (`user` module) is OFF |
| `PLAY_PACKAGE_NAME` | `com.steadyshellshock.lettucemakemoney` | Google Play package for IAP verification |

## Deployment

- `python deploy.py public`: `gcloud builds submit --config cloudbuild.yaml`, then deploy service `api-library` with `ADMIN_*` forced off.
- `python deploy.py admin`: never builds; deploys the digest that `:latest` points to now, as `api-library-admin`. Env vars are merged (`--update-env-vars`): only vars set in the shell are written. `ADMIN_WEB_*` are written only when the service has no value yet, unless `ADMIN_WEB_OVERWRITE=true`.
- `python deploy.py all`: public, then admin.
- Deploy by digest, not the bare `:latest` tag: Cloud Run can re-serve the old digest.
- Runtime service account: `api-runtime@additive-idle-simulation.iam.gserviceaccount.com`.
- Image build (`Dockerfile.GCPCloudRun`): node:22 builds the panel -> golang:1.26.9 builds `/app/cloud-run` with the commit stamped -> alpine runtime with `config.yaml`.

## Rules for changes

- Publish the new Unity client before raising `CLIENT_MIN_VERSION`, or every player is blocked with nothing to update to.
- Turn on `ADS_REQUIRE_SSV` only after the client that sets the SSV options is downloadable.
- A Firestore path under `users/{uid}/private/` is server-only; keep the rules denying client access.
- Grant IDs must stay unique and stable: they make redeems and IAP deliveries idempotent.
- Changing a DTO, an endpoint or a catalog version needs a matching change in the Unity repo.
- Git: branch `master`, conventional commits (`feat(scope): ...`), commit only when asked.
