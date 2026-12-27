#!/usr/bin/env bash
# Create (or reuse) a card branch from the card title and id, push it, record facts.branch.
set -euo pipefail
card="${HARNESS_CARD:?}"
out="${HARNESS_OUTPUT:?}"

defs="$(python3 - "$card" <<'PY'
import re, sys, pathlib
text = pathlib.Path(sys.argv[1]).read_text()
if not text.startswith("---"):
    sys.exit("card has no frontmatter")
parts = text.split("---", 2)
fm = parts[1]
def field(name):
    m = re.search(rf"(?m)^{re.escape(name)}:[ \t]*(.*)$", fm)
    if not m:
        return ""
    value = m.group(1).strip()
    if len(value) >= 2 and value[0] == value[-1] and value[0] in ('"', "'"):
        value = value[1:-1]
    if value in ("", "null", "~"):
        return ""
    return value
cid, title = field("id"), field("title")
if not cid or not title:
    sys.exit("card frontmatter needs id and title")
slug = re.sub(r"[^a-z0-9]+", "-", title.lower()).strip("-")
slug = slug[:40].strip("-") or "card"
print(f"id={cid}")
print(f"branch=card/{slug}-{cid.split('-')[0]}")
PY
)"
eval "$defs"

git fetch -q origin main
git checkout -B "${branch:?create-branch: card frontmatter needs id and title}" origin/main
git push -u origin "HEAD:refs/heads/$branch"
python3 -c "import json,sys; json.dump({'summary':'created '+sys.argv[1],'facts':{'branch':sys.argv[1]}}, open(sys.argv[2],'w'))" "$branch" "$out"
echo "created $branch"
