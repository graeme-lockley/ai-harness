---
name: spec-spine
description: >-
  Keep the conceptual design, architecture, technical design and API contract
  consistent with the code. Use when planning or reviewing a change that alters
  behaviour, restart, land, evidence or a wire field.
---

# Spec spine

Authority, in order:

1. The project's conceptual design — invariants and operations. If an invariant must move, it moves here first.
2. The project's architecture doc — deployment, ownership, sync vs async. Must not contradict Conceptual.
3. The project's API contract — the wire. If the wire must change, the contract changes first.
4. The project's technical design — how the server realises the above. Must not invent commands or fields that contradict 1–3.
5. The project's decision records — hard-to-reverse choices. Design prose states the binding, not the debate.

The project's docs index is the rule that the later document must not fork a second list.

## When you change behaviour

- If restart, land, publish-failure, or on-`main` evidence changes, update Conceptual **and** Architecture in the same slice as the code, or the code is lying.
- If an HTTP path or schema changes, edit the project's API contract and run its generated-code command. Never hand-edit generated code.
- Technical design rows that are settled must match the code; open-decision tables must not still list a settled topic.
- The project's docs guards may pin some doc sentences word for word. Before rewording a doc, search the guards for the text you are changing; if you reword a pinned sentence, update the guard in the same commit, or the coverage gate fails.

## Do not

- “Fix” Conceptual by implementing an interview answer and leaving Conceptual describing the old rule.
- Add a wire field only in Technical prose.
