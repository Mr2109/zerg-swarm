#!/usr/bin/env bash
# all.sh —— **门面统一入口**（缺口账 `Q-197`：「缺『门禁四数一条命令』/ 无统一入口」）。
#
# 一句话：**一条命令**把「门面现在怎么样」说清 —— ① 四数 ② 逐门 rc ③ 一个总 rc。
#   ① **四数**（口径**不另写一份**：现跑 `check-cli-contract.py`，从它那一行里抽，
#      抽不到 ⇒ **rc=8**，绝不猜、绝不当绿）——「命令树 N 条 · 矩阵 case N 条 · 空白 N 条 · 豁免 N 条」。
#   ② **逐门 rc 汇总**：**逐门按名调用**（不复制实现、不拼第二份清单）；
#   ③ **一个总 rc**：8（缺件 / 读不到）> 1（有门红）> 0（全绿）。
#
# 两个档（默认**便宜档**；要真跑整套就显式给 `--scope` / `--fast`）
#   默认（无旗标）    = **增量逐门自检档**（★ 本笔加速）：只对**本趟工作树里变动过**的判据件
#                       （`git diff` 已跟踪改动 ＋ `git ls-files --others` 未跟踪新增 ⇒ 过滤
#                        `scripts/gates/*.py|*.sh`）**按名调用**它自己的自检（合成夹具 · 不碰真目标 ·
#                       不联网）。前提：`--self-test` 是**合成夹具、只依赖判据件自身** ⇒ 未变动的
#                       判据件其自检结果**不可能变**。缺 git / 非 git 仓 / 读不动 ⇒ **回退全量**
#                       （over-run 安全 · under-run 才漏判）；本趟无变动件 ⇒ **明写「本趟未跑（无改动件）」**（✗ 不许静默）。
#   `--full-self`      = **全量逐门自检档**：133 只判据件**全跑**（供收口/排查用 · 与本笔之前的默认档逐字同口径）。
#   `--scope s`/`--fast`/`--step 名` = **真跑档**：**委派**给唯一来源 `precommit-gates.sh`
#                       （步骤表就在那里 · 本脚本**不复制**它的 add_step 清单）⇒ 逐门 rc 汇总照打。
#   `--json`           = 机器读面（六键包封同形：schema/items/meta）。
#
# ★ `Q-176` 第六批：逐门自检档里 **三种状态各自可见**（此前「文件里不含 `--self-test` 字面」的门
#   被**静默 `continue`** ⇒ 该类门**根本不被点名** ✗ —— 比 NA 更静默）：
#     ① **有 `--self-test`**（准拼法）⇒ 真跑，记 rc；
#     ② **只有 `--selftest`**（异拼）  ⇒ **也真跑**（用异拼旗标），并**点名提醒统一拼法**；
#     ③ **两个都没有**（没有自检面）    ⇒ **点名 `NA`**（单列、不进总 rc）—— **不许静默跳过** ✗。
#   ⇒ 门面总数**只增不减**：原来跑的那批 rc 一只不变，②③ 两批另摆上台面。
#
# `--real`（**第三列 `rc_real`** · 验收判据 A2/A6）
#   **跑不跑**：**只有显式**给 `--real` 才碰真跑面（实测本仓 ≈25 s 起 · 机器忙时（并发会话多）可达 ~80 s）—— **不给旗标时本脚本的输出与总 rc 逐字节不变**
#   （口径不偷偷变贵：默认档仍是「逐门自检 · 合成夹具」，真跑那 ~25 s 起的账**不会**落进默认档 ✗）。
#   **分位**（`rc_selftest` / `rc_real_total` · 缺口 `GAP-20260926-99`）：`--real` 时 meta 两分位**分列**
#         （自检侧 / 真跑侧）⇒ 假绿 `rc_selftest=0 ∧ rc_real_total≠0` 在机器面一眼可读（旧形态只有合并过的 `rc`）。
#   **A2**：`rc=0 ∧ rc_real≠0`（= **假绿**：自检绿 · 真目标红）⇒ **总 rc 必须为 1**（假绿计入总 rc ·
#         不许「看着全绿」）；逐门 `rc_real` 单列，没跑的（不在真跑面 / 本档不跑）记 null。
#   **A6 同源**：真跑面的**名单 / 白名单 / 阈值**只许**一处为真** = `real-gates.sh`（不在真跑面 20 只 ·
#         快档 62 只「实测 ≤3 s」· 慢档 5 只）。本件**一字不抄**这些常量 —— 只**委派**它跑
#         （`bash real-gates.sh --fast --json`）再读它的 `items[].rc_real` 摆成本件的第三列
#         ⇒ 两件**不可能各算一套**（在两件里各写一份名单 = 迟早分叉 ✗）。
#
# 退出码：0 全绿 · 1 有门红（**逐门点名**）· 8 **判不了**（缺件 / 读不到四数 —— 不许当绿）。
# 纪律：**只读**（不写仓、不建库、不 push）· 不联网 · 不起后台进程 · 不改任何已有文件。
#
# 用法
#   bash scripts/gates/all.sh                 # 增量逐门自检档（默认 · 便宜 · 只跑本趟变动件）
#   bash scripts/gates/all.sh --full-self     # 全量逐门自检档（133 只全跑 · 供收口/排查）
#   bash scripts/gates/all.sh --only <基名>    # 只跑这一只判据件的自检（收窄取证面 · 缺口 GAP-20260926-80）
#   bash scripts/gates/all.sh --json          # 同上，机读（meta 带 spell_mismatch / no_self_test_face）
#   bash scripts/gates/all.sh --fast          # 真跑档：快速档（委派 precommit-gates.sh --fast）
#   bash scripts/gates/all.sh --scope gates   # 真跑档：只跑「门自己的门」
#   bash scripts/gates/all.sh --real --json   # **真跑分位**（第三列 rc_real · 唯一口径来源 = real-gates.sh）
#   bash scripts/gates/all.sh --self-test     # **本脚本自己**的自检（成对负控 · 合成夹具）
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT_DEFAULT="$(cd "${HERE}/../.." && pwd)"
# ★ 环境旋钮登记（本件现读的**这一枚** · 只登记、不改行为）—— `ZERG_REPO_ROOT` = **脚本侧仓根**。
#   谁读 / 读什么：紧接本块**下面那一行** `REPO_ROOT="${ZERG_REPO_ROOT:-${REPO_ROOT_DEFAULT}}"` —— 设了就
#   **无条件采信**（不校验它是不是真仓根、不回落）；不设 ⇒ 按本件位置上溯两级推得（`REPO_ROOT_DEFAULT`）。
#   ★ 与 CLI 侧**同名族** `ZERG_REPO`（`core/cmd/zerg/root.go` 件头登记的那一枚）是**两枚、互不读取**：
#   脚本面**不认识** `ZERG_REPO`、CLI 面**不认识** `ZERG_REPO_ROOT` ⇒ 要用哪一面就在**哪一面显式设**；
#   两边都设 = 各管各的（不是「一设两用」）。写面/门禁动作请 `env -u ZERG_REPO`（见该件件头）。
#   为何要设 / 正确用法：只用来把本件指到**仓外的合成假仓根**（本件自检自己就这么再起本件：
#   `ZERG_REPO_ROOT="${fake}" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}"`）或指到另一份仓副本；
#   日常跑门面**不要设**（设错 ⇒ 读的是别处那份仓、四数照抽别处的数 ✗）。
#   ★ 位置说明：本块刻意落在**件头注释块之外**（`set -uo pipefail` 之下）—— 本件 `-h/--help` 是 awk
#   逐行打印**件头注释块**，往件头里加行 = 改 `--help` **既有输出** ⇒ 登记不许动它 ✗。
REPO_ROOT="${ZERG_REPO_ROOT:-${REPO_ROOT_DEFAULT}}"
PY="$(command -v python3 || true)"
GATES="${HERE}/precommit-gates.sh"
# A6 同源：真跑面的**唯一来源**（名单 / 白名单 / 阈值都在它那一处）—— 本件只**委派**，不抄
REALGATES="${HERE}/real-gates.sh"

JSON=0
SELF_TEST=0
REAL=0
FULLSELF=0            # --full-self：逐门自检档跑**全量** 133 只（默认走增量）
INCR=0                # 增量口径标记（默认档里据 --full-self/git 判定；真跑档恒 0）
INCR_NOTE=""          # 回退全量的理由（缺 git / 非 git 仓）
CHANGED_LIST=""       # 本趟变动件的 basename 清单（增量口径）
INCR_OFFDISK=""       # 变动集里已不在盘（删除/改名）的件（仅登记 · ✗ 不静默）
PASSTHRU=()            # 全部收窄旗标（人面显示用）
# ★ GAP-20260927-126：把「收窄味」与「`--step`」分开收 —— 原来它们只进 PASSTHRU（仅显示），
#   真跑档**从不消费** ⇒ `--scope x` / `--step n` 被静默丢弃、照样跑全表。
PASSTHRU_NARROW=()     # 喂 `--list` 的收窄味（`--fast` / `--scope <v>` —— 实测 `--list` 认这两味）
STEPONE=""             # `--step <名>`：实测 `--list --step <名>` **不认**（仍出全表）⇒ 不走 --list，直接当唯一步骤
ONLY=""                # --only <基名>：只跑这一只判据件的自检（逐门自检档用；缺口 GAP-20260926-80）
# ★ `--timeout <秒>`：逐门限时的秒数。**默认关**（空串 = 完全无时限 ⇒ 不给旗标时行为与今天逐字节相同）。
TO=""

while [ $# -gt 0 ]; do
  case "$1" in
    --json)      JSON=1 ;;
    --real)      REAL=1 ;;
    --self-test) SELF_TEST=1 ;;
    --full-self) FULLSELF=1 ;;
    # ★ `--timeout <秒>`：缺实参按本件既有的用法错口径（2）；**取值**校验在循环外（照拄 real-gates.sh:77-80）
    --timeout)
      [ $# -ge 2 ] || { echo "all.sh: $1 缺实参（见 --help）" >&2; exit 2; }
      TO="$2"; shift ;;
    --only)
      [ $# -ge 2 ] || { echo "all.sh: $1 缺实参（见 --help）" >&2; exit 2; }
      ONLY="$2"; shift ;;
    --fast)
      PASSTHRU+=("--fast"); PASSTHRU_NARROW+=("--fast") ;;
    # ★ GAP-20260927-126：收窄味分开收 —— `--scope` 喂 `--list`；`--step` 单独走 STEPONE
    #   （`--list` 不认 `--step`）；`--outdir` 照旧只登记（display），不改每步真跑的落点。
    --scope)
      [ $# -ge 2 ] || { echo "all.sh: $1 缺实参（见 --help）" >&2; exit 2; }
      PASSTHRU+=("--scope" "$2"); PASSTHRU_NARROW+=("--scope" "$2"); shift ;;
    --step)
      [ $# -ge 2 ] || { echo "all.sh: $1 缺实参（见 --help）" >&2; exit 2; }
      PASSTHRU+=("--step" "$2"); STEPONE="$2"; shift ;;
    --outdir)
      [ $# -ge 2 ] || { echo "all.sh: $1 缺实参（见 --help）" >&2; exit 2; }
      PASSTHRU+=("--outdir" "$2"); shift ;;
    -h|--help)   awk 'NR>1 && /^[^#]/ {exit} NR>1 {sub(/^# ?/, ""); print}' "${BASH_SOURCE[0]}"; exit 0 ;;
    *) echo "all.sh: 未知参数 $1（见 --help）" >&2; exit 2 ;;
  esac
  shift
done

# ★ `--timeout` 取值校验（照拄同族 `scripts/gates/real-gates.sh:77-80` 的体例）：
#   非正整数 / 越界（1..3600）= **参数值无效** ⇒ 用法码 **2**（**甲案** · 2026-09-28 拍板 ·
#   `GAP-20260928-46`：值无效 / 空串 / 缺实参一律走 2；`8` 只留给真「读不到」的 BLOCKED）。
if [ -n "${TO}" ]; then
  case "${TO}" in
    ''|*[!0-9]*) echo "all.sh: --timeout 必须是正整数秒（得 '${TO}'）" >&2; exit 2 ;;
  esac
  [ "${TO}" -ge 1 ] && [ "${TO}" -le 3600 ] || { echo "all.sh: --timeout 越界（1..3600）" >&2; exit 2; }
fi

# ★ `--real` 与「真跑档（委派 `precommit-gates.sh`）」**不是同一档** ⇒ 同时给 = 判不了（不许替用户猜）
if [ "${REAL}" = "1" ] && [ "${#PASSTHRU[@]}" -gt 0 ]; then
  echo "all.sh: --real 与 --fast/--scope/--step 不同档（--real = 逐门自检 + 真跑分位；要全量真跑请用 real-gates.sh --full）" >&2
  exit 8
fi

# ★ `--only` 只作用于**逐门自检档**（它按判据件基名收窄）⇒ 与真跑档（委派 precommit-gates.sh）不同档。
if [ -n "${ONLY}" ] && [ "${#PASSTHRU[@]}" -gt 0 ]; then
  echo "all.sh: --only 只作用于逐门自检档（与 --fast/--scope/--step 不同档 —— 真跑档请用 gate run --step）" >&2
  exit 2
fi

# 自检夹具用的逃生阀（**只**用于 --self-test 里的合成仓；真跑时是 0 ⇒ 四数照抽）
UNITTEST="${ZERG_ALLSH_UNITTEST:-0}"
# ★ GAP-20260927-126：真跑档收窄负控要一只**夹具委派件**（合成仓里没有真 precommit-gates.sh）。
#   只在自检逃生阀下允许把委派件指到夹具（真跑时该旋钮不生效 ⇒ 与今天逐字同 · 照拄 ZERG_ALLSH_NO_PERL 体例）。
if [ "${UNITTEST}" = "1" ] && [ -n "${ZERG_ALLSH_GATES:-}" ]; then GATES="${ZERG_ALLSH_GATES}"; fi

if [ -z "${PY}" ]; then echo "all.sh: 缺 python3 ⇒ 判不了（rc=8）" >&2; exit 8; fi

# ══════════════════════════════════════════════════════════════════
# ★ `--timeout <秒>`（逐门限时）—— 本块**刻意落在件头注释块之外**（照拄上面 `ZERG_REPO_ROOT`
#   登记块的同一条理由：往件头加行 = 改 `-h/--help` 的**既有输出** ⇒ 不许 ✗）。
#   · 机制 = `perl -e 'alarm shift; exec @ARGV'`（照拄同族现成体例 `scripts/gates/real-gates.sh:342`）：
#     `alarm` **跨 exec 保留**（POSIX · 该件 327 行已书面论证）⇒ **单进程硬上界**、
#     **不留看门狗进程**（`( sleep T; kill ) &` 那种写法已被仓内实测否决 ⇒ 本件不用它）。
#   · ★ **绝对不写 `--`**：`... N -- 程序 …` 会**静默不动作**（perl 把 `--` 当程序名 ⇒ 实测 rc=0 / 0 s）。
#     书面证据：`scripts/gates/mutate-scan:79/365`、`scripts/gates/mutate-scan.md:167`。现跑坐实：
#     真形态 rc=142（被 SIGALRM 收掉）· 2 s 收口；假形态 rc=0 · 0 s。
#   · rc 口径：被收掉（`r > 128`）⇒ 该门记 **8 = 判不了**（逐字依本件 35 行的「8 判不了」与
#     8 行的「8（缺件/读不到）> 1（有门红）> 0（全绿）」次序）。★ 不照抄 `real-gates.sh:355` 的 `124`
#     （那是**它那一面**已自洽的口径，要不要收编属另一单）。
#   · 不给 `--timeout`（TO 空）⇒ `has_to` 恒假 ⇒ 下面每个调用点都走 else 的**原路径**（改动只新增支路）。
HAVE_PERL=0; [ -n "$(command -v perl || true)" ] && HAVE_PERL=1
# 自检逃生阀：**只**用于 `--self-test` 里模拟「本机无 perl」（真跑不设 ⇒ 照实探测 `command -v perl`）
[ "${ZERG_ALLSH_UNITTEST:-0}" = "1" ] && [ "${ZERG_ALLSH_NO_PERL:-0}" = "1" ] && HAVE_PERL=0

# 限时实现是否真的在位（人面/机面**都照实登记**）
TO_IMPL="none"; [ "${HAVE_PERL}" = "1" ] && TO_IMPL="perl-alarm"
if [ -n "${TO}" ] && [ "${HAVE_PERL}" != "1" ]; then
  echo "all.sh: --timeout ${TO}s **未生效**（本机没有 perl ⇒ 只降级为『无时限』· 照实登记，不谎报限时）" >&2
fi

# ★ 只在「给了 --timeout 且本机有 perl」时才限时；否则调用方走原路径（**不伪装**）
has_to() { [ -n "${TO}" ] && [ "${HAVE_PERL}" = "1" ]; }
# 限时包：`exec` 掉**本子壳** ⇒ alarm 跨 exec 保留。★ 只许在 `( … )`／`< <( … )` 里调用
to_wrap() { exec perl -e 'alarm shift; exec @ARGV' "${TO}" "$@"; }
# `--list` 取步骤清单（限时档裹同一枚 shim；无旗标 = 原样那一串 ⇒ 真跑档逐字不变）
# ★ GAP-20260927-126：把**收窄味**（--fast/--scope）传给 `--list` ⇒ 步骤枚举随之收窄
#   （原来恒 `--list` 无参 ⇒ 无论给什么收窄旗标都枚举全表）。`--step` 不走这里（见 STEPONE 分支）。
#   `${arr[@]+...}` 空数组守卫：bash 3.2 + `set -u` 下裸 `"${arr[@]}"` 空数组会 unbound 报错。
list_steps() { if has_to; then to_wrap bash "${GATES}" --list ${PASSTHRU_NARROW[@]+"${PASSTHRU_NARROW[@]}"}; else bash "${GATES}" --list ${PASSTHRU_NARROW[@]+"${PASSTHRU_NARROW[@]}"}; fi; }
# ★ GAP-20261010-13：**机读面**优先 —— `--list --plain`（每步 `scope<TAB>mode<TAB>名` · 无表头·无计数）。
#   改前本件从 `--list` **人面**里 sed 抠步名（文案一字变即静默失效 · 见下方 steps_src 旧注）；
#   现机读面优先、人面只作退化路（旧闸脚本不认 --plain 时）；机读面在场而形状坏 ⇒ 响亮非 0。
list_steps_plain() { if has_to; then to_wrap bash "${GATES}" --list --plain ${PASSTHRU_NARROW[@]+"${PASSTHRU_NARROW[@]}"}; else bash "${GATES}" --list --plain ${PASSTHRU_NARROW[@]+"${PASSTHRU_NARROW[@]}"}; fi; }
_now() { perl -MTime::HiRes=time -e 'printf "%.3f\n", time' 2>/dev/null || date +%s; }
_secs() { awk -v a="$1" -v b="$2" 'BEGIN{printf "%.2f", (b-a)}'; }

# 逐门日志落在临时目录（**只读**纪律：不写仓内）；退出即清（日志只在汇总期间活）
TMPLOG="$(mktemp -d "${TMPDIR:-/tmp}/allsh-logs.XXXXXX")" || exit 8
trap 'rm -rf "${TMPLOG}"' EXIT

# ── 本脚本自己的自检（成对负控 · 合成夹具 · 不碰真目标）────────────────────────
if [ "${SELF_TEST}" = "1" ]; then
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/allsh-selftest.XXXXXX")" || exit 8
  trap 'rm -rf "${tmp}" "${TMPLOG}"' EXIT
  bad=0
  chk() { if eval "$2"; then echo "   ✓ $1"; else echo "   ✗ $1${3:+（$3）}"; bad=$((bad+1)); fi; }

  # 负控 A：合成「一只门红」的仓 ⇒ 总 rc 非 0 **且逐门点名**
  fake="${tmp}/fake-repo"
  mkdir -p "${fake}/scripts/gates"
  printf '#!/usr/bin/env python3\n# --self-test（夹具门：认这个旗标）\nimport sys\nsys.exit(0)\n' > "${fake}/scripts/gates/ok-gate.py"
  printf '#!/usr/bin/env python3\n# --self-test（夹具门：认这个旗标）\nimport sys\nsys.exit(1)\n' > "${fake}/scripts/gates/bad-gate.py"
  # 夹具门 · 异拼档：**只**认 `--selftest` ⇒ 必须也被跑到（不许读成 NA / 不许跳过）
  printf '#!/usr/bin/env python3\n# 夹具门：只认旧拼法\nimport sys\nsys.exit(0 if "--selftest" in sys.argv else 3)\n' > "${fake}/scripts/gates/spell-gate.py"
  # 夹具门 · 没有自检面档：两个拼法都不认 ⇒ 必须被**点名 NA**（不许静默跳过）
  printf '#!/usr/bin/env python3\n# 夹具门：两个自检拼法都不认（没有自检面）\nimport sys\nsys.exit(0)\n' > "${fake}/scripts/gates/noface-gate.py"
  out="$(ZERG_REPO_ROOT="${fake}" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}" 2>&1)"; rc=$?
  printf '%s\n' "${out}" > "${tmp}/a.txt"
  chk "负控 A：有门红 ⇒ 总 rc=1（不是 0）" "[ ${rc} -eq 1 ]" "rc=${rc}"
  chk "负控 A：**逐门点名**那只红的" "grep -q 'rc=1  *bad-gate.py' '${tmp}/a.txt'" ""
  chk "负控 A：绿的那只照打 rc=0" "grep -q 'rc=0  *ok-gate.py' '${tmp}/a.txt'" ""
  # 负控 D：异拼门（只认 `--selftest`）⇒ **真被执行**（rc=0 点名），且**没被读成 NA**
  chk "负控 D：异拼门（只认旧拼法）⇒ 也真跑（rc=0 点名）" "grep -q 'rc=0  *spell-gate.py' '${tmp}/a.txt'" "rc 行缺失"
  chk "负控 D：异拼门**不是** NA（不许静默）" "! grep -q 'rc=NA  *spell-gate.py' '${tmp}/a.txt'" ""
  # 负控 E：没有自检面的门 ⇒ **点名 NA**（此前被静默 continue ⇒ 根本不被点名 ✗）
  chk "负控 E：没有自检面的门 ⇒ 点名 rc=NA（不是静默跳过）" "grep -q 'rc=NA  *noface-gate.py' '${tmp}/a.txt'" "该门没被点名"
  chk "负控 E：同名行还带「没有自检面」逐字" "grep -q '没有自检面' '${tmp}/a.txt'" ""
  # 成对正控：把红那只与「没有自检面」那只都拿掉 ⇒ 回绿（rc=0）
  #   ★ GAP-20260927-132 ② 之后 NA 也进总 rc ⇒ 夹具里留着 noface-gate.py 就到不了 0。
  rm -f "${fake}/scripts/gates/bad-gate.py" "${fake}/scripts/gates/noface-gate.py"
  out2="$(ZERG_REPO_ROOT="${fake}" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}" 2>&1)"; rc2=$?
  chk "正控 B：红件与无自检面件都拿掉 ⇒ rc=0（与负控 A 成对）" "[ ${rc2} -eq 0 ]" "rc=${rc2}"
  # ── 负控 F / 正控 F′（★ GAP-20260927-132 ② 的牙）：**只有 NA、没有红** ⇒ 总 rc 也必须非 0 ──────
  #   成对：放进一只无自检面的门 ⇒ 总 rc 非 0 且逐只点名；拿走 ⇒ 回 0。
  #   旧形态（NA 单列、不进总 rc）下，这一对两侧都会是 rc=0 ⇒ 这颗牙当时不在。
  printf '#!/usr/bin/env python3\n# 夹具门：没有自检面（NA 牙 · GAP-132 ②）\nimport sys\nsys.exit(0)\n' > "${fake}/scripts/gates/noface2-gate.py"
  outF="$(ZERG_REPO_ROOT="${fake}" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}" 2>&1)"; rcF=$?
  printf '%s\n' "${outF}" > "${tmp}/f.txt"
  chk "负控 F：只有「没有自检面(NA)」的门 ⇒ 总 rc 非 0（NA 并入总 rc · 不许当绿）" "[ ${rcF} -ne 0 ]" "rc=${rcF}"
  chk "负控 F：那只 NA 门被逐只点名 rc=NA" "grep -q 'rc=NA  *noface2-gate.py' '${tmp}/f.txt'" "该门没被点名"
  rm -f "${fake}/scripts/gates/noface2-gate.py"
  outF2="$(ZERG_REPO_ROOT="${fake}" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}" 2>&1)"; rcF2=$?
  chk "正控 F′：NA 门拿掉 ⇒ 回 rc=0（与负控 F 成对）" "[ ${rcF2} -eq 0 ]" "rc=${rcF2}"
  # 负控 C：门脚本目录**读不到** ⇒ rc=8（判不了不许当绿）
  out3="$(ZERG_REPO_ROOT="${tmp}/no-such-repo" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}" 2>&1)"; rc3=$?
  chk "负控 C：门目录读不到 ⇒ rc=8" "[ ${rc3} -eq 8 ]" "rc=${rc3}"

  # ══ 负控 H（★ GAP-20260927-126：真跑档**收窄旗标必须真收窄**，不许静默跑全表）══
  #   夹具委派件（只认 `--list`（收窄 --fast/--scope）· `--step <名> --only-step`）——
  #   经 ZERG_ALLSH_GATES 逃生阀指进去（真跑档的委派件 GATES 默认钉在本件目录，夹具仓里没有）。
  fr="${tmp}/fake-run"
  mkdir -p "${fr}/scripts/gates"
  cat > "${fr}/scripts/gates/precommit-gates.sh" <<'FIXEOF'
#!/usr/bin/env bash
# 夹具 precommit-gates.sh：--list（收窄 --fast/--scope · 机读面 --plain）· --step <名> --only-step
step=""; scope=""; fast=0; listmode=0; plain=0
while [ $# -gt 0 ]; do
  case "$1" in
    --list) listmode=1 ;;
    --plain) plain=1 ;;
    --fast) fast=1 ;;
    --scope) shift; scope="$1" ;;
    --step) shift; step="$1" ;;
  esac
  shift
done
if [ "$listmode" = 1 ]; then
  if [ "$fast" = 1 ]; then
    if [ "$plain" = 1 ]; then printf 'go\ttri\ts-one\ngo\ttri\ts-two\n'
    else printf '   go tri s-one\n   go tri s-two\n共 2 步\n'; fi
  elif [ "$scope" = public ]; then
    if [ "$plain" = 1 ]; then printf 'public\ttri\tpub-x\n'
    else printf '   public tri pub-x\n共 1 步\n'; fi
  else
    if [ "$plain" = 1 ]; then printf 'go\ttri\ts-one\ngo\ttri\ts-two\npublic\ttri\tpub-x\n'
    else printf '   go tri s-one\n   go tri s-two\n   public tri pub-x\n共 3 步\n'; fi
  fi
  exit 0
fi
case "$step" in s-one|s-two|pub-x) exit 0 ;; *) echo "夹具：未知步 '$step'" >&2; exit 2 ;; esac
FIXEOF
  run_fr() { ZERG_ALLSH_GATES="${fr}/scripts/gates/precommit-gates.sh" ZERG_REPO_ROOT="${fr}" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}" "$@" 2>&1; }
  outH="$(run_fr --scope public)"; rcH=$?; printf '%s\n' "${outH}" > "${tmp}/h1.txt"
  chk "负控 H①：--scope public ⇒ 步骤**收窄**到 pub-x（含 pub-x · 不含 s-one）" "grep -q 'pub-x' '${tmp}/h1.txt' && ! grep -q 's-one' '${tmp}/h1.txt'" "全表未收窄"
  chk "负控 H①：收窄档 rc=0（夹具全绿）" "[ ${rcH} -eq 0 ]" "rc=${rcH}"
  outH2="$(run_fr --fast)"; rcH2=$?; printf '%s\n' "${outH2}" > "${tmp}/h2.txt"
  chk "负控 H②：--fast ⇒ 收窄到 2 步（含 s-one · 不含 pub-x）" "grep -q 's-one' '${tmp}/h2.txt' && ! grep -q 'pub-x' '${tmp}/h2.txt'" "全表未收窄"
  outH3="$(run_fr --step s-two)"; rcH3=$?; printf '%s\n' "${outH3}" > "${tmp}/h3.txt"
  chk "负控 H③：--step s-two ⇒ 恰好 1 步（含 s-two · 不含 s-one/pub-x）" "grep -q 's-two' '${tmp}/h3.txt' && ! grep -q 's-one' '${tmp}/h3.txt' && ! grep -q 'pub-x' '${tmp}/h3.txt'" "未收窄到唯一步"
  chk "负控 H③：--step s-two ⇒ rc=0（该步绿）" "[ ${rcH3} -eq 0 ]" "rc=${rcH3}"
  outH4="$(run_fr --step zz-no-such-step)"; rcH4=$?
  chk "负控 H④：--step <不存在> ⇒ 总 rc≠0（判不了/红 · 不许当绿）" "[ ${rcH4} -ne 0 ]" "rc=${rcH4}"
  outH5="$(run_fr --outdir "${tmp}/od")"; rcH5=$?; printf '%s\n' "${outH5}" > "${tmp}/h5.txt"
  chk "正控 H⑤：不给收窄旗标（只给 --outdir）⇒ 全表 3 步都在" "grep -q 's-one' '${tmp}/h5.txt' && grep -q 's-two' '${tmp}/h5.txt' && grep -q 'pub-x' '${tmp}/h5.txt'" "成对正面：收窄不是把步骤吞掉"

  # ══ 负控 F（★ 本单唯一**能分真假**的那一格）：`--timeout` 真的会动作、且超时按「判不了(8)」记 ══
  #   夹具门 · 长睡档（逐字含 `--self-test` ⇒ 走上面那三种状态里的**准拼法**支）
  fto="${tmp}/fake-timeout"
  mkdir -p "${fto}/scripts/gates"
  printf '#!/usr/bin/env python3\n# --self-test（夹具门：故意长睡 999 s，验 --timeout 真的会收口）\nimport time\ntime.sleep(999)\n' > "${fto}/scripts/gates/hang-gate.py"
  if [ "${HAVE_PERL}" = "1" ]; then
    tF0="$(_now)"
    outF="$(ZERG_REPO_ROOT="${fto}" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}" --timeout 2 2>&1)"; rcF=$?
    tF1="$(_now)"; fsecs="$(_secs "${tF0}" "${tF1}")"
    printf '%s\n' "${outF}" > "${tmp}/f.txt"
    outFj="$(ZERG_REPO_ROOT="${fto}" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}" --timeout 2 --json 2>&1)"; rcFj=$?
    printf '%s\n' "${outFj}" > "${tmp}/fj.txt"
    chk "负控 F：给了 --timeout 2 ⇒ 整轮墙钟 ≤ 3s **收口**（999s 长睡被硬上界截断）" "[ ${fsecs%.*} -le 3 ]" "墙钟=${fsecs}s"
    chk "负控 F（人面）：那只门**被点名**且 rc=8（**判不了** · 不是 0 不是 1）" "grep -q 'rc=8  *hang-gate.py' '${tmp}/f.txt'" "该门没被记成 rc=8"
    chk "负控 F（人面）：逐门行看得出「超时（限时 2s）· 判不了」" "grep -q '超时（限时 2s）· 判不了' '${tmp}/f.txt'" ""
    chk "负控 F：总 rc=8（一只门判不了 ⇒ 整轮判不了 · 不是被吞成 1）" "[ ${rcF} -eq 8 ]" "rc=${rcF}"
    chk "负控 F（机面）：items[].rc 照写数字 8 + 总 rc=8" "grep -q '\"gate\":\"hang-gate.py\",\"rc\":8' '${tmp}/fj.txt' && [ ${rcFj} -eq 8 ]" "rc=${rcFj}"
    chk "负控 F（机面）：meta 的超时读数只在给旗标时才加（timeout=2 / perl-alarm / n_timeout=1）" "grep -q '\"timeout\":2,\"timeout_impl\":\"perl-alarm\",\"n_timeout\":1,' '${tmp}/fj.txt'" ""
  else
    chk "负控 F：本机无 perl ⇒ --timeout 不可用（跳过限时活体 · 照实登记，不伪装）" "true" ""
  fi

  # 成对反面 ①：**不给**旗标 ⇒ 照旧无时限（同一只慢门照跑完 rc=0 · 不是 8）
  fsl="${tmp}/fake-slow"
  mkdir -p "${fsl}/scripts/gates"
  printf '#!/usr/bin/env python3\n# --self-test（夹具门：慢门 4 s —— 验「不给旗标 = 无时限」）\nimport time\ntime.sleep(4)\n' > "${fsl}/scripts/gates/slow-gate.py"
  tS0="$(_now)"
  outS="$(ZERG_REPO_ROOT="${fsl}" ZERG_ALLSH_UNITTEST=1 bash "${BASH_SOURCE[0]}" --json 2>&1)"; rcS=$?
  tS1="$(_now)"; ssecs="$(_secs "${tS0}" "${tS1}")"
  printf '%s\n' "${outS}" > "${tmp}/s.txt"
  chk "负控 F′：不给 --timeout ⇒ 那只 4s 慢门照跑完 rc=0（**无时限** · 不是 8）" "grep -q '\"gate\":\"slow-gate.py\",\"rc\":0' '${tmp}/s.txt'" ""
  chk "负控 F′：不给旗标 ⇒ 总 rc=0 且 meta 里**没有**超时键（机面不新增键）" "[ ${rcS} -eq 0 ] && ! grep -q '\"n_timeout\"' '${tmp}/s.txt'" "rc=${rcS}"
  chk "负控 F′：墙钟 ≥ 3s（4s 真睡满 ⇒ 反证「没被硬截」）" "[ ${ssecs%.*} -ge 3 ]" "墙钟=${ssecs}s"

  # 成对反面 ②：无 perl ⇒ **只降级为无时限并照实登记**（照拄 real-gates.sh:346-352 · 不许伪装成已限时）
  tP0="$(_now)"
  outP="$(ZERG_REPO_ROOT="${fsl}" ZERG_ALLSH_UNITTEST=1 ZERG_ALLSH_NO_PERL=1 bash "${BASH_SOURCE[0]}" --timeout 2 --json 2>&1)"; rcP=$?
  tP1="$(_now)"; psecs="$(_secs "${tP0}" "${tP1}")"
  printf '%s\n' "${outP}" > "${tmp}/p.txt"
  chk "负控 G：无 perl ⇒ 照实登记 timeout=2 / timeout_impl=none / n_timeout=0" "grep -q '\"timeout\":2,\"timeout_impl\":\"none\",\"n_timeout\":0,' '${tmp}/p.txt'" ""
  chk "负控 G：无 perl ⇒ 那只 4s 门照跑完 rc=0（真的只是降级 · 没被硬截）" "[ ${rcP} -eq 0 ] && grep -q '\"gate\":\"slow-gate.py\",\"rc\":0' '${tmp}/p.txt'" "rc=${rcP}"
  chk "负控 G：**不许**出现「超时（限时」字样（没限时就不许说限时）" "! grep -q '超时（限时' '${tmp}/p.txt'" ""
  chk "负控 G：stderr 照实自陈「未生效」（人面也不伪装）" "grep -q '未生效' '${tmp}/p.txt'" ""

  echo "── all.sh 自检（成对负控 · 真退出码）──"
  if [ "${bad}" -eq 0 ]; then echo "自检结论: 全过"; else echo "自检结论: **不过**（${bad} 条）"; fi
  [ "${bad}" -eq 0 ] && exit 0 || exit 8
fi

# ══════════════════════════════════════════════════════════════════
# ① 四数 —— 口径**不另写**：现跑门⑪，从它那一行里抽
# ══════════════════════════════════════════════════════════════════
# ① 四数 —— 口径**不另写**：现跑门⑪，从它那一行里抽
#   ★ 2026-10-07（段2 退役批）：py 件 `scripts/gates/check-cli-contract.py` 已退场 ⇒ 四数改走
#     CLI（`zerg gate check check-cli-contract` · Go 半 · 键在 inproc 表）—— 与步表同口径。
# ══════════════════════════════════════════════════════════════════
if [ "${UNITTEST}" = "1" ]; then
  four_line="（自检夹具：四数段略 —— 负控只验 ②③ 与总 rc）"
else
  if has_to; then
    four_out="$(cd "${REPO_ROOT}" && to_wrap ./bin/zerg gate check check-cli-contract 2>&1)" || true
  else
    four_out="$(cd "${REPO_ROOT}" && ./bin/zerg gate check check-cli-contract 2>&1)" || true
  fi
  four_line="$(printf '%s\n' "${four_out}" | grep -m1 '命令树' || true)"
  if [ -z "${four_line}" ]; then
    echo "all.sh: 门⑪ 现跑没吐出四数那一行 ⇒ **判不了**（rc=8 · 不许当绿）" >&2
    printf '%s\n' "${four_out}" | tail -5 >&2
    exit 8
  fi
fi

# ══════════════════════════════════════════════════════════════════
# ② 逐门 rc 汇总（两个档）
# ══════════════════════════════════════════════════════════════════
declare -a NAMES=() RCS=() MARKS=()
n_noface=0
if [ "${#PASSTHRU[@]}" -gt 0 ]; then
  # 真跑档：委派唯一来源（步骤表在它那里 · 本脚本不复制 add_step 清单）
  if [ ! -f "${GATES}" ]; then
    echo "all.sh: 缺件 ${GATES} ⇒ **判不了**（rc=8）" >&2; exit 8
  fi
  # ★ GAP-20260927-126：步骤来源 —— 给了 `--step <名>` ⇒ **唯一步骤**（上面 STEPONE）；
  #   否则走 `--list`（已带收窄味）。不给任何收窄旗标时，本函数与今天逐字同（全表）。
  steps_src() {
    if [ -n "${STEPONE}" ]; then
      printf '%s\n' "${STEPONE}"
      return 0
    fi
    # ★ GAP-20261010-13：**机读面优先** —— `--list --plain`（每步 `scope<TAB>mode<TAB>名`）；
    #   ✗ 不再从 `--list` **人面**里 sed 抠步名（文案一字变即静默失效）。人面只作退化路
    #   （旧闸脚本不认 --plain ⇒ rc≠0）；机读面在场（rc=0）而形状坏（非空却无 TAB 三格）⇒ 响亮非 0。
    local _p _prc
    _p="$( cd "${REPO_ROOT}" && list_steps_plain 2>/dev/null )"; _prc=$?
    if [ "${_prc}" -eq 0 ]; then
      case "${_p}" in
        *$'\t'*) printf '%s\n' "${_p}" | awk -F'\t' 'NF >= 3 { print $3 }'; return 0 ;;
      esac
      echo "all.sh: 步骤表机读面（--list --plain）在场但形状坏（无 scope/mode/名 三格）⇒ 判不了（rc=2）" >&2
      return 2
    fi
    ( cd "${REPO_ROOT}" && list_steps 2>/dev/null | sed -n 's/^ *[a-z][a-z-]*[[:space:]]\{1,\}[a-z][a-z-]*[[:space:]]\{1,\}//p' )
  }
  STEPS_LIST="$(steps_src)"; STEPS_RC=$?
  if [ "${STEPS_RC}" -ne 0 ]; then
    echo "all.sh: 步骤名单取不到（机读面形状坏 / 真源取不到）⇒ 判不了（rc=8）" >&2
    exit 8
  fi
  # ★ bash 3.2（macOS 自带）**没有** mapfile ⇒ 用 while read 循环（同一件事）
  while IFS= read -r n; do
    [ -n "${n}" ] || continue
    if has_to; then
      # ★ 内层逐门超时**侧表**：把 --outdir 指到 TMPLOG（仓外 · 退出即清）⇒ 内层哪只门
      #   超时会落一行 <outdir>/results.timeouts.tsv（现读 precommit-gates.sh:438 · 不退：
      #   无超时 ⇒ 侧表不存在 ⇒ 本支条件恒假 ⇒ 与今天逐字同）。
      stepout="${TMPLOG}/step"
      ( cd "${REPO_ROOT}" && to_wrap bash "${GATES}" --timeout "${TO}" --outdir "${stepout}" --step "${n}" --only-step >/dev/null 2>&1 ); r=$?  # 缺口 GAP-20260927-161：去重（每步不再重跑整套合成自检）
      # ★ 被 SIGALRM 收掉（外层 shim 先到 ⇒ r>128）⇒ 这一只记 **8 = 判不了**（不是红、不是绿），并在逐门人面行点名
      # ★ 内层**自己**先到限时（内层退 2 = 本族「不给结论」· 见 exitcode-namespaces.json 的
      #   precommit-gates.sh 条 {0 全绿 · 1 有失败项 · 2 不给结论}）⇒ 外层也**只当判不了(8)** ——
      #   不许被下面计数段的 `*)` 吞成「红」✗（「判不了」≠「红」）。判别**只用内层自己的侧表**，
      #   不自创退码、不动既有 rc 档位（既有 BLOCKED 走同一支 => 无侧表 => 照旧按非 0 记，逐字不变）。
      if [ "${r}" -gt 128 ] || { [ "${r}" -eq 2 ] && [ -s "${stepout}/results.timeouts.tsv" ]; }; then
        r=8; tomark="  ← **超时（限时 ${TO}s）· 判不了**"
      else tomark=""; fi
    else
      ( cd "${REPO_ROOT}" && bash "${GATES}" --step "${n}" --only-step >/dev/null 2>&1 ); r=$?  # 缺口 GAP-20260927-161：去重（每步不再重跑整套合成自检）
      tomark=""
    fi
    NAMES+=("${n}"); RCS+=("${r}"); MARKS+=("${tomark}")
  # ★ 解析式**必须锚定**（`^ *[a-z][a-z-]*` = 首列至少一个真字母 · 再要求第二列与至少一个空白）。
  #   为什么：旧式 `sed -n 's/^ *[a-z]* *[a-z-]* *//p'` 里每个 `*` 都允许**零长匹配** ⇒ `^ *[a-z]* *[a-z-]* *`
  #   在**任何**行首都匹配得上（连表头「── 步骤清单…」、计数「共 N 步」也是）⇒ 替换恒成功 ⇒ `-n … p`
  #   把**每一行**都当步名吐出来 ⇒ 多出的两条被拿去 `--step`（各自 rc=2）⇒ **假红**（实测 118 vs 116 步）。
  #   锚定版只吃「两个小写 ASCII 列 + 名称」的步骤行：表头（以 `─` 起）与计数行（以 `共` 起）**天然不匹配**
  #   ⇒ 无论那两行落在 stdout 还是 stderr（两种形态都实测过）都只取到步骤行 ⇒ 与「共 N 步」逐字对齐。
  done <<< "${STEPS_LIST}"
  MODE="真跑档（委派 precommit-gates.sh ${PASSTHRU[*]}）"
else
  GATEDIR="${REPO_ROOT}/scripts/gates"
  if [ ! -d "${GATEDIR}" ]; then
    echo "all.sh: 缺件 ${GATEDIR} ⇒ **判不了**（rc=8 · 门面读不到，绝不当绿）" >&2
    exit 8
  fi
  # ── 增量口径（★ 本笔加速 · 默认档）：只跑本趟工作树里**变动过**的判据件 ─────────────
  #   变动集 = `git diff --name-only`（已跟踪改动）＋ `--cached`（已暂存）＋
  #            `git ls-files --others --exclude-standard`（未跟踪新增）
  #            ⇒ 只留 `scripts/gates/` **直属** `*.py|*.sh`（无子目录）。
  #   为何增量安全：`--self-test` 是**合成夹具 · 只依赖判据件自身** ⇒ 未变动的判据件其自检
  #     结果**不可能变**（本件只**少跑**未变动件，改动件的判定逐字不变）。
  #   缺 git / 非 git 仓 / 读不动 ⇒ **回退全量**（over-run 永远安全 · under-run 才漏判）——并**明写**理由。
  #   `--full-self`／自检夹具（ZERG_ALLSH_UNITTEST=1 · 非 git 树）⇒ 全量（既有负控 A–E 逐字不变）。
  INCR=1
  [ "${FULLSELF}" = "1" ] && INCR=0
  [ "${UNITTEST}" = "1" ] && INCR=0
  # ★ --only：收窄到一只判据件 ⇒ 与增量口径正交（那一只**强制真跑**，不看变动集）⇒ 关增量。
  [ -n "${ONLY}" ] && INCR=0
  CHANGED_LIST="${TMPLOG}/changed-gates.txt"; : > "${CHANGED_LIST}"
  if [ "${INCR}" = "1" ]; then
    if ! command -v git >/dev/null 2>&1; then
      INCR=0; INCR_NOTE="缺 git ⇒ 回退全量"
    elif ! git -C "${REPO_ROOT}" rev-parse --git-dir >/dev/null 2>&1; then
      INCR=0; INCR_NOTE="非 git 仓 ⇒ 回退全量"
    else
      { git -C "${REPO_ROOT}" -c core.quotepath=false diff --name-only                    2>/dev/null
        git -C "${REPO_ROOT}" -c core.quotepath=false diff --name-only --cached           2>/dev/null
        git -C "${REPO_ROOT}" -c core.quotepath=false ls-files --others --exclude-standard 2>/dev/null
      } | while IFS= read -r _p; do
            case "${_p}" in
              scripts/gates/*.py|scripts/gates/*.sh)
                _b="${_p#scripts/gates/}"
                case "${_b}" in */*) : ;; *) printf '%s\n' "${_b}" ;; esac ;;
            esac
          done | sort -u > "${CHANGED_LIST}" || true
    fi
  fi
  # 变动集里**已不在盘**的件（删除/改名）⇒ 无法自检；**仅登记不静默**（✗ 不许当没有）
  if [ "${INCR}" = "1" ]; then
    while IFS= read -r _o; do
      [ -n "${_o}" ] || continue
      [ -f "${GATEDIR}/${_o}" ] || INCR_OFFDISK="${INCR_OFFDISK} ${_o}"
    done < "${CHANGED_LIST}"
  fi
  shopt -s nullglob
  for f in "${GATEDIR}"/*.py "${GATEDIR}"/*.sh; do
    base="$(basename "${f}")"
    # ★ --only：只留点名那一只（缺口 GAP-20260926-80）—— 其它件**根本不进表**（不是 SKIP：调用方点名要一只）。
    if [ -n "${ONLY}" ] && [ "${base}" != "${ONLY}" ]; then
      continue
    fi
    # ★ 增量口径：未变动件**不进执行面**，但**逐门点名 rc=SKIP**（本趟未跑 · ✗ 不许静默）
    if [ "${INCR}" = "1" ] && ! grep -Fqx -- "${base}" "${CHANGED_LIST}"; then
      NAMES+=("${base}"); RCS+=("SKIP")
      MARKS+=('  ← **本趟未跑（未变动件 · 增量口径）**：`--self-test` 是合成夹具、只依赖自身 ⇒ 结果不可能变')
      continue
    fi
    # ★ `Q-176` 第六批：三种状态各自可见 —— **不许对「不含自检字面」的门静默 `continue`** ✗
    #   ① 有 `--self-test`（准拼法）⇒ 真跑，记 rc；
    #   ② 只有 `--selftest`（异拼）  ⇒ **也真跑**（用异拼旗标）+ 点名提醒统一拼法；
    #   ③ 两个都没有（没有自检面）    ⇒ **点名 NA**（单列、不进总 rc）—— 静默跳过 = 该类门根本不被点名 ✗。
    if grep -q -- '--self-test' "${f}"; then
      flag="--self-test"; mark=""
    elif grep -q -- '--selftest' "${f}"; then
      flag="--selftest"; mark='  ← 异拼 `--selftest`（**宜加别名统一为 `--self-test`**：all.sh 不代认异拼 ✗）'
    else
      n_noface=$((n_noface+1))
      NAMES+=("${base}"); RCS+=("NA")
      MARKS+=('  ← **没有自检面**（无 `--self-test`／`--selftest` 字面 ⇒ 点名 NA，不许静默跳过）')
      continue
    fi
    logf="${TMPLOG}/${base}.log"
    # ★ `GAP-20260927-65`：`.sh` 门件**按扩展名换解释器**（`bash`）—— 原来 `*.py` 通配把 `.sh` 门
    #   整批漏出收集面（连「跑没跑」都不点名）；扩展候选面后复用**同一套**三态逻辑（有自检⇒跑 /
    #   异拼⇒跑+提醒 / 无自检⇒点名 NA）。
    if [ "${base##*.}" = "sh" ]; then
      ( cd "${REPO_ROOT}" && bash "${f}" "${flag}" >"${logf}" 2>&1 ); r=$?
    elif has_to; then
      ( cd "${REPO_ROOT}" && to_wrap "${PY}" "${f}" "${flag}" >"${logf}" 2>&1 ); r=$?
      # ★ 被 SIGALRM 收掉 ⇒ 这一只记 **8 = 判不了**（日志留半截 · 下面 211 行的 NA 判据不吃它）
      if [ "${r}" -gt 128 ]; then r=8; mark="${mark}  ← **超时（限时 ${TO}s）· 判不了**"; fi
    else
      ( cd "${REPO_ROOT}" && "${PY}" "${f}" "${flag}" >"${logf}" 2>&1 ); r=$?
    fi
    # ★ 只**提到** `--self-test` 的门（不改它自己的 argparse）会以「unrecognized arguments」
    #   退 2 ⇒ 那不是「它红了」，是**它没有自检面** ⇒ 记 NA（单列、不进总 rc）。
    #   （把「没这个档」读成「门红」= 自己造红；把「门红」读成「没这个档」= 自己造绿。）
    if [ "${r}" -ne 0 ] && grep -q 'unrecognized arguments' "${logf}" 2>/dev/null; then
      NAMES+=("${base}"); RCS+=("NA")
      MARKS+=('  ← 只**提到** `--self-test` 却不认它 ⇒ 同样是无自检面（NA，点名）')
    else
      NAMES+=("${base}"); RCS+=("${r}"); MARKS+=("${mark}")
    fi
  done
  shopt -u nullglob
  if [ "${INCR}" = "1" ]; then
    MODE="逐门自检档（增量 · 合成夹具 · 不碰真目标）${INCR_NOTE:+ · ${INCR_NOTE}}"
  else
    MODE="逐门自检档（全量 · 合成夹具 · 不碰真目标）${INCR_NOTE:+ · ${INCR_NOTE}}"
  fi
  [ -n "${ONLY}" ] && MODE="${MODE} · --only ${ONLY}"
fi

if [ "${#NAMES[@]}" -eq 0 ]; then
  echo "all.sh: 一只门都没找到 ⇒ **判不了**（rc=8 · 空转不许当绿）" >&2
  exit 8
fi

n_ok=0; n_red=0; n_na=0; n_spell=0; n_to=0; n_skip=0
for i in "${!RCS[@]}"; do
  case "${RCS[$i]}" in
    0)  n_ok=$((n_ok+1)) ;;
    NA) n_na=$((n_na+1)) ;;
    SKIP) n_skip=$((n_skip+1)) ;;
    *)  n_red=$((n_red+1)) ;;
  esac
  case "${MARKS[$i]:-}" in *'异拼'*) n_spell=$((n_spell+1)) ;; esac
  # ★ 新增（**只**为 `--timeout`）：超时那只门**单列计数**。
  #   为什么按**标记**分流而不是按 rc 值分档：`8` 也可能是别的门自己带的**既有**读数 ⇒
  #   按 rc 分档会**改既有计数语义**（本单禁）✗；按「超时」标记分流 ⇒ 无超时时这一格恒 0
  #   ⇒ 上面 229-233 那三分支与今天逐字同。
  case "${MARKS[$i]:-}" in *'超时'*) n_to=$((n_to+1)) ;; esac
done

# ★ rc 口径（逐字依本件 8 行「8（缺件/读不到）> 1（有门红）> 0（全绿）」）：
#   一只门**超时** ⇒ 整轮 **8 = 判不了**（优先于「有门红」）—— 而不是被上面的 `*)` 吞成 1。
#   ★ 无超时（`--timeout` 不给 / 没门超时）时 n_to 恒 0 ⇒ 这一段的读数与今天**逐字节相同**。
#   ★ GAP-20260927-132 ②（2026-10-06）：**NA 也并进总 rc** —— 旧形态 NA（无自检面 / 只提到
#   `--self-test` 却不认它）**不进任何一档** ⇒ 「子门判别不了」被两级洗到零影响（留痕只在 stdout、
#   rc 面被吞）。现在 `n_na > 0` 与「有门红」同档 ⇒ **总 rc 非 0**（判不了 ≠ 绿 ✗）。
#   ★ 口径与既有「子门 rc=2」一致（那只走下面的 `*)` 记 red ⇒ 总 rc=1）⇒ **不新立退码**，
#     码集仍是 {0,1,8}（与件头「1 有门红 · 8 判不了」同表，只是 1 这一格多收了 NA）。
if [ "${n_to}" -gt 0 ]; then TOTAL=8
elif [ "${n_red}" -gt 0 ] || [ "${n_na}" -gt 0 ]; then TOTAL=1
else TOTAL=0; fi
# 结论行的超时读数（空串 ⇒ 那一行逐字不变）
to_note=""; [ "${n_to}" -gt 0 ] && to_note=" · **超时 ${n_to} 只（判不了 · 限时 ${TO}s）**"

# ══════════════════════════════════════════════════════════════════
# ②·b `--real`：真跑分位（**只有显式给 `--real` 才走这里** ⇒ 不给旗标时下面的变量全是空/0，
#      ②③ 的输出与总 rc **逐字节不变** —— 这就是 A4 式的成对证据面）
#   A6 同源：**本段一个字都不写名单/白名单/阈值** —— 委派 `real-gates.sh`（唯一口径处）现跑，
#            只把它的 `items[].rc_real` 读回来摆成本件第三列；「跑哪些 / 哪些不跑」全由它定。
#   A2：只要出现「自检绿（rc=0）而真跑非 0」的门 ⇒ 总 rc **必须**为 1（假绿计入总 rc）。
# ══════════════════════════════════════════════════════════════════
# ★ 治 GAP-20260926-99：真跑分位前先把**自检侧的结论 rc 固化**（下面 --real 段会把 TOTAL 改成
#   合并值 —— 一旦假绿 `TOTAL=1` 就再也读不回「自检侧本来是 0」⇒ meta 里两分位必须分列）。
TOTAL_SELFTEST="${TOTAL}"
declare -a RCREAL=()
RCREAL_TOTAL="0"; REAL_META_RAN=0; REAL_META_RED=0; REAL_META_FAKE=0
N_REAL_RAN=0; N_REAL_FAKE=0; N_REAL_SPLIT=0; REAL_SECS="0.00"
for i in "${!NAMES[@]}"; do RCREAL+=(""); done   # 默认空串 = 「没跑」（不在真跑面 / 本档不跑 / 无此件）
if [ "${REAL}" = "1" ]; then
  if [ ! -f "${REALGATES}" ]; then
    echo "all.sh: 缺件 ${REALGATES} ⇒ --real **判不了**（rc=8 · 不许当绿）" >&2
    exit 8
  fi
  REALJSON="${TMPLOG}/real-gates.json"; REALTSV="${TMPLOG}/real-gates.tsv"; REALMETA="${TMPLOG}/real-gates.meta"
  rs0="$(perl -MTime::HiRes=time -e 'printf "%.3f\n", time' 2>/dev/null || date +%s)"
  ( cd "${REPO_ROOT}" && bash "${REALGATES}" --fast --json ) >"${REALJSON}" 2>"${TMPLOG}/real-gates.err"
  rrc=$?
  rs1="$(perl -MTime::HiRes=time -e 'printf "%.3f\n", time' 2>/dev/null || date +%s)"
  REAL_SECS="$(awk -v a="${rs0}" -v b="${rs1}" 'BEGIN{printf "%.2f", (b-a)}')"
  # 委派件的三种退码都照实传：0/1 = 有结论；8 = 它自己判不了 ⇒ 本件也判不了（不许当绿）
  if [ "${rrc}" -eq 8 ]; then
    echo "all.sh: real-gates.sh 判不了（rc=8：一只都没跑 / 缺件）⇒ --real **判不了**（rc=8）" >&2
    tail -5 "${TMPLOG}/real-gates.err" >&2 || true
    exit 8
  fi
  # ★ 只**读**它的 JSON（不重算、不补名单）：逐门 rc_real + 它自己的四数
  if ! "${PY}" - "${REALJSON}" "${REALTSV}" "${REALMETA}" <<'PYEOF'
import json, sys
src, tsv, meta = sys.argv[1:4]
with open(src, encoding="utf-8") as fh:
    d = json.load(fh)
m = d.get("meta", {})
with open(tsv, "w", encoding="utf-8") as fh:
    for it in d.get("items", []):
        r = it.get("rc_real")
        fh.write("%s\t%s\n" % (it.get("name", ""), "" if r is None else r))
with open(meta, "w", encoding="utf-8") as fh:
    fh.write("%s %s %s %s\n" % (m.get("rc", -1), m.get("ran", 0), m.get("red", 0), m.get("fake_green", 0)))
PYEOF
  then
    echo "all.sh: real-gates.sh --json 读不动（JSON 不合法 / 空）⇒ --real **判不了**（rc=8）" >&2
    exit 8
  fi
  read -r RCREAL_TOTAL REAL_META_RAN REAL_META_RED REAL_META_FAKE < "${REALMETA}" || true
  case "${RCREAL_TOTAL}" in
    0|1) ;;
    *) echo "all.sh: real-gates.sh 没给出 0/1 结论（得 '${RCREAL_TOTAL}'）⇒ --real **判不了**（rc=8）" >&2; exit 8 ;;
  esac
  # ★ bash 3.2（macOS 自带）**没有**关联数组 ⇒ 用临时 TSV 按名查（逐门 90 次 awk，实测 <1 s）
  for i in "${!NAMES[@]}"; do
    v="$(awk -F'\t' -v n="${NAMES[$i]}" '$1==n{print $2; exit}' "${REALTSV}")"
    RCREAL[$i]="${v}"
    if [ -n "${v}" ]; then
      N_REAL_RAN=$((N_REAL_RAN+1))
      # A2 逐门判据：自检 rc=0 ∧ 真跑 rc≠0 ⇒ **假绿**（本门）
      if [ "${RCS[$i]}" = "0" ] && [ "${v}" != "0" ]; then N_REAL_FAKE=$((N_REAL_FAKE+1)); fi
    fi
    # 「本件点名了、委派件却没这只的门」= 两件面不同步 ⇒ 只摆上台面（计数），不静默
    [ -z "${v}" ] && N_REAL_SPLIT=$((N_REAL_SPLIT+1))
  done
  # ★ A2 主判据：自检全绿而真跑非 0 ⇒ 总 rc 必须为 1（不另报一套绿 ✗）
  if [ "${TOTAL}" -eq 0 ] && [ "${RCREAL_TOTAL}" != "0" ]; then TOTAL=1; fi
  # ★ 同一判据的**逐门**兜底（不靠委派件的汇总）：本件自己点名的门里只要有一只假绿 ⇒ 也必须为 1
  if [ "${TOTAL}" -eq 0 ] && [ "${N_REAL_FAKE}" -gt 0 ]; then TOTAL=1; fi
fi

# ══════════════════════════════════════════════════════════════════
# ③ 输出
# ══════════════════════════════════════════════════════════════════
if [ "${JSON}" = "1" ]; then
  items=""
  for i in "${!NAMES[@]}"; do
    [ -n "${items}" ] && items="${items},"
    if [ "${RCS[$i]}" = "NA" ]; then rv="null"
    elif [ "${RCS[$i]}" = "SKIP" ]; then rv="\"skip\""   # 增量口径：未变动件（本趟未跑 · 显式登记，✗ 不当绿）
    else rv="${RCS[$i]}"; fi
    items="${items}{\"gate\":\"${NAMES[$i]}\",\"rc\":${rv}"
    # ★ A2 分位：**只在 `--real` 时**多这一列（列名 `rc_real`；没跑 = null）⇒ 不给旗标时逐字节不变
    if [ "${REAL}" = "1" ]; then
      if [ -n "${RCREAL[$i]}" ]; then items="${items},\"rc_real\":${RCREAL[$i]}"
      else items="${items},\"rc_real\":null"; fi
    fi
    items="${items}}"
  done
  printf '{"schema":"zerg/gate-all/v1","kind":"GateAll","four":{"line":"%s"},"items":[%s],' \
    "$(printf '%s' "${four_line}" | tr -d '"')" "${items}"
  # ★ A2/A6 同源四数：`rc_real_total` = 委派件自己的结论（**同一口径**，本件不重算）；
  #   `real_red`/`real_fake_green` = 它 `--json` meta 里的 red/fake_green（照抄，不另算一份）
  meta_real=""
  if [ "${REAL}" = "1" ]; then
    # ★ GAP-20260926-99：`rc_selftest`（逐门自检侧）+ `rc_real_total`（真跑侧）**分列** —— 结构上表达假绿：
    #   自检绿(0) ∧ 真跑非 0 ⇒ 两分位不等，一眼可读（旧形态只有被合并过的 `rc`，假绿后读不回自检侧 0）。
    meta_real=",\"rc_selftest\":${TOTAL_SELFTEST},\"rc_real_total\":${RCREAL_TOTAL},\"real_ran\":${REAL_META_RAN},\"real_red\":${REAL_META_RED},\"real_fake_green\":${REAL_META_FAKE},\"fake_green_here\":${N_REAL_FAKE},\"real_secs\":${REAL_SECS}"
  fi
  # ★ `--timeout` 读数：**只在给了旗标时**才加两键（不给 ⇒ 这一行逐字节不变 · 判据 P2）
  #   `timeout_impl` = 照实登记（`perl-alarm` = 真在位；`none` = 本机无 perl ⇒ 未限时 · 不伪装）
  meta_to=""
  if [ -n "${TO}" ]; then
    meta_to=",\"timeout\":${TO},\"timeout_impl\":\"${TO_IMPL}\",\"n_timeout\":${n_to}"
  fi
  meta_incr=""; [ "${INCR}" = "1" ] && meta_incr=",\"incremental\":1,\"n_skipped_unchanged\":${n_skip}"
  printf '"meta":{"mode":"%s","total":%d,"ok":%d,"red":%d,"no_self_test_face":%d,"no_face_named":%d,"spell_mismatch":%d%s%s%s,"rc":%d}}\n' \
    "${MODE}" "${#NAMES[@]}" "${n_ok}" "${n_red}" "${n_na}" "${n_noface}" "${n_spell}" "${meta_to}" "${meta_real}" "${meta_incr}" "${TOTAL}"
  exit "${TOTAL}"
fi

echo "── 门面统一入口 · all.sh（${MODE}）──"
echo "   仓根：${REPO_ROOT}"
echo
echo "== ① 四数（现跑门⑪ · 同一口径 · 不另写一份）=="
echo "   ${four_line}"
echo
if [ "${INCR}" = "1" ]; then
  n_changed=$(( ${#NAMES[@]} - n_skip ))
  echo "== ② 逐门 rc 汇总（增量档 · 共 ${#NAMES[@]} 只 · **变动 ${n_changed} 只真跑** / 未变动 ${n_skip} 只本趟未跑 · 逐门点名）=="
  if [ "${n_changed}" -eq 0 ]; then
    echo "   ★ **本趟未跑（无改动件）**：${#NAMES[@]} 只判据件均未变动 ⇒ 0 只被执行（增量口径 · ✗ 非静默）"
  fi
  [ -n "${INCR_OFFDISK}" ] && echo "   ★ 变动集里有**已不在盘**的判据件（删除/改名 ⇒ 无法自检 · 仅登记不静默）：${INCR_OFFDISK}"
else
  echo "== ② 逐门 rc 汇总（全量档 · ${#NAMES[@]} 只 · 逐门点名 · 三种状态各自可见）=="
fi
for i in "${!NAMES[@]}"; do
  if [ "${REAL}" = "1" ]; then
    if [ -n "${RCREAL[$i]}" ]; then rr="${RCREAL[$i]}"; else rr="—"; fi
    rk=""
    if [ "${RCS[$i]}" = "0" ] && [ -n "${RCREAL[$i]}" ] && [ "${RCREAL[$i]}" != "0" ]; then
      rk="  ← **假绿**（自检绿 · 真跑非 0 ⇒ 计入总 rc）"
    fi
    printf '   rc=%-3s rc_real=%-3s %s%s%s\n' "${RCS[$i]}" "${rr}" "${NAMES[$i]}" "${MARKS[$i]:-}" "${rk}"
  else
    printf '   rc=%-3s %s%s\n' "${RCS[$i]}" "${NAMES[$i]}" "${MARKS[$i]:-}"
  fi
done
[ "${n_red}" -gt 0 ] && echo "   ⇒ 红的 ${n_red} 只（上面逐门可点名）"
# ★ 新增（只在有超时时才打 ⇒ 默认档人面输出逐字节不变）：超时单列（**判不了** · 与「红」分开摆）
[ "${n_to}" -gt 0 ] && echo "   ⇒ **超时（限时 ${TO}s）· 判不了** ${n_to} 只（上面逐门可点名 · 总 rc=8）"
[ "${REAL}" = "1" ] && [ "${N_REAL_FAKE}" -gt 0 ] && echo "   ⇒ 假绿 ${N_REAL_FAKE} 只（自检绿 ∧ 真跑非 0 · 上面逐门可点名）"
echo
if [ "${REAL}" = "1" ]; then
  echo "== ②·b 真跑分位（--real · 口径唯一来源 = real-gates.sh --fast --json · 耗时 ${REAL_SECS}s）=="
  echo "   真跑 ${REAL_META_RAN} 只 · **真跑非 0 ${REAL_META_RED} 只** · 假绿(自检绿∧真跑非0) ${REAL_META_FAKE} 只（本件视角 ${N_REAL_FAKE} 只）· 没跑 ${N_REAL_SPLIT} 只（不在真跑面 / 本档不跑）"
  echo "   （A2：假绿**计入总 rc** ⇒ 自检全绿而真跑非 0 时总 rc 必为 1，不另报一套绿 ✗；A6：名单/白名单/阈值只在 real-gates.sh 一处为真）"
  echo
fi
echo "== ③ 结论 =="
skip_note=""; [ "${n_skip}" -gt 0 ] && skip_note=" · **本趟未跑(SKIP) ${n_skip} 只（增量口径 · 未变动件）**"
echo "   共 ${#NAMES[@]} 只 · rc=0 ${n_ok} 只 · 非 0 ${n_red} 只 · 无自检面(NA) ${n_na} 只（其中「根本没有」${n_noface} 只）· 异拼 ${n_spell} 只${skip_note}${to_note} ⇒ **总 rc=${TOTAL}**"
# ★ 超时优先说清（n_to 恒 0 时这一支不进 ⇒ 既有三支逐字不变）
if [ "${n_to}" -gt 0 ]; then
  echo "   （总 rc=8 **判不了**：有门**超时**（限时 ${TO}s · 见上逐门「超时（限时 ${TO}s）· 判不了」）⇒ 不许当绿 ✗；处置 = 调大 --timeout 或**真修**那只慢门，不许把它读成红/绿 ✗）"
elif [ "${n_red}" -ne 0 ]; then
  echo "   （总 rc 非 0：红的门见上；处置 = **真修**那只门/那只件，**不许**把本脚本改成只报绿 ✗）"
elif [ "${n_na}" -ne 0 ]; then
  # ★ GAP-20260927-132 ②：NA 单列一支（不与「红」混说）—— 它也是「判不了」，不许被读成绿。
  echo "   （总 rc 非 0 **来自没有自检面(NA) 的门**：${n_na} 只 —— 逐只点名在上；「判不了」≠ 绿 ✗ ⇒ 处置 = 给那只门补自检面（认 \`--self-test\`）或按登记口径收窄，✗ 不许把它读成绿/红）"
elif [ "${TOTAL}" -ne 0 ]; then
  echo "   （总 rc 非 0 **来自真跑分位**：自检全绿而真跑非 0（假绿）⇒ 见 ②·b；处置 = **真修**那只门的**真目标**，不许把它读成绿 ✗）"
else
  echo "   （全绿：四数见 ①，逐门 rc 见 ②；NA 数必为 0 —— NA 已并入总 rc ⇒ 有 NA 就到不了这一支）"
  [ "${REAL}" = "1" ] && echo "   （--real 已含真跑分位：真跑非 0 为 0 —— 见 ②·b；没跑的那些**不算绿** ✗）"
fi
exit "${TOTAL}"
