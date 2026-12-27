#!/usr/bin/env bash
# Every Questions checkbox is ticked and has a written Answer. Sufficiency is not judged.
set -euo pipefail
card="${HARNESS_CARD:?}"
python3 - "$card" <<'PY'
import pathlib, re, sys

text = pathlib.Path(sys.argv[1]).read_text()
m = re.search(r"(?ms)^## Questions[ \t]*\n(.*?)(?=^## |\Z)", text)
if m is None:
    sys.exit("no ## Questions section")

body = m.group(1)
items = list(re.finditer(r"(?m)^- \[([ xX])\][ \t]*(.*)$", body))
if not items:
    sys.exit("Questions has no checklist items")

problems = []
for i, item in enumerate(items):
    end = items[i + 1].start() if i + 1 < len(items) else len(body)
    block = body[item.end():end]
    question = " ".join(item.group(2).split())
    label = question or f"question {i + 1}"
    if item.group(1) == " ":
        problems.append(f"{label}: still unticked")
    answer = re.search(r"(?ms)^[ \t]*Answer:[ \t]*(.*?)(?=^[ \t]*Answer:|\Z)", block)
    if answer is None:
        problems.append(f"{label}: missing Answer")
        continue
    text_answer = " ".join(answer.group(1).split())
    if text_answer in ("", "…", "..."):
        problems.append(f"{label}: Answer is empty")

if problems:
    sys.exit("questions unanswered:\n" + "\n".join(problems))
print(f"questions-answered ok: {len(items)}")
PY
