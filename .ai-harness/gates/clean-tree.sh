#!/usr/bin/env bash
# No uncommitted product changes. .harness/ is excluded from git.
set -euo pipefail
status="$(git status --porcelain)"
if [ -n "$status" ]; then
  echo "workspace is dirty:" >&2
  echo "$status" >&2
  exit 1
fi
echo "clean"
