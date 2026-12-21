#!/usr/bin/env bash
set -euo pipefail
head="$(git rev-parse --abbrev-ref HEAD)"
if [ "$head" = "main" ] || [ "$head" = "HEAD" ]; then
  echo "HEAD is $head; product work must be on a card branch" >&2
  exit 1
fi
echo "HEAD is $head"
