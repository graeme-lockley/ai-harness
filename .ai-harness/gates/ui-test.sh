#!/usr/bin/env bash
# bun test the web UI when this branch touched it. Run `bun run test`, not bare `bun test`:
# the bundle step must create public/app.js and public/markdown.css before the guard test
# spawns the server.
set -euo pipefail
. "$(dirname "$0")/harness-env.sh"
if ! git diff --name-only origin/main...HEAD | grep -q '^ui/'; then
  echo "ui/ unchanged; skip"
  exit 0
fi
if ! command -v bun >/dev/null; then
  echo "ui/ changed but bun is not on PATH" >&2
  exit 1
fi
(cd ui && bun install --frozen-lockfile && bun run test)
echo "ui tests ok"
