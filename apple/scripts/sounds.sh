#!/bin/sh
# Makes the focus timer's sounds for the app (apple/App/Sounds) from the
# code that makes them for the MyGo version (mygo/internal/sounds):
#   focus-chime-<id>.caf    the end chimes: 16-bit PCM, mono, 44.1 kHz,
#                           which a notification can play too
#   focus-ambient-<id>.m4a  the background loops: AAC, stereo; the app
#                           decodes each into memory and loops it there.
#                           AAC blurs a file's first and last moments, which
#                           would click at the join, so each file has 8192
#                           frames more of the loop at both ends, which the
#                           app cuts off (FocusSounds.loopMargin)
# Run it again after changing a sound, and commit the files.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
out="$here/App/Sounds"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/opentodo-sounds.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
(cd "$here/../mygo" && go run ./internal/sounds/cmd/gensounds -out "$tmp" -rate 44100 -around 8192)
mkdir -p "$out"
rm -f "$out"/focus-chime-*.caf "$out"/focus-ambient-*.m4a
for f in "$tmp"/focus-chime-*.wav; do
	name=$(basename "$f" .wav)
	afconvert -f caff -d LEI16@44100 "$f" "$out/$name.caf"
done
for f in "$tmp"/focus-ambient-*.wav; do
	name=$(basename "$f" .wav)
	afconvert -f m4af -d aac -b 128000 -q 127 "$f" "$out/$name.m4a"
done
ls -l "$out"
