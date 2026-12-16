# api-library Project Structure Documentation

## Overview
This is the Go backend for the Unity game "Lettuce Make Money" (LMM). The project uses Fiber v3 for the web framework and Firestore on Cloud Run for hosting. It includes a game API, admin API, and an embedded Vue admin panel.

## Directory Structure

### Root Directory (`api-library/`)
- **api-library/**: Main project directory
- **api-library/.git/**: Git repository metadata
- **api-library/.gitignore**: Files to exclude from version control
- **api-library/CLAUDE.md**: Documentation for Claude (this file)
- **api-library/Dockerfile**: Main Dockerfile for building the application
- **api-library/Dockerfile.Cronjob**: Dockerfile for cron jobs
- **api-library/Dockerfile.GCPCloudRun**: Dockerfile for GCP Cloud Run deployment
- **api-library/LICENSE**: Project license
- **api-library/Makefile**: Build automation commands
- **api-library/README.md**: Project README
- **api-library/deploy.py**: Python deployment script for Cloud Run
- **api-library/dev.py**: Development server script with live reload
- **api-library/dev.bat/.sh**: Windows/macOS/Linux development launchers
- **api-library/deploy*.bat/.sh**: Deployment launchers

### Key Directories

#### `api-library/admin/`
- **Frontend Vue.js application** (admin panel)
- Contains `public/`, `scripts/`, and `src/` directories
- Built to `dist/` folder under `internal/adminui/`

#### `api-library/internal/`
- **Core application code** organized by feature domains
- **adminui/**: Admin panel backend (Go)
- **app/**: Main application entry point and core logic
- **config/**: Configuration management
- **cmd/**: Command-line entry points (api, cronjob, gcp_cloud_run)
- **infrastructure/**: Database and external service integrations
- **route/**: HTTP route handlers
- **quest/**: Quest catalog and game logic
- **Other domains**: account, auth, bond, gem, iap, purchase, etc.

#### `api-library/pkg/`
- **Reusable packages** shared across domains
- **platform_helper/**: Platform-specific utilities
- **session/**: Session management
- **totphelper/**: Time-based One-Time Password helper
- **validator/**: Input validation utilities

#### `api-library/docs/`
- **Documentation files** including architecture diagrams
- Currently contains `api-library-architecture.html`

#### `api-library/dev/` (via dev.py)
- Development environment with live reload using `air`
- Enables admin API and panel by default
- Uses Firebase admin SDK credentials

#### `api-library/deploy/` (via deploy.py)
- **Public API deployment**: Game API only (no admin routes)
- **Admin deployment**: Game API + admin routes (same image digest)
- **All deployment**: Both services (public + admin) in one build

### Environment Variables
- **ADMIN_ENABLED**: Enable admin API routes
- **ADMIN_PANEL_ENABLED**: Enable embedded admin panel
- **CLIENT_MIN_VERSION**: Force client update requirement
- **CLIENT_LATEST_VERSION**: Latest client version shown
- **ADS_SSV_* variables**: AdMob server-side verification
- **Firebase config variables**: Admin panel authentication

## API Structure

### Main Entry Point
- `internal/cmd/api/main.go`: Application entry point
- Uses Fiber framework for HTTP routing

### Key Domains
- **app**: Core application logic
- **config**: Configuration management
- **infrastructure**: External service integrations (Postgres, Redis, Elasticsearch)
- **route**: HTTP route handlers
- **quest**: Game quest catalog and logic
- **admin**: Admin API endpoints and panel management

## Testing and Build

### Build Commands
- `make check`: Build and vet the codebase
- `make test`: Run all tests
- `make deploy`: Deploy public API only
- `make deploy-admin`: Deploy admin API (requires prior `make deploy`)
- `make deploy-all`: Deploy both public and admin APIs

### Testing
- `go test -v ./...`: Run all tests with verbose output
- Tests are organized by domain (quest, admin, etc.)

## Key Relationships

- **Unity Client**: Located in `../Additive-Idle-Simulation`
- **Quest Catalog**: Exported from Unity to `internal/quest/data/quests.json`
- **Admin Panel**: Embedded Vue.js app served from `admin/` directory
- **Same Image**: Public and admin services use the same Docker image digest

## Important Files to Understand First
1. `config.yaml` - Application configuration
2. `deploy.py` - Deployment workflow
3. `dev.py` - Development workflow
4. `internal/app/app.go` - Main application entry
5. `internal/route/route.go` - Main route definitions
6. `internal/quest/catalog.go` - Quest catalog management

This documentation provides a comprehensive overview of the api-library project structure for other AIs to understand the codebase.