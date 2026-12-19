# Agent guide — ai-harness

## Test coverage (mandatory)

Every change that touches Go code must leave **100% statement coverage** across all
packages that have statements. Generated `*.gen.go` files (`api/api.gen.go`, from
`docs/api/openapi.yaml` via `go generate ./api`) are excluded; hand-written code never is.
CI also fails if the generated code is out of date with the spec.

Before finishing a Go change:

1. Add or update tests in the same slice as the code.
2. Run `./scripts/check-coverage.sh` (or `go test ./... -coverprofile=…` and confirm
   every function is `100.0%`).
3. Do not merge or hand off with uncovered branches “for later.”

### How to keep `cmd/*` at 100%

- Keep `main` a thin wrapper over a testable `run(...)` that returns an exit code.
- Inject OS seams used only for tests (`osExit`, `listen`, `serve`, `getenv`, HTTP client).
- Prefer `httptest` and stub listeners over live ports in unit tests.

### How to keep internals at 100%

- Inject lookups that depend on the host (`exec.LookPath`, `os.UserHomeDir`) via package
  vars in the same package, restored in `t.Cleanup`.
- Exercise error paths (encode/write failures, bad JSON, non-200, listen/serve errors).

CI enforces this via the `go` job running `scripts/check-coverage.sh`.

## Server logging

Follow **Server logging** in `docs/technical-design.md`: inject the `*slog.Logger`, log every
state change the change introduces at `INFO` with the standard field names, never log
credentials or card content, and assert the records in tests.
