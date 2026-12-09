#!/bin/sh
# Restarts the app in the session with the variables given and takes a
# screenshot of the whole screen:  shot.sh <name> [VAR=value…]
# APP is the program (the build's by default), WAIT the seconds to wait.
. /tmp/session.env
name=$1
shift
pkill -x opentodo 2>/dev/null
for i in $(seq 30); do pgrep -x opentodo >/dev/null || break; sleep 0.2; done
env "$@" setsid "${APP:-/build/linux-$(uname -m | sed 's/aarch64/arm64/;s/x86_64/amd64/')/opentodo}" >>/tmp/app.log 2>&1 &
sleep "${WAIT:-4}"
if [ -n "$WAYLAND_DISPLAY" ] && [ -z "$DISPLAY" ]; then
	grim "/shots/$name.png"
else
	import -window root "/shots/$name.png"
fi
# And the app's window alone, with its frame.
w=$(xdotool search --onlyvisible --class opentodo 2>/dev/null | tail -1)
[ -n "$w" ] && [ -n "$DISPLAY" ] && import -window "$w" -frame "/shots/$name-win.png" 2>/dev/null
true
