#!/bin/sh
# Starts the real binary on throwaway branches for the Playwright check. Copies are capped at 4 MB/s so a move takes
# a few seconds and its progress can be seen.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT INT TERM
mkdir -p "$root/fast/2026-12-04_unboxing/A" "$root/fast/2026-11-20_travel/day 1" "$root/fast/old_renders" "$root/slow" \
  "$root/data"
head -c 12000000 /dev/urandom > "$root/fast/2026-12-04_unboxing/A/C0001.MP4"
head -c 300000 /dev/urandom > "$root/fast/2026-12-04_unboxing/A/C0002.MP4"
head -c 200000 /dev/urandom > "$root/fast/2026-11-20_travel/C0101.MP4"
head -c 100000 /dev/urandom > "$root/fast/2026-11-20_travel/day 1/C0003.MP4"
head -c 100000 /dev/urandom > "$root/fast/old_renders/render1.mov"
head -c 100000 /dev/urandom > "$root/fast/old_renders/render2.mov"
head -c 5000 /dev/urandom > "$root/fast/notes.txt"
find "$root/fast" -type f -exec touch -t 202601010000 {} +
MERGEFS_FAST="$root/fast" MERGEFS_SLOW="$root/slow" MERGEFS_DATA="$root/data" \
MERGEFS_ADDR=127.0.0.1:18494 MERGEFS_TOKEN=e2e-token MERGEFS_SETTLE=1s MERGEFS_RECENT=1s \
MERGEFS_COPY_LIMIT_MBPS=4 MERGEFS_FAST_MARGIN_PERCENT=0 MERGEFS_FAST_MARGIN_GB=0 "$here/../../bin/mergefs"
