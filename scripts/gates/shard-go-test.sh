#!/usr/bin/env bash
# shard-go-test.sh —— 贵步分片并发执行器 + 「分片包集并集==全集 且 两两交集空、空片必红」机检
# ─────────────────────────────────────────────────────────────────────────────────────────
# 为什么存在（2026-09-29 · 全量提速第一批件③）：现读 `scripts/gates/precommit-gates.sh:1858-1861`
#   四条 `go test ./... -count=1` / `go test -race ./... -count=1`（core·agent 各两条）是**整模块单进程**
#   串行跑；`:1914/:1935` 两条 `cargo test` 同形。整模块单进程 = 墙钟 = 全包之和，且吃单核 ⇒
#   在 25 min 全链里是**最贵的一段**。本件按**包**分片并发，把墙钟压到「最慢一片」。
#
# ★★ 硬线（不许打折）：判据一个都不改 —— 同一份 `go test`（同 `-count=1` / 同 `-race` / 同 `-timeout`），
#    只是**怎么切**变了。切错了（漏包 / 重包 / 空片）必须**红**，不许静默少跑。
#
# 用法
#   shard-go-test.sh --module core --shards 4 --race 0 --outdir /tmp/x [--count 1] [--timeout 10m]
#     ★ `--race` 认 **1/0 闭集**：`1` 加 `-race` · `0`/空 **不加**（缺省即 0 = 不加）。
#     ★ `--timeout` 缺省 = **10m = `go test` 默认预算**（不许默默放宽原串预算 ⇒ 不同模块各传各的）。
#   shard-go-test.sh --module wall --cargo --shards 2 --outdir /tmp/x
#   shard-go-test.sh --verify-only --manifest /tmp/x/shard-manifest-core.json --module core
#
# ── 包内测试级分片（2026-09-30 · 提速第二批件甲）────────────────────────────────────────────
#   病（现读实测）：按**包**分片已到顶 —— `core/cmd/zerg` **单包 55.3s**（`-race` 档同量级）就是
#   整个 `core: go test` 步的下限（Amdahl 地板），其余三片的包 8–17s 全在这一片里空等。
#   治法：把那个**单包**的**顶层测试名**再切成 N 组，各组并发跑 `go test -run '^(A|B|C)$' <包>`。
#   硬线照旧、一条不放：并集 == 该包测试全集 · 两两交集空 · **空组必红**；`-count`/`-race`/`-timeout`
#   一字不改，只是「一次跑整包」变成「N 次各跑一个子集」。
#   shard-go-test.sh --module . --shards 4 --race 0 --count 1 --timeout 25m \
#     --intra-pkg ./cmd/zerg --intra-shards 4 --outdir /tmp/x
#     ★ `--intra-pkg` 走**后缀命中**（`./cmd/zerg` 命中 `github.com/…/core/cmd/zerg`），必须**恰好命中 1 个包**。
#     ★ 该包**从包分片的面里摘掉**（否则它既按包跑又按测试组跑 = 双跑）；包分片的面 = 全集减该包。
#   shard-go-test.sh --verify-only --intra-manifest /tmp/x/intra-manifest-core.json --module .
#   shard-go-test.sh --module core --affected [--count 1] [--timeout 25m] [--shuffle on|<种子>]
#     ★ 受影响包档（B3 · 2026-10-06 · 快速档止损）：只跑**本批改动件反推出的包** —— 由已改
#     `.go` 件（已跟踪改动 ＋ 已暂存 ＋ 未跟踪新增）反推所属包 ⇒ 去重 ⇒ `go test`。
#     **零改动 ⇒ 空转（rc=0 · 不判红）**；模块面有改动 `.go` 件却推不出任何包 ⇒ **反推失效 rc=2**。
#     它是**子集**档 ⇒ 不套「并集==全集」那三腿（那三腿判的是 partition）。
#   shard-go-test.sh --module core --affected --list-affected   # 只列受影响包、不跑（只读取证档）
#
# ── `--shuffle`（task -04 · 治「整包测试互相污染」）──────────────────────────────────────────
#   病（三次实测）：整包跑红、单跑绿、重发即过 —— 例 `TestFFPSelfTest` /
#   `TestZergEggSelfTestCLIBothHalves` / `TestZergEggMediaPathFourStates` / `TestGapEnvTiers_*`（TMPDIR）/
#   `TestSkillsRefsNoNewDangling`（技能库基线 331→332）⇒ 测试之间**共享状态**（顺序依赖），
#   而「工作树在变」那把指纹闸看不见它。治法 = 把**顺序**变成受控变量：
#     `--shuffle on`     ⇒ 给 `go test` 加 `-shuffle=<种子>`（等价 `-shuffle=on`），种子 = **当下时钟秒数**；
#     `--shuffle <数字>` ⇒ 用给的种子（**回放档**：红时照抄日志里那一行）；
#     `off`/缺省        ⇒ 不加（其余四条全量步一字不动）。
#   种子与**一行可直接回放的命令**（显式包清单 · 不依赖当时改动集）打进 stdout ⇒ 落进步日志。
#   ★ 作用面：**只作用于 `--affected` 档**（`--shards`/`--intra-pkg` 等分片档今天不接这个旗标 ⇒
#     给它们加 `--shuffle` 是**空转**，不是假绿：那些档的 `go test` 命令里本来就一个 `-shuffle` 都没有）。
#   ★ 只改「按什么顺序跑」，不改判据：同 `-count`/`-race`/`-timeout`/同包集，一条断言不放宽。
#
# 退码（照拄门脚本三档）：0 绿 · 1 有失败片 · 2 **不给结论**（空片 / 并集≠全集 / 交集非空 / 分不出来）
set -uo pipefail

mod=""; shards=1; race=0; outdir=""; count=1; tmo="10m"; cargo=0; verify_only=0; manifest=""
intra_pkg=""; intra_shards=0; intra_man=""; affected=0; list_affected=0
shuffle="off"; shuffle_seed=""; shuffle_flag=""
# ★ 单实例闸要**原始 argv** 去 re-exec 本脚本：下面的解析循环会把 `$@` 一路 `shift` 空 ⇒ 先存一份。
_shard_argv=("$@")
while [ "$#" -gt 0 ]; do
  case "$1" in
    --module) mod="$2"; shift 2 ;;
    --shards) shards="$2"; shift 2 ;;
    --race)   race="$2"; shift 2 ;;
    --outdir) outdir="$2"; shift 2 ;;
    --count)  count="$2"; shift 2 ;;
    --timeout) tmo="$2"; shift 2 ;;
    --cargo)  cargo=1; shift ;;
    --verify-only) verify_only=1; shift ;;
    --manifest) manifest="$2"; shift 2 ;;
    --intra-pkg) intra_pkg="$2"; shift 2 ;;
    --intra-shards) intra_shards="$2"; shift 2 ;;
    --intra-manifest) intra_man="$2"; shift 2 ;;
    --affected)      affected=1; shift ;;
    --list-affected) affected=1; list_affected=1; shift ;;
    --shuffle)       shuffle="$2"; shift 2 ;;
    *) printf '✗ 未知参数: %s\n' "$1" >&2; exit 2 ;;
  esac
done
[ -n "${mod}" ] && [ -d "${mod}" ] || { printf '✗ --module 不是目录: %s ⇒ 不给结论(2)\n' "${mod}" >&2; exit 2; }
case "${shards}" in ''|*[!0-9]*) printf '✗ --shards 必须正整数\n' >&2; exit 2 ;; esac
[ "${shards}" -ge 1 ] || { printf '✗ --shards 必须 ≥1\n' >&2; exit 2; }

# ── `--race` 闭集 1/0（缺口：用法写 `--race 0`，实现却 `race=0` + `${race:+ -race}` ⇒ `0` 非空 ⇒ 恒加 -race
#    ⇒ 照用法接会把「非 race 步」跑成 race 档 = 判据被改）。闭集外（含 2/-1/x）⇒ rc=2 不给结论。
case "${race}" in
  ''|0) race=0 ;;
  1)    race=1 ;;
  *)    printf '✗ --race 只认 1/0 闭集（1=加 -race · 0/空=不加）：%s ⇒ 不给结论(2)\n' "${race}" >&2; exit 2 ;;
esac
race_flag=""; [ "${race}" = "1" ] && race_flag=" -race"

# ── `--shuffle` 闭集 `off|on|<数字种子>`（task -04）─────────────────────────────────────────
#   ① `off`/空 ⇒ 不加（缺省；四条全量步与既有调用方**一字不动**）；
#   ② `on` ⇒ 加 `-shuffle=<种子>`，种子 = **当下时钟秒数**（「等价 `-shuffle=on`」，但种子事后可读、
#      失败可照抄复现 —— Go 自带的 `-shuffle=on` 只把种子打在输出的 `-test.shuffle` 行里，日志一被
#      截断/重定向就丢）；
#   ③ `<数字>` ⇒ 用给的种子（**回放档**：日志里那行含种子，照抄即同一顺序）。
#   闭集外（含 `2`/`yes`/`1.5`）⇒ **rc=2 不给结论**（同 `--race` 的口径：不猜）。
case "${shuffle}" in
  ''|off) shuffle=0 ;;
  on)     shuffle=1 ;;
  *[!0-9]*) printf '✗ --shuffle 只认 off / on / <数字种子>：%s ⇒ 不给结论(2)\n' "${shuffle}" >&2; exit 2 ;;
  *)      shuffle=1; shuffle_seed="${shuffle}" ;;
esac
if [ "${shuffle}" = "1" ]; then
  [ -n "${shuffle_seed}" ] || shuffle_seed="$(date +%s)"
  shuffle_flag=" -shuffle=${shuffle_seed}"
fi

# ── 单实例闸（缺口 `GAP-20260927-214` 的**延伸面** · 2026-09-30 laneB274-gofix2 落）──────────────
#   病（现读亲核）：门脚本本体的单实例闸（`precommit-gates.sh:511-556`）只盖「同一把门跑两趟」，
#   **拦不住同一个 `--outdir` 被两趟分片器双写**。四条 go 步命令串里的 `--outdir` 是**写死常量**
#   （现读 `zerg gate find shard-go-test.sh`：`--outdir /tmp/zerg-shard-core` · `-race` 那条 =
#   `/tmp/zerg-shard-core-race`）⇒ 两个不同的门跑落到**同一批** `shard-*.log` / `intra-*.log` 上
#   ⇒ 两个进程对着同一个件写（laneB272 已用 `od -c` 证实：偏移 56 起是另一份输出的头）⇒ 内容交错
#   ⇒ **假红**。治法：照抄门脚本本体那把闸的形状（内核 `flock(LOCK_EX|LOCK_NB)` · 无 TTL ·
#   fail-open · 锁落**仓外** · macOS 无 `flock(1)` ⇒ 用 `perl … exec @ARGV` **原地续跑**、不起后台）。
#   锁键 = **仓根**（2026-10-01 人拍：由 `--outdir` 规范化绝对路径 sha16 **改为仓根** sha16）——
#   ⇒ 同一仓内**不论 `--outdir` 是否相同**都不许两趟分片器同时在飞（原口径下「不同 outdir 互不相干」
#   正是漏面：`--outdir` 是调用方可任意指定的参数 ⇒ 换个 outdir 就能绕开单实例闸）。
#   ★ 「纯仓根、不加趟令牌」的现读依据（2026-10-01 现读 `precommit-gates.sh`）：
#     · 分片器的唯一接线面 = `precommit-gates.sh` 四条 go 步（现读 2054–2057 · 各带写死 `--outdir`）；
#     · 这四条步由 `run_suite` 的 `while` 循环**逐条串行**调度（现读 696–706：`run_step` 无 `&`、
#       无并行派发）⇒ **同一趟门跑内分片器不会被并发调起多次** ⇒ 纯仓根键**不会把自己的四条步互斥掉**；
#     · 分片器自身「拿锁后原地 re-exec」那一步靠 `shard_pid_in_own_tree`（持锁者=本趟自身）放行 ⇒ 真重入不受影响。
#   ⇒ 若将来有「同一趟门跑内多条分片步并行调度」或「同趟内多模块并行」的改动，锁键必须**同批**改成
#     「仓根 + 趟令牌」（趟令牌取现成的 `ZERG_LANE_TOKEN`），否则会把自己的并行步互斥成 rc=2。
#   判据一字不改：`go test`/`cargo test` 的命令行、包集、`-p`/`-race`/`-count`/`-timeout`、
#     分片机检三条腿（并集==全集 / 两两交集空 / 空片必红）**全部原样**。本闸只加「同一**仓根**
#     不许两趟同时在飞」；拿不到锁 ⇒ **rc=2 不给结论**（不排队、不叠加、不静默少跑）。
#   ★ 只对**真跑档**入闸：`--verify-only`（事后复判**已存在**的 outdir）不写 `shard-*.log` ⇒ 不入闸。
#   ★ 关闸（逃生口）：`SHARD_GO_TEST_NO_LOCK=1` **必须**同带 `SHARD_GO_TEST_NO_LOCK_REASON=<理由>`
#     ⇒ 入审计（append-only jsonl · 落**锁目录**=仓外，不往工作树写件）；缺理由 ⇒ rc=2（不给结论）。
# shard_lock_dir —— 锁目录（**仓外** · 默认 `${TMPDIR}/zerg-shard-instance`）。
shard_lock_dir() {
  printf '%s' "${ZERG_SHARD_LOCK_DIR:-${TMPDIR:-/tmp}/zerg-shard-instance}"
}

# shard_repo_root —— 本仓「仓根」绝对路径（**锁键真源**）。
#   现读确认口径：`core/` / `agent/` 均**不是**嵌套 git 仓（主仓只有一个顶层 `.git`）⇒ `git
#   rev-parse --show-toplevel` 从模块目录（步的 cwd = `${REPO_ROOT}/core|agent`）或脚本自身目录
#   都能稳定取到同一个仓根。取法（按可靠度）：
#     ① `git rev-parse --show-toplevel`（先按 cwd，再按本脚本自身目录）
#     ② 脚本上溯锚点：从脚本所在目录逐级上找 `.git`
#   两法都取不到（不在 git 仓内 / 无 git）⇒ 返回 2 ⇒ 调用处 **fail-closed**（判不了仓根就不开跑）。
shard_repo_root() {
  local r d
  r="$(git rev-parse --show-toplevel 2>/dev/null || true)"
  [ -n "${r}" ] || r="$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel 2>/dev/null || true)"
  if [ -n "${r}" ]; then printf '%s' "${r}"; return 0; fi
  d="$(cd "$(dirname "${BASH_SOURCE[0]}")" 2>/dev/null && pwd)" || d=""
  while [ -n "${d}" ]; do
    [ -e "${d}/.git" ] && { printf '%s' "${d}"; return 0; }
    [ "${d}" = "/" ] && break
    d="$(dirname "${d}")"
  done
  return 2
}

shard_instance_lock_path() {
  local root; root="$(shard_repo_root)" || return 2
  printf '%s/shard-%s.lock' "$(shard_lock_dir)" \
    "$(python3 -c 'import hashlib,sys,os;print(hashlib.sha256(os.path.abspath(sys.argv[1]).encode()).hexdigest()[:16])' "${root}")"
}

shard_nolock_audit() {
  local reason="${SHARD_GO_TEST_NO_LOCK_REASON:-}"
  if [ -z "${reason}" ]; then
    printf '✗ 分片器单实例闸：`SHARD_GO_TEST_NO_LOCK` 置位但缺 `SHARD_GO_TEST_NO_LOCK_REASON` ⇒ **不给结论(rc=2)**\n' >&2
    printf '   （硬线：跳过必留痕 —— 补上理由，或别关闸）\n' >&2
    return 2
  fi
  local dir; dir="$(shard_lock_dir)"
  mkdir -p "${dir}" 2>/dev/null || true
  printf '{"t":"%s","event":"no_lock","tool":"shard-go-test.sh","pid":%d,"outdir":"%s","reason":"%s"}\n' \
    "$(date -u +%FT%TZ)" "$$" "${outdir:-.}" "${reason//\"/\\\"}" \
    >>"${dir}/no-lock-audit.jsonl" 2>/dev/null || true
  printf '⚠ 分片器单实例闸**显式关闸**（SHARD_GO_TEST_NO_LOCK=1）· 已入审计 `%s/no-lock-audit.jsonl` · 理由=%s\n' \
    "${dir}" "${reason}" >&2
  return 0
}

# shard_pid_in_own_tree <pid> —— 该 pid 是否落在**本趟自家祖链**上
#   （含 `$$` 自身：`exec` 换镜像不换 pid ⇒ 本趟 re-exec 档与持锁者**同 pid**，必须算「自家」）。
#   判据 = 从 `$$` 起沿 `ps -o ppid=` 上溯，逐级比对；取不到 / 非数字 / 到头 ⇒ 不算自家（fail-closed：
#   判不了就不放行，按新拿锁走）。用途见下面 `shard_instance_acquire` 的重入判定。
shard_pid_in_own_tree() {
  local want="$1" p n=0
  [ -n "${want}" ] || return 1
  case "${want}" in *[!0-9]*) return 1 ;; esac
  p="$$"
  while [ -n "${p}" ] && [ "${p}" != "0" ] && [ "${n}" -lt 64 ]; do
    [ "${p}" = "${want}" ] && return 0
    p="$(ps -o ppid= -p "${p}" 2>/dev/null | tr -d ' \n')"
    n=$((n + 1))
  done
  return 1
}

# shard_instance_acquire "$@"
#   —— 拿到锁后**原地 exec 本脚本**（同口径照抄门脚本本体那一把：`precommit-gates.sh` 的 `gate_instance_acquire`）。
#   重入判定（2026-10-01 · 缺口 GAP-20261001-24 收口）：`SHARD_GO_TEST_LOCK_HELD=1` 置位**且**
#   锁文件持锁者 `pid:` 行落在本趟自家祖链上（见 `shard_pid_in_own_tree`）⇒ 直接放行（**真重入**，
#   不重复拿锁）；置位但持锁者不在自家祖链 ⇒ **不盲信**，按新拿锁走（落下面正常路径）。
#
# ★★ 2026-10-27 实测纠错（缺口「分片器闸不持锁」· 与门脚本本体同一病灶、逐字同形）：
#   原来这里写的是「锁随同一 fd 交给子进程（**fd 无 CLOEXEC**）」—— **那是错的**。perl 给**所有新开 fd
#   缺省打 `FD_CLOEXEC`**（`$^F` 缺省 = 2：0/1/2 之外都不跨 `exec`；`perldoc perlvar` 的 `$^F` 即此义）
#   ⇒ `sysopen` 拿到的 fd 3 带 CLOEXEC ⇒ 下一行 `exec @ARGV` **当刻把它关掉** ⇒ flock 随 fd 一起没
#   ⇒ **分片器全程不持锁**（实测：一次 `--shards 2` 全程 0/N 帧 HELD、`lsof` 空）。
#   锁挂在 **open file description** 上（不是 fd 号）：只要还有一个活着的 fd 指向它，锁就在。
#   ⇒ 拿锁的 perl 写手必须**清 CLOEXEC + 钉固定 fd 号**，子壳才知道该关哪一个（现 = 9 · 见 `SHARD_LOCK_FD`）。
#   ★ fail-open 的**边界**（2026-10-27 收窄 · 同门脚本本体 07/07b/08 口径）：凡「拿不到锁 / 锁留不住」的**结构错**
#     一律 fail-closed —— `mkdir` 建不出锁目录（07s/22）· `sysopen` 开不了锁件（07/22）· `fcntl(F_SETFD,0)`
#     清不掉 CLOEXEC（27）· `dup2(…,9)` 钉不住 9（27）⇒ **rc=2 不给结论**。后三支改前都是 `exec @ARGV`
#     **重入自身**：`sysopen` 支 **无界空转**（实测 3 s 35 次 / 10 s 130 次 · 一步不跑 · 永不退），
#     清 CLOEXEC / 钉 fd 两支重入 **1** 次后 **不持锁照跑**（单实例闸静默失效 ⇒ 同一批 `shard-*.log` 可被双写）。
#   ★ MAC 上**没有 `flock(1)`**（现读 `which flock` rc=1）⇒ 只能走 perl。
shard_instance_acquire() {
  if [ -n "${SHARD_GO_TEST_NO_LOCK:-}" ]; then shard_nolock_audit "$@"; return $?; fi
  # ★ 旧写法是 `[ "${SHARD_GO_TEST_LOCK_HELD:-0}" = "1" ] && return 0` —— **盲信环境变量**：
  #   变量人人可置、且内层从外层继承 ⇒ 即便同一**仓根**已有在飞的分片趟（别的持锁者
  #   正握锁、正拿着那把锁），置位这一个变量就能跳过取锁、直接开跑 ⇒ 单实例闸被绕（日志双写 ⇒ 假红）。
  #   ⇒ 改为**读锁文件 `pid:` 行 ＋ 祖链判定**：持锁者就是本趟自己或其祖先才放行；否则按新
  #   拿锁走 ⇒ 置位但持锁者不在自家祖链（伪造 / 串味的变量）**不再能绕闸**。
  if [ "${SHARD_GO_TEST_LOCK_HELD:-0}" = "1" ]; then
    local _lk_holder
    _lk_holder="$(awk '/^pid:/{print $2; exit}' "$(shard_instance_lock_path)" 2>/dev/null || true)"
    if shard_pid_in_own_tree "${_lk_holder}"; then return 0; fi
  fi
  [ "${verify_only}" = "1" ] && return 0
  # ★ 受影响包档（--affected / --list-affected · B3）：只写**按名区分的自身清单件**、不写共享
  #   `shard-*.log` ⇒ 与 `--verify-only` 同口径**不入单实例闸**（否则会与在飞的全量分片趟互斥成
  #   rc=2 ＝ 假 BLOCKED，把快速档的每一次提交都堵住）。
  { [ "${affected}" = "1" ] || [ "${list_affected}" = "1" ]; } && return 0
  local lk
  if ! lk="$(shard_instance_lock_path)"; then
    printf '✗ 分片器单实例闸：取不到**仓根**（不在 git 仓内 / 无 git）⇒ 判不了锁键 ⇒ **不给结论(rc=2)**\n' >&2
    return 2
  fi
  local _mderr
  if ! _mderr="$(mkdir -p "$(dirname "${lk}")" 2>&1)"; then
    printf '✗ 分片器单实例闸：建不了锁目录（%s）：%s ⇒ 拿不到锁 ⇒ **不给结论(rc=2)** · 一步都没跑\n' \
      "$(dirname "${lk}")" "${_mderr:-未知原因}" >&2
    printf '   （清法：让该路径可建/可写，或显式 SHARD_GO_TEST_NO_LOCK=1 SHARD_GO_TEST_NO_LOCK_REASON=<理由> 无锁照跑（入审计））\n' >&2
    return 2
  fi
  SHARD_GO_TEST_LOCK_HELD=1 SHARD_LOCK_OUTDIR="${outdir:-.}" exec perl -e '
    use Fcntl qw(:flock O_RDWR O_CREAT LOCK_EX LOCK_NB F_SETFD);
    use POSIX ();
    my $lk = shift @ARGV;
    my $fh;
    sysopen($fh, $lk, O_RDWR|O_CREAT) or do {
      print STDERR "✗ 分片器单实例闸：开不了锁文件（${lk}）：$! ⇒ 拿不到锁 ⇒ **不给结论(rc=2)** · 一步都没跑\n";
      print STDERR "   （改前此路 fail-open 会 exec 重入自身 ⇒ 无限空转；清法：chmod/chown 让锁件可写，或显式 SHARD_GO_TEST_NO_LOCK=1 SHARD_GO_TEST_NO_LOCK_REASON=<理由>）\n";
      exit 2 };
    flock($fh, LOCK_EX|LOCK_NB) or do {
      print STDERR "✗ 同一**仓根**已有在飞的分片趟（单实例闸 · 缺口 GAP-20260927-214）⇒ 拒绝并发 · 不给结论 · rc=2\n";
      my $rec = "";
      if (open(my $r, "<", $lk)) { local $/; $rec = <$r>; close($r); }
      print STDERR "  持锁者: $_\n" for grep { /\S/ } split(/\n/, $rec);
      # ★ 孤儿锁判据（2026-10-27「分片器闸不持锁」同批）：锁被持有，但锁件记的持锁 pid **已不在进程表**
      #   ⇒ 持锁者不是在飞的分片趟，而是某趟分片器**留下的后代进程**（它把闸 fd 9 扛过了那一趟）。这不是
      #   并发，是**漏**：必须点名实际持有者，否则人只会看到「已有在飞的分片趟」而找不到那个进程。
      my ($hp) = $rec =~ /^pid:\s*(\d+)/m;
      if (!defined($hp) || !kill(0, $hp)) {
        print STDERR "  ✗ 判为**孤儿锁**：锁件记的持锁 pid=", (defined $hp ? $hp : "?"),
          " 已不在进程表，而 flock 仍被持有\n";
        print STDERR "     ⇒ 扛锁的是**某趟分片器的后代进程**（闸 fd 9 被它继承、活过了那一趟）\n";
        my @h;
        # ★ 排除**本进程自己**：判孤儿锁时本进程已经 sysopen 了锁件（还没拿到 flock）⇒ lsof 会把它
        #   一并列出来（实测：错把诊断者自己当成扛锁者）。真正的扛锁者是**别的** pid。
        if (open(my $ls, "-|", "lsof", "-w", "-t", $lk)) { while (<$ls>) { chomp; push @h, $_ if /^\d+$/ && $_ != $$ } close($ls) }
        if (@h) {
          print STDERR "     实际持有该 fd 的进程（lsof）: @h\n";
          # ★ 这里**不许**写「把 stderr 丢进 /dev/null」那种收尾：会多出一处「未登记绕闸形态」
          #   （F01-DEVNULL）⇒ 撞登记册棘轮（只许减不许增）。ps 用 `open "-|"` 直起、不经 shell，
          #   拿不到就空着 ⇒ 天然没有 stderr 噪音。
          for my $p (@h) { my $d = "";
                           if (open(my $ps, "-|", "ps", "-o", "pid=,ppid=,etime=,command=", "-p", $p)) { local $/; $d = <$ps>; close($ps) }
                           # ★ chomp 必须在 `local $/` 的块**外面**：块内 $/ 是 undef ⇒ chomp 什么也不做
                           #   （实测：块内 chomp 会留下行尾换行 ⇒ 每条 ps 后面多一个空行）。
                           chomp $d;
                           $d = substr($d, 0, 160) . "…" if length($d) > 160;
                           print STDERR "       $d\n" if $d }
        } else {
          print STDERR "     点名不到持有者（lsof 缺/无权限）⇒ 自查：lsof ${lk}\n";
        }
        print STDERR "     清法：kill 掉上列进程（它们是**后代**，不是分片趟本体）／等它们退出；flock 不可被抢\n";
      }
      print STDERR "  本发一步都没跑（不排队、不叠加 · 日志不会被双写）\n";
      exit 2 };
    seek($fh,0,0); truncate($fh,0);
    print $fh "pid: $$\nstart: ", scalar(gmtime), "\noutdir: ",
      (defined $ENV{SHARD_LOCK_OUTDIR} ? $ENV{SHARD_LOCK_OUTDIR} : ""), "\n";
    $fh->flush;
    # ★★ 闸 fd = **清 CLOEXEC** + **钉固定号 9**（2026-10-27「分片器闸不持锁」收口 · 机理见上方注释）────
    #   ① `fcntl(F_SETFD,0)`：清掉 perl 缺省打的 FD_CLOEXEC（不清 ⇒ 下一行 exec 就把它关掉）。
    #      ★ 返回值坑：perl 的 fcntl 成功时返回字符串 `"0 but true"`（布尔真、数值 0）⇒ 这里**不比真假**，
    #      显式比 -1（别赌「or 恰好能判」这种巧合，换版本就翻）。
    #   ② `POSIX::dup2(…,9)`：把同一个 open file description 钉到固定 fd 9（dup2 出来的 fd 按 POSIX
    #      **不带** CLOEXEC ⇒ 与 ① 互为双保险）⇒ 子壳才知道该关哪一个号（`shard_close_lock_fd`）。
    #   锁挂在 OFD 上、不挂在 fd 号上：dup2 只是多一个引用，close 原 fd 不影响锁（引用仍 ≥ 1）。
    my $fr = fcntl($fh, F_SETFD, 0);
    if (!defined($fr) || $fr == -1) {
      # ★★ 2026-10-27（缺口「锁 acquire fail-open 重入」· 与门脚本本体 07b/17 **逐字同规**）：
      #   改前这一支是 `exec @ARGV`，而 @ARGV 就是「bash + 本脚本 + 原参数」⇒ **重入自身**，且重入后**不持锁照跑**：
      #   重入那一趟的放行判据（`SHARD_GO_TEST_LOCK_HELD=1` ＋ 锁件 `pid:` 行 == 本 pid · `exec` 不换 pid）恰好成立
      #   ⇒ 直接 return 0 往下跑 ⇒ 单实例闸**静默失效**（两趟可同时跑 · 同一批 `shard-*.log` 被双写 ⇒ 假红），
      #   而**退码仍是 0/1**、只在 stderr 留一行 ⚠ ⇒ 人看不出「这趟根本没拿锁」。
      #   ⇒ 改 **fail-closed**：拿不到锁就当场给结论（rc=2 = 「不给结论」· 与 sysopen 那支同档），**不再 exec**
      #   ⇒ 没有第二趟进门就没有重入（终止性靠**结构**，不靠「锁件 pid 恰好对上」这种状态巧合）。
      #   ✗ 不选「加重入标记」：只把 fail-open 提前一步，锁照样没拿到；✗ 不选「重试/退避」：fcntl/dup2 失败是
      #     结构错（EBADF/EMFILE…），不会自己转好。要**有意的**无锁照跑 ⇒ 走现成一等口子
      #     `SHARD_GO_TEST_NO_LOCK=1` ＋ `SHARD_GO_TEST_NO_LOCK_REASON=<理由>`（入审计）。
      print STDERR "✗ 分片器单实例闸：清不掉 FD_CLOEXEC（${lk}）：$! ⇒ 锁**留不住** ⇒ **不给结论(rc=2)** · 一步都没跑\n";
      print STDERR "   （同 sysopen 支：不许 exec 重入自身；要**有意的**无锁照跑请显式 SHARD_GO_TEST_NO_LOCK=1 SHARD_GO_TEST_NO_LOCK_REASON=<理由>（入审计））\n";
      exit 2 }
    if (POSIX::dup2(fileno($fh), 9) != 9) {
      # ★★ 同规（07b/17 的「钉不住固定 fd 9」那一支）：钉不住 fd 9 ⇒ 子壳关不到、锁也留不住 ⇒ 不许照跑、更不许 exec 重入。
      print STDERR "✗ 分片器单实例闸：钉不住固定 fd 9（${lk}）：$! ⇒ 锁**留不住** ⇒ **不给结论(rc=2)** · 一步都没跑\n";
      print STDERR "   （同 sysopen 支：不许 exec 重入自身；要**有意的**无锁照跑请显式 SHARD_GO_TEST_NO_LOCK=1 SHARD_GO_TEST_NO_LOCK_REASON=<理由>（入审计））\n";
      exit 2 }
    close($fh) if fileno($fh) != 9;
    exec @ARGV;
  ' "${lk}" bash "${BASH_SOURCE[0]}" "$@"
}

# ── 分片器闸 fd 的**唯一编号**（2026-10-27）────────────────────────────────────────────────────
#   拿锁的 perl 写手把锁钉在这个号上（上面 `POSIX::dup2(…,9)`）。**改号必须同批改三处**：
#   ① perl 里的 dup2 目标 ② 这个常量 ③ 起片/起组子壳里的 `exec 9>&-`（经 `shard_close_lock_fd`）。
#   ★ 名字**不带 `ZERG_` 前缀**：它是脚本内常量（同 `race_flag` / `ppar`），不是环境旋钮 —— 带前缀会被
#     门109 `check-env-knobs` 当成一枚**未登记的消费旋钮**判红（`${ZERG_…}` 形态就其扫描面）。
SHARD_LOCK_FD=9

# shard_close_lock_fd —— **子壳/子进程**起跑前的第一件事：把闸 fd 关掉（只关**本进程的** fd 表副本）。
#   为什么必须关：片进程是这一趟里**唯一天然可能长命**的东西（`go test` 起真测试进程、测试自己拉 server、
#   用例里 fork 的后台）。它一旦把 fd 9 继承下去、并活过本趟 ⇒ 本趟退出后**锁还在**（内核只数引用）
#   ⇒ **真孤儿锁**：下一趟 NB 拿不到，而锁件里记的 pid 已经死了 —— 最难查的那种。
#   ⇒ 锁只留在分片器本体这一个进程里：释放时机 = 本体退出（内核自动收 fd），无显式 unlock、无 TTL。
#   ★ fd 9 没开时 `exec 9>&-` 是**静默 no-op**（bash 3.2.57 实测 rc=0，不报 "Bad file descriptor"）
#     ⇒ `--verify-only` / `--affected` / `--list-affected` / `SHARD_GO_TEST_NO_LOCK` 这些**不拿锁**的档
#     也能无条件调它（下面 `--affected` 两处子壳就是这种：今天早退不拿锁 ⇒ 这一行是 no-op，
#     但将来若把那两档并进闸，锁立刻不会漏）。
shard_close_lock_fd() { exec 9>&-; }

# shard_lock_selfcheck —— **持锁自证**（2026-10-27）：exec 回来之后，若「锁件记的持锁 pid 就是本 pid」
#   而闸 fd 9 **不在**，说明「清 CLOEXEC / 钉 fd」那一步没生效（被删、被改号、perl 换了默认）
#   ⇒ 单实例保证**实际是假的**。这里**不阻断**（与全件 fail-open 口径一致：基建问题不许锁死分片器），
#   但必须**大声说出来** —— 这条读数是「分片器闸不持锁」这病的**唯一自检形态**（修前跑它必喊）。
#   为什么判 pid==$$：真重入档 re-exec 后锁件记的就是本进程 pid（`exec` 不换 pid）⇒ 必判；
#     而不拿锁的档（`--affected` / `--verify-only` / 关闸）压根不置位 ⇒ 不进这里（不会误报）。
shard_lock_selfcheck() {
  [ "${SHARD_GO_TEST_LOCK_HELD:-0}" = "1" ] || return 0
  # ★ 这一段**一个 stderr→/dev/null 的收尾都没有**：多写一处就多一处「未登记绕闸形态」
  #   （F01-DEVNULL），而登记册是**棘轮（只许减不许增）**⇒ 拿新增登记去充绿本身违规。
  #   改用「先判可读再读」＋「2>&1 收进变量」。
  local hp="" _l _lk
  _lk="$(shard_instance_lock_path)" || _lk=""
  if [ -n "${_lk}" ] && [ -r "${_lk}" ]; then
    while IFS= read -r _l; do case "${_l}" in pid:*) hp="${_l#pid: }"; break ;; esac; done <"${_lk}"
  fi
  [ "${hp}" = "$$" ] || return 0
  local _fd9msg
  if _fd9msg="$( ( : >&9 ) 2>&1 )"; then return 0; fi
  printf '⚠ 分片器单实例闸：本趟自称持锁（pid=%s）但闸 fd %s **不在** ⇒ 锁传承断了 · 单实例保证**失效**（fail-open · 退码不变）\n' \
    "$$" "${SHARD_LOCK_FD}" >&2
  printf '   （拿锁 perl 的 `fcntl(F_SETFD,0)` + `dup2(…,%s)` 是不是还在；bash 原话：%s）\n' \
    "${SHARD_LOCK_FD}" "${_fd9msg}" >&2
  return 0
}

shard_instance_acquire "${_shard_argv[@]}" || exit 2
# ★ 持锁自证（2026-10-27）：exec 回来后的第一件事 —— 本趟若自称持锁而闸 fd 不在，当场喊出来。
shard_lock_selfcheck

# ── 全集 = 模块内**所有**包（排除 vendor）；分不出来 ⇒ rc=2（不给结论，不猜）──────
list_full() {
  if [ "${cargo}" = "1" ]; then
    command -v cargo >/dev/null 2>&1 || { printf '✗ 没有 cargo ⇒ 不给结论(2)\n' >&2; return 2; }
    cargo metadata --no-deps --format-version 1 2>/dev/null \
      | python3 -c 'import sys,json; m=json.load(sys.stdin); print("\n".join(sorted(p["name"] for p in m["packages"])))'
  else
    command -v go >/dev/null 2>&1 || { printf '✗ 没有 go ⇒ 不给结论(2)\n' >&2; return 2; }
    ( cd "${mod}" && go list ./... 2>/dev/null | sort )
  fi
}

# ── 受影响包档（B3 · 2026-10-06）：只跑**本批改到的包** ─────────────────────────────────
#   止损：快速档原先**不含任何 `go test`** ⇒ 一批 Go 改动带进的测试回归会躲过连续多笔提交
#   （每笔只跑快档）才在下一次真跑全链时冒出来。本档把「本批改到的包」的单测放进快档：
#   由已改 `.go` 件（已跟踪改动 ＋ 已暂存 ＋ 未跟踪新增 · 照 `all.sh` 既有口径）反推所属包 ⇒
#   去重 ⇒ `cd <module> && go test -count=<count> <包…>`。判据一份不改（同 `-count`/`-race`/`-timeout`），
#   变的只是**跑哪个子集**；本档**不是 partition** ⇒ 不套「并集==全集」三腿。
#   ★ 三条牙（成对）：① 零改动 ⇒ **空转**（明印 · rc=0 · 不判红）；
#     ② 取不到仓根 / module 不在仓内 ⇒ **rc=2**（不给结论）；
#     ③ 模块面有改动 `.go` 件（排除 Go 夹具目录 `testdata/`）却推不出任何包 ⇒ **rc=2**
#        （反推失效 = 报警，✗ 不许静默空转成绿）。
# 逐包点名（二期减负 · Q6）：受影响包**一个一行**打印「包名 + 耗时」。
#   耗时来源 = `go test` 自己的逐包结果行（`ok|FAIL|?` 那几行 · 含 `(cached)` / `[no test files]`）；
#   **行数恒等于受影响包数**（取不到结果行的那一个也照点名，标「（无结果行）」）⇒ 人能数清测了哪些包。
#   纯打印面：✗ 不改包集、✗ 不改判据、✗ 不改退码（退码仍只来自 `go test`）。
shard_affected_rollcall() {  # shard_affected_rollcall <go test 输出落件> <包…>
  local log="$1"; shift
  [ "$#" -gt 0 ] || return 0
  printf '✓ 受影响包逐包点名（%s 个包 · 包名 + 耗时）：\n' "$#"
  python3 - "${log}" "$@" <<'PY'
import re, sys
log, pkgs = sys.argv[1], sys.argv[2:]
dur = {}
try:
    with open(log, encoding="utf-8", errors="replace") as fh:
        for ln in fh:
            m = re.match(r'^(?:ok|FAIL|\?)\s+(\S+)\s+(.*)$', ln.rstrip("\n"))
            if not m:
                continue
            pkg, rest = m.group(1), m.group(2).strip()
            if rest.startswith(("(", "[")):
                dur.setdefault(pkg, rest)          # `(cached)` / `[no test files]`
            else:
                dur.setdefault(pkg, rest.split()[0] if rest else "")
except OSError:
    pass
for i, p in enumerate(pkgs, 1):
    print("      %2d. %-58s %s" % (i, p, dur.get(p) or "（无结果行）"))
miss = [p for p in pkgs if p not in dur]
print("      （逐包点名 %d 行 = 受影响包 %d 个%s）" % (
    len(pkgs), len(pkgs),
    "" if not miss else " · 无结果行 %d 个（多为构建失败：见上方原文）" % len(miss)))
PY
}

if [ "${affected}" = "1" ]; then
  _af_root="$(shard_repo_root)" || { printf '✗ --affected：取不到仓根（不在 git 仓内 / 无 git）⇒ 不给结论(2)\n' >&2; exit 2; }
  _af_mod="$(cd "${mod}" 2>/dev/null && pwd)" || { printf '✗ --affected：--module 解析失败：%s ⇒ 不给结论(2)\n' "${mod}" >&2; exit 2; }
  case "${_af_mod}/" in
    "${_af_root}/") _af_rel="" ;;
    "${_af_root}/"*) _af_rel="${_af_mod#${_af_root}/}" ;;
    *) printf '✗ --affected：--module（%s）不在仓根（%s）之下 ⇒ 不给结论(2)\n' "${_af_mod}" "${_af_root}" >&2; exit 2 ;;
  esac
  [ -n "${_af_rel}" ] || { printf '✗ --affected：--module 不能是仓根自身 ⇒ 不给结论(2)\n' >&2; exit 2; }
  _af_out="${outdir:-${TMPDIR:-/tmp}}"; mkdir -p "${_af_out}"
  _af_tok="$(printf '%s' "${_af_rel}" | tr '/' '_')"
  _af_all="${_af_out}/shard-affected-go-${_af_tok}.txt"
  _af_pkgs="${_af_out}/shard-affected-pkgs-${_af_tok}.txt"
  # 改动集 = 三面合并（已跟踪改动 ＋ 已暂存 ＋ 未跟踪新增），收窄到「本模块面 · `.go` 件」，逐行去重
  # ★ 2026-12-12（③ shard 假红 · 治本）：`git` 必须看**真仓**，不是运行时所在的物化树。
  #   物化树（`.zerg-precommit-idx.*` / `.zerg-gate-idx-stable`）里 `.git` 是链到真仓的软链或干脆没有；
  #   在那里 `git diff` 恒空 ⇒ n_pkg=0 ⇒ 走下面「空转 rc=0」= **假绿**（比假红更坏）。
  #   真仓根由物化器显式传入 `ZERG_SHARD_GIT_ROOT`；取不到且当前根不是 git 仓 ⇒ 不给结论(2)。
  _af_git="${ZERG_SHARD_GIT_ROOT:-${_af_root}}"
  if ! git -C "${_af_git}" rev-parse --git-dir >/dev/null 2>&1; then
    printf '✗ --affected：改动集的 git 根不可用（ZERG_SHARD_GIT_ROOT=%s · 仓根=%s）⇒ 不给结论(2)\n' "${_af_git}" "${_af_root}" >&2
    exit 2
  fi
  { git -C "${_af_git}" -c core.quotepath=false diff --name-only                  2>/dev/null
    git -C "${_af_git}" -c core.quotepath=false diff --name-only --cached         2>/dev/null
    git -C "${_af_git}" -c core.quotepath=false ls-files --others --exclude-standard 2>/dev/null
  } | awk -v p="${_af_rel}/" 'index($0, p) == 1 && $0 ~ /[.]go$/ { print }' | sort -u > "${_af_all}"
  n_go=0; n_skip=0; : > "${_af_pkgs}"
  while IFS= read -r _af_f; do
    [ -n "${_af_f}" ] || continue
    _af_relf="${_af_f#${_af_rel}/}"
    _af_d="${_af_relf%/*}"; [ "${_af_d}" = "${_af_relf}" ] && _af_d="."
    case "${_af_d}" in testdata|testdata/*|*/testdata|*/testdata/*) continue ;; esac
    n_go=$((n_go + 1))
    _af_ip="$( cd "${mod}" && go list "./${_af_d}" 2>/dev/null )" || _af_ip=""
    if [ -z "${_af_ip}" ]; then
      printf '      · 受影响包反推跳过（目录列不出包）：%s\n' "${_af_f}" >&2
      n_skip=$((n_skip + 1)); continue
    fi
    printf '%s\n' "${_af_ip}" >> "${_af_pkgs}"
  done < "${_af_all}"
  sort -u "${_af_pkgs}" -o "${_af_pkgs}" 2>/dev/null || true
  n_pkg="$(grep -c . "${_af_pkgs}" 2>/dev/null || true)"
  case "${n_pkg}" in ''|*[!0-9]*) n_pkg=0 ;; esac
  printf '✓ 受影响包档：模块 %s · 本批改动 .go 件 %s（反推跳过 %s）· 唯一包 %s\n' "${_af_rel}" "${n_go}" "${n_skip}" "${n_pkg}"
  if [ "${n_go}" -gt 0 ] && [ "${n_pkg}" -eq 0 ]; then
    printf '✗ --affected 反推失效：模块面有 %s 个改动 .go 件（非 testdata）却推不出任何包 ⇒ 不给结论(rc=2)\n' "${n_go}" >&2
    exit 2
  fi
  if [ "${n_pkg}" -eq 0 ]; then
    printf '✓ 受影响包档：本批未改 %s 下任何 .go 件 ⇒ 空转（不判红 · rc=0）\n' "${_af_rel}"
    exit 0
  fi
  if [ "${list_affected}" = "1" ]; then
    printf '本批受影响包（%s 个 · 只列不跑）：\n' "${n_pkg}"
    while IFS= read -r _af_l; do [ -n "${_af_l}" ] && printf '      %s\n' "${_af_l}"; done < "${_af_pkgs}"
    exit 0
  fi
  af_pk=()
  while IFS= read -r _af_l; do [ -n "${_af_l}" ] && af_pk+=("${_af_l}"); done < "${_af_pkgs}"
  printf '受影响包单测：go test%s%s -timeout %s -count=%s ⨯ %s 个包\n' "${race_flag}" "${shuffle_flag}" "${tmo}" "${count}" "${#af_pk[@]}"
  # ★ 顺序随机化（task -04）：种子 ＋ **一行可直接回放的命令**当场打进日志（stdout ⇒ 落步日志）。
  #   回放命令用**显式包清单**、不写 `--affected` ⇒ 工作树事后变了也照样能照抄。
  #   ★ 引路径用 `shlex.quote`（**✗ 不用 `printf '%q'`**：bash 3.2 的 `%q` 对多字节 UTF-8 只转义
  #     部分字节 ⇒ 印出 `$'/Volumes/AHZ/00 项\\xNN…'` 这种字节被打断的串，贴回 bash 直接语法错 ——
  #     实测过，回放行会变成摆设）。
  if [ "${shuffle}" = "1" ]; then
    _af_mod_q="$(printf '%s' "${_af_mod}" | python3 -c 'import shlex,sys; sys.stdout.write(shlex.quote(sys.stdin.read()))')"
    printf '🎲 顺序随机化：-shuffle=%s（下一行＝可直接回放的命令）\n' "${shuffle_seed}"
    printf '↺ 回放：cd %s && go test%s -shuffle=%s -timeout %s -count=%s %s\n' \
      "${_af_mod_q}" "${race_flag}" "${shuffle_seed}" "${tmo}" "${count}" "${af_pk[*]}"
    printf '   （本步在门跑语境里另带**私有** TMPDIR/git 面隔离；要连环境域一起复现 ⇒ 把 TMPDIR 指到一个空目录再照抄）\n'
  fi
  # ★★ 门跑语境真因层隔离（B3 止损 · 2026-10-07 · 真因两族：git 面泄漏 ＋ 共享环境域）────────────────
  #   病（现读实测 · 门跑语境下间歇假红 · 已两次挡提交）：本条步是**快速档**步 —— 提交时由 git pre-commit
  #   hook（`core.hooksPath=.githooks` ⇒ `.githooks/pre-commit:51` 调 `precommit-gates.sh --fast`）触发
  #   ⇒ 步子进程**继承 hook 泄漏的 git 面**（`GIT_INDEX_FILE=.git/index` 等**相对路径**值 · 与
  #   `precommit-gates.sh:925-932` 已记的同一现象同源、同根）⇒ 步内那批**自建合成仓**的用例
  #   （`git worktree add` 一类）一律 rc=128「fatal: .git/index: index file open failed: Not a directory」
  #   ⇒ 假红（改前复现读数见交付回执）。另：门跑本体持单实例锁 ＋ 门/各步共享同一个 `TMPDIR`，也在同一
  #   进程树里被继承 ⇒ 步内「起门机制 / 写临时件」的探针受**门外态**污染（同类现象 `GAP-20261002-05`
  #   已用 `ZERG_GATE_LOCK_DIR` 治过一例 ⇒ 同一把钥匙）。
  #   治法（真因层隔离 · ✗ 不改任何用例 / ✗ 不放宽任何断言 / ✗ 不改判据语义）：只把本条步的 `go test`
  #   子进程换到一个**干净私有环境域**里跑 ——
  #     ① 剥 hook 泄漏的 git 面（`GIT_DIR`/`GIT_WORK_TREE`/`GIT_INDEX_FILE`）—— 与门脚本本体对自家 git
  #        调用的处置**逐字同口径**（`precommit-gates.sh:941-942` 的 `env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE`）；
  #     ② 私有 `ZERG_GATE_LOCK_DIR`（真源拼写现读 `family_gate_run_step.go:811` `gateLockDirEnv` ＋
  #        `precommit-gates.sh:487`）—— 门外在飞那趟的锁与本步内起门机制的探针**不同锁域**；
  #     ③ 私有 `TMPDIR` —— 临时件不落共享 TMPDIR（门外那趟 / 别步不写同一目录；也是自检面
  #        「私有 TMPDIR ⇒ 过 · 共享 TMPDIR ⇒ 红」那一条非对称的直接对治）。
  #   ★ 判据一字不改：同一条 `go test`、同一份受影响包集、同 `-count`/`-race`/`-timeout`；只换**跑它的环境域**。
  #     （与 shard-go-test.sh 自身的单实例闸同哲学：本档只写**按名区分**的自身清单件、不入门外那把闸。）
  _af_out_norm="${_af_out%/}"   # ★ 归一尾斜杠：`${TMPDIR}` 常以 `/` 结尾 ⇒ 否则拼出 `…/T//shard-…`，
  #   而步内那批按 `os.TempDir()` 现算路径、再做**前缀/逐字比对**的用例会因这一个多出来的 `/` 假红（实测 30 例）。
  _af_iso="$(mktemp -d "${_af_out_norm}/shard-affected-iso-${_af_tok}-XXXXXX" 2>/dev/null || true)"
  # ★ 逐包点名的取数件（解析耗时用 · 落 `${_af_out}`：不在 _af_iso 里，免得随收尾被删）
  _af_log="${_af_out_norm}/shard-affected-test-${_af_tok}.log"
  if [ -z "${_af_iso}" ] || [ ! -d "${_af_iso}" ]; then
    printf '⚠ --affected：建不了私有隔离域（%s）⇒ 退回原环境域（fail-open · 退码语义不变）\n' "${_af_out}" >&2
    ( shard_close_lock_fd; cd "${mod}" && go test ${race_flag}${shuffle_flag} -timeout "${tmo}" -count="${count}" "${af_pk[@]}" ) 2>&1 | tee "${_af_log}"
    _af_rc=${PIPESTATUS[0]}
    shard_affected_rollcall "${_af_log}" "${af_pk[@]}"
    exit "${_af_rc}"
  fi
  mkdir -p "${_af_iso}/gate-lock" "${_af_iso}/tmp" 2>/dev/null || true
  ( shard_close_lock_fd; cd "${mod}" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE \
      ZERG_GATE_LOCK_DIR="${_af_iso}/gate-lock" \
      TMPDIR="${_af_iso}/tmp" \
      go test ${race_flag}${shuffle_flag} -timeout "${tmo}" -count="${count}" "${af_pk[@]}" ) 2>&1 | tee "${_af_log}"
  _af_rc=${PIPESTATUS[0]}
  shard_affected_rollcall "${_af_log}" "${af_pk[@]}"
  rm -rf "${_af_iso}" 2>/dev/null || true
  exit "${_af_rc}"
fi

# ── 机检核心：并集==全集 且 两两交集空 且 空片必红 ──────────────────────────────
#   参数：<manifest.json> <full.txt>
verify_partition() {  # verify_partition <manifest> <full.txt>
  python3 - "$1" "$2" <<'PY'
import json, sys
man = json.load(open(sys.argv[1], encoding="utf-8"))
full = [l for l in open(sys.argv[2], encoding="utf-8").read().splitlines() if l]
sh = [s for s in man["shards"]]
# ① 空片必红
empty = [i for i, s in enumerate(sh) if len(s) == 0]
if empty:
    print(f"✗ 空片必红：第 {empty} 片 0 个包 ⇒ 不给结论(rc=2)"); sys.exit(2)
# ② 两两交集空
seen, dup = set(), []
for i, s in enumerate(sh):
    for p in s:
        if p in seen: dup.append(p)
        seen.add(p)
if dup:
    print(f"✗ 分片重叠（两两交集非空）：{sorted(set(dup))} ⇒ 不给结论(rc=2)"); sys.exit(2)
# ③ 并集 == 全集
if seen != set(full):
    miss = sorted(set(full) - seen); extra = sorted(seen - set(full))
    print(f"✗ 并集 ≠ 全集：漏包={miss} 野包={extra} ⇒ 不给结论(rc=2)"); sys.exit(2)
print(f"✓ 分片机检过：{len(sh)} 片 · 包总数 {len(full)} · 并集==全集 · 两两交集空 · 无空片")
sys.exit(0)
PY
}

# ── 包内测试级机检：并集==测试全集 且 两两交集空 且 空组必红 ──────────────────────
#   参数：<intra-manifest.json> <tests_full.txt>   三腿与包分片**同形**（一条不放宽）。
verify_intra() {  # verify_intra <intra-manifest> <tests.txt>
  python3 - "$1" "$2" <<'PY'
import json, sys
man = json.load(open(sys.argv[1], encoding="utf-8"))
full = [l for l in open(sys.argv[2], encoding="utf-8").read().splitlines() if l]
gs = [g for g in man["groups"]]
# ① 空组必红
empty = [i for i, g in enumerate(gs) if len(g) == 0]
if empty:
    print(f"✗ 空组必红：第 {empty} 组 0 个用例 ⇒ 不给结论(rc=2)"); sys.exit(2)
# ② 两两交集空
seen, dup = set(), []
for g in gs:
    for t in g:
        if t in seen: dup.append(t)
        seen.add(t)
if dup:
    print(f"✗ 测试分片重叠（两两交集非空）：{sorted(set(dup))} ⇒ 不给结论(rc=2)"); sys.exit(2)
# ③ 并集 == 该包测试全集
if seen != set(full):
    miss = sorted(set(full) - seen); extra = sorted(seen - set(full))
    print(f"✗ 测试并集 ≠ 全集：漏={miss} 野={extra} ⇒ 不给结论(rc=2)"); sys.exit(2)
print(f"✓ 包内测试级机检过：{len(gs)} 组 · 用例总数 {len(full)} · 并集==全集 · 两两交集空 · 无空组")
sys.exit(0)
PY
}

full_txt="${outdir:-.}/shard-full-${mod//\//_}.txt"
mkdir -p "${outdir:-.}"

if [ "${verify_only}" = "1" ]; then
  # ★ 2026-09-30 件甲：`--verify-only` 现在**两件事都能只判**（包分片 / 包内测试级），
  #   两者都允单独给（各判各的），一个都没给 ⇒ 用法错。
  if [ -z "${manifest}" ] && [ -z "${intra_man}" ]; then
    printf '✗ --verify-only 需要 --manifest 或 --intra-manifest（至少一件）\n' >&2; exit 2
  fi
  list_full > "${full_txt}" || exit 2
  [ -s "${full_txt}" ] || { printf '✗ 全集为空（list_full 0 行）⇒ 空转 ⇒ 红(2)\n' >&2; exit 2; }
  if [ -n "${manifest}" ]; then
    [ -f "${manifest}" ] || { printf '✗ --verify-only 的 --manifest 不存在：%s ⇒ 不给结论(2)\n' "${manifest}" >&2; exit 2; }
    verify_partition "${manifest}" "${full_txt}" || exit 2
  fi
  if [ -n "${intra_man}" ]; then
    [ -f "${intra_man}" ] || { printf '✗ --intra-manifest 不存在：%s ⇒ 不给结论(2)\n' "${intra_man}" >&2; exit 2; }
    _ipkg="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["pkg"])' "${intra_man}")"
    _itests="${outdir}/intra-tests-${mod//\//_}.txt"
    ( cd "${mod}" && go test -list '.*' "${_ipkg}" ) 2>/dev/null | awk '/^Test/{print}' | sort > "${_itests}"
    [ -s "${_itests}" ] || { printf '✗ 包内测试全集为空（-list 0 条）⇒ 空转 ⇒ 红(2)\n' >&2; exit 2; }
    verify_intra "${intra_man}" "${_itests}" || exit 2
  fi
  exit 0
fi

list_full > "${full_txt}" || exit 2
[ -s "${full_txt}" ] || { printf '✗ 全集为空（0 个包）⇒ 空转 ⇒ 红(2)\n' >&2; exit 2; }

# ── 包内测试级分片：把目标单包从**包分片的面**里摘掉，换成 N 个「测试组」并发跑 ─────────────
base_txt="${full_txt}"; intra_path=""
if [ -n "${intra_pkg}" ]; then
  [ "${cargo}" = "1" ] && { printf '✗ 包内测试级分片只服务 go 模块（cargo 不接）⇒ 不给结论(2)\n' >&2; exit 2; }
  case "${intra_shards}" in ''|*[!0-9]*) printf '✗ --intra-shards 必须正整数\n' >&2; exit 2 ;; esac
  [ "${intra_shards}" -ge 1 ] || { printf '✗ --intra-shards 必须 ≥1\n' >&2; exit 2; }
  # ★ `--intra-pkg` 收两种写法：`./cmd/zerg`（`go test` 那种相对写法）与全 import 路径 —— 统一去掉前导 `./`
  intra_path="$(awk -v suf="${intra_pkg}" 'BEGIN{ sub(/^\.\//,"",suf) }{ n=length($0); m=length(suf); if (m>0 && n>m && substr($0, n-m, 1)=="/" && substr($0, n-m+1)==suf) print }' "${full_txt}")"
  _nhit="$(printf '%s\n' "${intra_path}" | grep -c .)"
  [ "${_nhit}" = "1" ] || { printf '✗ --intra-pkg 后缀命中 %s 个包（要求恰好 1）⇒ 不给结论(2)\n' "${_nhit}" >&2; exit 2; }
  base_txt="${outdir}/shard-base-${mod//\//_}.txt"
  awk -v x="${intra_path}" '$0!=x' "${full_txt}" > "${base_txt}"
  [ -s "${base_txt}" ] || { printf '✗ 摘掉包内分片目标后包分片面为空 ⇒ 不给结论(2)\n' >&2; exit 2; }
  tests_txt="${outdir}/intra-tests-${mod//\//_}.txt"
  ( cd "${mod}" && go test -list '.*' "${intra_path}" ) 2>/dev/null | awk '/^Test/{print}' | sort > "${tests_txt}"
  [ -s "${tests_txt}" ] || { printf '✗ 包内测试全集为空（-list 0 条）⇒ 空转 ⇒ 红(2)\n' >&2; exit 2; }
  intra_man="${outdir}/intra-manifest-${mod//\//_}.json"
  # 确定性切分（round-robin 按**排序后**的测试全集 ⇒ 同一棵树两次切分逐字相同）
  python3 - "${tests_txt}" "${intra_man}" "${intra_shards}" "${intra_path}" <<'PY'
import json, sys
full = [l for l in open(sys.argv[1], encoding="utf-8").read().splitlines() if l]
n = int(sys.argv[3]); gs = [[] for _ in range(n)]
for i, t in enumerate(full): gs[i % n].append(t)
json.dump({"pkg": sys.argv[4], "tests_full": full, "groups": gs, "n": n},
          open(sys.argv[2], "w", encoding="utf-8"), ensure_ascii=False, indent=1)
print(f"包内测试分片表（{n} 组 · {len(full)} 用例）⇒ {sys.argv[2]}")
for i, g in enumerate(gs): print(f"  组{i}: {len(g)} 用例")
PY
  # 切分后当场机检（空组/重叠/漏用例 ⇒ 立刻 rc=2，绝不开跑）
  verify_intra "${intra_man}" "${tests_txt}" || exit 2
  printf '包内测试级分片：%s ⇒ %s 组（该包已从包分片面摘掉）\n' "${intra_path}" "${intra_shards}"
fi

man="${outdir}/shard-manifest-${mod//\//_}$([ "${cargo}" = 1 ] && printf '%s' '-cargo').json"
# 确定性切分（round-robin 按**排序后**的全集 ⇒ 同一棵树两次切分逐字相同）
python3 - "${base_txt}" "${man}" "${shards}" <<'PY'
import json, sys
full = [l for l in open(sys.argv[1], encoding="utf-8").read().splitlines() if l]
n = int(sys.argv[3]); sh = [[] for _ in range(n)]
for i, p in enumerate(full): sh[i % n].append(p)
json.dump({"module_full": full, "shards": sh, "n": n}, open(sys.argv[2], "w", encoding="utf-8"), ensure_ascii=False, indent=1)
print(f"分片表（{n} 片 · {len(full)} 包）⇒ {sys.argv[2]}")
for i, s in enumerate(sh): print(f"  片{i}: {len(s)} 包")
PY

# ── 切分后当场机检（空片/重叠/漏包 ⇒ 立刻 rc=2，绝不开跑）────────────────────────
verify_partition "${man}" "${base_txt}" || exit 2

# ── 并发闸（2026-09-29 · 提速第三批）：每片的**包内并发**必须按份额收口 ──────────────
#   病（现读实测）：缺省 `go test` 的 `-p` = `GOMAXPROCS` = 核数 ⇒ 4 片各开 16 路包内并发
#   = **64 路抢 16 核**（`-race` 还要叠影子内存）⇒ 实测比单进程**慢**（-race 62s → 89s）。
#   治法：`-p = max(1, 核数 ÷ 片数)` ⇒ 全机在跑的总并发 ≈ 核数（与单进程同量级，不再超订）。
#   口径写死：并发数上限 = `min(8, max(1, 核数 ÷ 片数))`（片数 ≥1 ⇒ 永不超 8 路/片）。
#   ★ 判据一字不改：同一条 `go test`、同一份包集、同 `-count`/`-race`/`-timeout`，只改「几路并发」。
detect_cpus() {
  _n="$(sysctl -n hw.ncpu 2>/dev/null || nproc 2>/dev/null || printf '')"
  case "${_n}" in ''|*[!0-9]*) _n=4 ;; esac
  [ "${_n}" -ge 1 ] || _n=4
  printf '%s' "${_n}"
}
if [ "${cargo}" != "1" ]; then
  _ncpu="$(detect_cpus)"
  _lane=$(( shards + ${intra_shards:-0} ))          # ★ 件甲：总路数含包内测试组（同一把核，一起收口）
  [ "${_lane}" -ge 1 ] || _lane=1
  _share=$(( _ncpu / _lane )); [ "${_share}" -ge 1 ] || _share=1
  [ "${_share}" -le 8 ] || _share=8                # 上限写死：min(8, 核数/总路数)
  ppar="${_share}"
  # ★ 共享编译缓存（同目录天然共享）：显式钉住并**印出来**（留痕，不许靠「碰巧同一个变量」）
  if [ -z "${GOCACHE:-}" ]; then
    _gc="$( ( cd "${mod}" && go env GOCACHE ) 2>/dev/null )"
    [ -n "${_gc}" ] && export GOCACHE="${_gc}"
  fi
  printf '并发闸：核数 %s · 片数 %s(+包内组 %s) ⇒ 每路 -p %s（总并发 ≈ %s）· GOCACHE=%s\n' \
    "${_ncpu}" "${shards}" "${intra_shards:-0}" "${ppar}" "$(( ppar * _lane ))" "${GOCACHE:-<缺省>}"
else
  ppar=""
fi

# ── 并发跑各片（同一条 `go test` / `cargo test`，判据一字不改）──────────────────
# ★ GAP-20261019-13（2026-10-20）：跑之前先取**工作树指纹**。
#   缘起：整包测试在提交门禁里偶发红、单跑却绿 —— 实测并发两跑（工作树不动）312s/312s 双绿，
#   而三次「偶发红」的时间点全部对上「有人在改文件」⇒ 真因是**跑测试期间工作树在变**，
#   门读到半改状态，报出来却是某个测试红。修法不是重试（那会藏问题），而是把这件事**说出来**。
# ★ 拿不准就返回 "unknown"：门跑语境有**私有 GIT_INDEX_FILE**，git 可能读不到 ⇒ 早先版本在 set -e 下
#   会**静默中断**（无任何报错，只见 step 红）。守卫的意义是不许掩盖问题，它自己更不许掩盖自己。
_fp() { ( cd "$1/.." 2>/dev/null || exit 0; git status --porcelain -z 2>/dev/null \
          | tr '\0' '\n' | grep -vE 'judge-run-ledger\.jsonl|zerg-zero-hit' | LC_ALL=C sort | shasum -a 256 | awk '{print $1}' ) || true; }
fp_before="$(_fp "$mod")"

# ── 每路独立环境域（TMPDIR ＋ 工作目录 ＋ 端口段 ＋ 门锁域）· 假红治本层 ────────────────────
#   病（本单复现 · 读数见交付回执）：N 路（包片 ＋ 包内组）**共用同一个 TMPDIR**，且都继承门跑那趟
#   泄漏的 `GIT_*` 面 ⇒ ① 按 `os.TempDir()` 拼**固定名**临时目录的用例互相 `RemoveAll`/重建
#   （一路在写、另一路读到空目录或半成品）；② 用例假定「临时根里只有我的件」（前缀比对 / 计数 /
#   清空）⇒ 别路的件把判据冲淡；③ 端口全靠「谁先 bind 谁赢」；④ 门机制探针与本跑共享锁域。
#   治法：每路一枚私有 TMPDIR ＋ 私有工作目录 ＋ 私有端口段（50 个/路，基址 40000 —— 避开
#   macOS 临时端口段 49152+）＋ 私有门锁域，并剥掉 hook 泄漏的 git 面（与 `--affected` 档同口径）。
#   ★ 判据一字不改：同一条 `go test` / `cargo test`、同一份包与用例集、同
#     `-count`/`-race`/`-timeout`；只换**跑它的环境域** ⇒ 不是放宽，是把「共享环境」这个变量摘掉。
#   ★ 每趟一个新 run 戳 ⇒ 上一趟的残留不可能被这一趟读到（✗ 不复用同一批临时目录）。
#   ★ 落盘留证：`<outdir>/lane-env-<mod>.json`（逐路 tmpdir/workdir/门锁域/端口段）＋ stdout 逐路一行。
_shard_env_root="$(cd "${outdir:-.}" && pwd)/env/run-$$-$(date +%s)"
mkdir -p "${_shard_env_root}" || { printf '✗ 建不了分片环境域根：%s ⇒ 不给结论(2)\n' "${_shard_env_root}" >&2; exit 2; }
_lane_tmp=(); _lane_work=(); _lane_lock=(); _lane_pb=(); _lane_pe=()
_lane_seq=0
_lane_add() {  # _lane_add <kind> <idx> —— 追加一路私有环境域（bash 3.2：✗ 用关联数组）
  local d pb
  d="${_shard_env_root}/$1-$2"
  mkdir -p "${d}/tmp" "${d}/work" "${d}/gate-lock" 2>/dev/null || {
    printf '✗ 建不了第 %s 路环境域（%s）⇒ 不给结论(2)\n' "${_lane_seq}" "${d}" >&2; exit 2; }
  pb=$(( 40000 + _lane_seq * 50 ))
  [ "${pb}" -le 49100 ] || { printf '✗ 路数过多：端口段基址 %s 越过 49100（临时端口段 49152+）⇒ 不给结论(2)\n' "${pb}" >&2; exit 2; }
  _lane_tmp+=("${d}/tmp"); _lane_work+=("${d}/work"); _lane_lock+=("${d}/gate-lock")
  _lane_pb+=("${pb}"); _lane_pe+=($(( pb + 49 )))
  _lane_seq=$(( _lane_seq + 1 ))
}
for _i in $(seq 0 $(( shards - 1 ))); do _lane_add shard "${_i}"; done
if [ "${intra_shards:-0}" -ge 1 ]; then
  for _j in $(seq 0 $(( intra_shards - 1 ))); do _lane_add intra "${_j}"; done
fi
_lane_tsv="${outdir}/lane-env-${mod//\//_}.tsv"
: > "${_lane_tsv}" || { printf '✗ 写不了环境域清单：%s ⇒ 不给结论(2)\n' "${_lane_tsv}" >&2; exit 2; }
for _i in $(seq 0 $(( _lane_seq - 1 ))); do
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' "${_i}" "${_lane_tmp[$_i]}" "${_lane_work[$_i]}" "${_lane_lock[$_i]}" "${_lane_pb[$_i]}" "${_lane_pe[$_i]}" >> "${_lane_tsv}"
  printf '路 %s 环境域：TMPDIR=%s · 工作目录=%s · 端口段=%s-%s\n' \
    "${_i}" "${_lane_tmp[$_i]}" "${_lane_work[$_i]}" "${_lane_pb[$_i]}" "${_lane_pe[$_i]}"
done
python3 - "${_lane_tsv}" "${outdir}/lane-env-${mod//\//_}.json" <<'PY'
import json, os, sys
rows = [l.rstrip("\n").split("\t") for l in open(sys.argv[1], encoding="utf-8") if l.strip()]
def dup(xs):
    seen, d = set(), []
    for x in xs:
        if x in seen: d.append(x)
        seen.add(x)
    return sorted(set(d))
tmp = [r[1] for r in rows]; work = [r[2] for r in rows]; lock = [r[3] for r in rows]
pb = [int(r[4]) for r in rows]; pe = [int(r[5]) for r in rows]
bad = []
d = dup(tmp);  bad += [f"TMPDIR 重复：{d}"] if d else []
d = dup(work); bad += [f"工作目录重复：{d}"] if d else []
d = dup(lock); bad += [f"门锁域重复：{d}"] if d else []
for i in range(len(rows)):
    for j in range(i + 1, len(rows)):
        if not (pe[i] < pb[j] or pe[j] < pb[i]):
            bad.append(f"端口段相交：路{i}={pb[i]}-{pe[i]} 路{j}={pb[j]}-{pe[j]}")
for d in tmp + work + lock:
    if not (os.path.isdir(d) and os.access(d, os.W_OK)):
        bad.append(f"不可写/不存在：{d}")
if bad:
    print("✗ 环境域机检红 ⇒ 不给结论(2)")
    for b in bad: print("   · " + b)
    sys.exit(2)
json.dump({"lanes": [{"lane": int(r[0]), "tmpdir": r[1], "workdir": r[2], "gate_lock": r[3],
                      "port_base": int(r[4]), "port_end": int(r[5])} for r in rows]},
          open(sys.argv[2], "w", encoding="utf-8"), ensure_ascii=False, indent=1)
print(f"✓ 环境域机检过：{len(rows)} 路 · TMPDIR 两两不同 · 工作目录两两不同 · 门锁域两两不同 · 端口段两两不交 · 逐路可写")
PY
[ $? -eq 0 ] || exit 2

pids=(); rcs=(); logs=()
for i in $(seq 0 $((shards - 1))); do
  # ★ 不许用 `mapfile`（bash 4+ 内建）：本机 `bash --version` = **3.2.57** ⇒ `mapfile: command not found`
  #   ⇒ `pk` 空 ⇒ 整条跑片路径静默死（实测 rc=1 / 片日志 0 字节）。改用 3.2 也认的 read 循环。
  pk=()
  while IFS= read -r _line; do [ -n "${_line}" ] && pk+=("${_line}"); done \
    < <(python3 -c "import json,sys;print('\n'.join(json.load(open(sys.argv[1]))['shards'][int(sys.argv[2])]))" "${man}" "${i}")
  [ "${#pk[@]}" -gt 0 ] || { printf '✗ 片 %s 0 个包（空片）⇒ 绝不开跑 ⇒ 不给结论(2)\n' "${i}" >&2; exit 2; }
  lg="${outdir}/shard-${mod//\//_}-${i}.log"; logs+=("${lg}")
  if [ "${cargo}" = "1" ]; then
    ( shard_close_lock_fd; cd "${mod}" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE \
        TMPDIR="${_lane_tmp[$i]}" ZERG_GATE_LOCK_DIR="${_lane_lock[$i]}" \
        ZERG_SHARD_WORKDIR="${_lane_work[$i]}" ZERG_SHARD_INDEX="${i}" \
        ZERG_SHARD_PORT_BASE="${_lane_pb[$i]}" ZERG_SHARD_PORT_END="${_lane_pe[$i]}" \
        cargo test $(printf -- '-p %s ' "${pk[@]}") ) >"${lg}" 2>&1 &
  else
    ( shard_close_lock_fd; cd "${mod}" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE \
        TMPDIR="${_lane_tmp[$i]}" ZERG_GATE_LOCK_DIR="${_lane_lock[$i]}" \
        ZERG_SHARD_WORKDIR="${_lane_work[$i]}" ZERG_SHARD_INDEX="${i}" \
        ZERG_SHARD_PORT_BASE="${_lane_pb[$i]}" ZERG_SHARD_PORT_END="${_lane_pe[$i]}" \
        go test -p "${ppar}" ${race_flag} -timeout "${tmo}" -count="${count}" "${pk[@]}" ) >"${lg}" 2>&1 &
  fi
  pids+=($!)
done

# ── 并发跑包内测试组（件甲）：同一份 `go test`，只把「一次整包」换成「一次一个测试子集」──────────
if [ -n "${intra_pkg}" ]; then
  for j in $(seq 0 $((intra_shards - 1))); do
    gk=()
    while IFS= read -r _line; do [ -n "${_line}" ] && gk+=("${_line}"); done \
      < <(python3 -c "import json,sys;print('\n'.join(json.load(open(sys.argv[1]))['groups'][int(sys.argv[2])]))" "${intra_man}" "${j}")
    [ "${#gk[@]}" -gt 0 ] || { printf '✗ 测试组 %s 0 个用例（空组）⇒ 绝不开跑 ⇒ 不给结论(2)\n' "${j}" >&2; exit 2; }
    pat="$(printf '%s\n' "${gk[@]}" | paste -sd '|' -)"
    lg="${outdir}/intra-${mod//\//_}-${j}.log"; logs+=("${lg}")
    _li=$(( shards + j ))
    ( shard_close_lock_fd; cd "${mod}" && env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE \
        TMPDIR="${_lane_tmp[$_li]}" ZERG_GATE_LOCK_DIR="${_lane_lock[$_li]}" \
        ZERG_SHARD_WORKDIR="${_lane_work[$_li]}" ZERG_SHARD_INDEX="${_li}" \
        ZERG_SHARD_PORT_BASE="${_lane_pb[$_li]}" ZERG_SHARD_PORT_END="${_lane_pe[$_li]}" \
        go test -p "${ppar}" ${race_flag} -timeout "${tmo}" -count="${count}" -run "^(${pat})$" "${intra_path}" ) >"${lg}" 2>&1 &
    pids+=($!)
  done
fi

# ── 分路归因（2026-10-27 · B 层）：**超时片不许被压成红片** ─────────────────────────────────
#   病（本机实测）：4 片里**任一片超时**（`go test -timeout` 到点 ⇒ `panic: test timed out after`
#     + rc=1）与**任一片真红**（`--- FAIL:` + rc=1）在这下面是**同一个 rc=1、同一句人话**，
#     然后统一 `exit 1` ⇒ 上层 `run_step` 完全分不出来（panic 字面只活在**片日志**里，
#     步日志里只有 `✗ 路 i rc=1`）⇒ 4 条最贵的 go 步的「等超时」被永久记成「红」。
#   治法：每片 `wait` 后按**片日志**分两档（判据一字不改，只补归因），聚合按 FAIL ≻ BLOCKED 走。
lane_red=0; lane_to=0
for i in "${!pids[@]}"; do
  # ★ set -e 下 `wait` 返回非零会当场中断，连"分片跑完"都打不出来（实测：日志只有 ok 行、无总结、无报错）。
  #   改成"记下 rc 但不中断"：失败路照样在下面按归类收走。
  rc=0; wait "${pids[$i]}" || rc=$?
  rcs+=("${rc}")
  [ "${rc}" -eq 0 ] && continue
  # ★ 先判可读再读（✗ 2>/dev/null · 同上撞登记册棘轮）：读不到 ⇒ 落「红」档（与改前 grep 退 2 同档）。
  if [ -f "${logs[$i]}" ] && [ -r "${logs[$i]}" ] && grep -qE '^panic: test timed out after |^panic: test killed' "${logs[$i]}"; then
    lane_to=$((lane_to + 1))
    # ★ 这一行是**上层 A 层的判据字面**（`precommit-gates.sh` 的 `_timeout_cause` 认 `⏱ 路 N **超时**`）
    #   ⇒ 改字面必须两边同改，否则超时又会静默退回红。
    printf '⏱ 路 %s **超时** rc=%s ⇒ 日志 %s\n' "${i}" "${rc}" "${logs[$i]}" >&2
  else
    lane_red=$((lane_red + 1))
    printf '✗ 路 %s **红** rc=%s ⇒ 日志 %s\n' "${i}" "${rc}" "${logs[$i]}" >&2
  fi
done
printf '分片跑完：包片 %s + 包内组 %s · rc = %s · 红 %s 路 / 超时 %s 路\n' \
  "${shards}" "${intra_shards:-0}" "${rcs[*]}" "${lane_red}" "${lane_to}"
# 聚合不变式 **FAIL ≻ BLOCKED**：有红 ⇒ 1（既有语义一字不改）；无红、只有超时 ⇒ 2（家族「不给结论」码）；
#   全绿 ⇒ 0。★ 2 不是放宽：`_judge` 的 tri/tri-report 把 2 判 BLOCKED；而 `rc` 模式的 4 条 go 步会把 2
#   判红 ⇒ 必须先由上层 A 层归因（cause=shard-timeout）再落 BLOCKED —— **两层缺一不可**。
if [ "${lane_red}" -ne 0 ]; then printf '⇒ 有失败路 ⇒ rc=1\n'; exit 1; fi
if [ "${lane_to}" -ne 0 ]; then
  printf '⇒ 无红、但有 %s 路**超时**（「等不起」≠「等到坏结果」）⇒ rc=2（不给结论）\n' "${lane_to}"
  exit 2
fi

# ★ 结论有效性闸：跑测试期间工作树不许变。变了 ⇒ 本条结论**无效**（不是某个测试的错）。
fp_after="$(_fp "$mod")"
if [ -n "${fp_before}" ] && [ "${fp_before}" != "unknown" ] && [ -n "${fp_after}" ] && [ "${fp_after}" != "unknown" ] && [ "${fp_before}" != "${fp_after}" ]; then
  printf '✗ 跑测试期间**工作树被改动**（指纹 %s → %s）⇒ 本条测试结论无效\n' \
         "${fp_before:0:12}" "${fp_after:0:12}" >&2
  printf '  多半是并发编辑（另一个人在改文件）；请等改动停下后**重跑本条**，✗ 不要当成测试红去改测试。\n' >&2
  exit 1
fi
printf '⇒ 全路绿（rc=0）· 工作树指纹未变（%s）\n' "${fp_before:0:12}"; exit 0
