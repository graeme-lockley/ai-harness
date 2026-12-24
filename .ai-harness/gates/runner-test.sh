#!/usr/bin/env bash
# bun test the TypeScript runner when this branch touched it.
set -euo pipefail
. "$(dirname "$0")/harness-env.sh"
if ! git diff --name-only origin/main...HEAD | grep -q '^runner/'; then
  echo "runner/ unchanged; skip"
  exit 0
fi
if ! command -v bun >/dev/null; then
  echo "runner/ changed but bun is not on PATH" >&2
  exit 1
fi
(cd runner && bun install --frozen-lockfile && bun test)
echo "runner tests ok"
