#!/usr/bin/env bash
# Rebase the card branch onto origin/main and push it with a lease before the agent starts.
set -euo pipefail
go run ./cmd/harness branch rebase
