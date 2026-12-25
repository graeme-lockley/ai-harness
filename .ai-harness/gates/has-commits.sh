#!/usr/bin/env bash
# The card branch has at least one commit origin/main does not.
set -euo pipefail
if ! git rev-parse --verify origin/main >/dev/null 2>&1; then
  git fetch -q origin main
fi
ahead="$(git rev-list --count origin/main..HEAD)"
if [ "$ahead" -lt 1 ]; then
  echo "HEAD has no commits ahead of origin/main" >&2
  exit 1
fi
echo "$ahead commit(s) ahead of origin/main"
