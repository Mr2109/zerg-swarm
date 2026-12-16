#!/usr/bin/env bash
# refresh-docs-selftest.sh —— refresh-docs.sh 的两态自检（脏树必须点名拒跑 / 净树放行）
#
# 只测「① 净树判定」那一段（--check-only），不跑 make build：秒级、可反复跑。
# 真正的编译/emit/check 由人工在净树上真跑（本脚本不代替）。
set -uo pipefail
cd "$(dirname "$0")/../.." || { echo "✗ 定位不到仓根" >&2; exit 2; }
S=scripts/gates/refresh-docs.sh
[ -x "$S" ] || { echo "✗ 缺 ${S}（或不可执行）" >&2; exit 2; }

# --dry-run：只出计划件（零副作用 —— 不造脏树、不跑自检、不改任何件）
if [ "${1:-}" = "--dry-run" ]; then
  echo "（--dry-run：只出计划件 · 零副作用）将跑两态自检："
  echo "  ① 脏树 ⇒ refresh-docs.sh --check-only 必须 rc=2 且点名"
  echo "  ② 净树 ⇒ 必须 rc=0"
  exit 0
fi

fail=0

# ── ① 脏树：造一个未跟踪件 ⇒ 必须 rc=2 且点名 ──
DIRT=".__refresh_docs_selftest__"
: > "$DIRT"
out="$(bash "$S" --check-only 2>&1)"; rc=$?
rm -f "$DIRT"
if [ "$rc" -eq 2 ] && printf '%s' "$out" | grep -q "$DIRT"; then
  echo "✓ ① 脏树被拒（rc=2 且点名 ${DIRT}）"
else
  echo "✗ ① 脏树未被拒：rc=$rc" >&2
  printf '%s\n' "$out" | head -5 | sed 's/^/    /' >&2
  fail=1
fi

# ── ② 净树：必须 rc=0 ──
out="$(bash "$S" --check-only 2>&1)"; rc=$?
if [ "$rc" -eq 0 ]; then
  echo "✓ ② 净树放行（rc=0）"
else
  echo "✗ ② 净树被拒：rc=$rc" >&2
  printf '%s\n' "$out" | head -5 | sed 's/^/    /' >&2
  fail=1
fi

if [ "$fail" -ne 0 ]; then
  echo "⇒ 自检失败" >&2
  exit 1
fi
echo "⇒ 自检通过（两态都对）"
