---
name: go-coverage
description: >-
  Enforce 100% Go statement coverage for a Go project. Use when writing or
  changing Go code, tests, commands or internal packages.
---

# Go coverage

Every Go change must leave **100% statement coverage** on every package that has statements.
Generated `*.gen.go` is excluded; hand-written code is not. Change the project's API contract
and run its generated-code command rather than editing generated code by hand.

## In the same slice as the code

1. Tests ship with the implementation.
2. Run the project's coverage command; it must report 100% of statements.
3. Do not leave error paths, CLI flags, or `cmd/*` branches “for later.”

Humans, session agents and CI run the project's coverage and full gate suites. A column prompt that restricts the build agent to a focused one-package test replaces those full suites; follow the column prompt's focused-test rule and still write the tests for the code you changed.

## Patterns

- `cmd/*/main.go`: thin `main` → `run(...) int` with injected seams.
- Host lookups: package vars restored in `t.Cleanup`.
- Prefer `httptest` and stubs. Do not rely on live external services for unit coverage.
- Assert `slog` records for every new state change. Never log credentials or card content.

The project's column gates own the full coverage and language test suites, including any race detection, install or generated-code checks. You still write the tests; you do not have to run the full suite if the column prompt limits you to a focused package — but if you know a branch is uncovered, fix it before you finish.
