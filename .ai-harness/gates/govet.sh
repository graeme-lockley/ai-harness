#!/usr/bin/env bash
set -euo pipefail
go vet ./...
echo "go vet clean"
