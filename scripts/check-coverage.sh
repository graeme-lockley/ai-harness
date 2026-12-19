#!/usr/bin/env bash
# Fail unless every Go package with statements reports 100% coverage.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

profile="$(mktemp)"
trap 'rm -f "$profile"' EXIT

go test ./... -covermode=atomic -coverprofile="$profile"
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
