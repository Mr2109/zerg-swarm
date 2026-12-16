#!/usr/bin/env bash
# refresh-docs.sh —— 净树重编 → 重生公开页 → 复判 → （可选）提交四页
#
# 为什么要有它：`gen-cli-reference --emit` 在**脏树**上只落 dist/pending-docs/，
# 正式页 publish/docs/* 与 docs/*/参考-命令行.md 一个字节都不动 ⇒ 手工要按
# 「提交 → make build → emit → --check → 再提交」五步走，今天在这条路上踩过两次
# （emit 之后又改了矩阵基线却没重 emit ⇒ drift 才被发现）。本脚本把这五步压成一条。
#
# 用法：
#   bash scripts/gates/refresh-docs.sh              # 跑完不提交（页面会留在工作区，供目验）
#   bash scripts/gates/refresh-docs.sh --commit     # 跑完提交那四页
#   bash scripts/gates/refresh-docs.sh --check-only # 只判净树（自检用，秒回）
#
# 退出码：
#   0 净树且编译/emit/--check 全过
#   1 --emit 或 --check 非 0（正式面没对齐）
#   2 树脏（点名哪几件）/ make build 失败 / 工具缺失
set -uo pipefail

cd "$(dirname "$0")/../.." || { echo "✗ 定位不到仓根" >&2; exit 2; }

COMMIT=0
CHECK_ONLY=0
DRY=0
for a in "$@"; do
  case "$a" in
    --commit)     COMMIT=1 ;;
    --check-only) CHECK_ONLY=1 ;;
    --dry-run)    DRY=1 ;;
    *) echo "✗ 未知参数：${a}（只认 --commit / --check-only / --dry-run）" >&2; exit 2 ;;
  esac
done
# --dry-run：只出计划件（零副作用 —— 不写任何页、不提交、不改基线）
if [ "$DRY" = "1" ]; then
  echo "（--dry-run：只出计划件 · 零副作用）将刷新下列文档页并跑门禁刷新链："
  echo "  publish/docs/CLI.zh-CN.md"
  echo "  publish/docs/CLI.en.md"
  echo "  docs/zh/参考-命令行.md"
  echo "  docs/en/参考-命令行.md"
  exit 0
fi

PAGES=(
  "publish/docs/CLI.zh-CN.md"
  "publish/docs/CLI.en.md"
  "docs/zh/参考-命令行.md"
  "docs/en/参考-命令行.md"
)

# ── ① 净树判定（未跟踪件也算脏）──────────────────────────────────────────────
DIRTY="$(git status --porcelain -uall 2>/dev/null)"
if [ -n "$DIRTY" ]; then
  echo "✗ 树脏 —— 先把下面这些提交或挪出仓外，再跑本脚本：" >&2
  printf '%s\n' "$DIRTY" | sed 's/^/    /' >&2
  echo "（脏树上 --emit 只会写 dist/pending-docs/，正式页不会动）" >&2
  exit 2
fi
echo "✓ ① 树净"

if [ "$CHECK_ONLY" -eq 1 ]; then
  echo "⇒ --check-only：到此为止（rc=0）"
  exit 0
fi

# ── ② 编译（含签名）──────────────────────────────────────────────────────────
[ -x ./bin/zerg ] || { echo "✗ 缺 ./bin/zerg" >&2; exit 2; }
echo "── ② make build ──"
if ! make build > /tmp/refresh-docs-build.log 2>&1; then
  echo "✗ make build 失败（日志 /tmp/refresh-docs-build.log 尾 15 行）：" >&2
  tail -15 /tmp/refresh-docs-build.log >&2
  exit 2
fi
echo "✓ ② build"

# ── ③ 重生 ───────────────────────────────────────────────────────────────────
echo "── ③ gen-cli-reference --emit ──"
if ! ./bin/zerg gate check gen-cli-reference --emit; then
  echo "✗ --emit 非 0" >&2
  exit 1
fi

# ── ④ 复判 ───────────────────────────────────────────────────────────────────
echo "── ④ gen-cli-reference --check ──"
if ! ./bin/zerg gate check gen-cli-reference --check; then
  echo "✗ --check 非 0（生成区有漂移）" >&2
  exit 1
fi

# ── ⑤ 读数：四页指纹 + 两个计数 ───────────────────────────────────────────────
echo
echo "── ⑤ 四页 sha256（前 16 位）──"
for p in "${PAGES[@]}"; do
  if [ -f "$p" ]; then
    printf '  %-32s %s\n' "$p" "$(shasum -a 256 "$p" | cut -c1-16)"
  else
    printf '  %-32s （缺件）\n' "$p"
  fi
done
BASE="scripts/gates/cli-contract-baseline.json"
if [ -f "$BASE" ]; then
  echo "  命令树     : $(grep -oE '"commands"[[:space:]]*:[[:space:]]*[0-9]+' "$BASE" | head -1)"
  echo "  契约矩阵   : $(grep -oE '"mustfail_cases"[[:space:]]*:[[:space:]]*[0-9]+' "$BASE" | head -1)"
fi

# ── ⑥ 可选提交 ───────────────────────────────────────────────────────────────
if [ "$COMMIT" -eq 1 ]; then
  echo
  echo "── ⑥ 提交四页 ──"
  git add "${PAGES[@]}" || { echo "✗ git add 失败" >&2; exit 2; }
  if git commit -m "docs: 刷新参考-命令行四页（refresh-docs.sh）" --no-verify 2>&1 | sed 's/^/    /'; then
    echo "  已提交"
  else
    echo "✗ git commit 失败（已暂存未提交）" >&2
    exit 2
  fi
fi

echo
echo "⇒ 完成（rc=0）"
