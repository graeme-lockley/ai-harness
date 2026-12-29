#!/usr/bin/env bash
# Children is an exact set the emit step can create on the build board.
set -euo pipefail
card="${HARNESS_CARD:?}"
python3 - "$card" <<'PY'
import pathlib, re, sys

KINDS = {"defect", "refactor", "gap", "improvement"}

def section(text, name):
    m = re.search(rf"(?ms)^## {re.escape(name)}[ \t]*\n(.*?)(?=^## |\Z)", text)
    return None if m is None else m.group(1)

def placeholder(value):
    return " ".join(value.split()) in ("", "…", "...")

text = pathlib.Path(sys.argv[1]).read_text()
documents = section(text, "Documents")
children = section(text, "Children")
if documents is None:
    sys.exit("no ## Documents section")
if children is None:
    sys.exit("no ## Children section")

blocks = re.split(r"(?m)^###[ \t]+", children)
heads = blocks[1:]
if not heads:
    sys.exit("Children has no ### child")

parsed = []
problems = []
titles = []
for block in heads:
    lines = block.splitlines()
    title = " ".join(lines[0].split())
    fields = {}
    for line in lines[1:]:
        m = re.match(r"^(kind|docs|depends_on|scope|context):[ \t]*(.*)$", line.strip())
        if m:
            fields[m.group(1)] = m.group(2).strip()
    titles.append(title)
    if placeholder(title):
        problems.append("a child title is empty")
    for key in ("kind", "docs", "depends_on", "scope", "context"):
        if key not in fields or placeholder(fields.get(key, "")):
            problems.append(f"{title}: missing {key}")
    if fields.get("kind") not in KINDS:
        problems.append(f"{title}: kind must be defect, refactor, gap or improvement")
    if fields.get("docs") not in ("yes", "no"):
        problems.append(f"{title}: docs must be yes or no")
    parsed.append((title, fields))

if len(titles) != len(set(titles)):
    problems.append("child titles must be unique")

docs = [title for title, fields in parsed if fields.get("docs") == "yes"]
wants_docs = " ".join(documents.split()) not in ("None.", "None", "none")
if wants_docs and len(docs) != 1:
    problems.append("Documents names a change, so exactly one child must have docs: yes")
if not wants_docs and docs:
    problems.append("Documents is None, so no child may have docs: yes")
if docs:
    doc = docs[0]
    for title, fields in parsed:
        if title == doc:
            if fields.get("kind") != "gap":
                problems.append(f"{doc}: a docs child must have kind: gap")
            if fields.get("depends_on") != "none":
                problems.append(f"{doc}: a docs child must have depends_on: none")
            continue
        deps = [] if fields.get("depends_on") in (None, "none") else [d.strip() for d in fields["depends_on"].split(",")]
        if doc not in deps:
            problems.append(f"{title}: must depend on the docs child {doc}")

known = set(titles)
for title, fields in parsed:
    raw = fields.get("depends_on", "")
    if raw in ("", "none"):
        continue
    for dep in [d.strip() for d in raw.split(",") if d.strip()]:
        if dep not in known and not re.fullmatch(r"[0-9a-fA-F-]{4,}", dep):
            problems.append(f"{title}: depends_on {dep!r} is not a sibling title or a card id")

graph = {}
for title, fields in parsed:
    raw = fields.get("depends_on", "")
    deps = []
    if raw not in ("", "none"):
        for dep in [d.strip() for d in raw.split(",") if d.strip()]:
            if dep in known and dep not in deps:
                deps.append(dep)
    graph[title] = deps


def find_cycle():
    done = set()

    def walk(node, path):
        for dep in graph.get(node, []):
            if dep in path:
                return path[path.index(dep):] + [dep]
            if dep in done:
                continue
            got = walk(dep, path + [dep])
            if got:
                return got
        done.add(node)
        return None

    for title in titles:
        if title in done:
            continue
        got = walk(title, [title])
        if got:
            return got
    return None


cycle = find_cycle()
if cycle:
    problems.append("children dependency cycle: " + " → ".join(cycle))

if problems:
    sys.exit("children not ready:\n" + "\n".join(problems))
print(f"children-ready ok: {len(parsed)}")
PY
