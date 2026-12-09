#!/bin/sh
# Screenshot of the app's window contents alone: win.sh <name>
. /tmp/session.env
w=${WIN:-$(xdotool search --onlyvisible --class opentodo | tail -1)}
[ -n "$w" ] && import -window "$w" "/shots/$1.png"
