#!/bin/sh
# Installs the app's package in a clean container of a distribution, starts
# it once under Xvfb, lists what it installed, and removes it again:
#   pkgtest.sh deb|rpm   (inside the container, as root; build/ at /build)
set -e
arch=$(uname -m | sed 's/aarch64/arm64/;s/x86_64/amd64/')
case $1 in
deb)
	export DEBIAN_FRONTEND=noninteractive
	apt-get update -qq >/dev/null
	before=$(dpkg -l | wc -l)
	apt-get install -y -qq /build/linux-$arch/opentodo_*_$arch.deb >/tmp/install.log 2>&1 || { tail -20 /tmp/install.log; exit 1; }
	echo "installed with $(($(dpkg -l | wc -l) - before)) packages"
	dpkg -L opentodo | grep -v '/$' | grep -E 'bin|applications|icons|opt/opentodo/opentodo$'
	apt-get install -y -qq xvfb xauth >/dev/null 2>&1
	;;
rpm)
	dnf install -y -q /build/linux-$arch/opentodo-*.rpm >/tmp/install.log 2>&1 || { tail -20 /tmp/install.log; exit 1; }
	grep -E "^Installing|^ *(google|wqy|font|libsecret|gtk4)" /tmp/install.log | head -20 || true
	rpm -ql opentodo | grep -E 'bin|applications|icons|opt/opentodo/opentodo$'
	rpm -q --requires opentodo
	dnf install -y -q xorg-x11-server-Xvfb xorg-x11-xauth >/dev/null 2>&1
	;;
esac
command -v opentodo
grep -E '^(Exec|Icon|StartupWMClass|Categories)=' /usr/share/applications/opentodo.desktop
useradd -m t 2>/dev/null || true
su t -c 'cd ~; timeout 8 xvfb-run -a -s "-screen 0 1280x800x24" opentodo >/tmp/run.log 2>&1; echo "exit after timeout: $?"'
grep -v -E 'a11y|^$|accessibility' /tmp/run.log | head -10
ls /home/t/.local/share/OpenTodo
case $1 in
deb) apt-get remove -y -qq opentodo >/dev/null ;;
rpm) dnf remove -y -q opentodo >/dev/null 2>&1 ;;
esac
echo "left after removal:"; ls -d /opt/opentodo /usr/bin/opentodo /usr/share/applications/opentodo.desktop /usr/share/icons/hicolor/*/apps/opentodo.png 2>&1 | sed 's/^/  /'
