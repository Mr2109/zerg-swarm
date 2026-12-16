#!/bin/bash
# merge-state-cron.sh —— 合并三档刷新（每 5 分钟）
#
# 为什么要有它：三档（已合并/待合并/不需合并）是**快照**，UI 只读 `state/merge-state.json`。
# 任务一完成，「成功」行就要能显示档位；靠 receive-scan（30 分钟）太慢，且它一旦失败
# 界面就会长期显示"只成功、无档位"（2026-12-14 实测：4 条刚完成的任务全无档位，
# 根因是生成器 `merge-state.sh` 里 `rc_d,dout=git(...)` 解包崩溃，--write 从未写成）。
#
# 静默：无输出、无通知；失败写一行到日志，供人查。
set -u
S="$HOME/.hermes/scripts"
LOG="$HOME/.zerg/state/merge-state-cron.log"
out=$(bash "$S/merge-state.sh" --write 2>&1)
rc=$?
if [ "$rc" != "0" ]; then
  printf '%s rc=%s %s\n' "$(date '+%Y-%m-%dT%H:%M:%S')" "$rc" "$(printf '%s' "$out" | LC_ALL=C tr '\n' ' ' | LC_ALL=C cut -c1-300)" >> "$LOG"
  exit 0   # 交给 cron 的 rc 恒 0，不在日志里连坐
fi
exit 0
