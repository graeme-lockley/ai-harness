#!/usr/bin/env bash
# The card's frontmatter pr_title is a Conventional Commits title of at most 80 characters.
set -euo pipefail
card="${HARNESS_CARD:?}"
python3 - "$card" <<'PY'
import pathlib, re, sys

text = pathlib.Path(sys.argv[1]).read_text()
fm_match = re.match(r"\A---[ \t]*\r?\n(.*?)\r?\n---[ \t]*(?:\r?\n|\Z)", text, re.S)
frontmatter = fm_match.group(1) if fm_match else ""
line = re.search(r"(?m)^pr_title:[ \t]*(.*)$", frontmatter)
if not line:
    sys.exit("pr_title is missing from frontmatter")
value = line.group(1)
if len(value) >= 2 and value[0] == value[-1] and value[0] in ('"', "'"):
    value = value[1:-1]
if value == "":
    sys.exit("pr_title is empty")
if len(value) > 80:
    sys.exit(f"pr_title is {len(value)} chars; max is 80")
if not re.fullmatch(r"(feat|fix|refactor|docs|perf|test|chore|style|ci|build)(\([a-z0-9.-]+\))?: .+", value):
    sys.exit("pr_title is not a Conventional Commits title (<=80 chars)")
print("pr-title ok")
PY
