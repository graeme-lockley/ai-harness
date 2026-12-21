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

- Put git steps behind `gitclient.Exec` (or a tighter interface), not in `cards`.
- Put “is this on main?” behind one function both the workspace and `repos/` call.
- Do not return `gitclient.Landing` from `execute.Git` — the caller owns its result type.
- Prefer `Column.PublishStep()` over a `PublishCommand` / `PublishLand` pair duplicated in
  three packages.

Tests go through the interface. A force-push bug is a test on `Land` with a `+` branch name,
not a hope that YAML will not contain `+`.
