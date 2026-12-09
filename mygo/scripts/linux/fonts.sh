#!/bin/sh
# Writes a fontconfig file that sees only some of the installed fonts, to
# look at the app as a system with only those would show it:
#   fonts.sh dejavu|wqy|noto [emoji]   (prints the file's path)
f=/tmp/fonts-$(echo "$@" | tr ' ' -).conf
{
	echo '<?xml version="1.0"?><!DOCTYPE fontconfig SYSTEM "fonts.dtd"><fontconfig>'
	echo '<dir>/usr/share/fonts/truetype/dejavu</dir>'
	for set in "$@"; do
		case $set in
		wqy) echo '<dir>/usr/share/fonts/truetype/wqy</dir>' ;;
		noto) echo '<dir>/usr/share/fonts/opentype/noto</dir>' ;;
		emoji) echo '<dir>/usr/share/fonts/truetype/noto</dir>' ;;
		esac
	done
	echo '<include ignore_missing="yes">/etc/fonts/conf.d</include>'
	echo "<cachedir>/tmp/fc-cache-$(echo "$@" | tr ' ' -)</cachedir>"
	echo '</fontconfig>'
} >"$f"
echo "$f"
