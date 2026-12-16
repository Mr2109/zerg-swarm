#!/bin/bash
# inspection-collect-cron.sh —— 体检回收（spool → 账）：只在真入账时输出
OUT=$(python3 "$HOME/.hermes/scripts/inspect.py" collect 2>&1)
case "$OUT" in
  *"入账 0"*) exit 0 ;;   # 无事可做 ⇒ 静默（watchdog）
esac
printf '%s\n' "$OUT"
