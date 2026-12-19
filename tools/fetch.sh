#!/usr/bin/env bash
# Download and verify omm8's external tools (gitignored, under tools/):
#
#   tools/fetch.sh tycmd      tools/bin/tycmd (from the TyTools RPM)
#   tools/fetch.sh firmware   tools/firmware/m8-model02-<version>.{hex,bin}
#   tools/fetch.sh manual     tools/cache/manual.pdf and manual.txt
#   tools/fetch.sh all        all of the above (default)
#
# Downloads are kept in tools/cache/ and checked against tools/pins.sh: a
# file whose hash differs is deleted and the script stops.
set -euo pipefail
TOOLS=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=tools/pins.sh
. "$TOOLS/pins.sh"
CACHE=$TOOLS/cache
mkdir -p "$CACHE" "$TOOLS/bin" "$TOOLS/firmware"

# fetch URL SHA256 FILE: download unless already there, then verify.
fetch() {
  local url=$1 sum=$2 file=$3
  if [ ! -f "$file" ]; then
    echo "downloading $(basename "$file")" >&2
    curl -fsSL -o "$file.part" "$url"
    mv "$file.part" "$file"
  fi
  verify "$sum" "$file"
}

# verify SHA256 FILE: the file's hash, or delete it and fail.
verify() {
  if ! echo "$1  $2" | sha256sum -c --quiet - 2>/dev/null; then
    echo "SHA-256 mismatch for $2 (expected $1): deleted" >&2
    rm -f "$2"
    exit 1
  fi
}

get_tycmd() {
  local rpm=$CACHE/tytools.rpm tmp
  fetch "$TYTOOLS_RPM_URL" "$TYTOOLS_RPM_SHA256" "$rpm"
  tmp=$(mktemp -d)
  # bsdtar reads RPMs directly.
  LC_ALL=C bsdtar -xf "$rpm" -C "$tmp" ./usr/bin/tycmd
  verify "$TYCMD_SHA256" "$tmp/usr/bin/tycmd"
  install -m 0755 "$tmp/usr/bin/tycmd" "$TOOLS/bin/tycmd"
  rm -rf "$tmp"
  echo "tools/bin/tycmd: $("$TOOLS/bin/tycmd" --version 2>&1 | head -1)"
}

get_firmware() {
  local zip=$CACHE/M8Firmware-$M8FW_VERSION.zip
  local out=$TOOLS/firmware/m8-model02-$M8FW_VERSION
  fetch "$M8FW_ZIP_URL" "$M8FW_ZIP_SHA256" "$zip"
  LC_ALL=C unzip -p "$zip" "$M8FW_HEX_PATH" > "$out.hex"
  verify "$M8FW_HEX_SHA256" "$out.hex"
  LC_ALL=C unzip -p "$zip" "$M8FW_BIN_PATH" > "$out.bin"
  verify "$M8FW_BIN_SHA256" "$out.bin"
  echo "tools/firmware/: $(basename "$out").hex (USB flash), $(basename "$out").bin (SD card)"
}

get_manual() {
  fetch "$MANUAL_URL" "$MANUAL_SHA256" "$CACHE/manual.pdf"
  # A "===== PAGE N =====" line before each page, to cite pages by.
  pdftotext -enc UTF-8 "$CACHE/manual.pdf" - |
    awk -v RS='\f' '$0 != "" { printf "\n\n===== PAGE %d =====\n%s", NR, $0 }' > "$CACHE/manual.txt"
  echo "tools/cache/manual.pdf and manual.txt"
}

case "${1:-all}" in
  tycmd) get_tycmd ;;
  firmware) get_firmware ;;
  manual) get_manual ;;
  all) get_tycmd; get_firmware; get_manual ;;
  *) sed -n '2,10p' "$0" >&2; exit 2 ;;
esac
