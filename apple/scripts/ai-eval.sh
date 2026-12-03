#!/bin/bash
# Runs the assistant's offline eval (OpenTodoKit/Tests/OpenTodoAssistantTests/
# Eval/cases.json) against a real OpenAI-compatible model and prints the pass
# rate. It sends about 50 commands, several requests each: it costs money.
#
#   OT_AI_BASE_URL=https://api.deepseek.com/v1 OT_AI_KEY=… OT_AI_MODEL=deepseek-flash ./scripts/ai-eval.sh
#   ./scripts/ai-eval.sh create-meeting,batch-move     # only these cases
#
# Optional: OT_AI_SMART_MODEL, OT_AI_TIER=smart, OT_AI_EXTRA='{"temperature":0}'
# (merged into each request), OT_AI_EVAL_REPORT=path (JSON report; default
# apple/.derived/ai-eval.json), OT_AI_EVAL_MIN=0.8 (fail below this rate).
# The key is only passed through the environment, never printed.
set -euo pipefail
APPLE="$(cd "$(dirname "$0")/.." && pwd)"

missing=()
# Through an OpenTodo server instead: OT_AI_BASE_URL=<its address> OT_AI_SERVER_TOKEN=<session token>.
need="OT_AI_BASE_URL OT_AI_KEY OT_AI_MODEL"
[ -n "${OT_AI_SERVER_TOKEN:-}" ] && need="OT_AI_BASE_URL"
for v in $need; do
    [ -n "${!v:-}" ] || missing+=("$v")
done
if [ ${#missing[@]} -gt 0 ]; then
    echo "缺少环境变量：${missing[*]}" >&2
    echo "例：OT_AI_BASE_URL=https://api.deepseek.com/v1 OT_AI_KEY=… OT_AI_MODEL=deepseek-flash $0" >&2
    exit 2
fi
if [ -n "${1:-}" ]; then export OT_AI_EVAL_CASES="$1"; fi
mkdir -p "$APPLE/.derived"
export OT_AI_EVAL=1
export OT_AI_EVAL_REPORT="${OT_AI_EVAL_REPORT:-$APPLE/.derived/ai-eval.json}"
case "$OT_AI_EVAL_REPORT" in /*) ;; *) OT_AI_EVAL_REPORT="$PWD/$OT_AI_EVAL_REPORT" ;; esac  # the tests run from OpenTodoKit

rm -f "$OT_AI_EVAL_REPORT"
echo "模型 ${OT_AI_MODEL:-服务器} @ ${OT_AI_BASE_URL}；报告写到 ${OT_AI_EVAL_REPORT}"
cd "$APPLE/OpenTodoKit"
# Only the eval's lines: ✓ / ✗ per case, the reasons, the summary.
swift test --filter 'EvalTests/live' 2>&1 | grep -E '^(✓|✗|评测：)|^    [^[:cntrl:]]|error:|✘' || true
test -f "$OT_AI_EVAL_REPORT"
