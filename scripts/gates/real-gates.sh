#!/usr/bin/env bash
# real-gates.sh —— **真跑档**（治 `all.sh` 默认档的假绿 · 缺口 `GAP-20260926-51` · 设计稿推荐 ⒝）
#
# 为什么要有本件：`all.sh` 默认档对每只门**只调它自己的 `--self-test`**（合成夹具），
# 从不碰真目标 ⇒ **真目标红着，`all.sh` 仍可 rc=0**。实测 87 只门里 **24 只**是这一形态
# （自检绿 · 真跑非 0）⇒ `all.sh` 绿 ≠ 真绿 ✗。本件把「**真目标现跑**」这一档补上。
#
# 纪律（硬性）
#   · **只读**：不写仓、不建库、不起服务、不联网、不 push、不起后台常驻进程；只写**临时目录**（退出即清）。
#   · **零共享面改动**：纯新增件 —— 一字未动 `all.sh` / `precommit-gates.sh` / 任何现存门。
#   · **不跑有副作用的真跑**：会**写盘/起服务/联网/构建/变异**的门一律列入「不在真跑面」白名单，
#     不跑，且在 `--json` 里逐只标 `skipped_reason`（**不许**静默跳过、**不许**当成绿）。
#   · **不改任何现存门**（发现门有问题 ⇒ 只报告，处置留给别的笔）。
#
# 两档（默认 **--fast**；全量必须显式给 --full）
#   --fast（默认） 只跑「实测 ≤3 s 且只读」的 **62 只** ⇒ 实测 ~21 s 档、覆盖 **22/24** 只假绿危险门
#   --full         再并上 5 只「只读但 >3 s」的慢门 ⇒ 全量真跑（**必须显式指定**）
#
# 退出码：0 跑到的都绿 · 1 有门**真跑**非 0（**逐门点名**）· 2 用法错（缺实参 / 未知参数 / `--timeout` 非法或越界 · 甲案 `GAP-20260928-46`）· 8 **判不了**（缺件 / 一只都没跑 / `--only` 点到不在真跑面的门）
#   rc=124 表示这一只超时（`--timeout`）—— 也是非 0，也进总 rc。
#
# 与其他件的字段关系（**不冲突**）
#   `all.sh --json` 用 `schema=zerg/gate-all/v1` · `items[].gate` + `items[].rc`（那个 `rc` 是**自检** rc）。
#   本件用 `schema=zerg/real-gates/v1` · `items[].name/rc_self/rc_real` ⇒ 既有键名一个没占、
#   语义也不撞（本件把「自检 rc」与「真跑 rc」摆成**两列并排**，`all.sh` 只有一列、结构上表达不了假绿）。
#
# 用法
#   bash scripts/gates/real-gates.sh                       # 真跑档 · fast（默认 · ~21 s）
#   bash scripts/gates/real-gates.sh --json                # 同上 · 机读（逐门 name/rc_self/rc_real/secs/first_line）
#   bash scripts/gates/real-gates.sh --full                # 全量真跑（显式 · 慢门也跑）
#   bash scripts/gates/real-gates.sh --only <门名>          # 只重跑一只门（all.sh 没有的过滤面）
#   bash scripts/gates/real-gates.sh --timeout 20          # 每只门的时限（默认 60 s · 慢门不无界拖）
#   bash scripts/gates/real-gates.sh --self-test           # **本脚本自己**的自检（成对正负控 · 合成夹具）
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT_DEFAULT="$(cd "${HERE}/../.." && pwd)"
# ★ 环境旋钮登记（本件现读的**这一枚** · 只登记、不改行为）—— `ZERG_REPO_ROOT` = **脚本侧仓根**。
#   谁读 / 读什么：紧接本块**下面那一行** `REPO_ROOT="${ZERG_REPO_ROOT:-${REPO_ROOT_DEFAULT}}"` —— 设了就
#   **无条件采信**（不校验它是不是真仓根、不回落）；不设 ⇒ 按本件位置上溯两级推得（`REPO_ROOT_DEFAULT`），
#   下一行 `GATEDIR="${REPO_ROOT}/scripts/gates"` 因此**也跟着换根**（真跑的门都从 `GATEDIR` 取）。
#   ★ 与 CLI 侧**同名族** `ZERG_REPO`（`core/cmd/zerg/root.go` 件头登记的那一枚）是**两枚、互不读取**：
#   脚本面**不认识** `ZERG_REPO`、CLI 面**不认识** `ZERG_REPO_ROOT` ⇒ 要用哪一面就在**哪一面显式设**。
#   为何要设 / 正确用法：只用来把真跑面指到**仓外的合成假仓根**（本件自检的 `run_fixture()` 就这么干：
#   `ZERG_REPO_ROOT="${fake}" ZERG_REAL_GATES_UNITTEST=1 bash "${BASH_SOURCE[0]}"`）或另一份仓副本；
#   日常真跑**不要设**（设错 ⇒ 跑的是别处那份仓的门、本仓一只没跑 ✗）。
#   ★ 位置说明：本块刻意落在**件头注释块之外**（`set -uo pipefail` 之下）—— 本件 `-h/--help` 是 awk
#   逐行打印**件头注释块**，往件头里加行 = 改 `--help` **既有输出** ⇒ 登记不许动它 ✗。
REPO_ROOT="${ZERG_REPO_ROOT:-${REPO_ROOT_DEFAULT}}"
GATEDIR="${REPO_ROOT}/scripts/gates"
PY="$(command -v python3 || true)"

MODE="fast"          # fast | full
JSON=0
SELF_TEST=0
TIMEOUT=60
ONLYS=()
ONCLS=()          # `--only` 点名的**名录外件**（显式点名 ⇒ 真跑 · 与默认档口径不同 · `GAP-20260928-112`）

while [ $# -gt 0 ]; do
  case "$1" in
    --fast)      MODE="fast" ;;
    --full)      MODE="full" ;;
    --json)      JSON=1 ;;
    --self-test) SELF_TEST=1 ;;
    --only)
      [ $# -ge 2 ] || { echo "real-gates.sh: --only 缺实参（见 --help）" >&2; exit 2; }
      ONLYS+=("$2"); shift ;;
    --timeout)
      [ $# -ge 2 ] || { echo "real-gates.sh: --timeout 缺实参（见 --help）" >&2; exit 2; }
      TIMEOUT="$2"; shift ;;
    -h|--help)   awk 'NR>1 && /^[^#]/ {exit} NR>1 {sub(/^# ?/, ""); print}' "${BASH_SOURCE[0]}"; exit 0 ;;
    *) echo "real-gates.sh: 未知参数 $1（见 --help）" >&2; exit 2 ;;
  esac
  shift
done

case "${TIMEOUT}" in
  ''|*[!0-9]*) echo "real-gates.sh: --timeout 必须是正整数秒（得 '${TIMEOUT}'）" >&2; exit 2 ;;
esac
[ "${TIMEOUT}" -ge 1 ] && [ "${TIMEOUT}" -le 3600 ] || { echo "real-gates.sh: --timeout 越界（1..3600）" >&2; exit 2; }

# 自检夹具用的逃生阀（**只**用于 --self-test 里的合成仓；真跑时是 0）
UNITTEST="${ZERG_REAL_GATES_UNITTEST:-0}"

# ────────────────────────────────────────────────────────────────────────────
# C 类退役（2026-10-09 · 三张旧名册**整体退役**）：`FAST_NAMES` 57 · `SLOW_NAMES` 4 · `SKIP_TABLE` 19
#   已逐名现读：FAST 57/57 与 SLOW 4/4 **全已离盘**；SKIP 19 中仅 `two-states-gate-mutate.py` 在盘（且属
#   `retire_exceptions` 例外类 · ✗ 不可退）。三张名册的**内联数据面**与只服务 `FAST/SLOW` 的 `in_list()`
#   一并删除 —— 真跑面**实际执行的集合一字未变**（现读 `.py` 面本就无在盘名录件；`.sh` 逐门自检档不受影响）。
#   `reason_for()` 保留：它现读 `${SKIP_TABLE}`，该变量此后**只在 `UNITTEST` 合成档**由下方自建夹具白名单
#   赋值 ⇒ 真仓真跑读到**空表**（无白名单）⇒ 现读 `.py` 面一律走 `skip-unclassified`（保守不进真跑面）。
#   ✗ 不动第 4 张 `SH_TABLE`（有真消费者 · 不在本单范围）。
# ────────────────────────────────────────────────────────────────────────────
reason_for() { printf '%s\n' "${SKIP_TABLE:-}" | awk -F'\t' -v n="$1" '$1==n{print $2": "$3; exit}'; }

# ────────────────────────────────────────────────────────────────────────────
# 本脚本自己的自检（成对正负控 · 合成夹具 · 不碰真目标）
# ────────────────────────────────────────────────────────────────────────────
if [ "${SELF_TEST}" = "1" ]; then
  if [ -z "${PY}" ]; then echo "real-gates.sh: 缺 python3 ⇒ 自检判不了（rc=8）" >&2; exit 8; fi
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/real-gates-selftest.XXXXXX")" || exit 8
  trap 'rm -rf "${tmp}"' EXIT
  bad=0
  chk() { if eval "$2"; then echo "   ✓ $1"; else echo "   ✗ $1${3:+（$3）}"; bad=$((bad+1)); fi; }

  fake="${tmp}/fake-repo"
  mkdir -p "${fake}/scripts/gates"
  # 夹具① 全绿门（自检 0 · 真跑 0）—— 文里带 `--self-test` 字面 ⇒ 有自检面
  printf '#!/usr/bin/env python3\n# 夹具门：认 --self-test\nimport sys\nsys.exit(0)\n' > "${fake}/scripts/gates/ok-gate.py"
  # 夹具② **假绿门**（自检 0 · 真跑 1）—— 本件存在的全部理由
  printf '#!/usr/bin/env python3\nimport sys\nsys.exit(0 if "--self-test" in sys.argv else 1)\n' > "${fake}/scripts/gates/fakegreen-gate.py"
  # 夹具③ 无自检面门（没有 --self-test 字面 · 真跑 0）⇒ rc_self 必须是 null（不是 0）
  printf '#!/usr/bin/env python3\nimport sys\nprint("real-only")\nsys.exit(0)\n' > "${fake}/scripts/gates/noself-gate.py"
  # 夹具④ 白名单成员门（真跑非 0，但**不许被跑**）⇒ 必须带 skipped_reason 点名
  #   ★ **A · 夹具与生产名册解耦**：名字**不与生产 SKIP_TABLE 撞**（旧名 `check-build-tags.py` 借生产名冒充
  #   白名单成员 ⇒ 生产名册一旦删该名，自检即假红）；白名单身份由下面 UNITTEST 档的**自建小夹具白名单**给定。
  printf '#!/usr/bin/env python3\nimport sys\nsys.exit(1)\n' > "${fake}/scripts/gates/fixture-whitelist-gate.py"
  # 夹具⑤ **需要参数的门**（自检 0 · 无参真跑 2＝用法错）⇒ 必须进 args_missing，**不许**进 fake_green
  printf '#!/usr/bin/env python3\n# 夹具门：认 --self-test / 无参真跑退 2\nimport sys\nsys.exit(0 if "--self-test" in sys.argv else 2)\n' > "${fake}/scripts/gates/needsarg-gate.py"
  # 夹具⑥ `.sh` 门 · 认 `--self-test` ⇒ 必须被**收进逐门自检档**（rc_self 有数）且**不真跑**（rc_real=null）
  printf '#!/usr/bin/env bash\n# 夹具 .sh 门：认 --self-test\ncase "${1:-}" in --self-test) exit 0 ;; esac\nexit 0\n' > "${fake}/scripts/gates/oksh-gate.sh"
  # 夹具⑦ `.sh` 门 · 无自检面 ⇒ 必须被**逐只点名**（state=sh-no-face · 不许静默）
  printf '#!/usr/bin/env bash\n# 夹具 .sh 门：无自检面\necho real-only\nexit 0\n' > "${fake}/scripts/gates/nofacesh-gate.sh"

  run_fixture() { ZERG_REPO_ROOT="${fake}" ZERG_REAL_GATES_UNITTEST=1 bash "${BASH_SOURCE[0]}" "$@" 2>&1; }

  # 负控 A：夹具② 是假绿 ⇒ 总 rc=1 且**两列并排**（rc_self=0 ∧ rc_real=1）
  outA="$(run_fixture --json)"; rcA=$?
  printf '%s\n' "${outA}" > "${tmp}/A.json"
  chk "负控 A：有假绿门 ⇒ 总 rc=1（不是 0）" "[ ${rcA} -eq 1 ]" "rc=${rcA}"
  chk "负控 A：假绿门**两列并排** rc_self=0 ∧ rc_real=1" "grep -q '\"name\":\"fakegreen-gate.py\",\"rc_self\":0,\"rc_real\":1' '${tmp}/A.json'" ""
  chk "负控 A：全绿门照打 rc_self=0 ∧ rc_real=0" "grep -q '\"name\":\"ok-gate.py\",\"rc_self\":0,\"rc_real\":0' '${tmp}/A.json'" ""
  # 负控 B：无自检面门 ⇒ rc_self=null（**不是** 0 · 也不是被静默跳过）
  chk "负控 B：无自检面门 rc_self=null（逐只点名）" "grep -q '\"name\":\"noself-gate.py\",\"rc_self\":null' '${tmp}/A.json'" ""
  # 负控 C：撞白名单的门**没被跑** ⇒ rc_real=null + skipped_reason 带理由类
  chk "负控 C：白名单门 rc_self=null ∧ rc_real=null（没被跑）" "grep -q '\"name\":\"fixture-whitelist-gate.py\",\"rc_self\":null,\"rc_real\":null' '${tmp}/A.json'" ""
  chk "负控 C：白名单门带 skipped_reason（**不许静默跳过**）" "grep -q '\"skipped_reason\":\"build: ' '${tmp}/A.json'" ""
  # ★ 成对 H（本档新增 · 对应 GAP-20261003-08）：无参门 rc_real=2 ⇒ 进 args_missing，**与假绿分离**
  chk "负控 H：无参门两列并排 rc_self=0 ∧ rc_real=2" "grep -q '\"name\":\"needsarg-gate.py\",\"rc_self\":0,\"rc_real\":2' '${tmp}/A.json'" ""
  chk "负控 H：meta.args_missing=1（新档真计到它）" "grep -q '\"args_missing\":1' '${tmp}/A.json'" ""
  chk "正控 H′：meta.fake_green=**1**（只有夹具②一只 ⇒ 无参门没被混算 · 这就是本档的牙）" "grep -q '\"fake_green\":1,' '${tmp}/A.json'" ""
  # ── 成对 SH（`GAP-20260927-38`：`.sh` 门件**收进逐门自检档**且**不真跑**）──
  chk "负控 SH-1：.sh 门有自检面 ⇒ 收进逐门自检档（rc_self=0 ∧ rc_real=null · 不真跑）" "grep -q '\"name\":\"oksh-gate.sh\",\"rc_self\":0,\"rc_real\":null' '${tmp}/A.json'" ""
  chk "负控 SH-1：.sh 门是逐只表**一等行**（state=sh-self · 不再只落 not_collected）" "grep -q '\"state\":\"sh-self\"' '${tmp}/A.json'" ""
  chk "负控 SH-2：无自检面的 .sh 门 ⇒ 逐只点名 skip（state=sh-no-face · 禁静默）" "grep -q '\"name\":\"nofacesh-gate.sh\",\"rc_self\":null,\"rc_real\":null' '${tmp}/A.json' && grep -q '\"state\":\"sh-no-face\"' '${tmp}/A.json'" ""

  # 成对正控 D：拿 **tmp 副本**把假绿门改回绿 ⇒ 总 rc 必须回 0（证明 rc=1 来自真目标）
  printf '#!/usr/bin/env python3\nimport sys\nsys.exit(0)\n' > "${fake}/scripts/gates/fakegreen-gate.py"
  outB="$(run_fixture)"; rcB=$?
  chk "正控 D：假绿门改成绿 ⇒ 总 rc=0（与负控 A 成对）" "[ ${rcB} -eq 0 ]" "rc=${rcB}"

  # 成对负控 E：把**另一件**改坏 ⇒ 立刻回红（判定有牙 · 不是恒绿）
  printf '#!/usr/bin/env python3\n# 夹具门：认 --self-test\nimport sys\nsys.exit(3)\n' > "${fake}/scripts/gates/ok-gate.py"
  outC="$(run_fixture)"; rcC=$?
  chk "负控 E：另一件改坏 ⇒ 立刻回红 rc=1（与正控 D 成对）" "[ ${rcC} -eq 1 ]" "rc=${rcC}"
  printf '#!/usr/bin/env python3\n# 夹具门：认 --self-test\nimport sys\nsys.exit(0)\n' > "${fake}/scripts/gates/ok-gate.py"
  run_fixture >/dev/null 2>&1; rcE=$?
  chk "正控 E′：复原 ⇒ 回绿 rc=0" "[ ${rcE} -eq 0 ]" "rc=${rcE}"

  # 负控 F：门目录读不到 ⇒ rc=8（判不了不许当绿）
  run_fixture_no_repo() { ZERG_REPO_ROOT="${tmp}/no-such-repo" ZERG_REAL_GATES_UNITTEST=1 bash "${BASH_SOURCE[0]}" "$@" 2>&1; }
  run_fixture_no_repo >/dev/null 2>&1; rcF=$?
  chk "负控 F：门目录读不到 ⇒ rc=8" "[ ${rcF} -eq 8 ]" "rc=${rcF}"
  # 负控 G：--only 点到「不在真跑面」的门 ⇒ 判不了 rc=8（不许当绿）
  run_fixture --only fixture-whitelist-gate.py >/dev/null 2>&1; rcG=$?
  chk "负控 G：--only 点到白名单门 ⇒ rc=8（判不了）" "[ ${rcG} -eq 8 ]" "rc=${rcG}"

  echo "── real-gates.sh 自检（成对正负控 · 真退出码）──"
  if [ "${bad}" -eq 0 ]; then echo "自检结论: 全过"; else echo "自检结论: **不过**（${bad} 条）"; fi
  [ "${bad}" -eq 0 ] && exit 0 || exit 8
fi

# ────────────────────────────────────────────────────────────────────────────
# 前置检查（缺件 ⇒ rc=8 · 判不了不许当绿）
# ────────────────────────────────────────────────────────────────────────────
if [ -z "${PY}" ]; then echo "real-gates.sh: 缺 python3 ⇒ **判不了**（rc=8）" >&2; exit 8; fi
if [ ! -d "${GATEDIR}" ]; then echo "real-gates.sh: 缺件 ${GATEDIR} ⇒ **判不了**（rc=8）" >&2; exit 8; fi

# 现盘门面（`*.py` = 真跑面 · `.sh` = 门件 · 真跑执行面只认 python3 ⇒ `.sh` 另立 `SH_LIVE`，
#   **逐只点名**进逐门自检档（class=self 者跑它自己的 `--self-test`）· 禁静默跳过 · `GAP-20260927-38`）
shopt -s nullglob
LIVE=()
for f in "${GATEDIR}"/*.py; do LIVE+=("$(basename "$f")"); done
SH_LIVE=()
for f in "${GATEDIR}"/*.sh; do SH_LIVE+=("$(basename "$f")"); done
shopt -u nullglob

# ── `.sh` 门面清册 + 逐只分类 + 棘轮（`GAP-20260927-38`）──────────────────────────────
#   病灶：本件收集面原只 `${GATEDIR}/*.py` ⇒ `.sh` 门件整批落在收集面外（连一行 NA 都没有）。
#   本表把「现盘 `.sh` 门件」钉成**已分类**集合，class 三档（禁静默跳过）：
#     self   = 有 `--self-test` 面且轻 ⇒ 进**逐门自检档**（本面 self 档真跑它自己的 `--self-test`）；
#     heavy  = 有 `--self-test` 面但重/姊妹面 ⇒ 本面不跑（逐只点名 + 理由）；
#     noface = 没有 `--self-test` 面 ⇒ 本面不跑（逐只点名）。
#   ★ **棘轮四条**（任一不成立 ⇒ rc=8 判不了 = 面态漂移不许当绿）：① 现盘 `.sh` 集合 == 本表键集
#     （门面变了没登记 ⇒ 判不了）；② `self` 档必须真含自检字面；③ `noface` 档必须**不含**自检字面；
#     ④ 下面的字面 SH_GATES 清册的键集 == 本表键集（外部消费方走字面正则 ⇒ 两边永不许漂移）。
#   ⚠ 只在真仓档跑棘轮（`UNITTEST=1` 的合成仓按自检字面现判分类）。
#   格式：门名 TAB class TAB 逐字理由
SH_TABLE="$(cat <<'EOF'
accept-no-probe.sh	self	件含 --self-test 字面（棘轮②可核）· 自检转交 accept-no-probe-selftest.sh · 只写 mktemp 临时根 ⇒ 0 处对仓写动作
accept-no-probe-selftest.sh	self	件含 --self-test 字面（棘轮②可核）· 自证件（accept-no-probe.sh 转交 · --self-test/--selftest 同档）· 现写现编于 mktemp 临时根（真仓 core/agent 一字不动）
check-build-cocoon-optin.sh	self	件含 --self-test 字面（棘轮②可核）· 自检=8 条成对负控（原样副本 = 正控 + default 塞回茧 / 汇总档丢一枚 / 默认档拼茧写法变味 / 缺仓不出声 / usage 摘旗标 / 文档茧决策没接上 / 失去默认档守卫 七条改坏 ⇒ 逐条红）· 只读两件（ui/Cargo.toml + 构建器）+ mktemp 临时夹具 ⇒ 0 处对仓写动作 · 主档 16 相（甲3/乙6/丙2/丁4/戊1）· rc 语义同其他 .sh 门（0 绿 / 1 红 / 2 判不了）
check-gate-bootstrap.sh	self	件含 --self-test 字面（棘轮②可核）· 自检=成对负控（4 类反例 + 好件）· 只写 mktemp 临时夹具 ⇒ 0 处对仓写动作
check-agentd-unit-default.sh	self	件含 --self-test 字面（棘轮②可核）· 自检=6 格成对负控（正控 + 硬编码 zerg-agentd / 缺机名推导 / 缺 darwin 半边 / LaunchAgent 作业名硬编码 / 件不在盘）· 只读**一个**件（安装器 `scripts/svc/setup-zerg.sh`）+ mktemp 临时夹具 ⇒ 0 处对仓写动作
check-upgrade-local-source.sh	self	件含 --self-test 字面（棘轮②可核）· 自检=7 格成对负控（正控 + 缺 REMOTE/REF / REMOTE 空 / REMOTE 无兜底 / REF 空字面 / 锚 0 命中 / 件不在盘）· 只读**一个**件（升级器）+ mktemp 临时夹具 ⇒ 0 处对仓写动作
judge-targets.sh	self	件含 --self-test 字面（棘轮②可核）· 自检=cmd_selftest（正控+负控）· 隔离根 ZERG_TARGET_ROOT=scratch（mktemp -d）⇒ 不碰真靶库/真状态
redaction-probes.sh	self	件含 --self-test 字面（棘轮②可核）· 自检按 SELFTEST_FUZZTIME 分流为短 fuzz · 只写临时日志 ⇒ 0 处对仓写动作
real-gates.sh	self	件含 --self-test 字面（棘轮②可核）· 自检=合成夹具（ZERG_REAL_GATES_UNITTEST · mktemp -d）· 不碰真目标 ⇒ 非真递归
all.sh	heavy	件含 --self-test 字面但重（逐门真跑全档姊妹面）⇒ 本面不跑（另由 all.sh 全档面覆盖）
precommit-gates.sh	heavy	件含 --self-test 字面但重（全档提交门 · 数十秒级）⇒ 本面不跑（另由 precommit-gates.sh 全档面覆盖）
mutation-smoke.sh	noface	件不含 --self-test/--selftest 字面（棘轮③可核）· 无参真跑建沙箱并变异 core 源码（SANDBOX/ZERG_WORKSPACE/ZERG_STATE_DIR）⇒ 有写动作 ⇒ 绝不按无参纳入
overlay-guard.sh	noface	件不含 --self-test/--selftest 字面（棘轮③可核）
probe-build-all-wall-wiring.sh	noface	件不含 --self-test/--selftest 字面（棘轮③可核）
shard-go-test.sh	noface	件不含 --self-test/--selftest 字面（棘轮③可核）
EOF
)"
# ★ 外部消费方：`scripts/gates/check-newfile-registry.py` 面⑨ `.sh` 门面清册走**字面正则**
#   抠那个字面数组（`load_sh_gates` :433）⇒ 这条**冻结清册**必须保留**字面形态**；
#   它与 SH_TABLE 键集**必相等**（下面棘轮第 ④ 条钉住，两边永不许漂移）。
SH_GATES=(accept-no-probe-selftest.sh accept-no-probe.sh all.sh check-build-cocoon-optin.sh check-gate-bootstrap.sh \
  judge-targets.sh mutation-smoke.sh precommit-gates.sh \
  probe-build-all-wall-wiring.sh real-gates.sh redaction-probes.sh shard-go-test.sh overlay-guard.sh check-upgrade-local-source.sh check-agentd-unit-default.sh)
sh_class() { printf '%s\n' "${SH_TABLE}" | awk -F'\t' -v n="$1" '$1==n{print $2; exit}'; }
sh_reason() { printf '%s\n' "${SH_TABLE}" | awk -F'\t' -v n="$1" '$1==n{print $3; exit}'; }
sh_is() { case "$1" in *.sh) return 0 ;; *) return 1 ;; esac; }
if [ "${UNITTEST}" = "1" ]; then
  # 合成仓：无真表 ⇒ 按**自检字面**现判分类（照拄 all.sh 三态口径）；棘轮不在合成仓跑。
  sh_class() { if grep -q -e '--self-test' -e '--selftest' "${GATEDIR}/$1" 2>/dev/null; then echo self; else echo noface; fi; }
  sh_reason() { echo "合成仓 · 按自检字面现判"; }
else
  sh_missing=(); for n in $(printf '%s\n' "${SH_TABLE}" | awk -F'\t' 'NF{print $1}'); do printf '%s\n' "${SH_LIVE[@]:-}" | grep -qxF "$n" || sh_missing+=("$n"); done
  sh_extra=(); for n in "${SH_LIVE[@]:-}"; do printf '%s\n' "${SH_TABLE}" | awk -F'\t' 'NF{print $1}' | grep -qxF "$n" || sh_extra+=("$n"); done
  sh_badclass=()
  sh_gates_keys="$(printf '%s\n' "${SH_GATES[@]}" | sort)"
  sh_tbl_keys="$(printf '%s\n' "${SH_TABLE}" | awk -F'\t' 'NF{print $1}' | sort)"
  sh_roster_mismatch=0
  [ "${sh_gates_keys}" = "${sh_tbl_keys}" ] || sh_roster_mismatch=1
  for n in "${SH_LIVE[@]:-}"; do
    cls="$(sh_class "$n")"
    case "$cls" in
      self)   grep -q -e '--self-test' -e '--selftest' "${GATEDIR}/${n}" 2>/dev/null || sh_badclass+=("${n}（self 档却无自检字面）") ;;
      noface) grep -q -e '--self-test' -e '--selftest' "${GATEDIR}/${n}" 2>/dev/null && sh_badclass+=("${n}（noface 档却有自检字面）") ;;
      heavy)  : ;;
      *)      sh_badclass+=("${n}（class 非法/未登记：'${cls}'）") ;;
    esac
  done
  if [ "${#sh_missing[@]}" -gt 0 ] || [ "${#sh_extra[@]}" -gt 0 ] || [ "${#sh_badclass[@]}" -gt 0 ] || [ "${sh_roster_mismatch}" -eq 1 ]; then
    echo "real-gates.sh: .sh 门面与分类清册（SH_TABLE）不符 ⇒ **判不了**（rc=8 · GAP-20260927-38）" >&2
    [ "${#sh_missing[@]}" -gt 0 ] && echo "  清册里点名但盘上没有：${sh_missing[*]}" >&2
    [ "${#sh_extra[@]}" -gt 0 ] && echo "  盘上有但没进清册：${sh_extra[*]}（新增 .sh 门件须同批登记进 SH_TABLE）" >&2
    [ "${#sh_badclass[@]}" -gt 0 ] && echo "  分类与现盘不符：${sh_badclass[*]}" >&2
    [ "${sh_roster_mismatch}" -eq 1 ] && echo "  ⚠ 字面 SH_GATES 清册与本表 SH_TABLE 键集不等 ⇒ 判不了（rc=8 · 两边不许漂移）" >&2
    exit 8
  fi
fi

# ── UNITTEST 合成仓：夹具白名单**自建**（A · 夹具与生产名册解耦）—— 生产名册（FAST/SLOW/SKIP）**已随 C 类退役离盘**；本档自建的这一张只在合成仓生效（真仓走不到这一支）────
#   病灶：合成夹具④ 原**借生产 `SKIP_TABLE` 里的真名**（`check-build-tags.py`）冒充白名单成员 ⇒
#   生产名册一旦删掉该名（C 类退役），自检即假红（17 格中 5 格：负控 C×2 · 正控 D · 正控 E′ · 负控 G）。
#   解耦：合成仓**自建小夹具白名单**（名字**不与生产名撞**）⇒ `reason_for` 在合成仓只读它，
#   自检的绿**与实际名册内容无关**。语义逐字保留：仍能捏「白名单不跑 ＋ 带 reason」（负控 C）
#   与「`--only` 点白名单件 ⇒ 判不了 rc=8」（负控 G）两个行为。真仓真跑走不到这一支。
if [ "${UNITTEST}" = "1" ]; then
  SKIP_TABLE="$(cat <<'EOF'
fixture-whitelist-gate.py	build	合成夹具：真跑非 0 但**不许被跑**（白名单成员 · 夹具自建 · 与生产名册解耦）
EOF
)"
fi

# ────────────────────────────────────────────────────────────────────────────
# 选面：SEQ/STATUS（**整个门面逐只点名** —— 没跑的也摆上台面，不许静默）
#   STATUS 闭集：run · skip-whitelist（不在真跑面）· skip-slow（本档不跑）· skip-unclassified（名单外新件）
# ────────────────────────────────────────────────────────────────────────────
SEQ=(); STATUS=()
add() { SEQ+=("$1"); STATUS+=("$2"); }
present() { [ -f "${GATEDIR}/$1" ]; }
# 名录外件标注用（**只读**：选面条件与执行面一字不改 · `GAP-20260928-112`）
in_oncls() { local x; for x in "${ONCLS[@]:-}"; do [ "${x}" = "$1" ] && return 0; done; return 1; }

if [ "${#ONLYS[@]}" -gt 0 ]; then
  for n in "${ONLYS[@]}"; do
    if ! present "$n"; then
      echo "real-gates.sh: --only 点的门不在盘：${n} ⇒ **判不了**（rc=8）" >&2; exit 8
    fi
    if [ -n "$(reason_for "$n")" ]; then add "$n" skip-whitelist
    elif sh_is "$n"; then :   # `.sh` 门件由下面「.sh 门面入表」块统一处理（真跑执行面不收）
    else
      add "$n" run
      # ★ 四态之外**还有一支**（`GAP-20260928-112`）：`--only` **不查名录**（C 类退役后**已无 `.py` 名录**）
      #   ⇒ 白名单外的在盘件被显式点名时**真跑**（白名单仍然生效）。这与默认档对同一件的口径**不同**
      #   （默认档 = `skip-unclassified` 保守不进真跑面）⇒ 不许只印 rc 两列了事：下面把「**名录外件**
      #   且是显式点名才跑的」逐只点出来（**只加标注**）。
      if [ "${UNITTEST}" != "1" ]; then
        ONCLS+=("$n")
      fi
    fi
  done
elif [ "${UNITTEST}" = "1" ]; then
  # 自检夹具档（**只此一处** · 靠 `ZERG_REAL_GATES_UNITTEST=1` 进 · 真仓真跑**走不到这一支**）：
  #   合成仓的门名对不上真名单 ⇒ 这一支把合成门当**真跑面内**的件喂给自检的正负控（白名单**仍然**生效）。
  #   ★ **别把这一支读成真仓口径**（`GAP-20260928-112`）：真仓真跑对名录外件是**保守不进真跑面**
  #   （`skip-unclassified` · 见下 `else` 支与汇总里该态的 reason）。四态各自现读、逐态分清：
  #   run · skip-whitelist · skip-slow · skip-unclassified。
  for n in "${LIVE[@]}"; do
    if [ -n "$(reason_for "$n")" ]; then add "$n" skip-whitelist; else add "$n" run; fi
  done
else
  # C 类退役：`FAST_NAMES`/`SLOW_NAMES` 已删 ⇒ 现读 `.py` 面（`LIVE`）**不再有「名录内」件**（`skip-slow`
  #   与 `--full` 的 slow 支随之空转 = 与改前同：改前 `SLOW_NAMES` 亦 4/4 离盘）。逐只按白名单（真仓为空）
  #   分 `skip-whitelist` / 否则 `skip-unclassified`（保守不进真跑面）。
  for n in "${LIVE[@]}"; do
    if [ -n "$(reason_for "$n")" ]; then add "$n" skip-whitelist; else add "$n" skip-unclassified; fi
  done
fi

# ── `.sh` 门面入表（**逐只点名** · `GAP-20260927-38`）────────────────────────────────
#   真跑执行面只认 python3 ⇒ `.sh` 门件**不进真跑面**；但**收进逐门自检档**（class=self 跑它自己的
#   `--self-test`），其余显式 skip + 理由（禁静默）。三档各一行、机读面 `state` 分得开。
add_sh_gate() {
  local n="$1" cls
  cls="$(sh_class "$n")"
  case "$cls" in
    self)   add "$n" sh-self ;;
    noface) add "$n" sh-noface ;;
    heavy)  add "$n" sh-heavy ;;
    *)      add "$n" sh-unknown ;;
  esac
}
if [ "${#ONLYS[@]}" -gt 0 ]; then
  for n in "${ONLYS[@]}"; do sh_is "$n" && present "$n" && add_sh_gate "$n"; done
else
  for n in "${SH_LIVE[@]:-}"; do [ -n "$n" ] || continue; add_sh_gate "$n"; done
fi

TARGETS=()
for i in "${!SEQ[@]}"; do [ "${STATUS[$i]}" = "run" ] && TARGETS+=("${SEQ[$i]}"); done
sh_targets=()
for i in "${!SEQ[@]}"; do [ "${STATUS[$i]}" = "sh-self" ] && sh_targets+=("${SEQ[$i]}"); done

UNCLASSIFIED=()
for i in "${!SEQ[@]}"; do [ "${STATUS[$i]}" = "skip-unclassified" ] && UNCLASSIFIED+=("${SEQ[$i]}"); done

# 收集面**面外**清册（`GAP-20260928-130` · **只读**）
#   本件**收集面**收两类：`${GATEDIR}/*.py`（真跑面 `LIVE`）+ `${GATEDIR}/*.sh`（门件 · 另立
#   `SH_LIVE` ⇒ 收进逐门自检档、真跑执行面不收 · `GAP-20260927-38`）。本清册 = **两类都不收的**其余
#   盘上件（`.md` / `.json` / `.tsv` / …）⇒ 它们在本面**未被收集、未被跑**（面态＝不适用），只读机面
#   的人不会把它静默读成「本面查过、没红」✗。`.sh` 门件**不在本清册**（已是逐只表里的**一等行**）。
NOTCOLL=()
NOTCOLL_REASON="not-collected: 收集面收 *.py（真跑面）+ *.sh（门件·自检档）⇒ 其余非两类件（.md/.json/.tsv/…）在本面**未被收集、未被跑**（面态＝不适用 · GAP-20260928-130）"
shopt -s nullglob
#   （`in_onlys` 只读 `ONLYS`（`--only` 原始清单）—— 与选面的 `in_oncls()` 各司其职、互不覆盖）
in_onlys() { local x; for x in "${ONLYS[@]:-}"; do [ "${x}" = "$1" ] && return 0; done; return 1; }
for f in "${GATEDIR}"/*; do
  [ -f "${f}" ] || continue
  case "$(basename "${f}")" in *.py|*.sh) continue ;; esac
  # `--only` **显式点名**过的件按既有行为**确实**被本面跑过（逐只表里有它）⇒ 不算面外未跑
  in_onlys "$(basename "${f}")" && continue
  NOTCOLL+=("$(basename "${f}")")
done
shopt -u nullglob



# ────────────────────────────────────────────────────────────────────────────
# 执行（有界并发 · 逐门日志落临时目录 · 退出即清）
# ────────────────────────────────────────────────────────────────────────────
TMPLOG="$(mktemp -d "${TMPDIR:-/tmp}/real-gates.XXXXXX")" || exit 8
trap 'rm -rf "${TMPLOG}"' EXIT
RESDIR="${TMPLOG}/res"; LOGDIR="${TMPLOG}/log"
mkdir -p "${RESDIR}" "${LOGDIR}"
JOBS="${ZERG_REAL_GATES_JOBS:-3}"
case "${JOBS}" in ''|*[!0-9]*) JOBS=3 ;; esac
# ★ 并发默认 **3**（不是 6）：实测这台机上 ~6 只仓库扫描类门同时跑会互相踩（`check-dryrun-semantics.py`
#   单跑 1.5 s ⇒ 6 路并发下 27 s，18× 膨胀）⇒ 并发越高反而越慢。3 路是本机实测的平衡点
#   （62 只 · 自检+真跑 ≈25 s）；`ZERG_REAL_GATES_JOBS=1` = 全串行（最可复现，最慢）。
[ "${JOBS}" -ge 1 ] || JOBS=1
HAVE_PERL=0; [ -n "$(command -v perl || true)" ] && HAVE_PERL=1

_now() { perl -MTime::HiRes=time -e 'printf "%.3f\n", time' 2>/dev/null || date +%s; }
_secs() { awk -v a="$1" -v b="$2" 'BEGIN{printf "%.2f", (b-a)}'; }

# 跑一只门的一个档；结果落在 ${RESDIR}/<mode>.<name>.tsv（self: 只有 rc；real: rc/secs/一线输出）
#   时限 = `perl -e 'alarm shift; exec @ARGV'` —— alarm **跨 exec 保留**（POSIX）⇒ 单进程硬上界，
#   不留看门狗进程（实测：以前那种 `( sleep T; kill ) &` 每只门留一个 `sleep 60` 孤儿 ✗）。超时 rc=142 ⇒ 归一 124。
_do_one() {
  local name="$1" mode="$2"
  local f="${GATEDIR}/${name}" logf="${LOGDIR}/${mode}.${name}.log" rcf="${RESDIR}/${mode}.${name}.tsv"
  local flag="" t0 t1 rc first interp="${PY}"
  case "${name}" in *.sh) interp="bash" ;; esac
  if [ "${mode}" = "self" ]; then
    if grep -q -- '--self-test' "${f}" 2>/dev/null; then flag="--self-test"
    elif grep -q -- '--selftest' "${f}" 2>/dev/null; then flag="--selftest"
    else printf 'NA\n' > "${rcf}"; return 0   # 无自检面 ⇒ rc_self=null（逐只点名，不许当 0）
    fi
  fi
  t0="$(_now)"
  if [ "${HAVE_PERL}" = "1" ]; then
    if [ -n "${flag}" ]; then
      ( cd "${REPO_ROOT}" && exec perl -e 'alarm shift; exec @ARGV' "${TIMEOUT}" "${interp}" "${f}" "${flag}" ) >"${logf}" 2>&1; rc=$?
    else
      ( cd "${REPO_ROOT}" && exec perl -e 'alarm shift; exec @ARGV' "${TIMEOUT}" "${interp}" "${f}" ) >"${logf}" 2>&1; rc=$?
    fi
  else
    # 没 perl ⇒ 只降级为「无时限」（照实登记在结论里），**不**伪装成有时限
    if [ -n "${flag}" ]; then
      ( cd "${REPO_ROOT}" && exec "${interp}" "${f}" "${flag}" ) >"${logf}" 2>&1; rc=$?
    else
      ( cd "${REPO_ROOT}" && exec "${interp}" "${f}" ) >"${logf}" 2>&1; rc=$?
    fi
  fi
  t1="$(_now)"
  [ "${rc}" -gt 128 ] && rc=124          # 被 SIGALRM 收掉 ⇒ 超时（124 · 非 0 也进总 rc）
  if [ "${mode}" = "self" ]; then
    printf '%s\n' "${rc}" > "${rcf}"
  else
    first="$(grep -m1 -v '^[[:space:]]*$' "${logf}" 2>/dev/null | LC_ALL=C head -c 400 | tr '\t' ' ' | tr -d '\r' || true)"
    [ -n "${first}" ] || first="（无输出）"
    printf '%s\t%s\t%s\n' "${rc}" "$(_secs "${t0}" "${t1}")" "${first}" > "${rcf}"
  fi
}

run_phase() {  # $1 = self|real · $2… = 门名列表（缺省 = TARGETS）
  local mode="$1" n pids=() running=0 p
  shift
  local targets
  if [ "$#" -gt 0 ]; then targets=("$@"); else targets=("${TARGETS[@]:-}"); fi
  for n in "${targets[@]:-}"; do
    [ -n "${n}" ] || continue
    _do_one "${n}" "${mode}" &
    pids+=("$!")
    running=$((running+1))
    if [ "${running}" -ge "${JOBS}" ]; then
      wait "${pids[0]}" 2>/dev/null || true
      pids=("${pids[@]:1}"); running=$((running-1))
    fi
  done
  for p in "${pids[@]:-}"; do [ -n "${p}" ] && wait "${p}" 2>/dev/null || true; done
}

if [ "${#TARGETS[@]}" -gt 0 ]; then run_phase self; run_phase real; fi
if [ "${#sh_targets[@]}" -gt 0 ]; then run_phase self "${sh_targets[@]}"; fi

# ────────────────────────────────────────────────────────────────────────────
# 汇总（唯一一份口径 · 人读与机读共用这张表）
#   ALLROWS 列：门名 \t run|skip \t rc_self \t rc_real \t secs \t first_line \t skipped_reason \t state
# ────────────────────────────────────────────────────────────────────────────
ALLROWS="${TMPLOG}/all.tsv"; : > "${ALLROWS}"
for i in "${!SEQ[@]}"; do
  n="${SEQ[$i]}"; st="${STATUS[$i]}"
  case "${st}" in
    sh-self)
      rss="$(cat "${RESDIR}/self.${n}.tsv" 2>/dev/null || echo NA)"; [ -n "${rss}" ] || rss=NA
      printf '%s\trun\t%s\t-\t-\t-\t-\tsh-self\n' "$n" "${rss}" >> "${ALLROWS}"
      continue ;;
    sh-noface)
      printf '%s\tskip\t-\t-\t-\t-\t%s\tsh-no-face\n' "$n" "sh-no-face: .sh 门件无自检面（无 --self-test/--selftest 字面）⇒ 本面不跑；真跑执行面只认 python3" >> "${ALLROWS}"
      continue ;;
    sh-heavy)
      printf '%s\tskip\t-\t-\t-\t-\t%s\tsh-heavy\n' "$n" "sh-heavy: $(sh_reason "$n")" >> "${ALLROWS}"
      continue ;;
    sh-unknown)
      printf '%s\tskip\t-\t-\t-\t-\t%s\tsh-unknown\n' "$n" "sh-unknown: .sh 门件未登记进 SH_TABLE ⇒ 判不了（rc=8 · 禁静默）" >> "${ALLROWS}"
      continue ;;
  esac
  if [ "${st}" != "run" ]; then
    reason=""
    case "${st}" in
      skip-whitelist)   reason="$(reason_for "$n")" ;;
      skip-slow)        reason="slow: 只读但实测 >3 s ⇒ 本档（--fast）不跑，请用 --full" ;;
      skip-unclassified) reason="unclassified: 名单外新件（副作用未经实测 ⇒ 保守不进真跑面，请登记后并入名单）" ;;
    esac
    printf '%s\tskip\t-\t-\t-\t-\t%s\t%s\n' "$n" "${reason}" "${st}" >> "${ALLROWS}"
    continue
  fi
  nself="$(cat "${RESDIR}/self.${n}.tsv" 2>/dev/null || echo NA)"
  nreal="$(cat "${RESDIR}/real.${n}.tsv" 2>/dev/null || printf '\t\t（没跑出结果）')"
  nrcr="$(printf '%s' "${nreal}" | cut -f1)"
  nsec="$(printf '%s' "${nreal}" | cut -f2)"
  nfirst="$(printf '%s' "${nreal}" | cut -f3)"
  # ★ 空字段一律写 `-`：bash 的 IFS 把**连续制表符**并成一个分隔符 ⇒ 留空列会把后面挤错位
  [ -n "${nrcr}" ] || nrcr="-"
  [ -n "${nsec}" ] || nsec="-"
  [ -n "${nfirst}" ] || nfirst="-"
  # ★ 第 8 列 = **逐件态**（`GAP-20260928-131` · 本列是机读面 `items[].state` 的**唯一**定义处）：
  #   `--only` 点到的**名录外件**是真跑了，但口径与名录内不同 ⇒ 不许与名录内 run 同形（旧版机读面
  #   `skipped_reason` 恒 null、无名录键 ⇒ 两者分不开）。用既有 `in_oncls()`（唯一判定处）。
  st_state="run"
  in_oncls "$n" && st_state="run-out-of-roster"
  printf '%s\trun\t%s\t%s\t%s\t%s\t-\t%s\n' "$n" "${nself}" "${nrcr}" "${nsec}" "${nfirst}" "${st_state}" >> "${ALLROWS}"
done

n_ran=0 n_skip=0 n_red=0 n_fake=0 n_selfred=0 n_wl=0 n_slow=0 n_args=0 n_shran=0 n_shskip=0
while IFS=$'\t' read -r nm st rs rr sec fl sk stt; do
  # `.sh` 门件行**单列计数**（不动 python 面任何计数语义 · GAP-20260927-38）
  case "${stt}" in
    sh-self)
      n_shran=$((n_shran+1))
      case "${rs}" in ''|'-'|'NA'|0) ;; *) n_selfred=$((n_selfred+1)) ;; esac
      continue ;;
    sh-no-face|sh-heavy|sh-unknown) n_shskip=$((n_shskip+1)); continue ;;
  esac
  if [ "${st}" = "skip" ]; then
    n_skip=$((n_skip+1))
    case "${sk}" in
      slow:*) n_slow=$((n_slow+1)) ;;
      unclassified:*) ;;
      *) n_wl=$((n_wl+1)) ;;
    esac
    continue
  fi
  n_ran=$((n_ran+1))
  # rc=2 同上：本档无参真跑 ⇒ 需要参数的门必退 2，那是**调用口径**不是「真跑红」，
  # 若算进 n_red 则 TOTAL 恒 1、正控永远回不了绿（GAP-20261003-08 的另一半）。
  case "${rr}" in '-'|'NA'|'') ;; 0) ;; 2) ;; *) n_red=$((n_red+1)) ;; esac
  case "${rs}" in
    '-'|'NA'|'') ;;
    # rc=2 = 本档对每只门**无参**真跑 ⇒ 需要参数的门必然退 2（用法错）；
    # 混进 fake_green 会盖住真信号 ⇒ 单列 args_missing（GAP-20261003-08）。
    0) case "${rr}" in '-'|'NA'|''|0) ;; 2) n_args=$((n_args+1)) ;; *) n_fake=$((n_fake+1)) ;; esac ;;
    *) n_selfred=$((n_selfred+1)) ;;
  esac
done < "${ALLROWS}"

skip_names="$(awk -F'\t' '$2=="skip" && $8 !~ /^sh-/{printf "%s%s", (c++?",":""), $1}' "${ALLROWS}" 2>/dev/null || true)"

if [ $((n_ran+n_shran)) -eq 0 ]; then TOTAL=8
elif [ "${n_red}" -gt 0 ] || [ "${n_selfred}" -gt 0 ]; then TOTAL=1
else TOTAL=0; fi

# ────────────────────────────────────────────────────────────────────────────
# 输出
# ────────────────────────────────────────────────────────────────────────────
MODE_LABEL="真跑档 · ${MODE}"
[ "${#ONLYS[@]}" -gt 0 ] && MODE_LABEL="真跑档 · --only（${#ONLYS[@]} 只）"

if [ "${JSON}" = "1" ]; then
  "${PY}" - "${ALLROWS}" "${MODE_LABEL}" "${#LIVE[@]}" "${n_ran}" "${n_skip}" "${n_red}" \
    "${n_fake}" "${n_selfred}" "${TIMEOUT}" "${TOTAL}" "${n_wl}" "${n_slow}" "${UNCLASSIFIED[*]:-}" \
    "${NOTCOLL_REASON}" "${NOTCOLL[*]:-}" "${n_args}" "${n_shran}" "${n_shskip}" "${#SH_LIVE[@]}" <<'PYEOF'
import json, os, sys
(a_rows, mode, total_live, ran, skipped, red, fake, selfred, tmo, rc, wl, slow, uncl,
 nc_reason, nc_names, args_missing, sh_ran, sh_notrun, sh_total) = sys.argv[1:20]
def num(v):
    if v in ("", "NA", "-"):
        return None
    try:
        return int(v)
    except ValueError:
        return None
items = []
with open(a_rows, encoding="utf-8", errors="replace") as fh:
    for line in fh:
        line = line.rstrip("\n")
        if not line:
            continue
        name, st, rs, rr, sec, fl, sk, stt = (line.split("\t") + [""] * 8)[:8]
        items.append({
            "name": name,
            "rc_self": num(rs),
            "rc_real": num(rr),
            "secs": (float(sec) if sec not in ("", "NA", "-") else None),
            "first_line": (fl if fl not in ("", "-") else None),
            "skipped_reason": (sk if (st == "skip" and sk not in ("", "-")) else None),
            # ★ 逐件**态**（`GAP-20260928-131` 机读面）：run（名录内真跑）· run-out-of-roster
            #   （名录外 · `--only` 显式点名 ⇒ 也真跑了，但口径与默认档不同）· skip-whitelist /
            #   skip-slow / skip-unclassified ⇒ 机读侧不再只能看到「rc_real 有数」，
            #   「名录内 run」与「名录外 run」**分得开**。定义处唯一 = ALLROWS 第 8 列。
            "state": (stt or ("skip" if st == "skip" else "run")),
        })
nc_list = [x for x in nc_names.split() if x]
out = {
    "schema": "zerg/real-gates/v1",
    "kind": "RealGates",
    "items": items,
    # ★ **面外清册**（`GAP-20260928-130`）：本面收集面只收 *.py ⇒ 这些件在本面**没跑**
    #   （面态＝不适用）。它们**不进 `items`**（逐只表与 `all.sh` 面同形：只含 `*.py` 件），
    #   单独一处、逐件给 `state` + `collected:false` ⇒ 机读侧问「这只 `.sh` 跑了没」有答案。
    "not_collected": {
        "total": len(nc_list),
        "state": "not-collected",
        "collected": False,
        "reason": nc_reason,
        "items": [{"name": x, "ext": os.path.splitext(x)[1],
                   "state": "not-collected", "collected": False} for x in nc_list],
    },
    "meta": {
        "mode": mode,
        "timeout": int(tmo),
        "gate_total": int(total_live),
        "ran": int(ran),
        "skipped": int(skipped),
        "red": int(red),
        "self_red": int(selfred),
        "fake_green": int(fake),
        "args_missing": int(args_missing),
        "skip_whitelist": int(wl),
        "skip_slow": int(slow),
        "unclassified": [x for x in uncl.split() if x],
        "not_collected_total": len(nc_list),
        "sh_total": int(sh_total),
        "sh_self_ran": int(sh_ran),
        "sh_not_run": int(sh_notrun),
        "rc": int(rc),
    },
}
json.dump(out, sys.stdout, ensure_ascii=False, separators=(",", ":"))
sys.stdout.write("\n")
PYEOF
  exit "${TOTAL}"
fi

echo "── 真跑档 · real-gates.sh（${MODE_LABEL} · 逐门**无参真跑** · 只读 · 与 all.sh 无关）──"
echo "   仓根：${REPO_ROOT}"
echo "   时限：每只 ${TIMEOUT}s（超时记 rc=124 · 也进总 rc）· 并发 ${JOBS}"
echo
echo "== 逐门两列并排（rc_self = 门自己的自检 · rc_real = 真目标现跑）=="
while IFS=$'\t' read -r nm st rs rr sec fl sk stt; do
  if [ "${st}" = "skip" ]; then
    printf '   rc_self=%-3s rc_real=%-3s %7s  %s  ← **没跑**（%s）\n' "—" "—" "—" "${nm}" "${sk}"
    continue
  fi
  mark=""; dsec="${sec}"; [ "${dsec}" = "-" ] && dsec="—"
  [ "${rs}" = "0" ] && case "${rr}" in
    ''|'-'|'NA'|0) ;;
    2) mark="  ← **调用缺参**（本档无参真跑 ⇒ rc=2 用法错 · 非假绿）" ;;
    *) mark="  ← **假绿**（自检绿 · 真跑非 0）" ;;
  esac
  [ "${rr}" = "124" ] && mark="  ← 超时（>${TIMEOUT}s · 慢门请用 --timeout 放宽）"
  # `--only` 点到的**名录外件**：它是**真跑了**（显式点名），但那不是默认档的口径 ⇒ 逐只点出来
  in_oncls "${nm}" && mark="${mark}  ← **名录外件**（--only 显式点名 ⇒ 真跑；默认档对名录外件**保守不进真跑面**）"
  case "${stt}" in sh-self) mark="${mark}  ← **.sh 门**（只跑自检 · 真跑执行面只认 python3）" ;; esac
  printf '   rc_self=%-4s rc_real=%-4s %7ss  %s%s\n' "${rs}" "${rr}" "${dsec}" "${nm}" "${mark}"
done < "${ALLROWS}"
echo
echo "== 结论 =="
echo "   共跑 ${n_ran} 只 · **真跑非 0 ${n_red} 只** · 假绿(自检绿∧真跑非 0) ${n_fake} 只 · 调用缺参(rc=2 用法错 · 非假绿) ${n_args} 只 · 自检非 0 ${n_selfred} 只"
echo "   没跑 ${n_skip} 只（不在真跑面 ${n_wl} · 本档不跑 ${n_slow} · 名单外新件 $((n_skip-n_wl-n_slow))）${skip_names:+：${skip_names}}"
if [ "${#ONCLS[@]}" -gt 0 ]; then
  echo "   ⚠ **名录外件** ${#ONCLS[@]} 只（--only 显式点名 ⇒ 本档**照跑**；默认档对名录外件**保守不进真跑面** —— 两种口径别读混）：${ONCLS[*]}"
fi
if [ "${#UNCLASSIFIED[@]}" -gt 0 ]; then
  echo "   ⚠ 名单外新件 ${#UNCLASSIFIED[@]} 只（**保守未跑** · 登记后并入 fast/slow/skip）：${UNCLASSIFIED[*]}"
fi
if [ "${#NOTCOLL[@]}" -gt 0 ]; then
  echo "   ⚠ 收集面**面外** ${#NOTCOLL[@]} 件（**面态＝不适用**：本面收集面收 *.py（真跑面）+ *.sh（门件·自检档）⇒ 其余件**未被收集、未被跑** · 别读成「查过没红」）：${NOTCOLL[*]}"
  echo "     （GAP-20260928-130：机读面见 JSON 的 not_collected；.sh 门件已是一等行 · 见上面「.sh 门件」一行的自检档读数）"
fi
if [ "${#SH_LIVE[@]}" -gt 0 ]; then
  echo "   .sh 门件 ${#SH_LIVE[@]} 只（**逐门自检档**跑 ${n_shran} · 本面不跑 ${n_shskip}）：逐只两列见上表（真跑执行面只认 python3 ⇒ .sh **不进真跑面**）"
fi
echo "   ⇒ **总 rc=${TOTAL}**"
if [ "${TOTAL}" -eq 8 ]; then
  echo "   （总 rc=8：**一只都没跑** ⇒ 判不了，不许当绿 ✗）"
elif [ "${TOTAL}" -ne 0 ]; then
  echo "   （总 rc 非 0：真相见上 —— 处置 = **真修**那只门/那只件，**不许**把本档改成只报绿 ✗）"
else
  echo "   （全绿：上面「真跑非 0」为 0；没跑的那些逐只点名在上，**不算绿** ✗）"
fi
exit "${TOTAL}"
#
# ────────────────────────────────────────────────────────────────────────────
# 口径登记（2026-10-13 · 缺口 `GAP-20260927-64` · A 组「门/判据面」）：**三份旧名册退役**
#   · 事实（现读）：`FAST_NAMES`(57) · `SLOW_NAMES`(4) · `SKIP_TABLE`(19) 三张**内联数据面**已随上文
#     C 类退役**整体离盘**（落于 HEAD）—— 退役前它们在本件**在册**（`in_list()` 读名录判「名录内」），
#     退役后本件**不再要求**任何「名录内」件：真仓 `.py` 面一律走「名单外」口径（见上文 `else` 支）。
#   · 处置（Mr2109 2026-10-13 拍板 · 决策底单 A 表）：**退役即此案处置** —— want 里的「按 AST 反证理由列 /
#     把 0 处写动作的只读门改挂名单」**不做**；原「SKIP_TABLE 理由与现读不符」的自然载体（那几只只读门）
#     已随件退役离盘 ⇒ 悬空理由随之消失。残余「只读门仍不进真跑面（走 skip-unclassified）」属**有意保留**
#     （保守不进真跑面 = 本件既有口径），不另开账，沿用「只消当前实例不许销」硬线维持仍缺。
#   · 两态（现读可核）：退役前 = 退役提交的父版本件里 `FAST_NAMES` **数据面**在册；退役后 = 现盘
#     `zerg code find FAST_NAMES --path scripts/gates` 只在**注释**里点名（数据面 0 处）。
#   · 本块只登记口径，✗ 不动本件任何选面 / 退码 / 执行面（上方逻辑一字未改）。
# ────────────────────────────────────────────────────────────────────────────
