#!/usr/bin/env bash
# Build every binary under cmd/ into an output directory: the first argument, else $OUT, else
# bin/ at the repo root.
# cmd/harness builds as `harness`; every other cmd/<name> as `harness-<name>`. The Pi runner
# (runner/, Bun) compiles to `harness-runner`, and the web UI (ui/, Bun) to `harness-ui`.
# Removes Bun's `.*.bun-build` temp files from runner/ and ui/ on exit (success or failure);
# two concurrent builds in one checkout are not supported.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

clean_bun_temps() {
  rm -f "$root/runner"/.*.bun-build "$root/ui"/.*.bun-build || true
}
trap clean_bun_temps EXIT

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

(cd runner && bun build --compile src/main.ts --outfile "$out/harness-runner" >/dev/null)
echo "$out/harness-runner"

(cd ui && bun install && bun run bundle && bun build --compile server.ts --outfile "$out/harness-ui" >/dev/null)
echo "$out/harness-ui"
