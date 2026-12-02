#!/bin/sh
# Build the probe that reads one line with GNU readline from a terminal, so
# that a recording under a pseudo-terminal can show how long readline waits
# for the rest of a key sequence.
#
# It links the GNU readline of the system, through its public API, and needs
# its headers: readline 8.3 here, from the readline package. The recordings
# are made on Linux. The build writes to .build/, and the probe is never part
# of the Go module.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
out="$root/.build"

mkdir -p "$out"
${CC:-gcc} -std=c99 -O2 -Wall \
  -o "$out/probe-waits" \
  "$root/tools/probe-waits.c" \
  -lreadline

echo "built $out/probe-waits"
