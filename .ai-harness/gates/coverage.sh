#!/usr/bin/env bash
set -euo pipefail
. "$(dirname "$0")/harness-env.sh"
SKIP_RUNNER=1 ./scripts/check-coverage.sh
