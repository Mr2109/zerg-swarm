#!/usr/bin/env bash
# ══════════════════════════════════════════════════════════════════════════════════════════
# ⚠️  已弃用（DEPRECATED）· 2026-09-13 · 设计稿《源码式发布与升级》§十二 B8 / 拍板 Q5
#
#   已被  publish/mirror-public.sh（逐提交镜像） 取代 —— 正式发布一律走镜像器。
#   计划删除：**下一个版本（v2.6.0）**；本版（v2.5.9）只标弃用、不删，留一个版本缓冲。
#   保留理由：① **应急** —— 镜像器不可用时的后备通道；② **对照** —— B8「两器产出一致性」验收。
#   运行时会先打印同一句醒目警告再继续（Q5 是「一个版本后删」，不在这里直接拒绝执行）。
#   两器一致性（树内容逐 blob 对比 + 已知差异走显式契约）见 scripts/build/test-publish-parity.sh。
# ══════════════════════════════════════════════════════════════════════════════════════════
#
# publish-public.sh — 私有权威仓 → 公开快照仓（Google Copybara SQUASH 模式的等价实现）
#
# 2026-09-11 设计：Zerg-docs/项目文档/v2.5.9/设计-publish-public快照发布-20260911.md（Mr2109已拍板 8/8）（2026-09-19 二次分家）
#
# 做的事（全部只读私有仓，只写输出目录）：
#   1. 按 publish/whitelist.txt 导出文件树（rsync --files-from）
#   2. 套用 publish/ 下的发布专属文件（LICENSE/NOTICE/CONTRIBUTING/SECURITY/.env.example/config.example.yaml）
#   3. 快照变换：删私有 fleet.yaml（换 fleet.example.yaml）；ui/Cargo.toml 解除圆桌派跨仓依赖；套用 replace-rules.tsv
#   4. 门禁扫描（明文凭据/私有路径/人物名/内网地址）——命中即中止；有 gitleaks 则再跑一层
#   5. 生成单个压平提交（作者身份可配，附 GitOrigin-RevId 溯源 trailer）
#   6. --push 时推送到公开仓（默认只准备，不推送）
#
# 用法：
#   scripts/build/publish-public.sh                      # 导出到 /tmp/zerg-public-<ts>，只准备
#   scripts/build/publish-public.sh --out ~/zerg-snap    # 指定输出目录
#   scripts/build/publish-public.sh --dry-run            # 只导出+变换+扫描，不做 git init
#   scripts/build/publish-public.sh --push               # 完成后推送到 origin（需先设 --remote）
#   scripts/build/publish-public.sh --remote git@github.com:Mr2109/zerg-swarm.git
#
# 注意：本脚本**绝不**修改私有仓。可重复执行（输出目录已存在时会先清空其中的 git 元数据）。

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
WHITELIST="${REPO_ROOT}/publish/whitelist.txt"
RULES="${REPO_ROOT}/publish/replace-rules.tsv"
TS="$(date +%Y%m%d-%H%M%S)"
OUT=""
PUSH=0
DRY_RUN=0
CHECK_EXCLUDES_PARITY=0
REMOTE="${ZERG_PUBLIC_REMOTE:-}"

# ── 弃用警告（运行时先打，再继续；Q5：只标弃用，下一个版本才删）──────────────────────────
# 输出到 **stderr**，这样 stdout 被管道/重定向时警告依然可见。
deprecation_warning() {
  printf '\n\033[1;33m⚠️  已弃用：scripts/build/publish-public.sh（压平快照发布器）\033[0m\n' >&2
  printf '\033[1;33m   → 已被 publish/mirror-public.sh（逐提交镜像）取代；正式发布请走镜像器。\033[0m\n' >&2
  printf '\033[1;33m   → 计划在**下一个版本（v2.6.0）**删除；现仅作应急后备与两器对照保留。\033[0m\n\n' >&2
}
deprecation_warning

while [ $# -gt 0 ]; do
  case "$1" in
    --out) OUT="$2"; shift 2 ;;
    --push) PUSH=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    --remote) REMOTE="$2"; shift 2 ;;
    --check-excludes-parity) CHECK_EXCLUDES_PARITY=1; shift ;;
    -h|--help) sed -n '2,33p' "$0"; exit 0 ;;
    *) echo "未知参数: $1" >&2; exit 2 ;;
  esac
done
OUT="${OUT:-/tmp/zerg-public-${TS}}"

# 单提交的作者身份（决策 6：集体版权行 + GitHub noreply 提交身份；可用环境变量覆盖）
: "${SNAPSHOT_AUTHOR_NAME:=The Zerg Swarm Authors}"
: "${SNAPSHOT_AUTHOR_EMAIL:=47194037+Mr2109@users.noreply.github.com}"   # 数字=GitHub 用户 ID（Mr2109=47194037）；写错会被归属到同号陌生账号

say() { printf '\n\033[1m== %s\033[0m\n' "$*"; }

say "0/6 环境检查"
[ -f "$WHITELIST" ] || { echo "缺少 $WHITELIST" >&2; exit 1; }
[ -f "$RULES" ]     || { echo "缺少 $RULES" >&2; exit 1; }
command -v rsync >/dev/null || { echo "需要 rsync" >&2; exit 1; }
command -v python3 >/dev/null || { echo "需要 python3（用于替换规则与扫描）" >&2; exit 1; }
PRIV_HEAD="$(cd "$REPO_ROOT" && git rev-parse HEAD 2>/dev/null || echo unknown)"
echo "私有仓 HEAD: ${PRIV_HEAD:0:12}"
echo "输出目录:    ${OUT}"

# ── 对拍闸（迁表步 · 双源窗 · GAP-20260926-223 账[3]）───────────────────────────────────────────
# 新真源 publish/excludes.txt ⟷ 旧数组「逐条相等」；不等 ⇒ fail-closed rc=2。
# 口径照现读读者（core/cmd/zerg/check_history_secrets.go chsecLoadExcludes /
# publish/mirror-public-lib.py hsec.load_excludes）：两侧**各自独立现读**（新表 = 行式文件；
# 旧数组 = 本件的排除数组块），互不借道 ⇒ 单边漂移必被抓住。
# ★ 本闸把旧数组锚点收紧到**行首**（旧读法不锚行首；本件上方若出现同名字面串会被旧读法误捕）。
# ★ 迁移进度（2026-10-08 · GAP-20260926-223 账[3]）：**已切源**（行式真源 `publish/excludes.txt`；读者走唯一解析件）· ✗ 暂不删旧数组；本闸随 v2.6.0 删旧数组同批退休。
# 独立跑法： scripts/build/publish-public.sh --check-excludes-parity
excludes_parity_gate() {
  python3 - "$REPO_ROOT" <<'PY'
import os, re, sys
root = sys.argv[1]
tbl = os.path.join(root, "publish", "excludes.txt")
sh  = os.path.join(root, "scripts", "build", "publish-public.sh")
def _rd(p):
    with open(p, encoding="utf-8") as f:
        return f.read()
# 新表（行式）：strip · 跳空行 / `#` 整行
if not os.path.isfile(tbl):
    print("对拍闸 ✗ 缺新真源 %s ⇒ 不给结论 rc=2" % tbl, file=sys.stderr); sys.exit(2)
new = [ln.strip() for ln in _rd(tbl).split("\n") if ln.strip() and not ln.strip().startswith("#")]
# 旧数组：本件的排除数组块（锚行首 · 去尾注释 · 去引号）
m = re.search(r"(?ms)^EXCLUDES=\((.*?)\n\)", _rd(sh))
if m is None:
    print("对拍闸 ✗ %s 里找不到排除数组块 ⇒ 不给结论 rc=2" % sh, file=sys.stderr); sys.exit(2)
old = []
for raw in m.group(1).split("\n"):
    ln = raw.strip()
    if not ln or ln.startswith("#"):
        continue
    ln = ln.split("#", 1)[0].strip().strip("\"'")
    if ln:
        old.append(ln)
if not new or not old:
    print("对拍闸 ✗ 解析出空表（新表 %d / 旧数组 %d）⇒ 不给结论 rc=2" % (len(new), len(old)), file=sys.stderr); sys.exit(2)
if len(new) != len(old):
    print("对拍闸 ✗ 条数不等：新表 %d ≠ 旧数组 %d（%s ⟷ %s）⇒ rc=2"
          % (len(new), len(old), tbl, sh), file=sys.stderr); sys.exit(2)
for i, (a, b) in enumerate(zip(new, old), 1):
    if a != b:
        print("对拍闸 ✗ 第 %d 条不等：新表 %r ≠ 旧数组 %r ⇒ rc=2" % (i, a, b), file=sys.stderr); sys.exit(2)
print("对拍闸 ✓ 逐条相等：%s（%d 条）⟷ %s 旧数组（%d 条）" % (tbl, len(new), sh, len(old)), file=sys.stderr)
PY
}

excludes_parity_gate || exit $?
if [ "$CHECK_EXCLUDES_PARITY" = "1" ]; then
  say "对拍闸：--check-excludes-parity（只跑本闸 · 不导出）"
  exit 0
fi

say "1/6 导出白名单文件树"
rm -rf "$OUT"
mkdir -p "$OUT"
# 关键：以 **HEAD 树** 为源（`git ls-tree -r HEAD`），而不是索引/工作树——
#   （旧法以 `git ls-files` 为源 + rsync 目录递归 —— 直接递归会把编译产物（zerg-agent/zerg-api/… 60MB+）一起带走，故 2026-10-09 改取 HEAD 树）
# ★ 2026-10-09（GAP-20261009-07 · 两器同源）：件集**与内容**都取已提交 HEAD 面，与镜像器
#   `publish/mirror-public-lib.py:1329` 的 `ls-tree -r HEAD` 同源；工作树的未提交改动不再被带出。
python3 - "$REPO_ROOT" "$WHITELIST" "${OUT}.list" "$OUT" <<'PY'
import os, subprocess, sys
repo, wl, outlist, out = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
entries = []
for ln in open(wl, encoding="utf-8"):
    ln = ln.strip()
    if not ln or ln.startswith("#"):
        continue
    entries.append(ln)
raw = subprocess.run(["git", "-C", repo, "-c", "core.quotepath=false", "ls-tree", "-r", "HEAD"], capture_output=True, text=True, check=True).stdout
head = {}
for line in raw.splitlines():
    meta, _, path = line.partition("\t")
    parts = meta.split()
    if len(parts) >= 3:
        head[path] = (parts[0], parts[2])
picked = []
for f in head:
    for e in entries:
        if e.endswith("/"):
            if f.startswith(e) or f == e.rstrip("/"):
                picked.append(f)
                break
        elif f == e:
            picked.append(f)
            break
picked = sorted(set(picked))
open(outlist, "w", encoding="utf-8").write("\n".join(picked) + "\n")
blobs = [(p, head[p][1]) for p in picked if head[p][0] != "160000"]
if blobs:
    proc = subprocess.run(["git", "-C", repo, "cat-file", "--batch"], input="\n".join(s for _, s in blobs).encode(), capture_output=True, check=True)
    data = proc.stdout
    i = 0
    for path, _sha in blobs:
        nl = data.index(b"\n", i)
        size = int(data[i:nl].split()[2])
        start = nl + 1
        dst = os.path.join(out, path)
        d = os.path.dirname(dst)
        if d:
            os.makedirs(d, exist_ok=True)
        with open(dst, "wb") as fh:
            fh.write(data[start:start + size])
        os.chmod(dst, 0o755 if head[path][0] == "100755" else 0o644)
        i = start + size + 1
print("  从 HEAD 挑选 %d 个文件（白名单 %d 条 · blob %d）" % (len(picked), len(entries), len(blobs)))
PY

# 排除项（白名单目录内的噪声/私有物）
EXCLUDES=(
  # ★ 2026-10-06（GAP-20260926-185 · 公开面收口小批）：原 `"tools/ocr/.venv"` 条已删 ——
  #   盘上只有 `tools/ocr/venv/`、无 `.venv/` ⇒ 这条一条也排不掉（乙侧本无对应条 · 不需同步）。
  # 2026-10-02 门57 R2-a · B9 判据⑥：门禁侧新件（判据件 + 名单数据件）不入产出树 ⇒ 两器同批。
  # 2026-10-04 收口批 · 三枚新门件（判据/普查/取证工具）不入产出树 ⇒ 三表同批（照 2026-10-02 门57 R2-a 先例）。
  # 2026-10-04 wave23 尾批 · scripts/docs 一枚公共件不入产出树 ⇒ 三表同批（照 2026-10-02 门57 R2-a 先例）。
  #   ★ 2026-10-07 退役批：`check-write-face-gate.py` 已 Go 化退场（Go 半 `core/cmd/zerg/check_write_face_gate.go` 在盘）⇒ 从本数组摘除。
  # 2026-10-04（新件门接到底 · 门106 接线）：登记键唯一性判据件不入产出树 ⇒ 三表同批（照 2026-10-02 门57 R2-a 先例）。
  # 2026-10-04（**门禁面三新只读门接线** · 门107/门108/门109）：三枚只读判据件不入产出树 ⇒ 三表同批（照 2026-10-02 门57 R2-a 先例）。
  # 2026-10-05（**新门接线批 · 门110/门111 接线**）：两枚只读判据件不入产出树 ⇒ 三表同批（照 2026-10-02 门57 R2-a 先例）。
  # 发布机制自身**不入公开面**：这些脚本含私有目录名 / 规则表引用 / 门禁实现。
  # 2026-09-13 B8：此前只显式删 3 个 ⇒ 导出树仍残留 scripts/gates/check-history-secrets.py，
  # 命中私有面门禁（publish/private-paths.txt）整批中止。现改为**在此统一登记**——
  # 这里同时是镜像器的单一真源（publish/mirror-public-lib.py 的 Assets 会解析本数组），
  # 两器的排除口径由此对齐，不再靠「各自记一份清单」。
  # ── 2026-10-07 退役批（甲组 4 件 · 走退场正门 `zerg script retire` ＋ `git rm`）──
  #   `scripts/gates/check-doc-meta.py` · `check-history-secrets.py` ·
  #   `check-public-tree-private.py` · `check-placeholder-residue.py` 四件已退场
  #   ⇒ 本数组删 4 条（生效排除条数 **181 → 177** · 无新增行）。
  # ── 2026-09-22（2.5.11 第 5 项 · 小口清扫）：原有 4 条**空指**逐条清掉 ──
  #   清的是：`scripts/mirror-public.sh` · `scripts/mirror-public-lib.py` · `scripts/mirror-acceptance.sh`
  #   · `scripts/mirror-verify-tree.py` —— 脚本分域（`843adce7`）时已 `git mv` 到 `publish/`
  #   （逐条现读：盘上无 `scripts/mirror-*` 任一件）⇒ 这 4 条**一条都排除不掉**（空指）。
  #   为什么清而不是留：本数组是 B8 声明的**单一真源**，空指会让读者以为 `scripts/` 下还有发布机制脚本。
  #   `publish/` 下的同名件由**结构性处置**覆盖（旧器先把整个 `publish/` 导进快照、再删掉只留 overlay
  #   拷出的那几件 —— 不由本数组驱动），镜像器侧另有 `DROP_EXACT` 的 4 条 `publish/mirror-*`
  #   （那 4 条**盘上有件、是真排除**，保留原样）。
  #   生效排除条数：清前清后**逐条相同**（盘上真存在的 136 条一件没动）。
  # 2026-09-16（批 2'.6 发布面复核）**补齐漂移**：下面三个发布机制脚本早已收进
  # publish/private-paths.txt（私有面黑名单）与镜像器自带的 DROP_EXACT，却**没有**同步到本数组
  # —— 后果实测（不是推断）：旧器真跑把这三个文件导出 ⇒ 被自己的私有面门禁抓住 ⇒ **整批自中止**
  # （「一个字节都不推」），应急后备通道形同失效，而两器一致性验收要跑 6 分钟才看得见。
  # 本数组是 B8 声明的**单一真源**（镜像器解析的就是它）⇒ 一律收这里，不再各自记一份。
  # 漂移的秒级镜子 = scripts/gates/check-publish-face-sync.py（判据①：镜像器丢、旧器不排 ⇒ 红）。
  # 2026-09-16（同上）：本轮新增的漂移镜子本身也是**发布机制脚本**（复用
  # scripts/gates/check-history-secrets.py 与 scripts/gates/check-public-tree-private.py 两个私有侧门禁，
  # 公开树里没有它们 ⇒ 导出去只会是一个跑不起来的文件）⇒ 与同类同规，不进公开面。
  # ── 2026-09-28（公开面同步 · `check-publish-face-sync.py` 判据①/⑥ 现读点名的 5 条）──
  #   `scripts/公开标记.tsv` 已逐字判 `public=no`；判据⑥ 现读「表说 no、链上却仍会发 5 条
  #   （4 件镜像器会进产出树）」+ 判据① 1 条（`check-writer-guard.py` 旧器侧没收 ⇒ 真跑会导出 ⇒
  #   被私有面门禁抓住而整批自中止）。处置照设计稿 §3.3 纪律 3：**收进 EXCLUDES + DROP_EXACT**
  #   （两器逐条一致）；不许放宽判据凑绿。
  # 2026-09-21（公开线豁免/排除登记 · Mr2109 批准件 dev_edit 15:41）：`scripts/公开标记.tsv:83` 逐字把本件
  # 标为 `public=no`（B 类·门禁：本表自己的判据脚本，判据与私有面定义绑死）⇒ 与上面那批发布机制脚本同规：
  # **排除**（不是豁免）。它里面还有 4 处**合成** GitHub 令牌样例（`ghp_` 前缀 · 28/34 字符，本门 must-fail
  # 负控用）⇒ 进公开面既与自己的标记表冲突、又撞全史敏感扫描（第 905/1024 笔起）⇒ 一律不进产出树。
  # ── 2026-09-21（公开线⑤ · 攒批修）：把 `scripts/公开标记.tsv` 的 `public=no` 行**逐件落成链上排除** ──
  # 依据：`Zerg-docs/项目文档/v2.5.11/设计-公开标记接过滤链-v1.0.md` §2.2 **方案 b**（链上加判据 ·
  #   P8 两处落点：① 本数组 + 镜像器 DROP_EXACT 同步登记；② 提交闸上的 `check-publish-face-sync.py`
  #   第四张清单）+ §五 步 2「逐件判：**改表** 或 **收进排除清单**」—— 本批逐件判完，全部取后者。
  # 为什么走 EXCLUDES 而不是 publish/private-paths.txt（既有教训，实测过）：黑名单命中在镜像器里 =
  #   `abort`（**整批中止**、一个字节都不推），而本批要的是「这些件**不进产出树**、其余照发」⇒
  #   必须走「不进树」这一套（EXCLUDES / DROP_EXACT）：两器同步登记、口径一致。
  # 现读（本批开工时 · `--tree /tmp/zerg-pub-final-20260921`）：表 119 数据行 · `public=no` 109 ·
  #   `public=yes` 10；两器**都发**（即会被产出树带上）的 `no` 件 = **100**（99 件在产出树里 +
  #   1 件本批新增、尚未进树）；表自身另计 ⇒ 下面 **101** 条 = 那 100 条 + `scripts/公开标记.tsv`；2026-09-21 公开线⑥ 后：表 `no` 124 · `yes` 16 ⇒ 本数组同期少 6 条（138）。
  #   （表自身：逐行写着哪些是私有面 ⇒ 判据的真源不许跟着出公开面；口径见 D 档 D3 与设计稿 §六 P1）。
  # ★ 本段与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` 必须**逐条一致**；漂移由
  #   `scripts/gates/check-publish-face-sync.py` 的**判据⑥**（表说 no、两器却都发 ⇒ 红）秒级兜住。
  # ★ 加件的纪律（设计稿 §3.3 纪律 3）：表判 `no` 的件 ⇒ 收进本数组 + DROP_EXACT；确实该发的 ⇒
  #   **改表**；**不许**放宽任何判据来凑绿。
  # ↑ 表自身（判据的真源）：不进公开面
  # ↑ 表自身（判据的真源）：不进公开面
  # ↑ 2026-09-21（公开线⑤ · 件 2）：上表原先**未登记**的 20 件（`scripts/exportnames/` 2 + `scripts/sandbox-probes/` 18
  #   —— 分域前的工作目录 ⇒ 不在 9 域面内 ⇒ 判据的 B2 看不见它们）已逐条登记为 `public=no`（理由见表），
  #   故同步收进本数组：登记完必须**同批**收处置，否则它们会从「未登记」变成「标 no 却照发」。
  # ★ 2026-10-08（GAP-20261008-05 · check-retire-consistency 悬空清理）：`scripts/sandbox-probes/egg-prototype-pack.py`
  #   已登记退场（retire_ledger 2026-10-08 · 死原型零消费者 · 正式工具 = `scripts/x3/zerg-egg.py`）⇒ 盘上无此件、
  #   本条成空指（一条也排不掉）⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ★ 2026-10-09（退场批-A3-ab-campaigns-20261009 · GAP-20261001-13/20261008-05 · check-retire-consistency 悬空清理）：
  #   `scripts/evals/ab-campaigns.py` 已登记退场（retire_ledger 187→188 · Go 真身 core/cmd/zerg/eval_ab_campaigns.go ·
  #   命令面 zerg eval run ab-campaigns）⇒ 盘上无此件、本条成空指（一条也排不掉）⇒ **摘行**；`publish/excludes.txt` 与
  #   镜像器 `DROP_EXACT` 同批同步摘除。
  # ★ 2026-10-09（退场批-A2-三件-20261009 · GAP-20261009-03/04 · check-retire-consistency 悬空清理）：三件已登记退场
  #   （retire_ledger 184→187 · Go 真身 core/cmd/zerg/eval_{chat_harness,wall_argv,replay_fidelity}.go · 命令面 zerg eval run <名>）⇒
  #   盘上无此件、本条成空指（一条也排不掉）⇒ **摘行**；`publish/excludes.txt` 与镜像器 `DROP_EXACT` 同批同步摘除。
  # 2026-09-22（2.5.11 人签 D 批 · 门⑭⑮⑯ 接线）：`scripts/公开标记.tsv:53-55` 新登记的三条 `public=no`
  #   逐件落成链上排除（三枚判据都绑私有面 ⇒ 不开源）；与镜像器 `DROP_EXACT` 逐条同步，漂移由
  #   scripts/gates/check-publish-face-sync.py 判据①/⑥ 秒级兜住。生效排除条数：137 → 140。
  # 2026-09-22（2.5.11 人签 E 批 · `E2` 判据件）：`公开标记.tsv:52` 新登记的一条 `public=no`（同族私有面）
  #   ⇒ 同批收进本器（两器口径一致）—— 生效排除条数：140 → 141。
  # 2026-09-23（2.5.11 人签 F 批 · 门⑱⑲⑳ 接线）：`公开标记.tsv` 新登记的三条 `public=no`（同族私有面：
  #   要读 `~/.zerg/state/` / 仓外 `Zerg-docs/` / 跑 `bin/zerg` 与 `ssh-keygen`）⇒ 同批收进本器，
  #   与镜像器 `DROP_EXACT` 逐条同步 —— 生效排除条数：141 → 144。
  #   ★ 信任根那枚**审计副本**的落点**不在这里预留**（盘上还没有该件 ⇒ 空指；落地那一步同批补两器 +
  #     标记表 + 现跑负控）。
  # 2026-09-23（2.5.11 **波④ 接线收口** · 门㉑–门㉘ 接线）：波③ 的八枚判据件**一次性**收进本数组 ——
  #   八枚**判据全都绑私有面**（读仓外 `Zerg-docs/` / 跑 `ps`+`launchctl`+`bin/zerg` / 读仓外归档区 /
  #   读 `dist/` 制品 / 跑两遍真目标 / 读本机案卷件）⇒ 与同族同规：**不进产出树**（不是整批中止）。
  #   ★ 本数组是 B8 声明的**单一真源**；本段与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**
  #     （漂移由 `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）。
  #   ★ 案卷件 `keep-marks-registry.json`（门㉘ 的真源登记表）同批收 —— 逐条理由写在 `DROP_EXACT` 同段。
  #     ★ 2026-10-06（GAP-20260926-185 · 公开面收口小批）：原同批的 `.github/workflows/public-green-profile.yml`
  #       条**已删** —— `.github/` 非白名单目录、该排除条无物可排；两器同批撤登记（乙侧 `DROP_EXACT` 同步）。
  #   生效排除条数：**144 → 154**（表 `no` 134 → 144 行 · 逐条对得上）。
  # 2026-09-23（波A 收口 · 三处同批登记）：A2 名单件 + A4 替换规则机检件 —— 两枚判据都绑私有面
  # 2026-09-23（波E 收口 · 三处同批登记）：A2 判据② 的机检件 —— 判据绑私有面（读名单件
  #   `scripts/gates/ci-public-test-surface.tsv` 与 `publish/ci/ci.yml`）⇒ 与上一条同规排除。
  # 2026-09-23（波E 收口④ · 门⑱ 审计副本落地 · `P17` 红线 2「副本绝不进公开面」）：
  #   信任根审计副本（本体 + 件旁标记）⇒ **整目录**排除。★ 这里写死的那条字面串同时是
  #   门⑱ W4 的判据（两器都得显式排除它）⇒ 改这一行前先读门⑱ 的 W4/W5 两条口径。
  # ★ 2026-09-23（**同批自查补漏** · 波③b 三枚已提交却漏登记）：`check-public-marks.py` 的 B2「漏登记」
  #   当场报 3 处（rc=1 · **该判据**（`zerg gate check check-public-marks` · `public` scope）在快速档里 ⇒ 提交闸会被自家拦下；★ 挂 `release: B9` 的是 `check-publish-face-sync` —— 与它不是同一条 · B9 不进快档）⇒ 三枚同批登记为 `public=no`，
  #   与 `DROP_EXACT` 逐条同步（理由逐字写在那一段）。生效排除条数：**154 → 157**。
  # ── 2026-10-07 退役批（段2 · 2 件 · 走退场正门 `zerg script retire` ＋ `git rm`）──
  #   `scripts/gates/check-cli-contract.py` · `scripts/gates/check-glossary.py` 已退场
  #   ⇒ 本数组删 2 条（entries 177 → 175 · 无新增行）。
# ★ 2026-10-08（退役批8-20261008 · DEV-2002 · GAP-20261007-16）：`scripts/gates/check-help-shape.py` 已登记退场
#   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_help_shape.go` 在盘 ＋ inproc 键 `check-help-shape`）⇒ 盘上无此件、
#   本条成空指 ⇒ **摘行**；两器同批（`EXCLUDES` 与镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ★ 2026-10-08（退役续批4-20261008 · GAP-20261001-13）：`scripts/gates/check-slice.py` 已登记退场
  #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_slice.go` 在盘 ＋ inproc 键 `check-slice`）⇒ 盘上无此件、
  #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ★ 2026-10-08（退役批9-20261008 · DEV-2013）：`scripts/gates/check-wired-scripts.py` 已登记退场（Go 真搬 check_wired_scripts.go ＋ inproc 键）
  #   ⇒ 盘上无此件、本条成空指 ⇒ 摘行；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # 2026-10-13（GAP-20261013-11 · 本机步取源牙 · 与 `publish/excludes.txt` / `DROP_EXACT` / `公开标记.tsv` 三处同批）
  # 2026-10-13（GAP-20261013-13 · agent 单元名缺省牙 · 与 `公开标记.tsv` 同批 · 旧器 EXCLUDES 逐条同步）
  # ★ 2026-10-08（退场批7 · 九面摘行）：`scripts/svc/zerg-cron-submit.sh` 已登记退场
  #   （retire_ledger 2026-10-08 · 干净候选 · 零消费者）⇒ 盘上无此件、本条成空指 ⇒ **摘行**；
  #   两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ★ 2026-10-08（退场批 · 九面摘行）：`scripts/svc/archive-mount.sh` 已登记退场
  #   （retire_ledger 2026-10-08 · DEV-2031 · Go 真搬 core/cmd/zerg/archive_mount.go · 命令面 `zerg archive mount`）⇒ 盘上无此件、本条成空指 ⇒ **摘行**；
  #   两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ★ 2026-10-08（退场批9-20261008 · GAP-20260926-194）：`scripts/x3/zerg-egg.py` 已登记退场
  #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/zerg_egg.go` 在盘 ＋ inproc 键 `zerg-egg`）⇒ 盘上无此件、
  #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ── 2026-09-21（公开线⑥ · Mr2109「按建议」）：下面 6 件由 `public=no` 改判 `yes` ⇒ 从本数组**拿掉** ──
  # 依据判据①「别人复现产品离得开它吗」：这 6 件**公开 CI 自己在跑**（publish/ci/ci.yml:30/62/64/73/88
  #   + publish/ci/release-agent.yml:49/171/183）—— 一重锚，公开仓 CI 的那几步就找不到件而失败 ⇒ 属公开面。
  # 拿掉的 6 条（表里那条理由已逐件写清）：scripts/gates/check-shell-unicode-vars.py · check_version.py ·
  #   check-gotoolchain.py · check-compat-manifest.py · check_docs.py · scripts/evals/make-manifest.py。
  # ★ 同批必须从 `publish/mirror-public-lib.py` 的 DROP_EXACT 拿掉同样的 6 条（表说 yes、链上仍排 ⇒
  #   判据⑥ 会红）。本数组条目数 144 → 138。
  # ── 2026-09-23（`T-03` 公开文档面收口 · **三处同批登记**）：门㉝ 公开面写作红线自检件 ──
  # 为什么排它：本件内置词表**逐条写着哪些词属私有面**（`AHZ`/`BXC`/`Zerg-docs`/缺口号/私有编写角色
  #   称谓/私有模型代号/私有卷路径 …）⇒ 让它跟着公开面走，等于把「哪些别写」的答案**连同判据一起**发出去
  #   （同 `scripts/公开标记.tsv` 的表自身那一条 · D3 口径）⇒ **不进公开面**。三处 = 本数组 +
  #   `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`（`public=no`）。
  # ★ 本数组是 B8 声明的**单一真源**；漂移由 `scripts/gates/check-publish-face-sync.py` 的判据⑥ 秒级兜住。
  # ── 2026-09-23（**同批自查补漏** · 与本数组最后那批同批）：棘轮台账 `scripts/gates/baseline-audit.jsonl` ──
  # 现读起因：`3fd46ca5`（补三条现状锚 · `--check` 由 latent rc=1 转 rc=0）同批把它登记进
  #   `scripts/公开标记.tsv:151`（`public=no`，理由逐字：「与 `baseline-ratchet.py` / `show-baseline.py`
  #   同族口径：不进公开面」），却**漏登记**本数组与 `publish/mirror-public-lib.py` 的 `DROP_EXACT`
  #   ⇒ `check-publish-face-sync.py` 判据⑥ 现读 rc=1（逐字「✗ 判据⑥ 表说 no、链上却仍会发 1 条
  #   （其中镜像器仍发 1 条 ⇒ 会进产出树）：scripts/gates/baseline-audit.jsonl」）。
  # 为什么是「不进树」而不是私有面黑名单：本件是**门内台账**（append-only · 一行一条 JSON ·
  #   记本仓三条棘轮的现状锚与每次改动）—— 判据只对**本仓**棘轮件成立、外部复现产品离得开它
  #   （与 `baseline-ratchet.py` / `preview-gate-steps.py` / `show-baseline.py` 三枚同族）⇒
  #   照同族既有处置：只进本数组 + `DROP_EXACT`（那三枚也都不在黑名单里 —— 黑名单命中在镜像器里是
  #   `abort`（整批中止），本件要的是「不进产出树、其余照发」）。
  # ★ 三处口径一致：表 `:151` 已判 `no`（本批**不改表** —— 表的判没错，错的是链上漏收处置）+
  #   本数组 + `DROP_EXACT` 逐条一致；不许放宽任何判据来凑绿。
  # ── 2026-09-24（`T-13` 公开面漂移锚落地 · **三处同批登记**）：门㉝ 同族的判据件
  #   `scripts/gates/check-public-face-anchor.py`（漂移锚：真源 `*.zh-CN.md` ↔ 派生 `*.en.md`）──
  # 为什么排它：件头把设计真源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`（任务清单 /
  #   设计稿 / 缺口总账），且逐条带私有编号（`Q-…` / `E-2` 一类）⇒ 让它跟着公开面走等于把
  #   「哪些别写」的答案**连同判据一起**发出去（同 `scripts/gates/check-public-marks.py` 与本数组里
  #   门㉝ 那一条 · D3 口径）⇒ 与同族同规：**不进产出树**（不是整批中止）。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`:175` 已判 `public=no` · `a5012b8d` 登记）；收前现读 `check-publish-face-sync.py` 判据⑥
  #   rc=1（逐字「表说 no、链上却仍会发 1 条」）⇒ 本条与 `DROP_EXACT` 同批补齐后 rc=0。
  # ★ 本数组是 B8 声明的**单一真源**；漂移由 `scripts/gates/check-publish-face-sync.py` 判据⑥ 秒级兜住。
  #   生效排除条数：**168 → 169**（净增 1 条 · 无删行）。
  # ── 2026-09-24（`T-14` 公开面命令名抽取器 + 反向探针落地 · **三处同批登记**）──
  #   `scripts/gates/check-public-face-commands.py`（方向 A：树 119 条 → 页生成区逐条有格；方向 B：
  #   公开面每个 `zerg …` 串 → 树里 + 旗标在该命令用法串里）。
  # 为什么排它：件头把设计真源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`（任务清单 /
  #   设计稿），且逐条带私有编号（`T-14` / `Q-137` / `Q-131` 一类）⇒ 让它跟着公开面走等于把
  #   「哪些别写」的答案**连同判据一起**发出去（同门㉝ 与漂移锚那两条 · D3 口径）⇒ 与同族同规：
  #   **不进产出树**（不是整批中止）。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  # ── 2026-09-24（`T-12` 公开面成对闸落地 · **三处同批登记**）──
  #   `scripts/gates/check-public-face-pairing.py`（成对闸：改动面里「成对件只动一侧」⇒ rc=1；
  #   `paths:` 负向 glob 圈定扫描面 + 机器人分支/笔豁免 · 形态照 nodejs `translations-pr-lint.yml`）。
  # 为什么排它：件头把设计真源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`（任务清单 /
  #   设计稿），且逐条带私有编号（`T-12` / `E-1` / `Q-128` 一类）⇒ 让它跟着公开面走等于把
  #   「哪些别写」的答案**连同判据一起**发出去（同门㉝ / 漂移锚 / 命令名抽取器那三条 · D3 口径）
  #   ⇒ 与同族同规：**不进产出树**（不是整批中止）。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**170 → 171**（净增 1 条 · 无删行）。
  # ── 2026-09-24（**波4 · 序89** · 组4 `W-04` 新判据件落地 · **三处同批登记**）──
  #   `scripts/gates/check-docs-orphans-links.py`（文档**孤儿 / 本地断链**拆两格 · `tri-report` 只报不拦；
  #   门表 `docs` scope 第 11 步）。
  # 为什么排它：件头把判据来源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`（组4 清单），
  #   且逐条带私有编号（`W-04` / `W-06` / `R24`）⇒ 让它跟着公开面走等于把「哪些别写」的答案
  #   **连同判据一起**发出去（同门㉝ / 命令名抽取器 / 成对闸那三条 · D3 口径）⇒ 与同族同规：
  #   **不进产出树**（不是整批中止）。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**本条净增 1 条 · 无删行**（不替上一批的计数改写 ✗）。
  # ── 2026-09-24（**波5 · 序90** · 组4 `W-05` · `拍-C:49` / `拍-清:147` `R47` 照做条 · **三处同批登记**）──
  #   `scripts/gates/check-links-lychee.py`（**断链件换 `lychee --offline`** · `tri-report` 只报不拦；
  #   门表 `docs` scope 第 12 步 · 自写件 `check-docs-orphans-links.py` 同时**降为对拍件** = 不摘挂）。
  # 为什么排它：件头把判据来源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`（组4 清单），
  #   且逐条带私有编号（`W-05` / `W-31` / `R47`）⇒ 让它跟着公开面走等于把「哪些别写」的答案
  #   **连同判据一起**发出去（同门㉝ / 命令名抽取器 / 成对闸那几条 · D3 口径）⇒ 与同族同规：
  #   **不进产出树**（不是整批中止）。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**本条净增 1 条 · 无删行**（不替上一批的计数改写 ✗）。
  # ── 2026-09-24（**波6 · 序70** · 组3 §一 序12 / 缺口 `Q-012` · **三处同批登记**）──
  #   `scripts/gates/check-help-snapshot.py`（**帮助成文快照 ↔ 运行期逐行对拍** · **单跑档**：
  #   本笔不挂门 ⇒ 不在 `add_step` 里）。
  # 为什么排它：件头把判据来源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`，
  #   且逐条带私有编号（`Q-012` / `G-20` / `G-45`）⇒ 让它跟着公开面走等于把「哪些别写」的答案
  #   **连同判据一起**发出去（同门㉝ / 命令名抽取器 / 成对闸那几条 · D3 口径）⇒ 与同族同规：
  #   **不进产出树**（不是整批中止）。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**本条净增 1 条 · 无删行**（不替上一批的计数改写 ✗）。
  # ── 2026-09-24（**波8 · 序98** · 组4 §二.1 `W-14` · **三处同批登记**）──
  #   `scripts/gates/check-contract-registry.py`（**契约登记表：表 ↔ 件一致** · 门表 `gates` scope
  #   第 34 步（门㉞）· **阻断档 `tri`**）。
  # 为什么排它：件头与八条规则的出处**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`（组4 清单），
  #   且逐条带私有编号（`W-14` / `R43`）⇒ 让它跟着公开面走等于把「哪些别写」的答案**连同判据一起**
  #   发出去（同门㉝ / 命令名抽取器 / 成对闸那几条 · D3 口径）⇒ 与同族同规：**不进产出树**。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**本条净增 1 条 · 无删行**（不替上一批的计数改写 ✗）。
  # ── 2026-09-24（**波9 · 序104** · 组4 §二.2 `W-21` 跨件合并（`研-影:122` `G-15` · `研-禁:131` `R-18`）· **三处同批登记**）──
  #   `scripts/gates/check-registry-vs-disk.py`（**登记表 ↔ 盘上真物对拍**：空指 / 悬空 / 文案与实际不符
  #   三格各一格 · 默认**报告档** `tri-report` 只报不拦 · `--strict` 才是阻断档 · 本笔**不挂门** ⇒
  #   不在 `add_step` 里，理由逐字写在本数组同段与本件件头）。
  # 为什么排它：件头把判据来源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`，且逐条带私有编号
  #   （`W-21` / `R-18` / `G-15`）⇒ 让它跟着公开面走等于把「哪些别写」的答案**连同判据一起**发出去
  #   （同门㉝ / 漂移锚 / 命令名抽取器 / 成对闸那几条 · D3 口径）⇒ 与同族同规：**不进产出树**。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**本条净增 1 条 · 无删行**（不替上一批的计数改写 ✗）。
  # ── 2026-09-24（**波2 遗留的两器漂移 · 本笔顺手修** · 判据 = `check-publish-face-sync.py --scope release`
  #   的判据⑥）── 现读：`scripts/公开标记.tsv:180` 已把 `scripts/gates/check-unsubstituted-placeholders.py`
  #   判 `public=no`，但**本数组与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` 两处都没收** ⇒ 判据⑥
  #   报「表说 no、链上却仍会发 1 条」。照判据⑥ 给的**唯一两条处置**（「收进 `EXCLUDES` + `DROP_EXACT`，
  #   或改表；**不许**放宽判据来凑绿 ✗」）取**第一条**（该件是 `public=no` 的判据件 ⇒ 不进公开面）。
  #   ★ 本条**只补两处登记、不改任何判据**；真源（表那一行）一字未动 ✗。
  # ── 2026-09-24（**波11 · 序125** · 组4 §二.4 `W-43`（`研-禁:120` `R-07`）· **三处同批登记**）──
  #   `scripts/gates/check-git-env-hygiene.py`（**hook / 门禁脚本对外仓·合成仓的 git 调用先清环境**：
  #   清面 ⊇ `git rev-parse --local-env-vars` 全量 · 默认**报告档**只报不拦 · `--strict` 才是阻断档 ·
  #   本笔**不挂门** ⇒ 不在 `add_step` 里，理由逐字写在本数组同段与本件件头）＋同件说明书 `.md`。
  # 为什么排它：件头把判据来源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`，且逐条带私有编号
  #   （`W-43` / `R-07`）⇒ 让它跟着公开面走等于把「哪些别写」的答案**连同判据一起**发出去
  #   （同门㉝ / 漂移锚 / 命令名抽取器 / 成对闸那几条 · D3 口径）⇒ 与同族同规：**不进产出树**。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**本条净增 2 条 · 无删行**（不替上一批的计数改写 ✗）。
  # ── 2026-09-24（**波12 · 序77** · 组3 §一 序33 `Q-036` · **三处同批登记**）──
  #   `scripts/gates/check-gap-ledger-face.py`（**两套手写缺口账的表头 / 状态值域闭集 ↔ 现读对拍**：
  #   四件账的表头逐字句与状态列取值必须有闭集登记 · 值域外 ⇒ rc=1 并点名 ·
  #   **已挂门**（`gates` scope · 门㉟ · `tri` 阻断 · 在默认集 · 门表 105 → 107 ·
  #   **不进快速档** —— 要读**仓外** `Zerg-docs/` 那两件账 ⇒ 别的机器上没有那棵树时必然 rc=2
  #   （缺件不给结论）⇒ 不普遍可用 · 同门㉑/㉕ 口径）。**判据 / 退码一字未改**，改的只是
  #   「挂闸的档位」这一条（现跑 rc=0 · 未豁免命中 0 ⇒ 不借「只报告」那一档）。
  #   为什么排它：件头把判据来源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`，且逐条带私有编号
  #   （`Q-036`）⇒ 让它跟着公开面走等于把「哪些别写」的答案**连同判据一起**发出去
  #   （同门㉝ / 漂移锚 / 命令名抽取器 / 成对闸那几条 · D3 口径）⇒ 与同族同规：**不进产出树**。
  # ── 2026-09-24（**波12 · 序127** · 组4 §二.4 `W-45`（`研-禁:130` `R-17` · `研-禁:133` `R-20`）·
  #   **三处同批登记**）── `scripts/gates/check-anchor-uniqueness.py`（**内容锚唯一性自检**：
  #   锚号带类型前缀 · 每条内容锚在目标件里 `grep -F` 必须**恰好命中 1 处** · 0 命中或多命中 ⇒ 必报 ·
  #   **已挂门**（`gates` scope · 门㊱ · `tri` 阻断 · 在默认集 · 门表 105 → 107 · **不进快速档** ——
  #   目标件含仓外 `@docs/` 档 ⇒ 同门㉟ 口径）。**判据 / 退码一字未改**，改的只是「挂闸的档位」这一条。
  #   为什么排它：同上一段（判据来源与逐字引文全在仓外 `Zerg-docs/` · 私有编号 `W-45`/`R-17`/`R-20`）。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**本条净增 2 条 · 无删行**（不替上一批的计数改写 ✗）。
  # ── 2026-09-24（**波13 · 序82** · 组3 §一 序48 `Q-066` · **三处同批登记**）──
  #   `scripts/gates/check-pending-decisions.py`（**作业单「待拍 / 已拍」的闭集值域 + 条数**：
  #   值域 ∈ `已拍`/`已入账`/`待拍` · 条数按**条命中**并与作业单逐条对拍 · 每条依据 `grep -F` 恰好 1 处 ·
  #   「行命中」只作**对照格**；**已挂门**（`gates` scope · 门㊲ · `tri` 阻断 · 在默认集 · 门表 107 → 109 ·
  #   **不进快速档** —— 要读**仓外** `Zerg-docs/` 的作业单与登记面 ⇒ 别的机器上没有那棵树时必然 rc=2
  #   （缺件不给结论）⇒ 不普遍可用 · 同门㉑/㉕/㉟/㊱ 口径）。**判据 / 退码一字未改**，改的只是「挂闸的档位」。
  #   为什么排它：件头把判据来源与逐字引文**全指向仓外** `Zerg-docs/项目文档/v2.5.12/`，且逐条带私有编号
  #   （`Q-066`）⇒ 让它跟着公开面走等于把「哪些别写」的答案**连同判据一起**发出去
  #   （同门㉝ / 漂移锚 / 命令名抽取器 / 成对闸 那几条 · D3 口径）⇒ 与同族同规：**不进产出树**。
  # ── 2026-09-24（**波13 · 序129** · 组4 §二.4 `W-47`（`研-禁:125` `R-12` 学 · `Q-010`/`Q-076`）·
  #   **三处同批登记**）── `scripts/gates/check-verdict-record.py`（**「算不算过」的机器读落点 +
  #   稳定指纹**：判据件的结论落点不许在 `/tmp`（本件自豁免 · 打印理由）· 指纹由**内容**算出
  #   （门表 `add_step` 条 + 两件基线件的规范化 JSON · **不含行号 / 排版**）· 本跑两遍现算须逐字相同 ·
  #   可比性走**显式** `--compare`（不同 ⇒ 逐字「**仓变了，结果不可比**」）；
  #   **已挂门**（`gates` scope · 门㊳ · `tri` 阻断 · 在默认集 · 门表 107 → 109 · **不进快速档** ——
  #   要读**门表自身 + 两件命令面基线件 + 状态目录**里的结论件 ⇒ 同门㉑/㉕ 口径）。
  #   **判据 / 退码一字未改**，改的只是「挂闸的档位」。为什么排它：同上一段（判据来源与逐字引文全在
  #   仓外 `Zerg-docs/` · 私有编号 `W-47`/`R-12`/`Q-010`/`Q-076`）。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**本条净增 2 条 · 无删行**（不替上一批的计数改写）。
  # 2026-09-24（**波14 · 序84** · 组3 §一 序54 `Q-073`「两张账的编号没对齐」· **三处同批登记**）：
  #   `scripts/gates/check-idspace-map.py` —— **号段映射一格**：记号在同一条号线上唯一（唯一白名单 =
  #   逐字「≥2：登记行 + 入账行」）+ 跨 ≥2 条号线重名**必登记**（同号两义 ⇒ 红）+ 三列值域 +
  #   缺件/表头缺/空转 ⇒ rc=2（不给结论）；**已挂门**：`gates` scope · 门㊴ · `tri` 阻断 · 在默认集 ·
  #   门表 109 → 111 · 不进快速档。判据绑私有面：判对象 = **仓外** `Zerg-docs/项目文档/v2.5.12/`
  #   的登记件，件头逐字引文与私有编号（`Q-073`/`N-xx`/`G-xx`）全在仓外 ⇒ 与同族同规：不进产出树。
  # 2026-09-24（**波14 · 序120** · 组4 §二.3 `W-37`（`研-归:70` `C3`/`C4`/`Q-009` · `研-归:71` `C4`/`E4`/`Q-011`）·
  #   **三处同批登记**）：`scripts/gates/check-two-pass-identity.py` —— **同一判据跑两遍 · 逐字对拍**
  #   （剥掉「运行时刻」抖动登记后 `sha256` 同值；原始两值照实打印）+ 对象口径（只对只读/已封出结论 ·
  #   可变件逐条「无可比基准」+ rc=8 · 不许给绿）；**已挂门**：`gates` scope · 门㊵ · `tri` 阻断 ·
  #   在默认集 · 门表 109 → 111 · 不进快速档。判据绑私有面（同上一段：来源与逐字引文全在仓外 `Zerg-docs/` ·
  #   私有编号 `W-37`/`Q-009`/`Q-011`）。
  #   ★ 两枚（判据件面）与 `core/cmd/zerg/cli_two_pass_identity_test.go`（CLI 面 · 同判据的另一半）同批。
  # 2026-09-24（**波15 · 序136** · 组4 §二.4 `W-54`（`研-禁:139` `R-26` · 与组3 `Q-062` 同条）·
  #   **三处同批登记**）：`scripts/gates/check-private-path-forms.py` —— **过滤 / 脱敏面形态枚举 +
  #   成对负控**（E1 出处可核 · E2 枚举齐全 · E3 覆盖或登记 · E4 实例≠形态只打不红）；**已挂门**：
  #   `gates` scope · 门㊷ · `tri` 阻断 · 在默认集 · 门表 111 → 113 · 不进快速档。判据绑私有面：
  #   形态表**逐字列着私有卷名 / 私有仓路径 / 私有项目名与代号**（判据要吃 `publish/replace-rules.tsv`
  #   的脱敏对象原文）⇒ 让它跟着公开面走 = 把「哪些别写」的答案连同判据一起发出去（同门㉝ D3 口径）。
  # ── 2026-09-24（**缺口 `Q-210`** · 账 §附录四十六 · 脚本面 · ★★★ · **三处同批登记**）──
  #   `scripts/gates/check-signature-identity.py`（**签名档三格**：G1 `Identifier` ≠ `a.out` ·
  #   G2 `flags` 不含 `adhoc` · G3 `Signature` ≠ `adhoc`；被判件 = `bin/zerg` + `bin/zerg-core` ——
  #   `Q-210` 那两条「只出一件」档顺手重编 `bin/zerg` 却不重签的产物形态，就是这一门要抓的）。
  #   **已挂门**（`gates` scope · 门㊸ · `tri` 阻断 · 在默认集 · 门表 **113 → 114** · **不进快速档**
  #   —— 要 `codesign` 与盘上重编过的 `bin/` 两件 ⇒ 非 macOS / 未重编的机器上必然 rc=2 ⇒ 同门㉑/㉔ 口径）。
  #   **判据 / 退码一字未改**，改的只是「挂闸的档位」。为什么排它：同本 scope 其余判据件（门脚本本体
  #   不进产出树 —— 判据面是本仓私有面的运维判据，公开面只讲「虫族是什么」）。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`
  #   （`public=no` · 同批登记）；漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   生效排除条数：**本条净增 1 条 · 无删行**（不替上一批的计数改写）。
  # ── 2026-09-26（**公开线 · 攒批修 第 2/3 笔**：判据的 B2「漏登记」已清零的那 25 件**同批收处置**）──
  #   ★ 上一笔已给 `scripts/公开标记.tsv` 追 25 行 `public=no`（11 只门脚本 + 14 件夹具 ⇒ 判据 B2
  #     当场 rc 1→0 · 表 195→220）。但**登记完必须同批收处置**（本文件 :180 那条铁律）：
  #     判据⑥ 只看得见**已跟踪件**（`zerg gate check check-publish-face-sync` 现读的 `git ls-files`）
  #     ⇒ 这批一入库，判据⑥ 立刻报「表说 no、链上却仍会发 25 条」（25 处「表说 no、链上仍会发」✗）。
  #   ★ 为什么排它们：全部落在 `scripts/gates/` 面 —— 门脚本本体 + 判据件夹具，与上面同族同规
  #     （「门脚本本体不进产出树」：判据是本仓私有面的运维判据，公开面只讲「虫族是什么」）。
  #   ★ 粒度（照现写法）：11 只门脚本**逐件**；14 件夹具走**目录级**一条
  #     （`scripts/gates/fixtures/approve-merge` 盘上**恰好 14 件**、且就是表判 `no` 的那 14 件
  #     ⇒ **精确覆盖 · 零误伤**；同目录下无第五个别件，也没有别处引用它当公开面）。
  #   ★ 三处同批 = 本数组 + `publish/mirror-public-lib.py`（`DROP_EXACT` 11 条 + 夹具那条在
  #     `DROP_PREFIX`）+ `scripts/公开标记.tsv`（`public=no` · 上一笔）；漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   ★ 生效排除条数：**本条净增 12 条**（11 件 + 1 目录 · 覆盖 25 件）· **无删行**（不替上一批的计数改写 ✗）。
  # ── 2026-09-26（**公开面收口 · 攒批 第 3 笔** · 两器同批收）：下面两条 = 「现不发、但必须显式排除」──
  #   ① `agent/zerg-agent`：误入库的 10MB 历史二进制（内嵌构建路径 · 被 .gitignore 忽略 ⇒ 现不在索引
  #      ⇒ 两器此刻都不发）。**镜像器 `DROP_EXACT` 早有本条、本数组却没有对应条** ⇒ 复核件
  #      `…/v2.5.13/复核-公开面读数-20260926.md` §②B 判为「**潜在格 1 处**」：哪天它再入库，白名单
  #      `agent/` 会发、而压平器无对应排除（镜像器有）⇒ 立刻变成真差异格。本笔补齐 ⇒ 两器真对齐。
  #   ② `scripts/dev/isolate-ro.sh`：`scripts/公开标记.tsv:223` 逐字判 `public=no`（B 类·开发工具 ·
  #      缺口 `GAP-20260926-20` P0：只读隔离「在别处试」的**临时实现**，正门应是 `zerg isolate-ro …`）
  #      ⇒ 不进产出树。★ 本件现读**未跟踪**（`git ls-files` 查无此件）⇒ 判据⑥（只看得见已跟踪件
  #      `zerg gate check check-publish-face-sync` 现读的 `git ls-files`）此刻暂无声；**一旦 `git add` 即报
  #      「表说 no、链上却仍会发 1 条」rc=1** ⇒ 本批在入库**之前**先收排除，不留出闸窗口。
  #   ★ 纪律：本数组与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # ── 2026-09-26（**公开面收口 · 今晚新落三只门/件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   三件现读**均未跟踪**（`git status --porcelain` = `??`）、亦无 `scripts/公开标记.tsv` 行 ⇒ 属
  #   「B2 漏登记面 + 一入库就触发判据⑥」的那批：本笔先补表（同批三行 `public=no`）＋两器排除。
  #   ① `scripts/gates/check-gap-ledger-view.py` —— **缺口账视图分离①**（三方对拍 + 体积/单行 +
  #      指纹写保护 · 缺口 `GAP-20260925-02`）：判据要吃**仓外** `Zerg-docs/项目文档/v2.5.13/` 的设计稿与
  #      `缺口总账-*.md`、本机 `<状态目录>/zerg-cli-gaps.jsonl`、本仓 `bin/zerg gap export` 现跑 ⇒ 绑私有面。
  #   ② `scripts/gates/check-marks-coverage-parity.py` —— **标记表域 ⟷ 门覆盖面域**对拍 + 入库前两器排除预警
  #      （缺口 `Q-176`）：判对象 = `scripts/公开标记.tsv` **本表自身** + 本数组与 `DROP_EXACT` 两器排除面
  #      ⇒ 判据与私有面定义绑死（同 `scripts/gates/check-public-marks.py` · D3 口径）。
  #   ③ `scripts/gates/real-gates.sh` —— **门面「真跑档」**（治 `all.sh` 默认档的假绿 · 缺口 `GAP-20260926-51`）：
  #      它的面**就是门禁面本体**（逐门自检 rc / 真跑 rc 两列 + 内嵌 20 只「不在真跑面」名册，逐条带
  #      `~/.zerg/state` 一类私有落点）⇒ 与 `all.sh` / `gate-report.py` 同族（门脚本本体不进产出树）。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 3 条 · 无删行**。
  # ── 2026-09-26（**公开面收口 · 攒批第 4 笔 · 收 B2 剩余 2 件** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   两件现读**均未跟踪**（`git status --porcelain` = `??`）、亦无 `scripts/公开标记.tsv` 行 ⇒ 属
  #   「B2 漏登记面（缺口 `GAP-20260926-104`：三只新门收口笔实测 B2 5→2，剩这 2 件）+ 一入库即触发
  #   判据⑥」的那批：本笔先补表（同批两行 `public=no`）＋两器排除。两件**同族先例逐字比过**：
  #   已全数 `no` 的 `scripts/docs/` 6 件与 `scripts/gates/` 亲兄弟 `check-token-argv.py`（表第 205 行）。
  #   ① `scripts/docs/gen-gap-ledger.py` —— **结转账生成件的落盘面**（设计稿 v1.3 §0 第 ③ 序 · 缺口
  #      `GAP-20260926-98`）：内容 = 本仓 `bin/zerg gap export` 现跑 stdout 逐字节照落，落点名现读派生自
  #      **仓外** `Zerg-docs/`（兄弟目录 + `项目文档/*` 版本线）⇒ 判据源头与落点两处都绑私有面。
  #   ② `scripts/gates/check-password-argv.py` —— **口令三面**口径（明文不入 argv · 档权限/环境入口处置 · 正控）：
  #      病象逐字引**仓外** `Zerg-docs/项目文档/v2.5.12/缺口总账-20260923.md`，判红面点名 `gateway/deploy_x3.sh` /
  #      `gateway/deploy_mini.sh` / `gateway/deploy/transfer_mini_*.sh` **四件私有部署件**（本数组上方已排）
  #      ⇒ 与亲兄弟 `scripts/gates/check-token-argv.py` 同族同规（同样「病象引仓外缺口总账 ⇒ 不开源」）。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # ★ 2026-10-08（退役续批4-20261008 · GAP-20261001-13）：`scripts/docs/gen-gap-ledger.py` 已登记退场
  #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/gen_gap_ledger.go` 在盘 ＋ inproc 键 `gen-gap-ledger`）⇒ 盘上无此件、
  #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ── 2026-09-28（**公开面收口 · 9/28 新落两件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   两件现读**均未跟踪**（`git status --porcelain` = `??`）、`scripts/公开标记.tsv` 两行曾逐字判
  #   `public=no`（B 类）—— ★ 该两行已随两件退场摘除（`atomic-write.sh` 2026-10-09 / `check-outrepo-dead-refs.py`
  #   2026-10-08 · 现表无此行；判据迁 `core/cmd/zerg/atomic_write.go` / `check_outrepo_dead_refs.go`）
  #   ⇒ 属「一入库即触发 check-publish-face-sync.py 判据⑥（表说 no、链上照发）」的那批：
  #   本笔**在入库之前**先收两器排除，不留出闸窗口。
  #   ① `scripts/dev/atomic-write.sh` —— 开发侧换件正门工具（原子写 + 历史留档 + 写前预校 · 缺口
  #      `GAP-20260926-94`）：真写目标件、真落留档 ⇒ 会写盘的工具不该当只读体检步跑（与
  #      `scripts/dev/isolate-ro.sh` 同族 · 判 `no`）。
  #   ② `scripts/docs/check-outrepo-dead-refs.py` —— 仓外技能库死指针只读检查（缺口 `GAP-20260926-48`
  #      · P1）：语料在**仓外**本机助手技能库 ⇒ 接进步骤表会让没有这棵树的机器每次提交恒红（与
  #      `scripts/docs/` 域同规 · 判 `no`）。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # ★ 2026-10-08（退役批7-20261008 · GAP-20260926-48 · DEV-1998）：`scripts/docs/check-outrepo-dead-refs.py` 已登记退场（retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_outrepo_dead_refs.go` 在盘 ＋ inproc 键 `check-outrepo-dead-refs`）⇒ 盘上无此件、本条成空指 ⇒ **摘行**；两器同批（`EXCLUDES` 与镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ★ 2026-10-08（退场批9-20261008 · GAP-20260926-94）：`scripts/dev/writer-lock.sh` 已登记退场
  #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/writer_lock.go` 在盘 ＋ inproc 键 `writer-lock`）⇒ 盘上无此件、
  #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ── 2026-09-28（**公开面收口 · 9/28 新落第四件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   本件现读**未跟踪**（`git status --porcelain` = `??`）、`scripts/公开标记.tsv` 曾逐字判
  #   `public=no`（B 类）—— ★ 该行随本件 2026-10-07 退场一并摘除（现表无此行；判据已迁 `core/cmd/zerg/check_writer_guard.go` ·
  #   inproc 键 `check-writer-guard`）⇒ 属「一入库即触发 check-publish-face-sync.py 判据⑥（表说 no、链上照发）」的那批：
  #   本笔**在入库之前**先收两器排除，不留出闸窗口。
  #   ③ `scripts/gates/check-writer-guard.py` —— 写者守卫旁路探测器（缺口 `GAP-20260926-94` 施工清单
  #      第 5 件）：判据面 = 本仓 `scripts/dev/atomic-write.sh` / `scripts/dev/writer-lock.sh` 两道
  #      换件正门的**旁路面**（逐条点名 `scripts/gates/*` 私有门脚本的写法），与亲兄弟
  #      `scripts/gates/check-token-argv.py` 同族同规（同样「判据绑门禁面本体 ⇒ 不开源」· 判 `no`）。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 1 条 · 无删行**。
  # ── 2026-09-28（**公开面收口 · 批1 第五片 · 门75 同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   本件现读**未跟踪**（`git status --porcelain` = `??`）、`scripts/公开标记.tsv` 曾逐字判
  #   `public=no`（B 类）—— ★ 该行随本件 2026-10-07 退场一并摘除（现表无此行；判据已迁 `core/cmd/zerg/check_gap_axis_reconcile.go` ·
  #   inproc 键 `check-gap-axis-reconcile`）⇒ 属「一入库即触发 `check-publish-face-sync.py` 判据⑥（表说 no、链上照发）」的那批：
  #   本笔**在入库之前**先收两器排除，不留出闸窗口。判 `no` 的理由（判据面绑私有落点 · 与同族先例逐条比过）：
  #   ① `scripts/gates/check-gap-axis-reconcile.py` —— **缺口账两轴对账门**（批1 第五片 · 门75 · 判据五条：
  #      件面/模块面 桶和等式 + 桶名形制 + 覆盖率报告 + 件面现读存在性 + 轴间一致性）：判据**绑本机状态目录**
  #      （缺口账真源 `$ZERG_STATE_DIR` / `~/.zerg/state/zerg-cli-gaps.jsonl`）—— 与 `scripts/gates/check-gap-ledger-view.py`
  #      （本数组上方已排 · 吃同一份状态目录 · 缺口 `GAP-20260925-02`）**同族同规**；另两面也取自**本机现读**：
  #      现存 `core/cmd/zerg/family_gap.go` 的口径锚点（己 的真源）+ 仓根现跑 `git ls-files`（戊 的取数口）
  #      ⇒ 判据面绑私有落点、且「账本不在盘 / 取数面拿不到」是常态（判 `no`）。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 1 条 · 无删行**。
  # ── 2026-09-29（**公开面收口 · 今晚新落同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   本件现读**已跟踪**（`git ls-files` 命中）且两侧皆缺 ⇒ 属「一跑即触发 `check-publish-face-sync.py`
  #   判据⑥（表说 no、链上却仍会发 1 条）rc=1」的那批（门57 R2-a 现读点名的就是它）：
  #   本笔先收两器排除，不留出闸窗口。`scripts/公开标记.tsv:112` 已逐字判 `public=no`（B 类·门禁判据件）。
  #   ① `scripts/gates/repo-diffstat-check.py` —— **仓 diffstat 三格判据体**（`原始 diff` / `增` / `减`
  #      三格齐 · 与正门 `zerg repo diffstat` 同一套判据 · 只读、一字不写输入件）：判据面 = 门禁判据件本体，
  #      与 `scripts/gates/` 亲兄弟同族同规（判据/退码/自检夹具这一整套是本仓私有面运维判据）⇒ 不进产出树（判 `no`）。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 1 条 · 无删行**。
  # ★ 2026-10-08（GAP-20261008-05 · check-retire-consistency 悬空清理）：`scripts/gates/repo-diffstat-check.py`
  #   已登记退场（retire_ledger 2026-10-08 · 薄壳委托正门 `zerg repo diffstat` · Go 半 `family_repo_diffstat.go` 在盘）
  #   ⇒ 盘上无此件、本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ── 2026-09-29（**提速第一批两新件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   两件现读**已跟踪**（`git ls-files` 命中 · 随 `73cb1437` 入库）且两侧皆缺 ⇒ 属
  #   「一入库即触发 `check-publish-face-sync.py` 判据⑥（表说 no、链上却仍会发）」的那批：
  #   本笔**在入库前**先收两器排除，不留出闸窗口。`scripts/公开标记.tsv` 两行曾逐字判
  #   `public=no`（B 类·门禁判据件）—— ★ `shard-go-test.sh` 行现仍在（`public=no` 未动）；
  #   `check-wallclock-ratchet.py` 行随本件 2026-10-07 退场已摘（判据迁 `core/cmd/zerg/check_wallclock_ratchet.go`）。
  #   ① `scripts/gates/check-wallclock-ratchet.py` —— 墙钟棘轮判据件（提速第一批件④：三档 ·
  #      只许下降 · 现测值必须现跑）：判据绑本仓提速基准账（`wallclock-baseline.json` +
  #      append-only 台账）⇒ 与 `scripts/gates/` 亲兄弟同族同规，不进产出树（判 `no`）。
  #   ② `scripts/gates/shard-go-test.sh` —— 贵步分片并发执行器（提速第一批件③：按包分片跑
  #      `go test`/`cargo test` + 并集/交集/空片机检）：判据面 = 门禁贵步怎么切 ⇒ 本仓私有面
  #      运维判据 ⇒ 不进产出树（判 `no`）。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # ── 2026-09-29（**提速第二批 · 门77 墙钟棘轮接线**「同批随动 · 两器同批」· 本数组是 `EXCLUDES` 单一真源）──
  #   起因：接线后才有了真元件 —— **基线件**与 **append-only 台账**（`scripts/gates/wallclock-baseline.json` /
  #   `scripts/gates/wallclock-audit.jsonl`），`scripts/公开标记.tsv` 同批判两行 `public=no` ⇒ 本笔**在入库前**
  #   先收两器排除，不留出闸窗口（同 717–731 那批的纪律）。为什么排它：它们承载本仓提速基准账的来路
  #   （三档 secs 现值 + 每一次 `--write` 的留痕），与同族判据件 `check-wallclock-ratchet.py` 同规 ⇒ 不进产出树。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # ── 2026-09-29（**提速第三批 · 核章档（第四档）新件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   本件现读**未跟踪**（`git status --porcelain` = `??`）、`scripts/公开标记.tsv` 同批一行 `public=no`（B 类）
  #   ⇒ 属「一入库即触发 `check-publish-face-sync.py` 判据⑥（表说 no、链上照发）」的那批：本笔**在入库前**
  #   先收两器排除，不留出闸窗口（同 717–740 那批的纪律）。为什么排它：`seal-ledger.py` 是核章档（第四档）的
  #   判据件 —— 判据绑本仓门跑产物（results.tsv + freshness.json）与章账链（提速基准账同族）⇒ 不进产出树。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 1 条 · 无删行**。
  # ── 2026-09-30（**第三批 甲④ 两新件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   两件现读**未跟踪**（`git status --porcelain` = `??`）、`scripts/公开标记.tsv` 同批两行 `public=no`
  #   （B 类·门禁判据件）⇒ 属「一入库即触发 `check-publish-face-sync.py` 判据⑥（表说 no、链上照发）」
  #   的那批：本笔**在入库前**先收两器排除，不留出闸窗口（同 717–748 那批的纪律）。
  #   ① `scripts/gates/check-newcmd-followup.py` —— 新命令随动总账（只读聚合门 · 判据 = 冻结 path 全集
  #      ⟷ 五处登记面）⇒ 与 `scripts/gates/` 亲兄弟同族同规，不进产出树（判 `no`）。
  #   ② `scripts/gates/newcmd-paths-baseline.json` —— 上件冻结的 **path 全集**基线（含私有命令树逐条
  #      path）⇒ 与 `scripts/gates/` 域同规，不进产出树（判 `no`）。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # ── 2026-09-30（**提速第二批 甲①②③ 三新件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   三件现读**均未跟踪**（`git status --porcelain` = `??`）、`scripts/公开标记.tsv` 同批三行 `public=no`
  #   （B 类·门禁侧工具件）⇒ 属「一入库即触发 `check-publish-face-sync.py` 判据⑥（表说 no、链上照发）」
  #   的那批：本笔**在入库前**先收两器排除，不留出闸窗口（同 717–760 那批的纪律）。
  #   ① `scripts/gates/affected-steps.py` —— 受影响步选择（提速第二批 甲① · 只报告档）：不判红绿、一字不写盘、
  #      不进产出树 ⇒ 与 `scripts/gates` 域同规（门禁侧工具不进公开面 · 判据绑本仓步骤表现读件）。
  #   ② `scripts/gates/input-fingerprint.py` —— 输入指纹缓存（甲② · 仅 daily/medium · seal/stamp 禁用）：
  #      「跳过」这件事的**留痕实现体**，与 `scripts/dev/atomic-write.sh` 一族同规（写侧/工具侧件永远不该进步骤表）。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # ── 2026-09-30（**核章档章账换落点 · N6 修 + 两器排除同批收** · 本数组是 `EXCLUDES` 单一真源）──
  #   章账落点由 `scripts/gates/seal-ledger.jsonl` 改为 **`scripts/gates/seal/ledger.jsonl`**：
  #   原路径与判据件 `scripts/gates/seal-ledger.py` **同目录同基名、扩展名不同** ⇒ 撞命名规则 ⑥
  #   （`check-doc-name.py` 的 N6，`docs: name --scope repo` 那一步的唯一红）⇒ 挪一层子目录消解，
  #   名字语义保留。`scripts/公开标记.tsv` 同批改指新路径（`public=no` · B 类）⇒ 本笔**在入库前**
  #   先收两器排除，不留出闸窗口（同 717–775 那批的纪律）。为什么排它：append-only 章账只承载
  #   本仓门跑产物来路，与同族判据件 `seal-ledger.py` 同规 ⇒ 不进产出树。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 1 条 · 无删行**。
  # ── 2026-10-01（**提速第二批 甲① 受影响面选择器 · 第 0 刀 两新件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   两件现读**均未跟踪**（`git status --porcelain` = `??`）、`scripts/公开标记.tsv` 同批两行 `public=no`
  #   （B 类·门禁侧工具/数据件 · 第 249/250 行）⇒ 属「一入库即触发 `check-publish-face-sync.py` 判据⑥
  #   （表说 no、链上照发）」的那批：本笔**在入库前**先收两器排除，不留出闸窗口（同 761–785 那批的纪律）。
  #   ① `scripts/gates/affected-map.json` —— 受影响面选择器（甲① · 第 0 刀）的**声明真源**（schema
  #      `affected-map/1`）：件→步/面 映射表，由同族机检件 `--emit` 现读生成（真源绑本仓步骤表 +
  #      门覆盖面配置）· ✗ 手敲 ⇒ 与同族 `scripts/gates/affected-steps.py` 同规（门禁侧数据件不进公开面 ·
  #      判据①：公开 CI 不跑它）。
  #   ② `scripts/gates/check-affected-map.py` —— 上件的**双向差集机检件**（fail-closed · `--emit`/`--check`/
  #      `--self-test` 三选一）：只读常跑判据，真源绑本仓步骤表与门覆盖面配置现读件 ⇒ 与 `scripts/gates` 域同规。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # ── 2026-10-01（**M1 批A · 判据注册表族三新件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   三件现读**均未跟踪**（`git status --porcelain` = `??`）、`scripts/公开标记.tsv` 同批三行 `public=no`
  #   （B 类·门禁判据/数据件）⇒ 属「一入库即触发 `check-publish-face-sync.py` 判据⑥（表说 no、链上照发）」
  #   的那批：本笔**在入库前**先收两器排除，不留出闸窗口（同 786–799 那批的纪律）。
  #   ① `scripts/gates/judge-registry.json` —— M1 判据注册表真源（schema `judge-registry/1` · 由同族机检件
  #      `--emit` 现读生成 · ✗ 手敲）⇒ 与同族 `affected-map.json` 同规（门禁侧数据件不进公开面）。
  #   ② `scripts/gates/check-judge-registry.py` —— 上件的双向差集机检件（M1-05 · fail-closed · `--emit`/
  #      `--check`/`--self-test` 三选一）：真源绑本仓 `scripts/` 现读件 ⇒ 与 `scripts/gates` 域同规。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # ── 2026-10-01（**M1 批1 · 件级锁 ＋ 台账读侧 两新件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   两件现读**均未跟踪**、`scripts/公开标记.tsv` 同批两行 `public=no`（B 类·门禁判据件）⇒ 属「一入库即触发
  #   `check-publish-face-sync.py` 判据⑥（表说 no、链上照发）」的那批：本笔**在入库前**先收两器排除，不留出闸窗口。
  #   ① `scripts/gates/judge-lock.py` —— M1-09 判据件级互斥锁 ＋ 槽池取槽（只读常跑判据 · `--self-test`）
  #   ② `scripts/gates/check-judge-ledger.py` —— M1-08 读侧：判据运行台账六字段 + append-only 对拍（fail-closed）
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**；本笔**净增 2 条 · 无删行**。
  # ── 2026-10-02（**M2 主体入库随动件同批收** · 两器同批 · 本数组是 `EXCLUDES` 单一真源）──
  #   随 `d2201183` 同落 `scripts/gates/` 且表判 `public=no` 的**三件**（`scripts/公开标记.tsv` 里
  #   `judge-run-ledger.jsonl` / `gate-check-write-tools.json` 两行的 `public=no` —— ★ 原写「第 251/263/264 行」
  #   已随表重排漂出界（表 224 行），改「引件不引行」）
  #   此前两器均漏收 ⇒ `check-publish-face-sync.py` 判据⑥ 现读 rc=1（「表说 no、链上却仍会发 3 条」）⇒
  #   本笔补两器排除，不留出闸窗口。为什么排它们：
  #   ① `scripts/gates/judge-run-ledger.jsonl` —— M1-08 读侧判据件的**运行台账真源**（append-only · 一行 = 一次
  #      转发；六字段 `raw_rc`/`detail`/`sha256`/`head`/`judge_resolved`/`dry_run`）⇒ 与同族 append-only 台账
  #      `baseline-audit.jsonl` / `wallclock-audit.jsonl` / `seal/ledger.jsonl` 同规：本仓私有运维账不进公开面。
  #   ② `scripts/gates/gate-check-write-tools.json` —— 门禁侧**分类台账**（schema `gate-check-write-tools/1` ·
  #      `items` 逐件 file/class/level/target，由 `check-writer-guard.py` 的 G0/G1 双向差集机检）⇒ 与同族数据件
  #      `judge-registry.json` / `affected-map.json` 同规：门禁侧数据件不进公开面。
  #   ★ 纪律：与 `publish/mirror-public-lib.py` 的 `DROP_EXACT` **逐条一致**（漂移由
  #     `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住）；本笔**净增 2 条 · 无删行**。
  # 2026-10-03 门⑦/门57 R2-a/B9 判据⑥/门⑳ S5 同根：取证靶 judge-targets.sh（.sh 门面）此前只在
  #   `公开标记.tsv` 判 no，两器排除表与 git-needs 名单均漏 ⇒ 镜像器仍会发它进产出树。
  #   照处置取「收进 EXCLUDES + DROP_EXACT」（**不许改判据凑绿 ✗**）。净增 1 条 · 无删行。
  # ★ 2026-10-08（退役续批-20261008 · GAP-20260927-102）：`scripts/gates/check-selfcount.py` 已登记退场
  #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_selfcount.go` 在盘 ＋ inproc 键 `check-selfcount`）⇒ 盘上无此件、
  #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # 2026-10-04（缺口 `GAP-20260927-197` · 门93 dev-targets 静态断言接线 · `scripts/公开标记.tsv` 判 no）——
  #   表判 no 的件逐条收进本数组（B8 单一真源）⇔ 镜像器 `DROP_EXACT` 同批。照处置取「收进 EXCLUDES +
  #   DROP_EXACT」（**不许**放宽判据凑绿 ✗）。净增 1 条 · 无删行。
  # 2026-10-04（随动批 · 门94/门95/门96 三判据件接线 · `scripts/公开标记.tsv` 判 no）——
  #   表判 no 的件逐条收进本数组（B8 单一真源）⇔ 镜像器 `DROP_EXACT` 同批。照处置取「收进 EXCLUDES +
  #   DROP_EXACT」（**不许**放宽判据凑绿 ✗）。净增 1 条 · 无删行。
  # ── 2026-10-05（GAP-20261005-31 新件门落地 · **三处同批登记**）──
  #   `scripts/gates/check-stale-frozen.py`（冻结件 stale 报告：只读 · 只报告不进退码 · 默认 rc=0；
  #   把盘上「冻结件」（judge-registry 缓存键 / affected-map 指纹 / cli-contract 计数 / help 面
  #   lines·bytes / 公开标记表 / SH_GATES 清册 / DEV_EDIT_SHA256）的冻结值 vs 现读 ＋ 刷新正门逐条印出）。
  # 为什么排它：件头把判据出处逐条指向**私有面**（缺口号 `GAP-20261005-31`），且判据件本体不进产出树
  #   （同目录 accept-no-probe* / 门110/门111 那批同规 · D3 口径）⇒ 与同族同规：**不进产出树**。
  # 三处 = 本数组 + `publish/mirror-public-lib.py` 的 `DROP_EXACT` + `scripts/公开标记.tsv`（`public=no` ·
  #   同批登记）；漂移由 `scripts/gates/check-publish-face-sync.py` 判据①/⑥ 秒级兜住。
  #   ★ 本数组是 B8 声明的**单一真源**；本段与镜像器 `DROP_EXACT` **逐条一致**。生效排除条数：**本条净增 1 条 · 无删行**。
  # ── 2026-10-05（新件 `scripts/gates/check-verify-cmd-real.py` 落件 · 三表同批登记）──
  #   `scripts/gates/check-verify-cmd-real.py`（「判据须能真判」门 · 缺口 `GAP-20260926-55` ·
  #   报告档首版 · 只读）：判据件本体不进产出树（表 `scripts/公开标记.tsv` 曾逐字判 `public=no` —— ★ 该行随本件 2026-10-07 退场已摘，判据迁
  #   `core/cmd/zerg/check_verify_cmd_real.go`（inproc 键 `check-verify-cmd-real`）；
  #   同族 accept-no-probe* / 门110/门111 那批同规 · D3 口径）。⇒ 本数组（B8 单一真源）与镜像器
  #   `DROP_EXACT` / `DROP_PREFIX` 逐条同步（漂移由 `check-publish-face-sync.py` 判据①/⑥ 与
  #   `check-marks-coverage-parity.py` R2 秒级兜住）。★ 净增 1 条 · 无删行。
  # ── 2026-10-07（**语言冻结门接入 · 门114 入表 · 新数据件** · 三表同批登记）──
  #   `scripts/gates/lang-freeze-baseline.json`（语言冻结门 `check-lang-freeze` 的**冻结快照** · schema
  #   `zerg-lang-freeze/1` · entries[{path,lang,bytes}] · 由同件 `--emit` 现读生成 · ✗ 手敲）—— 门禁侧
  #   数据件，本体（判据件）是 Go 件 `core/cmd/zerg/check_lang_freeze.go`（core 源码进公开树），
  #   而本快照进不了产出树（表 `scripts/公开标记.tsv` 判 `public=no`；同族 `judge-registry.json` /
  #   `affected-map.json` / `wallclock-baseline.json` 同规）。⇒ 本数组（B8 单一真源）与镜像器
  #   `DROP_EXACT` 逐条一致（漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住）。★ 净增 1 条 · 无删行。
  # ── 2026-10-08（**防波门数据件随动** · 两器三表同批登记）──
  #   `scripts/gates/py-go-pairing-drift.ratchet.json`（防波门 `check-py-go-pairing-drift` 的差集棘轮数据件 ·
  #   判据件本体 py 已于 2026-10-07 退役批 Go 化退场；Go 半 `check_py_go_pairing_drift.go:46` `pgpdRatchetRel`
  #   仍现读消费本件 ⇒ 非孤儿）⇒ 表 `scripts/公开标记.tsv:182` 判 `public=no` ⇒ 收进本数组（B8 单一真源）
  #   与镜像器 `DROP_EXACT` 逐条一致（漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住）。★ 净增 1 条 · 无删行。
  # ★ 2026-10-08（退场批10-20261008 · GAP-20261008-05）：`scripts/gates/check-retire-consistency.py` 已登记退场
  #   （retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_retire_consistency.go` 在盘 ＋ inproc 键 `check-retire-consistency`）⇒ 盘上无此件、
  #   本条成空指 ⇒ **摘行**；两器同批（镜像器 `DROP_EXACT` 同步摘除）。生效排除条数 −1。
  # ★ 2026-10-08（退场批8-20261008 · GAP-20260928-59）：`scripts/gates/check-genflag-surface.py`
  #   已登记退场（retire_ledger 2026-10-08 · Go 真搬 `core/cmd/zerg/check_genflag_surface.go` 在盘 ＋ inproc 键
  #   `check-genflag-surface`）⇒ 盘上无此件、本条成空指 ⇒ **摘行**；与 `publish/excludes.txt`（真源）及镜像器 `DROP_EXACT` 同批摘除。生效排除条数 −1。
  # ★ 2026-10-10（v2.5.14 出树 · Mr2109「按建议走」 · 机型族＝私有面）：两件沙箱夹具的**历史旧路径**。
  #   现役副本已迁到 `scripts/sandbox/`（本数组上方已有），但历史里旧路径未被排除，而机型族按铁律
  #   只加 BLOCK、不加替换规则 ⇒ 逐提交镜像会在旧路径上命中机型名。与新真源 `publish/excludes.txt`
  #   及镜像器**同批**登记（净增 2 条 · 无删行）。
  # ── 2026-10-11（DEV-2467 发布审计台账首版随动 · **三处同批登记** · 本数组是 B8 单一真源）──
  #   `scripts/gates/publish-audit.jsonl`（发布器 `publish/mirror-public.sh` 的 append-only **审计台账** · 十四格）——
  #   本仓发布面私有运维账，与同族 append-only 台账 `baseline-audit.jsonl` / `wallclock-audit.jsonl` /
  #   `judge-run-ledger.jsonl` / `seal/ledger.jsonl` 同规：**不进公开面**（表 `scripts/公开标记.tsv:124` 判 `public=no`；
  #   判据①：公开 CI 不跑它）。收进本数组 ＋新真源 `publish/excludes.txt` ＋镜像器 `DROP_EXACT` 同批登记；
  #   漂移由 `check-publish-face-sync.py` 判据①/⑥ 秒级兜住。★ 净增 1 条 · 无删行。
  # ── 2026-10-11（check-dryrun-semantics 说明书随动 · **三处同批登记**）──
  #   `scripts/gates/check-dryrun-semantics.md`（门⑩ 干跑语义「登记体例」说明书）—— 件头引仓外
  #   `Zerg-docs/项目文档/v2.5.12/` 与私有编号（`GAP-20261010-31`）⇒ 与门脚本本体同族：不进公开面。
  #   表 `scripts/公开标记.tsv:171` 判 `public=no`；本条与新真源 `publish/excludes.txt` ＋镜像器
  #   `DROP_EXACT` 同批登记（漂移由 check-publish-face-sync.py 判据①/⑥ 秒级兜住）。★ 净增 1 条 · 无删行。
  # ── 2026-10-11（DEV-2489 公开标记撤回 · **三处同批登记**）──
  #   `core/cmd/zerg/family_fleet_render_test.go`（family_fleet.go 的伴生回归牙）—— 门public B3 现读命中
  #   私有面 28 处（家目录一类 ＋ 内网地址一类 ＋ 机型名一类），夹具值逐字抄真名册 ⇒ 触私有面；
  #   `_test.go` 不是 `go build ./...` 的输入 ⇒ 不进公开面（表 `scripts/公开标记.tsv:174` 判 `public=no`；
  #   与同族先例 `scripts/sandbox-probes/README.md` 同规）。本条与新真源 `publish/excludes.txt` ＋
  #   镜像器 `DROP_EXACT` 同批登记（漂移由 check-publish-face-sync.py 判据①/⑥ 秒级兜住）。★ 净增 1 条 · 无删行。
  # ── 2026-10-15（F48 清账 · 门57/public B2「漏登记」收口 · **三处同批登记**）──
  #   `scripts/gates/fast-excluded.txt`（快档「声明位」台账 · 门 `check-step-switch` 的「档位反向差集」
  #   断言的显式声明面）—— 判据真身 = Go 件 `core/cmd/zerg/check_step_switch.go`，本件只成册、由该门
  #   现读消费 ⇒ 本仓门禁私有运维面：**不进产出树**（表 `scripts/公开标记.tsv` 判 `public=no`；
  #   缺口 `GAP-20260927-21`）。本条与新真源 `publish/excludes.txt` ＋镜像器 `DROP_EXACT` **同批逐条
  #   一致**（漂移由 check-publish-face-sync.py 判据①/⑥ 秒级兜住）。★ 净增 1 条 · 无删行。
  # ── 2026-10-21（gap6face ＋ mkcp 合笔 · **三处同批登记** · 本数组是 B8 单一真源）──
  #   五件 = 对话评测三件（run_p0 · run_smoke · s5 注入夹具）＋ 主控看门狗两件（launchd 模板 ＋ 自愈脚本）；
  #   评测面要起模型、运维面要 launchd（本机可用 ≠ 普遍可用）⇒ 不进产出树；表 `scripts/公开标记.tsv`
  #   第 211–215 行判 public=no。本数组与新真源 `publish/excludes.txt` 逐条**同序同数**（对拍闸按序号比），
  #   与镜像器 `DROP_EXACT` 同批。★ 净增 5 条 · 无删行。
  # ── 2026-10-23（volume-ready 两件 · 与 `publish/excludes.txt` / 镜像器 `DROP_EXACT` **三处同批**）──
  #   两件 = `scripts/ops/volume-ready-exec.sh`（卷就绪等待器 · 缺口 `GAP-20261013-16` B 案）＋ 其三条
  #   自测 `volume-ready-exec.test.sh`。不进产出树的理由逐字写在新真源 `publish/excludes.txt` 同段：
  #   件内 `/Volumes/AHZ` 外置卷字面量（私有面）＋ 本机 launchd 运维面 ＋ 非 `go build ./...` 输入、
  #   无 add_step 收它。表 `scripts/公开标记.tsv` 第 231–232 行判 `public=no`。★ 净增 2 条 · 无删行。
  # ── 2026-10-23（门133/134 三件数据/说明书 · 与 `publish/excludes.txt` / 镜像器 `DROP_EXACT` **三处同批**）──
  #   表 `scripts/公开标记.tsv` 第 33/38/39 行判 `public=no`：门133 的销版必清清单白名单数据件、
  #   门134 的说明书与入参清单 —— 均绑本机状态目录 / 仓外文档根，公开 CI 无从复现 ⇒ 不进产出树。
  # ★ 2026-10-27（对拍闸漂移 ＋ 两新件 · 新表 `publish/excludes.txt` 有、旧数组缺 3 条）：
  #   ① 历史漂移：59MB gitignored 构建产物，早已在私有面排除但仍留在新表；
  #   ② `scripts/nightly-gate.sh`（T-05 夜间全量门）· `scripts/checks/determinism-lint.sh`
  #      （T-09 确定性体检工装）—— 表 `scripts/公开标记.tsv` 第 247/248 行判 `public=no`。
  #   ★ 必须**件级**落条目（✗ 不写目录 `scripts/checks`）：本节与 `publish/excludes.txt`
  #     **逐位比顺序**（对拍闸按索引逐条比 ⇒ 顺序/条数任一不等即 rc=2），且镜像器 `DROP_EXACT`
  #     是精确匹配、门76 面⑤ 亦按件名逐件比对 ⇒ 目录条目排不掉子件（实测红）。
  # ★ 2026-10-29（B16 D4 收口 · 与真源 `publish/excludes.txt` 末条 / 镜像器 `DROP_EXACT` **三处同批**）：
  #   `scripts/nightly-gate.README.md` —— `scripts/nightly-gate.sh` 的说明书（同族同档；表
  #   `scripts/公开标记.tsv` 第 249 行判 `public=no`）。逐字写本机布局 ⇒ 不进产出树。
  #   ★ 本节与 `publish/excludes.txt` **逐位比顺序** ⇒ 只能追加在**末位**（= 新表末条），
  #     不得插在 `nightly-gate.sh` 之后（索引会整体错位 ⇒ 对拍闸 rc=2）。
  # 2026-12-07（Q5/failures 族）：命令面实现件，公开标记=no ⇒ 两器同批收进排除（不进产出树）
  # 2026-12-08（判据⑥）：表说 no、镜像器仍发 10 件 ⇒ 两器同批收进排除
  "tools/ocr/venv"
  "gateway/fleet.yaml"
  "gateway/tasks.md"
  "gateway/deploy_x3.sh"
  "gateway/deploy_mini.sh"
  "gateway/build-apps.sh"
  "gateway/deploy"
  "scripts/gates/git-needs.tsv"
  "scripts/gates/overlay-guard.sh"
  "scripts/docs/inplace-window.py"
  "scripts/build/publish-public.sh"
  "scripts/build/publish-snapshot-self-test.py"
  "scripts/build/publish-preflight.sh"
  "scripts/公开标记.tsv"
  "scripts/exportnames/go.mod"
  "scripts/exportnames/main.go"
  "scripts/sandbox-probes/README.md"
  "scripts/sandbox-probes/conn_jit.py"
  "scripts/sandbox-probes/evidence-gate-and-watchdog.txt"
  "scripts/sandbox-probes/evidence-linux-bwrap.txt"
  "scripts/sandbox-probes/evidence-two-states-wall.txt"
  "scripts/sandbox-probes/evidence-two-states.txt"
  "scripts/sandbox-probes/jitprobe.py"
  "scripts/sandbox-probes/lx2-linux.py"
  "scripts/sandbox-probes/miniprobe.py"
  "scripts/sandbox-probes/negctl-two-states.sh"
  "scripts/sandbox-probes/pA.sb"
  "scripts/sandbox-probes/pD.sb"
  "scripts/sandbox-probes/pE.sb"
  "scripts/sandbox-probes/pF.sb"
  "scripts/sandbox-probes/pJ.sb"
  "scripts/sandbox-probes/verify-two-states.py"
  "scripts/sandbox-probes/writeout-probe.py"
  "core/cmd/compressor_demo/main.go"
  "scripts/build/test-publish-parity.sh"
  "scripts/build/zerg-upgrade.sh"
  "scripts/calib/calib-local-model.sh"
  "scripts/calib/calib-task-budget.py"
  "scripts/calib/calib-x3-model.sh"
  "scripts/docs/doc-freshness.config.json"
  "scripts/docs/edit-assert"
  "scripts/docs/edit-assert-rule-template.yml"
  "scripts/docs/edit-assert.md"
  "scripts/evals/v24_full_test.py"
  "scripts/evals/_archive/v25_agent_tasks.py"
  "scripts/evals/_archive/v25_benchmark.py"
  "scripts/evals/_archive/v25_complex_tasks.py"
  "scripts/evals/_archive/v25_eval_task.py"
  "scripts/evals/_archive/v25_full_test.py"
  "scripts/evals/_archive/v25_m1_accept.py"
  "scripts/evals/_archive/v25_more_classes.py"
  "scripts/evals/_archive/v25_more_tasks.py"
  "scripts/evals/_archive/v25_ornith_tasks.py"
  "scripts/evals/_archive/v25_real10.py"
  "scripts/evals/_archive/v25_real10_v2.py"
  "scripts/evals/_archive/v25_real_tasks.py"
  "scripts/evals/_archive/v25_realproj.py"
  "scripts/evals/_archive/v25_research.py"
  "scripts/gates/accept-no-probe-selftest.sh"
  "scripts/gates/accept-no-probe.sh"
  "scripts/gates/keep-marks-registry.json"
  "core/internal/contract/trustroot-audit-copy"
  "core/internal/contract/trustroot-audit-copy/operator.pub"
  "core/internal/contract/trustroot-audit-copy/README.md"
  "scripts/gates/check-dangling-refs.md"
  "scripts/gates/check-doc-freshness.md"
  "scripts/gates/check-doc-meta.md"
  "scripts/gates/check-doc-name.md"
  "scripts/gates/check-gate-bootstrap.sh"
  "scripts/gates/check-gate-coverage.md"
  "scripts/gates/check-version-sources.md"
  "scripts/gates/check-wired-scripts.md"
  "scripts/gates/cli-contract-baseline.json"
  "scripts/gates/dangling-refs-registry.json"
  "scripts/gates/doc-cmds-baseline.json"
  "scripts/gates/gate-coverage.config.json"
  "scripts/gates/mutate-scan"
  "scripts/gates/mutate-scan.md"
  "scripts/gates/precommit-gates.md"
  "scripts/gates/precommit-gates.sh"
  "scripts/gates/probe-build-all-wall-wiring.sh"
  "scripts/gates/redaction-probes.sh"
  "scripts/gates/slice-probes.json"
  "scripts/gates/two-states-gate-mutate.py"
  "scripts/gates/check-upgrade-local-source.sh"
  "scripts/gates/check-agentd-unit-default.sh"
  "scripts/gates/check-build-cocoon-optin.sh"
  "scripts/sandbox/test-fleet-sandbox.sh"
  "scripts/sandbox/test-relay-sandbox.sh"
  "scripts/sandbox/test-setup-sandbox.sh"
  "scripts/sandbox/test-update-sandbox.sh"
  "scripts/svc/fleet-relay.sh"
  "scripts/wall/two-states-wall-evidence.py"
  "scripts/wall/wall-bridge-mutate.py"
  "scripts/wall/wall-macos-evidence.py"
  "scripts/wall/wall-macos-mutate.py"
  "scripts/gates/baseline-audit.jsonl"
  "scripts/gates/check-git-env-hygiene.md"
  "scripts/gates/all.sh"
  "scripts/gates/mutation-smoke.sh"
  "scripts/gates/fixtures/approve-merge"
  "agent/zerg-agent"
  "scripts/gates/real-gates.sh"
  "scripts/gates/shard-go-test.sh"
  "scripts/gates/wallclock-baseline.json"
  "scripts/gates/wallclock-audit.jsonl"
  "scripts/gates/newcmd-paths-baseline.json"
  "scripts/gates/seal/ledger.jsonl"
  "scripts/gates/affected-map.json"
  "scripts/gates/judge-registry.json"
  "scripts/gates/judge-adoption.json"
  "scripts/gates/judge-run-ledger.jsonl"
  "scripts/gates/gate-check-write-tools.json"
  "scripts/gates/judge-targets.sh"
  "scripts/gates/lang-freeze-baseline.json"
  "scripts/gates/py-go-pairing-drift.ratchet.json"
  "scripts/test-fleet-sandbox.sh"
  "scripts/test-relay-sandbox.sh"
  "scripts/gates/publish-audit.jsonl"
  "scripts/gates/check-dryrun-semantics.md"
  "core/cmd/zerg/family_fleet_render_test.go"
  "scripts/gates/fast-excluded.txt"
  "scripts/chat-eval/run_p0.py"
  "scripts/chat-eval/run_smoke.py"
  "scripts/chat-eval/fixtures/injected-gaps.jsonl"
  "scripts/ops/core-watchdog.sh"
  "scripts/ops/com.zerg.watchdog.plist"
  "scripts/ops/volume-ready-exec.sh"
  "scripts/ops/volume-ready-exec.test.sh"
  "scripts/gates/bucket-zero-close.json"
  "scripts/gates/check-doc-number-live.md"
  "scripts/gates/doc-number-live.config.json"
  "core/cmd/zerg/zerg"
  "scripts/nightly-gate.sh"
  "scripts/checks/determinism-lint.sh"
  "scripts/nightly-gate.README.md"
  "scripts/gates/py-residue-baseline.json"
  "scripts/gates/affected-map-baseline.json"
  "scripts/checks/determinism-violations.tsv"
  "core/cmd/zerg/egg_logs_test.go"
  "scripts/evals/intent_find_eval.py"
  "scripts/build/cmd/zerg-build-all/cocoons_test.go"
  "scripts/gates/plan-bindings.json"
  "scripts/gates/check-gap-pool-private.md"
  "scripts/diag/chat-metrics.py"
  "scripts/gates/refresh-docs.sh"
  "scripts/gates/refresh-docs-selftest.sh"
  "core/cmd/zerg/family_fs_push.go"
  "core/cmd/zerg/family_fs_pull.go"
  "core/cmd/zerg/family_fs_gc.go"
  "core/cmd/zerg/family_failures.go"
  "core/cmd/zerg/family_route_lock.go"
  "core/cmd/zerg/family_task_setmodel.go"
  "scripts/gates/check-agent-unit.sh"
  "scripts/gates/check-audit-append-only.md"
  "scripts/gates/check-audit-append-only.py"
  "scripts/gates/check-audit-disk-match.md"
  "scripts/gates/check-audit-disk-match.py"
  "scripts/gates/zero-step-scripts.json"
  "scripts/ops-tools/failures-negctl.sh"
  "scripts/ops-tools/failures-zero-check.sh"
  "scripts/probe_first_token.py"
  "scripts/run_baseline.py"
  "scripts/gates/check-audit-append-only-说明.md"
  "scripts/gates/check-audit-disk-match-说明.md"

  "core/internal/redact/redact_test.go"
  "core/internal/obs/redact/summary_test.go"
  "core/internal/memgate/j6_test.go"
  "core/internal/memgate/gate_test.go"
  "core/internal/chat/redact_test.go"
  ".gitleaks.toml"
  "core/internal/obs/redact/summary.go"
  "core/cmd/zerg/task_acceptance_cmd.go"
  "core/cmd/zerg/family_core_auto.go"
  "scripts/hygiene/check-tracked-large-file.py"
  "scripts/hygiene/check-tracked-large-file-说明.md"
  "scripts/hygiene/tracked-large-allow.tsv"
  "scripts/build/sync-publish-excludes.py"
  "scripts/gates/affected-faces.json"
  "scripts/gates/check-inspection-coverage.py"
  "scripts/gates/check-inspection-card.py"
  "scripts/gates/check-inspection-run-match.py"
  "scripts/auto/gap-autotask.py"
  "scripts/auto/idea-collect-cron.sh"
  "scripts/auto/merge-state-cron.sh"
  "scripts/auto/merge-state.sh"
  "scripts/auto/outbox-print.sh"
  "scripts/auto/interface-cron.sh"
  "scripts/auto/receive-scan-cron.sh"
  "scripts/auto/inspection-fill-cron.sh"
  "scripts/auto/inspection-collect-cron.sh"
  "scripts/auto/inspect-daily-cron.sh"
  "scripts/auto/inspect.py"
  "scripts/auto/inspect-daily.py"
  "scripts/auto/idle-fill-cron.sh"
  "scripts/auto/nudge-stats.py"
  "scripts/gates/full-gate-skip.txt"
)

# 编译缓存 / 原生产物（即使被跟踪也不该出现在源码快照里）
# ★ 2026-10-08 切源（GAP-20260926-223 账[3] · 步2）：排除项改读**新真源** `publish/excludes.txt`
#   （行式：一行一路径 · `#` 开头整行跳过 · 空行跳过；命中的相对路径直接 rm）。
#   ✗ 上方旧 `EXCLUDES=(…)` 数组**一字不动**（步3 随 v2.6.0 才删；对拍闸 `--check-excludes-parity`
#   靠它当「旧数组」那侧逐条对拍）。缺表/读不到 ⇒ 上面的对拍闸已 fail-closed rc=2，此处不再纵容。
while IFS= read -r _excl || [ -n "$_excl" ]; do
  _excl="${_excl#"${_excl%%[![:space:]]*}"}"   # 去前导空白（strip）
  _excl="${_excl%"${_excl##*[![:space:]]}"}"   # 去尾随空白（strip）
  if [ -z "$_excl" ]; then continue; fi
  case "$_excl" in \#*) continue ;; esac
  rm -rf "${OUT:?}/$_excl"
done < "${REPO_ROOT}/publish/excludes.txt"
# 通用噪声（白名单递归可能带进来的）
find "$OUT" -name '*.orig' -delete
find "$OUT" -name '*.rej' -delete
find "$OUT" -name '*.bak' -delete
find "$OUT" -type f -name '*.[0-9][0-9][0-9][0-9][0-9][0-9][0-9]*' -delete 2>/dev/null || true
find "$OUT" -name '__pycache__' -type d -prune -exec rm -rf {} + 2>/dev/null || true
find "$OUT" -type f \( -name '*.pyc' -o -name '*.pyo' -o -name '*.o' -o -name '*.a' -o -name '*.so' -o -name '*.dylib' -o -name '*.class' \) -delete 2>/dev/null || true
# 发布机制自身不入公开面 —— 已于 2026-09-13（B8）**上移到上面的 EXCLUDES**（单一真源：
# 镜像器解析的也是那一份）。此处不再另留一份 rm 清单，避免两处漂移。
echo "导出文件数: $(find "$OUT" -type f | wc -l | tr -d ' ')"

say "2/6 套用发布专属文件（publish/ → 快照）"
cp -p "$REPO_ROOT/publish/LICENSE"                 "$OUT/LICENSE"
cp -p "$REPO_ROOT/publish/NOTICE"                  "$OUT/NOTICE"
cp -p "$REPO_ROOT/publish/THIRD_PARTY_LICENSES.md" "$OUT/THIRD_PARTY_LICENSES.md"
cp -p "$REPO_ROOT/publish/CONTRIBUTING.md"         "$OUT/CONTRIBUTING.md"
cp -p "$REPO_ROOT/publish/SECURITY.md"             "$OUT/SECURITY.md"
[ -f "$REPO_ROOT/.env.example" ] && cp -p "$REPO_ROOT/.env.example" "$OUT/.env.example"
cp -p "$REPO_ROOT/publish/config.example.yaml"     "$OUT/gateway/fleet.example.yaml"
[ -f "$REPO_ROOT/publish/gitleaks.toml" ] && cp -p "$REPO_ROOT/publish/gitleaks.toml" "$OUT/.gitleaks.toml"
# 用户安装/升级入口 → 仓库根 install.sh（与根启动器同级，README 直接引用）
cp -p "$REPO_ROOT/publish/install.sh" "$OUT/install.sh"
# 公开文档（C 批成果，源在 publish/docs/）
if [ -d "$REPO_ROOT/publish/docs" ]; then
  mkdir -p "$OUT/docs/design"
  for f in "$REPO_ROOT"/publish/docs/*.md; do
    [ -e "$f" ] || continue
    b="$(basename "$f")"
    case "$b" in
      README.md|README.zh-CN.md) cp -p "$f" "$OUT/$b" ;;   # README 家族放仓库根（语言切换互链）
      *)                         cp -p "$f" "$OUT/docs/$b" ;;
    esac
  done
  for f in "$REPO_ROOT"/publish/docs/design/*.md; do
    [ -e "$f" ] || continue
    cp -p "$f" "$OUT/docs/design/$(basename "$f")"
  done
  echo "  公开文档: $(find "$OUT/docs" -name '*.md' | wc -l | tr -d ' ') 篇（含 README）"
fi
mkdir -p "$OUT/.github/workflows"
cp -p "$REPO_ROOT/publish/ci/ci.yml"               "$OUT/.github/workflows/ci.yml"
cp -p "$REPO_ROOT/publish/ci/release-agent.yml"    "$OUT/.github/workflows/release-agent.yml"
mkdir -p "$OUT/docs/design"
[ -f "$OUT/docs/skills/tool-upgrade.md" ] && mv "$OUT/docs/skills/tool-upgrade.md" "$OUT/docs/design/工具升级规范.md"
# 发布专属文件本身不进快照
rm -rf "$OUT/publish"

say "3/6 快照变换（跨仓依赖解除 + 替换规则）"
# 3a. ui/Cargo.toml：彻底解除 zerg-cocoon 跨仓 path 依赖（保留同名空 feature 以消除 cfg 警告）
# 逐茧解依赖（C9 第 4 步：圆桌派 + 文档）——与 publish/mirror-public-lib.py 的 CARGO_SUBS **同一套口径**
if [ -f "$OUT/ui/Cargo.toml" ]; then
  python3 - "$OUT/ui/Cargo.toml" <<'PY'
import re, sys
p = sys.argv[1]
s = open(p, encoding="utf-8").read()
s = re.sub(r'^.*zerg-roundtable\s*=\s*\{\s*path\s*=.*$', '', s, flags=re.M)
s = re.sub(r'^.*zerg-cocoon-docs\s*=\s*\{\s*path\s*=.*$', '', s, flags=re.M)
s = re.sub(r'^\s*default\s*=\s*\[[^\]]*\]\s*$', '', s, flags=re.M)
s = re.sub(r'^\s*zerg-roundtable\s*=\s*\["dep:zerg-roundtable"\]\s*$',
           'zerg-roundtable = []  # 公开镜像：该虫茧（独立仓）不随发布——保留同名空 feature 以消除 cfg 警告', s, flags=re.M)
s = re.sub(r'^\s*zerg-cocoon-docs\s*=\s*\["dep:zerg-cocoon-docs"\]\s*$',
           'zerg-cocoon-docs = []  # 公开镜像：该虫茧（独立仓）不随发布——保留同名空 feature 以消除 cfg 警告', s, flags=re.M)
open(p, "w", encoding="utf-8").write(s)
print("  Cargo.toml: 已解除跨仓依赖")
PY
fi
# 3a-2. ui/Cargo.lock：剔除茧包条目（块 + 依赖引用 + 悬空逗号）——与镜像器的
#       publish/mirror-public-lib.py::strip_cocoon_lock_entries **同一套口径**
if [ -f "$OUT/ui/Cargo.lock" ]; then
  python3 - "$OUT/ui/Cargo.lock" <<'PY'
import re, sys
COCOON = ("zerg-roundtable", "zerg-cocoon-docs")
p = sys.argv[1]
blocks = open(p, encoding="utf-8").read().split("[[package]]")
kept = [blocks[0]]
for blk in blocks[1:]:
    head = "\n".join(blk.split("\n")[:3])
    if any(('name = "%s"' % c) in head for c in COCOON):
        continue
    lines = [ln for ln in blk.split("\n")
             if not any(re.match(r'^\s*"%s",?\s*$' % re.escape(c), ln) for c in COCOON)]
    kept.append("\n".join(lines))
open(p, "w", encoding="utf-8").write("[[package]]".join(kept))
print("  Cargo.lock: 已剔除茧包条目")
PY
fi
# 3b. 替换规则（字面 + 正则）
python3 - "$OUT" "$RULES" <<'PY'
import fnmatch, os, re, sys
out, rules_path = sys.argv[1], sys.argv[2]
rules, regex_rules, isolated = [], [], []
for ln in open(rules_path, encoding="utf-8"):
    if ln.startswith("#") or not ln.strip():
        continue
    parts = ln.rstrip("\n").split("\t")
    if len(parts) < 2:
        continue
    pat, rep = parts[0], parts[1]
    if pat == "!夹具":                       # 夹具隔离（§五 第三批）：命中 glob 的件整段跳过替换
        isolated.append(rep.strip())
        continue
    if pat.startswith("regex:"):
        regex_rules.append((re.compile(pat[6:]), rep))
    else:
        rules.append((pat, rep))
changed = 0
skipped = 0
for root, dirs, files in os.walk(out):
    dirs[:] = [d for d in dirs if d not in (".git", "target", "node_modules")]
    for fn in files:
        fp = os.path.join(root, fn)
        rel = os.path.relpath(fp, out).replace(os.sep, "/")
        if any(fnmatch.fnmatch(rel, p) for p in isolated):
            skipped += 1
            continue
        try:
            s = open(fp, encoding="utf-8").read()
        except (UnicodeDecodeError, OSError):
            continue
        o = s
        for pat, rep in rules:
            if pat in s:
                s = s.replace(pat, rep)
        for rx, rep in regex_rules:
            s = rx.sub(rep, s)
        if s != o:
            open(fp, "w", encoding="utf-8").write(s)
            changed += 1
print(f"  替换规则：改动 {changed} 个文件（字面 {len(rules)} 条 / 正则 {len(regex_rules)} 条）"
      f" · 夹具隔离 {len(isolated)} 条 glob ⇒ 跳过 {skipped} 件")
PY

say "4/6 门禁扫描（命中即中止）"
# 4.0 shell 静态检查：$VAR 后紧跟非 ASCII（中文/全角括号）→ bash 会把多字节当变量名一部分 → unbound variable。
# 这条本期真踩过两次（pack-release.sh / publish/install.sh），所以接进闸门——检查器存在但没接线 = 死链。
# ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-07 退役批）：只走 Go 半（`bin/zerg gate check check-shell-unicode-vars --check <树>`，
#   判据与 py 逐字节同）；py 半已退役 ⇒ **✗ 无 py 回退半**；Go 半缺位 ⇒ 中止导出（fail-closed，✗ 不静默放行）。
if [ -x "$REPO_ROOT/bin/zerg" ]; then
  SUV_HALF=("$REPO_ROOT/bin/zerg" gate check check-shell-unicode-vars --check "$OUT"/scripts/*.sh "$OUT"/*.sh)
else
  echo "  ❌ shell 静态检查件 Go 半缺位（py 半已退役）—— 中止导出（不给结论 ⇒ 不放行）" >&2
  exit 1
fi
if ! "${SUV_HALF[@]}"; then
  echo "❌ 脚本里有 \$VAR 后紧跟非 ASCII 的坑——修完再发（zerg gate check check-shell-unicode-vars --check <files> 可就地修）" >&2
  exit 1
fi

python3 - "$OUT" <<'PY'
import os, re, sys
out = sys.argv[1]
PATTERNS = [
    (r'x3gw-shared\w*',                 "网关令牌明文"),
    (r'21092109',                       "已知机器密码"),
    (r'/Volumes/(AHZ|BXC)',             "私有卷路径"),
    (r'/Users/ms01',                    "私有家目录"),
    # ── 私有称谓（2026-09-13 B8 修正）────────────────────────────────────────────
    # 原来的 `Mr2109` 是**误伤**：它现在是**公开身份**（GitHub 用户名，合法出现在 LICENSE/NOTICE/
    # install.sh/README/代码注释里）⇒ 当成「人物称谓」拦下会得到 963 处假阳性、dry-run 一次都跑不过。
    # 真正的私有形式是「拍板人昵称」与「助手署名」，它们至今仍残留在私有文档里（未入公开面），
    # 因此门禁必须盯着**这两者**；配套替换规则见 publish/replace-rules.tsv（同名规则把它们映射为公开身份）。
    (r'老叨',                              "私有拍板人称谓"),
    (r'脑（Hermes）|脑\(Hermes\)',          "私有助手署名"),
    (r'\b(192\.168\.\d+\.\d+|10\.0\.\d+\.\d+)\b', "内网地址（未替换）"),
    (r'ms01deMac-Studio',               "主机名"),
    (r'-----BEGIN [A-Z ]*PRIVATE KEY-----', "私钥"),
    (r'AKIA[0-9A-Z]{16}',               "AWS Access Key"),
    (r'gh[pousr]_[A-Za-z0-9]{20,}',     "GitHub Token"),
    (r'sk-[A-Za-z0-9]{20,}',            "OpenAI 风格 Key"),
]
hits = []
fixtures = []           # 「testdata/ 目录段」语境下免「二进制/编译产物」一条的件（逐件打印，判据见下）
BIG = 5 * 1024 * 1024   # 单文件 >5MB 视为异常（源码快照不该有）
for root, dirs, files in os.walk(out):
    for fn in files:
        fp = os.path.join(root, fn)
        try:
            if os.path.getsize(fp) > BIG:
                hits.append((os.path.relpath(fp, out), 0, "超大文件(>5MB，疑似二进制/资产)", f"{os.path.getsize(fp)//1024//1024}MB"))
        except OSError:
            pass
for root, dirs, files in os.walk(out):
    dirs[:] = [d for d in dirs if d not in (".git", "target", "node_modules")]
    for fn in files:
        fp = os.path.join(root, fn)
        rel = os.path.relpath(fp, out)
        ALLOWED_BINARY = (".png", ".jpg", ".jpeg", ".gif", ".ico", ".svg", ".webp",
                          ".ttf", ".otf", ".woff", ".woff2", ".pdf")
        try:
            txt = open(fp, encoding="utf-8").read()
        except UnicodeDecodeError:
            # 不可按文本解码 = 二进制/编译产物：源码快照里除白名单类型外一律视为可疑
            # ── 夹具语境（2026-09-24 加 · `Q-148`）──────────────────────────────────────────────
            #   语境边界（**逐字**）：路径里**目录段**恰为 `testdata` 的件 —— 例如
            #     `agent/internal/eggpkg/testdata/demo.egg` · `p/a/testdata/b/x.bin` ⇒ 判为**测试夹具**，
            #     **免**「二进制/编译产物」这一条。边界只到这里：
            #       · 只看**目录段**（`.../testdata/x.bin` ✓）；名字叫 `testdata` 的**文件**不算 ✗；
            #       · 自造目录名（`fixtures/` · `test-fixtures/` · `assets/` · `testdata2/`）**不在**本语境内 ⇒ 照旧命中 ✗；
            #       · 路径**不在** `testdata/` 下的二进制（含构建产物、误入库的二进制）**一律照旧命中** ✗。
            #   为什么认这一档（2026-09-24 现读取证，不是推断）：Go 约定 `testdata/` 由**工具链忽略**
            #     （`go build`/`go test` 不去编它）⇒ 该目录下的件只能是**故意入库的测试数据**，
            #     不可能是 Go 的构建产物 —— 而本检查要抓的正是「误入库的构建产物」。
            #   为什么**不能**改用「把它排除出公开面」（求证过，此路证伪）：该件
            #     `agent/internal/eggpkg/testdata/demo.egg`（163840 B · `ZEGG` 魔数 + JSON 索引）是
            #     `agent/internal/eggpkg/eggpkg_test.go` 两处用例的输入（缺件即 `t.Fatalf`），而**公开面 CI**
            #     （`publish/ci/ci.yml` 的 agent 作业）**逐包点名**跑 `go test ./internal/eggpkg/` ⇒
            #     排除它 = 公开 CI 必红（发布闸口径：CI 红不发布）；它的产出器 `scripts/x3/zerg-egg.py`
            #     本身判 `public=no`（EXCLUDES / DROP_EXACT / `公开标记.tsv` 三处同批）⇒ 公开面亦**无法**重生成它。
            #   本档之外**一字不动**：上面 PATTERNS 词表不动 · 退码不动（`hits` ⇒ `sys.exit(1)`）·
            #     「超大文件(>5MB，疑似二进制/资产)」那一条**不豁免**（夹具同样受它管）。
            segs = rel.split("/")[:-1]
            if "testdata" in segs:
                fixtures.append(rel)
            elif not rel.lower().endswith(ALLOWED_BINARY):
                hits.append((rel, 0, "二进制/编译产物（源码快照不应包含）", ""))
            continue
        except OSError:
            continue
        for i, line in enumerate(txt.splitlines(), 1):
            for rx, why in PATTERNS:
                if re.search(rx, line):
                    hits.append((rel, i, why, line.strip()[:100]))
print(f"  扫描完成：命中 {len(hits)} 处")
if fixtures:
    print(f"  夹具语境（目录段 = testdata ⇒ 免「二进制/编译产物」一条 · 其余词表/退码/超大文件那条照旧）：{len(fixtures)} 件")
    for rel in fixtures:
        print(f"      · {rel}")
for rel, i, why, sample in hits[:40]:
    print(f"    ❌ {why}  {rel}:{i}\n       {sample}")
if hits:
    sys.exit(1)
PY
# 4.1 BLOCK 内容扫描（**真源** = 镜像器 `publish/mirror-public-lib.py` 的 `_INL_BLOCK`）─────────────
# ★ 2026-10-09（两器口径对齐 · 逐面）：压平器原先只跑上面那份内联词表，**不含**镜像器 `BLOCK`
#   面（含机群机型族：低端机 x3/X3 + 迷你子端 mini1/mini2 等）⇒ 同一导出树在镜像器「命中即中止」、
#   在压平器却照常出树（两器口径不一致）。本段**不加第二份名单**（✗）、**不自造匹配器**（✗）：
#   直接从镜像器真源现读 `_INL_BLOCK`，逐文本件扫（口径同镜像器 `Assets.scan`：可 UTF-8 解码才扫），
#   命中 ⇒ 按镜像器同口径中止（rc=1 · 整批不提交；命中件与串逐条打印，串经同一脱敏 `mask`）。
#   ✗ 上面内联词表 / 替换规则 / 私有面黑名单 / gitleaks / 文件头「已弃用」标注一律不动（各自另有其段）。
if python3 - "$OUT" "$REPO_ROOT/publish/mirror-public-lib.py" <<'PY'
import importlib.util, os, re, sys
out, lib = sys.argv[1], sys.argv[2]
# 真源现读：镜像器 `Assets.scan` 吃的就是 `_INL_BLOCK`（✗ 不写第二份名单 · ✗ 不自造匹配器）
_spec = importlib.util.spec_from_file_location("mirror_public_lib", lib)
_mod = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_mod)
BLOCK = [(re.compile(rx), why) for rx, why in _mod._INL_BLOCK]   # 与镜像器同一 matcher 口径
mask = _mod._inl_mask                                            # 与镜像器同一脱敏口径
hits = []
for root, dirs, files in os.walk(out):
    dirs[:] = [d for d in dirs if d not in (".git", "target", "node_modules")]
    for fn in files:
        fp = os.path.join(root, fn)
        try:
            txt = open(fp, encoding="utf-8").read()
        except (UnicodeDecodeError, OSError):
            continue                     # 非文本件不扫（同镜像器：只扫可 UTF-8 解码者）
        for rx, why in BLOCK:
            m = rx.search(txt)
            if m:
                hits.append((os.path.relpath(fp, out), why, mask(m.group(0))))
                break
print("  BLOCK 内容扫描（真源 _INL_BLOCK · %d 条）：命中 %d 处" % (len(BLOCK), len(hits)))
for rel, why, sample in hits[:40]:
    print("    ❌ %s  %s\n       ← %s" % (why, rel, sample))
if len(hits) > 40:
    print("    …（其余 %d 处省略）" % (len(hits) - 40))
sys.exit(1 if hits else 0)
PY
then
  echo "  BLOCK 内容扫描: 通过"
else
  echo "❌ BLOCK 内容扫描命中（真源 _INL_BLOCK）—— 已中止导出（一个字节都不推，同镜像器 Q3 口径）" >&2
  exit 1
fi
# 4a. 私有面门禁（Mr2109 2026-09-13：虫族项目文档不能进仓库，那是私有的东西）
#     黑名单 = publish/private-paths.txt（可 `!` 豁免）；命中即中止，一个字节都不推。
# ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-07 退役批 · 与同批 `publish/mirror-public-lib.py` 的 Assets 内化同批）：
#   本步原先**直跑** py 判据件 `scripts/gates/check-public-tree-private.py`（带 `-f` 守卫 ⇒ 该件
#   退役后**静默跳过** = fail-open）。改法照退役批「真要跑它取数 ⇒ 调其 Go 半」——**只走 Go 半**
#   （`zerg gate check check-public-tree-private <树>`，判据与 py 逐字节同）；py 半已退役 ⇒ **✗ 无 py 回退半**；
#   **Go 半缺位 ⇒ 中止**（fail-closed，✗ 不静默放行）。
#   ★ 该 py 在下方 `EXCLUDES` 的名册条与镜像器 `DROP_EXACT` 同批下架（两器同批 —— 漂移由
#     `zerg gate check check-publish-face-sync` 判据①/⑥ 秒级兜住），随退役批一次性摘除；本批先解运行面硬耦合。
PRIV_RC=0
if [ -x "$REPO_ROOT/bin/zerg" ]; then
  "$REPO_ROOT/bin/zerg" gate check check-public-tree-private "$OUT" || PRIV_RC=$?
else
  echo "  ❌ 私有面门禁件 Go 半缺位（py 半已退役）——中止导出（不给结论 ⇒ 不放行）" >&2
  exit 1
fi
if [ "$PRIV_RC" -eq 0 ]; then
  echo "  私有面门禁: 通过"
else
  echo "  ❌ 公开树出现私有面路径 / 门取不到结论（rc=${PRIV_RC}）——已中止导出（一个字节都不推）" >&2
  exit 1
fi
if command -v gitleaks >/dev/null 2>&1; then
  echo "  → 追加 gitleaks 通用密钥扫描"
  if [ -f "$OUT/.gitleaks.toml" ]; then
    ( cd "$OUT" && gitleaks detect --no-git --redact -v -c .gitleaks.toml ) || { echo "❌ gitleaks 命中——中止发布" >&2; exit 1; }
  else
    ( cd "$OUT" && gitleaks detect --no-git --redact -v ) || { echo "❌ gitleaks 命中——中止发布" >&2; exit 1; }
  fi
else
  echo "  （未安装 gitleaks——跳过通用密钥扫描；brew install gitleaks 可启用）"
fi

if [ "$DRY_RUN" = "1" ]; then
  say "dry-run：完成导出/变换/扫描，停在 git 之前。目录：$OUT"
  exit 0
fi

# 4b. 文档双语门禁（配对完整 / 标题结构对齐 / 链接有效 / 源声明）
# ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-07 退役批 · 与 publish/mirror-public.sh 同型同批）：只走 Go 半
#   （`bin/zerg gate check check_docs <树>`，判据与 py 逐字节同）；py 半已退役 ⇒ **✗ 无 py 回退半**；
#   Go 半缺位 ⇒ 中止导出（fail-closed，✗ 不静默放行）。
if [ -x "$REPO_ROOT/bin/zerg" ]; then
  DOCS_HALF=("$REPO_ROOT/bin/zerg" gate check check_docs "$OUT")
else
  echo "  ❌ 文档门禁件 Go 半缺位（py 半已退役）—— 中止导出（不给结论 ⇒ 不放行）" >&2
  exit 1
fi
if "${DOCS_HALF[@]}"; then
  echo "  文档门禁: 通过"
else
  echo "  ❌ 文档门禁未通过——已中止导出" >&2
  exit 1
fi

# 4d. i18n 门禁（键对称 / 引用完整 / 占位符一致 / 中文基线不越界）
# ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-09 退役批 · 与 4c 同型同批）：只走 Go 半
#   （`bin/zerg ui i18n` · 命令面执行体 = `ci18Run`，判据与 py 逐字节同）；
#   py 半已退役 ⇒ **✗ 无 py 回退半**；Go 半缺位 ⇒ 中止导出（fail-closed）。
#   ✗ 旧写法 `-f` 守卫在 py 退役后**静默跳过整段**（i18n 门禁不跑 ⇒ 漏 G1..G4）——本批堵掉。
if [ -x "$REPO_ROOT/bin/zerg" ]; then
  I18N_HALF=("$REPO_ROOT/bin/zerg" ui i18n)
else
  echo "  ❌ i18n 门禁件 Go 半缺位（py 半已退役）—— 中止导出（不给结论 ⇒ 不放行）" >&2
  exit 1
fi
if "${I18N_HALF[@]}" >/dev/null 2>&1; then
  echo "  i18n 门禁: 通过"
else
  echo "  ❌ i18n 门禁未通过——已中止导出" >&2
  "${I18N_HALF[@]}" >&2
  exit 1
fi

# 4c. 版本号一致性门禁（UI ↔ Go 单一来源）
# ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-07 退役批 · 与 publish/mirror-public.sh 同型同批）：只走 Go 半
#   （`bin/zerg gate check check_version <树>`，判据与 py 逐字节同）；py 半已退役 ⇒ **✗ 无 py 回退半**；
#   Go 半缺位 ⇒ 中止导出（fail-closed，✗ 不静默放行）。
if [ -x "$REPO_ROOT/bin/zerg" ]; then
  VER_HALF=("$REPO_ROOT/bin/zerg" gate check check_version "$REPO_ROOT")
else
  echo "  ❌ 版本号门禁件 Go 半缺位（py 半已退役）—— 中止导出（不给结论 ⇒ 不放行）" >&2
  exit 1
fi
if "${VER_HALF[@]}" >/dev/null; then
  echo "  版本号门禁: 通过"
else
  echo "  ❌ 版本号不一致——已中止导出" >&2
  "${VER_HALF[@]}" >&2
  exit 1
fi

# 4e. 跨版本状态兼容清单门禁（B7 / G10：清单↔代码双向一致 + current_schema ≥ min_readable）
#     跑在 REPO_ROOT（与 check_version.py 同一口径）：本门禁只读源码与清单，
#     **绝不读写真机状态目录**——CI/发布链里碰 ~/.zerg/** 是禁忌。
if [ -x "$REPO_ROOT/bin/zerg" ]; then
  COMPAT_HALF=("$REPO_ROOT/bin/zerg" gate check check-compat-manifest "$REPO_ROOT")
else
  echo "  ❌ 兼容清单门禁件 Go 半缺位（py 半已退役）—— 中止导出（不给结论 ⇒ 不放行）" >&2
  exit 1
fi
if "${COMPAT_HALF[@]}" >/dev/null; then
  echo "  兼容清单门禁: 通过"
else
  echo "  ❌ 跨版本状态兼容清单与代码不一致——已中止导出" >&2
  "${COMPAT_HALF[@]}" >&2
  exit 1
fi

say "5/6 生成单个压平提交（SQUASH）"
cd "$OUT"
rm -rf .git
git init -q -b main
git add -A
GIT_AUTHOR_NAME="$SNAPSHOT_AUTHOR_NAME" GIT_AUTHOR_EMAIL="$SNAPSHOT_AUTHOR_EMAIL" \
GIT_COMMITTER_NAME="$SNAPSHOT_AUTHOR_NAME" GIT_COMMITTER_EMAIL="$SNAPSHOT_AUTHOR_EMAIL" \
git commit -q -m "Zerg Swarm (虫族) — 公开快照

源码快照，非开发历史。完整开发史保留在私有权威仓。

GitOrigin-RevId: ${PRIV_HEAD}
License: Apache-2.0 (see LICENSE)
Third-party: see THIRD_PARTY_LICENSES.md"
echo "提交: $(git log --oneline -1)"
echo "文件: $(git ls-files | wc -l | tr -d ' ') 个 / 体积: $(du -sh . | cut -f1)"
echo "作者: $(git log -1 --format='%an <%ae>')"

if [ "$PUSH" = "1" ]; then
  say "6/6 推送到公开仓"
  [ -n "$REMOTE" ] || { echo "需要 --remote 或 ZERG_PUBLIC_REMOTE" >&2; exit 2; }
  git remote add origin "$REMOTE" 2>/dev/null || git remote set-url origin "$REMOTE"
  git push -f origin main
  echo "已推送: $REMOTE"
else
  say "6/6 未推送（准备就绪）"
  echo "推送命令：  cd $OUT && git remote add origin <公开仓> && git push -f origin main"
  echo "或重跑：    scripts/build/publish-public.sh --push --remote <公开仓>"
fi
