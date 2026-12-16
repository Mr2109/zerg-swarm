#!/bin/bash
# idle-fill-cron.sh —— cron 入口（无参）
#   三层顺序（Mr2109 设计 §11.1）：业务 → **内部任务** → 意见池
#   ① 内部任务优先：派出去就退（一件一件）
#   ② 内部无事可做 ⇒ 才轮到意见池
#   ③ 只在真派了/失败时输出（否则静默，watchdog 模式）
IF_OUT=$(bash "$HOME/.hermes/scripts/internal-fill.sh" 2>&1)
case "$IF_OUT" in
  *task-*) printf '%s\n' "$IF_OUT"; exit 0 ;;
esac

# ★ 2026-12-13：内部任务正在跑/排队时，**不派意见池** —— 三层是"优先级"不是"并行"。
#   （实测：内部 health 与一条意见任务同时上了机，说明这里少了一道闸。）
INT_ACTIVE=$(cd "$HOME/00Zerg" && ./bin/zerg task ls --json id,status,slice_id 2>/dev/null | python3 -c "
import json,sys
d=json.load(sys.stdin)
print(sum(1 for t in (d.get('items') or []) if (t.get('slice_id') or '').startswith('internal-') and t.get('status') in ('running','queued','retry','waiting_retry')))
")
[ "${INT_ACTIVE:-0}" != "0" ] && exit 0

ACTIVE=$(cd "$HOME/00Zerg" && ./bin/zerg task ls --json id,status,slice_id 2>/dev/null | python3 -c "
import json,sys
d=json.load(sys.stdin)
print(' '.join((t.get('slice_id') or '')[5:] for t in (d.get('items') or []) if (t.get('slice_id') or '').startswith('idea-') and t.get('status') in ('running','queued','retry','waiting_retry','paused')))
")
export IDEA_ACTIVE="$ACTIVE"
exec bash "$HOME/.hermes/scripts/idle-fill.sh" --yes --quiet
