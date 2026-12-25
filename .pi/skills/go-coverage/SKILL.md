---
name: go-coverage
description: >-
  Enforce 100% Go statement coverage for ai-harness. Use when writing or
  changing Go, tests, cmd/server, cmd/harness, internal/*, api/*, or the
  TypeScript runner.
---

# Go coverage (ai-harness)

Every Go change must leave **100% statement coverage** on every package that has statements.
Generated `*.gen.go` is excluded; hand-written code is not. Change `docs/api/openapi.yaml`
and run `go generate ./api` rather than editing `api/api.gen.go`.

## In the same slice as the code

1. Tests ship with the implementation.
2. `./scripts/check-coverage.sh` must print `coverage: 100% of statements`.
3. Do not leave error paths, CLI flags, or `cmd/*` branches “for later.”

Humans, session agents and CI run the gate suites. The build agent does **not** run `./scripts/check-coverage.sh`, `go test ./...`, `go test -race`, or the full `bun test` / `bun run test` in `ui/` or `runner/`; it runs only the focused one-package test for the code it changed.

## Patterns

- `cmd/*/main.go`: thin `main` → `run(...) int` with injected seams.
- Host lookups: package vars restored in `t.Cleanup`.
- Prefer `httptest` and stubs. Do not rely on live Pi for unit coverage.
- Assert `slog` records for every new state change. Never log credentials or card content.

The **coverage gate** after build runs the script with `SKIP_RUNNER=1` (Go only); `runner-test` and `ui-test` own the Bun suites and run `bun install --frozen-lockfile` before testing when their tree changed. You still write the tests; you do not have to run the full suite if you just changed one package — but if you know a branch is uncovered, fix it before you finish.
