#!/usr/bin/env bash
# 发布前置硬闸：对「镜像产物目录」跑九道检查（八道阻断 + 闸⑧ 公开文档面随版 · **分两刀**）；
#   阻断闸任一不过 ⇒ 非零退出（不得推送）。闸⑧ 的口径与档位见下方本闸的注释块（`T-15` · 设计 §3.6）。
# ★ 闸⑧ **分两刀**（2026-09-24 · 块C §六①/② + 块E §八② · 令 = `设计-CLI机器读面-v1.2-20260924.md` §2 序 25–30）：
#   第一刀 = 确定性错误那几条（⑧c 命令名 · ⑧d 成对闸）**即刻升 `tri`（阻断）** + **同批配 must-fail 负控**
#     （负控 = 那两个件自己的 `--self-test`，内含 must-fail 格 —— 按名调用，不复制判据实现）；
#   存量债那条（⑧b 判据① 现值面）留 `tri-report` 并**挂棘轮**（初值见 `R8_STALE_RATCHET` · 只许降不许升）。
#   第二刀（存量债升档）**本笔不落** —— 条件 = 该条现跑 `rc=0`（块E §八② 逐字）。
# ★ 闸⑧ 的**三分档**（照 `terraform plan -detailed-exitcode` · 块C §六① 逐字）：
#   `PASS`（无漂移）· `FAIL`（有漂移 ⇒ **独立非零**，**不得折成 `rc=0`**）· `BLOCKED`（**判不了** ⇒ `rc=2`）。
#   全闸四档与提交闸同口径：`PASS` / `FAIL` / `BLOCKED` / `REPORT`（只报告）。
# ★ **可接受失败只有一种 = `rc=2`**（缺件 / 判不了 = 「不给结论」，不算「失败」· 块E §八② 逐字）。
# ★ **不可接受三条**（逐字 · 块E §八② · 三条今天都会有人说情）：**「本跑有提示」** · **「已知落后一版」** ·
#   **「只有 docs 面」**。⇒ 报告档不是豁免档：确定性错误那两条已升阻断，报告档只剩存量债一条。
# 用法: bash scripts/build/publish-preflight.sh <产物目录>
# 退出码：0 全过 ⇒ 允许推送 · 1 有闸不过（真红）· 2 **不给结论**（有闸缺件/判不了 ⇒ 也不许推）
#   ★ 三档口径与提交闸一致（0/1/2）；2026-09-18 ③批次新增 闸②b 与 闸⑥ 时引入 `BLOCKED` 计数，
#     只为「缺件 ≠ 绿」这一件事服务（闸⑥ 的清单不在位时走它）。
set +e
D="${1:?用法: publish-preflight.sh <产物目录>}"
Z="$(cd "$(dirname "$0")/../.." && pwd)"
export PATH="$PATH:/opt/homebrew/bin"
FAIL=0
BLOCKED=0
R8_NOTE=0   # 闸⑧ 的**报告档**（⑧a 红线 · ⑧b 随版三项）本跑是否报了提示 —— 只影响末行措辞，不改任何阻断口径
# ── 闸⑧ 存量债**棘轮**（⑧b 判据① 现值面：`publish/docs/` 里「早于版本落地日」的件数）──────────────
#   **初值 = 2**（2026-09-24 本笔**现读**：`publish/docs/` 件 18 · 迟于该日 16 · **早于该日 2** ⇒ 陈旧件 =
#     `publish/docs/design/格式反馈协议-FFP.md` · `publish/docs/design/记忆体系.md`，两件都停在 2026-09-11）。
#   ★ **只许降不许升**（照 `scripts/gates/baseline-ratchet.py` 的形态：上调 = 放宽判据）：本跑现读件数 > 本
#     常量 ⇒ **即判红**（`FAIL`），不落报告档 —— 「清理进度回退」是确定性错误，不是存量债。
#   ★ 清到 0 之后再谈升档（第二刀 · 本笔不落 · 块E §八②）。
R8_STALE_RATCHET=2
R8_RATCHET_RAISED=0   # 存量债棘轮本跑是否**上调**（上调 = 放宽判据 ⇒ 即判红，不落报告档）

echo "── 闸⓪ 发布面同步（配置级·秒级，不依赖产物目录）──"
# 为什么放在最前面：它判的是**私有仓的配置**（白名单 × EXCLUDES × 私有面黑名单 × 镜像器丢弃口径），
# 成本 ~2 秒。2026-09-16 实测过一次漂移（三个发布机制脚本只进了镜像器的自带清单、没进 EXCLUDES ⇒
# 旧器真跑把私有面路径导出、被自己的闸②抓住而整批自中止）。这类问题在**推之前几秒**就能看见，
# 不必等跑到闸⑤（go build + UI 测试，几分钟）才发现。
# ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-08 退役批随动 · 同型 = 闸②b/闸④）：py 判据件的**复用资产**
#   （check-public-marks.py）与**各判据的 py 半**（`scripts/gates/check-*.py`）皆已随 M2 退场 ⇒ **✗ 无 py 回退半**：
#   只走 Go 继任件（`zerg gate check <键>`）；Go 半缺位 ⇒ **显式 fail-closed（rc=2）**（✗ 不静默跳过 · ✗ 不得折成绿）。
RC0=0
if [ -x "$Z/bin/zerg" ]; then
  "$Z/bin/zerg" gate check check-publish-face-sync > /tmp/pf0.log 2>&1 || RC0=$?
else
  echo "   判据件 Go 半缺位（py 半已退役）——不给结论（fail-closed）" > /tmp/pf0.log; RC0=2
fi
tail -3 /tmp/pf0.log | sed 's/^/   /'
[ "$RC0" != "0" ] && { echo "   ✗ 闸⓪ 不过（rc=${RC0}）"; FAIL=1; }

echo "── 闸① 占位符截断残留（逐笔 · 优先 Go 半）──"
# ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-07 退役批 · 同型 = scripts/build/publish-public.sh / publish/mirror-public.sh）：
#   py 判据件与其 py 半皆已退场 ⇒ **✗ 无 py 回退半**：只走 Go 继任件 `zerg gate check <键>`；
#   Go 半缺位 ⇒ **显式 fail-closed（RC=2 ⇒ 判不过，不给结论，✗ 不静默跳过）**。
RC1=0
if [ -x "$Z/bin/zerg" ]; then
  "$Z/bin/zerg" gate check check-placeholder-residue "$D" --all > /tmp/pf1.log 2>&1 || RC1=$?
else
  echo "   判据件 Go 半缺位（py 半已退役）——不给结论（fail-closed）" > /tmp/pf1.log; RC1=2
fi
tail -3 /tmp/pf1.log | sed 's/^/   /'
[ "$RC1" != "0" ] && { echo "   ✗ 闸① 不过（rc=${RC1}）"; FAIL=1; }

echo "── 闸② 私有面（优先 Go 半）──"
RC2=0
if [ -x "$Z/bin/zerg" ]; then
  "$Z/bin/zerg" gate check check-public-tree-private "$D" > /tmp/pf2.log 2>&1 || RC2=$?
else
  echo "   判据件 Go 半缺位（py 半已退役）——不给结论（fail-closed）" > /tmp/pf2.log; RC2=2
fi
tail -1 /tmp/pf2.log | sed 's/^/   /'
[ "$RC2" != "0" ] && { echo "   ✗ 闸② 不过（rc=${RC2}）"; FAIL=1; }

echo "── 闸②b 写死的私有绝对路径（私有源树 · 内容级）──"
# 为什么加在这里（2026-09-18 ③批次 · 门③ 断言 A 存量清偿第 ⑥只）：
#   `scripts/gates/check-hardcoded-private-paths.py` 写好了、自证过，但**从没被任何闸按名执行** ——
#   它今天只被 scripts/build/publish-public.sh:130 的 EXCLUDES **清单项** 与 precommit-gates.sh 的**注释**提到
#   （门③ 的判据专门把这两类排除掉，就是它把这只门抓出来的原因）。
# 判据面 = **私有源树 `$Z`**（脚本自己的设计面：core/ agent/ ui/src/ 里不得写死 /Volumes/AHZ、/Volumes/BXC、
#   /Users/ms01；注释行与测试夹具豁免）—— 与 闸②（判**产物树** $D 的私有面）/ 闸③（判提交里的私有串）
#   互补：那两道看的是「已经进产物的」，这一道看的是「私有源码里写死的」（会经脱敏替换变成占位符 ⇒ 机群失效）。
# 现跑（2026-09-18 ③批次）：私有源树 rc=0 · 产物树 rc=0（两种面都绿，所以它今天不会让闸变红）。
RC2b=0
if [ -x "$Z/bin/zerg" ]; then
  "$Z/bin/zerg" gate check check-hardcoded-private-paths "$Z" > /tmp/pf2b.log 2>&1 || RC2b=$?
else
  echo "   判据件 Go 半缺位（py 半已退役）——不给结论（fail-closed）" > /tmp/pf2b.log; RC2b=2
fi
tail -3 /tmp/pf2b.log | sed 's/^/   /'
[ "$RC2b" != "0" ] && { echo "   ✗ 闸②b 不过（rc=${RC2b}）"; FAIL=1; }

echo "── 闸③ 旧 token / 绝对路径（逐笔）──"
python3 - "$D" > /tmp/pf3.log 2>&1 <<'PY'
import subprocess, sys
D = sys.argv[1]
commits = subprocess.run(["git","-C",D,"rev-list","main"],capture_output=True,text=True).stdout.split()
bad = []
for c in commits:
    for pat in ["老叨","脑(Hermes)","ms01","/Volumes/AHZ","/Users/ms01"]:
        if subprocess.run(["git","-C",D,"grep","-q","-I",pat,c,"--","."],capture_output=True).returncode == 0:
            bad.append((pat, c[:8]))
print("   提交数=%d 命中=%d（应 0）" % (len(commits), len(bad)))
for b in bad[:5]: print("   ✗", b)
sys.exit(1 if bad else 0)
PY
RC3=$?; tail -2 /tmp/pf3.log | sed 's/^/   /'
[ "$RC3" != "0" ] && { echo "   ✗ 闸③ 不过（rc=${RC3}）"; FAIL=1; }

echo "── 闸④ 危险路径与令牌形态（末树）──"
RC4=0
if [ -x "$Z/bin/zerg" ]; then
  "$Z/bin/zerg" gate check check-public-tree-hazards "$D" HEAD > /tmp/pf4.log 2>&1 || RC4=$?
else
  echo "   判据件 Go 半缺位（py 半已退役）——不给结论（fail-closed）" > /tmp/pf4.log; RC4=2
fi
tail -2 /tmp/pf4.log | sed 's/^/   /'
[ "$RC4" != "0" ] && { echo "   ✗ 闸④ 不过（rc=${RC4}）"; FAIL=1; }

echo "── 闸⑤ 产物可构建（core go build + UI 镜像形态测试）──"
(cd "$D/core" && GOFLAGS=-mod=mod GOSUMDB=off GOPROXY=https://goproxy.cn,direct go build -buildvcs=false ./... > /tmp/pf5a.log 2>&1); RC5a=$?
echo "   core go build rc=$RC5a"
[ "$RC5a" != "0" ] && { head -3 /tmp/pf5a.log | sed 's/^/     /'; FAIL=1; }
(cd "$D/ui" && CARGO_TARGET_DIR=/tmp/pf-target cargo test -p zerg-ui --no-default-features > /tmp/pf5b.log 2>&1); RC5b=$?
echo "   ui 镜像形态 rc=$RC5b | $(grep -oE '[0-9]+ passed' /tmp/pf5b.log | awk '{s+=$1} END {print s}') passed"
[ "$RC5b" != "0" ] && FAIL=1

echo "── 闸⑥ 清单新鲜度（发布制品 manifest.json · 缺件 ⇒ 不给结论）──"
# 为什么加（2026-09-18 ③批次 · 门③ 断言 A 存量清偿第 ⑤只）：
#   `scripts/gates/check-manifest-freshness.py`（2026-09-16 加固③）从造出来起**没被任何闸调过** ——
#   它判「清单与将要发布的那棵树同源吗 / 出清单时工作树脏不脏 / 清单是不是过旧」，
#   正是发布面最该在推之前看一眼的东西（Debian apt.conf(5) 口径：放宽窗口 ≠ 关掉检查）。
# 目标解析（**现读，不猜**；三处候选按序取第一个存在的）：
#   ① 产物目录自带 `$D/manifest.json`（将来镜像/制品树带清单时优先）
#   ② `scripts/build/pack-release.sh` 的权威布局 `dist/<版本>/release/manifest.json`
#   ③ 旧布局 `dist/<版本>/manifest.json`；<版本> 取自**正在推送的这棵树**（$D 的 version.go）
# 判据：`--strict`（有告警即 rc=1 ⇒ 本闸不过）——这是**阻断档**，不是只告警：
#   在发布闸里「清单过旧/身份不一致」必须拦住推送；`--repo "$Z"` 指本机私有仓（本机制作的清单出自它）。
# ★ 三档落点：0 ⇒ 过 · 1 ⇒ 不过（FAIL）· 64/异常 ⇒ **缺件 ⇒ BLOCKED（不给结论）**，也**不许当绿**。
VER="$(sed -n 's/^const Version = "\([^"]*\)".*/\1/p' "$D/core/internal/version/version.go" 2>/dev/null | head -1)"
MF=""
for c in "$D/manifest.json" "$Z/dist/$VER/release/manifest.json" "$Z/dist/$VER/manifest.json"; do
  if [ -f "$c" ]; then MF="$c"; break; fi
done
if [ -z "$MF" ]; then
  echo "   ⚠ 缺件：没有可判的 manifest.json（找过 \$D/manifest.json · dist/${VER}/release/manifest.json · dist/${VER}/manifest.json）"
  echo "   ⚠ 「没得判」不是「绿」⇒ 记 BLOCKED（不给结论 · 不计失败项 · 但也不许推送）"
  echo "   ⚠ 处置：先跑 scripts/build/pack-release.sh 出同版清单，或给本闸传制品目录（见 .md §待拍）"
  BLOCKED=1
else
  echo "   目标（版本 ${VER}）：$MF"
  # ★ 解发布机制硬耦合（2026-10-15 清账批 F28 · 原 2026-10-07 退役批）：只走 Go 半（`bin/zerg gate check check-manifest-freshness`，
  #   判据与 py 逐字节同）；py 半已退役 ⇒ **✗ 无 py 回退半**；Go 半缺位 ⇒ BLOCKED（不给结论 · 不许当绿）。
  if [ -x "$Z/bin/zerg" ]; then
    "$Z/bin/zerg" gate check check-manifest-freshness "$MF" --repo "$Z" --strict > /tmp/pf6.log 2>&1; RC6=$?
  else
    : > /tmp/pf6.log
    echo "   ❌ 清单新鲜度件 Go 半缺位（py 半已退役）⇒ BLOCKED（不给结论 · 不许当绿）" >&2; RC6=64; BLOCKED=1
  fi
  tail -3 /tmp/pf6.log | sed 's/^/   /'
  [ "$RC6" != "0" ] && { echo "   ✗ 闸⑥ 不过（rc=${RC6}）"; FAIL=1; }
fi

echo "── 闸⑧ 公开文档面随版（分两刀 · 五条判据 ⑧a–⑧e · 缺件仍拦）──"
# 为什么加（`T-15` · 漏点 `M-2` · 设计稿 `Zerg-docs/项目文档/v2.5.12/设计-公开文档面随版收口-v1.1-20260923.md` §3.6）：
#   本闸挡的是「**公开面没跟上版本就推出去**」—— 没有它，漂移**必重演**：它曾落后两版
#   （`publish/docs/` 的件停在旧窗口，而版本真源已经前进）。落点是现成的（就在这份器上）。
# 判据树 = **私有仓的公开面源树**（`publish/docs/**` + 根面 8 件）——**不是**产物目录 $D：
#   $D 里的 docs/ 是 `publish/docs/**` 经映射器的**产物**；判「源跟上了没有」要判**源**（源侧那条
#   判据面由门㉝（`T-03`）与 `T-14` 共用）。★ 本闸**不复制任何判据实现**：红线按名调用门㉝；
#   命令名按名调用 `T-14` 的抽取器（`scripts/gates/check-public-face-commands.py` · 2026-09-24 接线）；
#   随版三项全是 stat + git + 字符串包含（内联 · 不为它新立脚本件）。它不依赖产物目录，与闸⓪ 同属廉价档。
# 四条判据（都能现跑）· ★ 2026-09-24 本笔加**第四条 ⑧e**：
#   ① 现值面：`publish/docs/` 逐件**最后改动时间不得早于**「当前 `const Version` 落地日」（= 该版本行
#      所在提交的日期；取不到 tag 时回落 `v<版本>`）。★ 这条今天本来就会红（`TOOLS.*` 与 `design/` 两件
#      停在 2026-09-11，而 2.5.11 的版本行落于 09-23）—— 正是它的用场，不是意外；
#   ② 版本串：`2.5.` 前缀命中须 **0**（设计 §3.5 `V4` 逐字：判据是**前缀**，不是三段版本正则 ——
#      后者会撞 `192.0.2.10` ⇒ 自造假红）；
#   ③ 成对性现测：中英成对逐件对得上（`X.zh-CN.md` ↔ `X.en.md` · `README.zh-CN.md` ↔ `README.md`）；
#      `design/` 两件**中文单语** = **显式登记**的例外（逐条打印理由；**正式登记已落** · 2026-09-24 `T-11b`，
#      登记面 = `scripts/gates/check-public-face-anchor.py` 的 `SINGLE_LANG_EXCEPTIONS`（单一真源）；
#      本处只是那份额外名单的**现读位置** —— 登记不等于放宽：**新**冒出来的单语件照样红）。
#   ④ **⑧e 生成区一致**（本笔新增 · 块C §六② 逐字）：判据 = `zerg gate check gen-cli-reference --check`（Go 继任件 `core/cmd/zerg/gen_cli_reference.go`）
#      **无参跑一次**（`rc=0⇒PASS / rc=1⇒漂移（逐件点名 + 补救命令）/ rc=2⇒BLOCKED`）· ★ **按名调用、
#      不复制实现**（该器自己的 `--check` 就是判据：产物 ⟷ 现跑逐字节 + 命令名对拍 0 差 + 生成区四件）。
#      ★ 为什么这一格不可省（`Q-151` 的病根）：闸⑧ 原来的三条判据只看「什么时候改的 / 词表 / 命令名在不在
#      树里」，**没有一条判「公开面生成区的内容与现跑是否一致」** ⇒ 命令面换一个用法串，公开面两件落后一行、
#      三条判据照样全绿（`--check` 假绿族）。⑧e 正是补这一格；它**独立非零**（`FAIL`），不得折成 `rc=0`。
# ★ 口径差（照实记 · 不改设计稿）：设计 §3.6 ① 写的是「逐件 **mtime**」；**mtime 不是仓的属性**
#   （clone/checkout 会把整棵树的时间重写成检出时间 ⇒ 同一棵树换台机器判法就变）⇒ 本闸以
#   **git 最后提交日**为准，**未跟踪 / 已改动**的件才用 mtime 兜底（那种件就是「正在被改」），
#   且把两个读数**逐件打印**（陈旧件一行一个）。
# ★ 档位（**分两刀** · 2026-09-24 本笔 · 块C §六①② + 块E §八②）—— 逐条判据各带自己的档位：
#     ⑧a 红线（门㉝）          ⇒ `tri-report`（**报告档** · 令未点名升档 ⇒ 不擅自升）
#     ⑧b 判据① **现值面（存量债）** ⇒ `tri-report` + **棘轮**（`R8_STALE_RATCHET` · 只许降不许升；
#                                    上调 ⇒ 判红 · 第二刀升档的条件 = 本条现跑 `rc=0`）
#     ⑧b 判据②③（版本串 / 成对性） ⇒ `tri-report`（同 ⑧a 口径：令只点名 ⑧c/⑧d 两刀）
#     ⑧c 命令名 / ⑧d 成对闸     ⇒ **`tri`（阻断）** ← **第一刀**：确定性错误 + 同批配 must-fail 负控
#     ⑧e 生成区一致（新）        ⇒ **阻断两档**：`rc=1` ⇒ `FAIL`（独立非零）· `rc=2` ⇒ `BLOCKED`
#   ★ 命名对应（照实记 · 不改名）：块E §八② 把存量债那条叫「**⑧a 现值面**」，而本件现读的 ⑧a 是**红线**判据
#     ⇒ 两处命名不同向。本笔**不改名**（改名会与在册件 / 调研稿的点名对不上）：存量债 = 本件 ⑧b 判据①。
#   ★ **可接受失败只有一种 = `rc=2`** · **不可接受三条** = 「本跑有提示」/「已知落后一版」/「只有 docs 面」
#     （两条逐字写在件头 · 见本件第 1 个注释块）。
# ★ `T-14`（公开面命令名 ↔ 命令树 · 判据 `V10` · Ansible `validate-modules` 那一族）**已落地**
#   （2026-09-24 · `scripts/gates/check-public-face-commands.py` · 三处同批登记）⇒ ⑧c **按名调用**它，
#   不再走「未接线申报」；接线前那里的逐字申报留痕见本闸 git 历史（本行是它落地后的现读口径）。
# ★ `T-12`（公开面**成对闸** · 漏点 `E-1` · 形态照 nodejs `translations-pr-lint.yml`）**已落地 + 已接线**
#   （2026-09-24 · `scripts/gates/check-public-face-pairing.py` · 三处同批登记）⇒ ⑧d **按名调用**它
#   （**不复制判据实现**）。判据面 = **本版窗口的改动面**（窗口 = ⑧b 那同一个版本落地日锚 → 工作树）：
#   负控「成对件只动一侧 ⇒ 红」· 正控「不碰任何公开面件 ⇒ rc=0」；`paths:` 负向 glob 与机器人面豁免的
#   口径逐字在件头。★ 例外登记面（`T-11b` 正式登记）由该件现读 `T-13` 那件的 `SINGLE_LANG_EXCEPTIONS`（单一真源）。
FACE="${ZERG_PUBFACE_ROOT:-$Z}"
[ "$FACE" != "$Z" ] && echo "   ⚠ 判据树被 ZERG_PUBFACE_ROOT 改指：${FACE}（自检/负控夹具专用旋钮 · 与 ZERG_PUBLIC_TREE / ZERG_DEVDOCS_ROOT 同类）"
echo "   ⑧a 红线（门㉝ = \`T-03\` 现成件 · 与提交闸同一把判据 · 不复制实现 · 明细 /tmp/pf8a.log）"
RC8a=0
if [ -x "$Z/bin/zerg" ]; then
  "$Z/bin/zerg" gate check check-public-face-wording --root "$FACE" > /tmp/pf8a.log 2>&1 || RC8a=$?
else
  { echo "   ⛔ ⑧a 判据件 Go 半缺位（py 半已退役）——不给结论（fail-closed）"; } > /tmp/pf8a.log 2>&1; RC8a=2
fi
tail -4 /tmp/pf8a.log | sed 's/^/      /'
echo "   ⑧b 随版三项（现值面 / 版本串 / 成对性 · 内联判据 · 无新脚本件 · 明细 /tmp/pf8b.log）"
python3 - "$FACE" "$Z" > /tmp/pf8b.log 2>&1 <<'PY'
import os, re, subprocess, sys, time

face = os.path.abspath(sys.argv[1])          # 判据树（默认 = 私有仓根 ${Z}）
DOCS = "publish/docs"
docs = os.path.join(face, DOCS)
SKIP = ("~", ".bak", ".orig", ".rej", ".swp", ".pyc", ".DS_Store")
SINGLE_LANG = ("publish/docs/design/",)      # 显式登记的中文单语例外（`T-11b` 2026-09-24 **已正式登记** · 登记面见 scripts/gates/check-public-face-anchor.py · 逐条打印理由）
VER_RE = re.compile(r'^const Version = "([^"]+)"', re.M)


def git(*a):
    try:
        # `-c core.quotepath=false`：中文件名（`design/记忆体系.md`）否则被打成 `"\346…"` 引号形态
        #   ⇒ 路径对不上（会误落 mtime 兜底那一路）—— 现读实测过这一格。
        p = subprocess.run(["git", "-C", face, "-c", "core.quotepath=false"] + list(a),
                           capture_output=True, text=True)
        return p.returncode, p.stdout.strip()
    except OSError:
        return 127, ""


def ts(t):
    return time.strftime("%Y-%m-%d %H:%M", time.localtime(t)) if t else "—"


blocks, fails = [], []

if not os.path.isdir(docs):
    print("   ⛔ 缺件：%s/ 不在（缺件 ≠ 绿 ⇒ 不给结论）" % DOCS)
    sys.exit(2)
files = []
for dp, dns, fns in os.walk(docs):
    dns[:] = sorted(d for d in dns if not d.startswith("."))
    for fn in sorted(fns):
        if fn.startswith(".") or fn.endswith(SKIP):
            continue
        files.append(os.path.relpath(os.path.join(dp, fn), face).replace(os.sep, "/"))
if not files:
    print("   ⛔ 空转：%s/ 下 0 件（「件没了所以全绿」是最难发现的那一类假绿）" % DOCS)
    sys.exit(2)

texts = {}
for rel in files:
    try:
        with open(os.path.join(face, rel), encoding="utf-8", errors="replace") as f:
            texts[rel] = f.read()
    except OSError as exc:
        blocks.append("件读不了：%s（%s）" % (rel, exc))
if blocks:
    for b in blocks:
        print("   ⛔ %s" % b)
    print("   ⛔ 件读不了 %d 处 ⇒ **不给结论（rc=2）**（读不全就判不出真值）" % len(blocks))
    sys.exit(2)

# ── 版本落地日（判据① 的锚：现读，不猜）──────────────────────────────────────
ver, anchor, anchor_src = None, None, ""
vg = os.path.join(face, "core/internal/version/version.go")
if not os.path.isfile(vg):
    blocks.append("缺件：core/internal/version/version.go（取不到版本真源 ⇒ 判不了「版本落地日」）")
else:
    m = VER_RE.search(open(vg, encoding="utf-8", errors="replace").read())
    if not m:
        blocks.append("判不了：version.go 里读不出 `const Version`（拒绝猜）")
    else:
        ver = m.group(1)
        rc, so = git("log", "-1", "--format=%ct", "-S", 'const Version = "%s"' % ver,
                     "--", "core/internal/version/version.go")
        if rc == 0 and so.isdigit():
            anchor, anchor_src = int(so), "该版本行所在提交"
        else:
            rc, so = git("log", "-1", "--format=%ct", "v%s" % ver)
            if rc == 0 and so.isdigit():
                anchor, anchor_src = int(so), "tag v%s" % ver
            else:
                blocks.append("判不了：取不到版本 %s 的落地日（无该版本行的提交、也无 tag）" % ver)

# ── 判据① 现值面（逐件最后改动时间 ≥ 版本落地日）────────────────────────────
if anchor is not None:
    dirty = set()
    rc, so = git("status", "--porcelain", "--", DOCS)
    for ln in so.split("\n"):
        if not ln.strip():
            continue
        p = ln[3:].strip()
        if " -> " in p:
            p = p.split(" -> ", 1)[1].strip()
        dirty.add(p.strip('"'))
    last = {}
    rc, so = git("log", "--format=C%ct", "--name-only", "--", DOCS)
    cur = None
    for ln in so.split("\n"):
        ln = ln.strip()
        if not ln:
            continue
        if ln.startswith("C") and ln[1:].isdigit():
            cur = int(ln[1:])
        elif cur is not None:
            last.setdefault(ln, cur)
    late, rows = 0, []
    for rel in files:
        try:
            mt = int(os.path.getmtime(os.path.join(face, rel)))
        except OSError as exc:
            blocks.append("判不了：%s 的时间读不出（%s）" % (rel, exc))
            continue
        g = last.get(rel, 0)
        if rel in dirty or not g:          # 未跟踪 / 已改动 ⇒ 正在被改，用 mtime 兜底
            eff, src = max(g, mt), "mtime"
        else:
            eff, src = g, "git"
        if eff < anchor:
            rows.append((rel, g, mt, src))
        else:
            late += 1
    print("   ① 现值面：件 %d · 版本真源 %s · 落地日 %s（%s）· 迟于该日 %d 件 · **早于该日 %d 件**"
          % (len(files), ver, ts(anchor), anchor_src, late, len(rows)))
    # ★ 机读行（供 shell 侧读**存量债棘轮**用 —— 不接管道、只读这一行；格式写死 `R8_STALE=<十进制>`）
    print("R8_STALE=%d" % len(rows))
    print("R8_STALE_TOTAL=%d" % len(files))
    if rows:
        print("      陈旧（逐件点名 · 读数 git=最后提交日 / mtime=文件时间）：")
        for rel, g, mt, src in rows[:10]:
            print("        ── %s   git=%s · mtime=%s（判据取 %s）" % (rel, ts(g), ts(mt), src))
        if len(rows) > 10:
            print("        …另有 %d 件（本节只列前 10 件）" % (len(rows) - 10))
        fails.append("现值面：%d 件早于版本落地日（`%s/` 没跟上本版）" % (len(rows), DOCS))
elif anchor is None and not blocks:
    blocks.append("判不了：版本落地日为空")

# ── 判据② 版本串 `2.5.`（前缀 · 设计 §3.5 V4）──────────────────────────────
vh = []
for rel in files:
    for i, ln in enumerate(texts[rel].split("\n"), 1):
        if "2.5." in ln:
            vh.append("%s:%d" % (rel, i))
if vh:
    fails.append("版本串 `2.5.` 命中 %d 处（须 0）：%s" % (len(vh), " · ".join(vh[:5])))
else:
    print("   ② 版本串 `2.5.` 命中 **0** 处（须 0 · 判据是前缀不是三段正则 ⇒ 不撞 `192.0.2.10`）")

# ── 判据③ 成对性（中英成对 · 现测）────────────────────────────────────────
def partner(rel):
    d, b = os.path.split(rel)
    if b in ("README.md", "README.zh-CN.md"):
        return d + "/" + ("README.md" if b == "README.zh-CN.md" else "README.zh-CN.md")
    if b.endswith(".zh-CN.md"):
        return d + "/" + b[: -len(".zh-CN.md")] + ".en.md"
    if b.endswith(".en.md"):
        return d + "/" + b[: -len(".en.md")] + ".zh-CN.md"
    return None


pairs, single, unpaired, nonmd = {}, [], [], 0
for rel in files:
    if not rel.endswith(".md"):
        nonmd += 1
        continue
    if any(rel.startswith(p) for p in SINGLE_LANG):
        single.append(rel)
        continue
    q = partner(rel)
    if q is None or not os.path.isfile(os.path.join(face, q)):
        unpaired.append(rel)
        continue
    if rel.endswith(".en.md"):
        zh, en = q, rel
    elif rel.endswith("README.md") and not rel.endswith("zh-CN.md"):
        zh, en = q, rel                     # 英文侧是裸 README.md
    else:
        zh, en = rel, q
    pairs[zh] = en
short = sorted(os.path.basename(k).replace(".zh-CN.md", "").replace(".md", "") for k in pairs)
if unpaired:
    fails.append("成对性：**%d 件**没有对应语言件：%s" % (len(unpaired), " · ".join(sorted(unpaired)[:6])))
else:
    print("   ③ 成对性：中英成对 **%d 对**齐 ✓（%s）· 登记的单语例外 %d 件（%s · 理由：设计稿理念件，"
          "映射只有 zh 一条 · `T-11b` **已正式登记** 2026-09-24）· 非 .md 件 %d（不判成对）"
          % (len(pairs), " ".join(short), len(single),
             " · ".join(os.path.basename(s) for s in sorted(single)), nonmd))

# ── 三档出口 ────────────────────────────────────────────────────────────────
if blocks:
    for b in blocks:
        print("   ⛔ %s" % b)
    print("   ⛔ 缺件/判不了 %d 处 ⇒ **不给结论（rc=2）**（缺件 ≠ 绿）" % len(blocks))
    sys.exit(2)
if fails:
    for f in fails:
        print("   ✗ %s" % f)
    print("⇒ **有红（rc=1）**：三条判据里 %d 条不过（**存量债档 + 报告档** ⇒ 不拦推送 · 但必须看得见）" % len(fails))
    sys.exit(1)
print("⇒ 全绿（rc=0）：现值面 / 版本串 / 成对性三条判据都过")
sys.exit(0)
PY
RC8b=$?
tail -14 /tmp/pf8b.log | sed 's/^/      /'
# ── 存量债**棘轮**（⑧b 判据① 现值面 · 只许降不许升）──────────────────────────────────────
#   现读件数从 ⑧b 的机读行取（格式写死 `R8_STALE=<十进制>`）；> 初值 ⇒ **判红**（见件头 `R8_STALE_RATCHET`）。
R8_STALE="$(sed -n 's/^R8_STALE=\([0-9][0-9]*\)$/\1/p' /tmp/pf8b.log | head -1)"
if [ -z "$R8_STALE" ]; then
  echo "   ⚠ 存量债棘轮：读不到现读件数（⑧b 本跑没打出机读行）⇒ 判不了 ⇒ 记 BLOCKED（缺件 ≠ 绿）"
  RC8b=2
elif [ "$R8_STALE" -gt "$R8_STALE_RATCHET" ]; then
  echo "   ✗ 存量债棘轮**上调**：现读 ${R8_STALE} 件 > 初值 ${R8_STALE_RATCHET} 件 ⇒ 即判红（只许降不许升 · 照 \`baseline-ratchet.py\` 形态）"
  R8_RATCHET_RAISED=1
else
  echo "   ✓ 存量债棘轮：现读 ${R8_STALE} 件 ≤ 初值 ${R8_STALE_RATCHET} 件（只许降不许升）"
fi
# ★ 第一刀（块C §六① + 块E §八②）：⑧c/⑧d = **确定性错误** ⇒ 即刻升 `tri`（阻断）+ **同批配 must-fail 负控**。
#   负控 = **按名调用**那两个件自己的 `--self-test`（内含 must-fail 格：页里删一格 / 塞一条不存在的命令 /
#   真命令+假旗标 / 假主题；成对件只动一侧 ⇒ 红）。自检不过 ⇒ 判不了 ⇒ `BLOCKED`（缺件 ≠ 绿）。
RC8cST=0
if [ -x "$Z/bin/zerg" ]; then
  "$Z/bin/zerg" gate check check-public-face-commands --self-test > /tmp/pf8c-selftest.log 2>&1 || RC8cST=$?
else
  { echo "   ⛔ ⑧c must-fail 负控 Go 半缺位（py 半已退役）——不给结论（fail-closed）"; } > /tmp/pf8c-selftest.log 2>&1; RC8cST=2
fi
tail -2 /tmp/pf8c-selftest.log | sed 's/^/      /'
[ "$RC8cST" != "0" ] && echo "   ⛔ ⑧c 的 must-fail 负控（该件 --self-test）不过（rc=${RC8cST}）⇒ 判据自身没牙 ⇒ 记 BLOCKED"
# 接线（2026-09-24 · T-14 落地 · scripts/gates/check-public-face-commands.py）：与 ⑧a 同一形态 ——
#   **按名调用那个件、不复制任何判据实现**；判据树同走 ${ZERG_PUBFACE_ROOT} 旋钮（负控夹具专用），
#   真源 = 该树自己的 bin/zerg（--zerg 可改指）。下面那行 echo 保留了接线前的逐字申报（留痕）。
RC8c=0
if [ -x "$Z/bin/zerg" ]; then
  "$Z/bin/zerg" gate check check-public-face-commands --root "$FACE" --no-self-test > /tmp/pf8c.log 2>&1 || RC8c=$?
else
  { echo "   ⛔ ⑧c 判据件 Go 半缺位（py 半已退役）——不给结论（fail-closed）"; } > /tmp/pf8c.log 2>&1; RC8c=2
fi
tail -6 /tmp/pf8c.log | sed 's/^/      /'
echo "   ⑧c 命令名（判据 V10）── **已接线**（T-14 已落地 ⇒ 按名调用 check-public-face-commands.py）· 原申报留痕：\`T-14\` 未落地（其前置页 = \`T-10\` 未落）⇒ ★ 该申报**已作废**（T-14 已落地 · 见上行那次调用）"
# 接线（2026-09-24 · T-12 成对闸落地 · scripts/gates/check-public-face-pairing.py）：与 ⑧a/⑧c 同一形态 ——
#   **按名调用那个件、不复制任何判据实现**；判据树同走 ${ZERG_PUBFACE_ROOT} 旋钮（自检/负控夹具专用）。
# ⑧d 判的是**改动面**（`T-12` 逐字：「**负控**：只改 zh 不改 en ⇒ 闸**红**；**正控**：不碰任何公开面件 ⇒ **rc=0**」）
#   —— 取**本版窗口** = 「当前 `const Version` 那一行所在提交 → 工作树」（与 ⑧b 的版本落地日**同一个锚**，
#   不另立窗口定义）：窗口里任何一对公开面成对件只动一侧 ⇒ rc=1 ⇒ **第一刀升阻断后拦推送**（2026-09-24）。
#   ★ 例外登记面（`T-11b` 正式登记）由该件**现读** `check-public-face-anchor.py` 的 `SINGLE_LANG_EXCEPTIONS`
#     （单一真源 · 本闸不另抄一份）⇒ 登记面缺件时该件 rc=2 ⇒ 与 ⑧b 同口径 BLOCKED（缺件 ≠ 绿）。
#   ★ 窗口基点取不到（版本行不在任何提交里 / 无 tag）⇒ 照 ⑧b 判据① 的同一条处置 rc=2（拒绝猜）。
VER8D="$(sed -n 's/^const Version = "\([^"]*\)".*/\1/p' "$FACE/core/internal/version/version.go" 2>/dev/null | head -1)"
BASE8D=""
if [ -n "$VER8D" ]; then
  BASE8D="$(git -C "$FACE" log -1 --format=%H -S "const Version = \"$VER8D\"" -- core/internal/version/version.go 2>/dev/null)"
fi
echo "   ⑧d 成对闸（T-12）── 按名调用 check-public-face-pairing.py · 判据面 = 本版窗口「${BASE8D:-<取不到>} → 工作树」（V=${VER8D:-<读不出>}）· 明细 /tmp/pf8d.log"
if [ -z "$BASE8D" ]; then
  { echo "   ⛔ ⑧d 取不到本版窗口基点（版本 ${VER8D:-<读不出>}）⇒ rc=2（判不了 ≠ 绿 · 照 ⑧b 同一条处置）"; } > /tmp/pf8d.log 2>&1
  cat /tmp/pf8d.log | sed 's/^/      /'
  RC8d=2
else
  # ★ 同批配 must-fail 负控（第一刀 · 按名调用该件 --self-test：只改 zh ⇒ 红 / 只改 en ⇒ 红 / 空扫面 ⇒ 2 …）
  RC8dST=0
  if [ -x "$Z/bin/zerg" ]; then
    "$Z/bin/zerg" gate check check-public-face-pairing --self-test > /tmp/pf8d-selftest.log 2>&1 || RC8dST=$?
  else
    { echo "   ⛔ ⑧d must-fail 负控 Go 半缺位（py 半已退役）——不给结论（fail-closed）"; } > /tmp/pf8d-selftest.log 2>&1; RC8dST=2
  fi
  tail -2 /tmp/pf8d-selftest.log | sed 's/^/      /'
  [ "$RC8dST" != "0" ] && echo "   ⛔ ⑧d 的 must-fail 负控（该件 --self-test）不过（rc=${RC8dST}）⇒ 判据自身没牙 ⇒ 记 BLOCKED"
  RC8d=0
  if [ -x "$Z/bin/zerg" ]; then
    "$Z/bin/zerg" gate check check-public-face-pairing --root "$FACE" --rev "$BASE8D" --no-self-test > /tmp/pf8d.log 2>&1 || RC8d=$?
  else
    { echo "   ⛔ ⑧d 判据件 Go 半缺位（py 半已退役）——不给结论（fail-closed）"; } > /tmp/pf8d.log 2>&1; RC8d=2
  fi
  tail -8 /tmp/pf8d.log | sed 's/^/      /'
fi
# ── ⑧e 生成区一致（**本笔新增** · 块C §六② 逐字 · 判据 = **按名调用生成器自己的 `--check`**）────────────
#   判据：`zerg gate check gen-cli-reference --check`（Go 继任件 `core/cmd/zerg/gen_cli_reference.go`） **无参跑一次**（不传 `--target`：默认档就把
#   `publish/docs/` 下带成对生成区标记的件**现读派生**进来 ⇒ 正式面两件 + 公开面两件共四件一起判）。
#   档位三分（块C §六① 逐字）：`rc=0⇒PASS`（无漂移）· `rc=1⇒漂移 ⇒ 独立非零`（逐件点名 + 补救命令，
#   **不得折成 `rc=0`**）· `rc=2⇒BLOCKED`（缺 `bin/zerg` / 命令树读不出 / 导出物解析不上 / 生成区形状不认）。
#   ★ **不复制实现**：本闸只按名调用它、读它的退码与它自己打的逐件点名；补救命令 = 它自己给的那一条。
echo "   ⑧e 生成区一致（新 · Go 半：zerg gate check gen-cli-reference --check · Go 半缺位 ⇒ fail-closed rc=2 · 明细 /tmp/pf8e.log）"
ZERGCLI="${Z}/bin/zerg"
if [ -x "$ZERGCLI" ]; then
  # Go 半：走 CLI 正门（进程内判据；两半合同面由防波门对拍担保）
  "$ZERGCLI" gate check gen-cli-reference --check > /tmp/pf8e.log 2>&1; RC8e=$?
else
  # Go 半缺位 ⇒ fail-closed（判不了 ≠ 绿）。★ py 半 `scripts/docs/gen-cli-reference.py` 已随退场批离盘
  #   ⇒ 原「elif -f py ⇒ python3」那一支是死路，F20 清账删去（✗ 不改成静默跳过：缺件仍 rc=2）。
  { echo "   ⛔ ⑧e Go 半缺位：${ZERGCLI} 不在（py 半已退役）⇒ rc=2（判不了 ≠ 绿）"; } > /tmp/pf8e.log 2>&1
  RC8e=2
fi
tail -6 /tmp/pf8e.log | sed 's/^/      /'
# 退码映射（**不过滤退码**）：只认 0/1/2；其它码（含解释器崩溃/异常退出）= 判不了 ⇒ 2（BLOCKED）
for v in RC8a RC8b RC8c RC8d RC8e; do
  eval "c=\${$v}"
  case "$c" in 0|1|2) ;; *) eval "$v=2" ;; esac
done
# 自检不过 ⇒ 判不了（与提交闸的「自检不过 ⇒ rc=2」同口径）
[ "${RC8cST:-0}" != "0" ] && RC8c=2
[ "${RC8dST:-0}" != "0" ] && RC8d=2
# ★ **只报告 ≠ 放宽判据**（与提交闸 `scripts/gates/precommit-gates.sh` 同一条规约 · 缺口 序30 落地）：
#   门脚本自己的**判据与退码一字未改** —— 本闸把某条记成「只报告」（`REPORT`）**只改它如何计账**，
#   不改它判什么、也不改它退什么；谁把「只报告」读成「这条松了」，读的就是错的那一格。
# ★ **rc=2 仍是 BLOCKED**（**不给结论 ≠ 绿**）：缺件 / 判不了 / 自检不过 ⇒ 记 `BLOCKED` ——
#   它既不折成 `rc=0`（**不许当绿**），也不折成 `rc=1`（它不是「有失败项」），只走本闸的 `rc=2` 出口。
# ── 档位合并（**分两刀** · 逐条判据各带自己的档位；见本闸注释块的档位表）──────────────────────────
#   阻断面（第一刀 · 确定性错误 ⇒ 独立非零）：⑧c · ⑧d · ⑧e
#   报告面（存量债 + 未点名升档者）：⑧a · ⑧b（含 ⑧b① 现值面 + 棘轮）
#   BLOCKED（判不了 ⇒ rc=2）：任一判据 = 2
if [ "$RC8a" = "2" ] || [ "$RC8b" = "2" ] || [ "$RC8c" = "2" ] || [ "$RC8d" = "2" ] || [ "$RC8e" = "2" ]; then
  R8_BLOCKED=1
else
  R8_BLOCKED=0
fi
# 阻断档任一非零 ⇒ FAIL（**独立非零，不得折成 rc=0**）
if [ "$R8_BLOCKED" = "0" ] && { [ "$RC8c" != "0" ] || [ "$RC8d" != "0" ] || [ "$RC8e" != "0" ]; }; then
  R8_TRI_FAIL=1
else
  R8_TRI_FAIL=0
fi
# 报告档（⑧a 红线 · ⑧b 随版三项）非零 ⇒ REPORT（只影响措辞与计数 · 不拦推送）
if [ "$RC8a" != "0" ] || [ "$RC8b" != "0" ]; then R8_NOTE=1; else R8_NOTE=0; fi
# 棘轮上调 ⇒ 判红（存量债档的**确定性子集**：清理进度回退不是存量债）
if [ "$R8_BLOCKED" = "1" ]; then
  echo "   ⛔ 闸⑧ 判不了（rc=2 · ⑧a=${RC8a} ⑧b=${RC8b} ⑧c=${RC8c} ⑧d=${RC8d} ⑧e=${RC8e}）⇒ 记 BLOCKED（缺件 ≠ 绿 · 不许当绿）"
  echo "      ★ **可接受失败只有一种 = \`rc=2\`**（缺件 / 判不了 = 「不给结论」）—— 照旧拦推送"
  BLOCKED=1
elif [ "$R8_TRI_FAIL" = "1" ]; then
  echo "   ✗ 闸⑧ **阻断档**不过（⑧c=${RC8c} ⑧d=${RC8d} ⑧e=${RC8e}）⇒ **FAIL · 独立非零 · 不得折成 \`rc=0\`**"
  if [ "$RC8e" != "0" ]; then echo "      ★ ⑧e 补救命令：\`zerg gate check gen-cli-reference --emit\`（改命令面必须同批重生成）"; fi
  FAIL=1
elif [ "$R8_RATCHET_RAISED" = "1" ]; then
  echo "   ✗ 闸⑧ **存量债棘轮上调**（现读 ${R8_STALE} 件 > 初值 ${R8_STALE_RATCHET} 件）⇒ FAIL（只许降不许升）"
  FAIL=1
else
  if [ "$R8_NOTE" = "1" ]; then
    echo "   △ 闸⑧ **报告档**有提示（⑧a=${RC8a} ⑧b=${RC8b} · 阻断档 ⑧c/⑧d/⑧e 全绿 ⇒ 报告档 = **REPORT**）"
    echo "      ★ 报告档**不是豁免档**：**不可接受三条** = 「本跑有提示」✗ /「已知落后一版」✗ /「只有 docs 面」✗"
    echo "      ★ 第二刀（⑧a/⑧b① 存量债升档）**本笔不落** —— 条件 = 该条现跑 \`rc=0\`"
  else
    echo "   ✅ 闸⑧ **PASS**（无漂移 · 五条判据 ⑧a–⑧e 全绿 · 棘轮 ${R8_STALE:-?} ≤ ${R8_STALE_RATCHET}）"
  fi
fi

if [ "$FAIL" != "0" ]; then echo "❌ 发布前置未过 ⇒ 不得推送"; exit 1; fi
if [ "$BLOCKED" != "0" ]; then
  echo "⚠ 有闸「不给结论」（缺件/判不了 ⇒ BLOCKED）⇒ 也不得推送（rc=2）—— 补齐缺件后再跑"
  exit 2
fi
if [ "$R8_NOTE" != "0" ]; then
  echo "✅ 八道阻断闸全过（闸⑧ 的**报告档**报了提示 · 阻断档 ⑧c/⑧d/⑧e 全绿 · 不拦推送）⇒ 允许推送"
else
  echo "✅ 九道闸全过 ⇒ 允许推送"
fi
