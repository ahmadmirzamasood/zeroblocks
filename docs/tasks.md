# Development Tasks — ZeroBlocks

Track implementation progress phase by phase. Complete each phase on focused feature branches merged via Pull Requests with passing CI.

---

## Phase 0: Repository Bootstrap & CI
- [x] Create public GitHub repository `zeroblocks` with `LICENSE`, `.gitignore`, and `.github/pull_request_template.md`.
- [x] Configure branch protection on `main` (require Pull Requests, passing CI checks, no force-pushes).
- [x] Add `AGENTS.md`, `Security.md`, `docs/plan.md`, `docs/tasks.md`, and `docs/memory.md`.
- [x] Initialize `go.mod`, `cmd/zeroblocks/main.go` (`serve`, `version`), and `internal/` package stubs.
- [x] Scaffold `web/admin` with Vite, React 19, TypeScript (strict), Tailwind CSS, and `/api` proxy to `:8080`.
- [x] Wire `//go:embed` for `web/admin/dist` with graceful dev fallback.
- [x] Add `Makefile` (`dev`, `build`, `test`, `lint`), `.golangci.yml`, and multi-stage `deploy/Dockerfile`.
- [x] Add `.github/workflows/ci.yml` (`go test -race ./...`, `golangci-lint`, frontend `typecheck`/`lint`/`build`, static binary build, `govulncheck`, `npm audit`).
- [x] Implement `GET /api/health` returning `{status, version}` and verify `make test` and `make build`.

## Phase 1: Config, Database, Setup Wizard, Auth & Admin Shell
- [x] Implement `internal/config` (env vars, CLI flags: `--port`, `--data-dir`, `--database-url`).
- [x] Implement `internal/db` with SQLite WAL (`modernc.org/sqlite`, `foreign_keys=ON`, `busy_timeout=5000`), PostgreSQL interface (`pgx/v5`), and embedded migrations (`users`, `sessions`, `api_tokens`, `settings`, `audit_logs`).
- [x] Implement `internal/auth`: `argon2id` hashing, SHA-256 hashed DB sessions, `HttpOnly`/`SameSite=Lax` cookies, CSRF middleware, login rate limiting, 5-role RBAC middleware, TOTP 2FA, and hashed API token CRUD.
- [x] Implement `/setup` API + React wizard (permanently locked once any user exists).
- [x] Build React Admin shell: collapsible sidebar, top quick-action bar (`+ New`, `Visit Site`, `Cmd+K`, profile menu), Login page, User Profile page (bio, password, active sessions, API tokens), Users management (admin), and tabbed Settings UI.
- [x] Add unit & integration tests covering setup lockout, auth cookies, CSRF rejection, RBAC enforcement, and rate limiting.

## Phase 2: Content Engine & Media Library
- [x] Add migrations for `contents`, `content_revisions`, `terms`, `content_terms`, `menus`, `media`, and `redirects`.
- [x] Build Posts & Pages CRUD (`draft`, `pending`, `scheduled`, `published`, `trash`), slug uniqueness, SEO fields, Categories (hierarchical), Tags (flat), and nested Menus.
- [x] Implement background publish scheduler goroutine (30s tick) for `scheduled` items.
- [x] Implement `content_revisions` autosave snapshots and one-click restore.
- [x] Build `internal/media`: magic-byte MIME sniffing, upload size caps, SVG sanitization, pure-Go WebP/JPEG thumbnail generation, and `StorageProvider` (Local FS + Cloudflare R2/S3).
- [x] Add `/sitemap.xml`, `/robots.txt`, and `/rss.xml` endpoints with caching.
- [x] Build Admin UI: Posts/Pages tables (search/filter/bulk actions), Tiptap block editor, SEO & Revisions sidebar, Media Library + picker modal, and Menu editor.
- [x] Add tests for spoofed upload rejection, RBAC ownership rules, scheduler publishing, slug uniqueness, and revision rollback.

## Phase 3: Theme Engine, Default Themes & Visual Layout Editor
- [x] Implement `internal/themes` loader for `theme.json` (metadata, CSS variable tokens, menu slots, presets) and custom blocks (`blocks/<name>/block.json` + `render.html`).
- [x] Build SSR HTML renderer (`html/template`) with dynamic CMS bindings (`post_grid`, `single_post`, `archive`, `menu`, `site_meta`) and per-page HTML caching with invalidation.
- [x] Add `templates` migration & API for global slots (`header`, `footer`, `single_post`, `archive`, `page_404`) and zip-slip-safe theme `.zip` import/export.
- [x] Integrate Puck visual layout editor in `web/admin` inside an isolated `iframe` (Desktop/Tablet/Mobile toggles, undo/redo, `block.json` inspector, Design Tokens drawer).
- [x] Build 3 responsive default themes in `themes/`: `journal`, `foundry`, and `frame`.
- [x] Add tests for XSS auto-escaping, zip-slip rejection during theme import, and HTML cache invalidation.

## Phase 4: XML Importer (`internal/importer`)
- [x] Build streaming WXR `.xml` parser with dry-run preview endpoint (counts of posts, pages, drafts, taxonomies, authors, comments, media URLs).
- [x] Implement transactional import for content, taxonomies, authors, menus, comments, and SEO metadata; convert HTML/blocks to canonical JSON sanitized with `bluemonday`.
- [x] Download referenced media via shared SSRF-safe HTTP client into `internal/media` and rewrite URLs.
- [x] Auto-generate `301` redirect rules for changed permalinks and produce a structured Migration Report for unsupported shortcodes.
- [x] Build multi-step import wizard in `web/admin` (upload, dry-run preview, progress polling, report download).
- [x] Add tests using fixture XML covering SSRF blocking and malformed XML handling.

## Phase 5: WASM Plugins, Webhooks, Backups & R2 Setup Restore
- [ ] Implement `internal/plugins` with `wazero` (`plugin.json` manifest, memory limits, execution timeouts, zero default host FS/env/net, capability-gated host functions).
- [ ] Wire lifecycle hooks (`onPostPublish`, `onPostUpdate`, `onMediaUpload`, `onRenderHead`, `onRenderFooter`).
- [ ] Implement outgoing `HMAC-SHA256` signed webhooks with retries, SSRF-safe HTTP client, and delivery logs.
- [ ] Implement Cloudflare CDN cache purge (`CachePurger`) and Turnstile (`CaptchaProvider`) behind Settings → Integrations → Cloudflare (secrets encrypted with AES-256-GCM).
- [ ] Implement `.zip` backups (SQLite `VACUUM INTO` or Postgres dump + `/media` + themes + config), Cloudflare R2 private-bucket upload, retention pruning (7 daily / 4 weekly), and optional AES-256-GCM archive encryption.
- [ ] Extend `/setup` wizard with **Restore from Cloudflare R2** (strictly disabled once any user exists) verifying SHA-256 checksums and zip-slip bounds.
- [ ] Build Admin UI for Plugins, Webhooks, Backups, Cloudflare Integration, and Audit Logs.
- [ ] Add security tests for WASM memory/timeout termination, unauthorized capability rejection, zip-slip guards, and `/setup` restore lockout.

## Phase 6: Packaging, Releases & Static Export
- [ ] Add `.goreleaser.yml` building static `CGO_ENABLED=0` binaries (`linux`/`darwin`/`windows` × `amd64`/`arm64`), `checksums.txt`, and multi-arch `ghcr.io` Docker images.
- [ ] Add `.github/workflows/release.yml` triggered on `v*` tags (tests, `govulncheck`, `npm audit`, GoReleaser).
- [ ] Add `deploy/docker-compose.yml` (with optional `cloudflared` profile), `deploy/Caddyfile`, `deploy/install.sh` (SHA-256 verification), and `deploy/install.ps1`.
- [ ] Add read-only GitHub Releases update checker (24h cache) for Admin dashboard.
- [ ] Add CLI command `zeroblocks export --out ./dist` for static site export.
- [ ] Verify release pipeline locally with `goreleaser release --snapshot --clean`.
