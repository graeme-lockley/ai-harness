---
name: conventional-commits
description: >-
  Format git commits as Conventional Commits 1.0.0 with a Card: <guid> footer.
  Use when creating commits on a card branch.
---

# Conventional Commits

```
<type>[optional scope]: <description>

[optional body]

Card: <guid>
```

Types: `feat`, `fix`, `docs`, `refactor`, `test`, `perf`, `build`, `ci`, `chore`, `style`, `revert`.

- Description is why, in the imperative, not a file list.
- **Always** footer `Card: <id>` from the card frontmatter.
- Do not `git commit --amend` a commit that has been pushed.
- Do not skip hooks.
- One graph node, one commit. Split mixed work.

A missing `Card: <id>` footer on a commit this branch carries after the card branch is rebased onto the project's main branch is the build agent's to fix on this branch, not a stuck gate outside the card.
