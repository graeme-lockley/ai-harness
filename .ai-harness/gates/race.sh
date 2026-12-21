#!/usr/bin/env bash
set -euo pipefail
go test -race ./internal/... ./cmd/...
echo "race clean"
