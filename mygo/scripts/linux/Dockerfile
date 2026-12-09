# A Linux desktop in a container, to run the MyGo client on: an X server
# without a screen (Xvfb) with a window manager, a panel with a tray, a
# notification daemon and a keyring on a session bus; a Wayland compositor
# without a screen (sway); input methods (IBus and Fcitx 5 with pinyin);
# the fonts to compare. scripts/linux/check.sh builds and uses it
# (docs/mygo.md, "Linux 实机验证").
#
# Nothing of the app is installed here: check.sh mounts build/ and installs
# the package it is checking.
ARG BASE=debian:trixie-slim
FROM ${BASE}
ARG MIRROR=
ENV DEBIAN_FRONTEND=noninteractive
RUN if [ -n "$MIRROR" ]; then sed -i "s#deb.debian.org#$MIRROR#g" /etc/apt/sources.list.d/debian.sources; fi && \
    apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates locales sudo procps psmisc file \
      libgtk-4-1 libsecret-1-0 \
      xvfb xauth xdotool x11-utils x11-xserver-utils imagemagick xclip \
      xfwm4 xfce4-panel xfconf \
      dbus dbus-x11 dbus-user-session libglib2.0-bin dunst libnotify-bin \
      gnome-keyring libsecret-tools \
      ibus ibus-libpinyin ibus-gtk4 \
      fcitx5 fcitx5-chinese-addons fcitx5-frontend-gtk4 \
      sway xwayland grim wtype \
      fonts-dejavu-core fonts-noto-cjk fonts-wqy-microhei fonts-noto-color-emoji \
    && rm -rf /var/lib/apt/lists/* && \
    sed -i 's/# zh_CN.UTF-8/zh_CN.UTF-8/; s/# en_US.UTF-8/en_US.UTF-8/' /etc/locale.gen && locale-gen && \
    useradd -m -s /bin/bash -G sudo tester && echo 'tester ALL=(ALL) NOPASSWD:ALL' >/etc/sudoers.d/tester
ENV LANG=zh_CN.UTF-8
USER tester
WORKDIR /home/tester
