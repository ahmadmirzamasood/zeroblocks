# Security Architecture & Policy — ZeroBlocks

## 1. Security Controls by Domain

| Domain | Required Implementation |
| :--- | :--- |
| **Authentication & Passwords** | Hash passwords with `argon2id`. Generate 256-bit cryptographically random session tokens and store only their SHA-256 hashes in `sessions`. Hash personal API tokens with SHA-256 in `api_tokens`. |
| **Cookies & Sessions** | Set `HttpOnly`, `SameSite=Lax`, and `Secure` (when TLS/HTTPS is active). Support active session listing and revocation. Support optional TOTP 2FA (`totp_secret_enc`). |
| **Rate Limiting & Setup Lockout** | Apply IP + account rate limiting and backoff on login, password reset, and `/setup`. Permanently disable `/setup` (including R2 restore) once any user exists in `users`, returning `403`/`404`. |
| **Authorization (RBAC)** | Enforce 5 roles (`admin`, `editor`, `author`, `contributor`, `subscriber`) and resource ownership checks inside backend service methods—never rely solely on frontend UI gating. |
| **CSRF & CORS** | Require CSRF token verification on all state-changing cookie-authenticated routes (`POST`, `PUT`, `PATCH`, `DELETE`). API tokens authenticate via `Authorization: Bearer`. Restrict CORS to configured origins. |
| **XSS & Template Safety** | Render public pages via Go `html/template` (auto-escaped by default). Sanitize any rich HTML input with `bluemonday` before storage/render. Isolate the visual layout editor canvas inside a sandboxed `iframe`. Never use `dangerouslySetInnerHTML` on unsanitized content. |
| **SQL Injection** | 100% parameterized SQL queries across SQLite and PostgreSQL. Zero string-concatenated SQL anywhere in `internal/db`. |
| **File Uploads & SVG** | Validate uploads by magic-byte MIME sniffing (never trust extensions or `Content-Type` headers). Enforce max upload size caps. Store files under random UUID storage keys. Sanitize or reject unsafe SVGs (strip `<script>`, event handlers, `foreignObject`). |
| **Archive / Zip Safety** | Guard all `.zip` imports and restores (themes, plugins, backups) against zip-slip path traversal (`..`, symlinks, absolute paths) and decompression bombs (max file count and uncompressed byte cap). Verify SHA-256 checksums on backup restores. |
| **SSRF Protection** | Route all outbound HTTP calls (XML media importer, webhooks) through a shared hardened `http.Client` with a custom `DialContext` blocking loopback (`127.0.0.0/8`, `::1`), RFC1918 private ranges, and link-local/cloud metadata IPs (`169.254.169.254`). Enforce request timeouts, redirect caps, and response size limits. |
| **Proxy Headers** | Trust `CF-Connecting-IP` / `X-Forwarded-For` only when the direct peer IP belongs to a configured trusted proxy CIDR allowlist. |
| **Plugin Sandboxing** | Execute plugins in pure-Go `wazero` WASM with zero default host filesystem, environment, or network access. Gate host functions strictly by capabilities declared in `plugin.json` and granted by an Admin. Enforce per-call memory limits and execution timeouts. |
| **Secrets at Rest** | Encrypt SMTP passwords, Cloudflare API tokens, R2 secret keys, Turnstile secrets, and TOTP secrets at rest using AES-256-GCM derived from a server master key environment variable. Support optional AES-256-GCM passphrase encryption on R2 backup archives. Never log secrets or tokens. |
| **HTTP Security Headers** | Set `X-Content-Type-Options: nosniff`, `Referrer-Policy: strict-origin-when-cross-origin`, `Content-Security-Policy`, `X-Frame-Options: DENY` on admin routes, and `Strict-Transport-Security` when TLS is enabled. |
| **Supply Chain & CI** | Run `govulncheck`, `npm audit`, and `go test -race ./...` in GitHub Actions CI. Publish SHA-256 `checksums.txt` on every release. |

---

## 2. Pre-Release Security Verification Checklist

- [ ] `/setup` (both new setup and R2 restore) returns `403`/`404` once an Admin account exists.
- [ ] Unauthenticated requests to `/api/admin/*` return `401`; unauthorized roles return `403`.
- [ ] Mutating cookie-auth requests without a valid CSRF token are rejected (`403`).
- [ ] Authors cannot modify or delete another user's posts, media, or profile.
- [ ] Spoofed extensions (e.g. `.php`/`.html` disguised as `.jpg`), oversized files, and script-bearing SVGs are rejected or sanitized.
- [ ] Malicious `.zip` uploads containing `../../` paths or symlinks fail cleanly with zero files written.
- [ ] Media importer and webhooks block `http://127.0.0.1/...`, `http://[::1]/...`, and `http://169.254.169.254/...`.
- [ ] A WASM plugin with an infinite loop or excessive memory allocation terminates cleanly at timeout/cap without affecting the server.
- [ ] No hardcoded secrets, dev auth bypasses, or raw stack traces appear in responses or logs.

---

## 3. Reporting a Vulnerability

If you discover a security vulnerability in ZeroBlocks, please report it privately via GitHub Security Advisories rather than opening a public issue. Include reproduction steps, affected version, and impact so maintainers can validate and release a fix promptly.
