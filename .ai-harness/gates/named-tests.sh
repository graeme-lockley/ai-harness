#!/usr/bin/env bash
# The card's Approach names at least one test that will lock the behaviour. It extracts the
# `## Approach` section and accepts either a Go test identifier (`\bTest[A-Z0-9_][A-Za-z0-9_]*\b`,
# so prose like `Testing`/`Tests` does not match) or a TypeScript/Bun quoted test call
# (`\b(?:it|test)\(\s*['"`]`, so bare `test(` in prose does not match).
set -euo pipefail
card="${HARNESS_CARD:?}"
python3 - "$card" <<'PY'
import pathlib, re, sys

text = pathlib.Path(sys.argv[1]).read_text()
m = re.search(r"(?ms)^## Approach[ \t]*\n(.*?)(?=^## |\Z)", text)
if m is None:
    sys.exit("no ## Approach section")
approach = m.group(1)
go_re = r"\bTest[A-Z0-9_][A-Za-z0-9_]*\b"
ts_re = r"\b(?:it|test)\(\s*['\"`]"
match = re.search(go_re, approach) or re.search(ts_re, approach)
if match is None:
    sys.exit("Approach names no test lock")
print("named-tests ok: " + match.group(0))
PY
