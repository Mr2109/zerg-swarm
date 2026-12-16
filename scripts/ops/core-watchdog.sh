#!/bin/bash
# core-watchdog.sh —— 主控「冻死」探测与自愈（GAP-20260926-217）
#
# 为什么另起一个守护：launchd 的 KeepAlive 只管「进程没了」；冻死那次的形态是
# **pid 活着、控制面不响应**，KeepAlive 结构上抓不到。所以探测必须是「打健康面」。
#
# 判据：127.0.0.1:8581/health 连续 3 次非 200（每 30s 一次 ⇒ 90s）才动手。
# 防误杀：门禁/提交在跑时只记不动（否则会在提交中途把主控踢掉）。
#
# 用法：core-watchdog.sh [--dry-run]
set -uo pipefail

PORT="${ZERG_WATCHDOG_PORT:-8581}"
URL="http://127.0.0.1:${PORT}/health"
STATE="${ZERG_STATE_DIR:-$HOME/.zerg/state}"
LOG="${STATE}/core-watchdog.log"
CNT="${STATE}/core-watchdog.fails"
LOCK="${ZERG_GATE_LOCK_DIR:-$HOME/.zerg/gate-lock}"
DRY=0
[ "${1:-}" = "--dry-run" ] && DRY=1

mkdir -p "$STATE"
now() { date '+%Y-%m-%dT%H:%M:%S%z'; }
say() { printf '%s %s\n' "$(now)" "$*" >> "$LOG"; [ "$DRY" = 1 ] && printf '%s %s\n' "$(now)" "$*"; }

# ① 提交/门禁在跑 ⇒ 只记不动
if [ -d "$LOCK" ] || pgrep -f 'zerg repo commit|precommit-gates.sh' >/dev/null 2>&1; then
  say "skip：门禁/提交在跑（锁=${LOCK}），本轮不判"
  exit 0
fi

code=$(curl -s -o /dev/null -w '%{http_code}' -m 3 "$URL" 2>/dev/null)
[ -z "$code" ] && code=000
fails=$(cat "$CNT" 2>/dev/null || echo 0)
case "$code" in
  2*) fails=0 ;;
  *)  fails=$((fails + 1)); [ "$fails" -gt 3 ] && fails=3 ;;
esac
printf '%s' "$fails" > "$CNT"

if [ "$code" = "200" ]; then
  [ "$fails" = 0 ] && say "ok：/health 200（连败清零）"
  exit 0
fi

say "warn：/health=${code}（连败 ${fails}/3）"
if [ "$fails" -lt 3 ]; then
  exit 0
fi

pid=$(pgrep -f 'bin/zerg-core' | head -1)
if [ "$DRY" = 1 ]; then
  say "dry-run：本应 kickstart -k com.zerg.core（pid=${pid:-无}）"
  printf '0' > "$CNT"
  exit 0
fi
say "action：连败 ${fails} 次 ⇒ launchctl kickstart -k com.zerg.core（pid=${pid:-无}）"
launchctl kickstart -k "gui/$(id -u)/com.zerg.core" 2>>"$LOG"
sleep 12
after=$(curl -s -o /dev/null -w '%{http_code}' -m 3 "$URL" 2>/dev/null)
[ -z "$after" ] && after=000
say "after：重启后 /health=${after}（新 pid=$(pgrep -f 'bin/zerg-core' | head -1)）"
printf '0' > "$CNT"
