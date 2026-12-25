#!/usr/bin/env bash
set -euo pipefail
. "$(dirname "$0")/harness-env.sh"
GO_RACE=1 SKIP_RUNNER=1 ./scripts/check-coverage.sh
