# API Structure Analysis - Dev vs Prod

This document analyzes the API structure of the `api-library` project to help other AI systems understand the development and production environments.

## Overview

The API is a Go Fiber v3 web service with the following key characteristics:

1. **Versioned Endpoints**: All API routes are under `/api/<version>` (e.g., `/api/v99`)
2. **Two Main Environments**:
   - **Public API**: Game API only (no admin routes)
   - **Admin API**: Game API + admin routes + embedded panel
3. **Same Docker Image**: Public and admin services use the same Docker image digest, differing only in configuration

## Directory Structure

Based on `PROJECT_STRUCTURE.md` and code analysis:

```
api-library/
├── admin/                     # Frontend Vue.js application (admin panel)
├── internal/                  # Core application code organized by feature domains
│   ├── app/                   # Main application entry point and core logic
│   ├── config/                # Configuration management
│   ├── cmd/                   # Command-line entry points (api, cronjob, gcp_cloud_run)
│   ├── infrastructure/          # Database and external service integrations
│   ├── route/                 # HTTP route handlers
│   ├── quest/                 # Quest catalog and game logic
│   └── Other domains: account, auth, bond, gem, iap, purchase, etc.
├── pkg/                       # Reusable packages shared across domains
│   ├── platform_helper/
│   ├── session/
│   ├── totphelper/
│   └── validator/
├── docs/                      # Documentation files
├── deploy.py                  # Deployment workflow (public, admin, all)
├── dev.py                     # Development server with live reload (admin API and panel on)
└── config.yaml                # Application configuration
```

## API Structure Details

### Main Entry Point
- `internal/cmd/api/main.go`: Application entry point using Fiber framework
- Uses `/api/<version>` path prefix based on `config.App.Version`

### Key Domains
1. **app**: Core application logic
2. **config**: Configuration management (env vars, feature flags)
3. **infrastructure**: External service integrations (Postgres, Redis, Elasticsearch)
4. **route**: HTTP route handlers (organized by feature)
5. **quest**: Game quest catalog and logic
6. **admin**: Admin API endpoints and panel management

### Authentication & Authorization

| Environment | Authentication | Authorization | Notes |
|-------------|----------------|---------------|-------|
| **Public API** | Firebase ID token (email/password, Google, custom token) | No admin role required | All routes are public (except healthz) |
| **Admin API** | Firebase ID token + admin role | Admin role required | Requires `ADMIN_ENABLED=true` |
| **Admin Panel** | Firebase ID token + admin role | Admin role required | Embedded Vue.js app at `/admin` |

### Route Organization

**Public Routes** (`/api/<version>`):
- User authentication (`/auth`)
- Game features (quests, gems, pets, etc.)
- News, save states, redeem codes
- Public webhooks (AdMob SSV)

**Admin Routes** (`/api/<version>/admin`):
- Admin registration (`/admin/register`)
- User management (`/accounts`)
- Quest management (`/quests`)
- News management (`/news`)
- Gem/bond/pet management
- Panel information (`/me`, `/info`, `/catalogs`)

### Development vs Production

**Development Environment** (`dev.py`):
- Runs locally with `air` (live reload)
- Admin API and panel enabled by default
- Configuration:
  - `ADMIN_ENABLED=true`
  - `ADMIN_PANEL_ENABLED=true`
  - Uses Firebase admin SDK credentials from `additive-idle-simulation-firebase-adminsdk-fbsvc-ac30a17c67.json`

**Production Environment**:
- **Public Service**: `ADMIN_ENABLED=false`, `ADMIN_PANEL_ENABLED=false` (default)
- **Admin Service**: `ADMIN_ENABLED=true`, `ADMIN_PANEL_ENABLED=true` (when enabled)
- Configuration is set via environment variables during deployment
- Same Docker image used for both services

### Deployment Differences

**Public Deployment** (`make deploy` or `python deploy.py public`):
- Deploys only the game API
- No admin routes enabled
- `ADMIN_ENABLED=false`, `ADMIN_PANEL_ENABLED=false`

**Admin Deployment** (`make deploy-admin` or `python deploy.py admin`):
- Deploys same image but enables admin routes
- `ADMIN_ENABLED=true` (and optionally `ADMIN_PANEL_ENABLED=true`)
- Requires additional environment variables for panel configuration

### Key Configuration Files

1. **config.yaml**: Main application configuration
   - Controls `ADMIN_ENABLED`, `ADMIN_PANEL_ENABLED`, `CLIENT_MIN_VERSION`, etc.
   - Development defaults: admin features enabled

2. **deploy.py**: Deployment workflow
   - `public`: Deploys game API only
   - `admin`: Deploys game API + admin routes
   - `all`: Deploys both services

3. **dev.py**: Development server
   - Automatically enables admin API and panel
   - Uses live reload with `air`

## Summary

- **Dev Environment**: Admin API and panel enabled by default, local development with live reload
- **Prod Environment**: 
  - Public service: Admin features disabled by default
  - Admin service: Enabled via configuration (ADMIN_ENABLED=true)
- **Same Codebase**: Both environments use the same Docker image and codebase
- **Configuration-driven**: Differences are controlled by environment variables, not code changes

This structure allows for easy transition between development and production while maintaining consistency in the codebase.