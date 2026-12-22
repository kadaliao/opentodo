#!/bin/bash
# Signs Sparkle's helpers inside a built Mac app with our certificate, then
# the framework and the app again around them:
#
#   ./scripts/sign-sparkle.sh <OpenTodo.app> <identity>
#
# Xcode signs the embedded framework but not what's inside it (its installer,
# the progress app, the XPC services come ad-hoc signed), and notarization
# wants every one under Developer ID, with the hardened runtime and a
# timestamp. The app keeps its entitlements; the extensions aren't touched.
# The commands are the ones of sparkle-project.org/documentation/sandboxing.
set -euo pipefail
[ $# = 2 ] || { echo "usage: $0 <OpenTodo.app> <identity>" >&2; exit 2; }
app="$1"; identity="$2"
sparkle="$app/Contents/Frameworks/Sparkle.framework"
[ -d "$sparkle" ] || { echo "no Sparkle.framework in $app" >&2; exit 1; }
otool -l "$app/Contents/MacOS/OpenTodo" | grep "path @executable_path/../Frameworks " >/dev/null \
  || { echo "the app doesn't look in Contents/Frameworks: it would crash at launch (LD_RUNPATH_SEARCH_PATHS)" >&2; exit 1; }
sign() { codesign --force --sign "$identity" --options runtime --timestamp "$@"; }
inside="$sparkle/Versions/Current"
# Inside out: a signature covers what's nested in it.
sign "$inside/XPCServices/Installer.xpc"
sign --preserve-metadata=entitlements "$inside/XPCServices/Downloader.xpc"
sign "$inside/Autoupdate"
sign "$inside/Updater.app"
sign "$sparkle"
sign --preserve-metadata=identifier,entitlements "$app"
codesign --verify --deep --strict "$app"
# The same team everywhere, or the notary (and Sparkle) turn it away.
team() { codesign -dv "$1" 2>&1 | sed -n 's/^TeamIdentifier=//p'; }
want=$(team "$app")
for part in "$sparkle" "$inside/Autoupdate" "$inside/Updater.app" "$inside"/XPCServices/*.xpc; do
  [ "$(team "$part")" = "$want" ] || { echo "$(basename "$part"): signed by another team" >&2; exit 1; }
done
