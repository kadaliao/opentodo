#!/bin/sh
# Closes the app's window as a person would (the window manager's close,
# Alt+F4) and says whether the process and its window are still there.
. /tmp/session.env
w=$(xdotool search --onlyvisible --class opentodo | tail -1)
xdotool windowactivate --sync "$w" key --clearmodifiers alt+F4
sleep 1.5
if pgrep -x opentodo >/dev/null; then
	if [ -n "$(xdotool search --onlyvisible --class opentodo)" ]; then echo "running, window shown"; else echo "running, window hidden"; fi
else
	echo "quit"
fi
