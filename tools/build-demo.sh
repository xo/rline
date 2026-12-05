#!/bin/sh
# Build the isocline demo program, which the capture harness records.
#
# The build writes to .build/ and never writes inside isocline/, because
# isocline/ is a separate git repository that this project does not change.
#
# isocline/src/isocline.c includes every other source file, so one gcc command
# builds the whole library.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
src="$root/isocline"
out="$root/.build"

if [ ! -f "$src/src/isocline.c" ]; then
  echo "no isocline source at $src" >&2
  echo "clone https://github.com/daanx/isocline into $src, and check out the commit in internal/pin/isocline.commit" >&2
  exit 1
fi
. "$root/tools/pin.sh"

# With CC=x86_64-w64-mingw32-gcc the demo is built for Windows, and gcc adds
# .exe to the name. The recordings on Windows are made from it (D135).
name=example
case "${CC:-gcc}" in
*mingw*) name=example.exe ;;
esac

mkdir -p "$out"
# No -Wall. The unity build reports every unused static function, which is
# inherent to including all sources into one translation unit.
${CC:-gcc} -std=c99 -O2 \
  -I"$src/include" \
  -o "$out/$name" \
  "$src/src/isocline.c" \
  "$src/test/example.c"

pin_stamp "$out/$name"
echo "built $out/$name"
