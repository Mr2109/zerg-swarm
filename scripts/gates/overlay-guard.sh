#!/usr/bin/env bash
# overlay-guard.sh —— `go build -overlay` 两态对拍的**前置鉴别器 + 生效自检**正门（候件）
#
# 出处（缺口 want_action，逐字）：
#   GAP-20260929-35 ·「给出机检面：叠加生效与否必须报读（例如构建后比两枚二进制的 sha 并在
#   不等时明示），或提供一条正门化的叠加编译入口（带自检）；并把『GOCACHE 指在别处会让叠加
#   静默失效』写成读面提示」。
#
# 根因（现读坐实 · 记于缺口 notes）：overlay JSON **必须**有顶层 `Replace`
#   （`{"Replace": {"<绝对件路径>": "<替换件>"}}`）。写成**扁平映射**（直接把
#   `"<路径>": "<件>"` 摊在顶层）时，`go` 解 `overlayJSON{Replace map[string]string}`
#   会把未知键**静默丢弃** ⇒ 叠加为空、无错无警、rc=0、产物逐字节相同。技能
#   `go-overlay-two-state-diff` 的参考件 `overlay-json-must-have-Replace.md` 记了这一行鉴别器。
#
# 本件三档（**只读仓外 · 不写仓内任何件**）：
#   ① `--check <ov.json>`      读 overlay JSON，断言顶层 `Replace` 存在且非空；
#                              缺 ⇒ **rc=2** 并点名（叠加会静默失效的那一条）。
#   ② `--build ...`            以 `-a` 真编一枚（`-a` = 强制重编，破 go 缓存供陈旧产物），
#                              不带对比基线 ⇒ 只编 + 报 sha。
#   ③ `--build ... --ref <bin>` 同参编出后与 `--ref` 的 sha **逐字比**：相同 ⇒ **rc=1**
#                              （叠加没生效 —— 这正是缺口里"pre/post 两枚二进制 cmp 完全相同"的病灶）。
#
# 退码：0 = 检查过 / 叠加生效；1 = 叠加没生效（两枚 sha 相同，或 --check 之外的真红）；
#       2 = **不给结论**（overlay 缺 Replace · JSON 读不了 · go 不在盘 · 参数不全）。
#
# 用法：
#   scripts/dev/overlay-guard.sh --check /tmp/ov/overlay-post.json
#   scripts/dev/overlay-guard.sh --overlay /tmp/ov/overlay-post.json --module core --pkg ./cmd/zerg \
#                                --out /tmp/ov/post.bin --ref /tmp/ov/pre.bin
set -euo pipefail

prog="overlay-guard.sh（候件 · 未接线 · 缺口 GAP-20260929-35）"
ov=""; mod="."; pkg="./..."; out=""; ref=""
mode=""

die2() { printf '%s: %s ⇒ 不给结论（退码 2）\n' "$prog" "$1" >&2; exit 2; }
die1() { printf '%s: %s ⇒ 报红（退码 1）\n' "$prog" "$1" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --check) mode="check"; ov="${2:-}"; shift 2 ;;
    --overlay) ov="${2:-}"; shift 2 ;;
    --module) mod="${2:-}"; shift 2 ;;
    --pkg) pkg="${2:-}"; shift 2 ;;
    --out) out="${2:-}"; shift 2 ;;
    --ref) ref="${2:-}"; shift 2 ;;
    -h|--help) printf '用法见件头注释\n'; exit 0 ;;
    *) die2 "未知参数：$1" ;;
  esac
done

[ -n "$ov" ] || die2 "缺 --check/--overlay <overlay.json>"
[ -f "$ov" ] || die2 "overlay 件不在盘：$ov"

# ── ① 鉴别器：顶层必须有 Replace（且非空）—— 用 python3 读 JSON，不猜字符串 ──
python3 - "$ov" <<'PY' || die2 "overlay 缺顶层 Replace（或为空）⇒ go 会静默丢弃、叠加为空"
import json, sys
p = sys.argv[1]
try:
    o = json.load(open(p, encoding="utf-8"))
except Exception as e:
    sys.stderr.write("overlay JSON 读不了（%s）：%s\n" % (p, e))
    sys.exit(3)
if not isinstance(o, dict):
    sys.stderr.write("overlay 顶层不是对象（%s）\n" % type(o).__name__)
    sys.exit(3)
rep = o.get("Replace")
if not isinstance(rep, dict) or not rep:
    sys.stderr.write("✗ 缺顶层 `Replace`（或为空）—— GAP-20260929-35 的静默失效形态；"
                     "应写 {\"Replace\": {\"<绝对件路径>\": \"<替换件>\"}}\n")
    sys.exit(3)
print("✓ 顶层 Replace 在（%d 条替换）" % len(rep))
PY

# 只看不编
if [ "$mode" = "check" ]; then
  printf '%s: 鉴别器通过 —— 这份 overlay 会被 go 真采纳。\n' "$prog"
  exit 0
fi

command -v go >/dev/null 2>&1 || die2 "go 不在盘"

[ -n "$out" ] || out="$(mktemp -t overlay-out-XXXXXX)"
# `-a` 强制重编（技能坑：不加 -a 时 go 可能端出**缓存陈旧**产物 ⇒ 叠加从未真跑）。
( cd "$mod" && GOCACHE="${GOCACHE:-$HOME/.cache/go-build}" \
    go build -a -overlay="$ov" -o "$out" "$pkg" ) || die2 "构建失败（参数/包面错）"

new_sha="$(shasum -a 256 "$out" 2>/dev/null | awk '{print $1}' || sha256sum "$out" | awk '{print $1}')"
printf '%s: 编出 %s\n  sha256=%s\n' "$prog" "$out" "$new_sha"
printf '  提示：GOCACHE 指在别处/共享目录**不是**本病的成因（现读已排除）——『叠加被忽略』只取决于 overlay 有无顶层 Replace。\n'

if [ -n "$ref" ]; then
  [ -f "$ref" ] || die2 "--ref 件不在盘：$ref"
  ref_sha="$(shasum -a 256 "$ref" 2>/dev/null | awk '{print $1}' || sha256sum "$ref" | awk '{print $1}')"
  if [ "$new_sha" = "$ref_sha" ]; then
    die1 "叠加**没生效**：两枚二进制 sha256 逐字相同（${new_sha}）—— 别把 build rc=0 当叠加生效的证据"
  fi
  printf '%s: ✓ 叠加生效（两枚 sha256 不等）。\n' "$prog"
fi
exit 0
