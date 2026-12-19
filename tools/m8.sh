#!/usr/bin/env bash
# Manage the M8 over USB with tycmd (get it with tools/fetch.sh tycmd):
#
#   tools/m8.sh list            the M8 as tycmd sees it
#   tools/m8.sh reset           reboot the M8 (playback stops; what is not saved
#                               may be lost). Only when the user asks.
#   tools/m8.sh flash [HEX]     USB firmware update (default: the pinned
#                               version, tools/firmware/m8-model02-*.hex)
#
# OMM8_BOARD picks one board (tycmd --board, e.g. its serial) when several
# Teensy boards are plugged in.
set -euo pipefail
TOOLS=$(cd "$(dirname "$0")" && pwd)
TYCMD=$TOOLS/bin/tycmd
[ -x "$TYCMD" ] || { echo "no $TYCMD: run tools/fetch.sh tycmd" >&2; exit 1; }
BOARD=()
[ -n "${OMM8_BOARD:-}" ] && BOARD=(--board "$OMM8_BOARD")

case "${1:-}" in
  list) exec "$TYCMD" list --verbose ;;
  reset) exec "$TYCMD" reset "${BOARD[@]}" ;;
  flash)
    hex=${2:-}
    if [ -z "$hex" ]; then
      # shellcheck source=tools/pins.sh
      . "$TOOLS/pins.sh"
      hex=$TOOLS/firmware/m8-model02-$M8FW_VERSION.hex
      [ -f "$hex" ] || { echo "no $hex: run tools/fetch.sh firmware" >&2; exit 1; }
    fi
    exec "$TYCMD" upload "${BOARD[@]}" "$hex"
    ;;
  *) sed -n '2,10p' "$0" >&2; exit 2 ;;
esac
