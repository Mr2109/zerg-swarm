#!/usr/bin/env bash
# 评测层探针运行脚本
#  模式一（--compare）：在 <改前仓>/<改后仓> 两侧各跑一次 gate check，比对退码判色
#  模式二（默认）：逐探针运行
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "${here}/.." && pwd)"

echo "[evals] root=${root}"
echo "[evals] probe dir=${here}"

if [[ ! -d "${root}/evals" ]]; then
  echo "[evals] ERROR: 探测目录缺失" >&2
  exit 1
fi

# 默认挂链的 gate（首条 = check-judge-registry）
DEFAULT_GATE="check-judge-registry"

# ── 模式一：--compare <改前仓> <改后仓> [gate] ──
if [[ "${1:-}" == "--compare" ]]; then
  before="${2:-}"
  after="${3:-}"
  gate="${4:-${DEFAULT_GATE}}"

  # ★ P0-6（2026-11-21）：不给参数时**自动造改前副本**（git worktree 指向 HEAD），
  #   after 缺省 = 当前仓。这样 `bash evals/run.sh --compare` 单条就能跑，
  #   判据不再是「必须人工编两个仓路径」（那等于把评测层锁在会用的人手里）。
  cleanup_wt=""
  if [[ -z "${before}" ]]; then
    if ! git -C "${root}" rev-parse --git-dir >/dev/null 2>&1; then
      echo "[evals:compare] ERROR: 当前目录不是 git 仓，且没给 <改前仓>" >&2
      exit 1
    fi
    before="$(mktemp -d)/before"
    rm -rf "${before}"
    git -C "${root}" worktree add --detach "${before}" HEAD >/dev/null 2>&1 || {
      echo "[evals:compare] ERROR: 造改前副本失败（git worktree add）" >&2
      exit 1
    }
    cleanup_wt="${before}"
    trap '[[ -n "${cleanup_wt}" ]] && git -C "'"${root}"'" worktree remove --force "'"${cleanup_wt}"'" >/dev/null 2>&1 || true' EXIT
    echo "[evals:compare] 未给改前仓 ⇒ 自动用 HEAD 副本：${before}"
  fi
  [[ -z "${after}" ]] && after="${root}"

  echo "[evals:compare] before=${before} after=${after} gate=${gate}"

  rc_before=1
  rc_after=1
  set +e
  ( cd "${before}" && zerg gate check "${gate}" --check ) >/dev/null 2>&1
  rc_before=$?
  ( cd "${after}" && zerg gate check "${gate}" --check ) >/dev/null 2>&1
  rc_after=$?
  set -e

  echo "[evals:compare] rc(before)=${rc_before} rc(after)=${rc_after}"

  if [[ "${rc_before}" -eq "${rc_after}" ]]; then
    echo "[evals:compare] 两侧退码相同（${rc_before}）⇒ 本次改动未改变 ${gate} 判色"
    exit 0
  fi

  echo "[evals:compare] 两侧退码不同：before=${rc_before} → after=${rc_after}"
  if [[ "${rc_before}" -ne 0 && "${rc_after}" -eq 0 ]]; then
    echo "[evals:compare] PASS：${gate} 由红转绿（修复）"
  else
    echo "[evals:compare] NOTE：${gate} 由 ${rc_before} → ${rc_after}"
  fi
  exit 0
fi

# ── 模式二：逐探针运行 ──
rc=0
for probe in "${here}"/probe-*.sh; do
  [[ -e "${probe}" ]] || continue
  echo "[evals] run ${probe##*/}"
  bash "${probe}" || rc=1
done

exit "${rc}"

