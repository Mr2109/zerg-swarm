#!/usr/bin/env bash
# check-build-cocoon-optin.sh —— 判据：仓外虫茧（圆桌派｜文档）是**可选档**，默认 `make build` 不被兄弟仓拖死；
# 自举档 `--only-cli` 能把记录 `build-info.json` 同步到本趟。缺口 `GAP-20261025-01`。
#
# 病（原文）：`ui/Cargo.toml` 把 `zerg-roundtable`（兄弟仓 `zerg-cocoon/圆桌派`）列进 default features ⇒
#   兄弟仓在途改动（5 个 Rust 编译错）把整仓 `make build` 拖成 rc=1；`--only-cli` 又被记录件的
#   commit 校验拒 ⇒ 自举路堵死。治法（方案 A）= 茧从 default 摘到显式档 `cocoons`，默认档不编茧；
#   比不过/缺仓时**出声**（✗ 静默），`--with-cocoons` 缺仓则 fail-closed；另给 `--only-cli`
#   一枚显式 `--sync-build-info` 前移记录件。
#
# 五相（缺一即红 · 每相独立打印读数）：
#   甲 真清单   : `ui/Cargo.toml` 的 `default` 为空、茧只挂 `cocoons` 汇总档、两条 path 依赖 `optional`
#   乙 构建器   : usage 列 `--with-cocoons`；默认档**不**拼 `--features cocoons`（该 append 在 withCocoons 支里）；
#                 缺兄弟仓**出声**（「已跳过可选特性 cocoons」）；`--with-cocoons` 缺仓 fail-closed（rc=2）
#   丙 依赖图   : 真 cargo（离线）现读 —— 默认图里**没有** zerg-roundtable / zerg-cocoon-docs；
#                 `--features cocoons` 时两枚都在（区分度：证丙不是「什么都绿」）
#   丁 自举档   : `zerg build all --only cli --dry-run` rc=0 且**不**动记录；
#                 加 `--sync-build-info` ⇒ rc=0 且计划件明写记录面（`build-info.json` 前移 + 语义边界）
#   戊 构件用例 : 真跑 `go test ./cmd/zerg-build-all -run 'Cocoon'` —— 决策四档逐格（默认档不出声即红）
#
# 退码：0 五相全绿 · 1 有红 · 2 前置件不对/读数取不到（**不给结论**，✗ 静默跳过）
# 用法：bash scripts/gates/check-build-cocoon-optin.sh [--root <仓根>] [--self-test]
#       `--self-test`：用临时副本做 5 条成对负控（真清单被改回含茧 / usage 摘旗标 / 默认档拼茧 /
#       缺仓不出声 ⇒ 逐条红；原样副本 ⇒ 绿）。零副作用（只写 mktemp 目录）。
set -uo pipefail

ROOT=""
SELFTEST=0
while [ $# -gt 0 ]; do
  case "$1" in
    --root) ROOT="${2:-}"; shift 2 ;;
    --self-test|--selftest) SELFTEST=1; shift ;;
    -h|--help) sed -n '2,/^set -uo pipefail/p' "$0" | sed '$d'; exit 0 ;;
    *) echo "✗ 未知参数：$1（可：--root <仓根> · --self-test）" >&2; exit 2 ;;
  esac
done
if [ -z "${ROOT}" ]; then
  ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." 2>/dev/null && pwd || true)"
  # 仓根上溯兜底（脚本被拷到仓外调试时仍能定位真仓：以 `ui/Cargo.toml` 为标记）
  if [ ! -f "${ROOT}/ui/Cargo.toml" ]; then
    ROOT="$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel 2>/dev/null || true)"
  fi
fi
[ -d "${ROOT}" ] || { echo "✗ 仓根不在：${ROOT:-（空）}" >&2; exit 2; }

MANIFEST_REL="ui/Cargo.toml"
BUILDER_REL="scripts/build/cmd/zerg-build-all/main.go"

red=0
ok()   { echo "  PASS $1"; }
bad()  { echo "  ✗ 红 $1"; red=$((red + 1)); }
note() { echo "    $1"; }
need() { # <文件> <相名>：前置件不在 ⇒ rc=2（不给结论）
  [ -f "$1" ] || { echo "✗ 前置件不在：$1（相 ${2} 判不了 ⇒ 不给结论）" >&2; exit 2; }
}

# ── 甲 + 乙：静态两相（--root 可换根 ⇒ 自检可拿临时副本当靶）──────────────────────
check_static() { # <根> → 0 全绿 / 1 有红
  local root="$1" mf="$1/${MANIFEST_REL}" bd="$1/${BUILDER_REL}" fails=0
  [ -f "${mf}" ] || { echo "  ✗ 红 甲 前置件不在：${mf}"; return 1; }
  [ -f "${bd}" ] || { echo "  ✗ 红 乙 前置件不在：${bd}"; return 1; }

  # 甲① default 必须是空表（✗ 只「不含某茧」—— 白名单式 default 迟早再被塞）
  if grep -Eq '^[[:space:]]*default[[:space:]]*=[[:space:]]*\[[[:space:]]*\][[:space:]]*$' "${mf}"; then
    ok "甲① default 为空表（茧不进默认档）"
  else
    echo "  ✗ 红 甲① ui/Cargo.toml 的 default 不是空表（茧又被塞回默认档 ⇒ make build 重被兄弟仓拖死）"
    grep -n '^[[:space:]]*default' "${mf}" | sed 's/^/      现值: /'
    fails=$((fails + 1))
  fi
  # 甲② 汇总档必须一键装两枚（否则完整构建没有入口）
  if grep -Eq '^[[:space:]]*cocoons[[:space:]]*=[[:space:]]*\[[[:space:]]*"zerg-roundtable"[[:space:]]*,[[:space:]]*"zerg-cocoon-docs"[[:space:]]*\][[:space:]]*$' "${mf}"; then
    ok "甲② cocoons 汇总档装齐两枚（圆桌派｜文档）"
  else
    echo "  ✗ 红 甲② 缺 cocoons 汇总档（或没装齐两枚）⇒ 完整构建（make build-full）没有一键入口"
    fails=$((fails + 1))
  fi
  # 甲③ 两条 path 依赖必须 optional（硬依赖 ⇒ 缺仓直接编不过）
  local dep
  for dep in zerg-roundtable zerg-cocoon-docs; do
    if grep -Eq "^[[:space:]]*${dep}[[:space:]]*=[[:space:]]*\{.*path[[:space:]]*=.*optional[[:space:]]*=[[:space:]]*true" "${mf}"; then
      ok "甲③ ${dep} 是 optional path 依赖"
    else
      echo "  ✗ 红 甲③ ${dep} 不是 optional（缺兄弟仓/编不过 ⇒ 直接拖死 make build）"
      fails=$((fails + 1))
    fi
  done

  # 乙① usage 必须列 --with-cocoons（藏起来的开关等于没有）
  if [ "$(grep -c -- '--with-cocoons' "${bd}")" -ge 2 ]; then
    ok "乙① usage 列出 --with-cocoons（旗标可发现）"
  else
    echo "  ✗ 红 乙① usage 没列 --with-cocoons（完整构建的开关不可发现）"
    fails=$((fails + 1))
  fi
  # 乙② 默认档不拼茧：append 必须在 withCocoons 支里（-B3 覆盖 `if withCocoons {` 与赋值行）
  if grep -B3 -- '"--features", "cocoons"' "${bd}" | grep -q 'if withCocoons {'; then
    ok "乙② --features cocoons 只在 withCocoons 支里拼（默认档不编茧）"
  else
    echo "  ✗ 红 乙② --features cocoons 不在 withCocoons 支里（默认档会把茧编进去 ⇒ 兄弟仓好坏又上关键路径）"
    fails=$((fails + 1))
  fi
  # 乙③ 缺仓要出声（✗ 静默跳过）
  if grep -q '已跳过可选特性 cocoons' "${bd}"; then
    ok "乙③ 缺兄弟仓时出声（「已跳过可选特性 cocoons」）"
  else
    echo "  ✗ 红 乙③ 缺兄弟仓没有出声（静默跳过 ⇒ 下一个人分不清「没编」与「编了没装」）"
    fails=$((fails + 1))
  fi
  # 乙④ --with-cocoons 缺仓 fail-closed：点名 + rc=2（✗ 降级成瘦件＝假绿）
  if grep -A4 '要装虫茧，但仓外兄弟仓不在盘' "${bd}" | grep -q 'return 2'; then
    ok "乙④ --with-cocoons 缺仓 fail-closed（点名缺哪枚 · rc=2）"
  else
    echo "  ✗ 红 乙④ --with-cocoons 缺仓没有 fail-closed（rc≠2 ⇒ 降级成功＝以为编了茧其实没编）"
    fails=$((fails + 1))
  fi

  # 乙⑤ 文档茧自带服务（cocoon-docs-service）也只在显式茧档编：决策走 cocoonDocsPlan，默认档守卫在函数里
  if grep -q 'cocoonDocsPlan(withCocoons' "${bd}" && grep -A2 'func cocoonDocsPlan' "${bd}" | grep -q '!withCocoons'; then
    ok "乙⑤ cocoon-docs-service 只在 --with-cocoons 档编（cocoonDocsPlan 默认档守卫在位 · 跳过必出声）"
  else
    echo "  ✗ 红 乙⑤ 默认档仍会编 cocoon-docs-service（兄弟仓 Go 服务编不过 ⇒ 照样拖死 make build；或没了默认档守卫）"
    fails=$((fails + 1))
  fi
  # 乙⑥ 显式档下茧件编不过 ⇒ rc 原样传出（fail-closed · 不降级）
  if grep -A5 'cocoon-docs-service（独立仓 · --with-cocoons 档）' "${bd}" | grep -q 'return rc'; then
    ok "乙⑥ --with-cocoons 档下茧件编不过 ⇒ fail-closed（rc 原样传出）"
  else
    echo "  ✗ 红 乙⑥ --with-cocoons 档下茧件编不过没有 fail-closed（降级＝假绿）"
    fails=$((fails + 1))
  fi

  [ "${fails}" -eq 0 ]
}

# ── 自检：5 条成对负控（原样 ⇒ 绿；改坏 ⇒ 逐条红）────────────────────────────────
selftest() {
  local real_mf="${ROOT}/${MANIFEST_REL}" real_bd="${ROOT}/${BUILDER_REL}" tmp fails=0
  [ -f "${real_mf}" ] && [ -f "${real_bd}" ] || { echo "✗ 自检前置件不在（${real_mf} / ${real_bd}）" >&2; exit 2; }
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/cocoon-optin-selftest.XXXXXX")"
  # shellcheck disable=SC2064
  trap "rm -rf '${tmp}'" EXIT
  mk() { # <名> → 造一棵只含两件的假仓根
    local d="${tmp}/$1"
    mkdir -p "${d}/ui" "${d}/scripts/build/cmd/zerg-build-all"
    cp "${real_mf}" "${d}/${MANIFEST_REL}"
    cp "${real_bd}" "${d}/${BUILDER_REL}"
    echo "${d}"
  }
  chk() { # <名> <期望 rc> <假根>
    if check_static "$3" >/dev/null 2>&1; then got=0; else got=1; fi
    if [ "${got}" = "$2" ]; then
      echo "  PASS 自检 $1（静态相 rc=${got}）"
    else
      echo "  ✗ 红 自检 $1（期望 rc=$2 · 实得 rc=${got}）"
      fails=$((fails + 1))
    fi
  }
  local d
  d="$(mk pristine)";   chk "原样副本 = 绿（正控）" 0 "${d}"
  d="$(mk m1)"; sed -i.bak 's/^default = \[\]/default = ["zerg-roundtable"]/' "${d}/${MANIFEST_REL}"; chk "default 塞回茧 = 红" 1 "${d}"
  d="$(mk m2)"; sed -i.bak 's/^cocoons = \["zerg-roundtable", "zerg-cocoon-docs"\]/cocoons = ["zerg-roundtable"]/' "${d}/${MANIFEST_REL}"; chk "汇总档丢一枚 = 红" 1 "${d}"
  d="$(mk m3)"; sed -i.bak 's/"--features", "cocoons"/"--features", "cocoons-only"/' "${d}/${BUILDER_REL}"; chk "默认档拼茧的写法变味 = 红" 1 "${d}"
  d="$(mk m4)"; sed -i.bak '/已跳过可选特性 cocoons/d' "${d}/${BUILDER_REL}"; chk "缺仓不出声 = 红" 1 "${d}"
  d="$(mk m5)"; sed -i.bak 's/--with-cocoons/--cocoons/g' "${d}/${BUILDER_REL}"; chk "usage 摘掉旗标 = 红" 1 "${d}"
  d="$(mk m6)"; sed -i.bak '/cocoonDocsPlan(withCocoons/d' "${d}/${BUILDER_REL}"; chk "文档茧服务决策没接上 = 红" 1 "${d}"
  d="$(mk m7)"; sed -i.bak 's/case !withCocoons:/case false:/' "${d}/${BUILDER_REL}"; chk "文档茧服务失去默认档守卫 = 红" 1 "${d}"
  if [ "${fails}" -eq 0 ]; then echo "自检结论：过（8 条成对负控全中）"; return 0; fi
  echo "自检结论：不过（${fails} 条）"; return 1
}

if [ "${SELFTEST}" -eq 1 ]; then
  selftest; exit $?
fi

echo "判据 check-build-cocoon-optin（缺口 GAP-20261025-01 · 仓根 ${ROOT}）"
echo "── 甲/乙 静态两相（真清单 + 构建器旗标面）──"
check_static "${ROOT}" || red=$((red + 1))

echo "── 丙 依赖图（真 cargo · 离线 · 默认档不该看见茧）──"
if ! command -v cargo >/dev/null 2>&1; then
  echo "✗ 本机没有 cargo ⇒ 丙 判不了（不给结论，✗ 静默绿）" >&2; exit 2
fi
tree_def="$(cd "${ROOT}/ui" && cargo tree -p zerg-ui --offline -e normal --depth 2 2>&1)"
rc_tree=$?
if [ "${rc_tree}" -ne 0 ]; then
  echo "✗ cargo tree（默认档）跑不起来 rc=${rc_tree} ⇒ 不给结论" >&2
  printf '%s\n' "${tree_def}" | tail -5 >&2
  exit 2
fi
if printf '%s\n' "${tree_def}" | grep -Eq 'zerg-roundtable|zerg-cocoon-docs'; then
  bad "丙① 默认依赖图里**有**茧（兄弟仓又上关键路径了）"
  printf '%s\n' "${tree_def}" | grep -E 'zerg-roundtable|zerg-cocoon-docs' | sed 's/^/      现值: /'
else
  ok "丙① 默认依赖图里没有 zerg-roundtable / zerg-cocoon-docs（本趟不编茧）"
fi
tree_coc="$(cd "${ROOT}/ui" && cargo tree -p zerg-ui --offline -e normal --depth 1 --features cocoons 2>&1)"
if printf '%s\n' "${tree_coc}" | grep -q 'zerg-roundtable' && printf '%s\n' "${tree_coc}" | grep -q 'zerg-cocoon-docs'; then
  ok "丙② --features cocoons 时两枚都在（区分度：丙① 不是「什么都绿」）"
else
  bad "丙② --features cocoons 时装不进两枚（显式档坏了 ⇒ 完整构建名存实亡）"
  printf '%s\n' "${tree_coc}" | tail -5 | sed 's/^/      现值: /'
fi

echo "── 丁 自举档：--only-cli 与记录件（build-info）──"
ZERG="${ROOT}/bin/zerg"
[ -x "${ZERG}" ] || { echo "✗ 前置件不在/不可执行：${ZERG} ⇒ 丁 判不了（不给结论）" >&2; exit 2; }
plain="$("${ZERG}" build all --only cli --dry-run 2>&1)"; rc_plain=$?
if [ "${rc_plain}" -eq 0 ]; then
  ok "丁① zerg build all --only cli --dry-run rc=0（自举档可走）"
else
  bad "丁① zerg build all --only cli --dry-run rc=${rc_plain}（自举路被堵）"
  printf '%s\n' "${plain}" | tail -5 | sed 's/^/      现值: /'
fi
if printf '%s\n' "${plain}" | grep -q '记录面'; then
  bad "丁② 裸 --only-cli 的计划件竟提「记录面」（原设计：记录一个字节不动）"
else
  ok "丁② 裸 --only-cli 不动记录（计划件无「记录面」）"
fi
sync_out="$("${ZERG}" build all --only cli --sync-build-info --dry-run 2>&1)"; rc_sync=$?
if [ "${rc_sync}" -eq 0 ] && printf '%s\n' "${sync_out}" | grep -q 'build-info.json' && printf '%s\n' "${sync_out}" | grep -q '记录面'; then
  ok "丁③ --sync-build-info 接进计划件（记录面单列：build-info.json 前移 + 语义边界）"
else
  bad "丁③ --only-cli --sync-build-info 没接上（rc=${rc_sync}）⇒ build-info 落后时自举路仍只能手工注入"
  printf '%s\n' "${sync_out}" | tail -6 | sed 's/^/      现值: /'
fi
if printf '%s\n' "${sync_out}" | grep -q '一字不动'; then
  ok "丁④ 同步只动记录（commit/version/origin 明写一字不动）"
else
  bad "丁④ 计划件没写「commit/version/origin 一字不动」⇒ 来历面可能被顺手改掉"
fi

echo "── 戊 构件用例（真跑 · 茧决策四档 + 瘦身/旗标/缺仓点名）──"
if ! command -v go >/dev/null 2>&1; then
  echo "✗ 本机没有 go ⇒ 戊 判不了（不给结论）" >&2; exit 2
fi
ut="$(cd "${ROOT}/scripts/build" && go test ./cmd/zerg-build-all -run 'Cocoon' -count=1 2>&1)"; rc_ut=$?
if [ "${rc_ut}" -eq 0 ]; then
  ok "戊① go test ./cmd/zerg-build-all -run 'Cocoon' rc=0（含 TestCocoonDocsPlan 四档 + 负控）"
else
  bad "戊① 构件用例不过（rc=${rc_ut}）⇒ 茧档语义已破"
  printf '%s\n' "${ut}" | tail -6 | sed 's/^/      现值: /'
fi

echo "── 结论 ──"
if [ "${red}" -eq 0 ]; then echo "✓ 绿（rc=0）：茧是可选档 · 默认档不编茧（UI + 文档服务同口径）· 缺仓出声 · --with-cocoons fail-closed · --only-cli 可同步记录"; exit 0; fi
echo "✗ 红（rc=1）：上面 ${red} 相处红（逐条见上）"; exit 1
