#!/usr/bin/env bash
# nightly-gate.sh —— 夜间全量门（T-05 · 每夜 06:00 由 LaunchAgent 触发 · 实际时刻以仓外
#   ~/Library/LaunchAgents/com.zerg.nightly-gate.plist 的 StartCalendarInterval 为准）
#
# 为什么存在
# ----------
# 提交闸（`.githooks/pre-commit`）跑的是 `precommit-gates.sh --fast`（便宜子集），
# 全量档与两棵 Go module 的 `go test ./... -count=1` **不在必经之路上** ⇒ 只靠「谁记得手动跑」
# ⇒ 全量面的红会被拖到发布前才炸。本脚本把「全量」钉在**时间**上：每夜跑一遍，红了留证。
#
# 三条硬规矩（与仓里既有门同一族口径）
# ------------------------------------
# ① **一步一个独立日志文件**、一次运行一个独立结果行（`steps.tsv` 追加），
#    判定只看**真实退出码**；失败数从 `steps.tsv` 数出来 —— **没有**在子壳里自增的计数器
#    （`( cd core && n=$((n+1)) )` 那种改的是子壳副本，回到父壳仍是 0，2026-09-16 的假绿事故同源）。
# ② **不与提交抢锁**：`precommit-gates.sh` 自带单实例闸（内核 flock，锁
#    `${ZERG_GATE_LOCK_DIR:-$TMPDIR}/zerg-gate-instance/gate-run.lock`），撞上就是 rc=2「不给结论」，
#    不排队。⇒ 本脚本**跑前先探**（① 锁件持有者真活着 ∨ ② 进程表里有**本仓这一把**门脚本正在跑，
#    且过了「形状 / 持续 ≥3s / 同路径」三层收窄 —— 见 §2 与 README「等锁条件」），有则在飞就等，
#    上限 30 分钟（可调），等满则**放弃门步（rc=75）而绝不叠跑** —— 抢锁只会把两边都弄脏。
# ③ **不刷屏**：每步输出全进文件；stdout 只在失败时打一行摘要，末行恒为机器可读的
#    `NIGHTLY_RESULT=OK|FAIL steps=…`（launchd 的 StandardOutPath 只收这几行）。
# ④ **红了要叫醒人**（O8 · 2026-11-05 补）：落完结果后，失败**必发一次**桌面通知
#    （terminal-notifier 优先 → osascript 兜底）；绿时一声不出（不打扰）。
#    两条渠道都不可用 / 都失败 ⇒ 写 `~/Library/Logs/zerg-nightly-gate-FAIL.txt`（醒目文件）
#    并在 stderr 出声 —— **任何一档都不许静默**。内容 = 红了几步 / 第一步名 / 日志目录 / 时间。
#
# ── 用法（本行是 `-h` 的起始标记：✗ 改成别的字样，`-h` 就切不出来）
#     bash scripts/nightly-gate.sh --dry-run      # 只打印计划（不建目录、不跑任何一步）
#     bash scripts/nightly-gate.sh                # 真跑：全量门 + core go test + agent go test
#     bash scripts/nightly-gate.sh -h             # 本帮助
#     bash scripts/nightly-gate.sh --notify-test  # 只验通知路径：发一次假「失败」通知（不跑门/不写 last-result）
#     bash scripts/nightly-gate.sh --self-test    # 通知自检：红⇒通知恰好 1 次 · 绿⇒0 次（成对负控）
#
#   环境变量（都有默认值，一般不用给）：
#     ZERG_NIGHTLY_STATE      日志根（默认 ~/.zerg/state/nightly）
#     ZERG_NIGHTLY_WAIT_MAX   等锁上限秒（默认 1800 = 30 分钟）
#     ZERG_NIGHTLY_POLL       等锁复查间隔秒（默认 30）
#     ZERG_NIGHTLY_STEP_TIMEOUT  单步超时秒（默认 1800 = 30 分钟；0 = 不限）。
#                              >0 时按「独立进程组 + TERM→KILL 宽限」硬杀（macOS 无 `timeout(1)`）：
#                              ★ 整棵子进程树一起回收；超时记 rc=142 + note=timeout(Ns)。
#                              ★ 全量门那一步（135 步）真仓上小时级 ⇒ 装 plist 时把本值调大
#                                （README §2 给了 14400 = 4 小时的例子），否则第一夜就红。
#     ZERG_GATE_LOCK_DIR      与门脚本同源（默认 $TMPDIR/zerg-gate-instance）
#     ZERG_NIGHTLY_GATE_MIN_AGE    进程表证据的最短存活秒（默认 3；D6 的 B 档，0 = 不设门槛）
#     ZERG_NIGHTLY_GATE_NOLOCK_AGE 锁件整个不在时的门槛秒（默认 10；D6 的 C 档，须 ≥ 上一条）
#     ZERG_NIGHTLY_NOTIFY_SINK **仅自检用**：通知消息追加到该文件而不真弹窗（--self-test 靠它取证）
#
# 退出码
# ------
#   0  全绿（三步 rc 全 0）
#   1  有失败步（含门步因等锁超时而放弃 = 75）
#   2  用法错 / 前置缺件（仓结构不对、缺 go、缺门脚本）
#   90 本脚本语法自检不过（`bash -n` 先于一切动作）
#
# 产物（全部在仓外，不往工作树写任何件）
# --------------------------------------
#   <STATE>/<YYYYMMDD>/<HHMMSS-pid>-01-gates.log  全量门（门脚本自己的 --outdir 在 <STATE>/<YYYYMMDD>/gates-<HHMMSS-pid>/）
#   <STATE>/<YYYYMMDD>/<HHMMSS-pid>-02-core-go-test.log
#   <STATE>/<YYYYMMDD>/<HHMMSS-pid>-03-agent-go-test.log
#   <STATE>/<YYYYMMDD>/<HHMMSS-pid>-run.log       本次运行的头部（HEAD/脏件数）+ 每步 rc 与耗时
#   <STATE>/<YYYYMMDD>/steps.tsv                 每步一行（追加，多趟同日不互相覆盖）
#   <STATE>/last-result.txt                      最近一次的 `NIGHTLY_RESULT=…` 末行（给看门狗读）
#   ~/Library/Logs/zerg-nightly-gate-FAIL.txt    通知渠道全不可用时的醒目落点（每红一次追加一行）
#   ★ 占位符是 `HHMMSS-pid`（不是 `HHMMSS`）：真名见下面 `RUN_ID="$(date +%H%M%S)-$$"` ——
#     不带 pid 的话同一秒起两趟（人手 + launchd）会撞 id，`steps.tsv` 结账就串趟。
#
# ── 用法结束 ──（本行是结束标记，与上面的起始标记成对）

set -uo pipefail   # ✗ 不用 -e：每步的退出码要如实记录，不许被 shell 提前吞掉

SELF="${BASH_SOURCE[0]}"

# ── 0. 语法自检（先于一切动作）────────────────────────────────────────────────
#   bash 是「读一行解析一行」执行：文件尾部若有多余的 `fi`/`done`，前面几行**已经跑过了**。
#   ⇒ 入口先 `bash -n` 整件；不过就一个动作都不做（rc=90，与「失败」区分开：这是件坏了，不是仓红了）。
if ! _syn_err="$(bash -n "${SELF}" 2>&1)"; then
  printf '✗ 语法自检不过（bash -n %s）⇒ 一个动作都没做\n' "${SELF}" >&2
  printf '%s\n' "${_syn_err}" >&2
  exit 90
fi

die_usage() { printf '✗ %s\n' "$*" >&2; printf '  用法见：bash scripts/nightly-gate.sh -h\n' >&2; exit 2; }

usage() { sed -n '/^# ── 用法（/,/^# ── 用法结束/p' "${SELF}" | sed 's/^# \{0,1\}//'; }

DRY_RUN=0
NOTIFY_TEST=0
SELF_TEST=0
SETTLE_PROBE=""   # 内部口（只给 --self-test 起子进程用）：走真的 settle/notify 代码，不复刻一份判据
while [ "$#" -gt 0 ]; do
  case "$1" in
    --dry-run) DRY_RUN=1; shift ;;
    --notify-test) NOTIFY_TEST=1; shift ;;
    --self-test) SELF_TEST=1; shift ;;
    --settle-probe-fail) SETTLE_PROBE=fail; shift ;;
    --settle-probe-ok) SETTLE_PROBE=ok; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die_usage "不认的参数：$1" ;;
  esac
done
# 三档都是「只做一件事就退」⇒ 不许叠：叠了会让人误以为「验完通知也把门跑过了」
_n_dispatch=$((DRY_RUN + NOTIFY_TEST + SELF_TEST))
[ -n "${SETTLE_PROBE}" ] && _n_dispatch=$((_n_dispatch + 1))
[ "${_n_dispatch}" -le 1 ] || die_usage "--dry-run / --notify-test / --self-test 一次只能给一个"

# ── 1. 前置（仓结构 / go / 门脚本）────────────────────────────────────────────
SCRIPT_DIR="$(cd "$(dirname "${SELF}")" && pwd)" || exit 2
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)" || exit 2

GATE_SH="${REPO_ROOT}/scripts/gates/precommit-gates.sh"
[ -f "${GATE_SH}" ] || die_usage "缺全量门脚本：${GATE_SH}"
# 等锁探针要比对「同一把脚本」的**规范**路径（`pwd -P`：/tmp 与 /private/tmp、符号链接归一）
GATE_SH_REAL="$(cd "$(dirname "${GATE_SH}")" && pwd -P)/$(basename "${GATE_SH}")"
[ -f "${REPO_ROOT}/core/go.mod" ] || die_usage "缺 core/go.mod（仓根推错了？${REPO_ROOT}）"
[ -f "${REPO_ROOT}/agent/go.mod" ] || die_usage "缺 agent/go.mod（仓根推错了？${REPO_ROOT}）"
command -v go >/dev/null 2>&1 || die_usage "PATH 里没有 go（launchd 下 PATH 很短 ⇒ plist 里给了 /usr/local/bin:/opt/homebrew/bin 吗？）"

STATE_ROOT="${ZERG_NIGHTLY_STATE:-${HOME}/.zerg/state/nightly}"
WAIT_MAX="${ZERG_NIGHTLY_WAIT_MAX:-1800}"
POLL="${ZERG_NIGHTLY_POLL:-30}"
STEP_TIMEOUT="${ZERG_NIGHTLY_STEP_TIMEOUT:-1800}"   # 默认 1800s：超时护栏默认**开着**（0 = 关，需显式给）
LOCK_FILE="${ZERG_GATE_LOCK_DIR:-${TMPDIR:-/tmp}/zerg-gate-instance}/gate-run.lock"
# 等锁探针的 B/C 档门槛（D6）：
#   GATE_MIN_AGE    进程表证据的**最短存活**秒数（锁件在时的门槛）
#   GATE_NOLOCK_AGE 锁件整个不在（门脚本 fail-open）时的门槛：更严，只放「自己已经跑起来」的
GATE_MIN_AGE="${ZERG_NIGHTLY_GATE_MIN_AGE:-3}"
GATE_NOLOCK_AGE="${ZERG_NIGHTLY_GATE_NOLOCK_AGE:-10}"
WAIT_ELAPSED=0        # 全局：wait_for_gate_idle 回传的真实等待秒数（D2 ⇒ steps.tsv 的 seconds 列）
GATE_BUSY_WHY=""      # 全局：gate_busy 回传的「为什么判在飞」（只用于打印，便于事后追误判）
TIMEOUT_HIT=0         # 全局：run_with_timeout 回传的「本次是超时」标志
RWT_RC=0              # 全局：run_with_timeout 回传的子命令退出码
KILL_LEFT=0           # 全局：run_with_timeout 回传的「超时收口没打干净」（组长仍活 ⇒ 不 wait）

case "${WAIT_MAX}" in ''|*[!0-9]*) die_usage "ZERG_NIGHTLY_WAIT_MAX 必须是非负整数（现 ${WAIT_MAX}）" ;; esac
case "${POLL}" in ''|*[!0-9]*) die_usage "ZERG_NIGHTLY_POLL 必须是非负整数（现 ${POLL}）" ;; esac
case "${STEP_TIMEOUT}" in ''|*[!0-9]*) die_usage "ZERG_NIGHTLY_STEP_TIMEOUT 必须是非负整数（现 ${STEP_TIMEOUT}）" ;; esac
case "${GATE_MIN_AGE}" in ''|*[!0-9]*) die_usage "ZERG_NIGHTLY_GATE_MIN_AGE 必须是非负整数（现 ${GATE_MIN_AGE}）" ;; esac
case "${GATE_NOLOCK_AGE}" in ''|*[!0-9]*) die_usage "ZERG_NIGHTLY_GATE_NOLOCK_AGE 必须是非负整数（现 ${GATE_NOLOCK_AGE}）" ;; esac
[ "${POLL}" -ge 1 ] || die_usage "ZERG_NIGHTLY_POLL 至少 1 秒（现 ${POLL}）"
# 无锁件的窄门必须 ≥ 有锁件的门槛（否则调小一个就把另一个架空）
[ "${GATE_NOLOCK_AGE}" -ge "${GATE_MIN_AGE}" ] || GATE_NOLOCK_AGE="${GATE_MIN_AGE}"

DAY_DIR="${STATE_ROOT}/$(date +%Y%m%d)"
RUN_ID="$(date +%H%M%S)-$$"   # 加 $$：同秒起两趟（人手 + launchd）不许撞 id，否则 steps.tsv 结账会串趟

# ── 1.5 失败通知 / 结账 / 自检（O8 · 2026-11-05）────────────────────────────
#   为什么在这里（而不是文件末尾）：`--self-test` 与 `--settle-probe-*` 要在**不跑门**的前提下
#   走同一条 settle ⇒ notify 路径 ⇒ 这些函数必须先于派发定义，且 `say` 也得先于它们（原来在 §2）。
#   判据口径：**只**在 nfail!=0 时调 notify_failure（成对负控在 nightly_self_test）。
NOTIFY_SINK="${ZERG_NIGHTLY_NOTIFY_SINK:-}"
NOTIFY_CHAN=""   # 最近一次实际用到的渠道（sink / terminal-notifier / osascript / file / none）

say() {  # say <行> —— 写进本次 run.log（真跑时）；dry-run 时只打屏
  if [ "${DRY_RUN}" -eq 1 ]; then printf '%s\n' "$*"; return 0; fi
  printf '%s\n' "$*" >>"${RUN_LOG}"
}

say_out() { printf '%s\n' "$*"; say "$*"; }   # 同时上屏（只在等锁的少数节点用）

# AppleScript 字符串里只两个字符要转义：反斜杠、双引号（日志路径常含中文，别动它们）
_notify_escape() { printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g'; }

# notify_failure <nfail> <total> <faillist> <logdir>
#   ⇒ 恒返回 0：**通知失败不许改门结论**（门红不红只看 steps.tsv），但失败原因一律留声。
notify_failure() {
  local nfail="$1" total="$2" list="$3" logdir="$4"
  local first ts title msg f esc_m esc_t
  first="${list%%,*}"                       # 第一步 = 失败清单第一项（已带 rc=）
  ts="$(date '+%F %T %Z')"
  title="夜间档红了：${nfail}/${total} 步失败 · ${first}"
  msg="第一步 ${first} · 日志 ${logdir} · ${ts}"
  NOTIFY_CHAN=""

  # ① 自检 seam：给了 sink 就只记一行（tab 分隔，便于断言），不弹窗、不写 ~/Library/Logs
  if [ -n "${NOTIFY_SINK}" ]; then
    if printf '%s\t%s\t%s\n' "${ts}" "${title}" "${msg}" >>"${NOTIFY_SINK}"; then NOTIFY_CHAN="sink"; fi
  fi

  # ② terminal-notifier（装了就用：通知可点回终端）
  if [ -z "${NOTIFY_CHAN}" ] && command -v terminal-notifier >/dev/null 2>&1; then
    if terminal-notifier -title "${title}" -message "${msg}" -group zerg-nightly -sound Basso >/dev/null 2>&1; then
      NOTIFY_CHAN="terminal-notifier"
    fi
  fi

  # ③ osascript（macOS 自带，兜底）
  if [ -z "${NOTIFY_CHAN}" ] && command -v osascript >/dev/null 2>&1; then
    esc_m="$(_notify_escape "${msg}")"
    esc_t="$(_notify_escape "${title}")"
    if osascript -e "display notification \"${esc_m}\" with title \"${esc_t}\" sound name \"Basso\"" >/dev/null 2>&1; then
      NOTIFY_CHAN="osascript"
    fi
  fi

  # ④ 渠道全不可用 ⇒ 醒目文件 + stderr（**不许静默**：这正是 O8 要治的病）
  if [ -z "${NOTIFY_CHAN}" ]; then
    NOTIFY_CHAN="file"
    f="${HOME}/Library/Logs/zerg-nightly-gate-FAIL.txt"
    if ! { mkdir -p "$(dirname "${f}")" && printf '%s\t%s\t%s\n' "${ts}" "${title}" "${msg}" >>"${f}"; }; then
      NOTIFY_CHAN="none"
      printf '✗ 通知全渠道失败：连 %s 都写不进 ⇒ 请人工看 %s/steps.tsv\n' "${f}" "${logdir}" >&2
    fi
  fi

  printf '🔔 夜间档失败通知（%s）：%s —— %s\n' "${NOTIFY_CHAN}" "${title}" "${msg}" >&2
  if [ -n "${RUN_LOG:-}" ]; then say "NOTIFY=${NOTIFY_CHAN} ${title} —— ${msg}"; fi
  return 0
}

# settle <nfail> <total> <faillist> <slowest> [logdir] ⇒ 0 全绿 / 1 有失败
#   结账的唯一落点（真跑与自检子进程共用 ⇒ 测的就是线上那条路径）
settle() {
  local nfail="$1" total="$2" faillist="$3" slowest="$4" logdir="${5:-${DAY_DIR}}"
  if [ "${nfail}" -eq 0 ]; then
    LAST="NIGHTLY_RESULT=OK steps=0/${total}"
    printf '%s\n' "${LAST}"                                  # 绿：只有这一行，不刷屏
  else
    printf 'NIGHTLY_SUMMARY=FAIL failed=%s slowest=%s logdir=%s\n' "${faillist}" "${slowest}" "${logdir}"
    LAST="NIGHTLY_RESULT=FAIL steps=${nfail}/${total} failed=${faillist}"
    printf '%s\n' "${LAST}"
  fi
  # ★ 这行是看门狗的**唯一输入**：写不进去就没人知道本趟结论（看门狗会读上一趟的 OK）。
  #   以前 `2>/dev/null || true` 把它吞成静默 ⇒ 现在明说；退码口径不变。
  if ! printf '%s\n' "${LAST}" >"${STATE_ROOT}/last-result.txt"; then
    printf '⚠ 写不进 last-result.txt（%s）⇒ 看门狗读到的仍是上一趟的结论，请人工看 steps.tsv\n' "${STATE_ROOT}" >&2
  fi
  say "${LAST}"
  # ★ 顺序有意：**先落结果、再通知**（人点开通知时日志已在盘）；绿时一次都不调（不打扰）。
  if [ "${nfail}" -ne 0 ]; then
    notify_failure "${nfail}" "${total}" "${faillist}" "${logdir}"
  fi
  [ "${nfail}" -eq 0 ]
}

# nightly_self_test —— 成对负控：红 ⇒ 通知恰好 1 次且字段齐；绿 ⇒ 0 次且 stderr 不响
nightly_self_test() {
  local tmp self_abs rc_a rc_b n_a n_b ok=0 bad=0 d
  self_abs="$(cd "$(dirname "${SELF}")" && pwd)/$(basename "${SELF}")" || return 2
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/nightly-selftest.XXXXXX")" || { printf '✗ mktemp 失败 ⇒ 自检跑不了\n' >&2; return 2; }
  okf() { ok=$((ok + 1)); printf '  ✓ %s\n' "$1"; }
  baf() { bad=$((bad + 1)); printf '  ✗ %s —— %s\n' "$1" "$2"; }
  eqf() { if [ "$2" = "$3" ]; then okf "$1"; else baf "$1" "期望[$3] 实得[$2]"; fi; }
  hasf() { if grep -qF -- "$3" "$2"; then okf "$1"; else baf "$1" "文件 $2 里缺 [$3]"; fi; }
  d="$(date +%Y%m%d)"

  # 甲 = 红档（走真 settle ⇒ notify；不跑门、不碰真 STATE）
  ZERG_NIGHTLY_STATE="${tmp}/state-fail" ZERG_NIGHTLY_NOTIFY_SINK="${tmp}/sink-fail" \
    bash "${self_abs}" --settle-probe-fail >"${tmp}/fail.out" 2>"${tmp}/fail.err"
  rc_a=$?
  # 乙 = 绿档（负控）
  ZERG_NIGHTLY_STATE="${tmp}/state-ok" ZERG_NIGHTLY_NOTIFY_SINK="${tmp}/sink-ok" \
    bash "${self_abs}" --settle-probe-ok >"${tmp}/ok.out" 2>"${tmp}/ok.err"
  rc_b=$?

  eqf "红档 settle 退 1" "${rc_a}" 1
  eqf "绿档 settle 退 0" "${rc_b}" 0
  if [ -f "${tmp}/sink-fail" ]; then n_a="$(wc -l <"${tmp}/sink-fail" | tr -d ' ')"; else n_a=0; fi
  if [ -f "${tmp}/sink-ok" ]; then n_b="$(wc -l <"${tmp}/sink-ok" | tr -d ' ')"; else n_b=0; fi
  eqf "红：通知函数恰好被调 1 次" "${n_a}" 1
  eqf "绿：通知函数 0 次（成对负控）" "${n_b}" 0
  hasf "红：含红了几步 2/3" "${tmp}/sink-fail" "2/3"
  hasf "红：含第一步 gates(rc=1)" "${tmp}/sink-fail" "第一步 gates(rc=1)"
  hasf "红：含日志目录" "${tmp}/sink-fail" "${tmp}/state-fail/${d}"
  hasf "红：含时间（YYYY-MM-DD）" "${tmp}/sink-fail" "$(date +%F)"
  hasf "红：last-result 已落 FAIL" "${tmp}/state-fail/last-result.txt" "NIGHTLY_RESULT=FAIL steps=2/3"
  hasf "绿：last-result 已落 OK" "${tmp}/state-ok/last-result.txt" "NIGHTLY_RESULT=OK steps=0/3"
  if grep -qF "🔔" "${tmp}/fail.err"; then okf "红：stderr 出声"; else baf "红：stderr 出声" "fail.err 里没有 🔔"; fi
  if grep -qF "🔔" "${tmp}/ok.err"; then baf "绿：stderr 不响（负控）" "ok.err 里出现 🔔"; else okf "绿：stderr 不响（负控）"; fi

  if [ "${bad}" -eq 0 ]; then
    printf 'SELFTEST=PASS 通过 %s 条 · 失败 0 条\n' "${ok}"
    rm -rf "${tmp}"
    return 0
  fi
  printf 'SELFTEST=FAIL 通过 %s 条 · 失败 %s 条\n' "${ok}" "${bad}"
  printf '  取证留在：%s\n' "${tmp}" >&2
  return 1
}

# ── 1.6 三档派发（都不建 steps.tsv、都不写 last-result 到真 STATE）──────────────
if [ "${SETTLE_PROBE}" != "" ]; then
  # 内部档：只给 --self-test 起子进程用 ⇒ 必须显式给 STATE（否则会写脏真 last-result.txt 骗看门狗）
  [ -n "${ZERG_NIGHTLY_STATE:-}" ] || die_usage "--settle-probe-* 只给自检用：必须显式给 ZERG_NIGHTLY_STATE"
  mkdir -p "${DAY_DIR}" || { printf '✗ 自检建不了日志目录 %s\n' "${DAY_DIR}" >&2; exit 2; }
  RUN_LOG="${DAY_DIR}/probe-run.log"
  case "${SETTLE_PROBE}" in
    fail) settle 2 3 "gates(rc=1),core-go-test(rc=1)" "gates:120s"; exit $? ;;
    ok)   settle 0 3 "" "core-go-test:41s"; exit $? ;;
  esac
fi

if [ "${SELF_TEST}" -eq 1 ]; then
  nightly_self_test
  exit $?
fi

if [ "${NOTIFY_TEST}" -eq 1 ]; then
  # 验径档：不跑门、不写 last-result；只为验收「通知真能弹出来」
  notify_failure 2 3 "gates(rc=1),core-go-test(rc=1)" "${DAY_DIR}"
  printf 'NOTIFY_TEST=OK channel=%s nfail=2/3 first=gates(rc=1) logdir=%s\n' "${NOTIFY_CHAN}" "${DAY_DIR}"
  exit 0
fi

# 步骤表（并行数组 · bash 3.2 兼容：不用关联数组 / mapfile）
STEPS_NAME=(gates core-go-test agent-go-test)
STEPS_WD=("${REPO_ROOT}" "${REPO_ROOT}/core" "${REPO_ROOT}/agent")
STEPS_CMD=("bash scripts/gates/precommit-gates.sh --outdir '${DAY_DIR}/gates-${RUN_ID}'"
           "go test ./... -count=1"
           "go test ./... -count=1")
STEPS_TAG=(01-gates 02-core-go-test 03-agent-go-test)
STEP_N=${#STEPS_NAME[@]}

# ── 2. 抢锁前的探测 ──────────────────────────────────────────────────────────
#   own_tree：本趟自家 pid + 逐级 ppid（最多 64 级）⇒ 判据要能剔掉「自己人」：
#   本脚本的祖链里可能就挂着一个 `precommit-gates.sh`（人手动串跑）或 `zerg gate run`，
#   那不是「别人在飞」，是自己在上游 ⇒ 排除，否则会等自己等到超时。
nightly_own_tree() {
  local p="$$" n=0 out="" rc cur
  while [ -n "${p}" ] && [ "${p}" != "0" ] && [ "${n}" -lt 64 ]; do
    out="${out} ${p}"
    cur="${p}"
    rc=0
    p="$(ps_read "${cur}" ppid=)" || rc=$?
    if [ "${rc}" -ne 0 ]; then
      # rc=1 = 父进程已退出（正常到顶）；rc≥2 = ps 有话说 ⇒ 说一句，别让祖链**静默**截断。
      # 截断的后果是「自己人」没被剔掉 ⇒ 多判一次「在飞」⇒ 白等到 75。方向是保守的（只会多等、
      # 不会叠跑）⇒ 不需要 fail-closed，但原因不许丢。
      [ "${rc}" -eq 1 ] || printf '⚠ nightly_own_tree：ps 读 ppid 失败（pid %s · rc=%s）⇒ 祖链截断（只会多等，不会叠跑）\n' "${cur}" "${rc}" >&2
      p=""
    fi
    n=$((n + 1))
  done
  printf '%s' "${out}"
}

now_s() { date +%s; }

# ps_age_s <pid> ⇒ 该进程已存活秒数（读不到 ⇒ rc=1）
#   macOS 的 `ps` **没有** `-o etimes=`（那是 Linux）⇒ 只能解析 etime：`MM:SS` / `HH:MM:SS` /
#   `DD-HH:MM:SS`。精度 ±1s，B 档（≥3s / ≥10s）够用。
ps_age_s() {
  local e rc=0
  e="$(ps_read "$1" etime=)" || rc=$?
  [ -n "${e}" ] || return 1          # 空 ⇒ 「读不到」（rc=1 无此 pid / ps 没输出）
  # rc≥2 = ps 自己有问题（不是「pid 不在」）⇒ 声音要有：调用方两个 case 都按「读不到」分档，
  # 而「读不到」在 lock_holder_alive 里是**当活人**（保守）、在 gate_proc_evidence 里是丢弃候选。
  [ "${rc}" -eq 0 ] || printf '⚠ ps_age_s：ps rc=%s（pid %s）⇒ 存活秒数按「读不到」处理\n' "${rc}" "$1" >&2
  printf '%s' "${e}" | awk -F'[-:]' '{
    if (NF==4)      print $1*86400 + $2*3600 + $3*60 + $4;
    else if (NF==3) print $1*3600 + $2*60 + $3;
    else if (NF==2) print $1*60 + $2;
    else            print 0;
  }'
}

# ps_cwd_of <pid> ⇒ 该进程的当前目录（`ps` 拿不到 cwd；macOS 只能问 lsof。只在**候选进程**上调用，
#   候选通常 0~1 个 ⇒ 不是热路径）
#   ★ 去掉 `2>/dev/null`（门89 补）：lsof 对「pid 不在」本来就是空输出 + rc=1、**不印 stderr**（实测）；
#     它真有话说时（权限 / 内核拒答）那行正是「为什么解析不出路径」的唯一线索，先前被吞干净 ——
#     而这条线索决定走不走下面的「相对形态」退化分支（退化分支会**多判在飞**，所以更要看得见）。
ps_cwd_of() { lsof -a -p "$1" -d cwd -Fn | awk '/^n/{print substr($0,2); exit}'; }

# path_real <path> [基目录] ⇒ 规范绝对路径（`pwd -P` 归一：/tmp 与 /private/tmp、符号链接都对得上）
path_real() {
  local p="$1" base="${2:-}" d b
  case "${p}" in /*) ;; *) [ -n "${base}" ] || return 1; p="${base}/${p}" ;; esac
  b="$(basename "${p}")"
  # ★ 这行本就 fail-closed（`|| return 1`）⇒ 原先的 `2>/dev/null` 只吞掉「cd 为什么失败」，判定一字未变；
  #   去掉后失败原因（哪一级目录不在）直接可见。
  d="$(cd "$(dirname "${p}")" && pwd -P)" || return 1
  printf '%s/%s' "${d}" "${b}"
}

# ── 0.5 读原语（2026-10-27 · 门89 补：读不到不许静默折成默认值）─────────────────────────
#   本件原先把 stderr 一律 `2>/dev/null`、失败一律 `|| true`（22 处，门89 全数点名）。逐处重写时
#   需要两个「不吞错」的原语，免得每处各写一遍 case —— **判据口径一律不动**，变的只有
#   「读不到时怎么办」：读不到就回一个非默认值（空串 / 非数字），由调用方的 case 显式分档。
#
# ps_read <pid> <fmt> ⇒ 打印去空白的 ps 字段；rc 逐字透传 ps（0 = 有值 · 1 = 该 pid 不在 · ≥2 = ps 有话说）
#   ★ 为什么可以整件去掉 `2>/dev/null`（实测，macOS 26.5 / bash 3.2.57）：
#     「pid 已消失」这条常态路**不写 stderr**、只退 1 —— `ps -o state= -p <刚退出的 pid>` ⇒ stdout 空 + rc=1
#     + stderr 空；只有「id 大到越界」那类才印 `ps: process id too large: N`。
#     ⇒ 去掉重定向不会把正常路径刷屏，反而把那类真错误露出来。
ps_read() {
  local out
  out="$(ps -o "$2" -p "$1")" || return $?
  printf '%s' "${out}" | tr -d ' \n'
}

# lock_field <锁件> <键> ⇒ 打印该键的值（去值前空白）；rc=1 = 件读不了 / 没有这一行
#   ★ 替掉 `awk '/^pid:/{print $2; exit}' … 2>/dev/null || true`（一行同时踩 F01+F02+F12）：
#     bash 内建 read 逐行扫 ⇒ 不起子进程、不抹 rc、不吞 stderr；读不了就**如实 return 1**
#     （调用方的 `case "${pid}" in ''|*[!0-9]*) return 1` 照旧把它当「没有持有者」，口径不变）。
#   ★ 取值口径与 awk 的 `$2` 对齐（`pid: 4242` ⇒ `4242`），并额外包容无空格形态 `pid:4242`：
#     旧写法对它取到空串 ⇒ 锁件被判「没有持有者」；现在按持有者读出来 ⇒ 更保守（宁可等，不许叠跑）。
lock_field() {
  local k="$2" line v
  [ -r "$1" ] || return 1
  while IFS= read -r line || [ -n "${line}" ]; do
    case "${line}" in
      "${k}:"*)
        v="${line#"${k}":}"
        v="${v#"${v%%[! ]*}"}"
        [ -n "${v}" ] || return 1
        printf '%s' "${v}"
        return 0
        ;;
    esac
  done <"$1"
  return 1
}

# ── 0.6 判据在位自检（2026-10-27 · 门89 的盲区补丁）──────────────────────────────────
#   门89 是**词法**门：它只问「这行有没有 `2>/dev/null` / `|| true` 的形状」，**看不到「真判被整条删掉」**
#   —— 删掉判据反而让文件更"干净"，门照样绿。本件对这条盲区的回答是：上面三个读原语各带一条**真断言**，
#   入口先跑一遍；谁把实现删了 / 改坏了，当场 rc=90（与语法自检同档：这是件坏了，不是仓红了）。
#   ★ 为什么值得这几行：本件有四处假绿防线全靠它们 —— ① 锁件读不出 ⇒ 不许当「有人持锁」也不许当
#     「没人持锁」② 活性用 ps 直问（`kill -0` 会把 EPERM 误判成已死）③ 存活秒数读不出 ⇒ 不许算成 0s。
_selftest_readers() {
  local d rc=0 v
  d="$(mktemp -d "${TMPDIR:-/tmp}/nightly-self.XXXXXX")" || { printf '✗ 判据自检：mktemp 失败 ⇒ 件坏了（rc=90）\n' >&2; return 90; }
  # ① ps_read 读得到自己的 pgid
  v="$(ps_read $$ pgid=)"
  [ -n "${v}" ] || { printf '✗ 判据自检①：ps_read 读不出自己的 pgid ⇒ 等锁探针整条失效\n' >&2; rc=90; }
  # ② lock_field 三种形态：`pid: 4242` / 无空格 `pid:4242` / 无该键 rc=1
  printf 'pid: 4242\n' >"${d}/a.lock"
  [ "$(lock_field "${d}/a.lock" pid)" = "4242" ] || { printf '✗ 判据自检②：lock_field 读不出 `pid: 4242`\n' >&2; rc=90; }
  printf 'pid:4242\n' >"${d}/b.lock"
  [ "$(lock_field "${d}/b.lock" pid)" = "4242" ] || { printf '✗ 判据自检②：lock_field 读不出无空格形态 `pid:4242`\n' >&2; rc=90; }
  if lock_field "${d}/a.lock" nokey >/dev/null; then
    printf '✗ 判据自检②：lock_field 对不存在的键给了 rc=0（空值会被当"读到了"）\n' >&2; rc=90
  fi
  # ③ ps_age_s 给自己必须是**纯数字**（非数字 ⇒ C 档门槛比较会失真）
  v="$(ps_age_s $$)"
  case "${v}" in
    ''|*[!0-9]*) printf '✗ 判据自检③：ps_age_s 给自己算不出秒数（得到 [%s]）\n' "${v}" >&2; rc=90 ;;
  esac
  case "${d}" in *nightly-self.*) rm -rf "${d}" ;; esac
  return "${rc}"
}
if ! _selftest_readers; then
  printf '✗ 判据自检不过 ⇒ 一个动作都没做（rc=90）\n' >&2
  exit 90
fi

# ── D6（2026-10-27）等锁探针：从「子串命中」收窄到「形状 + 持续性 + 双证」──────────────────
#   修前的实质判据：`ps -Ao command=` 里**任何**位置出现 `precommit-gates.sh` 或 `zerg gate run`
#   就算门在飞 ⇒ 编辑器开着该件、`rg`/`grep` 扫日志、`tail -f`、甚至别人 shell 里的
#   `pkill -f precommit-gates` 全都中招（实测白等 30s / 31s / 120s 三次，真读数）。
#   现在三层，逐层都有独立作用（README「等锁条件」一节是给人看的口径）：
#     A·形状   argv[0] 基名 ∈ {bash,sh,dash,zsh,ksh,mksh} ∧ argv[1] 的**基名恰好**是
#              `precommit-gates.sh`（✗ 不是「任意 argv 含子串」）∧ 不在本趟自家祖链里；
#              且排除门脚本自己声明「不入闸」的干跑档（`--list` / `--emit-cmd` / `-h` / `--help` /
#              没有 `--only-step` 的 `--self-test`）—— 那几档 `gate_instance_acquire` 直接放行、
#              **不取锁**，等它毫无意义，只会把「人正在看清单」变成白等。
#     B·持续性 该进程 etime ≥ GATE_MIN_AGE（默认 3s）⇒ 滤掉「刚起就死」的一拍扫描
#              （实测 `--list` 0.034s、`--step <错名>` 立刻 rc=2，都活不过 3s）。
#     C·双证   ① 路径必须解析到**本仓这一把** GATE_SH（argv[1] 是相对路径时用 lsof 取它的 cwd 展开，
#              再 `pwd -P` 归一）；② 锁件语境：锁件在 ⇒ 3s 即认；锁件整个不在（门脚本 fail-open，
#              例如锁目录不可写）⇒ 要求该进程自证跑满 GATE_NOLOCK_AGE（默认 10s）。
#   ★ 为什么不把「进程表」这条整个删掉：锁目录不可写时门脚本 **fail-open**，锁文件根本不会生成，
#     那一瞬间只有进程表挡得住叠跑（验收报告给过反证）。C② 的 10s 是给这条路的窄门。
#   ★ 为什么「锁件存在」不能当判据：锁件**按设计常驻不删**（Go 侧 `gate_lock_read.go` 同口径
#     「件在 ≠ 有人持锁」）⇒ 只看 `-f` 会让每台跑过门的机器永远判「在飞」。只有锁里 `pid:` 那一行
#     **活着且不自相矛盾**才算真在飞（见 lock_holder_alive）。
#   ★ `zerg gate run` 这条子串判据**删掉**：Go 侧 `family_gate_run_step.go:193` 就是
#     `exec.Command("bash", script, …)`，真正持锁的是那个 bash（perl `exec` 换身不换 pid），
#     A 层已认得到；留着它只会把「谁在 grep 'zerg gate run'」再请回误判面。
#   ★ 写法注：本组函数**不许**把 `ps … | while … case …` 整段塞进 `$( )` ——
#     bash 的 `$( )` 解析器不认 `case` 的 `*)` 分支，会把 `)` 当成本身收尾
#     （实测：`command substitution: syntax error near unexpected token`，bash 3.2 现读）。
#     ⇒ 先用 `$( )` 只取整张进程表，再用 here-string 的 `while read`（**不套管道**：套了就是子壳，
#     `return` 退不出去）；管道只出现在「只打印、不返回」的扫描函数里。
lock_holder_alive() {
  local pid age mt age_ref st
  [ -r "${LOCK_FILE}" ] || return 1      # `-r` 比 `-f` 多一档：件在但读不了 ⇒ 直接按「没持有者」（口径不变）
  pid="$(lock_field "${LOCK_FILE}" pid)" || pid=""   # 读不到 ⇒ 空 ⇒ 下一行照旧 return 1
  case "${pid}" in ''|*[!0-9]*) return 1 ;; esac
  # ★ pid ≤ 1 必须挡：`kill -0 0` 打的是**自己这个进程组**，恒成功；`kill -0 1` 是 launchd。
  #   旧写法只做 `kill -0 "${pid}"` ⇒ 锁件里写着 `pid: 0`（写坏的/占位的）会被判成「有人在飞」。
  [ "${pid}" -ge 2 ] || return 1
  # ★ 活性判定改用 ps 直问（原 `kill -0 "${pid}" 2>/dev/null || return 1` 两件事说不清）：
  #   ① EPERM（进程活着但不归我）被「2>/dev/null + || return 1」读成**已死** ⇒ 活着的锁持有者被判空闲；
  #   ② 失败原因一律丢弃。`ps -o pid=` 对消失的 pid 不印 stderr、只退 1，而 EPERM 的进程在 ps 里照样
  #   看得见 ⇒ 两个毛病一起修掉，且**判定方向不变**（读不到仍是「不是持有者」）。
  [ -n "$(ps_read "${pid}" pid=)" ] || return 1
  st="$(ps_read "${pid}" state=)"
  case "${st}" in ''|Z*) return 1 ;; esac          # 僵尸留下的 pid 不算活
  # pid 复用护栏：锁件的 mtime = 持锁者落笔时刻。若这个 pid 明显比锁件还老，
  #   那它不可能是写锁的那个进程（锁是上一趟残留）⇒ 不算。✗ 缺这条 ⇒ 一次 pid 复用
  #   就能让夜跑白等到 WAIT_MAX。读不到年龄/mtime ⇒ 退回只看活性（不倒向「当它没跑」）。
  age="$(ps_age_s "${pid}")" || return 0
  case "${age}" in ''|*[!0-9]*) return 0 ;; esac
  # 读不到 mtime ⇒ 空 ⇒ 下面照旧「退回只看活性」（不倒向「当它没跑」）；stat 的报错现在看得见。
  mt="$(stat -f %m "${LOCK_FILE}")" || mt=""
  case "${mt}" in ''|*[!0-9]*) return 0 ;; esac
  age_ref=$(( $(now_s) - mt ))
  [ "${age}" -le $(( age_ref + 5 )) ] || return 1
  return 0
}

# gate_proc_evidence —— 按 A/B/C 过筛后的候选，逐行 `<pid>\t<age>\t<path>\t<why>`；无候选 ⇒ 空输出
#   ★ 只打印、不判定（判定在 gate_busy）⇒ 允许套管道子壳。
gate_proc_evidence() {
  local own line pid cmd base rest a1 st age path cwd need ev table rc=0
  own=" $(nightly_own_tree) "
  # ★ 进程表读不到 ⇒ 空表 ⇒ 「没有候选」⇒ 判「空闲」⇒ 与在飞的门**叠跑**。这条以前被 `2>/dev/null`
  #   吞成「空闲」（FAIL-OPEN）；现在读不到就明说 + rc=3，gate_busy 按「在飞」处理（等满 ⇒ 75 红）。
  # ★ 同时把「管道 + { }」换成 here-string 的 while read（本件 §D6 写法注的原生形态）：
  #   管道会开子壳，子壳里的 return 退不出函数；here-string 在当前壳里跑，rc 才回得来。
  table="$(ps -Ao pid=,command=)" || rc=$?
  if [ "${rc}" -ne 0 ]; then
    printf '⚠ 读不到进程表（ps rc=%s）⇒ 本趟按「门在飞」处理（不许叠跑）\n' "${rc}" >&2
    return 3
  fi
  while read -r pid cmd; do
    [ -n "${pid}" ] || continue
    case "${pid}" in *[!0-9]*) continue ;; esac
    case "${own}" in *" ${pid} "*) continue ;; esac                 # 自家祖链
    base="${cmd%% *}"; base="${base##*/}"                           # A：argv[0]
    case "${base}" in bash|sh|dash|zsh|ksh|mksh) ;; *) continue ;; esac
    rest="${cmd#* }"
    [ "${rest}" != "${cmd}" ] || continue                           # 只有一个词 ⇒ 没有 argv[1]
    a1="${rest%% *}"
    [ "${a1##*/}" = "precommit-gates.sh" ] || continue               # A：argv[1] 基名恰好
    case " ${rest} " in                                              # A：干跑档（门脚本不取锁）
      *" --list "*|*" --emit-cmd "*|*" --help "*|*" -h "*) continue ;;
      *" --self-test "*)
        case " ${rest} " in *" --only-step "*) ;; *) continue ;; esac ;;
    esac
    st="$(ps_read "${pid}" state=)"
    case "${st}" in ''|Z*) continue ;; esac                          # 僵尸不算在跑
    age="$(ps_age_s "${pid}")" || continue
    case "${age}" in ''|*[!0-9]*) continue ;; esac
    # C①：解析到本仓这一把（lsof 拿不到 cwd / 目录已删 ⇒ 退一步只认「仓内相对形态」，别把真门漏掉）
    case "${a1}" in
      /*) path="$(path_real "${a1}")" || path="" ;;
      *)  cwd="$(ps_cwd_of "${pid}")"
          if [ -n "${cwd}" ]; then path="$(path_real "${a1}" "${cwd}")" || path=""; else path=""; fi ;;
    esac
    if [ -n "${path}" ]; then
      [ "${path}" = "${GATE_SH_REAL}" ] || continue
    else
      case "${a1}" in scripts/gates/precommit-gates.sh|*/scripts/gates/precommit-gates.sh) ;; *) continue ;; esac
    fi
    # C②：锁件语境决定 B 的门槛（锁件在 ⇒ 3s；整个不在 ⇒ fail-open 窄门 10s）
    if [ -f "${LOCK_FILE}" ]; then need="${GATE_MIN_AGE}"; ev="锁件在·≥${GATE_MIN_AGE}s"
    else need="${GATE_NOLOCK_AGE}"; ev="无锁件·自证≥${GATE_NOLOCK_AGE}s"; fi
    [ "${age}" -ge "${need}" ] || continue
    # ★ 空字段占位：`read` 用 tab 当 IFS 时**连续 tab 会被并成一个**（tab 属空白），
    #   空 path 会让后面的字段整体左移、`ev` 读成空 ⇒ 这里补一个 `-`，别让字段串位。
    [ -n "${path}" ] || path="(相对形态·无 lsof)"
    printf '%s\t%s\t%s\t%s\n' "${pid}" "${age}" "${path}" "${ev}"
  done <<<"${table}"
}

# gate_busy ⇒ 0 = 有门在飞（原因写全局 GATE_BUSY_WHY）· 1 = 空闲
gate_busy() {
  local pid age path ev ev_lines ev_rc
  GATE_BUSY_WHY=""
  if lock_holder_alive; then
    # 纯说明面（判决上一行已经给了）⇒ 读不到就印 `?`，不再为一个日志字段决定等不等。
    GATE_BUSY_WHY="锁件持有者存活（pid $(lock_field "${LOCK_FILE}" pid || printf '?')）"
    return 0
  fi
  ev_lines="$(gate_proc_evidence)"; ev_rc=$?
  if [ "${ev_rc}" -ne 0 ]; then
    # ★ 判不了 ≠ 空闲：读不到进程表 ⇒ 按「在飞」等（等满 ⇒ 75 红），绝不与在飞的门叠跑。
    GATE_BUSY_WHY="进程表读不到（gate_proc_evidence rc=${ev_rc}）⇒ 按「在飞」处理"
    return 0
  fi
  while IFS="$(printf '\t')" read -r pid age path ev; do
    [ -n "${pid}" ] || continue
    GATE_BUSY_WHY="同路径门进程 pid=${pid} 已跑 ${age}s（${ev}）"
    return 0
  done <<<"${ev_lines}"
  return 1
}

# say / say_out 已上移到 §1.5（settle 要在自检档里先能调它们；口径一字未改）

wait_for_gate_idle() {  # ⇒ 0 = 空闲（可以跑）· 75 = 等满上限仍在飞
  #   ★ 真实等待秒数写进全局 WAIT_ELAPSED（不是 0、也不是上限）：`steps.tsv` 的 seconds 列
  #     是 `slowest=` 排序的唯一来源，写 0 会让「等锁等了半小时」这一步在慢步榜上消失（D2）。
  local t0 now elapsed last_beat=0
  WAIT_ELAPSED=0
  gate_busy || return 0
  t0="$(now_s)"
  # ★ 把「为什么判在飞」印出来（D6）：误判事后能追，而不用再猜是锁还是进程表。
  say_out "⏳ 检测到既有门在飞（${GATE_BUSY_WHY}）⇒ 等待，上限 ${WAIT_MAX}s（$((WAIT_MAX / 60)) 分钟）、每 ${POLL}s 复查"
  while gate_busy; do
    now="$(now_s)"; elapsed=$((now - t0))
    if [ "${elapsed}" -ge "${WAIT_MAX}" ]; then
      WAIT_ELAPSED="${elapsed}"
      say_out "✗ 等锁超时：已等 ${elapsed}s ≥ ${WAIT_MAX}s，门仍在飞（${GATE_BUSY_WHY}）⇒ 本轮**放弃门步**（rc=75，不与提交抢锁）"
      return 75
    fi
    sleep "${POLL}"
    now="$(now_s)"; elapsed=$((now - t0))
    say "   … 仍在等锁（已等 ${elapsed}s / ${WAIT_MAX}s · ${GATE_BUSY_WHY}）"
    # 屏上每 5 分钟报一次（30s 一轮全打 = 60 行，就是刷屏）
    if [ $((elapsed - last_beat)) -ge 300 ]; then
      printf '   … 仍在等锁（已等 %ss / %ss · %s）\n' "${elapsed}" "${WAIT_MAX}" "${GATE_BUSY_WHY}"
      last_beat="${elapsed}"
    fi
  done
  WAIT_ELAPSED=$(( $(now_s) - t0 ))
  say_out "✓ 门已空闲（等了 ${WAIT_ELAPSED}s）⇒ 开跑"
  return 0
}

# ── 3. dry-run：只打印计划 ───────────────────────────────────────────────────
if [ "${DRY_RUN}" -eq 1 ]; then
  printf '== nightly-gate 计划（--dry-run · 不建目录、不跑任何一步）==\n'
  printf '  仓根        : %s\n' "${REPO_ROOT}"
  printf '  日志目录    : %s   （跑时才 mkdir -p）\n' "${DAY_DIR}"
  printf '  本次 run_id : %s（真跑时取当前 HHMMSS）\n' "${RUN_ID}"
  printf '  单实例闸锁  : %s\n' "${LOCK_FILE}"
  printf '  等锁策略    : 上限 %ss · 复查 %ss ⇒ 等满则门步记 rc=75 并继续跑 go test\n' "${WAIT_MAX}" "${POLL}"
  printf '  等锁判据    : A 形状(argv[0]=shell ∧ argv[1] 基名恰为 precommit-gates.sh ∧ 非自家祖链 ∧ 非干跑档)\n'
  printf '              + B 持续 ≥%ss + C 同路径(%s) 且锁件在；锁件不在(fail-open) 需自证 ≥%ss\n' "${GATE_MIN_AGE}" "${GATE_SH_REAL##*/}" "${GATE_NOLOCK_AGE}"
  printf '  单步超时    : %s\n' "$( [ "${STEP_TIMEOUT}" -eq 0 ] && echo '不限（0）' || printf '%ss（进程组 TERM→KILL 硬杀 ⇒ 超时记 rc=142 + note=timeout(%ss)）' "${STEP_TIMEOUT}" "${STEP_TIMEOUT}" )"
  if gate_busy; then
    printf '  当前门状态  : **在飞**（%s）⇒ 真跑时会先等锁\n' "${GATE_BUSY_WHY}"
  else
    printf '  当前门状态  : 空闲 ⇒ 真跑时直接开跑\n'
  fi
  printf '  步骤（%d 步 · 失败不中断，三步都跑完再给结论）:\n' "${STEP_N}"
  i=0
  while [ "${i}" -lt "${STEP_N}" ]; do
    printf '    %d) %-15s cwd=%s\n' "$((i + 1))" "${STEPS_NAME[$i]}" "${STEPS_WD[$i]}"
    printf '       cmd: %s\n' "${STEPS_CMD[$i]}"
    printf '       log: %s/%s-%s.log\n' "${DAY_DIR}" "${RUN_ID}" "${STEPS_TAG[$i]}"
    i=$((i + 1))
  done
  printf '  末行        : NIGHTLY_RESULT=OK steps=0/%d  |  NIGHTLY_RESULT=FAIL steps=<错>/%d failed=<步(rc),…>\n' "${STEP_N}" "${STEP_N}"
  printf '  退出码      : 0 全绿 · 1 有失败 · 2 用法/前置 · 90 语法自检不过\n'
  printf '== 计划打印完毕（没有产生任何文件）==\n'
  exit 0
fi

# ── 4. 建目录（只在真跑档）+ 结果表 ─────────────────────────────────────────
mkdir -p "${DAY_DIR}" || { printf '✗ 建不了日志目录 %s\n' "${DAY_DIR}" >&2; exit 2; }
RESULTS="${DAY_DIR}/steps.tsv"
RUN_LOG="${DAY_DIR}/${RUN_ID}-run.log"
[ -f "${RESULTS}" ] || printf 'run_id\tstep\trc\tseconds\tlog\tnote\n' >"${RESULTS}"

# 结果表是唯一真源（失败数从它数出来，不从内存变量）
record() {  # record <step> <rc> <secs> <log> <note>
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' "${RUN_ID}" "$1" "$2" "$3" "$4" "${5:-}" >>"${RESULTS}"
}

# ★ 两格都是「只记不看」的头信息（判据只读 steps.tsv）⇒ 读失败不必红；但**必须写「读不到」**，
#   不许印成 `unknown` / `0`：`DIRTY_N=0` 那个形态最危险 —— git 跑不起来时 `wc -l` 给 0，
#   读日志的人会以为「树是干净的」。rc 一并落盘，一眼看得出是「干净」还是「没读出来」。
HEAD_RC=0
HEAD_SHA="$(git --no-optional-locks -C "${REPO_ROOT}" rev-parse --short HEAD)" || HEAD_RC=$?
[ "${HEAD_RC}" -eq 0 ] || HEAD_SHA="unknown(git rc=${HEAD_RC})"
DIRTY_RC=0
DIRTY_LIST="$(git --no-optional-locks -C "${REPO_ROOT}" status --porcelain)" || DIRTY_RC=$?
if [ "${DIRTY_RC}" -eq 0 ]; then
  DIRTY_N="$(printf '%s\n' "${DIRTY_LIST}" | awk 'NF{n++} END{print n+0}')"
else
  DIRTY_N="unknown(git rc=${DIRTY_RC})"
fi
{
  printf '# nightly-gate run %s\n' "${RUN_ID}"
  printf '# started   : %s\n' "$(date '+%F %T %Z')"
  printf '# host      : %s\n' "$(hostname)"
  printf '# repo      : %s\n' "${REPO_ROOT}"
  printf '# HEAD      : %s（脏件 %s 个 · 只记不看：夜跑不要求干净树）\n' "${HEAD_SHA}" "${DIRTY_N}"
  printf '# go        : %s\n' "$(go version 2>&1)"
  printf '# lock      : %s\n' "${LOCK_FILE}"
} >"${RUN_LOG}"

# ── 5. 跑：一步一文件、一步一结果行 ─────────────────────────────────────────
# ── 单步超时护栏（2026-10-27 验收报告 D1 的实伤修复）──────────────────────────
# ★ 为什么**不能**再用 `perl -e 'alarm shift; exec @ARGV' N bash -c "$cmd"`：
#   `bash -c "单条命令"` 对单命令做 **exec 优化** ⇒ 该 pid 直接被 `go` 顶替；
#   而 **Go 运行时默认丢弃 SIGALRM**（`os/signal` 初始化的运行时行为）⇒ alarm 那一下
#   打在 go 上等于没打。实测（睡 60s 的假 go 二进制）：
#       perl -e 'alarm shift; exec @ARGV' 2 bash -c './fakego'  ⇒ rc=0、耗时 61s（超时**没生效**）
#   同形态换 `/bin/sleep 5`（不忽略 SIGALRM）⇒ rc=142、2s（假绿：覆盖不到 go 步）。
# ★ 现在的形态 = 「**独立进程组** + 自己轮询 + TERM→KILL 宽限」：
#   ① `set -m` 让后台作业成为**独立进程组**（pgid == 该作业 pid；bash 3.2.57 实测成立），
#      于是不再依赖「哪个 pid 收到信号」—— 打的是**整组**；
#   ② 到点先 `kill -TERM -<pgid>`：Go 忽略的是 SIGALRM，**不是** SIGTERM ⇒ go 与其 fork 出的
#      测试二进制/子进程一起收，不留孤儿（孤儿会把日志继续写脏、还会占着 go build cache 的锁）；
#   ③ 宽限 TERM_GRACE 秒仍未退 ⇒ `kill -KILL -<pgid>`（幂等，多打无害）；
#   ④ 超时**只由本函数的计时器置位**（TIMEOUT_HIT），✗ 绝不从退出码反推 ⇒
#      子命令自己真的退出 142/143 不会被误标成「超时」；
#   ⑤ 不管怎样都 `wait` 回收子进程（否则僵尸留在 ps 里，`gate_busy` 那类探针会看花眼）。
TERM_GRACE=5

# kill_step_group <pid> <SIG> —— 有独立进程组就打**整组**；拿不到组（`set -m` 未生效）就退化成
#   「本人 + 直接子」：`go` fork 出来的测试二进制是 `go` 的直接子，一级扫能盖住常见形态。
#   ★ 只在这条退化路径下才按 ppid 扫表（正常路径靠 pgid，不受 pid 复用影响）。
kill_step_group() {
  local p="$1" sig="$2" g kids k
  g="$(ps_read "${p}" pgid=)"
  # ★ 打之前先问一次「这个 pid 还在吗」（门89 补）：kill 对**已消失**的进程会印
  #   `kill: (N) - No such process`（实测 macOS bash 3.2），而这条路上「刚退」是常态
  #   （TERM 与轮询之间隔 1s）⇒ 先探再打，正常竞态下不出噪声；真打不掉（EPERM 等）时那行
  #   错误**照旧露出来**，并由 run_with_timeout 的收口自证（KILL_LEFT）记进结论。
  if [ -n "${g}" ] && [ "${g}" = "${p}" ]; then
    if [ -n "$(ps_read "${p}" pid=)" ]; then kill -"${sig}" "-${p}"; fi
    return 0
  fi
  kids="$(ps -Ao pid=,ppid= | awk -v pp="${p}" '$2==pp{print $1}' | tr '\n' ' ')"
  for k in ${kids}; do
    if [ -n "$(ps_read "${k}" pid=)" ]; then kill -"${sig}" "${k}"; fi
  done
  if [ -n "$(ps_read "${p}" pid=)" ]; then kill -"${sig}" "${p}"; fi
}

# run_with_timeout <limit秒> <wd> <cmd> <log> ⇒ 结果写全局 RWT_RC；超时置全局 TIMEOUT_HIT=1
#   ★ 必须**在当前壳里跑**（不要套 `$( )`/管道）：TIMEOUT_HIT/RWT_RC 是回传通道，套了子壳就丢了。
run_with_timeout() {
  local limit="$1" wd="$2" cmd="$3" log="$4"
  local cpid st now t0 g rc
  TIMEOUT_HIT=0; RWT_RC=0; KILL_LEFT=0
  set -m                                  # ⇒ 下面的后台作业拿到自己的进程组（pgid == $!）
  ( cd "${wd}" && exec bash -c "${cmd}" ) >"${log}" 2>&1 &
  cpid=$!
  set +m
  t0="$(now_s)"
  while :; do                             # 轮询：进程没了 / 成僵尸 ⇒ 已结束；到点 ⇒ 超时
    st="$(ps_read "${cpid}" state=)"
    [ -z "${st}" ] && break
    case "${st}" in Z*) break ;; esac
    now="$(now_s)"
    if [ $((now - t0)) -ge "${limit}" ]; then TIMEOUT_HIT=1; break; fi
    sleep 1
  done
  if [ "${TIMEOUT_HIT}" -eq 1 ]; then
    kill_step_group "${cpid}" TERM        # 先礼：Go 忽略 SIGALRM，但**不忽略** SIGTERM
    g=0
    while [ "${g}" -lt "${TERM_GRACE}" ]; do
      sleep 1; g=$((g + 1))
      st="$(ps_read "${cpid}" state=)"
      case "${st}" in ''|Z*) break ;; esac
    done
    kill_step_group "${cpid}" KILL        # 后兵：宽限后仍在 ⇒ 连组带人 -9（幂等，多打无害）
    # ★ 收口自证（门89 补）：kill 的失败以前被 `2>/dev/null` 吞掉 ⇒ 若整组没死，下面的 wait 会
    #   **无限挂**（launchd 不替本脚本收），而看门狗读到的仍是上一趟的 last-result（可能是 OK）。
    #   现在显式判一次：组长还在 ⇒ KILL_LEFT=1 ⇒ 本步记 rc=142 + 不 wait（wait 会挂住整趟）。
    st="$(ps_read "${cpid}" state=)"
    case "${st}" in ''|Z*) KILL_LEFT=0 ;; *) KILL_LEFT=1 ;; esac
  fi
  if [ "${KILL_LEFT}" -eq 1 ]; then
    printf '⚠ 超时收口未完：pid %s 打不掉（kill 权限 / 组长仍活）⇒ 不 wait（会挂住整趟）；本步按 rc=142 记\n' "${cpid}" >&2
    RWT_RC=142
    return 0
  fi
  wait "${cpid}"
  rc=$?
  # 超时统一记 canonical 码 142（README 契约）：被 TERM 掉是 143、被 KILL 掉是 137，
  #   两个数都随「谁先到」漂 ⇒ 对外只暴露一个可 grep 的码，真实等待秒数进 note。
  [ "${TIMEOUT_HIT}" -eq 1 ] && rc=142
  RWT_RC="${rc}"
  return 0
}

run_one() {  # run_one <idx> ⇒ 打印 rc（并落 results.tsv 一行）
  local i="$1" name="${STEPS_NAME[$1]}" wd="${STEPS_WD[$1]}" cmd="${STEPS_CMD[$1]}"
  local log="${DAY_DIR}/${RUN_ID}-${STEPS_TAG[$1]}.log" t0 t1 rc note=""
  t0="$(now_s)"
  # ★ `[ … ] 2>/dev/null` 是死重：STEP_TIMEOUT 已在 §1 用 `case ''|*[!0-9]*) die_usage` 卡成**非负整数**，
  #   这里比较不可能出错。若哪天那道卡被拆掉，保留 2>/dev/null 会把「坏值」静默折成「关掉超时护栏」
  #   （走 else 分支）⇒ 正是本件最不该有的那种绿。去掉：真出错时 `[: …: integer expression expected`
  #   当场可见。
  if [ "${STEP_TIMEOUT}" -gt 0 ]; then
    run_with_timeout "${STEP_TIMEOUT}" "${wd}" "${cmd}" "${log}"
    rc="${RWT_RC}"
    [ "${TIMEOUT_HIT}" -eq 1 ] && note="timeout(${STEP_TIMEOUT}s)"
    [ "${KILL_LEFT}" -eq 1 ] && note="${note}+kill-failed(组长未收)"
  else
    ( cd "${wd}" && bash -c "${cmd}" ) >"${log}" 2>&1
    rc=$?
  fi
  t1="$(now_s)"
  # 门脚本的「不给结论」码（rc=2：并发在飞 / 前置缺件 / 自检不过）单独标出来 ——
  #   它既不是「门绿」也不是「门红」，读日志的人必须一眼分开，否则会被当成普通失败去修错地方。
  [ "${rc}" -eq 2 ] && note="${note:-不给结论(rc=2)}"
  record "${name}" "${rc}" "$((t1 - t0))" "${log}" "${note}"
  say "$(printf '  %-15s rc=%-3s %4ss  %s%s' "${name}" "${rc}" "$((t1 - t0))" "${log}" "${note:+  [$note]}")"
  printf '%s' "${rc}"
}

wait_rc=0
wait_for_gate_idle || wait_rc=$?
gate_rc=""
if [ "${wait_rc}" -eq 75 ]; then
  # 等锁超时：门步不叠跑（叠跑 = 门脚本 rc=2「不给结论」，也把提交方的门弄脏）
  #   ★ seconds 列写**真实等待秒数**（WAIT_ELAPSED，D2）：原来在 record 前现取现减，中间没有
  #     耗时动作 ⇒ 恒为 0，`slowest=` 永远看不见「等锁等掉半小时」这一步。
  record "gates" "75" "${WAIT_ELAPSED:-0}" "-" "lock-timeout(${WAIT_MAX}s)"
  say "  gates           rc=75  ${WAIT_ELAPSED:-0}s    -  [lock-timeout：等锁满 ${WAIT_MAX}s 仍未空闲 ⇒ 本轮不跑门]"
  gate_rc=75
fi

i=0
while [ "${i}" -lt "${STEP_N}" ]; do
  if [ "${i}" -eq 0 ] && [ "${gate_rc}" = "75" ]; then i=$((i + 1)); continue; fi
  r="$(run_one "${i}")"
  [ "${i}" -eq 0 ] && gate_rc="${r}"
  i=$((i + 1))
done

# ── 6. 结账（数 results.tsv，✗ 不数内存变量）────────────────────────────────
TOTAL="$(awk -F'\t' -v r="${RUN_ID}" 'NR>1 && $1==r {n++} END{print n+0}' "${RESULTS}")"
NFAIL="$(awk -F'\t' -v r="${RUN_ID}" 'NR>1 && $1==r && $3!=0 {n++} END{print n+0}' "${RESULTS}")"
FAILLIST="$(awk -F'\t' -v r="${RUN_ID}" 'NR>1 && $1==r && $3!=0 {printf "%s%s(rc=%s)", (n++?",":""), $2, $3}' "${RESULTS}")"
SLOWEST="$(awk -F'\t' -v r="${RUN_ID}" 'NR>1 && $1==r {if ($4+0 > m) {m=$4+0; s=$2}} END{if (m>0) printf "%s:%ss", s, m; else printf "-"}' "${RESULTS}")"

# 结账唯一落点 = settle()（§1.5）：落 last-result.txt → 红时**再**发一次通知（O8）。
#   退码口径不变：全绿 0 / 有失败 1（通知成败**不**参与退码）。
settle "${NFAIL}" "${TOTAL}" "${FAILLIST}" "${SLOWEST}" "${DAY_DIR}"
exit $?
