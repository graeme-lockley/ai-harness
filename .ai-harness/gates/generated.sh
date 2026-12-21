#!/usr/bin/env bash
# api/api.gen.go must match docs/api/openapi.yaml; never hand-edit generated files.
set -euo pipefail
if git diff --name-only origin/main...HEAD | grep -q '^docs/api/openapi.yaml$'; then
  go generate ./api
  if ! git diff --quiet -- api/api.gen.go; then
    echo "api/api.gen.go is out of date with docs/api/openapi.yaml; run go generate ./api" >&2
    git diff --stat -- api/api.gen.go >&2
    exit 1
  fi
fi
if git diff origin/main...HEAD -- '*.gen.go' | grep -q .; then
  if ! git diff --name-only origin/main...HEAD | grep -q '^docs/api/openapi.yaml$'; then
    echo "generated files changed without docs/api/openapi.yaml; do not hand-edit *.gen.go" >&2
    exit 1
  fi
fi
echo "generated files ok"
