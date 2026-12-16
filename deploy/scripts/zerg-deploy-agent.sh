#!/usr/bin/env bash
# zerg-deploy-agent.sh —— 子端发布器（无人值守通道的第一个使用方）
#
# 设计真源：Zerg-docs/01-设计/设计-无人值守特权通道.md（Mr2109 2026-09-15 拍定：先甲后乙）
#   · 授权面 = 一格：g01 × x3-agent.service × restart（由 deploy/polkit/50-zerg-x3-agent-restart.rules 给出）
#   · 本脚本**不是安全边界**，是「流程 + 凭据」的载体：真正的边界是 P1a/P2 与那条 polkit 规则。
#   · 回执是本通道**唯一的审计来源**（实测：规则返回 YES 时 polkit 不留可读日志）
#
# 用法：
#   zerg-deploy-agent.sh --file <新件路径> --expect-sha256 <sha256> [选项]
# 选项：
#   --unit <单元名>        默认 x3-agent.service
#   --target <安装路径>    默认取该单元 ExecStart 的 path=
#   --expect-version <串>  可选，进回执（如 "2.5.9 12e52e4d+dirty"）
#   --probe-url <URL>      可选，自检时探测（期望 HTTP 200/401/404 均算「在服务」）
#   --receipt-dir <目录>   默认 ~/.zerg/update_receipts
#   --dry-run              只做检查与打印，不动盘、不重启、不写回执
#
# 结果码（设计稿 §5.2）：0 成功 · 4 校验不过 · 10 特权动作被拒 · 11 红灯手停 · 20 自检失败 · 30 回执写失败
set -uo pipefail

UNIT="x3-agent.service"
TARGET=""
FILE=""
EXPECT_SHA=""
EXPECT_VERSION=""
PROBE_URL=""
RECEIPT_DIR="${HOME}/.zerg/update_receipts"
DRY_RUN=0

die() { printf '%s\n' "✗ $*" >&2; exit 2; }

while [ $# -gt 0 ]; do
  case "$1" in
    --file) FILE="${2:-}"; shift 2 ;;
    --expect-sha256) EXPECT_SHA="${2:-}"; shift 2 ;;
    --unit) UNIT="${2:-}"; shift 2 ;;
    --target) TARGET="${2:-}"; shift 2 ;;
    --expect-version) EXPECT_VERSION="${2:-}"; shift 2 ;;
    --probe-url) PROBE_URL="${2:-}"; shift 2 ;;
    --receipt-dir) RECEIPT_DIR="${2:-}"; shift 2 ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) sed -n '2,22p' "$0"; exit 0 ;;
    *) die "未知参数：$1（用 --help）" ;;
  esac
done

[ -n "${FILE}" ] || die "缺 --file"
[ -n "${EXPECT_SHA}" ] || die "缺 --expect-sha256"
[ -f "${FILE}" ] || die "件不存在：${FILE}"

AT="$(date -u +%Y%m%dT%H%M%SZ)"
ACTOR_USER="$(id -un)"; ACTOR_UID="$(id -u)"
SELF="$(readlink -f "$0" 2>/dev/null || echo "$0")"

say() { printf '%s\n' "$*"; }
log_line=""

rc=0
result=""
failed_at=""
CHECK_P1A="" CHECK_P1B="" CHECK_P2=""   # bash 3.2：并入普通变量替关联数组（本表仅 p1a/p1b/p2 三枚字面键·逐字等价）

# ── 平台动作（一套出口 · 两支实现：Linux=systemd · Darwin=launchd 用户域作业）─────────
# ▸ 先例：core/cmd/zerg/family_agent_ops.go:1647-1655（macOS 重启 = launchctl kickstart，失败回落 pkill）；
#   scripts/build/zerg-upgrade.sh:761-766（darwin ⇒ launchctl print 再 kickstart）。Linux 支逐字未动。
plat_darwin() { [ "$(uname -s)" = "Darwin" ]; }

plat_restart_channel() { if plat_darwin; then printf 'launchctl kickstart'; else printf 'polkit 通道'; fi; }

svc_restart() {  # 重启子端单元：Linux=systemctl（polkit）· Darwin=launchctl kickstart（失败回落 pkill）
  if plat_darwin; then
    launchctl kickstart -k "gui/$(id -u)/${LABEL}" 2>/dev/null || pkill -TERM -f -- "--machine ${MACHINE}"
  else
    systemctl restart "${UNIT}"
  fi
}

plat_obs_unit() {  # 回执 observed.unit_state（Linux=ActiveState/SubState · Darwin=launchd state）
  if plat_darwin; then
    local s; s="$(launchctl print "gui/$(id -u)/${LABEL}" 2>/dev/null | awk '/^[[:space:]]*state = /{print $3; exit}')"
    printf '%s/' "${s}"
  else
    systemctl show "${UNIT}" -p ActiveState -p SubState --value 2>/dev/null | tr '\n' '/'
  fi
}

plat_main_pid() {  # 主进程 pid（空/0=未运行）
  if plat_darwin; then
    launchctl print "gui/$(id -u)/${LABEL}" 2>/dev/null | awk '/^[[:space:]]*pid = /{print $3; exit}'
  else
    systemctl show "${UNIT}" -p MainPID --value 2>/dev/null
  fi
}

plat_active_state() {  # 自检运行态（Linux=ActiveState · Darwin=running⇒active）
  if plat_darwin; then
    if launchctl print "gui/$(id -u)/${LABEL}" 2>/dev/null | grep -q 'state = running'; then printf 'active'; else printf 'inactive'; fi
  else
    systemctl show "${UNIT}" -p ActiveState --value 2>/dev/null
  fi
}

plat_live_sha() {  # $1=pid ⇒ 跑着的可执行件 sha256（Darwin 取该 pid 的 txt 段，取不到退回已装 TARGET）
  if plat_darwin; then
    local p=""
    [ -n "${1:-}" ] && p="$(lsof -p "$1" -a -d txt -Fn 2>/dev/null | awk '/^n/{sub(/^n/,""); print; exit}')"
    [ -n "${p}" ] || p="${TARGET}"
    [ -f "${p}" ] && sha256sum "${p}" 2>/dev/null | awk '{print $1}'
  else
    [ -n "${1:-}" ] && sha256sum "/proc/${1}/exe" 2>/dev/null | awk '{print $1}'
  fi
}

# ── 采集：单元与 ExecStart 事实 ────────────────────────────────────────────────
case "$(uname -s)" in
Darwin)
  # macOS 子端 = launchd 用户域作业（Label com.zerg.agent-<机> · ~/Library/LaunchAgents/<Label>.plist）。
  # --unit 收的是 **launchd 标签**（主控显式传，如 com.zerg.agent-mini2）；--target 显式给安装路径。
  LABEL="${UNIT}"
  MACHINE="${ZERG_AGENT_MACHINE:-${LABEL#com.zerg.agent-}}"
  frag=""; drops=""; execstart=""
  # 用户域作业本就以本用户身份运行 ⇒ 等价 Linux 的 `systemctl show -p User`（P2 恒成立）
  unit_user="${ACTOR_USER}"
  if [ -z "${TARGET}" ] && [ -f "${HOME}/Library/LaunchAgents/${LABEL}.plist" ]; then
    TARGET="$(plutil -extract ProgramArguments.0 raw -o - "${HOME}/Library/LaunchAgents/${LABEL}.plist" 2>/dev/null || true)"
  fi
  ;;
*)
frag="$(systemctl show "${UNIT}" -p FragmentPath --value 2>/dev/null)"
drops="$(systemctl show "${UNIT}" -p DropInPaths --value 2>/dev/null)"
execstart="$(systemctl show "${UNIT}" -p ExecStart --value 2>/dev/null)"
unit_user="$(systemctl show "${UNIT}" -p User --value 2>/dev/null)"

if [ -z "${TARGET}" ]; then
  TARGET="$(printf '%s' "${execstart}" | sed -n 's/.*path=\([^ ;]*\).*/\1/p')"
fi
  ;;
esac
[ -n "${TARGET}" ] || die "拿不到 ExecStart 目标路径（用 --target 显式给）"

# ── 前置硬检查（设计稿 §4.4 P1a / P1b / P2）──────────────────────────────────
check_p1a() {  # 单元定义不可被本用户改写
  local bad=""
  for f in ${frag} ${drops}; do
    [ -n "${f}" ] || continue
    [ -e "${f}" ] || continue
    local owner; owner="$(stat -c %U "${f}" 2>/dev/null)"
    if [ "${owner}" != "root" ] || [ -w "${f}" ]; then bad="${bad} ${f}"; fi
  done
  [ -z "${bad}" ] && { CHECK_P1A="ok"; return 0; }
  CHECK_P1A="violated:${bad}"; return 1
}

check_p1b() {  # ExecStart 目标 / 其目录可被本用户改写 ⇒ 必须 P2 成立
  local owner_t owner_d d
  owner_t="$(stat -c %U "${TARGET}" 2>/dev/null || echo missing)"
  d="$(dirname "${TARGET}")"; owner_d="$(stat -c %U "${d}" 2>/dev/null || echo missing)"
  local writable=0
  [ -w "${TARGET}" ] && writable=1
  [ -w "${d}" ] && writable=2
  CHECK_P1B="target_owner=${owner_t} dir_owner=${owner_d} target_writable=${writable}"
  if [ "${writable}" = "2" ] && [ "${unit_user}" != "${ACTOR_USER}" ]; then
    # 目录可写 + 服务不以本用户运行 ⇒ 等同于「本用户可决定 root 跑什么」
    CHECK_P1B="${CHECK_P1B} ⇒ violated(需 P2 补偿但 P2 不成立)"
    return 1
  fi
  return 0
}

check_p2() {  # 单元必须以本用户身份运行
  if [ "${unit_user}" = "${ACTOR_USER}" ]; then CHECK_P2="ok(user=${unit_user})"; return 0; fi
  CHECK_P2="violated(unit User=${unit_user:-<空=root>} actor=${ACTOR_USER})"; return 1
}

# ── 回执 ──────────────────────────────────────────────────────────────────────
receipt_path=""; self_sha=""
write_receipt() {  # $1=result_code  $2=result  $3=failed_at
  local code="$1" res="$2" fail_at="$3"
  [ "${DRY_RUN}" = "1" ] && return 0
  mkdir -p "${RECEIPT_DIR}" 2>/dev/null
  local chain="${RECEIPT_DIR}/deploy-chain.txt"
  local prev=""
  if [ -f "${chain}" ]; then prev="$(tail -n 1 "${chain}" 2>/dev/null | awk '{print $NF}')"; fi

  local obs_sha="" obs_unit="" obs_pid=""
  obs_unit="$(plat_obs_unit)"
  obs_pid="$(plat_main_pid)"
  if [ -n "${obs_pid}" ] && [ "${obs_pid}" != "0" ]; then
    obs_sha="$(plat_live_sha "${obs_pid}")"
  fi
  local exp_sha_actual; exp_sha_actual="$(sha256sum "${FILE}" 2>/dev/null | awk '{print $1}')"
  local fsize; fsize="$(stat -c %s "${FILE}" 2>/dev/null || stat -f %z "${FILE}" 2>/dev/null)"

  R_AT="${AT}" R_RESULT="${res}" R_FAILED_AT="${fail_at}" R_CODE="${code}" \
  R_UNIT="${UNIT}" R_TARGET="${TARGET}" R_PREFIX="$(dirname "${TARGET}")" \
  R_FILE="${FILE}" R_SIZE="${fsize}" R_EXPECT_SHA="${EXPECT_SHA}" R_ACTUAL_SHA="${exp_sha_actual}" \
  R_EXPECT_VERSION="${EXPECT_VERSION}" R_OBS_UNIT="${obs_unit}" R_OBS_PID="${obs_pid}" R_OBS_SHA="${obs_sha}" \
  json="$(R_AT="${AT}" R_RESULT="${res}" R_FAILED_AT="${fail_at}" R_CODE="${code}" \
    R_UNIT="${UNIT}" R_TARGET="${TARGET}" R_PREFIX="$(dirname "${TARGET}")" \
    R_FILE="${FILE}" R_SIZE="${fsize}" R_EXPECT_SHA="${EXPECT_SHA}" R_ACTUAL_SHA="${exp_sha_actual}" \
    R_EXPECT_VERSION="${EXPECT_VERSION}" R_OBS_UNIT="${obs_unit}" R_OBS_PID="${obs_pid}" R_OBS_SHA="${obs_sha}" \
    R_ACTOR_USER="${ACTOR_USER}" R_ACTOR_UID="${ACTOR_UID}" R_SELF="${SELF}" \
    R_SSH="${SSH_CONNECTION:-}" R_LOGINUID="$(cat /proc/self/loginuid 2>/dev/null || echo '')" \
    R_PROBE_URL="${PROBE_URL}" R_PREV="${prev}" R_DRY="${DRY_RUN}" \
    R_P1A="${CHECK_P1A:-}" R_P1B="${CHECK_P1B:-}" R_P2="${CHECK_P2:-}" \
    python3 - <<'PY'
import json, os, hashlib
def e(k, d=""): return os.environ.get(k, d)
body = {
  "schema": 1, "kind": "deploy-agent", "at": e("R_AT"), "result": e("R_RESULT"),
  "result_code": int(e("R_CODE", "0") or 0), "failed_at": e("R_FAILED_AT") or None,
  "unit": {"name": e("R_UNIT"), "target": e("R_TARGET"), "prefix": e("R_PREFIX")},
  "artifact": {"file": e("R_FILE"), "size": int(e("R_SIZE", "0") or 0),
               "sha256_expected": e("R_EXPECT_SHA"), "sha256_actual": e("R_ACTUAL_SHA"),
               "sha256_match": e("R_EXPECT_SHA") == e("R_ACTUAL_SHA")},
  "expectation": {"version": e("R_EXPECT_VERSION") or None, "probe_url": e("R_PROBE_URL") or None,
                  "expect_unit_active": True, "expect_live_sha": e("R_EXPECT_SHA")},
  "observed": {"unit_state": e("R_OBS_UNIT"), "main_pid": int(e("R_OBS_PID", "0") or 0),
               "live_exe_sha256": e("R_OBS_SHA") or None},
  "checks": {"p1a_unit_defs_root_only": e("R_P1A"), "p1b_execstart_writability": e("R_P1B"),
             "p2_unit_runs_as_actor": e("R_P2")},
  "actor": {"user": e("R_ACTOR_USER"), "uid": int(e("R_ACTOR_UID", "0") or 0),
            "ssh_connection": e("R_SSH") or None, "audit_loginuid": e("R_LOGINUID") or None,
            "script": e("R_SELF")},
  "prev_receipt_sha256": e("R_PREV") or None,
}
body["self_sha256"] = hashlib.sha256(
    json.dumps(body, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
print(json.dumps(body, ensure_ascii=False, indent=2))
PY
)"
  # 回执文件名必须**唯一**：秒级时间戳在同一秒内跑两次会撞车，后一条静默覆盖前一条
  #（2026-09-15 实测踩到：一次拒发 + 紧接着一次发布的 AT 相同 ⇒ 拒发回执被覆盖）。
  # 做法：`deploy-<AT>-<件 sha 前 8>.json`，仍撞车就顺延 -2/-3…
  local base="${RECEIPT_DIR}/deploy-${AT}-${EXPECT_SHA:0:8}"
  local out="${base}.json" n=1
  while [ -e "${out}" ]; do n=$((n + 1)); out="${base}-${n}.json"; done
  if ! printf '%s\n' "${json}" > "${out}" 2>/dev/null; then
    say "✗ 回执写失败：${out} —— 动作可能已发生但没有留下声明（必须报警）"
    return 1
  fi
  self_sha="$(printf '%s' "${json}" | python3 -c 'import json,sys;print(json.load(sys.stdin)["self_sha256"])' 2>/dev/null)"
  printf '%s %s\n' "${AT}" "${self_sha}" >> "${chain}"
  cp -f "${out}" "${RECEIPT_DIR}/latest-deploy.json" 2>/dev/null
  receipt_path="${out}"
  return 0
}

# ── 主流程 ────────────────────────────────────────────────────────────────────
say "🏁 子端发布（无人值守通道） 件=$(basename "${FILE}") 单元=${UNIT} 目标=${TARGET} $( [ "${DRY_RUN}" = 1 ] && echo '· DRY-RUN' )"

say "🔎 前置硬检查"
if ! check_p1a; then say "   ✗ P1a ${CHECK_P1A}"; write_receipt 11 "refused" "p1a"; say "📝 回执: ${receipt_path}"; exit 11; fi
say "   ✅ P1a 单元定义 root-only（${frag}）"
check_p1b || true
say "   ℹ️ P1b ${CHECK_P1B}"
if ! check_p2; then
  say "   ✗ P2 ${CHECK_P2}"
  write_receipt 11 "refused" "p2"; say "📝 回执: ${receipt_path}"; exit 11
fi
say "   ✅ P2 ${CHECK_P2}"

say "🧾 件校验"
fmt="$(file -b "${FILE}" 2>/dev/null)"
if plat_darwin; then
  case "${fmt}" in *"Mach-O"*) say "   ✅ 格式 ${fmt%%,*} (Mach-O)" ;; *)
    say "   ✗ 格式不是 Mach-O：${fmt}"; write_receipt 4 "verify-failed" "format"; say "📝 回执: ${receipt_path}"; exit 4 ;;
  esac
else
case "${fmt}" in *"ELF 64-bit"*) say "   ✅ 格式 ${fmt%%,*} (x86-64)" ;; *)
  say "   ✗ 格式不是 Linux ELF：${fmt}"; write_receipt 4 "verify-failed" "format"; say "📝 回执: ${receipt_path}"; exit 4 ;;
esac
fi
got="$(sha256sum "${FILE}" | awk '{print $1}')"
if [ "${got}" != "${EXPECT_SHA}" ]; then
  say "   ✗ sha256 不符"; say "      期望 ${EXPECT_SHA}"; say "      实得 ${got}"
  write_receipt 4 "verify-failed" "sha256"; say "📝 回执: ${receipt_path}"; exit 4
fi
say "   ✅ sha256 = ${got:0:16}…"

if [ "${DRY_RUN}" = "1" ]; then say "🧪 DRY-RUN：到此为止（不动盘、不重启、不写回执）"; exit 0; fi

# 换件（目录可写 ⇒ 先备份、再原子替换；不用 sudo）
backup="${TARGET}.bak-$(date +%Y%m%d-%H%M%S)"
say "💾 备份 → ${backup}"
cp -p "${TARGET}" "${backup}" || { say "   ✗ 备份失败"; write_receipt 20 "failed" "backup"; exit 20; }
say "🔁 换件"
rm -f "${TARGET}" && install -m 0755 "${FILE}" "${TARGET}" || {
  say "   ✗ 换件失败（尝试回滚）"; cp -p "${backup}" "${TARGET}"; write_receipt 20 "failed" "install"; exit 20; }

say "▶️  重启 ${UNIT}（$(plat_restart_channel)）"
if ! svc_restart 2>/tmp/.zerg-deploy-restart.err; then
  err="$(head -2 /tmp/.zerg-deploy-restart.err 2>/dev/null | tr '\n' ' ')"
  say "   ✗ 重启被拒/失败：${err}"
  case "${err}" in *"Access denied"*|*"interactive authentication"*) code=10 ;; *) code=20 ;; esac
  say "   ↩️  回滚到备份"
  rm -f "${TARGET}" && cp -p "${backup}" "${TARGET}" && svc_restart >/dev/null 2>&1 || true
  write_receipt "${code}" "rollback" "restart"; say "📝 回执: ${receipt_path}"; exit "${code}"
fi
sleep 4

say "🔬 自检"
st="$(plat_active_state)"
pid="$(plat_main_pid)"
live=""
[ -n "${pid}" ] && [ "${pid}" != "0" ] && live="$(plat_live_sha "${pid}")"
say "   单元=${st} pid=${pid} 跑着的件=${live:0:16}…"
fail=""
[ "${st}" = "active" ] || fail="unit-not-active"
[ -n "${live}" ] || fail="no-live-sha"
[ -z "${fail}" ] && [ "${live}" != "${EXPECT_SHA}" ] && fail="live-sha-mismatch"
if [ -n "${PROBE_URL}" ]; then
  code_http="$(curl -s -o /dev/null -w '%{http_code}' -m 5 "${PROBE_URL}" 2>/dev/null)"
  say "   探针 ${PROBE_URL} → HTTP ${code_http}"
  case "${code_http}" in 000) fail="${fail:-probe-unreachable}" ;; esac
fi
if [ -n "${fail}" ]; then
  say "   ✗ 自检失败：${fail}（已装件保留，需人工看）"
  write_receipt 20 "failed" "selfcheck:${fail}"; say "📝 回执: ${receipt_path}"; exit 20
fi
say "   ✅ 自检通过（跑着的件与期望逐字节一致）"

if ! write_receipt 0 "ok" ""; then say "⚠️ 动作完成但回执写入失败（result_code=30）"; exit 30; fi
say "📝 回执: ${receipt_path}"
say "✅ 发布成功（结果码 0）"
exit 0
