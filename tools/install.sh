#!/usr/bin/env bash
# Install the dev build, bin/omm8, as ~/.local/bin/omm8 (or DIR/omm8):
#
#   tools/install.sh [DIR]
#
# Run it on the host: it needs only bash and coreutils, and builds nothing
# (the host may have no Go). Build first with `make build` in the dev
# container. The binary is copied next to the old one, then renamed over
# it, so an omm8 already running keeps going.
set -euo pipefail
repo=$(cd "$(dirname "$0")/.." && pwd)
src=$repo/bin/omm8
dir=${1:-$HOME/.local/bin}

if [ ! -x "$src" ]; then
  echo "no $src: run make build in the dev container first" >&2
  exit 1
fi
mkdir -p "$dir"
cp "$src" "$dir/.omm8.tmp"
chmod 0755 "$dir/.omm8.tmp"
mv -f "$dir/.omm8.tmp" "$dir/omm8"
echo "installed $("$dir/omm8" version) as $dir/omm8"
case ":$PATH:" in
*":$dir:"*) ;;
*) echo "note: $dir is not on your PATH" >&2 ;;
esac
