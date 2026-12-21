#!/usr/bin/env bash
set -euo pipefail
bad="$(gofmt -l . | grep -v '/vendor/' || true)"
if [ -n "$bad" ]; then
  echo "gofmt needed:" >&2
  echo "$bad" >&2
  exit 1
fi
echo "gofmt clean"
