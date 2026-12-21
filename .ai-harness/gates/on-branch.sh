#!/usr/bin/env bash
# The workspace is on facts.branch, not main, and origin has that branch.
set -euo pipefail
head="$(git rev-parse --abbrev-ref HEAD)"
if [ "$head" = "main" ]; then
  echo "HEAD is main; expected a card branch" >&2
  exit 1
fi
branch="$(python3 -c 'import json,os; print(json.loads(os.environ.get("HARNESS_FACTS") or "{}").get("branch") or "")')"
if [ -z "$branch" ]; then
  echo "facts.branch is not set" >&2
  exit 1
fi
if [ "$head" != "$branch" ]; then
  echo "HEAD is $head, facts.branch is $branch" >&2
  exit 1
fi
git rev-parse --verify "origin/$branch" >/dev/null
echo "on $branch (also on origin)"
