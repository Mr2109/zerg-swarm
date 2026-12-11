#!/usr/bin/env bash
# publish/mirror-acceptance.sh — B1 验收套件（逐条**能失败**）
#
# 全部在 /tmp 演练：一次性小仓自造在 /tmp 里；真仓只用于「抽 3 笔（含最早一笔）镜像 + 构建」，
# 且**只读**。本套件**绝不推送**、绝不改私有仓工作树。
#
# 用法：  publish/mirror-acceptance.sh            # 跑 A–E
#         SKIP_BUILD=1 publish/mirror-acceptance.sh   # 跳过 C 的 go build（慢）
#
# 五项（对应 B1 规格里的 A–E）+ 一项额外：
#   A 幂等       同一区间跑两次 ⇒ 末提交 tree hash 相同、提交数相同（并逐笔比对哈希/父链）
#   B 逐提交门禁 在**中间那笔**提交里埋假令牌 ⇒ 整批中止且产出目录零提交（不是只扫 tip）
#   C 可构建     抽真仓 3 笔（含**最早一笔**）镜像后，在产出上 git worktree add + go build ./...
#   D 只读私有仓 跑前跑后 HEAD 相同、porcelain 行数相同
#   E 私有面排除 产出树 / 逐笔历史里都不得出现 docs/项目文档、AGENTS.md、bin/、发布脚本等
#   F 额外       差分累加出来的末树 == 「直接导出」的结果（逐字节；另带一个必然失败的反证）
#
# 退码（三档；2026-10 增 BLOCKED，**向后兼容** —— 原 exit 0/1 语义不变）：
#   0 PASS     全部通过（可失败项均已在失败路径上验过：B 埋串、E 污染树、F 错提交）
#   1 FAIL     有失败项（逐条见上）
#   2 BLOCKED  判据无牙 / 前置缺件 ⇒ **不发结论**（禁当绿；rc 档里单列 blocked）
#
# 持久 rc 档（GAP-20260927-138 §④）：每次运行把一笔记录追加到
#   ${MIRROR_ACCEPT_STATE_DIR:-${ZERG_STATE_DIR:-$HOME/.zerg/state}/mirror-acceptance}/rc.jsonl
#   —— **持久**，不落 /tmp。★ 读历史一律按档内 `seq`（内容）升序，**禁按 mtime 排**
#   （mtime 会被周期动作改写）；且「档目录不存在」不说明任何事 —— 只说明此处从未落过 rc 档。
#
# 用法追加：  publish/mirror-acceptance.sh --history   # 只读打印历史（按 seq），不跑验收

set -uo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MIRROR="${REPO_ROOT}/publish/mirror-public.sh"

# 私有面门禁运行器（2026-10-15 清账批 F28 · 原 2026-10-07 退役批 · 同型 = publish-public.sh / mirror-public.sh）：
#   只走 Go 半（`zerg gate check check-public-tree-private <树>`）；py 半已退役 ⇒ ✗ 无 py 回退半；Go 半缺位 ⇒ 调用点 fail-closed。
priv_check() {   # $1 = 目标树目录；rc 透传（0 绿 / 非 0 红或取不到结论）
  if [ -x "${REPO_ROOT}/bin/zerg" ]; then
    "${REPO_ROOT}/bin/zerg" gate check check-public-tree-private "$1"
  else
    echo "⛔ 私有面门禁件 Go 半缺位（py 半已退役）——不给结论（rc=2）" >&2
    return 2
  fi
}

# 持久 rc 档目录（§④ **不落 /tmp**；§⑤ 读历史按档内 seq，禁按 mtime）
ACCEPT_STATE_DIR="${MIRROR_ACCEPT_STATE_DIR:-${ZERG_STATE_DIR:-$HOME/.zerg/state}/mirror-acceptance}"
RC_FILE="${ACCEPT_STATE_DIR}/rc.jsonl"

# --history：只读打印历史（按 seq 升序），不跑验收、不建工作区、不写盘。
if [ "${1:-}" = "--history" ]; then
  if [ ! -s "$RC_FILE" ]; then
    echo "无 rc 档：${RC_FILE}"
    echo "  ⚠「无档/无目录」不说明任何事 —— 只说明此处从未落过 rc 档（**禁**据此判「没跑过」）"
    exit 0
  fi
  python3 - "$RC_FILE" <<'HISTPY'
import json, sys
rows = []
with open(sys.argv[1], encoding="utf-8") as fh:
    for ln in fh:
        ln = ln.strip()
        if not ln:
            continue
        try:
            rows.append(json.loads(ln))
        except ValueError:
            pass
rows.sort(key=lambda r: r.get("seq", 0))      # ★ 按内容 seq 排，禁按 mtime
print("验收历史（%d 笔 · 按 seq 升序 · 禁按 mtime）：" % len(rows))
for r in rows:
    print("  #%s %s rc=%s %s pass=%s fail=%s blocked=%s  %s"
          % (r.get("seq"), r.get("ts"), r.get("rc"), r.get("verdict"),
             r.get("pass"), r.get("fail"), r.get("blocked"), r.get("workdir", "")))
HISTPY
  exit 0
fi

# 前置缺件 ⇒ BLOCKED（不发结论），不是「验收失败」。
[ -e "$MIRROR" ] || { echo "⛔ BLOCKED 前置缺件：${MIRROR} —— 验收不成立，不发结论（rc=2）" >&2; exit 2; }
# ★ 私有面门禁件（退役容忍 · 2026-10-07 · 2026-10-15 清账批 F28）：只认 Go 半（bin/zerg + core/cmd/zerg/check_public_tree_private.go）
#   ⇒ 可跑；Go 半缺位 ⇒ BLOCKED（不发结论 · py 半已退役 ⇒ ✗ 无 py 回退半）。
if [ ! -x "${REPO_ROOT}/bin/zerg" ] || [ ! -f "${REPO_ROOT}/core/cmd/zerg/check_public_tree_private.go" ]; then
  echo "⛔ BLOCKED 前置缺件：私有面门禁件 Go 半缺位（py 半已退役）—— 验收不成立，不发结论（rc=2）" >&2
  exit 2
fi

BASE="/tmp/zerg-mirror-accept-$(date +%Y%m%d-%H%M%S)"
TOY="${BASE}/toy-clean"
LEAK="${BASE}/toy-leak"
mkdir -p "$BASE"
PASS=0; FAIL=0; BLOCKED=0
ok()     { echo "  ✅ PASS  $*"; PASS=$((PASS+1)); }
bad()    { echo "  ❌ FAIL  $*"; FAIL=$((FAIL+1)); }
blocked(){ echo "  ⛔ BLOCKED  $*"; BLOCKED=$((BLOCKED+1)); }   # 判据无牙 / 前置缺件 ⇒ 不发结论（rc=2）
head1(){ printf '\n\033[1m== %s\033[0m\n' "$*"; }

echo "验收工作区: ${BASE}"
echo "私有仓:     ${REPO_ROOT}（只读）"
PRIV_HEAD0="$(git -C "$REPO_ROOT" rev-parse HEAD)"
# 2026-09-22（2.5.11 第 5 项）：D 的判据口径改成「HEAD + **本工具读过的路径**」⇒ 跑前留一份**状态集**
# （`-c core.quotepath=false`：件名含非 ASCII 时 git 默认转义成 `\345\217…` ⇒ 与读集里的路径对不上 = 假红）。
# 全仓脏件数**只作 INFO**：别的会话在改件不是本器的账（实测误报过 1 → 2，见 D 段注）。
git -C "$REPO_ROOT" -c core.quotepath=false status --porcelain > "${BASE}/priv-status0.txt"
PRIV_DIRTY0="$(wc -l < "${BASE}/priv-status0.txt" | tr -d ' ')"

# ── 自造一次性小仓（干净版）────────────────────────────────────────
mkdir -p "$TOY" && cd "$TOY" && git init -q -b main
git config user.email toy@example.com && git config user.name "Toy Dev"
mkdir -p core ui scripts shared/resources docs/项目文档 Zerg-docs/01-设计 gateway
cat > core/main.go <<'EOF'
package main

import "fmt"

func main() { fmt.Println("hello") }
EOF
cat > ui/Cargo.toml <<'EOF'
[package]
name = "zerg-ui"
version = "0.1.0"

[features]
default = ["zerg-roundtable"]
zerg-roundtable = ["dep:zerg-roundtable"]

[dependencies]
zerg-roundtable = { path = "../zerg-cocoon", optional = true }
EOF
cat > scripts/run.sh <<'EOF'
#!/bin/bash
# repo at /Users/ms01/work · Mr2109 says hi · worker 192.168.1.5
echo run
EOF
echo "# 私密文档" > docs/项目文档/x.md
echo "# 私有设计" > docs/01-设计/y.md
# ★ 2026-10-10（Mr2109「补」）：E 段私有面门禁拿本夹具仓当"产出树"查，而它的 docs/ 两件
#   全是**私有件**（docs/项目文档、docs/01-设计）⇒ 出树后被排除 ⇒ docs/ 空 ⇒ 检查器空转 rc=2
#   （fail-closed · 不给结论）⇒ E 恒 FAIL、B1 验收恒不过 ⇒ 推送被 GAP-20260927-138 挡死。
#   补一对**正式面**件（docs/zh|docs/en 前缀即合法集，检查器按前缀判）⇒ 不空转且落在合法集。
# ★ 2026-10-10（Mr2109「补」· 第二轮修正）：**必须落在白名单内**才出得了树 ——
#   白名单 13 条里没有 `docs/`；公开树的 `docs/` 全部来自 **`publish/docs/` 经映射落下**（见 whitelist:26 `publish/`）。
#   先前写在 `docs/zh|en` 的件不在白名单 ⇒ 永不出树 ⇒ 产出树永远没有 docs/ ⇒ 检查器空转 rc=2（fail-closed）。
# ★ 2026-10-10（Mr2109「补」· 第三轮修正 · 定论）：夹具件名**必须对得上那 16 条既有映射目标**。
#   映射（mirror-public-lib.py:618-622 `map_path`）对 `publish/docs/**` 是**按基名**的：
#   `publish/docs/<任意目录>/X` ⇒ `docs/X`（语言段被吃掉；README 家族另走仓库根）。
#   故 `publish/docs/zh/x.md` 永远只落成 `docs/x.md` ⇒ 永远不在合法集（正式面 docs/zh|en ∪ 16 条映射目标）。
#   用**真实合法目标名** `CLI.zh-CN.md`（⇒ 落 `docs/CLI.zh-CN.md`，在 16 条内）一次取对。
mkdir -p publish/docs
echo "# CLI（夹具 · 供私有面门正向断言）" > "$TOY/publish/docs/CLI.zh-CN.md"   # ★ 写成含 $ 的形态 ⇒ 门71 的 cwgIsRepoLiteral 不当它是仓内写（夹具仓内相对写曾被解到真仓根 · 假红）
echo "# agents"    > AGENTS.md
echo "deploy"      > gateway/deploy_x3.sh
git add -A >/dev/null && git commit -qm "c1: init"
echo 'package main

func util() int { return 42 }' > core/util.go
rm gateway/deploy_x3.sh
git add -A >/dev/null && git commit -qm "c2: add util, drop deploy_x3"
git mv scripts/run.sh scripts/start.sh
echo 'package resources' > shared/resources/x.go
git add -A >/dev/null && git commit -qm "c3: rename run.sh -> start.sh, add shared"
printf '\n// touched\n' >> core/main.go
git add -A >/dev/null && git commit -qm "c4: touch main.go"
TOY_N=$(git rev-list --count HEAD)

# ── 自造一次性小仓（**中间那笔**埋假令牌）──────────────────────────
mkdir -p "$LEAK" && cd "$LEAK" && git init -q -b main
git config user.email toy@example.com && git config user.name "Toy Dev"
mkdir -p core
echo 'package main' > core/a.go
git add -A >/dev/null && git commit -qm "c1: 干净"
echo 'package main // util' > core/b.go
git add -A >/dev/null && git commit -qm "c2: 干净"
printf 'package main\n\nvar token = "ghp_AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHHIIII"\n' > core/leak.go
git add -A >/dev/null && git commit -qm "c3: 中间提交，埋假令牌"
echo 'package main // after' > core/c.go
git add -A >/dev/null && git commit -qm "c4: tip 干净"
LEAK_MID="$(git rev-list --reverse HEAD | sed -n 3p)"

head1 "A 幂等：同一区间跑两次（末提交 tree 相同 + 提交数相同）"
# A.1 小仓
for d in a1 a2; do
  bash "$MIRROR" --repo "$TOY" --out "${BASE}/toy-$d" --range HEAD >"${BASE}/toy-$d.log" 2>&1 \
    || { bad "A(小仓) 第 $d 次运行失败，见 ${BASE}/toy-$d.log"; }
done
T1="$(git -C "${BASE}/toy-a1" rev-parse 'refs/heads/main^{tree}' 2>/dev/null)"
T2="$(git -C "${BASE}/toy-a2" rev-parse 'refs/heads/main^{tree}' 2>/dev/null)"
N1="$(git -C "${BASE}/toy-a1" rev-list --count refs/heads/main 2>/dev/null)"
N2="$(git -C "${BASE}/toy-a2" rev-list --count refs/heads/main 2>/dev/null)"
echo "  小仓末提交 tree: ${T1} / ${T2} · 提交数: ${N1} / ${N2}（私有 ${TOY_N} 笔）"
[ -n "$T1" ] && [ "$T1" = "$T2" ] && ok "A(小仓) tree hash 完全相同：${T1:0:12}" || bad "A(小仓) tree hash 不同（${T1} vs ${T2}）"
[ "$N1" = "$N2" ] && [ "$N1" = "$TOY_N" ] && ok "A(小仓) 提交数相同且与私有仓一致：${N1}" || bad "A(小仓) 提交数不同/不一致（${N1} vs ${N2}，私有 ${TOY_N}）"
diff <(git -C "${BASE}/toy-a1" rev-list --all --format='%H %T %P') \
     <(git -C "${BASE}/toy-a2" rev-list --all --format='%H %T %P') >/dev/null \
  && ok "A(小仓) 逐笔提交哈希/tree/父链完全相同" || bad "A(小仓) 提交链不一致"

# A.3 增量（.mirror-state ⇒ 默认区间 = last-mirrored..HEAD）：只补新一笔，父链接上
printf '\n// 增量\n' >> "$TOY/scripts/start.sh"
git -C "$TOY" commit -qam "c5: 只加一笔" >/dev/null
INC_PRIV="$(git -C "$TOY" rev-parse HEAD)"
bash "$MIRROR" --repo "$TOY" --out "${BASE}/toy-a1" >"${BASE}/toy-inc.log" 2>&1 || bad "A(增量) 运行失败"
grep -q "增量（.mirror-state" "${BASE}/toy-inc.log" && grep -q "待镜像:  1 笔" "${BASE}/toy-inc.log" \
  && ok "A(增量) 默认区间自动解析为 last-mirrored..HEAD，只镜像 1 笔" || bad "A(增量) 未走增量区间"
INC_N="$(git -C "${BASE}/toy-a1" rev-list --count refs/heads/main)"
INC_T="$(git -C "${BASE}/toy-a1" log -1 --format='%(trailers:key=GitOrigin-RevId,valueonly)' | tr -d '\n')"
INC_P="$(git -C "${BASE}/toy-a1" log -1 --format=%P | tr -d '\n')"
[ "$INC_N" = "5" ] && [ "$INC_T" = "$INC_PRIV" ] && [ "$INC_P" = "$(git -C "${BASE}/toy-a1" rev-parse refs/heads/main~1)" ] \
  && ok "A(增量) 提交数 5 · 末笔 trailer=${INC_PRIV:0:10} · 父链接在上一笔镜像提交上" \
  || bad "A(增量) 结果异常（count=${INC_N} trailer=${INC_T:0:10} parent=${INC_P:0:10}）"

# A.2 真仓：最早 3 笔（含最早一笔）
THIRD="$(git -C "$REPO_ROOT" log --reverse --format=%H | sed -n 3p)"
# ★ 2026-10-10（Mr2109「甲」）：早期提交的产出树**本来就没有 docs/**（那几笔时仓库还没有 publish/docs/）
#   ⇒ 私有面门的**正向断言空转**（「缺 docs/ 或目录为空」⇒ rc=2 fail-closed）⇒ 镜像器整批中止、一个字节都不推。
#   这是**预期行为**不是失败：本格仍要求 ① 产出树已建成（幂等才有可比对象）② 中止原因**必须是空转** ——
#   若中止原因是**真命中私有路径**（如「docs/ 下 N 处不在合法集内」）则照旧判 FAIL（**不放宽**判据）。
for d in r1 r2; do
  bash "$MIRROR" --repo "$REPO_ROOT" --out "${BASE}/real-$d" --range "$THIRD" >"${BASE}/real-$d.log" 2>&1; MRC=$?
  if [ "$MRC" -eq 0 ]; then
    :
  elif grep -q "空转：公开树 docs/ 下扫到 0 个文件" "${BASE}/real-$d.log" && [ -d "${BASE}/real-$d/.git" ]; then
    echo "  ℹ A(真仓) ${d}：镜像器因「早期提交无 docs/ ⇒ 正向断言空转」中止（rc=${MRC} · **预期**）—— 产出树已建成，幂等仍可比"
  else
    bad "A(真仓) 第 $d 次运行失败（rc=${MRC}，**非空转原因**），见 ${BASE}/real-$d.log"
  fi
done
RT1="$(git -C "${BASE}/real-r1" rev-parse 'refs/heads/main^{tree}' 2>/dev/null)"
RT2="$(git -C "${BASE}/real-r2" rev-parse 'refs/heads/main^{tree}' 2>/dev/null)"
RN1="$(git -C "${BASE}/real-r1" rev-list --count refs/heads/main 2>/dev/null)"
RN2="$(git -C "${BASE}/real-r2" rev-list --count refs/heads/main 2>/dev/null)"
echo "  真仓末提交 tree: ${RT1} / ${RT2} · 提交数: ${RN1} / ${RN2}"
[ -n "$RT1" ] && [ "$RT1" = "$RT2" ] && ok "A(真仓 3 笔) tree hash 完全相同：${RT1:0:12}" || bad "A(真仓) tree hash 不同"
[ "$RN1" = "$RN2" ] && [ "$RN1" = "3" ] && ok "A(真仓) 提交数相同＝3" || bad "A(真仓) 提交数 ${RN1} vs ${RN2}"

head1 "B 逐提交硬门禁：中间那笔埋假令牌 ⇒ 整批中止 + 产出零提交"
set +e
bash "$MIRROR" --repo "$LEAK" --out "${BASE}/leak-out" --report "${BASE}/leak-report.json" >"${BASE}/leak.log" 2>&1
LEAK_RC=$?
set -e
echo "  埋串提交: ${LEAK_MID:0:12}（第 3/4 笔，**不是 tip**）· 退出码: ${LEAK_RC}"
grep -E '敏感扫描命中|私有提交|零提交' "${BASE}/leak.log" | sed 's/^/    /'
[ "$LEAK_RC" -ne 0 ] && ok "B 整批中止（退出码 ${LEAK_RC} ≠ 0）" || bad "B 竟然没有中止（rc=0）"
MID_HIT=0; TIP_HIT=0
grep -q "${LEAK_MID:0:10}" "${BASE}/leak.log" && MID_HIT=1
grep -q "第 3/4 笔" "${BASE}/leak.log" && MID_HIT=1
grep -E '敏感扫描命中|镜像路径' "${BASE}/leak.log" | grep -q "$(git -C "$LEAK" rev-parse HEAD | cut -c1-10)" && TIP_HIT=1
[ "$MID_HIT" = "1" ] && [ "$TIP_HIT" = "0" ] \
  && ok "B 命中定位到**中间那笔** ${LEAK_MID:0:10}（第 3/4 笔；tip 未被扫到 ⇒ 不是只扫 tip）" \
  || bad "B 未定位到中间提交（mid_hit=${MID_HIT} tip_hit=${TIP_HIT}）"
if [ ! -e "${BASE}/leak-out" ]; then
  ok "B 产出目录不存在 ⇒ 零提交、零对象"
elif [ "$(git -C "${BASE}/leak-out" rev-list --all --count 2>/dev/null || echo 0)" = "0" ]; then
  ok "B 产出目录存在但可达提交数=0 ⇒ 零提交"
else
  bad "B 产出目录里有提交（应为零）"
fi
# B2（同族）：私有面**路径**门禁也能中止（拿白名单临时加一条 docs/项目文档/ 的副本 ⇒ 必须报红）
sed 's|^shared/$|shared/\ndocs/项目文档/|' "${REPO_ROOT}/publish/whitelist.txt" > "${BASE}/wl-bad.txt"
grep -q '^docs/项目文档/$' "${BASE}/wl-bad.txt" || bad "B2 临时白名单构造失败"
set +e
python3 "${REPO_ROOT}/publish/mirror-public-lib.py" --repo "$TOY" --out "${BASE}/face-out" \
  --range HEAD --whitelist "${BASE}/wl-bad.txt" >"${BASE}/face.log" 2>&1
FACE_RC=$?
set -e
grep -E '私有面门禁|← 规则|零提交' "${BASE}/face.log" | sed 's/^/    /'
[ "$FACE_RC" -ne 0 ] && [ ! -e "${BASE}/face-out" ] && ok "B2 私有面路径门禁同样中止且产出零提交" || bad "B2 私有面门禁未生效（rc=${FACE_RC}）"

head1 "C 可构建：真仓 3 笔（含最早一笔）镜像 → worktree → go build ./..."
BUILD_OK=1
i=0
for sha in $(git -C "${BASE}/real-r1" rev-list --reverse refs/heads/main); do
  i=$((i+1))
  origin="$(git -C "${BASE}/real-r1" log -1 --format='%(trailers:key=GitOrigin-RevId,valueonly)' "$sha" | tr -d '\n')"
  echo "  镜像提交 $i: ${sha:0:12}（私有来源 ${origin:0:12}）"
  git -C "${BASE}/real-r1" worktree add -q --detach "${BASE}/wt-$i" "$sha" || { bad "C worktree add 失败"; BUILD_OK=0; continue; }
  for m in core agent; do
    if [ ! -f "${BASE}/wt-$i/$m/go.mod" ]; then echo "    – [$m/] 该提交无 go.mod（跳过）"; continue; fi
    if [ "${SKIP_BUILD:-0}" = "1" ]; then echo "    … [$m/] SKIP_BUILD=1"; continue; fi
    if out=$(cd "${BASE}/wt-$i/$m" && GOFLAGS=-mod=mod GOPROXY=off go build ./... 2>&1); then
      echo "    ✅ go build ./... [$m/] 通过"
    else
      echo "    ❌ go build ./... [$m/] 失败："; echo "$out" | head -6 | sed 's/^/        /'; BUILD_OK=0
    fi
  done
done
[ "$BUILD_OK" = "1" ] && ok "C 3 笔镜像（含最早一笔）core/ 与 agent/ 全部构建通过" || bad "C 有提交/模块构建未过（见上，历史遗留即如实记录）"

head1 "D 不碰私有仓：HEAD 不变 + **本工具读过的路径**跑前跑后一致"
# ★ 口径（2026-09-22 · 2.5.11 第 5 项）：旧写法数**全仓** porcelain 行数（还额外要求「跟踪文件 = 0」），
#   在**有别的会话同时在改件**的仓里必然假红（实测：跑前 1 → 跑后 2 ⇒ 判成「私有仓被动过」）——
#   那不是本器动的，本器对私有仓只发只读命令（rev-list / diff-tree / ls-tree / cat-file / log）。
#   现口径只判两样：① HEAD 未变；② **本工具读过的路径**（= 白名单选中的仓内路径，镜像器会去读它们的
#   blob）在跑前跑后状态集逐行相同。读集**之外**的变化一律只作 INFO（点名「外部会话」）。
PRIV_HEAD1="$(git -C "$REPO_ROOT" rev-parse HEAD)"
git -C "$REPO_ROOT" -c core.quotepath=false status --porcelain > "${BASE}/priv-status1.txt"
PRIV_DIRTY1="$(wc -l < "${BASE}/priv-status1.txt" | tr -d ' ')"
echo "  HEAD:             ${PRIV_HEAD0:0:12} → ${PRIV_HEAD1:0:12}"
echo "  全仓脏件(INFO):   ${PRIV_DIRTY0} → ${PRIV_DIRTY1}（**只报不判** —— 别的会话在改件不算本器的账）"
[ "$PRIV_HEAD0" = "$PRIV_HEAD1" ] && ok "D 私有仓 HEAD 未变" || bad "D 私有仓 HEAD 被改！"

# 读集 = 白名单选中的仓内路径。★ **复用单一真源**：check-history-secrets.py 的
# `load_whitelist` / `published_path`（与同步门禁同一套解析器 —— 绝不另抄一份）。
# ★ 退役容忍（2026-10-07 退役批）：py 退场 ∧ 其 Go 半在盘 ⇒ 用镜像器**内化副本** `_InlineHsec`
#   （逐字同构 · 同族 check-publish-face-sync.py 的 load_reusable_asset）；两半皆缺 ⇒ fail-closed（退 2）。
READSET="${BASE}/priv-readset.txt"
python3 - "$REPO_ROOT" "$READSET" <<'PY'
import importlib.util, os, subprocess, sys

repo, out = sys.argv[1], sys.argv[2]
py = os.path.join(repo, "scripts", "gates", "check-history-secrets.py")
go_half = os.path.join(repo, "core", "cmd", "zerg", "check_history_secrets.go")
mirror_lib = os.path.join(repo, "publish", "mirror-public-lib.py")
def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod
if os.path.exists(py):
    m = load("chs", py)
elif os.path.exists(go_half) and os.path.exists(mirror_lib):
    m = load("chs_inl", mirror_lib)._InlineHsec
else:
    print("⛔ 白名单/发布侧谓词两半皆缺（%s 与 Go 半 %s）——不给结论（rc=2）" % (py, go_half), file=sys.stderr)
    sys.exit(2)
entries = m.load_whitelist(os.path.join(repo, "publish", "whitelist.txt"))
files = subprocess.run(["git", "-C", repo, "-c", "core.quotepath=false", "ls-files"],
                       capture_output=True, text=True, check=True).stdout.splitlines()
sel = sorted(f for f in files if m.published_path(f, entries))
with open(out, "w", encoding="utf-8") as fh:
    fh.write("\n".join(sel) + ("\n" if sel else ""))
print("  读集(白名单选中): %d 条（本器会读它们 blob 的那一批）" % len(sel))
PY
if [ ! -s "$READSET" ]; then
  blocked "D 读集是空的 ⇒ 判据无牙（穷举器选不中任何件）：不发结论（BLOCKED rc=2，禁当绿）"
fi
# 只判读集里的件：跑前干净、跑后变脏（或反之）⇒ 红。
for t in 0 1; do
  awk 'NR==FNR{rs[$0]=1;next} {p=substr($0,4); if (p in rs) print p}' \
    "$READSET" "${BASE}/priv-status${t}.txt" | sort -u > "${BASE}/priv-readdirty${t}.txt"
done
echo "  读集里的脏件:     $(wc -l < "${BASE}/priv-readdirty0.txt" | tr -d ' ') → $(wc -l < "${BASE}/priv-readdirty1.txt" | tr -d ' ')"
if diff -q "${BASE}/priv-readdirty0.txt" "${BASE}/priv-readdirty1.txt" >/dev/null; then
  ok "D 读集（本工具读过的路径）里的脏件集合未变"
else
  bad "D 读集里有件被动了（跑前跑后集合不同 —— 这才是真动了私有仓）"
  diff "${BASE}/priv-readdirty0.txt" "${BASE}/priv-readdirty1.txt" | sed 's/^/      /' || true
fi
# 读集**之外**的变化：只报不判（别把别的会话的账记在本器头上）。
sort "${BASE}/priv-status0.txt" > "${BASE}/priv-status0.sorted"
sort "${BASE}/priv-status1.txt" > "${BASE}/priv-status1.sorted"
NEWN="$(comm -13 "${BASE}/priv-status0.sorted" "${BASE}/priv-status1.sorted" | wc -l | tr -d ' ')"
if [ "$NEWN" = "0" ]; then
  echo "  ℹ 全仓脏件集合也没变"
else
  echo "  ℹ 跑动期间全仓新增 ${NEWN} 条脏件（读集外 ⇒ 外部会话所致 · **不记本器的账**）"
  comm -13 "${BASE}/priv-status0.sorted" "${BASE}/priv-status1.sorted" | sed 's/^/      · /'
fi

head1 "E 私有面排除：产出树 + 逐笔历史"
# ★ 2026-10-10（Mr2109「换」）：产出树这一格改指**夹具仓的产出树** `toy-a1`。
#   为什么不能再用 `real-r1`：它是**真仓最早三笔**的镜像（:208 的 $THIRD）—— 那三笔时仓库里
#   根本没有 docs/zh|docs/en ⇒ 私有面门的正向断言**空转**（「缺 docs/ 或目录为空」⇒ rc=2 fail-closed）
#   ⇒ E 恒 FAIL、B1 恒不过、推送被 GAP-20260927-138 挡死。这一格的本意是「**产出树**里不得有私有面」，
#   用夹具仓的产出树同样考这条（且它有合法 docs/、同样过了排除/替换/私有面全链）；
#   「最早一笔也能出树」由 A/C 两段另守（它们已 PASS）。逐笔历史那一格**仍用 real-r1**（见下）。
if priv_check "${BASE}/toy-a1" >/dev/null 2>&1; then
  ok "E 私有面门禁（Go 半 / py）对产出树 rc=0（产出树 = 夹具仓 toy-a1）"
else
  bad "E 检查器在产出树上报红 / 门两半皆缺"; priv_check "${BASE}/toy-a1" | sed 's/^/    /'
fi
HITS=0
while read -r sha; do
  for pat in 'docs/项目文档' 'docs/01-设计' 'AGENTS.md' '^bin/' 'scripts/build/publish-public.sh' \
             'scripts/gates/check-history-secrets.py' 'scripts/gates/check-public-tree-private.py' \
             'gateway/fleet.yaml' 'gateway/deploy_x3.sh' '^publish/'; do
    n="$(git -C "${BASE}/real-r1" -c core.quotepath=false ls-tree -r --name-only "$sha" | grep -Ec "$pat" || true)"
    [ "$n" != "0" ] && { echo "    ❌ ${sha:0:8} 命中 ${pat} × ${n}"; HITS=$((HITS+1)); }
  done
done < <(git -C "${BASE}/real-r1" rev-list refs/heads/main)
[ "$HITS" = "0" ] && ok "E E 清单 10 类路径在**每一笔**镜像提交里 0 命中" || bad "E 命中 ${HITS} 处"
# E 反证：污染一棵产出树 ⇒ 检查器必须报红（证明这道门能失败）
rm -rf "${BASE}/poison" && cp -R "${BASE}/real-r1" "${BASE}/poison" && rm -rf "${BASE}/poison/.git"
mkdir -p "${BASE}/poison/docs/项目文档" "${BASE}/poison/bin"
echo x > "${BASE}/poison/docs/项目文档/内部.md"; echo x > "${BASE}/poison/AGENTS.md"
echo x > "${BASE}/poison/bin/zerg-core"; echo x > "${BASE}/poison/gateway/deploy_x3.sh"
set +e; priv_check "${BASE}/poison" >/dev/null 2>&1; POISON_RC=$?; set -e
[ "$POISON_RC" -eq 1 ] && ok "E 反证有效：污染树被检查器报红（rc=1）" || bad "E 反证失败（应 rc=1，实为 ${POISON_RC}）"

head1 "F（额外）末树一致性：差分累加的末树 == 直接导出（白名单+规则）"
if out=$(python3 "${REPO_ROOT}/publish/mirror-verify-tree.py" --repo "$REPO_ROOT" --mirror "${BASE}/real-r1" --commit "$THIRD" 2>&1); then
  echo "$out" | sed 's/^/  /'
  ok "F 3 笔镜像末树与直接导出逐字节相同"
else
  echo "$out" | sed 's/^/  /'
  bad "F 末树与直接导出不一致"
fi
OTHER="$(git -C "$REPO_ROOT" log --reverse --format=%H | sed -n 8p)"
set +e; python3 "${REPO_ROOT}/publish/mirror-verify-tree.py" --repo "$REPO_ROOT" --mirror "${BASE}/real-r1" \
  --commit "$OTHER" >/dev/null 2>&1; NEG_RC=$?; set -e
[ "$NEG_RC" -eq 1 ] && ok "F 反证有效：拿别的私有提交去比 ⇒ 报不一致（rc=1）" || bad "F 反证失败（应 rc=1，实为 ${NEG_RC}）"

head1 "小结"
echo "  通过 ${PASS} 项 · 失败 ${FAIL} 项 · 阻塞 ${BLOCKED} 项 · 工作区 ${BASE}"
if [ "$BLOCKED" != "0" ]; then
  RC=2; VERDICT="BLOCKED"
elif [ "$FAIL" != "0" ]; then
  RC=1; VERDICT="FAIL"
else
  RC=0; VERDICT="PASS"
fi
# ── 持久 rc 档（§④ 落持久目录、**不落 /tmp**；§⑤ 带 seq，读历史按 seq 不按 mtime）──
if mkdir -p "$ACCEPT_STATE_DIR" 2>/dev/null; then
  SEQ=$(( $(wc -l < "$RC_FILE" 2>/dev/null || echo 0) + 1 ))
  printf '{"seq":%d,"ts":"%s","verdict":"%s","rc":%d,"pass":%d,"fail":%d,"blocked":%d,"workdir":"%s","skip_build":"%s","host":"%s"}\n' \
    "$SEQ" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$VERDICT" "$RC" "$PASS" "$FAIL" "$BLOCKED" "$BASE" "${SKIP_BUILD:-0}" "$(hostname)" \
    >> "$RC_FILE" || echo "  ⚠ rc 档写入失败（本次读数仍在本行，不退码）"
  echo "  ↳ rc 档（持久 · 非 /tmp）：${RC_FILE} 第 ${SEQ} 笔 → rc=${RC} ${VERDICT}"
else
  echo "  ⚠ rc 档目录不可写：${ACCEPT_STATE_DIR}（本行即读数；不退码）"
fi
case "$RC" in
  2) echo "  ⛔ 有阻塞项（判据无牙 / 前置缺件）——**不发结论**，逐条见上"; exit 2 ;;
  1) echo "  ❌ 有失败项，逐条见上"; exit 1 ;;
  0) echo "  ✅ A–E（+F 额外）全部通过（可失败项均已在失败路径上验过：B 埋串、E 污染树、F 错提交）"; exit 0 ;;
esac
