#!/usr/bin/env bash
# Push HEAD to origin so a later column can freshen this branch after keep-publish releases the workspace.
set -euo pipefail
head="$(git rev-parse --abbrev-ref HEAD)"
if [ "$head" = "main" ]; then
  echo "refusing to push main" >&2
  exit 1
fi
git push -u origin "HEAD:refs/heads/$head"
echo "pushed $head"
