#!/usr/bin/env bash
# The card's Task graph renders: one mermaid flowchart whose node labels are all double-quoted
# (commit subjects carry `(scope)`, which Mermaid reads as a node shape when unquoted), and
# whose labels are exactly the Tasks checklist.
set -euo pipefail
card="${HARNESS_CARD:?}"
python3 - "$card" <<'PY'
import pathlib, re, sys

text = pathlib.Path(sys.argv[1]).read_text()

def section(name):
    m = re.search(rf"(?ms)^## {re.escape(name)}[ \t]*\n(.*?)(?=^## |\Z)", text)
    return m.group(1) if m else None

graph = section("Task graph")
if graph is None:
    sys.exit("no ## Task graph section")
blocks = re.findall(r"(?ms)^```mermaid[ \t]*\n(.*?)^```", graph)
if len(blocks) != 1:
    sys.exit(f"Task graph needs exactly one ```mermaid block, found {len(blocks)}")
lines = [l.strip() for l in blocks[0].splitlines() if l.strip() and not l.strip().startswith("%%")]
if not lines or not re.match(r"^flowchart (TD|TB)$", lines[0]):
    sys.exit("Task graph must start with `flowchart TD`")

bad = []
labels = {}
for line in lines[1:]:
    # Drop edge text like -->|why| so it is not mistaken for a node.
    body = re.sub(r"\|[^|]*\|", "", line)
    # Blank quoted text so words inside a label (`fix(`) are not read as nodes.
    masked = re.sub(r'"[^"]*"', lambda q: '"' + " " * (len(q.group()) - 2) + '"', body)
    for m in re.finditer(r"\b([A-Za-z][A-Za-z0-9_]*)\s*([\[\(\{>])", masked):
        node, rest = m.group(1), body[m.end():]
        q = re.match(r'"([^"]*)"\]', rest) if m.group(2) == "[" else None
        if not q:
            bad.append(f'{node}: write {node}["type(scope): summary"] in: {line}')
            break
        labels[node] = " ".join(q.group(1).split())
if bad:
    print("unquoted or non-[\"…\"] node labels (Mermaid fails on `(` inside an unquoted label):", file=sys.stderr)
    for b in bad:
        print("  " + b, file=sys.stderr)
    sys.exit(1)
if not labels:
    sys.exit('Task graph has no nodes; write A["type(scope): summary"] --> B["…"]')
if len(labels) > 8:
    sys.exit(f"Task graph has {len(labels)} nodes; the cap is 8 (split into two cards)")

tasks_sec = section("Tasks") or ""
tasks = [" ".join(t.strip().strip("`").split()) for t in re.findall(r"(?m)^\s*- \[[ xX]\] (.+)$", tasks_sec)]
graph_set, task_set = set(labels.values()), set(tasks)
if graph_set != task_set:
    for l in sorted(graph_set - task_set):
        print(f"in Task graph, not in Tasks: {l}", file=sys.stderr)
    for t in sorted(task_set - graph_set):
        print(f"in Tasks, not in Task graph: {t}", file=sys.stderr)
    sys.exit(1)
if len(tasks) != len(task_set):
    sys.exit("Tasks lists a node more than once")
print(f"task graph ok: {len(labels)} quoted nodes match Tasks")
PY
