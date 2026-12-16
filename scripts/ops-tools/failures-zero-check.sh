#!/bin/bash
# failures-zero-check.sh —— 「零失败」当异常（T3 · 2026-12-07）。
#
# 用途：统计最近 N 天内**非探针**失败事实的条数；为 0 ⇒ 报警（exit 3）。
#   理由：失败面自己静默时，"零失败"看起来像健康 —— 这是最危险的假绿。
#
# 用法：failures-zero-check.sh [--days N]   （默认 7，✗ 不硬编码进逻辑）
# 退码：0 = 有事实（正常）· 3 = 窗口内零事实（可疑，不是错）
set -euo pipefail
DAYS=7
while [ $# -gt 0 ]; do
  case "$1" in
    --days) DAYS="${2:?--days 需要数字}"; shift 2 ;;
    *) echo "failures-zero-check: 未知参数 $1" >&2; exit 2 ;;
  esac
done
STATE="${ZERG_STATE_DIR:-$HOME/.zerg/state}"
LEDGER="$STATE/zerg-failures.jsonl"
if [ ! -f "$LEDGER" ]; then
  echo "failures-zero-check: 账本不存在（${LEDGER}）⇒ 视为零事实（可疑）" >&2
  exit 3
fi
N="$(python3 - "$LEDGER" "$DAYS" <<'PY'
import json,sys,datetime
path,days=sys.argv[1],int(sys.argv[2])
cut=datetime.datetime.now(datetime.timezone.utc)-datetime.timedelta(days=days)
n=0
for line in open(path,errors="replace"):
    line=line.strip()
    if not line: continue
    try: r=json.loads(line)
    except Exception: continue
    if r.get("kind")=="negctl_probe": continue
    at=r.get("at","")
    try: t=datetime.datetime.fromisoformat(at.replace("Z","+00:00"))
    except Exception: continue
    if t>=cut: n+=1
print(n)
PY
)"
if [ "$N" -eq 0 ]; then
  echo "⚠ failures-zero-check: 最近 ${DAYS} 天**零条**失败事实 ⇒ 可疑（失败面可能静默）" >&2
  exit 3
fi
echo "failures-zero-check: ok（最近 ${DAYS} 天 $N 条事实）"
