#!/bin/sh
# Starts a desktop session in the container (Dockerfile): Xvfb on :1, a
# session bus, and what a desktop has on it, each optional:
#
#   session.sh [x11|wayland] [wm] [panel] [notify] [keyring] [ibus|fcitx5]
#
# x11 (the default) is Xvfb with xfwm4, xfce4-panel (its status tray is a
# StatusNotifierWatcher), dunst and gnome-keyring as asked; wayland is sway
# without a screen (WLR_BACKENDS=headless) on wayland-1, with Xwayland.
# The variables the session needs are written to /tmp/session.env: source
# it before running anything in it.
set -e
kind=${1:-x11}
[ $# -gt 0 ] && shift
env=/tmp/session.env
: >"$env"
mkdir -p /tmp/xdg && chmod 700 /tmp/xdg
export XDG_RUNTIME_DIR=/tmp/xdg
echo "export XDG_RUNTIME_DIR=/tmp/xdg" >>"$env"

eval "$(dbus-launch --sh-syntax)"
echo "export DBUS_SESSION_BUS_ADDRESS='$DBUS_SESSION_BUS_ADDRESS'" >>"$env"

if [ "$kind" = wayland ]; then
	mkdir -p ~/.config/sway
	cat >~/.config/sway/config <<'EOF'
output HEADLESS-1 resolution 1600x1000 scale 1
default_border pixel 1
xwayland enable
EOF
	WLR_BACKENDS=headless WLR_LIBINPUT_NO_DEVICES=1 WLR_RENDERER=pixman sway >/tmp/sway.log 2>&1 &
	for i in $(seq 50); do [ -S /tmp/xdg/wayland-1 ] && break; sleep 0.1; done
	echo "export WAYLAND_DISPLAY=wayland-1" >>"$env"
	echo "export SWAYSOCK=$(ls /tmp/xdg/sway-ipc.* | head -1)" >>"$env"
else
	Xvfb :1 -screen 0 1600x1000x24 -dpi "${DPI:-96}" -nolisten tcp >/tmp/xvfb.log 2>&1 &
	for i in $(seq 50); do [ -S /tmp/.X11-unix/X1 ] && break; sleep 0.1; done
	echo "export DISPLAY=:1" >>"$env"
	export DISPLAY=:1
fi

for part in "$@"; do
	case $part in
	wm) xfwm4 --compositor=off >/tmp/xfwm4.log 2>&1 & ;;
	panel)
		# One panel along the bottom holding the status tray, without
		# the first-run question.
		d=~/.config/xfce4/xfconf/xfce-perchannel-xml
		mkdir -p "$d"
		cat >"$d/xfce4-panel.xml" <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<channel name="xfce4-panel" version="1.0">
  <property name="configver" type="int" value="2"/>
  <property name="panels" type="array">
    <value type="int" value="1"/>
    <property name="panel-1" type="empty">
      <property name="position" type="string" value="p=10;x=800;y=980"/>
      <property name="length" type="uint" value="100"/>
      <property name="position-locked" type="bool" value="true"/>
      <property name="size" type="uint" value="32"/>
      <property name="plugin-ids" type="array">
        <value type="int" value="1"/>
        <value type="int" value="2"/>
      </property>
    </property>
  </property>
  <property name="plugins" type="empty">
    <property name="plugin-1" type="string" value="tasklist"/>
    <property name="plugin-2" type="string" value="systray"/>
  </property>
</channel>
EOF
		xfce4-panel >/tmp/panel.log 2>&1 &
		;;
	notify) dunst >/tmp/dunst.log 2>&1 & ;;
	keyring)
		# A login keyring, unlocked, as a
		# desktop's login leaves it.
		eval "$(printf tester | gnome-keyring-daemon --unlock --components=secrets)"
		echo "export GNOME_KEYRING_CONTROL='$GNOME_KEYRING_CONTROL'" >>"$env"
		;;
	ibus)
		ibus-daemon -drx >/tmp/ibus.log 2>&1
		echo "export GTK_IM_MODULE=ibus XMODIFIERS=@im=ibus" >>"$env"
		;;
	fcitx5)
		fcitx5 -d >/tmp/fcitx5.log 2>&1
		echo "export GTK_IM_MODULE=fcitx XMODIFIERS=@im=fcitx" >>"$env"
		;;
	esac
done
sleep 1
