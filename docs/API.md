# API routes

Generated from the registered routes by `make api-doc`; do not edit by hand (a test fails when this file is stale). A searchable version is in [API.html](API.html).

- **Who**: `public` needs nothing; `token` needs a Firebase ID token; `admin` also needs the `admin` role in `users/{uid}.UserRoles`.
- **Service**: `both` is on the public service and the admin service (same image); `admin service` only when `ADMIN_ENABLED=true`.
- **Limit**: a per-player (or per-IP) rate limiter is in the chain. The numbers are in `internal/route/route_firebase.go`.
- Routes behind a missing handler or a switch (`bond.enabled`, `ADS_SSV_AD_UNITS`, `ADMIN_REGISTER_EMAIL`, `app.register_enabled`) are listed as if the switch were on.
- The request and response shapes are the Go types in each package's `model.go`; the Unity client mirrors them in its `DTO` classes.

## admin

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| GET | `/api/<version>/admin/accounts` | admin | admin service | yes | `account.Handler.AdminList` |
| GET | `/api/<version>/admin/bond` | admin | admin service |  | `bond.Handler.AdminGet` |
| PUT | `/api/<version>/admin/bond` | admin | admin service | yes | `bond.Handler.AdminSet` |
| GET | `/api/<version>/admin/catalogs` | admin | admin service |  | `apiinfo.CatalogsHandler.Get` |
| POST | `/api/<version>/admin/gems/gift` | admin | admin service | yes | `gem.Handler.AdminGift` |
| GET | `/api/<version>/admin/gems/user` | admin | admin service |  | `gem.Handler.AdminUser` |
| GET | `/api/<version>/admin/iap/orders` | admin | admin service |  | `iap.Handler.AdminOrders` |
| GET | `/api/<version>/admin/info` | admin | admin service |  | `apiinfo.Handler.Get` |
| GET | `/api/<version>/admin/me` | admin | admin service |  | `(inline handler)` |
| GET | `/api/<version>/admin/news` | admin | admin service |  | `news.Handler.AdminList` |
| POST | `/api/<version>/admin/news` | admin | admin service |  | `news.Handler.AdminSave` |
| POST | `/api/<version>/admin/news/delete` | admin | admin service |  | `news.Handler.AdminDelete` |
| POST | `/api/<version>/admin/pets/change` | admin | admin service | yes | `pet.AdminHandler.AdminChange` |
| GET | `/api/<version>/admin/pets/user` | admin | admin service |  | `pet.AdminHandler.AdminUser` |
| GET | `/api/<version>/admin/quests/catalog` | admin | admin service |  | `quest.Handler.AdminCatalog` |
| GET | `/api/<version>/admin/quests/progress` | admin | admin service |  | `quest.Handler.AdminGet` |
| PUT | `/api/<version>/admin/quests/progress` | admin | admin service |  | `quest.Handler.AdminSet` |
| POST | `/api/<version>/admin/quests/progress/reset` | admin | admin service |  | `quest.Handler.AdminResetQuest` |
| POST | `/api/<version>/admin/quests/reset` | admin | admin service |  | `quest.Handler.AdminResetUser` |
| POST | `/api/<version>/admin/register` | public | admin service | yes | `(inline handler)` |
| GET | `/api/<version>/admin/users` | admin | admin service | yes | `account.UsersHandler.AdminList` |
| PUT | `/api/<version>/admin/users/:uid` | admin | admin service | yes | `account.UsersHandler.AdminSetRoles` |

## ads

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| POST | `/api/<version>/ads/reward` | token | both | yes | `gem.Handler.AdReward` |

## auth

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| POST | `/api/<version>/auth/login` | public | both | yes | `user.Handler.LoginEmailPassword` |
| POST | `/api/<version>/auth/register` | public | both | yes | `user.Handler.RegisterEmailPassword` |

## bond

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| GET | `/api/<version>/bond` | token | both | yes | `bond.Handler.State` |
| POST | `/api/<version>/bond/admin/set` | admin | both | yes | `bond.Handler.SelfSet` |
| POST | `/api/<version>/bond/report` | token | both | yes | `bond.Handler.Report` |
| POST | `/api/<version>/bond/visit` | token | both | yes | `bond.Handler.Visit` |

## gacha

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| GET | `/api/<version>/gacha/` | token | both | yes | `gacha.Handler.State` |
| POST | `/api/<version>/gacha/admin/free` | admin | both |  | `gacha.Handler.AdminFree` |
| POST | `/api/<version>/gacha/draw` | token | both | yes | `gacha.Handler.Draw` |

## gems

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| GET | `/api/<version>/gems/` | token | both | yes | `gem.Handler.State` |
| POST | `/api/<version>/gems/boost/consume` | token | both | yes | `gem.Handler.ConsumeBoost` |
| POST | `/api/<version>/gems/spend` | token | both | yes | `gem.Handler.Spend` |

## iap

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| POST | `/api/<version>/iap/purchase` | token | both | yes | `iap.Handler.Purchase` |

## news

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| GET | `/api/<version>/news` | token | both |  | `news.Handler.List` |

## pets

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| GET | `/api/<version>/pets` | token | both | yes | `pet.Handler.List` |
| POST | `/api/<version>/pets/admin/change` | admin | both | yes | `pet.AdminHandler.SelfChange` |

## quests

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| POST | `/api/<version>/quests/admin/reset` | admin | both |  | `quest.Handler.Reset` |
| POST | `/api/<version>/quests/complete-step` | token | both |  | `quest.Handler.CompleteStep` |
| GET | `/api/<version>/quests/progress` | token | both |  | `quest.Handler.GetProgress` |

## redeem

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| GET | `/api/<version>/redeem/admin/codes` | admin | both |  | `redeem.Handler.ListCodes` |
| POST | `/api/<version>/redeem/admin/codes` | admin | both |  | `redeem.Handler.CreateCode` |
| POST | `/api/<version>/redeem/admin/codes/disable` | admin | both |  | `redeem.Handler.SetDisabled` |
| POST | `/api/<version>/redeem/use` | token | both |  | `redeem.Handler.Use` |

## save

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| POST | `/api/<version>/save/admin/reset` | admin | both |  | `save.Handler.Reset` |
| GET | `/api/<version>/save/load` | token | both |  | `save.Handler.Load` |
| POST | `/api/<version>/save/sync` | token | both |  | `save.Handler.Sync` |

## service

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| GET | `/version` | public | both |  | `(inline handler)` |

## webhooks

| Method | Path | Who | Service | Limit | Handler |
|---|---|---|---|---|---|
| GET | `/api/<version>/webhooks/admob/ssv` | public | both |  | `adssv.Handler.Callback` |

