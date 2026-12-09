#!/bin/sh
# Makes internal/fonts/han.otf: Noto Sans CJK SC Regular (SIL OFL 1.1) cut
# down to the characters of the app's own strings, the 3,755 of GB2312's
# first level and its punctuation, renamed "OpenTodo Han". The app
# registers it only on a Linux system with no font for Chinese
# (internal/fonts), as an archive installed with install.sh can find.
# Run from mygo/ after changing many strings; needs Docker and python3.
set -e
cd "$(dirname "$0")/../.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
python3 - >"$work/chars.txt" <<'EOF'
import os
chars = set()
for root, _, files in os.walk("internal"):
    for f in files:
        if f.endswith(".go") and not f.endswith("_test.go"):
            for c in open(os.path.join(root, f), encoding="utf-8").read():
                if 0x2000 < ord(c) < 0x1F000:
                    chars.add(c)
for b1 in list(range(0xA1, 0xAA)) + list(range(0xB0, 0xD8)):
    for b2 in range(0xA1, 0xFF):
        try:
            chars.add(bytes([b1, b2]).decode("gb2312"))
        except UnicodeDecodeError:
            pass
print("".join(sorted(chars)))
EOF
docker run --rm --platform linux/arm64 --user root -v "$work:/work" \
	"${IMAGE:-opentodo-mygo-linux-desk}" sh -c '
apt-get update -qq >/dev/null && apt-get install -y -qq --no-install-recommends python3-fonttools >/dev/null
python3 -m fontTools.subset /usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc --font-number=2 \
	--text-file=/work/chars.txt --layout-features="*" --no-hinting --output-file=/work/sub.otf
python3 - <<EOF
from fontTools.ttLib import TTFont
f = TTFont("/work/sub.otf")
names = {1: "OpenTodo Han", 3: "OpenTodo Han Regular (subset of Noto Sans CJK SC)", 4: "OpenTodo Han Regular",
         6: "OpenTodoHan-Regular", 16: "OpenTodo Han", 17: "Regular"}
f["name"].names = [n for n in f["name"].names if n.nameID not in names or n.platformID != 3]
for i, v in names.items():
    f["name"].setName(v, i, 3, 1, 0x409)
f["CFF "].cff.fontNames = ["OpenTodoHan-Regular"]
f.save("/work/han.otf")
EOF'
cp "$work/han.otf" internal/fonts/han.otf
ls -l internal/fonts/han.otf
