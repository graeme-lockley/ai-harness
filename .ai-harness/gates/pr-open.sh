#!/usr/bin/env bash
# facts.pr is an open PR from facts.branch into main whose head is this workspace's HEAD and
# whose title is Conventional.
set -euo pipefail
read -r branch pr < <(python3 -c 'import json,os; f=json.loads(os.environ.get("HARNESS_FACTS") or "{}"); print(f.get("branch") or "-", f.get("pr") or "-")')
if [ "$branch" = "-" ] || [ "$pr" = "-" ]; then
  echo "facts.branch and facts.pr must both be set" >&2
  exit 1
fi
gh pr view "$pr" --json state,title,headRefName,baseRefName,headRefOid >"${TMPDIR:-/tmp}/pr-open.$$.json"
python3 - "${TMPDIR:-/tmp}/pr-open.$$.json" "$branch" "$(git rev-parse HEAD)" <<'PY'
import json, re, sys
pr = json.load(open(sys.argv[1]))
branch, head = sys.argv[2], sys.argv[3]
bad = []
if pr["state"] != "OPEN":
    bad.append(f"state is {pr['state']}")
if pr["headRefName"] != branch:
    bad.append(f"head is {pr['headRefName']}, not {branch}")
if pr["baseRefName"] != "main":
    bad.append(f"base is {pr['baseRefName']}, not main")
if pr["headRefOid"] != head:
    bad.append(f"PR head {pr['headRefOid'][:12]} is not HEAD {head[:12]}")
types = r"(feat|fix|docs|refactor|test|perf|build|ci|chore|style|revert)"
if not re.match(rf"^{types}(\([a-z0-9][a-z0-9/_-]*\))?!?: \S", pr["title"]):
    bad.append(f"title is not Conventional: {pr['title']!r}")
if bad:
    sys.exit("; ".join(bad))
print(f"PR open: {pr['title']}")
PY
rm -f "${TMPDIR:-/tmp}/pr-open.$$.json"
