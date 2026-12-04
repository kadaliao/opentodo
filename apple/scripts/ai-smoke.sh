#!/bin/bash
# The AI assistant end to end on an iOS simulator, against the real server
# (https://todo.liaoxingyi.com) and its model: AssistantSmokeUITests signs
# in, says “明天下午3点和设计组开会 #工作”, undoes it, has a list deleted
# (which asks first), then adds three tasks for today and presses 今日计划's
# 帮我排一下 (worked out on the device: a suggestion card, or “不用调整”;
# 不用了, the tasks go to the trash) —
# docs/apple.md §10, “端到端”.
#
#   apple/scripts/ai-smoke.sh [simulator name]      (default OT-ai-ui)
#
# The account comes from ~/.config/opentodo/ai-smoke.env (OT_SMOKE_EMAIL,
# OT_SMOKE_PASSWORD), read with `source` and handed to the test runner as
# TEST_RUNNER_* variables; neither is ever printed: the output is scrubbed
# of both, and the result bundle (which keeps the run's log) goes to a
# temporary directory that's deleted afterwards. Screenshots:
# apple/.shots/ai-ui/e2e-*.png. Uses a few of the account's daily AI
# requests. The simulator is shut down when it's done.
#
# Environment:
#   OT_NO_BUILD=1      skip regenerating the project (still builds for test)
set -euo pipefail
APPLE="$(cd "$(dirname "$0")/.." && pwd)"
SIM="${1:-OT-ai-ui}"
ENV_FILE="$HOME/.config/opentodo/ai-smoke.env"

[ -f "$ENV_FILE" ] || { echo "没有 $ENV_FILE（要有 OT_SMOKE_EMAIL、OT_SMOKE_PASSWORD）" >&2; exit 2; }
set +x
# shellcheck disable=SC1090
source "$ENV_FILE"
[ -n "${OT_SMOKE_EMAIL:-}" ] && [ -n "${OT_SMOKE_PASSWORD:-}" ] || { echo "$ENV_FILE 里缺 OT_SMOKE_EMAIL 或 OT_SMOKE_PASSWORD" >&2; exit 2; }
export OT_SMOKE_EMAIL OT_SMOKE_PASSWORD
export TEST_RUNNER_OT_AI_SMOKE=1
export TEST_RUNNER_OT_SMOKE_EMAIL="$OT_SMOKE_EMAIL"
export TEST_RUNNER_OT_SMOKE_PASSWORD="$OT_SMOKE_PASSWORD"
export TEST_RUNNER_OT_SMOKE_SHOTS="$APPLE/.shots/ai-ui"
mkdir -p "$APPLE/.shots/ai-ui"

# Replaces the account's email and password in what passes through.
scrub() {
  python3 -I -u -c '
import os, sys
secrets = [s for s in (os.environ.get("OT_SMOKE_EMAIL"), os.environ.get("OT_SMOKE_PASSWORD")) if s]
for line in sys.stdin:
    for s in secrets:
        line = line.replace(s, "<redacted>")
    sys.stdout.write(line)
'
}

udid="$(xcrun simctl list devices available -j | python3 -I -c '
import json, sys
for devs in json.load(sys.stdin)["devices"].values():
    for d in devs:
        if d["name"] == sys.argv[1]: print(d["udid"]); sys.exit(0)
' "$SIM")"
[ -n "$udid" ] || { echo "没有叫 $SIM 的模拟器（apple/scripts/shot.sh ios $SIM … 会建一个）" >&2; exit 2; }

work="$(mktemp -d "${TMPDIR:-/tmp}/ot-ai-smoke.XXXXXX")"
cleanup() {
  rm -rf "$work"
  xcrun simctl shutdown "$udid" 2>/dev/null || true
}
trap cleanup EXIT

xcrun simctl boot "$udid" 2>/dev/null || true
xcrun simctl bootstatus "$udid" -b >/dev/null
# The keyboard's first-run tip covers the panel.
xcrun simctl spawn "$udid" defaults write com.apple.Preferences DidShowContinuousPathIntroduction -bool true 2>/dev/null || true

[ -n "${OT_NO_BUILD:-}" ] || "$APPLE/scripts/generate.sh" >/dev/null
cd "$APPLE"
status=0
xcodebuild test -project OpenTodo.xcodeproj -scheme OpenTodoUITestsIOS \
    -destination "id=$udid" -derivedDataPath .derived \
    -resultBundlePath "$work/result.xcresult" \
    -only-testing:OpenTodoUITestsIOS/AssistantSmokeUITests 2>&1 \
  | scrub > "$work/log.txt" || status=$?
grep -E "Test Case|error:|XCTAssert|failed|passed|skipped|\*\* TEST" "$work/log.txt" | grep -v "^\s*$" | tail -40
ls "$APPLE/.shots/ai-ui"/e2e-*.png 2>/dev/null || true
exit "$status"
