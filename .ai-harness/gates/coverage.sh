#!/usr/bin/env bash
set -euo pipefail
. "$(dirname "$0")/harness-env.sh"
./scripts/check-coverage.sh
