#!/usr/bin/env bash
# facts.sha is HEAD, so later columns and land have a commit identity.
set -euo pipefail
sha="$(python3 -c 'import json,os; print(json.loads(os.environ.get("HARNESS_FACTS") or "{}").get("sha") or "")')"
if [ -z "$sha" ]; then
  echo "facts.sha is not set" >&2
  exit 1
fi
head="$(git rev-parse HEAD)"
if [ "$sha" != "$head" ]; then
  echo "facts.sha is $sha, HEAD is $head" >&2
  exit 1
fi
echo "facts.sha is HEAD"
