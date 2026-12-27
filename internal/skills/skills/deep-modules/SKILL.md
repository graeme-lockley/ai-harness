---
name: deep-modules
description: >-
  Design deep modules: a lot of behaviour behind a small interface at a clean
  seam, tested through that interface. Use when planning or building a change
  that adds or moves a seam.
---

# Deep modules

Use these words exactly: **module**, **interface**, **implementation**, **depth**, **seam**,
**adapter**, **leverage**, **locality**.

A **deep** module hides a lot of behaviour behind a small interface. A **shallow** one makes
the caller learn almost as much as the body.

When you add land, git, or publish behaviour:

- Put git steps behind one git adapter rather than the card model.
- Put “is this on main?” behind one function shared by workspace and repository callers.
- A lower adapter must not return the caller's result type — the caller owns its result type.
- Prefer one publish method over duplicated command pairs in several packages.

Tests go through the interface. A force-push bug is a test through the interface with a `+`
branch name, not a hope that configuration will not contain `+`.
