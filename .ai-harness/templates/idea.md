---
id: idea
version: 1
fields:
  - name: kind
    type: enum
    values: [idea]
    guidance: "Always idea. Delivery work uses the story template."
  - name: depends_on
    type: list
    guidance: "Card ids only, never commits or branches: other idea cards this idea waits on. Leave empty when none."
sections:
  - heading: Intent
    guidance: "The outcome you want, in a few sentences. What should be true when this idea is done."
  - heading: Scope
    guidance: "What is in, what is out, and who it is for."
  - heading: Questions
    kind: checklist
    guidance: "One checkbox per open question. Leave the box unticked and `Answer:` empty until the question is answered. Tick the box only when the answer is written. The questions gate checks that an answer is present; it does not judge whether the answer is good enough."
  - heading: Decisions
    guidance: "The choices the answers settle. Name the rejected alternative when one was real."
  - heading: Documents
    guidance: "Write `None.` when no document or ADR changes. Otherwise name each path and the change. A real document change becomes one docs child."
  - heading: Children
    guidance: "Proposed delivery cards. Shape may describe them in prose. Refine rewrites this section as exact children the emit step can create."
views:
  - id: shape
    label: Shape
    sections: [Intent, Scope, Questions]
  - id: refine
    label: Refine
    sections: [Decisions, Documents, Children]
---

## Intent

…

## Scope

…

## Questions

- [ ] …
  Answer: …

## Decisions

…

## Documents

…

## Children

…
