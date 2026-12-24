---
name: go-coverage
description: >-
  Enforce 100% Go statement coverage for ai-harness. Use whenever writing or
  changing Go code, tests, cmd/server, cmd/harness, internal/*, or api/*.
---

# Go coverage (ai-harness)

This project requires **100% statement coverage** on every Go change. Generated `*.gen.go`
files are excluded by `scripts/check-coverage.sh`; hand-written code is not. Change
`docs/api/openapi.yaml` and run `go generate ./api` rather than editing `api/api.gen.go`.

The build board's `coverage` gate sets `SKIP_RUNNER=1` (Go only), and its `runner-test` and `ui-test` gates run `bun install --frozen-lockfile` before testing when their tree changed.

## Required before done

1. Tests ship in the same change as the code.
2. Run `./scripts/check-coverage.sh` and fix until it prints `coverage: 100% of statements`.
3. Do not leave branches, error paths, or CLI flags uncovered.

## Patterns

- `cmd/*/main.go`: thin `main` → `run(...) int` with injected seams (`osExit`, listen/serve, getenv, HTTP client).
- Host lookups in packages: package-level vars (`lookPath`, `userHomeDir`) restored in `t.Cleanup`.
- Prefer `httptest` and stubs; avoid relying on live Pi or open ports for unit coverage.

See also [AGENTS.md](../../../AGENTS.md) and `.cursor/rules/go-test-coverage.mdc`.
