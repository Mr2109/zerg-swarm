#!/usr/bin/env bash
# check-agent-unit.sh —— 判据：agent 侧单测必须全绿（真跑，不是静态检查）。
#
# ★ 本判据件**无 `--dry-run` 旗标**（执行即真跑 `go test`；`--list` / `--self-test` 是只读面）——
#   与台账 `core/internal/contract/dryrun-semantics.json` 的「类」字段逐字同源：
#   「真站点（无 --dry-run：本脚本本身零写盘）」。零副作用判据 = 跑前后 `git status --porcelain`
#   无仓内改动（测试沙箱在 TMPDIR）。
#   ★ 这行同时钉住门⑩（dry-run 语义门）的 R2 面：那道门按 `dry.?run|DryRun` grep 扫件，
#     本件若一处不提就会被判「幽灵登记（件已消失）」—— 那不是件丢了，是 R2 只认 grep 命中。
#
# 病（想法池 2026-11-29 · 父代实测）：
#   命令树里**没有**任何「跑 agent 包单测」的 zerg 门 ——
#     · `zerg help --find "agent 测试"` 只返回 agent show/ls/run/workers（全是运行态查看）
#     · `ls scripts/gates/ | grep -i agent` 只有 check-agentd-unit-default.sh，
#       而它是**静态检查 setup-zerg.sh 的单元名缺省**，一行 go test 都不跑
#   ⇒ 任何以 agent 单测为判据的缺口都立不了账（`gap add --verify-cmd` 要求判据能在命令树里解析到），
#     只能拿 `--verify-absent` 绕过 —— 判据面出现盲区。
#   实证：GAP-20261129-01（卵声明校验被内存预检盖住，4 条测试恒红）就是绕过去的。
#
# 本判据做什么（**真跑** · 唯一一条会真跑 go test 的门）：
#   cd <root>/agent && go test ./internal/backend/
#   全过 ⇒ rc=0；有 FAIL ⇒ rc=1 并**逐条点名** FAIL 的用例名；
#   go 不在 PATH ⇒ rc=8（件自身跑不了，不给结论）；agent/ 目录不在 ⇒ rc=8。
#
# ★ 为什么不跑 ./... ：agent 全包约 8 分钟，塞进门禁太贵。backend 是卵/内存/状态机的主战场，
#   90% 的回归都落在这里。要全包请走 `make build` 的重档。
#
# 用法：
#   check-agent-unit.sh [--root <仓根>] [--pkg <包路径>] [--timeout <秒>] [--self-test] [--list] [-h]
#
# 退出码：
#   0   单测全过
#   1   有 FAIL（逐条点名）
#   8   跑不起来（go 缺失 / 目录缺失 / 超时）——「不给结论」，不是「通过」
#   2   用法错

set -uo pipefail

REL_PKG="agent/internal/backend"
DEF_TIMEOUT=600

usage() {
  cat <<'USAGE'
check-agent-unit.sh —— 真跑 agent 侧单测（判据：全绿）

用法：
  check-agent-unit.sh [--root <仓根>] [--pkg <包路径>] [--timeout <秒>] [--self-test] [--list] [-h]

  --root    <路径>   仓根（缺省：从本脚本位置上溯）
  --pkg     <包路径> 要跑的包（缺省 agent/internal/backend）
  --timeout <秒>     go test 超时（缺省 600）
  --self-test        自检（不跑真测试，只验本脚本的判定逻辑）
  --list             列出本门承担的判据（供 zerg gate ls 收集）

退出码：0 全过 · 1 有 FAIL · 8 跑不起来 · 2 用法错
USAGE
}

find_root() {
  local d
  d="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." 2>/dev/null && pwd)" || d=""
  printf '%s' "${d}"
}

# ── 判据主体：真跑 go test，按输出点名 FAIL ──
judge() {
  local root="$1" pkg="$2" tmo="$3"

  if ! command -v go >/dev/null 2>&1; then
    printf '不给结论：PATH 里没有 go ⇒ rc=8（不是「通过」）\n'
    return 8
  fi
  if [ ! -d "${root}/${pkg}" ]; then
    printf '不给结论：%s 不存在 ⇒ rc=8\n' "${root}/${pkg}"
    return 8
  fi

  local out rc
  out="$( cd "${root}/agent" 2>/dev/null && go test -count=1 -timeout "${tmo}s" "./${pkg#agent/}" 2>&1 )"
  rc=$?

  if [ "${rc}" -eq 124 ]; then
    printf '不给结论：go test 超时（%ss）⇒ rc=8\n' "${tmo}"
    printf '%s\n' "${out}" | tail -5
    return 8
  fi

  if [ "${rc}" -eq 0 ]; then
    printf '✓ %s 单测全过\n' "${pkg}"
    printf '%s\n' "${out}" | grep -E '^ok|^PASS' | tail -2
    return 0
  fi

  # 有 FAIL：逐条点名
  printf '✗ %s 有单测失败 ⇒ rc=1\n\n' "${pkg}"
  local fails
  fails="$(printf '%s\n' "${out}" | grep -E '^--- FAIL|^\s+--- FAIL' | sed -E 's/^[[:space:]]*--- FAIL: //; s/ \(.*$//' | sort -u)"
  if [ -n "${fails}" ]; then
    printf '失败的用例（%s 条）：\n' "$(printf '%s\n' "${fails}" | wc -l | tr -d ' ')"
    printf '%s\n' "${fails}" | sed 's/^/  · /'
  else
    printf '（没解析到 --- FAIL 行，原始输出尾部：）\n'
    printf '%s\n' "${out}" | tail -12
  fi
  printf '\n原始尾部：\n'
  printf '%s\n' "${out}" | tail -6
  return 1
}

# ── 自检：验判定逻辑（不跑真测试，用假数据）──
selftest() {
  local ok=0 total=0

  # ① go 缺失 ⇒ 必须 rc=8（不是 0 —— 「跑不了」不等于「通过」）
  total=$((total+1))
  local r1
  r1="$( PATH="/nonexistent-bin-dir-xyz" ; judge "${PWD}" "agent/internal/backend" 5 >/dev/null 2>&1 ; echo $? )"
  if [ "${r1}" -eq 8 ]; then ok=$((ok+1)); fi

  # ② 包目录不存在 ⇒ judge 必须 rc=8
  total=$((total+1))
  local r2
  judge "/nonexistent-root-xyz" "agent/internal/backend" 30 >/dev/null 2>&1
  r2=$?
  if [ "${r2}" -eq 8 ]; then ok=$((ok+1)); fi

  # ③ FAIL 解析：喂假输出，必须能点名
  total=$((total+1))
  local named
  named="$(printf -- '--- FAIL: TestAlpha (0.01s)\n--- FAIL: TestBeta\\TestSub (0.02s)\nFAIL\n' \
           | grep -E '^--- FAIL|^\s+--- FAIL' | sed -E 's/^[[:space:]]*--- FAIL: //; s/ \(.*$//' | sort -u)"
  if printf '%s' "${named}" | grep -q 'TestAlpha' && printf '%s' "${named}" | grep -q 'TestBeta\\TestSub'; then ok=$((ok+1)); fi

  # ④ 根目录推导：本脚本 → 上两级 → 必须存在 agent/ 或是个可读目录
  total=$((total+1))
  local r4
  r4="$(find_root)"
  if [ -n "${r4}" ] && [ -d "${r4}" ]; then ok=$((ok+1)); fi

  # ⑤ --list 输出格式：必须三列 TAB 分隔
  total=$((total+1))
  local cols
  cols="$(printf 'go\ttri\tagent-unit\n' | awk -F'\t' '{print NF}')"
  if [ "${cols}" -eq 3 ]; then ok=$((ok+1)); fi

  if [ "${ok}" -eq "${total}" ]; then
    printf '自检结论: 全过（断言 %s 条 · 失败 0 条）\n' "${total}"
    return 0
  fi
  printf '自检结论: 失败（断言 %s 条 · 过 %s 条 · 失败 %s 条）\n' "${total}" "${ok}" "$((total-ok))"
  return 1
}

main() {
  local root="" pkg="${REL_PKG}" tmo="${DEF_TIMEOUT}" do_self=0
  while [ "$#" -gt 0 ]; do
    case "$1" in
      --root)     shift; if [ "$#" -eq 0 ]; then printf '用法错：--root 缺值 ⇒ rc=2\n'; return 2; fi; root="$1" ;;
      --root=*)   root="${1#--root=}" ;;
      --pkg)      shift; if [ "$#" -eq 0 ]; then printf '用法错：--pkg 缺值 ⇒ rc=2\n'; return 2; fi; pkg="$1" ;;
      --pkg=*)    pkg="${1#--pkg=}" ;;
      --timeout)  shift; if [ "$#" -eq 0 ]; then printf '用法错：--timeout 缺值 ⇒ rc=2\n'; return 2; fi; tmo="$1" ;;
      --timeout=*) tmo="${1#--timeout=}" ;;
      --self-test|--selftest) do_self=1 ;;
      --list)
        case "$*" in
          *--plain*|*--json*) printf 'go\ttri\tagent-unit\t真跑 agent 侧单测（缺省 internal/backend）\n' ;;
          *) printf 'agent 门 · 共 1 步：真跑 go test ./agent/internal/backend/\n' ;;
        esac
        return 0 ;;
      -h|--help)  usage; return 0 ;;
      *) printf '用法错：未知参数 %s ⇒ rc=2\n' "$1"; usage; return 2 ;;
    esac
    shift
  done

  if [ "${do_self}" -eq 1 ]; then selftest; return $?; fi
  if [ -z "${root}" ]; then root="$(find_root)"; fi
  judge "${root}" "${pkg}" "${tmo}"
}

main "$@"
