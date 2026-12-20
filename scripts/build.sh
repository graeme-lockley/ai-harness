#!/usr/bin/env bash
# Build every binary under cmd/ into an output directory: the first argument, else $OUT, else
# bin/ at the repo root.
# cmd/harness builds as `harness`; every other cmd/<name> as `harness-<name>`.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

out="${1:-${OUT:-bin}}"
mkdir -p "$out"
out="$(cd "$out" && pwd)"

for dir in cmd/*/; do
  name="$(basename "$dir")"
  bin="harness-$name"
  [ "$name" = harness ] && bin=harness
  go build -o "$out/$bin" "./$dir"
  echo "$out/$bin"
done
