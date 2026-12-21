#!/usr/bin/env bash
set -euo pipefail
. "$(dirname "$0")/harness-env.sh"
go test -race ./internal/... ./cmd/...
echo "race clean"
