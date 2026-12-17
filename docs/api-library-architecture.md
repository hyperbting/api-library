# api-library 系統架構

Unity 遊戲《Lettuce Make Money》的 Go 後端。技術組合是 Fiber v3 + Firestore，部署在 Google Cloud Run。

同一個映像檔部署成兩個服務：

- **公開服務** `api-library`：給玩家用的遊戲 API。
- **admin 服務** `api-library-admin`：多了 `/admin` API 與內嵌的管理後台。

## 快速資訊

| 項目 | 內容 |
|---|---|
| Repo | `github.com/hyperbting/api-library`，分支 `master` |
| 本文依據 | commit `0545b1c`（2026-12-15） |
| 配對專案 | Unity 用戶端 `../Additive-Idle-Simulation` |
| 檢查與測試 | `make check`、`make test` |
| 本機執行 | `python dev.py`（用 `air` 即時重載） |
| 部署 | `python deploy.py public`、`python deploy.py admin`、`python deploy.py all` |
| GCP 專案 | `additive-idle-simulation`，區域 `us-central1` |
| 維護者 | 【待確認】 |

## 1. 部署與外部系統

![api-library 部署與外部系統](diagrams/api-library-deploy.png)

*圖 1：用戶端先向 Firebase Auth 登入，再帶 ID token 呼叫 Cloud Run。兩個服務都讀寫 Firestore。*

### 元件

| 元件 | 類型 | 說明 |
|---|---|---|
| Unity 遊戲用戶端 | 用戶端 | 《Lettuce Make Money》。登入後呼叫公開服務。 |
| 管理後台 | 用戶端 | Vue 3 + PrimeVue + Vite。打包進 admin 服務的執行檔。 |
| Firebase Auth | 外部服務 | 發 ID token。管理後台可用 email 或 Google 登入。 |
| `api-library` | Cloud Run | 公開服務，只有遊戲 API。 |
| `api-library-admin` | Cloud Run | 遊戲 API + `/admin` API + 管理後台。 |
| Cloud Build | 建置 | 依 `cloudbuild.yaml` 用 `Dockerfile.GCPCloudRun` 建置映像檔。 |
| Firestore | 資料庫 | 所有玩家資料。私有資料在 `users/{uid}/private/*`。 |
| Google Play API | 外部服務 | 公開服務用它驗證儲值收據。 |
| AdMob | 外部服務 | 廣告看完後呼叫 SSV 回呼，證明獎勵有效。 |

### 一個映像檔，兩個服務

- `python deploy.py public`：用 Cloud Build 建置映像檔，再部署 `api-library`。這個服務強制關閉所有 `ADMIN_*`。
- `python deploy.py admin`：不重新建置，用同一個 digest 部署 `api-library-admin`。這個服務多了 `/admin` API 與管理後台。
- `python deploy.py all`：先 `public`，再 `admin`。
- 建置時，管理後台打包進 Go 執行檔（`internal/adminui/dist`）。

### 強制更新與登入

- 用戶端啟動時讀 `GET /version`。版本低於 `CLIENT_MIN_VERSION` 時，每個 API 都回 426。
- 遊戲 API 驗證 Firebase ID token。例外：`/version`、`/api/{v}/auth/*` 與 AdMob 回呼 `/api/{v}/webhooks/admob/ssv`。
- admin 身分依 Firestore `users/{uid}.UserRoles` 判斷。
- 限流計數存在記憶體。有多個執行個體時，上限按每個執行個體分別計算。

> **警告**：先發布新版用戶端，再調高 `CLIENT_MIN_VERSION`。順序反過來，所有玩家都會被擋住，而且沒有新版可以更新。

### 與 Unity 專案的約定

- 任務型錄從 Unity 資產匯出成 `internal/quest/data/quests.json`。
- 改 DTO、端點或任務型錄版本時，必須同時改兩個專案。
- Unity 的 `Tools/publish_build.py` 用 custom token 呼叫 admin 服務的新聞 API。admin 服務必須設定 `ADMIN_ACCEPT_CUSTOM_TOKEN=true`。

## 2. 程式內部分層

![api-library 程式內部分層](diagrams/api-library-layers.png)

*圖 2：請求從上往下經過 6 層。每個功能模組內部都是 handler → service → repository 三層。*

| 層 | 名稱 | 內容 | 程式位置 |
|---|---|---|---|
| L1 | 進入點 · 啟動 | `cmd/gcp_cloud_run` 載入 `config.yaml` 與環境變數，建立 `app.FirebaseContainer`。 | `internal/cmd`、`internal/app` |
| L2 | HTTP 路由 | Fiber v3。依設定開關掛上 `/version`、`/api/{v}/*`、`/api/{v}/admin/*` 與管理後台。 | `internal/route` |
| L3 | 中介層 | 版本檢查（`clientver`，回 426）、`FirebaseAuthMw`、`RequireSignInProvider`、`RequireAdmin`、限流。 | `internal/auth`、`internal/clientver` |
| L4 | 功能模組 | 13 個模組，分成 4 組（見下表）。 | `internal/<module>` |
| L5 | 共用模型 · 型錄 | `grant` 獎勵帳本、`item` 型錄、內嵌的 `quests.json`、`items.json`、`pool.json`。 | `internal/grant`、`internal/item` |
| L6 | 資料 · 外部服務 | Firestore、Firebase Auth、Google Play API、AdMob SSV。Cloud Run 上沒有 Redis，狀態都在 Firestore。 | — |

### 功能模組

| 分組 | 模組 |
|---|---|
| 進度 | `quest`、`save` |
| 經濟 | `gem`、`gacha`、`iap`、`redeem`、`adssv` |
| 寵物 | `pet`、`bond` |
| 內容 · 帳號 | `news`、`user`、`account`、`apiinfo` |

### 共用 grant 帳本的模組

- `quest`、`save`、`gem`、`gacha`、`iap`、`redeem`、`pet`、`bond` 都引用 `internal/grant` 的獎勵帳本。
- grant 帳本以 ID 去重，每筆獎勵只發一次。用戶端套用獎勵後，隨下一次存檔回報已領取。
- 帳本存在 `users/{uid}/private/grants`，每位玩家一份文件。
- Firestore 安全規則禁止用戶端存取 `users/{uid}/private/*`。

### 啟動時驗證的型錄

- 任務、道具、扭蛋池都以 JSON 內嵌在執行檔裡。
- 服務啟動時驗證型錄。格式錯誤時，服務無法啟動。
- admin 服務的 `/admin/info` 與 `/admin/catalogs` 會回報目前的型錄版本。

## 3. deploy.py 不部署的進入點

- `internal/cmd/api`：另一個伺服器進入點，使用 PostgreSQL、Redis、Elasticsearch。`Dockerfile` 與 `docker-compose.yml` 使用它，`deploy.py` 不部署它。
- Meta 付款 webhook（`pkg/platform_helper/meta`）只掛在這個進入點。
- Photon helper（`pkg/platform_helper/photon`）目前沒有程式引用。
- `internal/cmd/cronjob` 的 `main()` 目前是空的。

## 本文用語表

| 本文用詞 | 意思 |
|---|---|
| 公開服務 | Cloud Run 服務 `api-library`，給玩家用 |
| admin 服務 | Cloud Run 服務 `api-library-admin`，多了 `/admin` API 與管理後台 |
| 管理後台 | 內嵌在 admin 服務的 Vue 網頁 |
| 用戶端 | Unity 遊戲 App |
| 映像檔 | 容器映像檔（container image） |
| 型錄 | 內嵌在執行檔裡的 JSON 資料表（catalog） |
| grant 帳本 | 每位玩家的獎勵發放紀錄（`internal/grant`） |
| 限流 | 每分鐘請求次數上限（rate limit） |

圖片原始檔：同資料夾的 `api-library-architecture.html`。兩張 PNG 從該檔匯出。
