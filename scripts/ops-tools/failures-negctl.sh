#!/bin/bash
# failures-negctl.sh —— 失败事实面的**负控探针**（T3 · 2026-12-07）。
#
# 用途：向失败账本写一条**已知**事实（kind=negctl_probe），再读回断言它真的落盘。
#   目的不是"测试功能"，而是防"账本静默"——账本坏了/路径漂了时，这里必须响。
#
# 退码：0 = 探针可见（健康）· 2 = 探针没落盘（账本坏了，**)必须查**）
#
# 口径：走账本文件本身（append-only JSONL），✗ 不走 core 内部包（脚本验的是"文件面"）。
set -euo pipefail
STATE="${ZERG_STATE_DIR:-$HOME/.zerg/state}"
LEDGER="$STATE/zerg-failures.jsonl"
STAMP="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
ID="negctl-$(date -u +%s)-$$"

mkdir -p "$STATE"
printf '{"subject":"%s","kind":"negctl_probe","basis":"scripts/ops-tools/failures-negctl.sh","evidence":"负控探针","action":"none","at":"%s"}\n' \
  "$ID" "$STAMP" >> "$LEDGER"

if ! grep -q "\"$ID\"" "$LEDGER"; then
  echo "failures-negctl: 探针 $ID 没落盘（账本 $LEDGER 静默）" >&2
  exit 2
fi
echo "failures-negctl: ok（探针 $ID 已可见 · 账本 ${LEDGER}）"
