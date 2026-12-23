---
name: spec-spine
description: >-
  Keep Conceptual, Architecture, Technical design, and the API package consistent
  with the code. Use when planning or reviewing a change that alters behaviour,
  restart, land, evidence, or a wire field.
---

# Spec spine

Authority, in order:

1. `docs/conceptual-design.md` — invariants and operations. If an invariant must move, it moves here first.
2. `docs/architecture.md` — deployment, ownership, sync vs async. Must not contradict Conceptual.
3. `docs/api/openapi.yaml` and `docs/api/asyncapi.yaml` — the wire. If the wire must change, the package changes first.
4. `docs/technical-design.md` — how the server realises the above. Must not invent commands or fields that contradict 1–3.
5. `docs/adr/` — hard-to-reverse choices. Design prose states the binding, not the debate.

`docs/README.md` is the rule that the later document must not fork a second list.

## When you change behaviour

- If restart, land, publish-failure, or on-`main` evidence changes, update Conceptual **and** Architecture in the same slice as the code, or the code is lying.
- If an HTTP path or schema changes, edit `docs/api/openapi.yaml` and run `go generate ./api`. Never hand-edit `api/api.gen.go`.
- Technical design rows that are settled must match the code; open-decision tables must not still list a settled topic.
- `internal/docsguard` pins some doc sentences word for word. Before rewording a doc, search
  `internal/docsguard/*_test.go` for the text you are changing; if you reword a pinned
  sentence, update the guard in the same commit, or the coverage gate fails.

## Do not

- “Fix” Conceptual by implementing an interview answer and leaving Conceptual describing the old rule.
- Add a wire field only in Technical prose.
