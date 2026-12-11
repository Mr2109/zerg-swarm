#!/usr/bin/env bash
# check-agentd-unit-default.sh —— 判据：agent 守护单元名的**缺省必须从机名推导**（P1 回归牙）。
#
# 病（缺口 `GAP-20261013-13` · P1 · 文档/安装面）：`scripts/svc/setup-zerg.sh` 的 agent 单元名
#   缺省原为**硬编码** `zerg-agentd`（`AGENTD_UNIT="${ZERG_SETUP_AGENTD_UNIT:-zerg-agentd}"`），
#   与实况不符 —— 节点上的 systemd 单元是**该机自己的单元名** `<机名>-agent.service`
#   （如 `x3-agent.service`）、macOS 用户域 LaunchAgent 作业是 `com.zerg.agent-<机名>`。
#   硬编码 `zerg-agentd` 会让装出的服务名与真身对不上（口径三套并存）。
#   修法 = 缺省改为按**机名推导** `${NODE_NAME}-agent`（`NODE_NAME` 缺省 = `hostname -s`），
#   且 darwin 侧为 agent 写用户域 LaunchAgent 的 `write_agent_plist` 半边必须同在。
#
# 本判据做什么（静态只读 · 只读**一个**件）：
#   读 `<根>/scripts/svc/setup-zerg.sh`，剥**整行注释**后逐行断言四格：
#     A1 单元名缺省**从机名推导**：存在一行**同时**含 `AGENTD_UNIT=` 与 `${NODE_NAME}-agent`
#     A2 **不得硬编码** `zerg-agentd` 当单元名缺省：无任何行同时含 `AGENTD_UNIT=` 与字面 `zerg-agentd`
#     A3 darwin 半边在：件含 `write_agent_plist`（函数定义），且一行同时含 `AGENTD_LABEL=` 与 `com.zerg.agent-${NODE_NAME}`
#     A4 机名缺省在（推导的根）：存在一行同时含 `NODE_NAME=` 与 `hostname`
#   ★ A2 只判「`AGENTD_UNIT=` 同一行里出现 `zerg-agentd`」—— 件内别处（`ExecStart=…/zerg-agentd`
#     二进制名、`Description=…(zerg-agentd)`）**不算**（二进制名不是单元名）。
#   ★ 命中即**逐行点名**（件:行 ＋ 现行文本）＋ 给**修法**。
#
# 退码（三档）：
#   0 = 四格全过（判到了 · 绿）
#   1 = 命中（硬编码 `zerg-agentd` / 缺机名推导 / 缺 darwin 半边 / 缺机名缺省）
#   2 = **不给结论**：件读不到 / 件不在盘（本判据只读这一个件 ⇒ ✗ 不静默绿、✗ 不猜）
#
# 用法：
#   check-agentd-unit-default.sh [--root <仓根>] [--script <安装器件路径>] [--self-test] [--help]
#   · `--root`   仓根（缺省 = 从 cwd 上溯找含 `core/internal/version/version.go` 的目录，找不到回落 cwd）
#   · `--script` 直接指定安装器件（**两态夹具**用：拿仓外副本跑，✗ 不动仓内件）
#   · `--self-test` 合成夹具（正控 + 成对负控 · 全在 mktemp 建的临时根里，跑完自回收）
#
# 自指检查（逐形态真判）：
#   ① 本件在**自己**的扫描面内？——**否**：本判据只读**一个**件（安装器），✗ 不遍历任何目录。
#   ② 落在「`.sh` 门面清册」（`scripts/gates/real-gates.sh` 的 SH_TABLE / SH_GATES）面内？——**是**
#      ⇒ 同批登记；class = `self`（本件含 `--self-test` 字面 · 棘轮②可核）。
#   ③ 落在门①（`check-gate-coverage`）候选面内 ⇒ 同批**挂进步骤表**（`precommit-gates.sh` 的 gates
#      scope 里 `add_step` **命令位点名**本判据名）。
#   ④ 本件「名以 `check-` 开头」⇒ 落门③（`check-wired-scripts`）**断言 A**（门脚本必须被闸命令位调用）
#      ⇒ 同上**必须真接线**（同批 done，见 ③）。
#   ⑤ 本件正文 ✗ 不写私有绝对路径字面量；逐行取数全走 bash 内建字符串匹配。
#
# 未覆盖面（✗ 不声称）：
#   ① 只判**静态缺省口径**，✗ 不判运行期真实装出的单元名（那要真跑换装）。
#   ② ✗ 不判 `scripts/build/zerg-upgrade.sh` 的 `ZERG_AGENTD_UNIT` 缺省（另一件、另一路，本判据只读安装器）。
set -u

PROG="check-agentd-unit-default.sh"
REL_DEFAULT="scripts/svc/setup-zerg.sh"
ROOT_ANCHOR="core/internal/version/version.go"

# 断言用字面（★ 含字面 `${…}` ⇒ 一律单引号，✗ 别让它当场展开）
K_UNIT='AGENTD_UNIT='
K_LABEL='AGENTD_LABEL='
K_NODE='NODE_NAME='
V_DERIVE='${NODE_NAME}-agent'
V_DERIVE_LABEL='com.zerg.agent-${NODE_NAME}'
V_HARDCODE='zerg-agentd'
FN_PLIST='write_agent_plist'
FN_HOSTNAME='hostname'

rc_ok=0
rc_fail=1
rc_blocked=2

usage() {
  printf '%s\n' \
    "用法：${PROG} [--root <仓根>] [--script <安装器件路径>] [--self-test] [--help]" \
    "判据：agent 单元名缺省必须**从机名推导**（AGENTD_UNIT=\${NODE_NAME}-agent），✗ 不得硬编码 zerg-agentd；且 darwin 半边 write_agent_plist 同在。" \
    "退码：0 绿 · 1 红（硬编码 / 缺推导 / 缺 darwin 半边 / 缺机名缺省）· 2 不给结论（读不到件 / 件不在盘）。"
}

# ── 仓根定位：从 cwd 上溯找含 ROOT_ANCHOR 的目录（找不到 ⇒ 回落 cwd）─────────────
find_root() {
  local d i
  d="$(pwd)"
  i=0
  while [ "${i}" -lt 10 ]; do
    if [ -f "${d}/${ROOT_ANCHOR}" ]; then printf '%s' "${d}"; return 0; fi
    case "${d}" in
      "/"|""|".") break ;;
    esac
    d="$(dirname "${d}")"
    i=$((i + 1))
  done
  printf '%s' "$(pwd)"
}

# ── 子串判定：$1 含 $2 ⇒ 0 ───────────────────────────────────────────────────
has() {
  case "$1" in
    *"$2"*) return 0 ;;
  esac
  return 1
}

# ── 主判据（$1 = 安装器件绝对路径）──────────────────────────────────────────
judge_file() {
  local f="$1" n=0 bad=0 line stripped
  local a1=0 a1_no=0 a1_line=""
  local a2=0 a2_no=0 a2_line=""
  local a3fn=0 a3fn_no=0 a3fn_line=""
  local a3lbl=0 a3lbl_no=0 a3lbl_line=""
  local a4=0 a4_no=0 a4_line=""

  if [ ! -f "${f}" ]; then
    printf '⛔ 不给结论（rc=%d）：安装器件不在盘：%s\n' "${rc_blocked}" "${f}"
    printf '%s\n' '   ⇒ 仓根/`--script` 可能给错（本判据只读这一个件）'
    return "${rc_blocked}"
  fi
  if [ ! -r "${f}" ]; then
    printf '⛔ 不给结论（rc=%d）：安装器件读不到：%s\n' "${rc_blocked}" "${f}"
    return "${rc_blocked}"
  fi

  while IFS= read -r line || [ -n "${line}" ]; do
    n=$((n + 1))
    stripped="${line#"${line%%[![:space:]]*}"}"
    case "${stripped}" in
      '#'*) continue ;;
    esac
    # A1 单元名缺省从机名推导
    if [ "${a1}" -eq 0 ] && has "${line}" "${K_UNIT}" && has "${line}" "${V_DERIVE}"; then
      a1=1; a1_no="${n}"; a1_line="${line}"
    fi
    # A2 硬编码 zerg-agentd 当单元名缺省
    if [ "${a2}" -eq 0 ] && has "${line}" "${K_UNIT}" && has "${line}" "${V_HARDCODE}"; then
      a2=1; a2_no="${n}"; a2_line="${line}"
    fi
    # A3a write_agent_plist 函数定义（darwin 半边在）
    if [ "${a3fn}" -eq 0 ] && has "${line}" "${FN_PLIST}" && has "${line}" ')'; then
      a3fn=1; a3fn_no="${n}"; a3fn_line="${line}"
    fi
    # A3b LaunchAgent 作业名缺省从机名推导
    if [ "${a3lbl}" -eq 0 ] && has "${line}" "${K_LABEL}" && has "${line}" "${V_DERIVE_LABEL}"; then
      a3lbl=1; a3lbl_no="${n}"; a3lbl_line="${line}"
    fi
    # A4 机名缺省 = hostname
    if [ "${a4}" -eq 0 ] && has "${line}" "${K_NODE}" && has "${line}" "${FN_HOSTNAME}"; then
      a4=1; a4_no="${n}"; a4_line="${line}"
    fi
  done < "${f}"

  if [ "${a2}" -ne 0 ]; then
    printf '✗ 红（rc=%d）：agent 单元名缺省**硬编码** `%s`（与实况 `<机名>-agent` 不符）\n' "${rc_fail}" "${V_HARDCODE}"
    printf '   件:行 = %s:%d\n' "${f}" "${a2_no}"
    printf '   现行  = %s\n' "${a2_line:0:400}"
    printf '%s\n' '   修法  = 缺省改为按**机名推导**，例如：'
    printf '%s\n' '           AGENTD_UNIT="${ZERG_SETUP_AGENTD_UNIT:-}"   # 缺省留空，参数面解析后按真源推导'
    printf '%s\n' '           [ -n "$AGENTD_UNIT" ] || AGENTD_UNIT="${NODE_NAME}-agent"'
    printf '%s\n' "           ★ \`<机名>\` = NODE_NAME（缺省 \$(hostname -s)）—— 与 deploy/服务声明.tsv 的 \`<机名>-agent.service\` 同源"
    bad=1
  fi
  if [ "${a1}" -eq 0 ]; then
    printf '✗ 红（rc=%d）：找不到「单元名缺省**从机名推导**」那一行（应有同时含 `%s` 与 `%s` 的行）\n' "${rc_fail}" "${K_UNIT}" "${V_DERIVE}"
    printf '%s\n' '   修法  = 加一行把缺省钉到机名（参数面解析之后，✗ 别在参数面之前固定死）：'
    printf '%s\n' '           [ -n "$AGENTD_UNIT" ] || AGENTD_UNIT="${NODE_NAME}-agent"'
    bad=1
  fi
  if [ "${a3fn}" -eq 0 ]; then
    printf '✗ 红（rc=%d）：darwin 半边缺失 —— 件里没有 `%s`（为 agent 写用户域 LaunchAgent 的函数）\n' "${rc_fail}" "${FN_PLIST}"
    printf '%s\n' '   修法  = 补回 darwin 侧 agent 托管的 `write_agent_plist()`（写 ~/Library/LaunchAgents/<作业名>.plist · 作业名 = com.zerg.agent-<机名>）'
    bad=1
  fi
  if [ "${a3lbl}" -eq 0 ]; then
    printf '✗ 红（rc=%d）：找不到 LaunchAgent 作业名缺省从机名推导那一行（应有同时含 `%s` 与 `%s` 的行）\n' "${rc_fail}" "${K_LABEL}" "${V_DERIVE_LABEL}"
    printf '%s\n' '   修法  = 加一行： [ -n "$AGENTD_LABEL" ] || AGENTD_LABEL="com.zerg.agent-${NODE_NAME}"'
    bad=1
  fi
  if [ "${a4}" -eq 0 ]; then
    printf '✗ 红（rc=%d）：找不到机名缺省那一行（应有同时含 `%s` 与 `%s` 的行 —— 推导的根）\n' "${rc_fail}" "${K_NODE}" "${FN_HOSTNAME}"
    printf '%s\n' '   修法  = NODE_NAME="${ZERG_SETUP_NODE_NAME:-$(hostname -s 2>/dev/null || hostname 2>/dev/null || echo node)}"'
    bad=1
  fi

  if [ "${bad}" -ne 0 ]; then
    printf '⇒ 命中（rc=%d）：agent 单元名缺省口径不合真源（须 `<机名>-agent` 同形 · darwin 半边同在）\n' "${rc_fail}"
    return "${rc_fail}"
  fi

  printf '✓ 绿（rc=%d）：agent 单元名缺省从机名推导 · 无硬编码 `%s` · darwin 半边在\n' "${rc_ok}" "${V_HARDCODE}"
  printf '   件:行 = 推导=%s:%d · 机名缺省=%s:%d · LaunchAgent 作业=%s:%d · %s=%s:%d\n' \
    "${f}" "${a1_no}" "${f}" "${a4_no}" "${f}" "${a3lbl_no}" "${FN_PLIST}" "${f}" "${a3fn_no}"
  return "${rc_ok}"
}

# ── 自检：合成夹具（正控 + 成对负控 · 全在 mktemp 建的临时根里 · 跑完自回收）─────────
selftest() {
  local tmp ok good bad_hard bad_noderive bad_nodarwin bad_nolabel rc
  ok=1
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/caud-selftest-XXXXXX")" || { printf '%s\n' '✗ 自检：临时根建不起来'; return 2; }
  good="${tmp}/good.sh"
  bad_hard="${tmp}/bad-hardcoded.sh"
  bad_noderive="${tmp}/bad-noderive.sh"
  bad_nodarwin="${tmp}/bad-nodarwin.sh"
  bad_nolabel="${tmp}/bad-nolabel.sh"

  {
    printf '%s\n' 'NODE_NAME="${ZERG_SETUP_NODE_NAME:-$(hostname -s 2>/dev/null || echo node)}"'
    printf '%s\n' 'AGENTD_UNIT="${ZERG_SETUP_AGENTD_UNIT:-}"'
    printf '%s\n' 'AGENTD_LABEL="${ZERG_SETUP_AGENTD_LABEL:-}"'
    printf '%s\n' 'write_agent_plist() {'
    printf '%s\n' '  local plist="$LAUNCHD_DIR/${AGENTD_LABEL}.plist"'
    printf '%s\n' '  say "   🚀 已注册 ${PREFIX}/zerg-agentd"'
    printf '%s\n' '}'
    printf '%s\n' '[ -n "$AGENTD_UNIT" ]  || AGENTD_UNIT="${NODE_NAME}-agent"'
    printf '%s\n' '[ -n "$AGENTD_LABEL" ] || AGENTD_LABEL="com.zerg.agent-${NODE_NAME}"'
  } > "${good}"
  {
    printf '%s\n' 'NODE_NAME="${ZERG_SETUP_NODE_NAME:-$(hostname -s 2>/dev/null || echo node)}"'
    printf '%s\n' '# 旧形：硬编码单元名（本判据剥注释，但真硬编码在非注释行）'
    printf '%s\n' 'AGENTD_UNIT="${ZERG_SETUP_AGENTD_UNIT:-zerg-agentd}"'
    printf '%s\n' 'AGENTD_LABEL="com.zerg.agent-${NODE_NAME}"'
    printf '%s\n' 'write_agent_plist() { :; }'
  } > "${bad_hard}"
  {
    printf '%s\n' 'NODE_NAME="${ZERG_SETUP_NODE_NAME:-$(hostname -s)}"'
    printf '%s\n' 'AGENTD_UNIT="${ZERG_SETUP_AGENTD_UNIT:-}"'
    printf '%s\n' 'AGENTD_LABEL="com.zerg.agent-${NODE_NAME}"'
    printf '%s\n' 'write_agent_plist() { :; }'
  } > "${bad_noderive}"
  {
    printf '%s\n' 'NODE_NAME="${ZERG_SETUP_NODE_NAME:-$(hostname -s)}"'
    printf '%s\n' 'AGENTD_UNIT="${ZERG_SETUP_AGENTD_UNIT:-}"'
    printf '%s\n' 'AGENTD_LABEL="${ZERG_SETUP_AGENTD_LABEL:-}"'
    printf '%s\n' '[ -n "$AGENTD_UNIT" ]  || AGENTD_UNIT="${NODE_NAME}-agent"'
    printf '%s\n' '[ -n "$AGENTD_LABEL" ] || AGENTD_LABEL="com.zerg.agent-${NODE_NAME}"'
  } > "${bad_nodarwin}"
  {
    printf '%s\n' 'NODE_NAME="${ZERG_SETUP_NODE_NAME:-$(hostname -s)}"'
    printf '%s\n' 'AGENTD_UNIT="${ZERG_SETUP_AGENTD_UNIT:-}"'
    printf '%s\n' 'AGENTD_LABEL="com.zerg.agent-fixed"'
    printf '%s\n' 'write_agent_plist() { :; }'
    printf '%s\n' '[ -n "$AGENTD_UNIT" ]  || AGENTD_UNIT="${NODE_NAME}-agent"'
  } > "${bad_nolabel}"

  judge_file "${good}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 0 ]; then printf '%s\n' '  ✓ ① 正控（机名推导 + 无硬编码 + darwin 半边在）⇒ rc=0'; else printf '  ✗ ① 正控该绿没绿（rc=%d）\n' "${rc}"; ok=0; fi
  judge_file "${bad_hard}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 1 ]; then printf '%s\n' '  ✓ ② 负控（硬编码 zerg-agentd · 即改前旧形）⇒ rc=1'; else printf '  ✗ ② 负控该红没红（rc=%d）\n' "${rc}"; ok=0; fi
  if judge_file "${bad_hard}" 2>&1 | grep -q "${bad_hard}:3"; then printf '%s\n' '  ✓ ②b 且点名 件:行（:3）'; else printf '%s\n' '  ✗ ②b 没点名 件:行'; ok=0; fi
  judge_file "${bad_noderive}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 1 ]; then printf '%s\n' '  ✓ ③ 负控（缺机名推导 · A1）⇒ rc=1'; else printf '  ✗ ③ 该红没红（rc=%d）\n' "${rc}"; ok=0; fi
  judge_file "${bad_nodarwin}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 1 ]; then printf '%s\n' '  ✓ ④ 负控（缺 write_agent_plist · darwin 半边不在）⇒ rc=1'; else printf '  ✗ ④ 该红没红（rc=%d）\n' "${rc}"; ok=0; fi
  judge_file "${bad_nolabel}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 1 ]; then printf '%s\n' '  ✓ ⑤ 负控（LaunchAgent 作业名硬编码 · 缺机名推导 · A3b）⇒ rc=1'; else printf '  ✗ ⑤ 该红没红（rc=%d）\n' "${rc}"; ok=0; fi
  judge_file "${tmp}/not-there.sh" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 2 ]; then printf '%s\n' '  ✓ ⑥ 负控（件不在盘）⇒ rc=2'; else printf '  ✗ ⑥ 该 rc=2 没到（rc=%d）\n' "${rc}"; ok=0; fi

  rm -rf "${tmp}"
  if [ "${ok}" -eq 1 ]; then printf '%s\n' '自检 PASS（6 格）'; return 0; fi
  printf '%s\n' '自检 FAIL（6 格）'
  return 2
}

main() {
  local root="" script="" do_self=0 status=0
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --root)     shift; if [ "$#" -eq 0 ]; then printf '%s\n' '用法错：`--root` 缺值 ⇒ 不给结论（rc=2）'; return 2; fi; root="$1" ;;
      --root=*)   root="${1#--root=}" ;;
      --script)   shift; if [ "$#" -eq 0 ]; then printf '%s\n' '用法错：`--script` 缺值 ⇒ 不给结论（rc=2）'; return 2; fi; script="$1" ;;
      --script=*) script="${1#--script=}" ;;
      --self-test|--selftest) do_self=1 ;;
      -h|--help)  usage; return 0 ;;
      *) printf '用法错：未知参数 %s ⇒ 不给结论（rc=2）\n' "$1"; usage; return 2 ;;
    esac
    shift
  done
  if [ "${do_self}" -eq 1 ]; then selftest; return $?; fi
  if [ -z "${root}" ]; then root="$(find_root)"; fi
  local f="${script}"
  if [ -z "${f}" ]; then f="${root}/${REL_DEFAULT}"; fi
  judge_file "${f}"
  status=$?
  return "${status}"
}

main "$@"
