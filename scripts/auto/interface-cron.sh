#!/bin/bash
# interface-cron.sh —— 接口体检的 cron 入口：只在有真问题时输出（撞件 / 在跑任务 0 份交接单）
out=$(bash "$HOME/.hermes/scripts/interface-check.sh" 2>&1)
bad=$(printf '%s\n' "$out" | grep -c '⚠' || true)
lost=$(printf '%s\n' "$out" | grep -c '交接单 0 份' || true)
if [ "${bad:-0}" != "0" ] || [ "${lost:-0}" != "0" ]; then
  printf '%s\n' "$out" | grep -E '⚠|交接单 0 份'
fi
