#!/usr/bin/env bash
# Open (or update) the card's PR: head facts.branch, base main, Conventional title from the
# card's pr_title field, body from Scope and Solution. Records facts.pr. Land later marks it merged.
set -euo pipefail
card="${HARNESS_CARD:?}"
out="${HARNESS_OUTPUT:?}"
branch="$(python3 -c 'import json,os; print(json.loads(os.environ.get("HARNESS_FACTS") or "{}").get("branch") or "")')"
if [ -z "$branch" ]; then
  echo "facts.branch is not set" >&2
  exit 1
fi
body="$(mktemp)"
trap 'rm -f "$body"' EXIT

title="$(python3 - "$card" "$body" <<'PY'
import re, sys, pathlib
text = pathlib.Path(sys.argv[1]).read_text()
if not text.startswith("---"):
    sys.exit("card has no frontmatter")
_, fm, md = text.split("---", 2)
def field(name):
    m = re.search(rf"(?m)^{re.escape(name)}:\s*(.+)$", fm)
    return m.group(1).strip().strip('"').strip("'") if m else ""
title, cid = field("pr_title"), field("id")
if not title:
    sys.exit("card field pr_title is empty")
types = r"(feat|fix|docs|refactor|test|perf|build|ci|chore|style|revert)"
if not re.match(rf"^{types}(\([a-z0-9][a-z0-9/_-]*\))?!?: \S.{{0,70}}$", title):
    sys.exit(f"pr_title is not a Conventional Commits title (<=80 chars): {title!r}")
def section(h):
    m = re.search(rf"(?ms)^## {re.escape(h)}\n(.*?)(?=^## |\Z)", md)
    return m.group(1).strip() if m else ""
parts = [f"## {h}\n\n{section(h)}" for h in ("Scope", "Solution", "Acceptance criteria") if section(h)]
parts.append(f"Card: {cid}\n\nLanded by ai-harness `publish: land`; do not merge by hand.")
pathlib.Path(sys.argv[2]).write_text("\n\n".join(parts) + "\n")
print(title)
PY
)"

url="$(gh pr list --head "$branch" --base main --state open --json url --jq '.[0].url // ""')"
if [ -n "$url" ]; then
  gh pr edit "$url" --title "$title" --body-file "$body" >/dev/null
  echo "updated $url"
else
  url="$(gh pr create --base main --head "$branch" --title "$title" --body-file "$body")"
  echo "opened $url"
fi
python3 -c "import json,sys; json.dump({'summary':'PR '+sys.argv[1],'facts':{'pr':sys.argv[1]}}, open(sys.argv[2],'w'))" "$url" "$out"
