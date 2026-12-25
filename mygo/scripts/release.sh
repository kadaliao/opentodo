#!/bin/bash
# Builds the MyGo client for release: Windows (installer, portable zip),
# Linux (archive with install.sh, .deb, .rpm, an AUR PKGBUILD) and Android
# (an APK per ABI, and the AAB for a store), with the signed update files,
# into mygo/build/release/. The macOS app is apple/scripts/release.sh's.
#
#   mygo/scripts/release.sh --dry-run   # everything but publishing: missing
#                                       # keys are made up for the run and
#                                       # thrown away; tolerates a dirty tree
#   mygo/scripts/release.sh             # a real build: needs the keys
#   mygo/scripts/release.sh --publish   # …then uploads to the GitHub release
#                                       # v<version>, the one the macOS DMG is in
#
# The version is apple/project.yml's MARKETING_VERSION, the Apple apps'
# (one version, one changelog, one GitHub release for every platform); the
# build number, Android's versionCode, is the commit count, as Apple's.
# mygo.json's own version is only for development builds: the build runs
# on a copy of the tree whose mygo.json gets the release's values.
#
# Keys and certificates, never in the repository; from the environment, or
# from ~/.config/opentodo/release.env when it exists (docs/mygo.md, 打包和发布):
#   MYGO_UPDATER_PRIVATE_KEY           the key of `go tool mygo keygen`, whose
#                                      public half is updates.publicKey in
#                                      mygo.json; it signs the update archives
#   OPENTODO_ANDROID_KEYSTORE          the upload keystore (a path)
#   OPENTODO_ANDROID_KEY_ALIAS         its key (default: upload)
#   MYGO_ANDROID_KEYSTORE_PASSWORD, MYGO_ANDROID_KEY_PASSWORD
#   Windows code signing, optional (unsigned: SmartScreen warns), one of:
#   WINDOWS_SIGN_COMMAND               a command signing the file %1, e.g.
#                                      Azure Trusted Signing's signtool line
#   WINDOWS_CERTIFICATE_FILE           a .pfx, its password in
#                                      MYGO_WINDOWS_CERTIFICATE_PASSWORD
#                                      (osslsigncode off Windows)
set -euo pipefail
MYGO="$(cd "$(dirname "$0")/.." && pwd)"
ROOT="$(cd "$MYGO/.." && pwd)"
REPO="kadaliao/opentodo"
cd "$ROOT"

mode=build
case "${1:-}" in
  "") ;;
  --dry-run) mode=dry ;;
  --publish) mode=publish ;;
  *) echo "usage: $0 [--dry-run | --publish]" >&2; exit 2 ;;
esac

ENV_FILE="$HOME/.config/opentodo/release.env"
if [ -r "$ENV_FILE" ]; then
  # shellcheck disable=SC1090
  . "$ENV_FILE"
fi

VERSION=$(sed -nE 's/^ *MARKETING_VERSION: "?([^"]+)"?$/\1/p' apple/project.yml)
BUILD=$(git rev-list --count HEAD)
TAG="v$VERSION"
OUT="$MYGO/build/release"
[ -n "$VERSION" ] || { echo "no MARKETING_VERSION in apple/project.yml" >&2; exit 1; }
[ "$BUILD" -gt 0 ] || { echo "no commits to count" >&2; exit 1; }

say() { printf '▸ %s\n' "$*"; }
fail() { echo "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null || fail "$1 is missing: $2"; }
need jq "brew install jq"
need makensis "brew install makensis (the Windows installer)"
need zip "the portable Windows zip"

# The CHANGELOG section of $VERSION, without its heading: the release notes,
# and the notes the app shows with an update (updates.changelog).
notes() {
  awk -v v="$VERSION" '
    $0 ~ "^## \\[" { if (on) exit; if (index($0, "## [" v "]") == 1) { on = 1; next } }
    on { print }
  ' "$ROOT/CHANGELOG.md" | sed -e '/./,$!d'
}

# What's made up for a dry run, and the copy of the tree, go when it ends.
WORK="$(mktemp -d "${TMPDIR:-/tmp}/opentodo-release.XXXXXX")"
cleanup() { rm -rf "$WORK"; }
trap cleanup EXIT

# MARK: - Checks, before the long build

UPDATE_PUB=$(jq -r '.updates.publicKey // empty' "$MYGO/mygo.json")
dry_notes=""
if [ "$mode" = publish ]; then
  need gh "brew install gh"
  [ -z "$(git status --porcelain)" ] || fail "the tree has changes: commit them first"
  git fetch -q origin
  [ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || fail "HEAD isn't origin/main: push first"
  if git rev-parse -q --verify "refs/tags/$TAG" >/dev/null && [ "$(git rev-parse "$TAG^{commit}")" != "$(git rev-parse HEAD)" ]; then
    fail "$TAG is already another commit: raise MARKETING_VERSION in apple/project.yml"
  fi
  gh auth status >/dev/null 2>&1 || fail "gh isn't signed in"
fi
if [ "$mode" != dry ]; then
  [ -n "$(notes)" ] || fail "CHANGELOG.md has no section ## [$VERSION]"
  [ -n "$UPDATE_PUB" ] || fail "mygo.json has no updates.publicKey: run go tool mygo keygen (docs/mygo.md, 打包和发布)"
  [ -n "${MYGO_UPDATER_PRIVATE_KEY:-}" ] || fail "MYGO_UPDATER_PRIVATE_KEY is not set: the update archives would be unsigned"
  [ -n "${OPENTODO_ANDROID_KEYSTORE:-}" ] || fail "OPENTODO_ANDROID_KEYSTORE is not set: the APK would carry the debug key"
  [ -r "$OPENTODO_ANDROID_KEYSTORE" ] || fail "can't read OPENTODO_ANDROID_KEYSTORE"
  : "${MYGO_ANDROID_KEYSTORE_PASSWORD:?the keystore's password}" "${MYGO_ANDROID_KEY_PASSWORD:?the key's password}"
else
  [ -z "$(git status --porcelain -- mygo CHANGELOG.md apple/project.yml)" ] ||
    say "dry run of the working tree, with changes that are not committed"
  if [ -z "$(notes)" ]; then
    dry_notes=1
    say "dry run: CHANGELOG.md has no section ## [$VERSION]; the run uses a placeholder"
  fi
  if [ -z "$UPDATE_PUB" ] || [ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]; then
    say "dry run: a throwaway update key, deleted at the end (installed apps would refuse its updates)"
    (cd "$MYGO" && go tool mygo keygen -o "$WORK/update-keys" >/dev/null 2>&1)
    UPDATE_PUB=$(cat "$WORK/update-keys/mygo-update.pub")
    MYGO_UPDATER_PRIVATE_KEY=$(cat "$WORK/update-keys/mygo-update.key")
    export MYGO_UPDATER_PRIVATE_KEY
  fi
  if [ -z "${OPENTODO_ANDROID_KEYSTORE:-}" ]; then
    say "dry run: a throwaway Android keystore, deleted at the end (not the upload key)"
    MYGO_ANDROID_KEYSTORE_PASSWORD=$(openssl rand -hex 16)
    MYGO_ANDROID_KEY_PASSWORD=$MYGO_ANDROID_KEYSTORE_PASSWORD
    export MYGO_ANDROID_KEYSTORE_PASSWORD MYGO_ANDROID_KEY_PASSWORD
    OPENTODO_ANDROID_KEYSTORE="$WORK/throwaway.jks"
    OPENTODO_ANDROID_KEY_ALIAS=upload
    keytool -genkeypair -keystore "$OPENTODO_ANDROID_KEYSTORE" -storetype PKCS12 -alias upload \
      -keyalg RSA -keysize 2048 -validity 1 -dname "CN=OpenTodo throwaway" \
      -storepass:env MYGO_ANDROID_KEYSTORE_PASSWORD -keypass:env MYGO_ANDROID_KEY_PASSWORD >/dev/null 2>&1
  fi
fi

# MARK: - The tree to build

say "OpenTodo $VERSION ($BUILD), $mode"
rm -rf "$OUT"
mkdir -p "$OUT"
SRC="$WORK/src"
mkdir -p "$SRC/mygo"
# The files git knows (and new ones it doesn't ignore): no build output, no
# local state.
git ls-files -co --exclude-standard -z -- mygo | while IFS= read -r -d '' f; do [ -e "$f" ] && printf '%s\0' "$f"; done |
  tar --null -T - -cf - | tar -xf - -C "$SRC"
if [ -n "$dry_notes" ]; then
  printf '# 更新记录\n\n## [%s] - %s\n\n（试运行，没有这一节的更新记录。）\n' "$VERSION" "$(date +%F)" > "$SRC/CHANGELOG.md"
else
  cp CHANGELOG.md "$SRC/CHANGELOG.md"
fi
# The release's values; the updates block the owner commits once the key
# exists, or the dry run's.
jq --arg v "$VERSION" --argjson code "$BUILD" --arg pub "$UPDATE_PUB" --arg repo "$REPO" \
   --arg ks "$OPENTODO_ANDROID_KEYSTORE" --arg alias "${OPENTODO_ANDROID_KEY_ALIAS:-upload}" '
  .version = $v
  | .android.versionCode = $code
  | .android.keystore = $ks | .android.keyAlias = $alias
  | .updates = ((.updates // {}) + {publicKey: $pub, changelog: "../CHANGELOG.md"} | .github //= $repo)
' "$MYGO/mygo.json" > "$SRC/mygo/mygo.json"
# The release in the AppStream metadata.
meta="$SRC/mygo/resources/linux/share/metainfo/com.liaoxingyi.opentodo.metainfo.xml"
sed -i.orig "s|^</component>|  <releases>\\
    <release version=\"$VERSION\" date=\"$(date +%F)\"/>\\
  </releases>\\
</component>|" "$meta" && rm "$meta.orig"
if [ -n "${WINDOWS_SIGN_COMMAND:-}" ]; then
  jq --arg c "$WINDOWS_SIGN_COMMAND" '.windows.signCommand = $c' "$SRC/mygo/mygo.json" > "$WORK/m.json" && mv "$WORK/m.json" "$SRC/mygo/mygo.json"
elif [ -n "${WINDOWS_CERTIFICATE_FILE:-}" ]; then
  : "${MYGO_WINDOWS_CERTIFICATE_PASSWORD:?the .pfx needs its password}"
  jq --arg c "$WINDOWS_CERTIFICATE_FILE" '.windows.certificate = $c' "$SRC/mygo/mygo.json" > "$WORK/m.json" && mv "$WORK/m.json" "$SRC/mygo/mygo.json"
else
  say "Windows: not code signed (SmartScreen warns on the first run)"
fi
[ "$(jq -r .updates.github "$SRC/mygo/mygo.json")" = "$REPO" ] || fail "updates.github in mygo.json isn't $REPO"

# MARK: - Build

cd "$SRC/mygo"
B="$WORK/out"
log="$OUT/build.log"
build() { # <platform> <dir>
  say "build $1"
  if ! go tool mygo build -platform "$1" -o "$B/$2" >>"$log" 2>&1; then
    tail -30 "$log" >&2
    fail "the build of $1 failed; the whole log: $log"
  fi
}
build windows/amd64,linux/amd64 desktop
# Android: every ABI for the AAB (a store splits it), then an APK per ABI
# to download: one with all three is 89 MB, one is about 30.
build android android
# The APKs may install updates of the app; the AAB may not, as Google Play
# forbids (internal/appupdate/apk).
jq '.android.permissions = ((.android.permissions // []) + ["REQUEST_INSTALL_PACKAGES", "UPDATE_PACKAGES_WITHOUT_USER_ACTION"])' \
  mygo.json > "$WORK/m.json" && mv "$WORK/m.json" mygo.json
build android/arm64 android-arm64
build android/arm android-arm
cd "$ROOT"

W="$B/desktop/windows-amd64"
L="$B/desktop/linux-amd64"
[ -f "$W/opentodo-setup-$VERSION-amd64.exe" ] || fail "no Windows installer: is makensis there?"
[ -f "$W/update-windows-amd64.json" ] && [ -f "$L/update-linux-amd64.json" ] || fail "no update manifests: is the update key set?"

# MARK: - Collect

say "collect"
cp "$W/opentodo-setup-$VERSION-amd64.exe" "$W/install.ps1" "$W"/update-windows-amd64.json "$W"/opentodo-"$VERSION"-windows-amd64.* "$OUT/"
cp "$W"/*.delta "$OUT/" 2>/dev/null || true
# The portable zip: the app's folder as installed, data in %APPDATA% as
# always. It updates itself where its folder can be written.
mkdir -p "$WORK/portable/OpenTodo"
cp "$W/OpenTodo.exe" "$W/icon.png" "$W/.mygo-files" "$WORK/portable/OpenTodo/"
(cd "$WORK/portable" && zip -qr -X "$OUT/opentodo-$VERSION-windows-amd64-portable.zip" OpenTodo)
cp "$L/opentodo-$VERSION-linux-amd64.tar.gz" "$L/install.sh" "$L/update-linux-amd64.json" \
   "$L/opentodo_${VERSION}_amd64.deb" "$L/opentodo-$VERSION-1.x86_64.rpm" "$OUT/"
cp "$L"/*.delta "$OUT/" 2>/dev/null || true
# mygo build's PKGBUILD, which packages the archive beside it, and the AUR's,
# which downloads it from the release.
mkdir -p "$OUT/pkgbuild" "$OUT/aur"
cp "$L/PKGBUILD" "$L/opentodo-256x256.png" "$L/opentodo-512x512.png" "$OUT/pkgbuild/"
tarsum=$(shasum -a 256 "$OUT/opentodo-$VERSION-linux-amd64.tar.gz" | cut -d' ' -f1)
sed -e "s/@VERSION@/$VERSION/g" -e "s/@SHA256@/$tarsum/g" "$MYGO/packaging/linux/aur/PKGBUILD.in" > "$OUT/aur/PKGBUILD"
apkname() { echo "$OUT/opentodo-$VERSION-$1.apk"; }
cp "$B/android-arm64/android/opentodo-$VERSION.apk" "$(apkname arm64-v8a)"
cp "$B/android-arm/android/opentodo-$VERSION.apk" "$(apkname armeabi-v7a)"
mkdir -p "$OUT/store"
cp "$B/android/android/opentodo-$VERSION.aab" "$OUT/store/"

# The update manifests of what the system installs as a package: the APKs,
# the .deb and the .rpm (internal/appupdate). Signed by the same key as
# mygo build's archives.
if [ -n "$dry_notes" ]; then echo '（试运行）' > "$WORK/notes.md"; else notes > "$WORK/notes.md"; fi
manifest() { # <platform> <file>
  (cd "$SRC/mygo" && go run ./internal/appupdate/cmd/manifest -public "$UPDATE_PUB" -version "$VERSION" -notes "$WORK/notes.md" \
    -url "https://github.com/$REPO/releases/download/$TAG/$2" -file "$OUT/$2" -o "$OUT/update-$1.json") || fail "no update manifest of $2"
}
manifest android-arm64-v8a "opentodo-$VERSION-arm64-v8a.apk"
manifest android-armeabi-v7a "opentodo-$VERSION-armeabi-v7a.apk"
manifest linux-amd64-deb "opentodo_${VERSION}_amd64.deb"
manifest linux-amd64-rpm "opentodo-$VERSION-1.x86_64.rpm"

# MARK: - Check what was built

say "check"
SDK="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
BT=$(ls -d "$SDK"/build-tools/* 2>/dev/null | sort -V | tail -1)
if [ -n "$BT" ]; then
  for abi in arm64-v8a armeabi-v7a; do
    apk=$(apkname "$abi")
    "$BT/apksigner" verify --min-sdk-version 26 "$apk" || fail "$apk: the signature doesn't verify"
    "$BT/aapt2" dump badging "$apk" | grep -E "^package:|^native-code:|^minSdkVersion|^targetSdkVersion|^uses-permission" | sed "s|^|  $abi  |"
    [ "$("$BT/aapt2" dump badging "$apk" | sed -nE "s/^package: .*versionCode='([0-9]+)'.*/\1/p")" = "$BUILD" ] || fail "$apk: versionCode isn't $BUILD"
    "$BT/aapt2" dump permissions "$apk" | grep REQUEST_INSTALL_PACKAGES >/dev/null || fail "$apk: can't install its updates"
  done
  "$BT/apksigner" verify --print-certs "$(apkname arm64-v8a)" | grep -E "certificate DN|SHA-256" | sed 's/^/  /'
else
  say "no Android build-tools: the APKs' signatures are unchecked"
fi
# The AAB's manifest is a protocol buffer: its strings are plain in it.
if unzip -p "$OUT/store/opentodo-$VERSION.aab" base/manifest/AndroidManifest.xml | LC_ALL=C grep -a REQUEST_INSTALL_PACKAGES >/dev/null; then
  fail "the AAB asks to install packages: Google Play would refuse it"
fi
for f in update-windows-amd64.json update-linux-amd64.json update-linux-amd64-deb.json update-linux-amd64-rpm.json \
  update-android-arm64-v8a.json update-android-armeabi-v7a.json; do
  jq -e --arg v "$VERSION" '.version == $v and (.url | startswith("https://github.com/'"$REPO"'/releases/download/v"))' "$OUT/$f" >/dev/null ||
    fail "$f: not version $VERSION on the release's URL"
done

# The checksums of what goes on the release (the AAB and the PKGBUILDs don't).
(
  cd "$OUT"
  shopt -s nullglob
  shasum -a 256 ./*.exe ./*.zip ./*.tar.gz ./*.deb ./*.rpm ./*.apk ./*.delta ./install.sh ./install.ps1 | sed 's| \./| |' > SHA256SUMS
)
ls -l "$OUT" | awk 'NR > 1 { printf "  %8.1f MB  %s\n", $5 / 1048576, $9 }'
say "store/: $(cd "$OUT/store" && ls)  aur/: $(cd "$OUT/aur" && ls | tr '\n' ' ')"

[ "$mode" = publish ] || { say "built into $OUT; nothing published"; exit 0; }

# MARK: - Publish (never run by the dry run)

say "publish $TAG"
assets=()
manifests=()
for f in "$OUT"/*; do
  [ -f "$f" ] || continue
  case "$(basename "$f")" in
    build.log|SHA256SUMS) ;;
    update-*.json) manifests+=("$f") ;;
    *) assets+=("$f") ;;
  esac
done
notes > "$WORK/notes.md"
if gh release view "$TAG" -R "$REPO" >/dev/null 2>&1; then
  # The macOS release made it (apple/scripts/release.sh, first): add to it.
  existing=$(gh release view "$TAG" -R "$REPO" --json assets -q '.assets[].name')
  for f in "${assets[@]}" "${manifests[@]}"; do
    if grep -qx "$(basename "$f")" <<<"$existing"; then fail "$TAG already has $(basename "$f")"; fi
  done
  # One SHA256SUMS for the release: the macOS lines and these.
  if grep -qx SHA256SUMS <<<"$existing"; then
    gh release download "$TAG" -R "$REPO" -p SHA256SUMS -O "$WORK/SHA256SUMS.release"
    cat "$WORK/SHA256SUMS.release" "$OUT/SHA256SUMS" | awk '!seen[$2]++' > "$WORK/SHA256SUMS"
  else
    cp "$OUT/SHA256SUMS" "$WORK/SHA256SUMS"
  fi
  gh release upload "$TAG" -R "$REPO" "${assets[@]}"
else
  # No macOS build in this version: a release of its own, not marked the
  # latest, so the Homebrew cask and the macOS download keep the last DMG.
  # The apps and the site look for the newest release that has their files.
  if ! git rev-parse -q --verify "refs/tags/$TAG" >/dev/null; then
    git tag -a "$TAG" -m "OpenTodo $VERSION"
  fi
  git push -q origin "$TAG"
  cp "$OUT/SHA256SUMS" "$WORK/SHA256SUMS"
  gh release create "$TAG" -R "$REPO" --verify-tag --latest=false --title "OpenTodo $VERSION" \
    --notes-file "$WORK/notes.md" "${assets[@]}"
fi
# The manifests last: an app never sees one whose files aren't there yet.
gh release upload "$TAG" -R "$REPO" --clobber "$WORK/SHA256SUMS" "${manifests[@]}"
say "done: $(gh release view "$TAG" -R "$REPO" --json url -q .url)"
