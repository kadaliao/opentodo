#!/bin/sh
# Starts a second OpenTodo "device" in the same session: its own home
# (database, keyring entries aside) and its own single-instance lock.
. /tmp/session.env
mkdir -p /tmp/home2 /tmp/xdg2 && chmod 700 /tmp/xdg2
HOME=/tmp/home2 XDG_RUNTIME_DIR=/tmp/xdg2 setsid "${APP:-/build/linux-arm64/opentodo}" >/tmp/app2.log 2>&1 &
sleep 4
