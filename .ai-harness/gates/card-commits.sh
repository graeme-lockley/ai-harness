#!/usr/bin/env bash
# Every commit on the card branch is Conventional Commits with Card: <this card's id>.
set -euo pipefail
card="${HARNESS_CARD:?}"
python3 - "$card" <<'PY'
import os, re, subprocess, sys, pathlib

text = pathlib.Path(sys.argv[1]).read_text()
if not text.startswith("---"):
    sys.exit("card has no frontmatter")
fm = text.split("---", 2)[1]
m = re.search(r"(?m)^id:\s*(.+)$", fm)
if not m:
    sys.exit("card frontmatter needs id")
cid = m.group(1).strip().strip('"').strip("'")
raw = subprocess.check_output(
    ["git", "log", "--no-merges", "--format=%B%x1e", "origin/main..HEAD"],
    text=True,
)
types = r"(feat|fix|docs|refactor|test|perf|build|ci|chore|style|revert)"
subj = re.compile(rf"^{types}(\([^)]+\))?: .+")
bad = 0
for msg in raw.split("\x1e"):
    msg = msg.strip("\n")
    if not msg.strip():
        continue
    subject = msg.split("\n", 1)[0]
    if not subj.match(subject):
        print(f"not conventional: {subject}", file=sys.stderr)
        bad = 1
    if not re.search(rf"(?m)^Card: {re.escape(cid)}$", msg):
        print(f"missing Card: {cid} in: {subject}", file=sys.stderr)
        bad = 1
if bad:
    sys.exit(1)
print(f"commits carry Card: {cid}")
PY
