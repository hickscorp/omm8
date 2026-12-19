#!/usr/bin/env bash
# m8call.sh TOOL [JSON]: one MCP tool call through a running bridge's /call
# (the web UI's Tools card), so the bridge keeps the M8 and the web UI shows
# every move. Prints the tool's text, then its duration; "ERROR " marks a
# tool error. OMM8_UI picks another bridge address (default 127.0.0.1:8008).
#   tools/dev/m8call.sh m8_state
#   tools/dev/m8call.sh m8_play '{"song_row":"00"}'
set -euo pipefail

if [[ $# -lt 1 ]]; then
  echo "usage: $0 TOOL [JSON]" >&2
  exit 2
fi
tool=$1
args=${2:-'{}'}
ui=${OMM8_UI:-127.0.0.1:8008}

# The bridge refuses a POST without the X-OMM8 header (a guard against other
# web pages).
jq -n --arg t "$tool" --argjson a "$args" '{tool: $t, arguments: $a}' |
  curl -sS -X POST -H 'X-OMM8: 1' -H 'Content-Type: application/json' --data-binary @- "http://$ui/call" |
  jq -r '(if .error then "ERROR " else "" end) + .text + "\n(" + (.seconds | tostring) + " s)"'
