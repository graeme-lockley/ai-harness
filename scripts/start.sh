#!/usr/bin/env bash
# Start the harness server and web UI from this checkout. All arguments are forwarded to
# bin/harness-server; build first with ./scripts/build.sh.
# HARNESS_ADDR (default 127.0.0.1:8741) is the server address the UI dials; set it to match
# --listen when overriding the server's default. PORT (default 8742) is the UI listen port.
# The script supervises both processes: Ctrl-C, SIGTERM, or either process exiting stops the
# other. The palette restart updater replaces both processes with a detached pair.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
server="$root/bin/harness-server"
ui="$root/bin/harness-ui"

for bin in "$server" "$ui"; do
  if [ ! -x "$bin" ]; then
    echo "start: missing $bin; run ./scripts/build.sh first" >&2
    exit 1
  fi
done

cd "$root"
export HARNESS_ADDR="${HARNESS_ADDR:-127.0.0.1:8741}"

server_pid=""
ui_pid=""

cleanup() {
  local status=$?
  trap - EXIT INT TERM HUP
  for pid in "$server_pid" "$ui_pid"; do
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
    fi
  done
  for pid in "$server_pid" "$ui_pid"; do
    if [ -n "$pid" ]; then
      wait "$pid" 2>/dev/null || true
    fi
  done
  exit "$status"
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

"$server" "$@" &
server_pid=$!
"$ui" &
ui_pid=$!

# Wait until either process exits, then stop the other in cleanup.
while kill -0 "$server_pid" 2>/dev/null && kill -0 "$ui_pid" 2>/dev/null; do
  sleep 0.2
done

status=0
if ! kill -0 "$server_pid" 2>/dev/null; then
  wait "$server_pid" || status=$?
elif ! kill -0 "$ui_pid" 2>/dev/null; then
  wait "$ui_pid" || status=$?
fi
exit "$status"
