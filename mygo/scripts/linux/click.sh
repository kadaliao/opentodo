#!/bin/sh
# Clicks at x y in the app's window (its contents, frame aside):
#   click.sh x y [button [count]]
. /tmp/session.env
w=${WIN:-$(xdotool search --onlyvisible --class opentodo | tail -1)}
xdotool mousemove --window "$w" "$1" "$2" click --repeat "${4:-1}" "${3:-1}"
