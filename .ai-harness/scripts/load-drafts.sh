#!/usr/bin/env bash
# Load the review-finding cards into draft on board `build`. Does not submit.
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
harness="${HARNESS_BIN:-$root/bin/harness}"
addr="${HARNESS_LOAD_ADDR:-127.0.0.1:8741}"
cd "$root"
for f in \
  .ai-harness/cards/78f5bd1d-c954-45d1-aea5-cd0fb83f20fa-land-git-safety.md \
  .ai-harness/cards/44ef354d-3c10-469d-a18f-1e5841402cc6-land-pull-lock.md \
  .ai-harness/cards/afca27dd-34af-4a02-92ff-edaea95cc43a-align-land-spine.md \
  .ai-harness/cards/c9b08650-a29c-4b1e-b0ab-81a0ce06bb36-restart-publish.md \
  .ai-harness/cards/7a5bb174-5f07-4cad-b21c-413eb1dc342c-pull-before-pass.md \
  .ai-harness/cards/96153261-9e58-4b7a-8ffc-a23aa8cb8a4d-strand-missing-column.md \
  .ai-harness/cards/43da7e2c-588e-4bfe-98a8-84cd2400eb21-rematerialize-edit.md \
  .ai-harness/cards/2bd06d97-423e-44e2-8988-5ac92b048965-wake-all-capacity.md \
  .ai-harness/cards/3859ac85-915e-4863-9b2a-80d90c3ac7cb-stale-docs-cli.md \
  .ai-harness/cards/a1c3e8f0-2b7d-4c91-9e44-6f0d1a2b3c4d-event-kinds.md \
  .ai-harness/cards/741a5e09-d78d-43e3-bf49-982a3574ea59-publish-step-seam.md \
  .ai-harness/cards/3395102f-1355-45d7-8c8d-7ca7130b75a6-interrupt-land-tests.md \
  .ai-harness/cards/cd12b57b-08ed-4c13-9db2-d29162bda64b-land-operator-ux.md \
  .ai-harness/cards/5d2e7a19-3c84-4b6f-a1d0-9e8f2c7b4a63-command-env-isolation.md \
  .ai-harness/cards/9b41c6e2-7d05-4a8f-b3e1-2c6f0a9d8e17-rework-path.md \
  .ai-harness/cards/89a8193c-ec4e-4c37-9ad5-20f763675465-land-timeout-wording.md \
  .ai-harness/cards/0e8ffe99-dd4c-408c-bc8a-62f204966e40-health-mirror-pull.md \
  .ai-harness/cards/0b38756c-411c-47e6-8036-f21de5294757-ui-testable.md
do
  "$harness" card new --addr "$addr" --board build --template story --project graeme-lockley/ai-harness --from "$f"
done
echo "drafts loaded; not submitted"
