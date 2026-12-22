# AGENTS.md — ZeroBlocks

## Technical Summary

ZeroBlocks is a Go web CMS compiled into a single static binary (`CGO_ENABLED=0`) with an embedded React admin SPA (`web/admin`), pure-Go SQLite default (`modernc.org/sqlite`) + PostgreSQL support (`pgx/v5`), a canonical JSON layout tree rendered server-side via Go `html/template`, and sandboxed `wazero` WASM plugins.

## GitHub, Pull Request & CI Workflow

- **Repository Setup**: Public GitHub repository (`zeroblocks`) with `LICENSE`, `.gitignore`, `.github/pull_request_template.md`, and branch protection on `main`.
- **Pull Requests Required**: Never push directly to `main` after initial bootstrap. Create focused feature branches (e.g. `feat/phase-1-auth`, `fix/upload-mime-check`), open a Pull Request with a summary and test plan, and merge only after CI passes.
- **GitHub Actions CI**: Every PR and push to `main` runs `go test -race ./...`, `golangci-lint`, frontend `typecheck`/`lint`/`build`, static binary build verification, `govulncheck`, and `npm audit`.
- **PR Checklist**: Small cohesive diff, unit/integration tests for new behavior and security guards, no generated artifacts, local DB files, or secrets committed.

## Core Engineering Rules

1. **Single Binary Build**: Never introduce runtime dependencies on Node.js, PHP, ImageMagick, or CGO for default builds.
2. **Canonical JSON Layout Tree**: Templates, Tiptap document blocks, and Craft.js visual layouts share one JSON schema rendered server-side to HTML with zero builder JS shipped to public pages.
3. **Dual-Database Compatibility**: Keep all SQL compatible with SQLite WAL and PostgreSQL via `internal/db`. Always use parameterized queries, ULID/UUID string primary keys, and UTC timestamps.
4. **Cloud Interfaces (V1)**: Keep the app 100% functional offline/self-hosted. Optional V1 cloud adapters target Cloudflare only (R2 storage/backups, CDN cache purge, Turnstile, optional `cloudflared` profile) behind `StorageProvider`, `CachePurger`, and `CaptchaProvider`.
5. **Security by Default**: Follow all controls in `Security.md` (auto-escaped templates, `bluemonday` HTML sanitization, magic-byte upload checks, zip-slip guards, SSRF-safe HTTP client, RBAC in service layer).

## Backend (`internal/`) Rules

- Wrap errors with context (`fmt.Errorf("doing x: %w", err)`) and pass `context.Context` as the first parameter on DB, storage, HTTP, and plugin calls.
- Keep HTTP handlers thin in `internal/server`; place business logic in domain packages (`auth`, `content`, `media`, `themes`, `plugins`, `importer`, `settings`).
- Return structured JSON errors (`{"error":{"code":"...","message":"..."}}`) from `/api/*`; never leak raw SQL errors or stack traces.
- Add migrations as sequential, immutable numbered SQL files in `internal/db/migrations/`.
- Write integration tests using `t.TempDir()` with real SQLite and include regression tests for security guards.

## Admin Frontend (`web/admin/`) Rules

- React 19 + TypeScript (strict mode) + Vite + Tailwind CSS, built to `web/admin/dist` for `//go:embed`.
- Document editor uses Tiptap (ProseMirror JSON); visual layout editor uses Craft.js (`web/plugins/elementor-builder`) with an in-page canvas, Desktop/Tablet/Mobile toggles, and undo/redo.
- Never use `dangerouslySetInnerHTML` on unsanitized content.
- Centralize API client and types in `src/lib/api.ts`, use relative `/api/...` paths, and include CSRF tokens on every mutating cookie-authenticated request.
- Verify with `npm run typecheck`, `npm run lint`, and `npm run build` before opening a PR.

## Themes (`themes/`) Rules

- Themes live in `/themes/<slug>/` with zero build step (`theme.json`, `templates/*.json`, `blocks/<name>/block.json + render.html`, `assets/`, `screenshot.png`).
- Use CSS custom properties (`var(--color-primary)`, `var(--font-body)`, etc.) so global Design Token updates cascade cleanly.
- Output semantic HTML (`header`, `main`, `article`, `nav`, `footer`) relying on Go `html/template` auto-escaping; never hardcode absolute domain URLs.

## Commands

- `make dev` — Run Go server (`:8080`) + Vite dev server (`:5173`)
- `make test` — Run Go unit/integration tests and frontend checks
- `make lint` — Run `golangci-lint` and ESLint/TypeScript typecheck
- `make build` — Build `web/admin/dist` and compile static `zeroblocks` binary
