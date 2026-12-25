#!/usr/bin/env bash
# Rebase the card branch onto origin/main before review; abort a conflicted rebase
# so the pooled workspace has no rebase state when the card reworks to build.
set -uo pipefail

status=0
bash .ai-harness/gates/rebase-onto-main.sh || status=$?
if [ "$status" -ne 0 ]; then
  git rebase --abort >/dev/null 2>&1 || true
fi
exit "$status"
