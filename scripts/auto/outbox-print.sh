#!/bin/bash
# outbox-print.sh —— 收口件「待发清单」渲染器 + 确认式归档。
#
# ★ 2026-12-13 实测事故（必读）：原版**打印后立刻 mv sent/**，而 WeChat(iLink) 的推送只在
#   「用户刚发过消息」的窗口内有效 —— cron 在窗口外推送报 `session not ready: ret=-2`，
#   件却被移进 sent/ ⇒ **消息永久丢失、无人知道**（A 单 done + 3 单 waiting_retry 就这样丢的）。
#
# 现在两段式：
#   默认（flush 列表）：只打印待发件，**不搬件** —— 我可以把它写进回话里带给用户。
#   --ack <key…>      ：确认真发出去之后，把这几件搬 sent/（不带 key ⇒ 搬全部当前待发）。
#   --pending         ：只打印文件名（给脚本用）。
#
# 纪律沿用 F-20：幂等（sent/ 同名即删重复）· 坏件搬 failed/ 并点名 · 无件静默。
set -u
D="${HOME}/.zerg/state/outbox"
SENT="${D}/sent"
FAIL="${D}/failed"
mkdir -p "${SENT}" "${FAIL}" 2>/dev/null || exit 0
[ -d "${D}" ] || exit 0
shopt -s nullglob

mode="print"
keys=()
if [ "${1:-}" = "--ack" ]; then
  mode="ack"; shift; keys=("$@")
elif [ "${1:-}" = "--pending" ]; then
  mode="pending"
fi

if [ "$mode" = "pending" ]; then
  for f in "${D}"/*.json; do [ -f "$f" ] && basename "$f"; done
  exit 0
fi

if [ "$mode" = "ack" ]; then
  n=0
  for f in "${D}"/*.json; do
    [ -f "$f" ] || continue
    base="$(basename "$f")"
    if [ ${#keys[@]} -gt 0 ]; then
      hit=0
      for k in "${keys[@]}"; do [ "$k" = "$base" ] && hit=1 && break; done
      [ "$hit" = 1 ] || continue
    fi
    mv "$f" "${SENT}/${base}" 2>/dev/null && n=$((n+1))
  done
  echo "已归档 sent/ $n 件"
  exit 0
fi

# 打印模式：只读不搬（保证「没送到用户手里」的件不会消失）
for f in "${D}"/*.json; do
  [ -f "$f" ] || continue
  base="$(basename "$f")"
  if [ -f "${SENT}/${base}" ]; then
    rm -f "$f" 2>/dev/null   # 幂等：已确认发过的重复件，删掉
    continue
  fi
  out="$(python3 - "$f" <<'PY'
import json,sys,os
p=sys.argv[1]
try:
    d=json.load(open(p,encoding='utf-8'))
except Exception as e:
    print("__BAD__\t%s\tJSON 解析失败：%s" % (os.path.basename(p), e)); raise SystemExit
if not str(d.get('task_id') or '').strip():
    print("__BAD__\t%s\t缺 task_id" % os.path.basename(p)); raise SystemExit
if str(d.get('summary') or '').strip():
    print(d['summary'].rstrip()); raise SystemExit
st=d.get('final_state','?')
deliv='是' if d.get('delivered') else ('否（无证据）' if d.get('no_evidence') else '否')
nd=d.get('not_done') or []
nds='；'.join(nd[:2]) if nd else '无'
if len(nd)>2: nds += ' …(共%d条)' % len(nd)
print("【任务收口】%s" % d.get('task_id',''))
print("· 终态：%s · 算交付：%s" % (st, deliv))
print("· 机器/模型：%s / %s" % (d.get('machine') or '—', d.get('model') or '—'))
print("· 锚点：%d（件:行 %d）" % (int(d.get('anchors') or 0), int(d.get('file_line') or 0)))
print("· 未做项：%s" % nds)
print("· 报告：%s" % (d.get('report_path') or '—'))
PY
)"
  case "${out}" in
    __BAD__*)
      why="$(printf '%s' "${out}" | cut -f3)"
      mv "$f" "${FAIL}/${base}" 2>/dev/null
      printf '【投递降级】%s 已移入 failed/ —— %s\n\n' "${base}" "${why}"
      continue
      ;;
  esac
  [ -n "${out}" ] || { printf '【空件】%s（无摘要、零步）—— 未搬，等人判\n\n' "${base}"; continue; }
  printf '%s\n\n' "${out}"
done
exit 0
