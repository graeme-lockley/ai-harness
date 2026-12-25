#!/usr/bin/env bash
# Mechanical fixup before the build check gates: format Go files, regenerate changed
# OpenAPI code, commit only those edits and stamp facts.sha from the new HEAD.
set -euo pipefail
card="${HARNESS_CARD:?}"
out="${HARNESS_OUTPUT:?}"

cid="$(python3 - "$card" <<'PY'
import pathlib, re, sys

text = pathlib.Path(sys.argv[1]).read_text()
if not text.startswith("---"):
    sys.exit("card has no frontmatter")
fm = text.split("---", 2)[1]
m = re.search(r"(?m)^id:\s*(.+)$", fm)
if not m:
    sys.exit("card frontmatter needs id")
cid = m.group(1).strip().strip('"').strip("'")
if not cid:
    sys.exit("card frontmatter needs id")
print(cid)
PY
)"

dirty() {
  [ -n "$(git status --porcelain)" ]
}

if dirty; then
  echo "fixup: workspace dirty; skipping format, generate and commit"
else
  changed="$(gofmt -l . | grep -v '/vendor/' || true)"
  if [ -n "$changed" ]; then
    while IFS= read -r path; do
      [ -n "$path" ] || continue
      gofmt -w "$path"
      echo "fixup: formatted $path"
    done <<< "$changed"
  fi
  if git diff --name-only origin/main...HEAD | grep -q '^docs/api/openapi.yaml$'; then
    echo "fixup: regenerating api from docs/api/openapi.yaml"
    go generate ./api
  fi
  if [ -n "$(git status --porcelain)" ]; then
    git add -u
    if ! git diff --cached --quiet; then
      if ! git commit -m "chore(build): apply mechanical fixup" \
          -m "The fixup gate formatted Go files and regenerated changed OpenAPI code." \
          -m "Card: $cid"; then
        echo "fixup: git commit failed" >&2
        exit 1
      fi
      echo "fixup: committed mechanical edits"
    fi
  fi
fi

sha="$(git rev-parse HEAD)"
mkdir -p .harness
tmp=".harness/output.json.tmp.$$"
python3 - "$sha" "$tmp" <<'PY'
import json, sys
with open(sys.argv[2], "w") as f:
    json.dump({"summary": "fixup: stamped facts.sha", "facts": {"sha": sys.argv[1]}}, f, separators=(",", ":"))
PY
mv "$tmp" "$out"
echo "fixup: stamped facts.sha $sha"
