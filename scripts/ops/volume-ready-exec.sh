#!/bin/bash
# volume-ready-exec.sh —— 卷就绪等待器（GAP-20261013-16 · B 案 · 家目录内盘一层小启动器）
#
# 为什么需要：
#   程序本体在外置卷（/Volumes/AHZ）上，launchd 的 spawn 可能先于卷挂载 ⇒ 直接跑真件
#   拿到 EX_CONFIG(78)，再被 ThrottleInterval 限速卡住；kickstart 会挂住不返回。
#   所以在「家目录内盘」放这一层：只等卷，不搬逻辑。
#
# 行为契约（三条，缺一不可）：
#   ① 就绪 ⇒ exec 真件：同一 PID、参数逐字透传（"$@"）、退出码透传（exec 语义）。
#   ② 超时 ⇒ 明确报话（含超时时长与两项检查读数）并非 0 退（75 = EX_TEMPFAIL），
#      不静默成功、不无期挂着。
#   ③ 就绪判据是**双检**（防「空挂载点目录」假就绪）：
#        a. 书签/挂载表：/sbin/mount 里真有 “<dev> on <VOL> (” 一行（dev 以 /dev/ 开头）。
#           仅 [ -d "$VOL" ] 会假通过 —— 卷没挂时该目录只是个空目录，这正是原缺口的坑。
#        b. 可读性：哨兵路径存在且可读（目录还要求可进入）。
#
# 自包含：纯 bash 3.2（macOS 自带）+ /bin/date + /bin/sleep + 外部挂载表命令；
#         不读写仓库、不写外置卷、不碰 launchd、不 sudo。
#
# 用法：
#   volume-ready-exec.sh [选项] [--] <真件> [真件参数...]
#
# 选项：
#   --volume <路径>      目标卷（默认 $ZERG_WAIT_VOLUME 或 /Volumes/AHZ）
#   --timeout <秒>       等待上限（默认 $ZERG_WAIT_TIMEOUT 或 120）
#   --interval <秒>      探脉间隔（默认 $ZERG_WAIT_INTERVAL 或 2）
#   --sentinel <路径>    可读性哨兵（默认 $ZERG_WAIT_SENTINEL 或目标卷根本身）
#   --dry-run            干跑：只打印将 exec 的 argv 与此刻双检读数，不等、不 exec
#   -h, --help           本帮助
#
# 干跑（--dry-run）的约定（本件自家旗标，只吃到 "--" 或第一个非选项为止）：
#   ① 只打印计划到 stdout：将 exec 的 argv（逐枚一行 + 一行 shell 引用形）＋ 此刻双检读数。
#   ② 只做**一次**探脉，不 sleep、不等待 —— 干跑不该被「卷没挂」挂住 120s。
#   ③ 不 exec、不建目录、不写文件、不碰 launchd：除 stdout/stderr 外系统状态逐字不变。
#   ④ 退码恒 0（计划本身成功）；「卷是否就绪」写在计划里，不折成退码。
#   ⑤ 只消费本件自己的 --dry-run；"--" 之后的 --dry-run 是**真件的**参数，原样透传。
#
# 退码：
#   0..255  真件自己的退出码（exec 透传；被信号杀则是 128+n）
#   75      等待超时（EX_TEMPFAIL）—— 「没等到」，不是「真件失败」
#   64      用法错误（EX_USAGE）
#   127     真件 exec 失败（路径不存在/不可执行）
#
# 环境旋钮（测试与换卷用）：
#   ZERG_WAIT_VOLUME / ZERG_WAIT_TIMEOUT / ZERG_WAIT_INTERVAL / ZERG_WAIT_SENTINEL
#   ZERG_WAIT_MOUNT_BIN  挂载表来源（默认 /sbin/mount；自测用假件模拟卷）
#   ZERG_WAIT_QUIET=1    只留错误行（成功时的探脉行不打）
#
# 例：
#   volume-ready-exec.sh --timeout 180 -- /Volumes/AHZ/00\ 项目/模型类/Zerg/bin/zerg-agentd --host 127.0.0.1
set -uo pipefail

VOL="${ZERG_WAIT_VOLUME:-/Volumes/AHZ}"
TIMEOUT="${ZERG_WAIT_TIMEOUT:-120}"
INTERVAL="${ZERG_WAIT_INTERVAL:-2}"
SENTINEL="${ZERG_WAIT_SENTINEL:-}"
MOUNT_BIN="${ZERG_WAIT_MOUNT_BIN:-/sbin/mount}"
QUIET="${ZERG_WAIT_QUIET:-0}"
DRY=0

PROG="${0##*/}"
RC_TIMEOUT=75
RC_USAGE=64

ts() { date '+%Y-%m-%dT%H:%M:%S%z'; }
say() { [ "$QUIET" = 1 ] || printf '[volume-ready] %s %s\n' "$(ts)" "$*" >&2; }
err() { printf '[volume-ready] %s 错误：%s\n' "$(ts)" "$*" >&2; }

usage() {
  sed -n '2,/^set -uo pipefail$/p' "$0" | sed '$d' >&2
  exit "${1:-$RC_USAGE}"
}

die_usage() {
  err "$*"
  printf '用法：%s [--volume 路径] [--timeout 秒] [--interval 秒] [--sentinel 路径] [--dry-run] [--] <真件> [参数...]\n' "$PROG" >&2
  exit "$RC_USAGE"
}

# ---- 参数解析（自家 --xxx 只吃到 "--" 或第一个非选项为止；之后一律原样透传） ----
CMD=()
while [ "$#" -gt 0 ]; do
  case "$1" in
    --volume)   [ "$#" -ge 2 ] || die_usage "--volume 缺值"; VOL="$2"; shift 2 ;;
    --timeout)  [ "$#" -ge 2 ] || die_usage "--timeout 缺值"; TIMEOUT="$2"; shift 2 ;;
    --interval) [ "$#" -ge 2 ] || die_usage "--interval 缺值"; INTERVAL="$2"; shift 2 ;;
    --sentinel) [ "$#" -ge 2 ] || die_usage "--sentinel 缺值"; SENTINEL="$2"; shift 2 ;;
    --dry-run)  DRY=1; shift ;;
    -h|--help)  usage 0 ;;
    --)         shift; CMD=("$@"); break ;;
    -*)         die_usage "未知选项：$1" ;;
    *)          CMD=("$@"); break ;;
  esac
done

[ "${#CMD[@]}" -ge 1 ] || die_usage "缺真件（要 exec 的命令）"
[ -n "$VOL" ] || die_usage "--volume 不能为空"
[ -n "$SENTINEL" ] || SENTINEL="$VOL"

case "$TIMEOUT" in ''|*[!0-9]*) die_usage "--timeout 必须是正整数秒：$TIMEOUT" ;; esac
case "$INTERVAL" in ''|*[!0-9]*) die_usage "--interval 必须是正整数秒：$INTERVAL" ;; esac
[ "$INTERVAL" -ge 1 ] || die_usage "--interval 至少 1 秒"

TARGET="${CMD[0]}"

# ---- 双检 ----
# a. 书签/挂载表检：mount 输出里真有 “<dev> on <VOL> (” 且 dev 是 /dev/*。
#    只用 [ -d ] 不够：卷未挂时 /Volumes/AHZ 往往是存在的空目录（假就绪）。
mounted_at_bookmark() {
  [ -d "$VOL" ] || return 1
  "$MOUNT_BIN" 2>/dev/null | awk -v vol="$VOL" '
    {
      # 形如：/dev/disk3s1 on /Volumes/AHZ (apfs, local, ...)
      pfx = " on " vol " ("
      if (index($0, pfx) > 0) {
        dev = substr($0, 1, index($0, " on ") - 1)
        if (dev ~ /^\/dev\//) { found = 1; exit }
      }
    }
    END { exit(found ? 0 : 1) }
  '
}

# b. 可读性检：哨兵存在且可读；目录还要求可进入。
readable_at_sentinel() {
  [ -e "$SENTINEL" ] || return 1
  [ -r "$SENTINEL" ] || return 1
  if [ -d "$SENTINEL" ]; then
    [ -x "$SENTINEL" ] || return 1
  fi
  return 0
}

mount_state() { mounted_at_bookmark && printf '是' || printf '否'; }
read_state()  { readable_at_sentinel && printf '是' || printf '否'; }

# ---- 干跑（--dry-run）：只打印计划，一次探脉，不等、不 exec、不改状态 ----
if [ "$DRY" = 1 ]; then
  printf '[volume-ready] 干跑（--dry-run）⇒ 只出计划：不等待、不 exec、不改任何状态\n'
  printf '卷: %s\n' "$VOL"
  printf '哨兵: %s\n' "$SENTINEL"
  printf '双检（此刻单次探脉，未等待）: 挂载表:%s 可读:%s\n' "$(mount_state)" "$(read_state)"
  if [ -x "$TARGET" ]; then
    printf '就绪时的交法: 直接 exec（目标可执行，同 PID）\n'
  elif [ -f "$TARGET" ]; then
    printf '就绪时的交法: /bin/bash 装载（目标存在但不可执行，退码仍透传）\n'
  else
    printf '就绪时的交法: 无法交（目标不存在/不可执行 ⇒ 真跑退 127）\n'
  fi
  printf '将 exec 的 argv（%d 枚，逐枚一行）:\n' "${#CMD[@]}"
  i=0
  for a in "${CMD[@]}"; do
    printf '  argv[%d]=%s\n' "$i" "$a"
    i=$(( i + 1 ))
  done
  printf '将执行的命令行（shell 引用形，可复算）:\n  exec'
  for a in "${CMD[@]}"; do printf ' %q' "$a"; done
  printf '\n'
  exit 0
fi

START=$(date +%s)
DEADLINE=$(( START + TIMEOUT ))
POLLS=0

say "启动：等卷 $VOL 就绪（上限 ${TIMEOUT}s · 每 ${INTERVAL}s 探脉）· 哨兵 $SENTINEL · 真件 $TARGET"

while :; do
  POLLS=$(( POLLS + 1 ))
  if mounted_at_bookmark && readable_at_sentinel; then
    say "卷就绪（挂载表:是 可读:是 · 第 ${POLLS} 次探脉）⇒ exec 交出：$TARGET"
    # 参数逐字透传；能直接 exec 就 exec（同 PID），非可执行的脚本件交给 bash。
    if [ -x "$TARGET" ]; then
      exec "${CMD[@]}"
    elif [ -f "$TARGET" ]; then
      say "真件不可执行但存在 ⇒ 用 /bin/bash 装载（只此一例，退码仍透传）"
      exec /bin/bash "${CMD[@]}"
    fi
    err "真件不可执行或不存在：${TARGET}（等待期间未核实真件，此刻 exec 失败）退码 127"
    exit 127
  fi

  NOW=$(date +%s)
  if [ "$NOW" -ge "$DEADLINE" ]; then
    break
  fi

  LEFT=$(( DEADLINE - NOW ))
  NAP="$INTERVAL"
  [ "$NAP" -gt "$LEFT" ] && NAP="$LEFT"
  [ "$NAP" -ge 1 ] || NAP=1
  sleep "$NAP"
done

# ---- 超时出口：明确报话（含超时时长与两项检查读数）+ 非 0 退。 ----
WAITED=$(( $(date +%s) - START ))
err "等待卷就绪超时（超时时长 ${TIMEOUT}s · 实际等待 ${WAITED}s · 探脉 ${POLLS} 次）：卷 ${VOL} 未就绪 —— 挂载表:$(mount_state) 可读:$(read_state) 哨兵 ${SENTINEL} ⇒ 不 exec 真件 ${TARGET}、不静默成功，退码 ${RC_TIMEOUT}(EX_TEMPFAIL)。卷挂上后重起本件即可（或 launchd 看 /Volumes/AHZ 的 WatchPaths 会再拉一次）。"
exit "$RC_TIMEOUT"
