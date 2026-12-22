#!/usr/bin/env bash
# Fail a card branch that no longer rebases cleanly onto origin/main.
set -euo pipefail
go run ./cmd/harness branch check
