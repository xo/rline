#!/bin/sh
# Build the probe that prints what isocline's the Windows key encoding in tty.c return.
#
# The build writes to .build/ and never writes inside isocline/, because
# isocline/ is a separate git repository that this project does not change.
#
# The probe includes isocline/src/isocline.c, which is the unity build of the
# whole library, so it reaches the static functions in the Windows key encoding in tty.c.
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

mkdir -p "$out"
# No -Wall. The unity build reports every unused static function, which is
# inherent to including all sources into one translation unit.
${CC:-gcc} -std=c99 -O2 \
  -I"$src/include" -I"$src/src" \
  -o "$out/probe-wintty" \
  "$root/tools/probe-wintty.c"

pin_stamp "$out/probe-wintty"
echo "built $out/probe-wintty"
