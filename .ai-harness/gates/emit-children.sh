#!/usr/bin/env bash
# Create the accepted children on the build board and submit them to plan.
# Native emit is not a publish type yet; this command uses the card API and is safe to retry.
set -euo pipefail
python3 - <<'PY'
import json, os, pathlib, re, sys, urllib.error, urllib.request

KINDS = {"defect", "refactor", "gap", "improvement"}
addr = os.environ.get("HARNESS_ADDR", "127.0.0.1:8741")
base = addr if addr.startswith("http://") or addr.startswith("https://") else "http://" + addr
card_path = os.environ["HARNESS_CARD"]
out_path = os.environ["HARNESS_OUTPUT"]

def die(msg):
    sys.exit(msg)

def call(method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base + path, data=data, method=method)
    if body is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req) as resp:
            raw = resp.read()
            return json.loads(raw) if raw else {}
    except urllib.error.HTTPError as err:
        detail = err.read().decode("utf-8", "replace")
        die(f"{method} {path} failed: {err.code} {detail}")

def section(text, name):
    m = re.search(rf"(?ms)^## {re.escape(name)}[ \t]*\n(.*?)(?=^## |\Z)", text)
    return None if m is None else m.group(1)

def front_id(text):
    m = re.search(r"(?m)^id:\s*(\S+)\s*$", text)
    if not m:
        die("idea card has no id")
    return m.group(1)

def parse_children(text):
    body = section(text, "Children")
    if body is None:
        die("no ## Children section")
    children = []
    for block in re.split(r"(?m)^###[ \t]+", body)[1:]:
        lines = block.splitlines()
        title = " ".join(lines[0].split())
        fields = {}
        for line in lines[1:]:
            m = re.match(r"^(kind|docs|depends_on|scope|context):[ \t]*(.*)$", line.strip())
            if m:
                fields[m.group(1)] = m.group(2).strip()
        if fields.get("kind") not in KINDS or not fields.get("scope") or not fields.get("context"):
            die(f"child {title!r} is incomplete")
        deps = [] if fields.get("depends_on", "none") in ("", "none") else [d.strip() for d in fields["depends_on"].split(",") if d.strip()]
        children.append({"title": title, "kind": fields["kind"], "scope": fields["scope"], "context": fields["context"], "depends_on": deps})
    if not children:
        die("Children has no ### child")
    return children

def yaml_quote(value):
    return json.dumps(value)

def render(child, parent, dep_ids):
    deps = "[]" if not dep_ids else "[" + ", ".join(yaml_quote(d) for d in dep_ids) + "]"
    return (
        "---\n"
        f"title: {yaml_quote(child['title'])}\n"
        "template: story\n"
        f"kind: {child['kind']}\n"
        f"depends_on: {deps}\n"
        "---\n\n"
        "## Scope\n\n"
        f"{child['scope']}\n\n"
        f"Builds on: idea {parent}\n\n"
        "## Context\n\n"
        f"{child['context']}\n"
    )

def board_ids(snapshot, project, board):
    ids = []
    for proj in snapshot.get("projects") or []:
        if proj.get("name") != project:
            continue
        for b in proj.get("boards") or []:
            if b.get("id") != board:
                continue
            for key in ("draft", "closed", "stranded"):
                ids.extend(card["id"] for card in b.get(key) or [])
            for col in b.get("columns") or []:
                for key in ("ready", "doing", "done", "published"):
                    ids.extend(card["id"] for card in col.get(key) or [])
    return ids

text = pathlib.Path(card_path).read_text()
parent = front_id(text)
children = parse_children(text)
snapshot = call("GET", "/boards")
project = None
for proj in snapshot.get("projects") or []:
    for b in proj.get("boards") or []:
        for key in ("draft", "closed", "stranded"):
            if any(card.get("id") == parent for card in b.get(key) or []):
                project = proj.get("name")
        for col in b.get("columns") or []:
            for key in ("ready", "doing", "done", "published"):
                if any(card.get("id") == parent for card in col.get(key) or []):
                    project = proj.get("name")
if not project:
    die("idea card is not on a served board")

def card_parent(card):
    summary = card.get("parent")
    if isinstance(summary, dict) and summary.get("id"):
        return str(summary["id"])
    fields = card.get("fields") or {}
    return str(fields.get("parent") or "")

existing = {}
for cid in board_ids(snapshot, project, "build"):
    card = call("GET", "/cards/" + cid)
    if card_parent(card) == parent:
        existing[card.get("title")] = card

created = []
for child in children:
    found = existing.get(child["title"])
    if found is None:
        found = call("POST", "/cards", {
            "project": project,
            "board": "build",
            "template": "story",
            "content": render(child, parent, []),
            "parent": parent,
        })
        existing[child["title"]] = found
    created.append(found)

title_ids = {child["title"]: card["id"] for child, card in zip(children, created)}
emitted = []
for child, card in zip(children, created):
    dep_ids = []
    for dep in child["depends_on"]:
        dep_ids.append(title_ids.get(dep, dep))
    content = render(child, parent, dep_ids)
    current = call("GET", "/cards/" + card["id"])
    if current.get("position", {}).get("column") != "closed":
        call("PUT", "/cards/" + card["id"] + "/content", {"content": content, "revision": current.get("revision")})
        current = call("GET", "/cards/" + card["id"])
    if current.get("position", {}).get("column") == "draft":
        current = call("POST", "/cards/" + card["id"] + "/submit")
    if current.get("position", {}).get("column") == "draft":
        die(f"child {card['id']} stayed in draft")
    emitted.append(card["id"])

pathlib.Path(out_path).write_text(json.dumps({
    "summary": f"emitted {len(emitted)} children to build",
}) + "\n")
print(f"emit-children ok: {','.join(emitted)}")
PY
