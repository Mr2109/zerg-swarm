#!/usr/bin/env bash
# publish/mirror-public.sh — **逐提交镜像**发布器（B1，《设计-源码式发布与升级》§四.1）
#
# 与 scripts/build/publish-public.sh（压平快照，Q5 待废弃）的区别：公开仓是一笔对一笔的**真实历史**
# （保留原 message / 作者 / 提交者 / 日期 + trailer `GitOrigin-RevId`），不是每次压成一个提交。
#
# 做的事（对私有仓**只读**，产出只落在 --out；细节见 publish/mirror-public-lib.py 头注释）：
#   ① 解析区间（默认 auto：.mirror-state 记录的 last-mirrored..HEAD；首次＝全历史 HEAD）
#   ② 差分驱动镜像：逐笔只处理改动路径 → 过滤（白名单/EXCLUDES/映射）→ 套替换规则
#      → **逐 blob 敏感扫描（硬门禁）** → git hash-object/update-index → write-tree/commit-tree
#   ③ 逐笔再过一遍**私有面黑名单**（publish/private-paths.txt）；末树同样过一遍
#   ④ 全部成功后才 update-ref 一次；再用 scripts/gates/check-public-tree-private.py 验物化后的产出树
#   ⑤ --push 走**非 force** 推送；⑤b --replace-history 走**换史**推送（Mr2109 2026-10-10 授权 ·
#      三重确认：--replace-history ＋ ZERG_MIRROR_ALLOW_REPLACE_HISTORY=1 ＋ --expect-old=<拍板时现读的远端 tip>；
#      实际推送用 --force-with-lease 把旧 tip 钉进 lease ⇒ 远端期间一动就拒执）
#
# 用法：
#   publish/mirror-public.sh                       # 首次全历史 → /tmp/zerg-mirror-<ts>（dry-run）
#   publish/mirror-public.sh --range A..B           # 只镜像区间（A..B 同 git rev-list 语义）
#   publish/mirror-public.sh --out ~/zerg-mirror    # 指定产出目录（可复用 ⇒ 增量）
#   publish/mirror-public.sh --repo /tmp/toy --out /tmp/o --range HEAD   # 对别的仓演练
#   publish/mirror-public.sh --allow /tmp/mirror-allow.txt  # 命中豁免清单（默认不加载；见报告 allowed_hits）
#   publish/mirror-public.sh --list-only [--verbose]  # **只读预演**：只列「会发 N 件 / 跳过 M 件（分类）/ 空指 K 条」
#                                                     #   ⇒ 不建产出仓、不写盘、不联网、不推送（`--check` 同义）
#   publish/mirror-public.sh --push --remote https://github.com/Mr2109/zerg-swarm.git
#
# 硬约束（脚本自己会检查并打印）：
#   · 绝不修改私有仓（跑前跑后比 HEAD 与 `git status --porcelain`；不一致即报错退出）
#   · 单笔命中私密串/私有路径 ⇒ **整批中止**，产出目录零提交（本次新建的目录直接整体删除）
#   · 绝不 force-push；`--push` 需显式 + 环境变量 ZERG_MIRROR_ALLOW_PUSH=1 双重确认
#   · `--list-only` 是**只读预演**：不建目录 / 不写文件 / 不联网 / 无推送路径（与 `--dry-run` 不同：
#     后者只是 `PUSH=0`，实体流程照样写产出仓）

set -euo pipefail

# 原文参数快照（下面的解析循环用 `shift` 会吃掉 `$@`；拿锁后**原地 exec 本脚本**要用它重放原参）。
ORIG_ARGS=("$@")

# ── 同机发布互斥闸（拍-11 · 2026-10-11 人拍「唯一固定路径」）───────────────────────────────
# 口径（四批第一批定案）：`flock` 是 **advisory 且作用域限本机** ⇒ 挡不住 x3/mini2/ms01 跨机；
#   **跨机唯一同步点＝远端 ref 的 lease/CAS**（见下面 5/5 段 `--force-with-lease=<ref>:<expect>` 显式 expect）。
#   本闸只做**同机补网**：同一台机上不许两趟发布同时在飞（否则两趟争同一 `--out`、被同一远端 lease 互相打断）。
# 形态**照仓内既有先例**（`scripts/gates/precommit-gates.sh` 的 `gate_instance_acquire` ·
#   `scripts/gates/shard-go-test.sh` 的 `shard_instance_acquire`）：
#   · 锁真源 = **内核 flock（LOCK_EX|LOCK_NB）**，不是「锁文件在不在」这种脆判据；
#   · macOS **无 `flock(1)`**（现读 `which flock` rc=1）⇒ 走 `perl -e` 拿锁后**原地 exec 本脚本**；
#   · **`-n`（LOCK_NB）语义＝明确拒绝**（拿不到锁 ⇒ rc=2 不给结论），✗ 不排队/✗ 不挂死
#     —— 与先例逐字同：发布是**不可重入的一次性动作**，「谁推了」必须可判，排队会把它搅浑；
#   · 锁文件 = **唯一固定路径**（✗ 不用 per-run 时间戳），默认落**仓外**状态目录；
#   · **只读预演**（`--list-only` / `--check`：不写盘/不联网/不推送）**不入闸**（与先例「干跑/只读档不入闸」同规）。
# ★ 一处**实测纠正**先例形态：Perl 的 `$^F` 默认 = 2 ⇒ **fd>2 在 exec 时被关掉**，锁会随 exec 丢失
#   （实测探针：不抬 `$^F` ⇒「第二个进程照样拿到锁」）。故**必须** `$^F = 255;` 让持锁 fd 跨 exec 存活
#   —— 加上它之后同一探针复测「第二个进程被 BLOCKED」。这正是「照抄先例前先实测」的一例。
# 重入/防环 / **内层继承外层锁**（2026-10-11 · DEV-2461 × 验收互相打断 ⇒ `--push` 恒红）：perl 拿锁后以
#   `ZERG_MIRROR_LOCK_HELD=$$` 原地 exec 本脚本。判「本进程是否由持锁者**内层**调用」**不盲信该 env 的字符串**：
#   须 `标记 pid == 锁文件 pid:` **且**该持锁者落在**本趟自家祖链**（见 `publish_lock_reentrant`）—— `exec` 换
#   镜像不换 pid ⇒ 本趟 re-exec 与持锁者同 pid、源生算自家；外层 `--push` → 验收 → 内层本脚本 的 pid 关系也落在
#   自家祖链 ⇒ **继承外层锁**、不重复取锁。真并发（另趟不带本标记 / 持锁者不在自家祖链）照样拒 rc=2。
#   形态照先例 `gate_instance_acquire` / `shard_instance_acquire` 的 `*_pid_in_own_tree`（逐字同构）。
# 逃生口：`ZERG_MIRROR_NO_LOCK` 置位**必须**同带 `ZERG_MIRROR_NO_LOCK_REASON`（✗ 不许静默关闸）。
publish_instance_lock_path() {
  printf '%s/publish.lock' "${ZERG_PUBLISH_LOCK_DIR:-${ZERG_STATE_DIR:-${HOME}/.zerg/state}}"
}

# publish_pid_in_own_tree <pid> —— 该 pid 是否落在**本趟自家祖链**上
#   （含 `$$` 自身：`exec` 换镜像不换 pid ⇒ 本趟 re-exec 档与持锁者**同 pid**，必须算「自家」）。
#   判据 = 从 `$$` 起沿 `ps -o ppid=` 上溯逐级比对；取不到 / 非数字 / 到头 ⇒ 不算自家（fail-closed：
#   判不了就不放行，按新拿锁走）。逐字同构于先例 `scripts/gates/precommit-gates.sh:gate_pid_in_own_tree`
#   与 `scripts/gates/shard-go-test.sh:shard_pid_in_own_tree`。
publish_pid_in_own_tree() {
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

# publish_lock_reentrant —— 本进程是否由**持锁祖先内层**调用（＝真重入 / **内层继承外层锁**）。
#   2026-10-11（DEV-2461 × 验收套件互相打断 ⇒ `--push` 恒红）：外层 `--push` 持锁后于 5/5 调
#   `publish/mirror-acceptance.sh`，验收**内层**再调本脚本 ⇒ 内层 pid ≠ 持锁者 pid ⇒ 旧判据
#   `ZERG_MIRROR_LOCK_HELD == $$` 落空 ⇒ 内层重新取锁被拒（rc=2）⇒ 验收 A 全红 ⇒ 套件 `|| exit 1`
#   ⇒ 推送段永达不到。正解 = 内层**继承外层锁**：持锁者是本进程的**活祖先**才放行（外层在自家祖链上）。
#   防伪（✗ 别只认一个字符串 env）：① 标记须是**数字 pid**；② 该 pid 须 == **锁文件 `pid:` 行**
#   （把标记绑到本进程**自算**的那把锁 —— 标记里的路径一律不信，锁路径由 `publish_instance_lock_path` 定）；
#   ③ 该 pid 须落在**本趟自家祖链**（进程可验证）。三者缺一 ⇒ **不盲信**，落下面正常取锁路。
#   互斥语义不动：真并发（另一趟不带本标记 / 标记 pid 不在自家祖链）照样拒绝 ⇒ rc=2。
publish_lock_reentrant() {
  local want="${ZERG_MIRROR_LOCK_HELD:-}" holder
  case "${want}" in ''|*[!0-9]*) return 1 ;; esac                  # ① 标记须是数字 pid
  holder="$(awk '/^pid:/{print $2; exit}' "$(publish_instance_lock_path)" 2>/dev/null || true)"
  [ "${want}" = "${holder}" ] || return 1                          # ② 标记 pid == 锁文件 pid（绑同一把锁）
  publish_pid_in_own_tree "${holder}" || return 1                  # ③ 持锁者在趟自家祖链（进程可验证）
  return 0
}

publish_instance_acquire() {   # 拿锁后**原地 exec 本脚本**（锁随同一 fd 交给子进程）
  if [ "${LIST_ONLY:-0}" = "1" ]; then return 0; fi               # 只读预演 ⇒ 不入闸
  if publish_lock_reentrant; then return 0; fi                    # 真重入 / **内层继承外层锁** ⇒ 不重复拿锁
  if [ -n "${ZERG_MIRROR_NO_LOCK:-}" ]; then                     # 逃生口：关闸必留理由
    if [ -z "${ZERG_MIRROR_NO_LOCK_REASON:-}" ]; then
      printf '✗ 同机发布互斥闸：`ZERG_MIRROR_NO_LOCK` 置位但缺 `ZERG_MIRROR_NO_LOCK_REASON` ⇒ **不给结论(rc=2)**\n' >&2
      return 2
    fi
    printf '⚠ 同机发布互斥闸**显式关闸**（ZERG_MIRROR_NO_LOCK=1）· 理由=%s\n' "${ZERG_MIRROR_NO_LOCK_REASON}" >&2
    return 0
  fi
  local lk; lk="$(publish_instance_lock_path)"
  if ! mkdir -p "$(dirname "${lk}")" 2>/dev/null; then
    printf '⚠ 同机发布互斥闸：建不了锁目录（%s）⇒ 放行（fail-open · 退码不变）\n' "$(dirname "${lk}")" >&2
    return 0
  fi
  ZERG_MIRROR_LOCK_HELD="$$" exec perl -e '
    use Fcntl qw(:flock O_RDWR O_CREAT LOCK_EX LOCK_NB);
    $^F = 255;   # ★ 让持锁 fd 跨 exec 存活（默认 $^F=2 ⇒ fd>2 被 CLOEXEC，锁会丢）
    my $lk = shift @ARGV;
    my $fh;
    sysopen($fh, $lk, O_RDWR|O_CREAT) or do {
      print STDERR "⚠ 同机发布互斥闸：开不了锁文件（${lk}）：$! ⇒ 放行（fail-open）\n"; exec @ARGV };
    flock($fh, LOCK_EX|LOCK_NB) or do {
      print STDERR "✗ 同一台机上已有在飞的发布（同机互斥闸 · 拍-11）⇒ 拒绝并发 · 不给结论 · rc=2\n";
      if (open(my $r, "<", $lk)) { print STDERR "  持锁者: $_" for (<$r>); }
      print STDERR "  本发一步都没跑（不排队、不叠加 · 不争同一 --out）\n";
      exit 2 };
    seek($fh,0,0); truncate($fh,0);
    print $fh "pid: $$\nstart: ", scalar(gmtime), "\ncmd: publish/mirror-public.sh @ARGV\n";
    $fh->flush;
    exec @ARGV;
  ' "${lk}" bash "${BASH_SOURCE[0]}" ${ORIG_ARGS[@]+"${ORIG_ARGS[@]}"}
}

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LIB="${REPO_ROOT}/publish/mirror-public-lib.py"
TS="$(date +%Y%m%d-%H%M%S)"

REPO="${REPO_ROOT}"
OUT=""
RANGE="auto"
PUSH=0
REPLACE_HISTORY=0        # ★ 换史（Mr2109 2026-10-10 授权）：默认关闭 —— 只开这一条，不动 --push 语义
EXPECT_OLD=""            # ★ 换史第三重：钉住"拍板那一刻"的远端 main tip（40 位；不符 ⇒ 拒执）
REMOTE="${ZERG_PUBLIC_REMOTE:-}"
REPORT=""
ALLOW=""
LIST_ONLY=0

while [ $# -gt 0 ]; do
  case "$1" in
    --repo)   REPO="$2"; shift 2 ;;
    --out)    OUT="$2"; shift 2 ;;
    --range)  RANGE="$2"; shift 2 ;;
    --report) REPORT="$2"; shift 2 ;;
    --allow)  ALLOW="$2"; shift 2 ;;
    --remote) REMOTE="$2"; shift 2 ;;
    --dry-run) PUSH=0; shift ;;              # 默认就是 dry-run（显式写出只为可读性）
    --list-only|--check) LIST_ONLY=1; shift ;;  # **只读预演**：只列清单，不建产出仓、不写盘、不联网
    --verbose) VERBOSE=1; shift ;;              # 只读预演下逐件列名（默认计数 + 前 20 件样例）
    --push)   PUSH=1; shift ;;
    --replace-history) REPLACE_HISTORY=1; shift ;;   # ★ 换史意图（另需环境双保险 + --expect-old）
    --expect-old) EXPECT_OLD="$2"; shift 2 ;;        # ★ 拍板时现读的远端 tip（40 位 hex）
    -h|--help) sed -n '2,30p' "$0"; exit 0 ;;
    *) echo "未知参数: $1" >&2; exit 2 ;;
  esac
done
VERBOSE="${VERBOSE:-0}"

OUT="${OUT:-/tmp/zerg-mirror-${TS}}"
REPORT="${REPORT:-${OUT%/}.report-${TS}.json}"      # 报告落在产出目录**之外**（不污染镜像树）

# ── 同机互斥闸（拍-11）：拿内核 flock（唯一固定路径）后原地续跑；覆盖「读远端 → 推 → 复核」全程 ──
publish_instance_acquire

say() { printf '\n\033[1m== %s\033[0m\n' "$*"; }

# ── 发布审计台账（任务单 ㈡ 直-3 首版 · 拍-9/10/12/14）：一次真推送 append 一行 ─────────────────
# 件：仓内 `scripts/gates/publish-audit.jsonl`（同族 `baseline|wallclock-audit.jsonl`·连字符命名；本件现读**未纳管**、首行由首次真推送生成）。
# 写者/时机：就在本发布器里 —— **推送成功 ＋ 推后 ls-remote 读回复核通过之后**写 `event:"publish"` 一行；
#   推被拒／读回失配／读回失败 ⇒ 写 `event:"publish_rejected"` 一行（由下面的 EXIT 罩兜底）。
# ★★ 写不进不算失败（不可逆动作 · 照 `commit_audit` 先例 `appendAuditCompensation`）：推送已发生、不可逆
#   ⇒ 审计写失败**不改判决/退码**，只**出声 ＋ 补偿行**落 `audit_fallback.jsonl`（✗ 不折 rc=0 假绿 · ✗ 不反判成功为失败）。
# 落点/口径可用环境变量改写（供仓外沙箱演练；默认真落点见下）：
PUBLISH_AUDIT="${ZERG_PUBLISH_AUDIT:-${REPO_ROOT}/scripts/gates/publish-audit.jsonl}"
PUBLISH_AUDIT_FALLBACK="${ZERG_PUBLISH_AUDIT_FALLBACK:-${REPO_ROOT}/scripts/gates/audit_fallback.jsonl}"
PUBLISH_AUDIT_BY="${ZERG_PUBLISH_AUDIT_BY:-Hermes (AI)}"
PUBLISH_AUDIT_DONE=0

# ── 审计落点覆盖闸（同族先例 `ZERG_GATE_NO_LOCK` / `scripts/gates/precommit-gates.sh:gate_nolock_audit`）──
# 为什么：`PUBLISH_AUDIT` / `PUBLISH_AUDIT_FALLBACK` 上面可被环境变量改指（供仓外沙箱演练）；**真推送**时
#   若被改指、又无任何拦截/留痕 ⇒ 该次 `publish` 行落别处、**真台账静默漏记**（下面 EXIT 罩的补偿行只在
#   「主落点**写不进**」时触发 ⇒ 改指到**可写**路径根本不触发）。⇒ 硬线：落点 ≠ 默认真落点 ⇒ **必带
#   `ZERG_PUBLISH_AUDIT_REASON`**；缺理由 ⇒ **推送前拒执(rc=2)**；带理由 ⇒ 放行（沙箱演练仍可用），且往
#   **真落点** append 一行 `event:"audit_redirected"`（记 from→to ＋ reason）。照先例：**只关闸不留痕 ⇒ 拒执**。
PUBLISH_AUDIT_TRUE_MAIN="${REPO_ROOT}/scripts/gates/publish-audit.jsonl"
PUBLISH_AUDIT_TRUE_FALLBACK="${REPO_ROOT}/scripts/gates/audit_fallback.jsonl"

publish_audit_redirect_guard() {
  if [ "${LIST_ONLY:-0}" = "1" ]; then return 0; fi   # 只读预演不入闸（照先例：干跑/只读档不入闸）
  if [ "${PUBLISH_AUDIT}" = "${PUBLISH_AUDIT_TRUE_MAIN}" ] \
     && [ "${PUBLISH_AUDIT_FALLBACK}" = "${PUBLISH_AUDIT_TRUE_FALLBACK}" ]; then
    return 0                                          # 落点 = 默认真落点 ⇒ 逐字不变（无输出 · 无写）
  fi
  local reason="${ZERG_PUBLISH_AUDIT_REASON:-}" s ts
  s="$(date +%Y-%m-%dT%H:%M:%S%z)"; ts="${s:0:22}:${s:22}"
  if [ -n "${reason}" ]; then
    printf '{"ts":"%s","event":"audit_redirected","actor":"%s","by":"%s","from":"%s","to":"%s","fallback_to":"%s","reason":"%s"}\n' \
      "${ts}" "$(hostname)" "${PUBLISH_AUDIT_BY}" "${PUBLISH_AUDIT_TRUE_MAIN}" "${PUBLISH_AUDIT}" \
      "${PUBLISH_AUDIT_FALLBACK}" "${reason}" >> "${PUBLISH_AUDIT_TRUE_MAIN}" 2>/dev/null \
      || printf '⚠ 审计落点覆盖闸：`audit_redirected` 留痕写不进真落点（%s）\n' "${PUBLISH_AUDIT_TRUE_MAIN}" >&2
    printf '⚠ 发布审计落点**已被显式改指**（%s ⇒ %s）· 已留痕到真落点 %s · 理由=%s\n' \
      "${PUBLISH_AUDIT_TRUE_MAIN}" "${PUBLISH_AUDIT}" "${PUBLISH_AUDIT_TRUE_MAIN}" "${reason}" >&2
    return 0
  fi
  printf '✗ 发布审计落点覆盖闸：审计落点被改指（%s ⇒ %s）但缺 `ZERG_PUBLISH_AUDIT_REASON` ⇒ **推送前拒执(rc=2)**\n' \
    "${PUBLISH_AUDIT_TRUE_MAIN}" "${PUBLISH_AUDIT}" >&2
  printf '   （硬线：真台账不许静默漏记 —— 补上理由，或别改落点）\n' >&2
  return 2
}
publish_audit_redirect_guard || exit $?

publish_audit_line() {   # 打印一行 JSON（键序固定 · 照 `edit_audit.jsonl` 实样）· $1=event $2=rc $3=reason $4=remote_readback
  local ts s
  s="$(date +%Y-%m-%dT%H:%M:%S%z)"; ts="${s:0:22}:${s:22}"   # RFC3339 +08:00（同 baseline-audit 的 ts）
  printf '{"ts":"%s","event":"%s","actor":"%s","by":"%s","repo":"%s","ref":"main","old_tip":"%s","new_tip":"%s","new_tree":"%s","result":%s,"remote_readback":"%s","reason":"%s","mirror_out":"%s","prev":""}' \
    "$ts" "$1" "$(hostname)" "$PUBLISH_AUDIT_BY" "$REPO" "${EXPECT_OLD:-}" "${MIRROR_TIP:-}" "${MIRROR_TREE:-}" "$2" "$4" "$3" "${OUT:-}"
}

publish_audit_append() {   # $1=行；成功=0；写不进 ⇒ 出声 ＋ 补偿行（✗ 永不改调用方退码）
  local line="$1"
  if printf '%s\n' "$line" >> "$PUBLISH_AUDIT" 2>/dev/null; then return 0; fi
  printf '⚠ 发布审计台账写不进（%s）—— 推送已发生、不可逆 ⇒ 不退码（写不进不算失败）；补偿行落 %s\n' \
    "$PUBLISH_AUDIT" "$PUBLISH_AUDIT_FALLBACK" >&2
  local c s
  s="$(date +%Y-%m-%dT%H:%M:%S%z)"
  c="{\"ts\":\"${s:0:22}:${s:22}\",\"event\":\"audit_compensated\",\"reason\":\"audit_unwritable\",\"actor\":\"$(hostname)\",\"by\":\"${PUBLISH_AUDIT_BY}\",\"audit_path\":\"${PUBLISH_AUDIT}\",\"note\":\"primary ledger unwritable\"}"
  printf '%s\n' "$c" >> "$PUBLISH_AUDIT_FALLBACK" 2>/dev/null \
    || printf '⚠ 补偿行也写不进（%s）—— 本行即读数\n' "$PUBLISH_AUDIT_FALLBACK" >&2
  return 0
}

publish_audit_on_exit() {   # EXIT 罩：走到推送段（PUSH=1 且已算出 MIRROR_TIP）却没写成功行 ⇒ 记 publish_rejected
  local rc=$?
  trap - EXIT
  if [ "${PUSH:-0}" != "1" ]; then return 0; fi
  if [ -z "${MIRROR_TIP:-}" ]; then return 0; fi
  if [ "${PUBLISH_AUDIT_DONE:-0}" = "1" ]; then return 0; fi
  publish_audit_append "$(publish_audit_line "publish_rejected" "$rc" "push/readback 未达预期（见上）" "${REMOTE_TIP:-}")"
  return 0
}
trap publish_audit_on_exit EXIT

# ── ★ 接线 Go 真身（GAP-20261012-17 · C18 · DEV-2703）：编排**转交真身** `zerg publish mirror` ──────
# 口径 = 本仓既有「Go 半优先 · 回退 · 两半皆缺 fail-closed」的**同一形态**（本件 2/5 · 3/5 段已在用）：
#   · **只读预演**（`--list-only` / `--check`）与**非推送真跑**（出本地镜像树）⇒ 交 **Go 真身**
#     （`core/cmd/zerg/family_mirror_public_native.go:mirrorPublicNative`）⇒ 同一份实现，
#     入参 / 退码 / 输出与命令面 `zerg publish mirror` **同一套**；
#     ★ **同机互斥锁已在上面拿到**（`publish_instance_acquire`）⇒ 随 `exec` 带过去（perl 抬了 `$^F`），
#       rails 不丢：两趟并发照样被 LOCK_NB 拒。
#   · **推送 / 换史**（`--push` / `--replace-history` / `--expect-old`）⇒ 走本件**旧壳原路** ——
#     那一段的四件（推三重保险 · 唯一出口动作前的 B1 验收 · 推后 `ls-remote` 读回复核 · 发布审计台账）
#     真身现读**没有**；照族纪律「推远端不在命令面」，推送**不入真身**。
#   · 真身入口不在（`bin/` 不入库）⇒ 走旧壳原路（退码不变）。
# ★ 真跑的 D3 确认：**旧壳从不问确认**，其调用方是 `publish/mirror-cn.sh` / `publish/mirror-acceptance.sh`
#   / 发布配方 ⇒ 本入口**显式补** `--confirm=<主机名> --yes`（确认值由本入口给 · 下一行打印 · ✗ 不静默）。
if [ "${PUSH}" != "1" ] && [ "${REPLACE_HISTORY}" != "1" ] && [ -x "${REPO_ROOT}/bin/zerg" ]; then
  FWD_REPO="$(cd "$REPO" 2>/dev/null && pwd || printf '%s' "$REPO")"
  FWD=(publish mirror --repo "$FWD_REPO" --out "$OUT" --range "$RANGE")
  [ -n "$REPORT" ] && FWD+=(--report "$REPORT")
  [ -n "$ALLOW" ] && FWD+=(--allow "$ALLOW")
  if [ "${LIST_ONLY}" = "1" ]; then
    FWD+=(--list-only)
    [ "${VERBOSE}" = "1" ] && FWD+=(--verbose)
  else
    printf 'ⓘ publish/mirror-public.sh：真跑转交 Go 真身（同机互斥锁已在手）⇒ 按本入口既有语义补 D3 确认 --confirm=%s --yes\n' "$(hostname)" >&2
    FWD+=(--confirm="$(hostname)" --yes)
  fi
  exec "${REPO_ROOT}/bin/zerg" "${FWD[@]}"
fi

say "0/5 环境检查"
[ -f "$LIB" ] || { echo "缺少 ${LIB}" >&2; exit 1; }
command -v python3 >/dev/null || { echo "需要 python3" >&2; exit 1; }
command -v git >/dev/null || { echo "需要 git" >&2; exit 1; }
REPO="$(cd "$REPO" && pwd)"
[ -d "${REPO}/.git" ] || { echo "不是 git 仓：${REPO}" >&2; exit 2; }
LIB_REPO_ROOT="$(cd "$(dirname "$LIB")/.." && pwd)"

# ── 只读预演入口（--list-only / --check）─────────────────────────────────────────
# 治「会发什么」今天答不出一条命令（复核件 §CLI 缺口）。本分支**只列清单就退出**：
#   · 不建产出仓（不 mkdir、不 `git init`、不写 `.git/mirror-index`）· 不写报告文件
#   · 不联网 · 无推送路径（`--push` 即便同时给出也走不到推送段 —— 见下面立即 return/exit）
# 读数由 `mirror-public-lib.py --list-only` 打印（复用同一批白名单/规则/排除表解析函数）。
if [ "$LIST_ONLY" = "1" ]; then
  say "0/0 只读预演（--list-only）：不建产出仓 · 不写盘 · 不联网 · 不推送"
  [ "$PUSH" = "1" ] && echo "  ⚠ --push 被忽略：只读预演不做任何推送（本模式下不存在推送路径）"
  echo "私有仓:   ${REPO}（只读）"
  echo "产出目录: **未使用/未创建**（本入口不建不写：${OUT}）"
  echo "资产来源: ${LIB_REPO_ROOT}/publish/{whitelist.txt,replace-rules.tsv,private-paths.txt}"
  LIST_ARGS=(--repo "$REPO" --list-only)
  [ "$VERBOSE" = "1" ] && LIST_ARGS+=(--verbose)
  [ -n "$ALLOW" ] && LIST_ARGS+=(--allow "$ALLOW")
  if python3 "$LIB" "${LIST_ARGS[@]}"; then rc=0; else rc=$?; fi
  echo "退码: ${rc}（只读预演：未写盘 · 未联网 · 未推送）"
  exit "$rc"
fi

case "$(cd "$OUT" 2>/dev/null && pwd || echo "$OUT")" in
  "${REPO}"|"${REPO}"/*)
    echo "✗ --out 落在私有仓里（${OUT}）—— 镜像器绝不碰私有工作树（G4）" >&2; exit 2 ;;
esac
PRIV_HEAD_BEFORE="$(git -C "$REPO" rev-parse HEAD)"
PRIV_DIRTY_BEFORE="$(git -C "$REPO" status --porcelain | wc -l | tr -d ' ')"
echo "私有仓:   ${REPO}（HEAD=${PRIV_HEAD_BEFORE:0:12} · 改动 ${PRIV_DIRTY_BEFORE} 项）"
echo "产出目录: ${OUT}"
echo "资产来源: ${LIB_REPO_ROOT}/publish/{whitelist.txt,replace-rules.tsv,private-paths.txt}"

say "1/5 逐提交镜像（差分驱动 + 逐笔硬门禁）"
LIB_ARGS=(--repo "$REPO" --out "$OUT" --range "$RANGE")
[ -n "$REPORT" ] && LIB_ARGS+=(--report "$REPORT")
[ -n "$ALLOW" ] && LIB_ARGS+=(--allow "$ALLOW")
python3 "$LIB" "${LIB_ARGS[@]}"
MIRROR_TIP="$(git -C "$OUT" rev-parse refs/heads/main)"
MIRROR_TREE="$(git -C "$OUT" rev-parse 'refs/heads/main^{tree}')"
MIRROR_COUNT="$(git -C "$OUT" rev-list --count refs/heads/main)"

say "2/5 私有面门禁（对物化后的产出树跑既有检查器 · 优先 Go 半）"
# ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-07 退役批 · 与器甲 scripts/build/publish-public.sh 同型同批）：
#   py 判据件 `check-public-tree-private.py` 已退场 ⇒ 原先直跑 py 会炸。改法照退役批「只走 Go 半」
#   （`zerg gate check check-public-tree-private <树>`，判据与 py 逐字节同）；py 半已退役 ⇒ **✗ 无 py 回退半**；
#   Go 半缺位 ⇒ 中止（fail-closed，✗ 不静默放行）。
PRIV_RC=0
if [ -x "${LIB_REPO_ROOT}/bin/zerg" ]; then
  "${LIB_REPO_ROOT}/bin/zerg" gate check check-public-tree-private "$OUT" || PRIV_RC=$?
else
  echo "  ❌ 私有面门禁件 Go 半缺位（py 半已退役）——发布中止（不给结论 ⇒ 不放行）" >&2
  exit 1
fi
if [ "$PRIV_RC" -eq 0 ]; then
  echo "  ✓ 私有面门禁通过（逐笔已在镜像时查过：见 1/5 输出）"
else
  echo "  ❌ 产出树出现私有面路径 / 门取不到结论（rc=${PRIV_RC}）—— 发布中止（一个字节都不推）" >&2
  exit 1
fi

say "3/5 软门禁（文档双语 / i18n / 版本一致 / 跨版本状态清单 —— 只报告，不中止本批）"
# ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-07 退役批 · 与器甲 scripts/build/publish-public.sh 同型同批）：
#   py 判据件已退场 ⇒ 只走 Go 半（`bin/zerg gate check <键> <树>`，判据与 py 逐字节同）；**✗ 无 py 回退半**；
#   Go 半缺位 ⇒ 本档**只报告**（软门禁不中止本批），如实点名「Go 半缺位（py 半已退役）」。
run_soft() {   # $1 = 判据键（＝ py 件名去扩展名）；$2 = 未通过时的提示话
  local key="$1" why="$2" half
  local cmd
  if [ -x "${LIB_REPO_ROOT}/bin/zerg" ]; then
    half="Go 半"; cmd=("${LIB_REPO_ROOT}/bin/zerg" gate check "$key" "$OUT")
  else
    echo "  ⚠ ${key}：判据件 Go 半缺位（py 半已退役）⇒ 本档只报告（软门禁不中止本批）"
    return 0
  fi
  if "${cmd[@]}" >/dev/null 2>&1; then echo "  ✓ ${key}（${half}）"; else echo "  ⚠ ${key} 未通过（${half} · ${why} —— 本批只报告）"; fi
}
run_soft check_docs "历史各笔的形态不一定满足当前门禁"
run_soft check_version "逐提交镜像对每笔都要求版本一致不现实 · B8 再定口径"
# B7 / G10：清单↔代码双向一致（只读源码与清单，不碰真机状态目录）。
# 历史各笔里 compat 清单尚未出现 ⇒ 报「清单不在该笔」而不是假通过。最终树上是硬门禁（publish-public.sh 4e）。
run_soft check-compat-manifest "历史各笔可能还没有兼容清单 · 最终树上为硬门禁（见 publish-public.sh 4e）"

say "4/5 私有仓未被动过（验收 D）"
PRIV_HEAD_AFTER="$(git -C "$REPO" rev-parse HEAD)"
PRIV_DIRTY_AFTER="$(git -C "$REPO" status --porcelain | wc -l | tr -d ' ')"
echo "私有仓 HEAD: ${PRIV_HEAD_BEFORE:0:12} → ${PRIV_HEAD_AFTER:0:12}"
echo "私有仓改动项: ${PRIV_DIRTY_BEFORE} → ${PRIV_DIRTY_AFTER}"
if [ "$PRIV_HEAD_BEFORE" != "$PRIV_HEAD_AFTER" ] || [ "$PRIV_DIRTY_BEFORE" != "$PRIV_DIRTY_AFTER" ]; then
  echo "❌ 私有仓被改动了 —— 但镜像器本不该写私有仓，请立即排查" >&2
  exit 1
fi
echo "✓ 私有仓只读：HEAD 与工作树状态完全未变（跑前应为 0）"

say "5/5 推送"
echo "镜像末提交: ${MIRROR_TIP:0:12} / tree ${MIRROR_TREE:0:12} / ${MIRROR_COUNT} 笔"
echo "报告:       ${REPORT}"
# K1（设计稿 v1.0 · 片4 · 断点 K1）：镜像链的**正向出口** —— 人从命令面一眼见「私有 HEAD → 镜像 tip」两个 sha
# 两个值都取自本件已有变量（PRIV_HEAD_BEFORE / MIRROR_TIP），✗ 不新增任何 git 调用
echo "私有 HEAD=${PRIV_HEAD_BEFORE} → 镜像 tip=${MIRROR_TIP}"
if [ "$PUSH" = "1" ]; then
  if [ "${ZERG_MIRROR_ALLOW_PUSH:-0}" != "1" ]; then
    echo "✗ --push 被双重保险拦下：推送要同时满足 --push 且 ZERG_MIRROR_ALLOW_PUSH=1。" >&2
    echo "  本批次（B1）只做 dry-run、绝不推送；B2 历史重写时由Mr2109点头后执行。" >&2
    exit 3
  fi
  [ -n "$REMOTE" ] || { echo "需要 --remote 或 ZERG_PUBLIC_REMOTE" >&2; exit 2; }
  cd "$OUT"
  git remote get-url origin >/dev/null 2>&1 || git remote add origin "$REMOTE"
  git remote set-url origin "$REMOTE"
  # GAP-20260927-138：唯一出口动作（真推送）前挂 B1 验收 —— 验收不过 ⇒ 拒推（挡在 push 之前）
  SKIP_BUILD=1 bash "${REPO_ROOT}/publish/mirror-acceptance.sh" || exit 1
  if [ "${REPLACE_HISTORY}" = "1" ]; then
    # ── 换史推送（Mr2109 2026-10-10 授权「走正门做一次授权的换史推送」· 三重确认）──────────
    # 为什么需要：公开仓现有历史是**旧出树规则**的产物 —— 实证：同一私有提交 90f0d14b5c88
    #   在两侧产出**不同 tree**（远端 1240 件 / 本地 1670 件）⇒ 两条 SHA 链无共同祖先
    #   ⇒ 非 force 永远被拒。换史 = 用新版镜像**替换**公开仓 main，并把旧 tip 钉进 lease。
    if [ "${ZERG_MIRROR_ALLOW_REPLACE_HISTORY:-0}" != "1" ]; then
      echo "✗ --replace-history 被双重保险拦下：换史要同时满足 --replace-history 且 ZERG_MIRROR_ALLOW_REPLACE_HISTORY=1。" >&2
      exit 3
    fi
    [ "${#EXPECT_OLD}" = 40 ] || { echo "✗ --replace-history 需要 --expect-old=<40 位远端 tip>（拍板时现读）" >&2; exit 2; }
    CUR_REMOTE="$(git ls-remote --heads origin main | awk '{print $1}')"
    if [ "$CUR_REMOTE" != "$EXPECT_OLD" ]; then
      echo "✗ 远端 main 现读为 ${CUR_REMOTE:0:12}，与 --expect-old ${EXPECT_OLD:0:12} 不符 ⇒ 拒执（不覆盖不可知状态）" >&2
      exit 4
    fi
    echo "★ 换史推送：用新版 ${MIRROR_COUNT} 笔镜像替换远端 main（旧 tip ${EXPECT_OLD:0:12}）"
    git push --force-with-lease="refs/heads/main:${EXPECT_OLD}" origin main
    echo "已推送（换史 · force-with-lease 钉住旧 tip）：${REMOTE}"
  else
    git push origin main            # 非 force：历史关系不成立时让远端拒绝，而不是覆盖
    echo "已推送（非 force）：${REMOTE}"
  fi
  # ── 推送后读回复核（账 G7 唯一缺口）：ls-remote 读回远端现值 · 与意图 tip 逐字比对 ──────
  # 设计口径：推送成功后**立即**读回；意图 tip = 刚推上去的那一笔 = 产出仓 main（MIRROR_TIP，第 118 行现读）。
  # ★ 不吞错：读远端本身失败 ⇒ 亦非 0 退出（✗ 不重定向 stderr、✗ 不折 rc）。落点照本件既有 CAS
  #   先例（--replace-history 段的 ls-remote 读回比对，见第 202 行）—— 不另创第二套。
  if ! REMOTE_LINE="$(git ls-remote --heads origin main)"; then
    echo "✗ 推送后复核：读远端失败（ls-remote rc 非 0）—— 读不到 ≠ 推成功，✗ 不吞错" >&2
    exit 5
  fi
  REMOTE_TIP="$(printf '%s\n' "$REMOTE_LINE" | awk 'NR==1{print $1}')"
  if [ "$REMOTE_TIP" != "$MIRROR_TIP" ]; then
    echo "✗ 推送后复核：远端现值 ${REMOTE_TIP} ≠ 意图 tip ${MIRROR_TIP} ⇒ 拒给结论（推送未达预期）" >&2
    exit 5
  fi
  echo "✓ 推送后复核：远端现值 == 意图 tip（${MIRROR_TIP:0:12}）"

  # ── 发布审计台账：读回复核通过 ⇒ 写 `publish` 一行（★ 到此才写成功行；失败由 EXIT 罩写 rejected）──
  publish_audit_append "$(publish_audit_line "publish" "0" "" "$REMOTE_TIP")"
  PUBLISH_AUDIT_DONE=1
else
  echo "（dry-run：全部做完但**未推送**）"
  echo "  复核后推送：  cd ${OUT} && git remote add origin <公开仓> && git push origin main"
fi
