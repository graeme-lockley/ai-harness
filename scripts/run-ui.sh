#!/usr/bin/env bash
# Run the web UI against a harness server. Uses bin/harness-ui when built, else runs ui/ from
# source with Bun.
# PORT (default 8742) is where the UI listens; HARNESS_ADDR (default 127.0.0.1:8741) is the
# harness server it talks to.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"

if [ -x "$root/bin/harness-ui" ]; then
  exec "$root/bin/harness-ui"
fi
(cd "$root/ui" && bun install && bun run bundle)
exec bun "$root/ui/server.ts"
