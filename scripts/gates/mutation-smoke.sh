#!/usr/bin/env bash
# mutation-smoke.sh —— 变异自检「那两手」的可复跑落点（缺口 Q-198）
#
# 病象（逐字见 `Zerg-docs/项目文档/v2.5.13/缺口总账-20260925.md` §附录四十四 表内 `Q-198`）：
#   「缺变异自检脚本 ✗：手搓 python 改源码 ＋ `cp /tmp` 备份 ＋ 复原（本轮已跑：删 `adp.Start()` 红 ·
#     删 `Context` 红）」⇒ 变异面**有扫描器**（`scripts/gates/mutate-scan`）、
#   **没有「备份 → 改 → 跑判据 → 期望红 → 复原」的可复跑脚本** ✗。
#
# 本件钉的就是那一手，四条写死（全部照缺口「修法」栏逐条来）：
#   ① 备份落**仓外**（`$TMPDIR/mutation-smoke.<pid>`），**绝不写进仓内** ✗；
#   ② `trap ... EXIT/INT/TERM` 复原并清沙箱（突变/判据/复原全在仓外副本 ⇒ 仓内一次都不写）；★ `SIGKILL`/进程组收割 trap 抓不到 ⇒ 残留只在 $TMPDIR 沙箱、仓内无脏件；
#   ③ 每条突变点必须让**点名的判据**变红（`rc != 0`）；**全红 ⇒ 本脚本 rc=0**，
#      任一条**没红**（判据被改软 / 突变没生效）⇒ **本脚本自己 rc=1**（负控有牙）；
#   ④ 跑前跑后 **sha256 逐字节比对** ⇒ 复原不成功 ⇒ rc=3，**不许静默**。
#
# 基线前置（照 `scripts/gates/mutate-scan` 同口径）：判据**先跑一遍必须绿**
#   —— 不绿 ⇒ **rc=2 不给结论**（绝不是「没有突变点」）。
#
# 用法：
#   bash scripts/gates/mutation-smoke.sh [--json]
#   bash scripts/gates/mutation-smoke.sh --list      # 只列突变点（不跑、不写盘）
#
# ★ 本机无 `timeout` 二进制（同族缺口 `Q-199`）⇒ 上界一律走 `go test -timeout` 旗标，
#   不用 `timeout` 包裹（`curl` 侧则一律 `-m`）。
set -uo pipefail

REPO_ROOT="${ZERG_REPO_ROOT:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}"
cd "$REPO_ROOT" || exit 2

# ★ 环境旋钮登记（本件现读的**这一枚** · 只登记、不改行为）—— `ZERG_REPO_ROOT` = **脚本侧仓根**。
#   谁读 / 读什么：上面那一行 `REPO_ROOT="${ZERG_REPO_ROOT:-$(cd ... && pwd)}"` —— 设了就**无条件采信**
#   （不校验它是不是真仓根、不回落）；不设 ⇒ 按本件位置上溯两级推得。设了假仓根 ⇒ 紧接着的
#   `cd "$REPO_ROOT" || exit 2` 就落在那份假仓里（不落 ⇒ rc=2 · 判不了）。
#   ★ 与 CLI 侧**同名族** `ZERG_REPO`（`core/cmd/zerg/root.go` 件头登记的那一枚）是**两枚、互不读取**：
#   脚本面**不认识** `ZERG_REPO`、CLI 面**不认识** `ZERG_REPO_ROOT` ⇒ 要用哪一面就在**哪一面显式设**。
#   为何要设 / 正确用法：本件**不靠它做自检**（只读档是 `--list` · 变异跑的是本仓）—— 它只在
#   「把本件指到另一份仓副本」或反向验证「指错根会怎样（rc=2）」时才用；日常**不要设**。
#   ★ 位置说明：本块落在**件头注释块之外**（`cd` 行之后）—— 本件 `-h/--help` 只按行号范围打印件头
#   第 2–28 行，往件头里加行 = 改 `--help` **既有输出** ⇒ 登记不许动它 ✗。

JSON=0
LIST=0
for a in "$@"; do
  case "$a" in
    --json) JSON=1 ;;
    --list) LIST=1 ;;
    -h|--help) sed -n '2,28p' "$0"; exit 0 ;;
    *) echo "用法错：不认的实参 \`$a\`（可用：--json · --list）" >&2; exit 2 ;;
  esac
done

# ── 突变点清单（唯一真源；加一条 = 加一行，四字段 `文件名 | 原文逐字 | 改成 | 点名判据`）──
# 两处都取自 `Q-198` 表内「本轮已跑」的活例，且点名判据**都是仓库在册件**：
#   ① `删 adp.Start()` ⇒ `core/internal/plugin/adapters/adapter_start_wiring_test.go` 的源码级判据
#   ② `0.8 → 0.9`     ⇒ 同件的行为级判据（声明袋 temperature 必须 float64 0.8）
MUT_FILE=(
  "core/cmd/zerg-core/main.go"
  "core/internal/plugin/adapters/ornith.go"
)
MUT_OLD=(
  "adp.Start(); err != nil {"
  "Temperature:     0.8,"
)
MUT_NEW=(
  ""
  "Temperature:     0.9,"
)
MUT_TEST=(
  "go test ./internal/plugin/adapters/ -run TestAdapterAssembly_InitsAndStarts -count=1 -timeout 300s"
  "go test ./internal/plugin/adapters/ -run TestOrnithAdapter_InitThenStart_DeclarationBagDelivered -count=1 -timeout 300s"
)
MUT_NAME=(
  "删 core/cmd/zerg-core/main.go 的 adp.Start() 那一行"
  "ornith 声明袋 temperature 0.8 → 0.9"
)

# ── ★ 列契约（`--list` 输出的**列名与列序**的**唯一声明处** · 缺口 GAP-20260928-116 / GAP-20260928-104）──
#   机读形态 = `--list` 的**首行表头**：`#` + 本数组逐格以 TAB 连接
#   （现读 `#点号<TAB>名<TAB>件<TAB>点名判据<TAB>原文锚前<TAB>原文锚后`）。
#   ★ 末两格（`原文锚前` / `原文锚后`）= 该点**突变前 / 突变后的原文**，逐字取自同件索引数组
#     `MUT_OLD` / `MUT_NEW`（**现读自数组**，不是时点读数类硬编常量）⇒ 只读判据件拿 `--list`
#     一份输出即可判「原文锚还在不在」，**不必再回读本件源码的索引数组**（GAP-20260928-104）。
#   ★ 这两格是**右端追加**：既有四列的列名 / 列序 / 分隔符 / 逐字值**一字未动**（加列 ≠ 改列）。
#     `MUT_OLD` 可以为空串（删行型突变）⇒ 该格现读为空（TAB 之间不留空白，形状照旧）。
#   消费者（`scripts/gates/check-mutation-residue.py`）**只按列名取列**（不按列数）：
#     · 表头里**多出来的列**一律忽略 ⇒ 今后往右**加列不破下游**（加列 = ① 本数组加一格
#       ② 下面 `printf` 加一格 + 一个实参；既有四周的值与列序**逐字不变**）；
#     · 消费者要的那几列**缺一格**才 rc=2（不给结论，不当绿）。
#   ★ 下面 `--list` 那行 `printf` 的实参次序**必须**与本数组同序 —— 漂了 = 值错列，
#     消费者按名取数会与同件源码数组对不上 ⇒ rc=2（有牙，不静默）。
MUT_COLS=(
  "点号"
  "名"
  "件"
  "点名判据"
  "原文锚前"
  "原文锚后"
)

# ── 缺口 `GAP-20260928-125`：头/数组一致判据（列契约不许漂）──────────────────
#   数据行的格数 = printf 格式符数；表头列数 = 数组长。两处**必须**相等 ——
#   加列只许「本数组 + 格式串」两处**同批**加（见上方注释）；漂了 ⇒ rc=2 不给结论（值会错列，
#   消费者按列名取数会与同件数组对不上）。
MUT_ROW_FMT='%d\t%s\t%s\t%s\t%s\t%s\n'
_MUT_COLS_N=${#MUT_COLS[@]}
_MUT_FMT_N=$(printf '%s' "$MUT_ROW_FMT" | grep -o '%[sdi]' | wc -l | tr -d ' ')
if [ "${_MUT_COLS_N}" != "${_MUT_FMT_N}" ]; then
  echo "!! 列契约漂移：MUT_COLS=${_MUT_COLS_N} 列 ⟷ 数据行 printf=${_MUT_FMT_N} 格 ⇒ rc=2（不给结论）" >&2
  exit 2
fi

if [ "$LIST" = "1" ]; then
  _IFS_SAVE="$IFS"; IFS=$'\t'
  printf '#%s\n' "${MUT_COLS[*]}"
  IFS="$_IFS_SAVE"
  i=0
  while [ "$i" -lt "${#MUT_NAME[@]}" ]; do
    printf "$MUT_ROW_FMT" "$i" "${MUT_NAME[$i]}" "${MUT_FILE[$i]}" "${MUT_TEST[$i]}" "${MUT_OLD[$i]}" "${MUT_NEW[$i]}"
    i=$((i + 1))
  done
  exit 0
fi

# ── 工作区隔离（照「变异自证的用例必须自带工作区隔离」：三个环境变量一律指到临时根）──
SANDBOX="${TMPDIR:-/tmp}/mutation-smoke.$$"
mkdir -p "$SANDBOX" || exit 2
ORIG_HOME="$HOME"
ORIG_GOCACHE="$(go env GOCACHE 2>/dev/null)"
ORIG_GOMODCACHE="$(go env GOMODCACHE 2>/dev/null)"
export ZERG_WORKSPACE="$SANDBOX/ws"
export ZERG_STATE_DIR="$SANDBOX/state"
export HOME="$SANDBOX/home"
mkdir -p "$ZERG_WORKSPACE" "$ZERG_STATE_DIR" "$HOME"
# HOME 被隔离 ⇒ 显式把 Go 的两处缓存指回原值（否则沙箱里等于全量重编，读数会被构建噪声吃掉）
[ -n "$ORIG_GOCACHE" ] && export GOCACHE="$ORIG_GOCACHE"
[ -n "$ORIG_GOMODCACHE" ] && export GOMODCACHE="$ORIG_GOMODCACHE"

# ══════════════════════════════════════════════════════════════════════════════
# 仓外副本（照同族 `scripts/gates/mutate-scan` 的 B1/B7 口径：**变异只在副本里跑**）
#
#   为什么必须这样：本件原先「仓内原地改 + `trap restore EXIT INT TERM` 复原」，被 SIGKILL /
#   进程组超时收割时 **trap 抓不到** ⇒ 突变体静默留在工作树里（零痕迹，本夜实测四回）。
#   改法 = **仓内一次都不写**：把 `core` + `shared`（`core/go.mod` 里有 `replace … => ../shared`，
#   少了它连编译都过不了 ≠「没有突变点」）`cp -a` 进 $SANDBOX/copy，突变、判据、复原**全在副本里**。
#   于是任何被杀路径下仓内都**不可能**留痕——突变体只存在于 $SANDBOX 里，随沙箱清掉。
#   ★ 四条写死的判据语义**一条未放宽**：备份仍落**仓外**（$SANDBOX）· trap 仍复原并清沙箱 ·
#     「全红 rc=0 / 没红 rc=1 / 基线不绿 rc=2 / 复原失败 rc=3」四档不变 · 跑前跑后 sha256
#     逐字节比对仍在（副本靶件 + **仓内靶件各一格**，后者是同族 `mutate-scan` 的 pre/post/orig
#     三档里「扫描期间仓内件被外改」那一路同形）。★ 判据命令与突变点清单（`MUT_*` 数组）一字未动；
#     `--list` 本轮**只在右端追加两列**（既有四列逐字不变 · 见 `MUT_COLS`）。
# ══════════════════════════════════════════════════════════════════════════════
SANDBOX_WORK="$SANDBOX/copy"
mkdir -p "$SANDBOX_WORK" || exit 2
# 副本根安全断言（同 `mutate-scan` A10_SANDBOX_NO_REPO 口径：副本根 ≠ 真仓根、且不在真仓内）
case "$(cd "$SANDBOX_WORK" && pwd -P)" in
  "$REPO_ROOT"|"$REPO_ROOT"/*)
    echo "副本根落在真仓内（${SANDBOX_WORK}）⇒ 绝不在真仓里变异 ⇒ 不给结论（rc=2）"
    exit 2 ;;
esac
SANDBOX_GO=""
for rel in core shared; do
  if [ ! -e "$REPO_ROOT/$rel" ]; then
    echo "副本缺件：$REPO_ROOT/$rel 不在 ⇒ 副本不完整（跑不起来**不等于**没有突变点）⇒ 不给结论（rc=2）"
    exit 2
  fi
  if ! cp -a "$REPO_ROOT/$rel" "$SANDBOX_WORK/$rel"; then
    echo "cp -a $REPO_ROOT/$rel → $SANDBOX_WORK/$rel 失败 ⇒ 副本不完整 ⇒ 不给结论（rc=2）"
    exit 2
  fi
  [ "$rel" = "core" ] && SANDBOX_GO="$SANDBOX_WORK/core"
done

restore() {
  rc=$?
  i=0
  while [ "$i" -lt "${#MUT_FILE[@]}" ]; do
    if [ -f "$SANDBOX/$(basename "${MUT_FILE[$i]}").$i" ] && [ -f "$SANDBOX_WORK/${MUT_FILE[$i]}" ]; then
      cp -p "$SANDBOX/$(basename "${MUT_FILE[$i]}").$i" "$SANDBOX_WORK/${MUT_FILE[$i]}" 2>/dev/null
    fi
    i=$((i + 1))
  done
  rm -rf "$SANDBOX"
  exit $rc
}
trap restore EXIT INT TERM

echo "== mutation-smoke · 仓库 = $REPO_ROOT （**只读**：突变/判据/复原全在仓外副本 $SANDBOX_WORK ）"
echo "== 突变点 ${#MUT_NAME[@]} 条 · 备份落 ${SANDBOX} （仓外）"

# ── 基线前置：每条点名判据先跑一遍，必须绿（不绿 ⇒ rc=2 不给结论）──
i=0
while [ "$i" -lt "${#MUT_TEST[@]}" ]; do
  (cd "$SANDBOX_GO" && eval "${MUT_TEST[$i]}") >"$SANDBOX/base.$i.log" 2>&1
  rc=$?
  if [ "$rc" -ne 0 ]; then
    if [ "$rc" -eq 2 ]; then
      echo "BLOCKED_BASELINE —— 基线**跑不起来**（构建/判据未执行 · 第 $i 条：${MUT_NAME[$i]}）rc=2 ⇒ 不给结论"
    else
      echo "BASELINE_RED —— 基线判据**红**（判据本身不绿 · 第 $i 条：${MUT_NAME[$i]}）rc=$rc ⇒ 不给结论"
    fi
    tail -20 "$SANDBOX/base.$i.log"
    exit 2
  fi
  i=$((i + 1))
done
echo "== 基线绿前置：${#MUT_TEST[@]}/${#MUT_TEST[@]} 条判据在**未突变**时 rc=0 ✓（跑在副本 $SANDBOX_GO ）"

# ── 逐条：备份 → 改（副本）→ 跑 → 期望红 → 复原 → 复核（逐条打印「突变点 / 期望 / 实测 rc」）──
FAILED=0
RED=0
BLOCKED=0
i=0
while [ "$i" -lt "${#MUT_NAME[@]}" ]; do
  f="${MUT_FILE[$i]}"
  case "$f" in
    /*) : ;;
    "$REPO_ROOT"/*) f="${f#$REPO_ROOT/}" ;;
  esac
  repo_f="$REPO_ROOT/$f"
  sf="$SANDBOX_WORK/$f"
  if [ ! -f "$sf" ]; then
    printf '%d\t%s\n\t  判据: %s\n\t  突变点: %s\n\t  期望: 红（rc≠0）  实测: **文件不在**（副本里读不到 ⇒ 仓内也没有它 · rc=8）\n' \
      "$i" "${MUT_NAME[$i]}" "${MUT_TEST[$i]}" "$f"
    FAILED=1
    i=$((i + 1))
    continue
  fi
  repo_before="$(shasum -a 256 "$repo_f" 2>/dev/null | awk '{print $1}')"   # 仓内前像（**只读**）
  before="$(shasum -a 256 "$sf" | awk '{print $1}')"
  cp -p "$sf" "$SANDBOX/$(basename "$f").$i"

  # 施加突变（逐字替换；命中数必须恰为 1，否则「没生效」也算负控红）
  hits="$(python3 - "$sf" "${MUT_OLD[$i]}" "${MUT_NEW[$i]}" <<'PY'
import sys
p, old, new = sys.argv[1], sys.argv[2], sys.argv[3]
s = open(p, encoding="utf-8").read()
n = s.count(old)
if n != 1:
    print(n); sys.exit(0)
if new == "":
    # 删整行（含行尾换行）
    lines = s.split("\n")
    lines = [ln for ln in lines if old not in ln]
    s2 = "\n".join(lines)
else:
    s2 = s.replace(old, new, 1)
open(p, "w", encoding="utf-8").write(s2)
print(n)
PY
)"
  if [ "$hits" != "1" ]; then
    printf '%d\t%s\n\t  判据: %s\n\t  突变点: %s\n\t  期望: 红（rc≠0）  实测: **突变没生效**（逐字锚点命中 %s 处 ⇒ 应为 1 · rc=8）\n' \
      "$i" "${MUT_NAME[$i]}" "${MUT_TEST[$i]}" "$f" "$hits"
    cp -p "$SANDBOX/$(basename "$f").$i" "$sf"
    FAILED=1
    i=$((i + 1))
    continue
  fi

  (cd "$SANDBOX_GO" && eval "${MUT_TEST[$i]}") >"$SANDBOX/mut.$i.log" 2>&1
  mrc=$?

  # 复原 + 逐字节复核（副本靶件 · 仓内靶件各一格）
  cp -p "$SANDBOX/$(basename "$f").$i" "$sf"
  after="$(shasum -a 256 "$sf" | awk '{print $1}')"
  repo_after="$(shasum -a 256 "$repo_f" 2>/dev/null | awk '{print $1}')"
  if [ "$before" != "$after" ]; then
    printf '%d\t%s\n\t  复原失败：副本 %s 的前后 sha256 不同（%s ≠ %s）\n' "$i" "${MUT_NAME[$i]}" "$sf" "$before" "$after"
    exit 3
  fi
  if [ "$repo_before" != "$repo_after" ]; then
    printf '%d\t%s\n\t  复原失败：**仓内**靶件 %s 的前后 sha256 不同（%s ≠ %s）⇒ 残留变异态\n' "$i" "${MUT_NAME[$i]}" "$f" "$repo_before" "$repo_after"
    exit 3
  fi

  case "$mrc" in
    1)
      printf '%d\t%s\n\t  判据: %s\n\t  突变点: %s（副本）\n\t  期望: 红（rc=1）  实测: **红 rc=1** ✓ · 复原 sha256 同值 副本 %s / 仓内 %s\n' \
        "$i" "${MUT_NAME[$i]}" "${MUT_TEST[$i]}" "$f" "${after:0:12}" "${repo_after:0:12}"
      RED=$((RED + 1))
      ;;
    2)
      printf '%d\t%s\n\t  判据: %s\n\t  突变点: %s（副本）\n\t  期望: 红（rc≠0）  实测: **BLOCKED rc=2**（构建/判据跑不起来 ⇒ 判不了 · 不给结论 · 既不当红也不当绿）日志尾：\n' \
        "$i" "${MUT_NAME[$i]}" "${MUT_TEST[$i]}" "$f"
      tail -5 "$SANDBOX/mut.$i.log"
      BLOCKED=$((BLOCKED + 1))
      ;;
    0)
      printf '%d\t%s\n\t  判据: %s\n\t  突变点: %s（副本）\n\t  期望: 红（rc≠0）  实测: **没红 rc=0** ✗（判据没牙 / 突变点已被别处收住）\n' \
        "$i" "${MUT_NAME[$i]}" "${MUT_TEST[$i]}" "$f"
      sed -n '1,5p' "$SANDBOX/mut.$i.log"
      FAILED=1
      ;;
    *)
      printf '%d\t%s\n\t  判据: %s\n\t  突变点: %s（副本）\n\t  期望: 红（rc≠0）  实测: **BLOCKED rc=%d**（非 0/1/2 ⇒ 判不了 · 不给结论）\n' \
        "$i" "${MUT_NAME[$i]}" "${MUT_TEST[$i]}" "$f" "$mrc"
      tail -5 "$SANDBOX/mut.$i.log"
      BLOCKED=$((BLOCKED + 1))
      ;;
  esac
  i=$((i + 1))
done

echo "== 复原复核：${#MUT_NAME[@]} 件副本靶件 sha256 前后同值 ✓ · 仓内靶件 sha256 前后同值 ✓ · 仓内备份 0 个 · 仓内写入 0 次（突变体只存在于 ${SANDBOX} ）"

if [ "$BLOCKED" -ne 0 ]; then
  echo "⇒ 有 $BLOCKED 条**跑不起来**（rc=2 ⇒ BLOCKED · 既不当红也不当绿）⇒ 本读数**不给结论**；如期红 $RED/${#MUT_NAME[@]} · 没红标记 FAILED=$FAILED"
  exit 2
fi
if [ "$FAILED" -ne 0 ]; then
  echo "⇒ 有突变点**没红**（判据 rc=0）：本读数有牙 —— 没红即判红，不许当绿；如期红 $RED/${#MUT_NAME[@]}"
  exit 1
fi
echo "⇒ 全 ${#MUT_NAME[@]} 条如期红（判据 rc=1）：$RED/${#MUT_NAME[@]}"
exit 0
