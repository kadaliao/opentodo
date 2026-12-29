#!/bin/bash
# Screenshots of the MyGo client on a Mac, the same way apple/scripts/shot.sh
# takes the Swift app's (docs/mygo.md, "macOS 上的样子"):
#
#   mygo/scripts/mac/shot.sh <route> <out.png> [OT_…=value …]
#   mygo/scripts/mac/shot.sh --pair <route> <out-prefix> [OT_…=value …]   # Swift | MyGo, side by side
#   mygo/scripts/mac/shot.sh --build                       # only build the app; opened from
#                                                          # the Finder it shows the demo on a
#                                                          # fresh temporary database
#
# <route> is an -OTOpen route (internal/app/debug_open.go; the Swift names:
# smart:today, list:work, task:report, calendar:month, habits, settings:general …).
# Each shot starts from a fresh temporary database filled with the Swift
# app's demo (-OTSeed demo), on a debug build (the otdebug tag) with its own
# bundle identifier and name, so it can't be mistaken for the real app: it
# never opens the app's own data directory.
#
# Options, in the environment or as OT_…=value arguments at the end (as
# apple/scripts/shot.sh):
#   OT_NO_BUILD=1         use the last build
#   OT_APPEARANCE=dark    light (default) or dark
#   OT_TIME=HH:MM         the app's clock stands still at this time today (default 10:30)
#   OT_WINDOW_SIZE=WxH    the window's size (default 1180x760)
#   OT_SEED=              no demo (default demo)
#   OT_VISIBLE=1          leave the window where it can be seen (by default
#                         it goes behind the desktop picture)
#   OT_MAC_METHOD=…       `window` screencaptures the window (needs the screen
#                         recording permission for the terminal, and an
#                         unlocked screen); `self` has the app capture its
#                         own window (-OTSnapshot; no permission). Default:
#                         window if the permission is there, else self.
#   OT_MATERIAL=glass     the window's material (sidebar by default; none)
#   OT_BACKDROP=1         stripes of known colours under the window, in the
#                         same app, for its material to show (MyGo only)
#   OT_COMPOSITE=1        capture the window with what is under it (its
#                         backdrop), as the screen shows it (wincap.swift);
#                         by default the window alone, as screencapture -l;
#                         needs the screen recording permission
#   OT_ACTIVE=            draw the window as an inactive one (by default it
#                         keeps the active look, as the Swift app's shots have)
#
# The app starts in the background (`open -g`, MyGo's background launch:
# it never comes to the front), and quits after the shot.
set -euo pipefail
MYGO="$(cd "$(dirname "$0")/../.." && pwd)"
APPLE="$(cd "$MYGO/../apple" && pwd)"
NAME="OpenTodo MyGo Shots"
BUNDLE_ID=com.liaoxingyi.opentodo.mygo.shots
APP="$MYGO/build/shots/$NAME.app"

# OT_…=value arguments at the end, as if they were in the environment: only
# the options above, as apple/scripts/shot.sh does.
args=()
for a in "$@"; do
  case "$a" in
    OT_NO_BUILD=*|OT_APPEARANCE=*|OT_TIME=*|OT_WINDOW_SIZE=*|OT_SEED=*|OT_VISIBLE=*|OT_MAC_METHOD=*|\
    OT_MATERIAL=*|OT_BACKDROP=*|OT_COMPOSITE=*|OT_ACTIVE=*)
      export "${a?}" ;;
    OT_*=*) echo "$0: ${a%%=*} isn't an option of this script" >&2; exit 2 ;;
    *) args+=("$a") ;;
  esac
done
set -- ${args[@]+"${args[@]}"}
export OT_TIME="${OT_TIME:-10:30}"
seed="${OT_SEED-demo}"

usage() {
  echo "usage: $0 <route> <out.png> [OT_…=value …]" >&2
  echo "       $0 --pair <route> <out-prefix> [OT_…=value …]" >&2
  echo "       $0 --build" >&2
  exit 2
}

abs() { case "$1" in /*) echo "$1" ;; *) echo "$PWD/$1" ;; esac; }

build() {
  [ -n "${OT_NO_BUILD:-}" ] && [ -x "$APP/Contents/MacOS/opentodo-shots" ] && return
  mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
  (cd "$MYGO" && go build -tags otdebug -o "$APP/Contents/MacOS/opentodo-shots" .)
  cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>$BUNDLE_ID</string>
  <key>CFBundleName</key><string>$NAME</string>
  <key>CFBundleExecutable</key><string>opentodo-shots</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>0.0.0</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
</dict></plist>
PLIST
  cp "$MYGO/resources/icon.png" "$APP/Contents/Resources/icon.png"
}

helper() {
  local h="$MYGO/build/shots/windowid"
  if [ ! -x "$h" ] || [ "$APPLE/scripts/windowid.swift" -nt "$h" ]; then
    xcrun swiftc -O "$APPLE/scripts/windowid.swift" -o "$h" 2>/dev/null
  fi
  echo "$h"
}

# Takes screenshots with "$@" (which must write $out) until two in a row are
# the same, so loading and animations have finished.
settle() {
  local last="" now i
  for i in $(seq 1 15); do
    "$@"
    now="$(shasum "$out" | cut -d' ' -f1)"
    [ "$now" = "$last" ] && return 0
    last="$now"
    sleep 1
  done
  echo "warning: the screen kept changing; kept the last shot" >&2
}

app_pid=""
tmp=""
stop_app() {
  if [ -n "$app_pid" ]; then
    kill "$app_pid" 2>/dev/null || true
    local i
    for i in $(seq 1 20); do kill -0 "$app_pid" 2>/dev/null || break; sleep 0.25; done
    kill -9 "$app_pid" 2>/dev/null || true
    app_pid=""
  fi
  [ -n "$tmp" ] && rm -rf "$tmp"
  tmp=""
}
trap stop_app EXIT

shot() { # route out
  local route="$1"
  out="$2"
  build
  local h; h="$(helper)"
  local method="${OT_MAC_METHOD:-}"
  if [ -z "$method" ]; then
    if "$h" --can-capture; then method=window; else method=self; fi
  fi
  if [ "$method" = self ] && [ -n "${OT_COMPOSITE:-}" ]; then
    echo "OT_COMPOSITE needs the screen recording permission for this terminal" >&2; exit 1
  fi
  # The user's own temporary folder, wherever TMPDIR points: on an external
  # disk macOS would ask whether the app may use it, and the app would wait.
  tmp="$(mktemp -d "$(getconf DARWIN_USER_TEMP_DIR)ot-mygo-shot.XXXXXX")"
  local args=(-OTDatabasePath "$tmp/opentodo.sqlite" -OTOpen "$route" -OTTime "$OT_TIME"
    -OTWindowSize "${OT_WINDOW_SIZE:-1180x760}" -OTAppearance "${OT_APPEARANCE:-light}")
  [ -n "$seed" ] && args+=(-OTSeed "$seed")
  [ -z "${OT_VISIBLE:-}" ] && args+=(-OTHiddenWindows yes)
  [ -n "${OT_MATERIAL:-}" ] && args+=(-OTMaterial "$OT_MATERIAL")
  [ -n "${OT_BACKDROP:-}" ] && args+=(-OTBackdrop yes)
  [ "${OT_ACTIVE-yes}" = yes ] && args+=(-OTActive yes)
  [ "$method" = self ] && args+=(-OTSnapshot "$tmp/shot.png")
  # -g: the front stays where it is; MYGO_DEV_BACKGROUND: MyGo shows its
  # window without activating the app.
  open -g -n -F --env MYGO_DEV_BACKGROUND=1 "$APP" --args "${args[@]}"
  local i
  for i in $(seq 1 40); do
    app_pid="$(pgrep -f -- "$tmp/opentodo.sqlite" | head -1 || true)"
    [ -n "$app_pid" ] && break; sleep 0.25
  done
  if [ -z "$app_pid" ]; then echo "the app didn't start" >&2; exit 1; fi
  if [ "$method" = self ]; then
    # The app captures its window and quits.
    for i in $(seq 1 60); do kill -0 "$app_pid" 2>/dev/null || break; sleep 1; done
    if [ ! -s "$tmp/shot.png" ]; then echo "the app wrote no snapshot" >&2; exit 1; fi
    cp "$tmp/shot.png" "$out"
    stop_app
    echo "$out"
    return
  fi
  local wid=""
  for i in $(seq 1 40); do wid="$("$h" "$app_pid" || true)"; [ -n "$wid" ] && break; sleep 0.5; done
  if [ -z "$wid" ]; then echo "no window found" >&2; exit 1; fi
  sleep 2
  if [ -n "${OT_COMPOSITE:-}" ]; then
    local wc="$MYGO/build/shots/wincap"
    if [ ! -x "$wc" ] || [ "$MYGO/scripts/mac/wincap.swift" -nt "$wc" ]; then
      xcrun swiftc -O "$MYGO/scripts/mac/wincap.swift" -o "$wc" 2>/dev/null
    fi
    settle "$wc" "$app_pid" "$wid" "$out"
  else
    settle screencapture -x -o -l"$wid" "$out"
  fi
  stop_app
  echo "$out"
}

case "${1:-}" in
  --pair)
    [ $# -eq 3 ] || usage
    prefix="$(abs "$3")"
    OT_NO_BUILD="${OT_NO_BUILD:-1}" "$APPLE/scripts/shot.sh" macos "$2" "$prefix-swift.png" >/dev/null
    shot "$2" "$prefix-mygo.png"
    # Side by side, the Swift app on the left, a gap between them.
    python3 - "$prefix-swift.png" "$prefix-mygo.png" "$prefix-pair.png" <<'PY'
import sys
from PIL import Image
a, b = Image.open(sys.argv[1]), Image.open(sys.argv[2])
gap = 24
out = Image.new("RGBA", (a.width + gap + b.width, max(a.height, b.height)), (255, 0, 255, 255))
out.paste(a, (0, 0))
out.paste(b, (a.width + gap, 0))
out.save(sys.argv[3])
PY
    echo "$prefix-pair.png"
    ;;
  --build) build; echo "$APP" ;;
  "") usage ;;
  *) [ $# -eq 2 ] || usage; shot "$1" "$(abs "$2")" ;;
esac
