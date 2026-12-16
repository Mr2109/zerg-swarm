#!/usr/bin/env bash
# determinism-lint.sh — core/ 测试里的「裸墙钟 + 真仓全树扫描」盘点尺（T-09 / 全树扫描普查）
#
# 为什么要有它：测试一读真时钟，就与「跑的时刻」耦合 —— 提交闸里两跑对拍立刻红
# （TestRepoUncommitted_DeterministicSelection 就是被 `--since 2h` 的相对起点咬到，
#  靠 `ZERG_NOW` 钉死才稳）。这类写法不会报错、只会偶发红，所以必须**静态数得出来**，
# 才能像棘轮一样只减不增。
#
# ── 计数量（各自独立，互不折算）────────────────────────────────────────────────
#   HITS   裸墙钟面：`time.Now(` / `time.Sleep(`（2026-11-05 现读 271）
#   WAIVED 已声明钉时钟（`determinism-lint:allow`），不计债
#   WALKS  **第三个计数量**：`_test.go` 里对**真仓根**发起的 `Walk(`/`WalkDir(`/`ReadDir(`
#          （2026-10-27 现读数见 fullscan-fix-20261027.md §determinism-lint）
#   理由：这类扫描每次整套测试都真走一遍树。本机 `ui/target` 39G、`wall/target` 673M、
#   `tools/ocr/venv` 1.4G(18,138 件) —— 阵列排队时一次 stat 74ms，漏一个 skip 名字或
#   多走一遍树就是分钟级。它们只在「阵列忙」时咬人，所以同样必须**静态数得出来**。
#
# 只扫 core/**/*_test.go。
#
# ── 违例清单模式（T-09 · 到期日）────────────────────────────────────────────
#   `--violations <tsv>` 读 `scripts/checks/determinism-violations.tsv`（一行一条违例：
#   path / occurrence / rule / due / note）。四态、到期即红：
#     · 缺 due / 日期不成形 / 键重复 / 路径越根 ⇒ RED（清单本身坏了，✗ 不许只跳过坏条）
#     · today > due 且该处仍在盘 ⇒ RED 点名「件:行 + 到期日」
#     · today <= due 且该处仍在盘 ⇒ 只报告（不进 rc）
#     · 该件该序号已无命中 ⇒ 只报告「已处置」（删债不算债，不进 rc）
#   键用「件 + 该件内第 N 处」而非行号 ⇒ 挪行不失效。退出码 0 无红 / 1 有红 / 2 判不了。
#   `--today` 仅供负控/自检注入；缺省取本地当日。
#
# WALKS 的判据（逐条写清，免得下一个人以为它玄学）：
#   · 先剥 `//` 行尾注释与 "..." / `...` 串内容（同 HITS 的 code 面），再找
#     `\.(Walk|WalkDir|ReadDir)[ \t]*\(`（含 `filepath.Walk` / `fs.WalkDir` / `os.ReadDir`）；
#   · 取首参：剥掉串内容后首参为空 ⇒ 视为**字面路径**（`.`, `../../..`）⇒ 计数；
#   · 首参含 `t.TempDir()` / 指向 `tmp`/`temp` 开头的标识符 / 指向**同一函数内**由 `t.TempDir`
#     派生的标识符（同函数内传播：`a := t.TempDir(); b := Join(a,…)` ⇒ b 也算夹具根）⇒ **不计数**；
#   · 首参是纯数字（`f.ReadDir(-1)` 这种目录句柄）⇒ 不计数；
#   · 带 `determinism-lint:allow` 标记的行 ⇒ 计 WAIVED_WALK，不计 WALKS。
#   ⚠ 已知不精确（有意为之，宁可多数不可漏数）：
#     - **形参根**（`func scan(root string)` 里 `Walk(root)`）静态判不出真仓还是夹具 ⇒ **一律计数**，
#       夹具专用 helper 请在该行写 `determinism-lint:allow`（本仓 2026-10-27 现读 96 处里
#       绝大多数属这一类，逐条点名见 fullscan-fix-20261027.md §3）；
#     - taint 只认「简单标识符 := / = 右值」，且用「右值里出现该标识符」近似 ⇒ 结构体字段、
#       多返回值、跨函数派生的夹具根都会被**多报**（不会漏报真仓）；
#     - 以**行**为单位：一行里两处 walk 调用仍记 1。
# 输出 `路径:行: [walk] 片段`（路径相对 --root），末尾一行 `WALKS=<n>`。
#
# ── HITS 面不计入的（有意为之）────────────────────────────────────────────────
#   · 注释里的 // time.Now()      —— 本脚本先剥 `//` 行尾注释再判
#   · 字符串里的 "time.Now()"     —— 先剥 "..." 与 `...` 再判
#   · 带 `determinism-lint:allow` 标记的行 —— 视为**已声明**的钉时钟处，单独数作 WAIVED，
#     不计 HITS（例：`t.Setenv("ZERG_NOW", time.Now().Format(time.RFC3339))` 正是把真时钟
#     读一次、钉进可注入旋钮，这是守则要求的好写法，不该被算成债）。
#   ⚠ 已知不覆盖：`/* ... */` 跨行块注释（测试里几乎不用）；`'` 字符字面量里的引号。
#   ⚠ 以**行**为单位计数：一行里 `time.Now()` 出现两次仍记 1。
#
# 用法:
#   bash scripts/checks/determinism-lint.sh                     # 全量盘点（rc 恒 0）
#   bash scripts/checks/determinism-lint.sh --baseline BASE     # 只报基线外的新增（HITS/WALKS 各自对基线）
#   bash scripts/checks/determinism-lint.sh --fail-on-new ...   # 有新增 ⇒ rc=1（可挂闸）
#   bash scripts/checks/determinism-lint.sh --root DIR          # 换根（自检/试用）
#   bash scripts/checks/determinism-lint.sh --self-test         # 负控自证
#
# 基线文件格式：本脚本的任意历史输出即可（每行取 `路径:行` 作键，余下片段忽略）；
#   `HITS=` / `WALKS=` / `#` 开头的行自动跳过。**两个计数量的基线按行内标记分开**：
#   含 `[walk]` 的行只作 WALKS 的基线键，其余行只作 HITS 的基线键（互不串）。
#   行号会随改动漂移 —— 基线是「债的总量控制」，不是「逐行冻结」；挪行导致的新增属噪声，
#   删改代码导致的新增才是真债。
#
# 退出码: 0 已给出计数 / 1 有新增且带 --fail-on-new / 2 判不了（坏参数、根不存在、基线不可读、自检失败）
# 纪律: 给了 --baseline 就必须可读：空串 / 不存在的件 ⇒ rc=2（**不许**静默退回「只报数」形态——
#       那等于「基线读不到 ⇒ 判据整段跳过」，本尺自己犯这条就没人信它了）。
# 纪律: 只读、不联网、不写目标树；临时目录 mktemp -d + trap 清理。
set -u

SELF_DIR=$(cd "$(dirname "$0")" && pwd)
DEFAULT_ROOT=$(cd "$SELF_DIR/../.." && pwd)

usage() {
  cat <<'EOF'
用法: bash scripts/checks/determinism-lint.sh [选项]

  (无选项)              扫 core/**/_test.go：裸 time.Now() / time.Sleep( 打 HITS=<n>，
                        真仓全树 Walk/WalkDir/ReadDir 打 WALKS=<n>
  --baseline <file>     只报基线文件里没有的命中（基线 = 任一次历史输出；两个量各自对基线）
  --fail-on-new         配合 --baseline：有新增则 rc=1（否则 rc 恒 0，本尺只报数）
  --root <dir>          扫描根（默认本仓库根）
  --violations <file>   违例清单模式：逐条判到期日（默认件 scripts/checks/determinism-violations.tsv）
  --today <YYYY-MM-DD>  违例清单模式的「今天」（负控注入；缺省取本地当日）
  --self-test           跑内置负控（真 fixtures，断言精确计数）
  --dry-run             只报不判：照常扫描并打 HITS，但恒 rc=0（不以命中数定退出码）
  -h, --help            本页

退出码: 0 已给出计数 / 1 有新增（仅 --fail-on-new） / 2 判不了
EOF
}

ROOT=$DEFAULT_ROOT
BASELINE=""
HAVE_BASELINE=0
FAIL_ON_NEW=0
SELF_TEST=0
DRY_RUN=0
VIOLATIONS=""
TODAY=""

while [ $# -gt 0 ]; do
  case "$1" in
    --baseline)
      [ $# -ge 2 ] || { echo "determinism-lint: --baseline 缺文件参数 ⇒ rc=2（不给结论）" >&2; exit 2; }
      BASELINE=$2; HAVE_BASELINE=1; shift 2 ;;
    --root)
      [ $# -ge 2 ] || { echo "determinism-lint: --root 缺目录参数 ⇒ rc=2（不给结论）" >&2; exit 2; }
      ROOT=$2; shift 2 ;;
    --fail-on-new) FAIL_ON_NEW=1; shift ;;
    --violations)
      [ $# -ge 2 ] || { echo "determinism-lint: --violations 缺文件参数 ⇒ rc=2（不给结论）" >&2; exit 2; }
      VIOLATIONS=$2; shift 2 ;;
    --today)
      [ $# -ge 2 ] || { echo "determinism-lint: --today 缺日期参数 ⇒ rc=2（不给结论）" >&2; exit 2; }
      TODAY=$2; shift 2 ;;
    --self-test) SELF_TEST=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *)
      echo "determinism-lint: 未知参数 $1 ⇒ rc=2（不给结论）" >&2
      usage >&2
      exit 2 ;;
  esac
done

# ── 扫描器 ────────────────────────────────────────────────────────────────────
# 入参: $1 根目录(以 / 结尾) · $2 基线文件(可空) · 余下 = 待扫文件（已排序）
# 出: 每条命中 `路径:行: 片段`，随后 `# WAIVED=` / `# SKIPPED=` 注释行，末行 `HITS=<n>`。
scan() {
  local root=$1 base=$2
  shift 2
  if [ $# -eq 0 ]; then
    echo "HITS=0"
    return 0
  fi
  awk -v root="$root" -v basefile="$base" '
    # 剥掉行尾 // 注释与 "..." / `...` 串内容；剩下的才是「代码面」
    function codepart(s,   i, n, ch, out, q, esc) {
      n = length(s); out = ""; q = ""; esc = 0
      for (i = 1; i <= n; i++) {
        ch = substr(s, i, 1)
        if (q == "\"") {
          if (esc) { esc = 0 }
          else if (ch == "\\") { esc = 1 }
          else if (ch == "\"") { q = "" }
          continue
        }
        if (q == "`") { if (ch == "`") { q = "" }; continue }
        if (ch == "\"") { q = "\""; continue }
        if (ch == "`") { q = "`"; continue }
        if (ch == "/" && substr(s, i + 1, 1) == "/") break
        out = out ch
      }
      return out
    }
    BEGIN {
      if (basefile != "") {
        while ((getline ln < basefile) > 0) {
          if (match(ln, /^[^:]+:[0-9]+/)) { bk[substr(ln, 1, RLENGTH)] = 1 }
        }
        close(basefile)
      }
    }
    {
      code = codepart($0)
      if (code !~ /time\.(Now|Sleep)[ \t]*\(/) { next }
      rel = FILENAME
      if (index(rel, root) == 1) { rel = substr(rel, length(root) + 1) }
      if (basefile != "" && ((rel ":" FNR) in bk)) { skipped++; next }
      if ($0 ~ /determinism-lint:allow/) { waived++; next }
      printf "%s:%d: %s\n", rel, FNR, $0
      hits++
    }
    END {
      if (waived > 0) { printf "# WAIVED=%d（已声明钉时钟，不计债）\n", waived }
      if (basefile != "") { printf "# SKIPPED=%d（基线内，未报）\n", skipped + 0 }
      printf "HITS=%d\n", hits + 0
    }
  ' "$@"
}

# ── 真仓全树扫描尺（WALKS）：第三个计数量 ─────────────────────────────────────
# 入参: $1 根目录(以 / 结尾) · $2 基线文件(可空) · 余下 = 待扫文件（已排序）
# 出: 每条 `路径:行: [walk] 片段`，随后 `# WAIVED_WALK=` / `# SKIPPED_WALK=` 注释行，末行 `WALKS=<n>`。
# 判据见文件头「WALKS 的判据」；核心是：首参是不是「由 t.TempDir 派生的变量」。
scan_walks() {
  local root=$1 base=$2
  shift 2
  if [ $# -eq 0 ]; then
    echo "WALKS=0"
    return 0
  fi
  awk -v root="$root" -v basefile="$base" '
    # 剥掉行尾 // 注释与 "..." / `...` 串内容；剩下的才是「代码面」
    function codepart(s,   i, n, ch, out, q, esc) {
      n = length(s); out = ""; q = ""; esc = 0
      for (i = 1; i <= n; i++) {
        ch = substr(s, i, 1)
        if (q == "\"") {
          if (esc) { esc = 0 }
          else if (ch == "\\") { esc = 1 }
          else if (ch == "\"") { q = "" }
          continue
        }
        if (q == "`") { if (ch == "`") { q = "" }; continue }
        if (ch == "\"") { q = "\""; continue }
        if (ch == "`") { q = "`"; continue }
        if (ch == "/" && substr(s, i + 1, 1) == "/") break
        out = out ch
      }
      return out
    }
    function ltrim(s) { sub(/^[ \t]+/, "", s); return s }
    # 首参里第一个标识符（`dir` / `t.TempDir` 的第一段是 t）
    function identof(s,   t) {
      t = ltrim(s)
      if (match(t, /^[A-Za-z_][A-Za-z0-9_]*/)) { return substr(t, 1, RLENGTH) }
      return ""
    }
    # 取调用点左括号之后、到深度 0 的逗号或右括号之前的首参
    function firstarg(s, from,   i, n, ch, depth, out) {
      n = length(s); depth = 0; out = ""
      for (i = from; i <= n; i++) {
        ch = substr(s, i, 1)
        if (ch == "(") { depth++ }
        else if (ch == ")") { if (depth == 0) { break }; depth-- }
        else if (ch == "," && depth == 0) { break }
        out = out ch
      }
      return ltrim(out)
    }
    # 判定：返回 1 = 记 WALKS（碰真仓）；0 = 不记（夹具/句柄）
    # 注意：作用域内的 taint 由调用点先查（见 flush），这里只管「首参自身形状」。
    function counts(arg, taint,   id) {
      if (arg == "") { return 1 }                       # 串已被剥 ⇒ 字面路径（"." / "../../.."）
      if (arg ~ /TempDir[ \t]*\(/) { return 0 }         # 内联 t.TempDir()
      if (arg ~ /^[ \t]*-?[0-9]+[ \t]*$/) { return 0 }   # 目录句柄 f.ReadDir(-1)
      id = identof(arg)
      if (id == "") { return 1 }
      if (id ~ /^(tmp|temp)/) { return 0 }              # tmp / tempDir / tmpRoot …
      return 1
    }
    # 逐件处理：按**函数作用域**收「临时根」（taint），再判这一件里的 walk 调用点。
    # 为什么按函数而不是按文件：夹具根常是 helper 的形参（`func scan(dir string)`），而同件别处
    # 又有一句 `dir := t.TempDir()`；按文件算 taint 会把 helper 的形参也当成夹具根 ⇒ 真仓扫描被漏数
    # （实测 1 处）。按函数算 = 只认「本函数里确实从 t.TempDir 派生的变量」，顺序也无关。
    function flush(   i, k, kk, code, lhs, rhs, fn, key) {
      split("", taint); fn = 0
      for (i = 1; i <= nbuf; i++) {
        code = cp[i]
        if (code ~ /^func[ \t(]/) { fn++ }              # 函数边界 ⇒ 换作用域
        if (match(code, /^[ \t]*[A-Za-z_][A-Za-z0-9_]*[ \t]*:?=[ \t]*/)) {
          lhs = substr(code, 1, RLENGTH); gsub(/[ \t:=]/, "", lhs)
          rhs = substr(code, RLENGTH + 1)
          key = fn SUBSEP lhs
          if (rhs ~ /TempDir[ \t]*\(/) { taint[key] = 1 }
          else if (!(key in taint) && lhs !~ /^(tmp|temp)/) {
            # a := t.TempDir(); b := filepath.Join(a, "x") ⇒ b 也是夹具根（同一函数内传播）
            for (k in taint) {
              split(k, kk, SUBSEP)
              if (kk[1] == fn && index(rhs, kk[2]) > 0) { taint[key] = 1; break }
            }
          }
        }
      }

      rel = prev
      if (index(rel, root) == 1) { rel = substr(rel, length(root) + 1) }
      fn = 0
      for (i = 1; i <= nbuf; i++) {
        code = cp[i]
        if (code ~ /^func[ \t(]/) { fn++ }
        if (!match(code, /\.(Walk|WalkDir|ReadDir)[ \t]*\(/)) { continue }
        start = RSTART + RLENGTH      # match() 会被下面的函数调用改写 ⇒ 先存下来
        if (basefile != "" && ((rel ":" i) in bk)) { skipped++; continue }
        if (buf[i] ~ /determinism-lint:allow/) { waived++; continue }
        arg = firstarg(code, start)
        id = identof(arg)
        if (id != "" && ((fn SUBSEP id) in taint)) { continue }
        if (!counts(arg, taint)) { continue }
        printf "%s:%d: [walk] %s\n", rel, i, buf[i]
        hits++
      }
      nbuf = 0
    }
    BEGIN {
      if (basefile != "") {
        while ((getline ln < basefile) > 0) {
          # 只有带 [walk] 标记的行才是 WALKS 的基线键（两个计数量的基线不许互串）
          if (index(ln, "[walk]") > 0 && match(ln, /^[^:]+:[0-9]+/)) { bk[substr(ln, 1, RLENGTH)] = 1 }
        }
        close(basefile)
      }
    }
    {
      if (FILENAME != prev) {
        if (prev != "") { flush() }
        prev = FILENAME
        nbuf = 0
      }
      nbuf++
      buf[nbuf] = $0
      cp[nbuf] = codepart($0)      # code 面只算一次（890 件全量扫别再跑第二遍）
    }
    END {
      if (prev != "") { flush() }
      if (waived > 0) { printf "# WAIVED_WALK=%d（已声明扫真仓，不计债）\n", waived }
      if (basefile != "") { printf "# SKIPPED_WALK=%d（基线内，未报）\n", skipped + 0 }
      printf "WALKS=%d\n", hits + 0
    }
  ' "$@"
}

# ── 自检：真 fixtures，精确断言（防「写坏的 grep 谁都不命中 ⇒ 永远是绿」）────────────
run_self_test() {
  local tmp rc=0 out got want
  tmp=$(mktemp -d) || { echo "自检: mktemp 失败 ⇒ rc=2" >&2; return 2; }
  mkdir -p "$tmp/core/pkg"
  # ── fixtures/负控正例 ──
  cat > "$tmp/core/pkg/a_test.go" <<'GO'
package pkg

import "time"

func TestBareNow(t *testing.T) {
	now := time.Now() // ① 裸读时钟 ⇒ 必须命中
	_ = now
}

// time.Now() ② 注释里的不算（剥注释后无代码面）
func TestSleepy(t *testing.T) {
	time.Sleep(10 * time.Millisecond) // ③ 命中
}

func TestStringOnly(t *testing.T) {
	s := "time.Now()" // ④ 字符串里的不算
	_ = s
}

func TestPinned(t *testing.T) {
	t.Setenv("ZERG_NOW", time.Now().Format(time.RFC3339)) // ⑤ determinism-lint:allow 钉进可注入旋钮
}
GO
  cat > "$tmp/core/pkg/b_test.go" <<'GO'
package pkg

import "time"

func TestSpaced(t *testing.T) {
	_ = time.Now ( ) // ⑥ 空格变体仍算（Go 合法）
}
GO
  # ── WALKS 面的 fixtures：真仓根 vs t.TempDir 派生 vs allow ──
  cat > "$tmp/core/pkg/c_test.go" <<'GO'
package pkg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRealRepoWalk(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	_ = filepath.Walk(root, nil) // ⑦ 真仓根 ⇒ 必须计数
}

func TestTempWalk(t *testing.T) {
	tmp := t.TempDir()
	_ = filepath.Walk(tmp, nil) // ⑧ t.TempDir 生根 ⇒ 不算
}

func TestDerivedTempWalk(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "sub")
	_ = filepath.Walk(dir, nil) // ⑨ 由 t.TempDir 派生 ⇒ 不算
}

func TestPkgDirReadDir(t *testing.T) {
	_, _ = os.ReadDir(".") // ⑩ 包目录（仓内）⇒ 算
}

func TestAllowedRealWalk(t *testing.T) {
	_ = filepath.Walk("../../..", nil) // determinism-lint:allow 盘面契约必须扫真仓
}
GO

  out=$(scan "$tmp/" "" "$tmp/core/pkg/a_test.go" "$tmp/core/pkg/b_test.go") || { echo "自检: 扫描失败" >&2; rm -rf "$tmp"; return 2; }
  got=$(printf '%s\n' "$out" | awk -F= '/^HITS=/{print $2}')
  want=3
  if [ "$got" != "$want" ]; then
    echo "✗ 自检①：HITS=${got}（应 ${want}）—— 检测面不对" >&2
    printf '%s\n' "$out" | sed 's/^/    /' >&2
    rc=2
  else
    echo "✓ 自检①：裸用 3 处检出（注释/字符串/allow 三类均未误报）· WAIVED=1"
  fi
  # 逐条牙口：三条命中必须落在预期的文件行上
  for want_key in "core/pkg/a_test.go:6" "core/pkg/a_test.go:12" "core/pkg/b_test.go:6"; do
    if ! printf '%s\n' "$out" | grep -q "^$want_key: "; then
      echo "✗ 自检②：缺命中 $want_key" >&2
      rc=2
    fi
  done
  [ "$rc" -eq 0 ] && echo "✓ 自检②：命中行号逐条对得上（a:6 · a:12 · b:6）"

  # ── 基线：把当前三条做成基线 ⇒ 应报 0，且 SKIPPED=3 ──
  printf '%s\n' "$out" | grep -E '^[^#].*:[0-9]+: ' > "$tmp/base.txt"
  out=$(scan "$tmp/" "$tmp/base.txt" "$tmp/core/pkg/a_test.go" "$tmp/core/pkg/b_test.go")
  got=$(printf '%s\n' "$out" | awk -F= '/^HITS=/{print $2}')
  local skipd
  skipd=$(printf '%s\n' "$out" | sed -n 's/^# SKIPPED=\([0-9]*\).*/\1/p')
  if [ "$got" = "0" ] && [ "$skipd" = "3" ]; then
    echo "✓ 自检③：基线生效（HITS=0 · SKIPPED=3）"
  else
    echo "✗ 自检③：基线未生效（HITS=$got · SKIPPED=${skipd:-?}，应 0 / 3）" >&2
    printf '%s\n' "$out" | sed 's/^/    /' >&2
    rc=2
  fi

  # ── 空输入：没有测试件 ⇒ HITS=0 且 rc=0（不许因为空目录给非零）──
  mkdir -p "$tmp/empty"
  out=$(scan "$tmp/empty/" "" )
  got=$?
  if [ "$got" -eq 0 ] && [ "$(printf '%s\n' "$out")" = "HITS=0" ]; then
    echo "✓ 自检④：空输入 ⇒ HITS=0 · rc=0"
  else
    echo "✗ 自检④：空输入 rc=$got · 输出=$(printf '%s' "$out")（应 0 / HITS=0）" >&2
    rc=2
  fi

  # ── WALKS 面①：真仓根 2 处（⑦ 变量根 · ⑩ 包目录），t.TempDir 与其派生 2 处不算，allow 1 处 ──
  out=$(scan_walks "$tmp/" "" "$tmp/core/pkg/c_test.go") || { echo "自检: WALKS 扫描失败" >&2; rm -rf "$tmp"; return 2; }
  got=$(printf '%s\n' "$out" | awk -F= '/^WALKS=/{print $2}')
  want=2
  local waivedw
  waivedw=$(printf '%s\n' "$out" | sed -n 's/^# WAIVED_WALK=\([0-9]*\).*/\1/p')
  if [ "$got" = "$want" ] && [ "$waivedw" = "1" ]; then
    echo "✓ 自检⑤：WALKS=${got}（真仓根/包目录各 1）· t.TempDir 及其派生不计数 · WAIVED_WALK=1"
  else
    echo "✗ 自检⑤：WALKS=${got}（应 ${want}）· WAIVED_WALK=${waivedw:-?}（应 1）—— 真仓/夹具判定面不对" >&2
    printf '%s\n' "$out" | sed 's/^/    /' >&2
    rc=2
  fi
  # 逐条牙口：两条命中必须落在预期的文件行上（⑦ 与 ⑩ 的行号）
  for want_key in "core/pkg/c_test.go:11" "core/pkg/c_test.go:26"; do
    if ! printf '%s\n' "$out" | grep -q "^$want_key: \[walk\] "; then
      echo "✗ 自检⑥：缺 WALKS 命中 $want_key" >&2
      rc=2
    fi
  done
  [ "$rc" -eq 0 ] && echo "✓ 自检⑥：WALKS 命中行号逐条对得上（c:11 · c:26）"

  # ── WALKS 面②：基线只报新增，且两把基线不许互串 ──
  # base.txt 是 HITS 的基线（里面没有 [walk] 行）⇒ 拿它当 WALKS 的基线必须**压不掉**任何 walk 命中。
  out=$(scan_walks "$tmp/" "$tmp/base.txt" "$tmp/core/pkg/c_test.go")
  got=$(printf '%s\n' "$out" | awk -F= '/^WALKS=/{print $2}')
  if [ "$got" = "2" ]; then
    echo "✓ 自检⑦：HITS 基线压不掉 WALKS（两个计数量的基线互不串）"
  else
    echo "✗ 自检⑦：拿 HITS 基线扫 WALKS 得到 WALKS=${got}（应 2）—— 基线串味" >&2
    printf '%s\n' "$out" | sed 's/^/    /' >&2
    rc=2
  fi
  printf '%s\n' "$out" | grep -E '^[^#].*:[0-9]+: \[walk\] ' > "$tmp/basewalk.txt"
  out=$(scan_walks "$tmp/" "$tmp/basewalk.txt" "$tmp/core/pkg/c_test.go")
  got=$(printf '%s\n' "$out" | awk -F= '/^WALKS=/{print $2}')
  local skipw
  skipw=$(printf '%s\n' "$out" | sed -n 's/^# SKIPPED_WALK=\([0-9]*\).*/\1/p')
  if [ "$got" = "0" ] && [ "$skipw" = "2" ]; then
    echo "✓ 自检⑧：WALKS 基线生效（WALKS=0 · SKIPPED_WALK=2）"
  else
    echo "✗ 自检⑧：WALKS 基线未生效（WALKS=$got · SKIPPED_WALK=${skipw:-?}，应 0 / 2）" >&2
    printf '%s\n' "$out" | sed 's/^/    /' >&2
    rc=2
  fi

  # ── 前置面：基线件不可读 / 空基线 ⇒ 必须 rc=2（不许静默退回「只报数」）──
  # 负控：把这条判断删掉（= 丢功能）时，本自检必须红 —— 否则「基线读不到」会静默变绿。
  local b_rc=0 b_out self="${BASH_SOURCE[0]:-$0}"
  b_out=$(bash "$self" --root "$tmp" --baseline "$tmp/no-such-baseline.txt" 2>&1); b_rc=$?
  if [ "$b_rc" = "2" ] && printf '%s\n' "$b_out" | grep -q '基线不可读'; then :; else
    echo "✗ 自检⑨a：--baseline 指向不存在的件 ⇒ rc=${b_rc} · $(printf '%s\n' "$b_out" | head -1)（应 rc=2 且点名「基线不可读」）" >&2
    rc=2
  fi
  b_out=$(bash "$self" --root "$tmp" --baseline "" 2>&1); b_rc=$?
  if [ "$b_rc" = "2" ] && printf '%s\n' "$b_out" | grep -q '基线不可读'; then
    echo "✓ 自检⑨：基线件不存在 / 空基线 ⇒ rc=2（不静默退回只报数）"
  else
    echo "✗ 自检⑨：--baseline \"\" ⇒ rc=${b_rc} · $(printf '%s\n' "$b_out" | head -1)（应 rc=2 且点名「基线不可读」）" >&2
    rc=2
  fi

  rm -rf "$tmp"
  if [ "$rc" -eq 0 ]; then
    echo "⇒ 自检 全过（rc=0）"
  else
    echo "⇒ 自检 失败（rc=2）：本尺不可信，先修脚本再量真仓" >&2
  fi
  return "$rc"
}

if [ "$SELF_TEST" -eq 1 ]; then
  run_self_test
  exit $?
fi

# ── 主流程 ───────────────────────────────────────────────────────────────────
[ -d "$ROOT" ] || { echo "determinism-lint: 根目录不存在：$ROOT ⇒ rc=2（不给结论）" >&2; exit 2; }
[ -d "$ROOT/core" ] || { echo "determinism-lint: 根下没有 core/：$ROOT ⇒ rc=2（不给结论）" >&2; exit 2; }
if [ -n "$VIOLATIONS" ]; then
  [ -r "$VIOLATIONS" ] || { echo "determinism-lint: 违例清单不可读：$VIOLATIONS ⇒ rc=2（不给结论）" >&2; exit 2; }
  python3 - "$(cd "$ROOT" && pwd)" "$VIOLATIONS" "$TODAY" <<'PYDET'
import datetime
import os
import re
import sys

root, ledger, today = sys.argv[1], sys.argv[2], sys.argv[3]
today = today or datetime.date.today().isoformat()
HIT_RE = re.compile(r"time\.(Now|Sleep)[ \t]*\(")


def codepart(s):
    out, q, esc, i, n = [], "", False, 0, len(s)
    while i < n:
        ch = s[i]
        if q == '"':
            if esc:
                esc = False
            elif ch == "\\":
                esc = True
            elif ch == '"':
                q = ""
            i += 1
            continue
        if q == "`":
            if ch == "`":
                q = ""
            i += 1
            continue
        if ch == '"':
            q = '"'; i += 1; continue
        if ch == "`":
            q = "`"; i += 1; continue
        if ch == "/" and i + 1 < n and s[i + 1] == "/":
            break
        out.append(ch); i += 1
    return "".join(out)


def scan_file(path):
    hits = []
    try:
        with open(path, "r", encoding="utf-8", errors="replace") as f:
            for no, line in enumerate(f, 1):
                m = HIT_RE.search(codepart(line.rstrip("\n")))
                if m:
                    hits.append((no, "sleep" if m.group(1) == "Sleep" else "now"))
    except OSError:
        return None
    return hits


def valid_date(x):
    if not re.fullmatch(r"\d{4}-\d{2}-\d{2}", x or ""):
        return False
    try:
        datetime.date.fromisoformat(x)
        return True
    except ValueError:
        return False


if not valid_date(today):
    print("determinism-lint: --today 不是 YYYY-MM-DD：%s ⇒ rc=2" % today, file=sys.stderr)
    sys.exit(2)
try:
    raw = open(ledger, "r", encoding="utf-8").read().splitlines()
except OSError as e:
    print("determinism-lint: 违例清单不可读：%s（%s）⇒ rc=2" % (ledger, e), file=sys.stderr)
    sys.exit(2)

entries, invalid, seen = [], [], set()
for no, ln in enumerate(raw, 1):
    if not ln.strip() or ln.lstrip().startswith("#"):
        continue
    cols = ln.split("\t")
    if len(cols) < 4:
        invalid.append("列数不足（要 4 列 path/occurrence/rule/due）：第 %d 行" % no)
        continue
    path, occ, rule, due = cols[0].strip(), cols[1].strip(), cols[2].strip(), cols[3].strip()
    bad = ""
    if not path.startswith("core/") or os.path.isabs(path) or ".." in path.split("/"):
        bad = "路径越根或不在 core/：%s" % path
    elif not re.fullmatch(r"[1-9]\d*", occ):
        bad = "occurrence 不是正整数：%r" % occ
    elif rule not in ("now", "sleep"):
        bad = "rule 不是 now/sleep：%r" % rule
    elif not due:
        bad = "缺到期日"
    elif not valid_date(due):
        bad = "到期日不是 YYYY-MM-DD：%r" % due
    if bad:
        invalid.append("%s：第 %d 行 %s" % (bad, no, ln))
        continue
    key = (path, int(occ))
    if key in seen:
        invalid.append("键重复（%s 第 %s 处）：第 %d 行" % (path, occ, no))
        continue
    seen.add(key)
    entries.append({"path": path, "occ": int(occ), "due": due, "row": no})

cache = {}
live = disposed = expired = unexpired = 0
reds, reports = [], []
for e in entries:
    p = e["path"]
    if p not in cache:
        cache[p] = scan_file(os.path.join(root, p))
    hits = cache[p]
    if hits is None:
        invalid.append("件不存在/不可读：%s（第 %d 行）" % (p, e["row"]))
        continue
    if e["occ"] > len(hits):
        disposed += 1
        reports.append("已处置  %s（原第 %d 处已无命中）· 到期 %s" % (p, e["occ"], e["due"]))
        continue
    line_no, rule = hits[e["occ"] - 1]
    live += 1
    tag = "%s:%d  [%s]" % (p, line_no, rule)
    if today > e["due"]:
        expired += 1
        reds.append("RED 过期未处置  %s · 到期 %s（今天 %s）" % (tag, e["due"], today))
    else:
        unexpired += 1
        if os.environ.get("ZERG_DET_QUIET") != "1":
            reports.append("报告 未过期  %s · 到期 %s" % (tag, e["due"]))

for why in invalid:
    reds.append("RED 清单条目无效  " + why)

print("# 违例清单 %s · 今天 %s" % (ledger, today))
print("# 条数=%d  在盘=%d  已处置=%d  过期未处置=%d  未过期=%d  无效条=%d"
      % (len(entries) + len(invalid), live, disposed, expired, unexpired, len(invalid)))
for x in reports:
    print(x)
for x in reds:
    print(x)
rc = 1 if (invalid or expired) else 0
print("RC=%d" % rc)
sys.exit(rc)
PYDET
  exit $?
fi
if [ "$HAVE_BASELINE" -eq 1 ]; then
  [ -r "$BASELINE" ] || { echo "determinism-lint: 基线不可读：$BASELINE ⇒ rc=2（不给结论）" >&2; exit 2; }
fi
if [ "$FAIL_ON_NEW" -eq 1 ] && [ "$HAVE_BASELINE" -eq 0 ]; then
  echo "determinism-lint: --fail-on-new 需要 --baseline ⇒ rc=2（不给结论）" >&2
  exit 2
fi

ROOT_ABS=$(cd "$ROOT" && pwd)
files=()
while IFS= read -r f; do
  files+=("$f")
done < <(find "$ROOT_ABS/core" -type f -name '*_test.go' | LC_ALL=C sort)

# 路径统一带末尾 /，好让 awk 里 substr 剥前缀
out=$(scan "$ROOT_ABS/" "$BASELINE" ${files[@]+"${files[@]}"})
rc=$?
if [ "$rc" -ne 0 ] && [ -z "$out" ]; then
  echo "determinism-lint: 扫描失败 ⇒ rc=2（不给结论）" >&2
  exit 2
fi
printf '%s\n' "$out"

out_walks=$(scan_walks "$ROOT_ABS/" "$BASELINE" ${files[@]+"${files[@]}"})
rcw=$?
if [ "$rcw" -ne 0 ] && [ -z "$out_walks" ]; then
  echo "determinism-lint: WALKS 扫描失败 ⇒ rc=2（不给结论）" >&2
  exit 2
fi
printf '%s\n' "$out_walks"

hits=$(printf '%s\n' "$out" | sed -n 's/^HITS=//p')
hits=${hits:-0}
walks=$(printf '%s\n' "$out_walks" | sed -n 's/^WALKS=//p')
walks=${walks:-0}
if [ "$DRY_RUN" -eq 1 ]; then
  echo "（--dry-run）只报不判：本趟不改任何文件，命中数 HITS=$hits / WALKS=$walks 不影响退出码"
  exit 0
fi
if [ "$FAIL_ON_NEW" -eq 1 ] && { [ "$hits" -gt 0 ] || [ "$walks" -gt 0 ]; }; then
  exit 1
fi
exit 0
