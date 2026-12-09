#!/bin/sh
# Reruns the checks of docs/mygo.md, "Linux 实机验证", in Docker on this
# machine's architecture: builds the app and the desktop image (Dockerfile),
# runs the app under X11 (xfwm4, a panel with a tray, dunst, gnome-keyring)
# and under Wayland (sway), then installs the .deb in clean Debian 13 and
# Ubuntu 24.04 and the .rpm in clean Fedora 42. It prints one line a check
# and leaves the screenshots in the directory given (a new one by default).
#
#   scripts/linux/check.sh [shots-dir]       (from mygo/)
#
# REGISTRY prefixes the base images (docker.m.daocloud.io/ for a mirror of
# Docker Hub), MIRROR replaces deb.debian.org and the Ubuntu archive
# (mirrors.ustc.edu.cn), FEDORA_MIRROR the Fedora repositories
# (https://mirrors.aliyun.com/fedora). KEEP=1 keeps the containers and the
# image; otherwise all go at the end. PACKAGES=0 skips the packages.
set -u
cd "$(dirname "$0")/../.." || exit 1
arch=$(uname -m | sed 's/aarch64/arm64/;s/x86_64/amd64/')
shots=$(cd "${1:-$(mktemp -d)}" && pwd) || exit 1
reg=${REGISTRY:-}
img=opentodo-mygo-linux-desk
x11=opentodo-mygo-linux-x11
wl=opentodo-mygo-linux-wl
failed=0

say() { printf '%-40s %s\n' "$1" "$2"; }
check() { # name, wanted, got
	if [ "$2" = "$3" ]; then say "$1" ok; else
		say "$1" "FAILED: wanted \"$2\", got \"$3\""
		failed=1
	fi
}
cleanup() {
	[ "${KEEP:-}" = 1 ] && return
	docker rm -f -v $x11 $wl opentodo-mygo-linux-debian opentodo-mygo-linux-ubuntu opentodo-mygo-linux-fedora >/dev/null 2>&1
	docker rmi $img >/dev/null 2>&1
}
trap cleanup EXIT

go tool mygo build -platform "linux/$arch" >/dev/null || exit 1
docker build -q --platform "linux/$arch" --build-arg BASE="${reg}library/debian:trixie-slim" \
	--build-arg MIRROR="${MIRROR:-}" -t $img scripts/linux >/dev/null || exit 1

run() { # name, then the container's arguments
	n=$1
	shift
	docker rm -f -v "$n" >/dev/null 2>&1
	docker run -d --init --platform "linux/$arch" --name "$n" --shm-size=512m \
		-v "$PWD/build:/build:ro" -v "$PWD/scripts/linux:/scripts:ro" -v "$shots:/shots" "$@" >/dev/null
}
sx() { # container, command
	docker exec "$1" /scripts/in.sh sh -c "$2"
}

# X11: a desktop with everything.
run $x11 $img sleep infinity
docker exec $x11 sh -c 'setsid /scripts/session.sh x11 wm panel notify keyring' >/dev/null
sx $x11 '/scripts/shot.sh x11-start'
check "starts under X11" 1 "$(sx $x11 'pgrep -cx opentodo')"
check "uses the Secret Service" "" "$(sx $x11 'grep -c "no credential store" /tmp/app.log' | grep -v '^0$')"
check "database in XDG_DATA_HOME" yes "$(sx $x11 'test -f ~/.local/share/OpenTodo/opentodo.sqlite && echo yes')"
check "close keeps it in the tray" "running, window hidden" "$(sx $x11 /scripts/close.sh)"
sx $x11 "/build/linux-$arch/opentodo >/dev/null 2>&1; sleep 1.5"
check "a second launch shows the first" 1 "$(sx $x11 'xdotool search --onlyvisible --class opentodo | wc -l | tr -d " "')"
sx $x11 'xdotool key ctrl+comma; sleep 1; import -window root /shots/x11-settings.png; xdotool key Escape'
for w in 1200 820 420; do
	sx $x11 "xdotool windowsize \$(xdotool search --onlyvisible --class opentodo | tail -1) $w 760; sleep 1; /scripts/win.sh x11-width-$w"
done
sx $x11 'xdotool windowsize $(xdotool search --onlyvisible --class opentodo | tail -1) 100 100; sleep 1'
check "minimum window size" "360x480" "$(sx $x11 'xdotool getwindowgeometry $(xdotool search --onlyvisible --class opentodo | tail -1)' | sed -n 's/.*Geometry: //p')"
sx $x11 '/scripts/shot.sh x11-font-dejavu-only FONTCONFIG_FILE=$(/scripts/fonts.sh dejavu)'
check "bundled Chinese font with DejaVu only" 1 "$(sx $x11 'grep -c "using the bundled one" /tmp/app.log')"
sx $x11 'WAIT=5 /scripts/shot.sh x11-hidpi GDK_SCALE=2'
# No tray: closing quits.
sx $x11 'pkill -x xfce4-panel; pkill -x opentodo; sleep 1; /scripts/shot.sh x11-no-tray'
check "close without a tray quits" quit "$(sx $x11 /scripts/close.sh)"

# Wayland.
run $wl $img sleep infinity
docker exec $wl sh -c 'setsid /scripts/session.sh wayland notify keyring' >/dev/null
sx $wl 'WAIT=5 /scripts/shot.sh wayland-start'
check "starts under Wayland (xdg-shell)" opentodo "$(sx $wl 'swaymsg -t get_tree' | sed -n 's/.*"app_id": "\(opentodo\)".*/\1/p' | head -1)"
sx $wl 'swaymsg "[app_id=opentodo] kill" >/dev/null; sleep 2'
check "close on Wayland without a tray quits" 0 "$(sx $wl 'pgrep -cx opentodo')"

# The packages, each in a clean container of its distribution.
pkg() { # name, image, kind, setup
	docker rm -f -v "opentodo-mygo-linux-$1" >/dev/null 2>&1
	out=$(docker run --rm --platform "linux/$arch" --name "opentodo-mygo-linux-$1" \
		-v "$PWD/build:/build:ro" -v "$PWD/scripts/linux:/scripts:ro" "$2" \
		sh -c "$4 /scripts/pkgtest.sh $3" 2>&1)
	echo "$out" >"$shots/package-$1.log"
	ok=no
	echo "$out" | grep -q 'exit after timeout: 124' &&
		echo "$out" | grep -q "cannot access '/opt/opentodo'" && ok=yes
	check "$3 on $1 installs, starts, removes" yes $ok
}
deb_mirror=
ubuntu_mirror=
fedora_mirror='rm -f /etc/yum.repos.d/fedora-cisco-openh264.repo;'
if [ -n "${MIRROR:-}" ]; then
	deb_mirror="sed -i 's|deb.debian.org|$MIRROR|g' /etc/apt/sources.list.d/debian.sources;"
	ubuntu_mirror="sed -i -e 's|ports.ubuntu.com|$MIRROR|g' -e 's|archive.ubuntu.com|$MIRROR|g' -e 's|security.ubuntu.com|$MIRROR|g' /etc/apt/sources.list.d/ubuntu.sources;"
fi
if [ -n "${FEDORA_MIRROR:-}" ]; then
	fedora_mirror="$fedora_mirror sed -i -e 's|^metalink=|#metalink=|' -e 's|^#baseurl=http://download.example/pub/fedora/linux|baseurl=$FEDORA_MIRROR|' /etc/yum.repos.d/fedora*.repo;"
fi
[ "${PACKAGES:-1}" = 0 ] || {
pkg debian "${reg}library/debian:trixie-slim" deb "$deb_mirror"
pkg ubuntu "${reg}library/ubuntu:24.04" deb "$ubuntu_mirror"
pkg fedora "${reg}library/fedora:42" rpm "$fedora_mirror"
}

echo "screenshots and logs: $shots"
exit $failed
