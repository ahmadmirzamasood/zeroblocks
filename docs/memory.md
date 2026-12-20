# Engineering Memory & Architecture Decisions — ZeroBlocks

This file records locked technical decisions and boundaries so every development session stays consistent without re-litigating architecture choices.

---

## 1. Locked Technical Decisions (ADRs)

| ID | Decision | Details |
| :--- | :--- | :--- |
| **ADR-001** | **Project Name & CLI** | Project name is `ZeroBlocks`; binary/CLI name is `zeroblocks`; public GitHub repository is `zeroblocks`. |
| **ADR-002** | **Backend Language & Build** | Go 1.23+ (`chi` router) compiled with `CGO_ENABLED=0` into a single static binary embedding `web/admin/dist`, SQL migrations, and default themes via `//go:embed`. |
| **ADR-003** | **Dual-Mode Database** | Default embedded **SQLite in WAL mode** (`modernc.org/sqlite`, pure Go, no CGO, `foreign_keys=ON`, `busy_timeout=5000`). Optional **PostgreSQL** (`pgx/v5`) via `DATABASE_URL`. All tables use ULID/UUID string primary keys and UTC timestamps. |
| **ADR-004** | **Canonical JSON Layout Tree** | Templates, Tiptap document blocks, and Puck visual builder layouts share one canonical JSON schema. Public pages render server-side via Go `html/template` with per-page HTML caching and zero builder JS shipped to visitors. |
| **ADR-005** | **Admin SPA & Editors** | React 19 + TypeScript (strict) + Vite + Tailwind CSS in `web/admin/`. Blog/document editing uses **Tiptap**; visual layout editing uses **Puck** inside an isolated `iframe` canvas. |
| **ADR-006** | **Zero-Build Themes** | Themes live in `themes/<slug>/` (`theme.json`, `templates/*.json`, `blocks/<name>/block.json + render.html`, `assets/`, `screenshot.png`). Custom blocks auto-register in the visual builder sidebar from `block.json` with no JS build step required. Three default themes: `journal`, `foundry`, `frame`. |
| **ADR-007** | **Plugin Sandbox** | Sandboxed pure-Go WebAssembly runtime via `wazero` (`plugin.json` manifest, explicit capability permissions, memory limits, execution timeouts) + `HMAC-SHA256` signed outgoing webhooks. |
| **ADR-008** | **V1 Cloud Scope (Cloudflare Only)** | Core app runs 100% offline/self-hosted. Optional V1 cloud adapters target **Cloudflare only** (R2 media & backups, CDN cache purge, Turnstile, optional `cloudflared` compose profile) behind clean interfaces (`StorageProvider`, `CachePurger`, `CaptchaProvider`). |
| **ADR-009** | **R2 Setup-Wizard Restore** | First-run `/setup` includes a **Restore from Cloudflare R2** flow (strictly locked once any user exists) to restore private R2 `.zip` snapshots (DB + `/media` + themes + settings) with checksum/zip-slip verification and optional AES-256-GCM decryption. |
| **ADR-010** | **GitHub Workflow** | Create public repo first; protect `main`; all work after bootstrap lands via feature branches, Pull Requests, and passing GitHub Actions CI. |

---

## 2. Explicit V1 Boundaries (Deferred Post-V1)

Keep V1 focused on the core CMS engine. Do **not** implement the following during Phases 0–6 unless explicitly scheduled:
- Multi-cloud storage/CDN adapters beyond local disk + Cloudflare R2/CDN (keep interfaces clean for later).
- Live remote REST API pull importer (V1 uses streaming WXR `.xml` upload).
- Direct admin-button upload to Cloudflare Pages API (V1 ships CLI `zeroblocks export --out ./dist`).
- Native commerce/store module, memberships/paywalls, custom content types UI, native multilingual/RTL, multi-site fleet mode, or real-time collaborative editing.

---

## 3. Session Log

- **2026-12-20**: Finalized `ZeroBlocks` name, V1 architecture, dual SQLite/Postgres schema, Cloudflare-only V1 interfaces + `/setup` R2 restore, and 6-phase engineering plan. Ready for Phase 0 repo bootstrap.
- **2026-12-20**: Completed Phase 0 repository bootstrap (`ahmadmirzamasood/zeroblocks`, protected `main`), Go 1.27 module & `internal/` stubs, `GET /api/health`, Vite/React 19/Tailwind v4 `web/admin` SPA with `//go:embed` dev fallback, `Makefile`, `.golangci.yml` (v2), multi-stage distroless `deploy/Dockerfile`, and GitHub Actions CI.
- **2026-12-20**: Completed Phase 1 foundation (`feat/phase-1-foundation`): `internal/config` (`--port`, `--data-dir`, `--database-url`, env vars), `internal/db` (pure-Go SQLite WAL with `foreign_keys=ON`/`busy_timeout=5000`, `pgx/v5` dialect-rebound `Store` interface, ULIDs, UTC timestamps, embedded `0001_initial.sql` migrations), `internal/auth` (`argon2id`, AES-256-GCM `SecretBox`, SHA-256 hashed sessions, `HttpOnly`/`SameSite=Lax` cookies, CSRF middleware, IP+account rate limiting, 5-role RBAC in service layer, RFC 6238 TOTP 2FA, personal API tokens), `internal/settings`, `/setup` permanent lockout API & React wizard, React Admin SPA shell (collapsible sidebar, top bar with `+ New`/`Visit Site`/`Cmd+K`/profile menu, Login, Profile, Users, tabbed Settings), and unit/integration tests.
- **2026-12-20**: Completed Phase 2 content engine & media library (`feat/phase-2-content-media`): embedded `0002_content_media.sql` migrations (`contents`, `content_revisions`, `terms`, `content_terms`, `menus`, `media`, `redirects`), `internal/content` (Posts/Pages CRUD across `draft`/`pending`/`scheduled`/`published`/`trash`, slug uniqueness + auto-disambiguation, SEO metadata, hierarchical Categories, flat Tags, nested Menus, revision snapshots + one-click rollback, RBAC ownership guards, 30s background publish scheduler), `internal/media` (magic-byte MIME sniffing, upload size caps, random UUID storage keys, XML SVG sanitization, pure-Go WebP/JPEG responsive thumbnails via `golang.org/x/image` + `nativewebp`, `StorageProvider` with Local FS + pure-Go SigV4 Cloudflare R2/S3), cached `/sitemap.xml`, `/robots.txt`, and `/rss.xml` with automatic invalidation, Admin UI (Posts/Pages tables with search/filters/bulk actions, Tiptap canonical JSON editor, SEO & Revisions sidebar, Media Library + picker modal, nested Menu editor), and full security/integration test suite.
- **2026-12-20**: Completed Phase 3 theme engine, default themes & visual layout editor (`feat/phase-3-themes-builder`): embedded `0003_themes_templates.sql` migration (`templates` table + `contents.html_cache` invalidation helpers), `internal/themes` (embedded + disk theme discovery, strict `theme.json` and `blocks/<name>/block.json` + `render.html` manifest validation, zip-slip and decompression-bomb guarded `.zip` theme import/export, Go `html/template` SSR renderer for canonical JSON layout trees across Tiptap document and Puck visual modes, dynamic CMS bindings for `post_grid`/`single_post`/`archive`/`menu`/`site_meta`, injection-safe CSS Design Token injection, and thread-safe per-page HTML cache with automatic invalidation on publish/theme/token/template/settings updates), 3 responsive accessible embedded default themes (`themes/journal`, `themes/foundry`, `themes/frame` with custom blocks, presets, and `screenshot.png`), `@puckeditor/core` isolated `iframe` visual layout editor in `web/admin` (Desktop/Tablet/Mobile toggles, undo/redo, dynamic `block.json` sidebar inspector, global Design Tokens drawer, Themes & Global Templates UI, and Document/Visual mode toggle in `ContentEditorPage`), and unit/integration tests covering XSS auto-escaping, zip-slip/bomb rejection, manifest validation, and HTML cache invalidation.
