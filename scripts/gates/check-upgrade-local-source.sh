#!/usr/bin/env bash
# check-upgrade-local-source.sh —— 判据：升级器「本机步」必须**显式注入取源**（P0 回归牙）。
#
# 病（缺口 `GAP-20261013-11` · P0）：`scripts/build/zerg-upgrade.sh` 的「本机步」原先只注入
#   `ZERG_BUILD_TIME` ＋ `ZERG_UPDATE_ROLE=controller`，**不注** `ZERG_UPDATE_REMOTE` /
#   `ZERG_UPDATE_REF` ⇒ CLI 的取源解析（① `ZERG_UPDATE_REMOTE` ② `origin` ③ `DefaultPublicRepoURL`）
#   在「本机没有 `origin`」的实况下必然落到 ③ **内置公开仓地址** ⇒ 主控从私有版被换成**公开旧版**
#   （两侧无祖先关系 ⇒ 两侧降级守卫均不拦）⇒ 主控静默降级。
#
# 本判据做什么（静态只读 · 只读**一个**件）：
#   读 `<根>/scripts/build/zerg-upgrade.sh`，定位**本机步**（锚 = 非注释行里的
#   `ZERG_UPDATE_ROLE=controller`），在该行上断言：
#     A1 `ZERG_UPDATE_REMOTE=<值>` 在 且值**恒非空**（缺 / 空 / 无兜底 ⇒ 红）
#     A2 `ZERG_UPDATE_REF=<值>`    在 且值非空（缺 / 空字面 ⇒ 红）
#   ★ 两条**不同口径**，理由 = 件内两个缺省值（现读 `:354-355`）本就不同：
#     · `FLEET_REMOTE="${ZERG_UPDATE_REMOTE:-}"` ⇒ **缺省为空** ⇒ 本机步必须自己给非空兜底
#       （`${FLEET_REMOTE:-<非空默认>}`）；只注空值的 `"$FLEET_REMOTE"` **等于没注** ⇒ 落回公开源。
#     · `FLEET_REF="${ZERG_UPDATE_REF:-main}"`     ⇒ 缺省 `main`（非空）⇒ 只要求「被注入且非空」。
#   「恒非空」（只对 REMOTE 这一格）= 字面量（值里不含 `$`）**或**带非空兜底的 `${VAR:-<默认>}` /
#   `${VAR:=…}`；纯展开 `${VAR}` / `$VAR` ⇒ 判红（变量未设时是空串）。
#   ★ 命中即**逐行点名**（件:行 ＋ 现行文本）＋ 给**修法**（照远程步同形补取源三键）。
#
# 退码（三档）：
#   0 = 本机步已显式注入 REMOTE/REF 且恒非空（判到了 · 绿）
#   1 = 命中（缺注入 / 值为空 / 无兜底 ⇒ 会落回内置公开默认）
#   2 = **不给结论**：件读不到 / 本机步锚 0 命中或多命中（结构已变 ⇒ ✗ 不静默绿、✗ 不猜）
#
# 用法：
#   check-upgrade-local-source.sh [--root <仓根>] [--script <升级器件路径>] [--self-test] [--help]
#   · `--root`   仓根（缺省 = 从 cwd 上溯找含 `core/internal/version/version.go` 的目录，找不到回落 cwd）
#   · `--script` 直接指定升级器件（**两态夹具**用：拿仓外副本跑，✗ 不动仓内件）
#   · `--self-test` 合成夹具（成对负控 · 全在 mktemp 建的临时根里，跑完自回收）
#
# 自指检查（逐形态真判）：
#   ① 本件在**自己**的扫描面内？——**否**：本判据只读**一个**件（升级器），✗ 不遍历任何目录。
#   ② 落在「`.sh` 门面清册」（`scripts/gates/real-gates.sh` 的 SH_TABLE / SH_GATES）面内？——**是**
#      ⇒ 同批登记；class = `self`（本件含 `--self-test` 字面 · 棘轮②可核）。
#   ③ 落在门①（`check-gate-coverage`）候选面内 ⇒ 同批**挂进步骤表**（`precommit-gates.sh` 的 gates
#      scope 里 `add_step` **命令位点名**本判据名）⇒ 走 ① 档 in_steps，✗ 不蹭基线棘轮、✗ 不占第二档白名单。
#   ④ 本件「名以 `check-` 开头」⇒ 落门③（`check-wired-scripts`）**断言 A**（门脚本必须被闸命令位调用）
#      ⇒ 同上**必须真接线**（同批 done，见 ③）。
#   ⑤ 本件正文 ✗ 不写私有绝对路径字面量；逐行取数全走 bash 内建字符串匹配（✗ 不借外部逐行取数工具形态）。
#
# 未覆盖面（✗ 不声称）：
#   ① 只判**静态注入**，✗ 不判运行期真实取值（那要真跑换装；运行期两态实证见本单报告第 3 节）。
#   ② ✗ 不判**远程步**（`ZERG_UPDATE_ROLE=node`）：远程步的 REMOTE 是**条件注入**（该机有本地裸仓才注，
#      否则响亮告警并回落到该机自己的 origin），口径与「本机必须不落公开源」不同 ⇒ 本判据只管本机步。
#   ③ 值里带空格的形态不在支持面内：现读取值无空格；若命中 ⇒ 判「结构变」退 2 提醒人工核。
set -u

PROG="check-upgrade-local-source.sh"
REL_DEFAULT="scripts/build/zerg-upgrade.sh"
ANCHOR="ZERG_UPDATE_ROLE=controller"
K_REMOTE="ZERG_UPDATE_REMOTE="
K_REF="ZERG_UPDATE_REF="
ROOT_ANCHOR="core/internal/version/version.go"

rc_ok=0
rc_fail=1
rc_blocked=2

usage() {
  printf '%s\n' \
    "用法：${PROG} [--root <仓根>] [--script <升级器件路径>] [--self-test] [--help]" \
    "判据：升级器「本机步」（锚 ${ANCHOR}）必须显式注入 REMOTE / REF（REMOTE 还须恒非空）。" \
    "退码：0 绿 · 1 红（缺注入 / 值为空 / 无兜底 ⇒ 会落回内置公开默认）· 2 不给结论（读不到件 / 锚 0 或 多命中）。"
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

# ── 取值：从一行里抠 <KEY><值> 的值段（引号感知：单/双引号取到配对引号；裸值取到空白）──
extract_value() {
  local line="$1" key="$2" rest
  case "${line}" in
    *"${key}"*) : ;;
    *) return 1 ;;
  esac
  rest="${line#*"${key}"}"
  case "${rest}" in
    \"*) rest="${rest#\"}"; printf '%s' "${rest%%\"*}" ;;
    \'*) rest="${rest#\'}"; printf '%s' "${rest%%\'*}" ;;
    *)   printf '%s' "${rest%%[[:space:]]*}" ;;
  esac
  return 0
}

# ── 「恒非空」判定：字面量 或 带非空兜底的展开；无兜底的展开 ⇒ ✗（可为空 ⇒ 等于没注）──────
value_always_nonempty() {
  local v="$1" d
  [ -n "${v}" ] || return 1
  case "${v}" in
    *':-'*|*':='*)
      case "${v}" in
        *':-'*) d="${v#*:-}" ;;
        *)      d="${v#*:=}" ;;
      esac
      case "${v}" in
        *':-'*) d="${v#*:-}" ;;
      esac
      d="${d%%\}*}"
      d="${d%\"}"
      d="${d%\'}"
      [ -n "${d}" ] || return 1
      return 0
      ;;
  esac
  case "${v}" in
    *'$'*) return 1 ;;
  esac
  return 0
}

# ── 主判据（$1 = 升级器件绝对路径）──────────────────────────────────────────
judge_file() {
  local f="$1" n=0 hits=0 anchor_line="" anchor_no=0
  local line stripped remote_val="" ref_val="" bad=0

  if [ ! -f "${f}" ]; then
    printf '⛔ 不给结论（rc=%d）：升级器件不在盘：%s\n' "${rc_blocked}" "${f}"
    printf '%s\n' '   ⇒ 仓根/`--script` 可能给错（本判据只读这一个件）'
    return "${rc_blocked}"
  fi
  if [ ! -r "${f}" ]; then
    printf '⛔ 不给结论（rc=%d）：升级器件读不到：%s\n' "${rc_blocked}" "${f}"
    return "${rc_blocked}"
  fi

  while IFS= read -r line || [ -n "${line}" ]; do
    n=$((n + 1))
    stripped="${line#"${line%%[![:space:]]*}"}"
    case "${stripped}" in
      '#'*) continue ;;
    esac
    case "${line}" in
      *"${ANCHOR}"*)
        hits=$((hits + 1))
        if [ "${anchor_no}" -eq 0 ]; then anchor_line="${line}"; anchor_no="${n}"; fi
        ;;
    esac
  done < "${f}"

  if [ "${hits}" -eq 0 ]; then
    printf '⛔ 不给结论（rc=%d）：在 %s 里找不到**本机步**锚 %s（0 命中）\n' "${rc_blocked}" "${f}" "${ANCHOR}"
    printf '%s\n' '   ⇒ 结构已变（本判据认的锚不在件里）⇒ ✗ 不静默判绿；请人工核「本机步」现在长什么样，并同批更新本判据'
    return "${rc_blocked}"
  fi
  if [ "${hits}" -gt 1 ]; then
    printf '⛔ 不给结论（rc=%d）：本机步锚 %s 在 %s 里命中 %d 行（>1 ⇒ 歧义）\n' "${rc_blocked}" "${ANCHOR}" "${f}" "${hits}"
    printf '%s\n' '   ⇒ ✗ 不猜哪一行是本机步；请人工核并同批收窄本判据的锚'
    return "${rc_blocked}"
  fi

  if ! remote_val="$(extract_value "${anchor_line}" "${K_REMOTE}")"; then
    printf '✗ 红（rc=%d）：本机步**没有注入** %s\n' "${rc_fail}" "${K_REMOTE}"
    printf '   件:行 = %s:%d\n' "${f}" "${anchor_no}"
    printf '   现行  = %s\n' "${anchor_line:0:400}"
    printf '%s\n' '   修法  = 本机步按**远程步同形**补注取源三键（至少 REMOTE/REF），例如：'
    printf '%s\n' '           ZERG_UPDATE_REPO="$l_root" ZERG_UPDATE_REF="$FLEET_REF" ZERG_UPDATE_REMOTE="${FLEET_REMOTE:-$l_root}"'
    printf '%s\n' '           ★ REMOTE 缺省必须钉到**本机仓根**（不联网、不取公网）：只注空值的 FLEET_REMOTE 等于没注 ⇒ 仍落公开源'
    bad=1
  elif ! value_always_nonempty "${remote_val}"; then
    printf '✗ 红（rc=%d）：本机步的 %s 值**不能保证非空**（现读 %s）\n' "${rc_fail}" "${K_REMOTE}" "${remote_val}"
    printf '   件:行 = %s:%d\n' "${f}" "${anchor_no}"
    printf '%s\n' '   修法  = 给非空兜底（无兜底的展开在变量未设时是空串 ⇒ 等于没注 ⇒ 落回内置公开源），例如：'
    printf '%s\n' '           ZERG_UPDATE_REMOTE="${FLEET_REMOTE:-$l_root}"'
    bad=1
  fi
  if ! ref_val="$(extract_value "${anchor_line}" "${K_REF}")"; then
    printf '✗ 红（rc=%d）：本机步**没有注入** %s\n' "${rc_fail}" "${K_REF}"
    printf '   件:行 = %s:%d\n' "${f}" "${anchor_no}"
    printf '%s\n' '   修法  = 本机步按远程步同形补注 ZERG_UPDATE_REF（取机群目标 ref，如 ${FLEET_REF}）'
    bad=1
  elif [ -z "${ref_val}" ]; then
    printf '✗ 红（rc=%d）：本机步的 %s 是**空值**（现读 %s）\n' "${rc_fail}" "${K_REF}" "${ref_val}"
    printf '   件:行 = %s:%d\n' "${f}" "${anchor_no}"
    printf '%s\n' '   修法  = 注机群 ref（FLEET_REF 缺省 `main`·非空），如 ZERG_UPDATE_REF="$FLEET_REF"'
    bad=1
  fi

  if [ "${bad}" -ne 0 ]; then
    printf '⇒ 命中（rc=%d）：本机步取源缺格 ⇒ CLI 会落回内置公开默认（DefaultPublicRepoURL）⇒ 主控可能被换成公开旧版\n' "${rc_fail}"
    return "${rc_fail}"
  fi

  printf '✓ 绿（rc=%d）：本机步已显式注入取源（%s %s · %s %s）\n' "${rc_ok}" "${K_REMOTE}" "${remote_val}" "${K_REF}" "${ref_val}"
  printf '   件:行 = %s:%d\n' "${f}" "${anchor_no}"
  return "${rc_ok}"
}

# ── 自检：合成夹具（成对负控 · 全在 mktemp 建的临时根里 · 跑完自回收）───────────────
selftest() {
  local tmp ok good bad_missing bad_empty bad_novar bad_refempty bad_anchor rc
  ok=1
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/cupls-selftest-XXXXXX")" || { printf '%s\n' '✗ 自检：临时根建不起来'; return 2; }
  good="${tmp}/good.sh"
  bad_missing="${tmp}/bad-missing.sh"
  bad_empty="${tmp}/bad-empty.sh"
  bad_novar="${tmp}/bad-novar.sh"
  bad_refempty="${tmp}/bad-refempty.sh"
  bad_anchor="${tmp}/bad-anchor.sh"

  {
    printf '%s\n' 'some_other_line=1'
    printf '%s\n' 'lout="$(ZERG_BUILD_TIME="$BUILD_TIME" ZERG_UPDATE_ROLE=controller ZERG_UPDATE_REPO="$l_root" ZERG_UPDATE_REF="$FLEET_REF" ZERG_UPDATE_REMOTE="${FLEET_REMOTE:-$l_root}" sh -c "$lcmd" 2>&1)" || lrc=$?'
  } > "${good}"
  {
    printf '%s\n' '# 注释里提一下 ZERG_UPDATE_REMOTE= 不算（本判据剥注释）'
    printf '%s\n' 'lout="$(ZERG_BUILD_TIME="$BUILD_TIME" ZERG_UPDATE_ROLE=controller sh -c "$lcmd" 2>&1)" || lrc=$?'
  } > "${bad_missing}"
  printf '%s\n' 'lout="$(ZERG_UPDATE_ROLE=controller ZERG_UPDATE_REF="$FLEET_REF" ZERG_UPDATE_REMOTE="" sh -c "$lcmd" 2>&1)" || lrc=$?' > "${bad_empty}"
  printf '%s\n' 'lout="$(ZERG_UPDATE_ROLE=controller ZERG_UPDATE_REF="$FLEET_REF" ZERG_UPDATE_REMOTE="$FLEET_REMOTE" sh -c "$lcmd" 2>&1)" || lrc=$?' > "${bad_novar}"
  printf '%s\n' 'lout="$(ZERG_UPDATE_ROLE=controller ZERG_UPDATE_REF="" ZERG_UPDATE_REMOTE="${FLEET_REMOTE:-$l_root}" sh -c "$lcmd" 2>&1)" || lrc=$?' > "${bad_refempty}"
  printf '%s\n' 'lout="$(ZERG_UPDATE_ROLE=node sh -c "$lcmd" 2>&1)" || lrc=$?' > "${bad_anchor}"

  judge_file "${good}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 0 ]; then printf '%s\n' '  ✓ ① 正控（已注入 REMOTE/REF）⇒ rc=0'; else printf '  ✗ ① 正控该绿没绿（rc=%d）\n' "${rc}"; ok=0; fi
  judge_file "${bad_missing}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 1 ]; then printf '%s\n' '  ✓ ② 负控（缺 REMOTE/REF · 即改前原形）⇒ rc=1'; else printf '  ✗ ② 负控该红没红（rc=%d）\n' "${rc}"; ok=0; fi
  if judge_file "${bad_missing}" 2>&1 | grep -q "${bad_missing}:2"; then printf '%s\n' '  ✓ ②b 且点名 件:行（:2）'; else printf '%s\n' '  ✗ ②b 没点名 件:行'; ok=0; fi
  judge_file "${bad_empty}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 1 ]; then printf '%s\n' '  ✓ ③ 负控（REMOTE 给空串）⇒ rc=1'; else printf '  ✗ ③ 该红没红（rc=%d）\n' "${rc}"; ok=0; fi
  judge_file "${bad_novar}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 1 ]; then printf '%s\n' '  ✓ ④ 负控（REMOTE 无兜底展开 ⇒ 可为空）⇒ rc=1'; else printf '  ✗ ④ 该红没红（rc=%d）\n' "${rc}"; ok=0; fi
  judge_file "${bad_refempty}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 1 ]; then printf '%s\n' '  ✓ ④b 负控（REF 给空字面）⇒ rc=1'; else printf '  ✗ ④b 该红没红（rc=%d）\n' "${rc}"; ok=0; fi
  judge_file "${bad_anchor}" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 2 ]; then printf '%s\n' '  ✓ ⑤ 负控（本机步锚 0 命中 ⇒ 结构变）⇒ rc=2'; else printf '  ✗ ⑤ 该 rc=2 没到（rc=%d）\n' "${rc}"; ok=0; fi
  judge_file "${tmp}/not-there.sh" > /dev/null 2>&1; rc=$?
  if [ "${rc}" -eq 2 ]; then printf '%s\n' '  ✓ ⑥ 负控（件不在盘）⇒ rc=2'; else printf '  ✗ ⑥ 该 rc=2 没到（rc=%d）\n' "${rc}"; ok=0; fi

  rm -rf "${tmp}"
  if [ "${ok}" -eq 1 ]; then printf '%s\n' '自检 PASS（7 格）'; return 0; fi
  printf '%s\n' '自检 FAIL（7 格）'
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
