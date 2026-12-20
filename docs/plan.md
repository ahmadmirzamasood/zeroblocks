# Engineering Plan — ZeroBlocks

**Stack:** Go 1.23+ (`CGO_ENABLED=0`) • SQLite WAL (`modernc.org/sqlite`) + PostgreSQL (`pgx/v5`) • React 19 + TypeScript + Vite + Tailwind (`//go:embed`) • `wazero` WASM

---

## 1. System Architecture

- **Single Static Binary:** Go HTTP server (`chi`) with embedded DB migrations, embedded admin SPA (`web/admin/dist`), and default themes.
- **Canonical JSON Layout Tree:** Pages, posts, and templates store structured JSON blocks rendered server-side to HTML via Go `html/template` with per-page HTML caching and automatic invalidation.
- **Dual Database Support:** Default embedded SQLite (WAL mode, `foreign_keys=ON`, `busy_timeout=5000`); optional PostgreSQL via `DATABASE_URL`. String ULID/UUID primary keys and UTC timestamps across all tables.
- **Storage & Cloud Interfaces (V1):** Local filesystem by default; optional Cloudflare R2 / CDN Purge / Turnstile / `cloudflared` behind `StorageProvider`, `CachePurger`, and `CaptchaProvider` interfaces.
- **Sandboxed Extensions:** Pure-Go `wazero` WASM runtime with capability manifests (`plugin.json`), memory limits, and execution timeouts, plus `HMAC-SHA256` outgoing webhooks.

### Repository Layout

```text
zeroblocks/
├── cmd/zeroblocks/         # CLI entrypoint (serve, migrate, backup, export, version)
├── internal/
│   ├── auth/               # argon2id, sessions, CSRF, rate limit, RBAC, TOTP 2FA, API tokens
│   ├── config/             # Env vars, flags, data-dir resolution
│   ├── db/                 # SQLite/Postgres drivers, embedded migrations, queries
│   ├── content/            # Posts, pages, revisions, scheduler, taxonomies, menus, SEO
│   ├── media/              # Magic-byte validation, WebP resizing, Local/R2 storage
│   ├── themes/             # theme.json loader, custom blocks, SSR HTML renderer & cache
│   ├── plugins/            # wazero WASM runtime, permissions, hooks, webhooks
│   ├── importer/           # Streaming WXR XML importer & 301 redirect builder
│   ├── settings/           # Typed settings store, encrypted secrets, backup/restore
│   └── server/             # chi router, REST API, middleware, static embed
├── web/admin/              # React + TypeScript + Tailwind + Tiptap + Puck SPA
├── themes/                 # Default themes (journal, foundry, frame)
├── deploy/                 # Dockerfile, docker-compose.yml, Caddyfile, install scripts
├── .github/workflows/      # ci.yml (PR checks) and release.yml (GoReleaser)
├── .goreleaser.yml         # Cross-platform static builds & container images
└── AGENTS.md               # Repository engineering rules
```

---

## 2. Tech Stack

| Layer | Technology |
| :--- | :--- |
| Backend | Go 1.23+, `chi` router, `html/template`, `bluemonday` |
| Database | SQLite WAL (`modernc.org/sqlite`), PostgreSQL (`pgx/v5`), embedded migrations (`goose`) |
| Admin SPA | React 19, TypeScript (strict), Vite, Tailwind CSS |
| Editors | Tiptap (ProseMirror JSON) + Puck (isolated `iframe` visual layout editor) |
| Plugins | `wazero` (pure-Go WebAssembly) |
| Auth | `argon2id`, SHA-256 hashed DB sessions, `HttpOnly`/`SameSite=Lax` cookies, TOTP 2FA |
| Storage / Edge | Local FS + S3-compatible client (Cloudflare R2), Cloudflare Cache Purge API, Turnstile |
| Build / Release | Multi-stage Docker, GoReleaser (`CGO_ENABLED=0`), GitHub Actions CI |

---

## 3. Core Database Schema

| Table | Key Columns |
| :--- | :--- |
| `users` | `id`, `username`, `email`, `password_hash`, `role`, `display_name`, `bio`, `avatar_media_id`, `totp_secret_enc`, `social_json` |
| `sessions` | `id`, `user_id`, `token_hash`, `ip`, `user_agent`, `expires_at` |
| `api_tokens` | `id`, `user_id`, `name`, `token_hash`, `scopes_json`, `last_used_at` |
| `contents` | `id`, `type`, `slug`, `title`, `excerpt`, `status`, `author_id`, `editor_mode`, `layout_json`, `html_cache`, `seo_json`, `featured_media_id`, `published_at` |
| `content_revisions` | `id`, `content_id`, `author_id`, `title`, `layout_json`, `created_at` |
| `terms`, `content_terms` | `id`, `taxonomy`, `slug`, `name`, `parent_id`, `description` |
| `media` | `id`, `filename`, `storage_key`, `storage_driver`, `mime_type`, `size_bytes`, `width`, `height`, `alt_text`, `variants_json`, `uploader_id` |
| `templates` | `id`, `theme_slug`, `slot`, `name`, `layout_json`, `rules_json`, `is_active` |
| `menus` | `id`, `location`, `name`, `items_json` |
| `settings` | `key`, `value_json`, `group`, `updated_at` |
| `plugins` | `id`, `slug`, `version`, `enabled`, `permissions_json`, `config_json` |
| `redirects` | `id`, `source_path`, `target_url`, `status_code`, `hit_count` |
| `audit_logs` | `id`, `actor_id`, `action`, `resource_type`, `resource_id`, `meta_json`, `ip` |

---

## 4. Phased Delivery Plan

| Phase | Milestone | Exit Criteria |
| :--- | :--- | :--- |
| **Phase 0** | Repository Bootstrap & CI | Public `zeroblocks` repo, `main` protection, CI green, `/api/health` responding, single static binary builds with embedded admin placeholder. |
| **Phase 1** | Config, DB, Setup, Auth & Admin Shell | SQLite WAL + embedded migrations working; `/setup` creates admin and auto-locks; RBAC, CSRF, rate limiting, profiles, API tokens, and settings tabs pass tests. |
| **Phase 2** | Content Engine & Media Library | Posts/Pages CRUD, 30s publish scheduler, revisions restore, taxonomies, menus, Tiptap editor, magic-byte/WebP Media Library (Local + R2), sitemap/RSS/robots. |
| **Phase 3** | Themes & Visual Layout Editor | `theme.json` + custom `block.json`/`render.html` SSR renderer with cache invalidation; Puck `iframe` visual editor; global templates; 3 starter themes (`journal`, `foundry`, `frame`). |
| **Phase 4** | XML Importer | Streaming WXR `.xml` dry-run + transactional import, `bluemonday` sanitization, SSRF-safe media download + URL rewrite, `301` redirects, import report UI. |
| **Phase 5** | WASM Plugins, Webhooks & R2 Backups | `wazero` plugin sandbox with capability & timeout enforcement, HMAC webhooks, `.zip` backups + R2 retention pruning + `/setup` R2 restore, audit logs UI. |
| **Phase 6** | Packaging, Releases & Static Export | `.goreleaser.yml` cross-platform binaries + `checksums.txt` + multi-arch Docker, `install.sh`/`install.ps1`, compose + `cloudflared` profile, update checker, `export --out ./dist`. |
