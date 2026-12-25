#!/usr/bin/env bash
# Fail unless every Go package with statements, and the TypeScript runner and UI, reports
# 100% coverage. Set GO_RACE=1 to run the Go suite once under the race detector.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

profile="$(mktemp)"
trap 'rm -f "$profile"' EXIT

go test ${GO_RACE:+-race} ./... -covermode=atomic -coverprofile="$profile"
# Generated code (*.gen.go, from `go generate`) is excluded; everything hand-written is held to 100%.
filtered="$(mktemp)"
trap 'rm -f "$profile" "$filtered"' EXIT
grep -v '\.gen\.go:' "$profile" > "$filtered"
profile="$filtered"
# Packages with no statements (e.g. types-only) appear as "no statements" — ignore.
# Fail on any function or total line that is not 100.0% when statements exist.
bad="$(go tool cover -func="$profile" | awk '
  /no statements/ { next }
  /\(statements\)/ {
    if ($NF != "100.0%") { print; bad=1 }
    next
  }
  $NF ~ /%$/ {
    pct=$NF
    sub(/%/, "", pct)
    if (pct+0 < 100.0) { print; bad=1 }
  }
  END { exit bad }
')" || {
  echo "coverage below 100%:" >&2
  echo "$bad" >&2
  go tool cover -func="$profile" >&2
  exit 1
}

echo "coverage: 100% of statements"

# runner/bunfig.toml and ui/bunfig.toml hold those trees to 100% of lines and functions; bun
# test fails below it. CI's go job sets SKIP_RUNNER, and its runner and ui jobs run these.
[ -n "${SKIP_RUNNER:-}" ] && exit 0
(cd runner && bun test)
echo "runner coverage: 100%"
(cd ui && bun run test)
echo "ui coverage: 100%"
