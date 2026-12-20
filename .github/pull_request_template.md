## Summary

<!-- Briefly describe what this PR does and why. -->

## Changes

- 

## Test Plan

- [ ] `make test` passes (Go tests with `-race` + frontend typecheck/lint/build)
- [ ] `make lint` passes (`golangci-lint` + ESLint + TypeScript)
- [ ] `make build` succeeds with `CGO_ENABLED=0`

## Security & Quality Checklist

- [ ] No secrets, credentials, local DB files, or generated artifacts committed
- [ ] New behavior and security guards covered by unit/integration tests
- [ ] SQL queries are 100% parameterized and compatible with SQLite WAL + PostgreSQL (if applicable)
- [ ] Docs (`docs/tasks.md`, `docs/memory.md`) updated if applicable
