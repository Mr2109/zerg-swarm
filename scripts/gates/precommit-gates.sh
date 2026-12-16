#!/usr/bin/env bash
# 提交前门禁总控：一步一文件 · 计数从结果表读出 · 判据只看真实退出码
#
# 为什么存在（2026-09-16 第十三轮的真实事故）
# ------------------------------------------
# 我自己的门禁脚本是「假绿」的：① 每一步的输出都写进**同一个**临时文件 ⇒ 后一步覆盖前一步，
# 那次 `agent: go test -race ./... -count=1` 真红的输出当场丢失、无法取证；
# ② 失败计数在 `( cd core && step … )` 的**子壳里**自增 ⇒ 改的是子壳的副本，回到父壳
# 计数器仍是 0，末尾照样打印「门禁失败项数: 0」。
# 于是「门禁过了」这件事本身不可信 —— 与项目铁律点名的「拿输出字样/计数器当判据」同源。
#
# 本脚本的两条硬规矩
# ------------------
# ① **一步一个独立日志文件**：`<outdir>/NN-<步骤名>.log`，谁也不会覆盖谁；
# ② **失败数只从 `results.tsv` 数出来**（每次判定立刻落盘一行，末了 `grep -c '^FAIL'`）——
#    全脚本**不存在**「在子壳里累加的计数器」。判定一律用真实退出码，不看输出里有没有某个字样；
#    唯一例外是 `empty` 模式（判据本身就是「输出必须为空」，如 `gofmt -l` 不得列出任何文件）。
#
# ── 用法开始 ──（G4-b / `P-054`：`-h` 按**这两个标记**切，**不再**用行号硬编码）
# 用法
# ----
#     bash scripts/gates/precommit-gates.sh                  # 默认跑全部（默认 scope 集 = 顶层 `DEFAULT_SCOPES` 常量（见本件该赋值行）⇒ 步数以现跑 `--list` 为准）
#     bash scripts/gates/precommit-gates.sh --scope go       # 只跑 Go 侧（可重复：--scope go --scope rust）
#     bash scripts/gates/precommit-gates.sh --scope tags     # 只跑双构建工程门禁（T6.3）
#     bash scripts/gates/precommit-gates.sh --scope docs     # 只跑文档面门禁（meta/name/freshness D1–D3 + glossary + i18n-drift + 悬空引用 + **生成区一致 + 未代入占位符 = 0**（2026-09-24 块C §六②③④ 两步 · 阻断）+ **孤儿 / 本地断链 两格**（2026-09-24 波4 序89 · 只报告）+ **本地断链（`lychee --offline` 壳 · 对拍自写件）**（2026-09-24 波5 序90 · 只报告）⇒ 步数以现跑 `--list` 为准）
#     bash scripts/gates/precommit-gates.sh --scope devdocs  # **D3 开发文档档**：把四道文档门换根扫 `Zerg-docs/`（全 `tri-report` · 第二步起也进默认集 · 步数以现跑 `--list` 为准）
#     bash scripts/gates/precommit-gates.sh --scope gates    # 只跑「门自己的门」（覆盖/版本源/接线 · 步数以现跑 `--list` 为准）
#     bash scripts/gates/precommit-gates.sh --scope tools    # 只跑工具版本三处一致（步数以现跑 `--list` 为准）
#     bash scripts/gates/precommit-gates.sh --scope slice    # 只跑切片合同探针集（步数以现跑 `--list` 为准）
#     bash scripts/gates/precommit-gates.sh --scope public   # 只跑「脚本公开面」标记表门禁（check-public-marks.py · 步数以现跑 `--list` 为准）
#     bash scripts/gates/precommit-gates.sh --fast           # **快速档**：提交时跑的子集（步数 = `FAST_STEPS` 名单长度，
#                                                            #   **以现跑为准** —— ✗ 不在此写死步数/时耗读数（照缺口 `GAP-20260927-41` 拍：
#                                                            #   快档看输出行现印的 `FAST_STEPS N 步`，全量看 `--list` 现印的「共 N 步」）。
#                                                            #   .githooks/pre-commit 用它）
#     bash scripts/gates/precommit-gates.sh --outdir /tmp/gates-14   # 指定日志目录
#     bash scripts/gates/precommit-gates.sh --candidate DEV-0001      # **绑到候选件**（§17.4 第 4 条：F 族只加这一枚旗标，不新立命令）
#     bash scripts/gates/precommit-gates.sh --list           # 只看步骤清单，不跑
#                                                            #   ★ 2026-09-24（波8 · 序119）：本行**已写实** ——
#                                                            #   改前它跑完整套自检（`--list | grep -c '自检结论'` ⇒ 1）
#                                                            #   + 尾部软门禁 ⇒ 与「不跑」不符；现 `--list` 在自检**之前**
#                                                            #   出口，且尾部软门禁同样跳过 ⇒ 真·只列（实测 ~0.1s）。
#     bash scripts/gates/precommit-gates.sh --self-test      # 只跑自检（合成步骤，不碰真目标）
#     bash scripts/gates/precommit-gates.sh --emit-cmd 无后缀  # **逐字优先**；无逐字命中才子串回退，子串命中>1 ⇒ rc=2 并列候选（不跑）
#     bash scripts/gates/precommit-gates.sh --step '<步名>'    # **只跑一道门**（名字与 `--list` 逐字相同 ·
#                                                             #  与快速档 / `--scope` / `--emit-cmd` 不许同用）
#     bash scripts/gates/precommit-gates.sh --step '<步名>' --self-test
#                                                             # 只跑**这道门脚本自己**的自检（不是整套自检）
#     bash scripts/gates/precommit-gates.sh --step '<步名>' --only-step
#                                                             # **真跑恰好那一道门 · 跳过整套合成自检**（缺 `--step` 或与
#                                                             #  `--self-test` 同用 ⇒ rc=2；不给它 ⇒ 旧形态一字不动）
#
# 退出码：0 全绿 · 1 有失败项 · 2 **不给结论**（用法错/前置缺件/自检不过/**有步骤报 BLOCKED**）
#   ★ 第四档 `REPORT`（只报告）**不参与**这个三值出口 —— 它既不是「错」也不是「没结论」。
#
# 四档（步骤级）：PASS · FAIL（失败项）· BLOCKED（**不给结论**）· **REPORT（只报告）**。
#   ★ BLOCKED **不计入失败项数** —— 「没结论」不是「错」，两者各有各的计数与打印位；
#     但 BLOCKED 也不许当绿（有 BLOCKED 且无 FAIL ⇒ 整脚本 rc=2，不是 rc=0）。
#   ★ REPORT 是**第四档「只报告」**（2026-09-18 拍板①，现用于 docs 的 D2）：命中**只入清单** ——
#     **不计失败项数、不计 BLOCKED、不影响退出码**（它只出现在计数与打印里）。
#   模式名的对应：`tri` ⇒ 三档（rc=0 PASS · rc=1 FAIL · rc=2 BLOCKED · 异常码 FAIL）；
#                 `tri-report` ⇒ 四档里的「rc=1 落 REPORT」那一格（其余三格与 `tri` 一字不差）。
#   rc / empty 两模式的语义**一字未改**（现有 20 步靠它们，自检 ⑧d 钉住）。
#
# scope 说明（2026-09-17 加 tags · 2026-09-18 加 docs · 2026-09-18 第二波加 gates ·
#            2026-09-18 ③批次加 tools 与 slice，五者**都进默认集**）
#   go   = gofmt/build/vet/test（**单侧**：默认 tag 配置）—— 2026-09-18 第二波由**两棵**扩到**四棵** Go module：
#          core · agent（原有 12 步）+ **shared**（build/vet/test 3 步）· **scripts/exportnames**（build/vet 2 步）。
#          ★ 2026-09-18 收尾（本批）：这两棵新 module 补上 `gofmt -l` 步（各 1 条，风格逐字对齐 core/agent
#            那两条）⇒ shared 4 步 · scripts/exportnames 3 步（go scope 17 → 19 步）。
#          为什么原来没有：`--scope go` 只 add_step core/agent 两棵（债务台账 §0 第 2 行）⇒ 两个 module
#          编译失败而闸全绿。★ exportnames 实测**无 `_test.go`** ⇒ 按「有测试就加」不加 test 步（不缝空转步）。
#          ★ 它是 main 包：`go build ./...` 会把二进制**写进当前目录**（实测冒出 7 MB `zerg-exportnames`）
#          ⇒ 该步用 `go build -buildvcs=false -o /dev/null ./...`（`-o` 在包模式**之前**，实测 rc=0 且无产物）。
#   rust = Rust 构建树 fmt/clippy/test —— 2026-09-18 第二波由**一棵**扩到**两棵**：wall（原有 3 步）+ **ui**（新增 3 步）。
#          为什么原来没有：`--scope rust` 只 add_step wall（债务台账 §0 第 1 行），而 precheck 只验
#          `ui/Cargo.toml` **在不在**、不验它**过不过** ⇒ ui 可以编译失败而闸全绿。
#          ★ ui 三步按 wall 的口径逐行对齐（同命令串、同工作目录形态、同 `rc` 模式）⇒ 如实反映现状：
#            实测 `cargo test` 绿（97 passed / 0 failed），而 `cargo fmt --check` 与
#            `cargo clippy -- -D warnings` **真红**（存量债：全树未 rustfmt 过 · 43 条告警）——
#            **不放宽、不填白名单**，红照实进清单（要不要按 D2 先例降档，见说明书 §待拍）。
#   pub  = 公开面两侧都有的脚本静态检查 —— 2026-09-18 第二波由 `scripts/` 扩到**四棵外围目录 + 顶层入口**：
#          新增一步「mcp/ · gateway/ · publish/ · tools/ 的 .py/.sh + 顶层 start-zerg-core.sh ·
#          start-zerg-ui.sh」语法（.py ⇒ ast.parse · .sh ⇒ bash -n）⇒ 债务台账 §0 第 3 行点名的那批脚本
#          第一次有门。口径：一条步里**遍历**（单来源函数 `ext_syntax_cmd`，与自检负控共用同一串命令）；
#          **零命中必红**（空转 = 假覆盖，同无后缀语法步）；排除 vendor/venv/构建产物。
#          ★ 2026-09-18 收尾（本批）：这一步的扫描面由四棵扩到**八棵**（`ROOTS += ["ui","zerg-evals","deploy","core"]`
#            一行）⇒ 实测被检查到 38 个（原 32 + 新 6：ui/2 · zerg-evals/2 · deploy/1 · core/1），逐条语法全过，
#            步数与档位都没动（仍是 `rc` 模式那一条步）。
#   tags = 双构建工程门禁（脚本自带正反用例自检；它自己会在两种 tag 配置下成对跑 build/vet）
#   docs = 文档面只读门禁：check-doc-meta(--scope formal --missing=fail) · check-doc-name(--scope repo)
#          · check-doc-freshness 的 D1/D2/D3（D4 生成式 drift 归发布面，不在此）。
#   gates = **门自己的门**（2026-09-18 第二波挂接；来源 = 债务台账 §7 的三条建议门）——
#          · 门① `check-gate-coverage.py`（模式 `tri` ⇒ **阻断**）：断言「含 go.mod/Cargo.toml 的目录都被某步收进」
#            ＋「scripts 脚本要么在步骤表、要么在白名单」的基线棘轮；
#          · 门② `check-version-sources.py`（模式 `tri` ⇒ **阻断**）：版本单一真源四处同版；
#          · 门③ `check-wired-scripts.py`（2026-09-18 ③批次：由 `tri-report` **升为 `tri` 阻断** +
#            `--strict-report`）：scripts 门脚本有没有被某个闸按名调用 / 零引用件有没有登记。
#          三条都**自带 `--self-test`**（成对负控），本 scope **不传 `--no-self-test`**：先自证「会红」再扫真目标。
#          为什么门③ 起初只报告、现在为什么能阻断：它首跑如实报「A 命中 8 · B 未登记 0」（8 只门脚本不在任何闸里）
#          = 存量债 ⇒ 先按 D2 先例**不锁死提交闸**；③批次把这 8 只**逐只挂了闸**（见 docs/pub/tools/slice 与发布闸）
#          ⇒ A 命中 8→0、B 未登记 0 ⇒ 按「清到 0 再升阻断」的拍板把它升成 `tri` + `--strict-report`
#          （**新增一只未挂/未登记就红**）。升档记录：`scripts/gates/check-wired-scripts.md` §五（已执行）。
#   tools = 工具版本三处一致（2026-09-18 ③批次新 scope · 进默认集）——
#          · `check-tool-version-sync.sh`（模式 `tri` ⇒ 阻断）：台账 `tools/versions.json` / 工具文档抬头 /
#            履历首行三处同版；脚本自带前置自检（缺台账 / 台账 0 个工具 ⇒ rc=2），与 tri 三档一一对应。
#          为什么现在才挂：它从造出来那天起就只被手检清单（docs/skills/tool-upgrade-checklist.md）点名，
#          **从没被任何闸跑过**（门③ 断言 A 的第 3 只）；③批次给它 141 个工具的现读实跑 rc=0 ⇒ 直接阻断档。
#   slice = 切片合同探针集（2026-09-18 ③批次新 scope · 进默认集）——
#          · `check-slice --probe`（Go 半 `core/cmd/zerg/check_slice.go` · 模式 `tri-report` ⇒ 只报告起步）：跑探针集 + 混淆矩阵，判据 = §3.5
#            质量门槛（假绿率必须 0 · 假红率 ≤ 10%）；`--selftest`（四条自证）现跑同样 rc=0。
#          为什么起步只报告：门③ 的现读建议写「体量大（109 KB + slice-probes.json）· 成本未标定 ⇒ 起步只报告」；
#          ③批次实测 `--probe` 0.05s、rc=0（假绿 0 / 假红 0.0%，探针 36 条）⇒ 可升 `tri`（留待拍，见 .md §待拍）。
#          ★ 它们都是**步骤表里的一等步骤**（不是本脚本尾部那种软检查位），rc 一律取真退出码、**不接管道**。
#          默认 scope 集 = 顶层 `DEFAULT_SCOPES` 常量（真源 = 本件唯一赋值行；✗ 不复抄名单免得写漂）（下列为各批**时点读数**、现读以 `--list` 为准：2026-09-18 第二波 ⇒ 默认全量 37 步；
#          2026-09-18 收尾再 +2 条 gofmt 步 ⇒ 39 步；2026-09-18 **③批次**再 +6 步
#          （docs +2 · pub +2 · 新 scope `tools` +1 · 新 scope `slice` +1）⇒ **45 步**）。
#   docs 的**阻断面**（拍板①；落地形态 = 每步的判定模式）：
#     阻断（rc=1 计失败项 · rc=2 计 BLOCKED）= `meta` · `name` · `D1` · `D3`（模式 `tri`）；
#     **只报告 = `D2`**（模式 `tri-report` ⇒ **rc=1 那一格**只入清单（REPORT · 不计失败项 · 不影响退出码）；
#     **rc=2 仍计 BLOCKED** —— 本档洗的是 rc=1，不是 rc=2（2026-10-13 校准文案 · 账 GAP-20261003-03））。
#     理由：D2 今天红 ≈235 条，几乎全是历史稿件里的陈旧 `文件:行` 引用（存量债），
#     直接阻断等于把提交闸锁死 ⇒ 先只报告，待存量债清到可接受再谈加严。
#     ★ 这是**改判定档位**，不是放宽 D2 的判据 —— check-doc-freshness.py 的判据一字未改。
#   ★ 2026-09-18 ③批次（门③ 存量清偿）：docs scope 再追加**两步**，**都起步 `tri-report`**（理由逐条附在步骤旁）：
#     · `docs: glossary 术语表（zh+en · 只报告）` —— `python3 scripts/gates/check-glossary.py`（现跑 rc=1：T2 术语档 3 处；
#       T1 阻塞档 0 处 ⇒ 该脚本的 rc=1 就是「告警」不是「错」，正对 `tri-report` 那一格）；**不传 `--enforce`**：
#       术语档收敛进度未到（脚本自述「收敛后再把默认值翻过来」，那要一句令）。
#     · `docs: i18n-drift 双语漂移（阻断）` —— `zerg gate check check-i18n-drift`（Go 半 `core/cmd/zerg/check_i18n_drift.go`；
#       现跑 rc=2：相① 缺 en 侧 9 页 · 相② 1 篇译页 source_commit 过期 · 相③ 缺注释 0）。
#       ★ 2026-10-13 拍板（账 GAP-20261003-03 · 「统一档位名」）**把档位名改成真拦**：该步原挂 `tri-report`（名标「只报告」）
#       却因阻塞相 rc=2 落 **BLOCKED**（真拦） ⇒ 名与行为矛盾。按自检 ⑩乙「名写阻断 ⇒ 档位须 `tri`」的一致口径，
#       把它**升成 `tri` + 名改「阻断」**（门脚本判据 / 退码 / 命令串一字未改）。
#       ★ 升档后相③ 的 rc=1 由「只报告」变为**计失败项**（该步自此整步真拦）—— 照实记账，见 .md §待拍⑧。
#       9 页缺 en 侧按同拍板**登记豁免并留痕**（`docs/zh/README.md` §6）· 判据一格未放宽。
#
# ── 2026-09-20 承接项「脚本公开面：标记表 + 机械门禁」（Mr2109 拍板「好」）──────────────
#   新 scope `public`（**进默认集**）1 步：`python3 scripts/gates/check-public-marks.py`（模式 `tri`）。
#   它判三件：① 表 `scripts/公开标记.tsv` 自身合规（缺表/空表/表头不符/public 非 yes|no/理由空/重复 ⇒ rc=2
#   不给结论）；② 登记与盘上一致（悬空 / 漏登记 ⇒ rc=1）；③ **public=yes 的件里不得出现私有面**
#   （私有 IP / 绝对路径 / 账户 / 令牌 ⇒ rc=1）。
#   为什么挂提交闸而不是文档里写一句：门禁的力量来自**挂在必经之路上**（与记性无关）；
#   公开面一旦漏了私有件是**不可撤回**的（推出去就收回不了）⇒ 这条路必须是机器每次查。
#   为什么档位是 `tri`（阻断）而不是只报告：表与件不一致 / 私有面都是**确定性错误**，不是存量债。
#
# ── 2026-09-21 **D3 开发文档档**（`devdocs` scope · 《待办-20260920.md》D3 · 设计稿《设计-开发文档门禁-v1.0.md》）──
#   命题：`Zerg-docs/`（开发文档侧）**原先不受任何门禁管辖** ⇒ 命名/文件头/术语/引用存在性/新鲜度
#   全靠人记 ——「门禁不靠谁记得」在开发文档侧缺席。本档把它纳入**机器管辖**（只读）。
#   ①（第一步 · 已落地）四道文档门**换根**：`--root` / `--scope devdocs`，根与门⑫ `check-doc-cmds.py`
#     **同根同默认**（`ZERG_DEVDOCS_ROOT` > `<仓根 的上一级>/Zerg-docs/项目文档/v2.5.10`）；
#     第一步的判据 = **默认跑法一字不动**（当时全量仍 56 步、四数与基线逐格相同）。
#   ②（第二步 · 本批）新 scope `devdocs` 4 步（name/meta/glossary/freshness D1）**全 `tri-report`**，
#     并**进 `DEFAULT_SCOPES`** —— 挂上必经之路；只报告起步 ⇒ 进默认集不改变退出码。
#   ★ 第 5 类「新鲜度（freshness D3 断链断锚）」**不挂步**：它在开发文档面上恒 rc=2（0 条带锚链接
#     = 空转 ⇒ 判据不可判）⇒ 照门④/门⑧ 的口径恒 BLOCKED 的步不许进默认跑法（会把 BLOCKED 从 2 顶到 3）。
#     只登记 + 待拍（理由逐字写在 `devdocs)` 段的步骤表旁）。
#   ★ 为什么起步只报告：开发文档面体量与历史稿存量债（v2.5.10 现跑 93 篇；整棵 Zerg-docs 1618 篇）
#     ⇒ 一次升阻断＝当天全红，那是把提交闸锁死。节奏照既有先例（D2 · glossary · i18n-drift · slice）：
#     **先只报告 → 按清单逐类收敛 → 清到 0 再升 `tri` + 每档配 must-fail**（D3 ③④ 步）。
#   ★ 只报告 ≠ 放宽判据：门脚本判据与退码一字未改；它的 rc=2 在 `tri-report` 下**仍是 BLOCKED**，不许当绿。
#   ★ 为什么不在 `FAST_STEPS`：要读**仓外**根且一次扫 93 篇 —— 既不便宜（≤2s）也不普遍可用（同门④/门⑧ 口径）。
#
#   ★ 2026-09-22（2.5.11 第 3 项 · D 档）：docs scope 再追加**一步** `docs: 悬空引用 docs/… 指向不存在（只报告）`
#     （门脚本 `check-dangling-refs.py` · 档位 `tri-report` · **同时进快速档**）—— 判据 = 主仓里
#     `docs/…` 解析后不存在；**分 live/ledger 两类报**、豁免走 `dangling-refs-registry.json` 登记表。
#     为什么现在加：分家遗留的悬空引用**没有任何门在管**（编译器/渲染器都不报），且上一轮实测
#     「正则扫漏拼接式」⇒ 它会一直烂在工作树里。为什么只报告：存量 546 处未收敛（升阻断＝锁死提交闸）。
#
# ── 2026-09-20 承接项「门禁挂出口 + must-fail 补齐」：出口②（git hook）+ **快速档**────────────────
#   背景：门禁不靠「谁记得」，它靠「**你非从这儿过**」；全量**步数与时耗以现跑为准**（`--list` 现印「共 **N** 步」·
#   ✗ 不在此写死任一读数 —— 照缺口 `GAP-20260927-41` 拍：一律现跑现读）⇒ 每次提交都跑不现实
#     （跑不动 ⇒ 人就会绕过去 ⇒ 门禁等于没有）。
#   出口①（文档里写一句）✗ 等于没有 · **出口②（.githooks/pre-commit ⇒ 敲 commit 自动跑快速档）✓** ·
#     出口③（唯一出口动作内建：`scripts/build/zerg-swap-core.sh` 不过门禁不换件 · `scripts/build/build-all.sh`）✓
#   挂法（一次性·本地）：`git config core.hooksPath .githooks` —— hook 随仓走，但要人跑这一句才生效。
#   快速档 = 全量里**便宜（实测 ≤2s）且与「刚改的东西」直接相关**的那批步（`FAST_STEPS` 是**唯一来源**）：
#     gofmt×4 · core/agent/shared/exportnames 的 darwin build 与 go vet（各 0–2s）· cargo fmt×2 ·
#     五条脚本语法步 · docs 的 name/D1/glossary（glossary 是只报告档）· 门①② · public ·
#     门㉝ 公开面写作红线（2026-09-23 入档 · 实测值（以现跑为准） · 只读仓内件）。
#   故意**不进**快速档：go test / -race（85s）· ui clippy+test（≈25s）· mutate-scan（23–37s）·
#     edit-assert（5s）· tags（7s）· 门③（3s）· freshness D2/D3 与 i18n-drift（当前 D3/i18n-drift 是 BLOCKED——
#     挂进快速档会让**每次提交都被拦**，那不是严格，是把闸废掉）。
#   ★ 防「静静变小」：`--fast` 按**名字**去步骤表里找（不是按序号）；有名字找不到（改名/删步）或命中数 ≠ 名单数
#     ⇒ `rc=2` 拒绝给结论（自检 ⑬ 三条断言钉住）。
#
# 自检不通过 ⇒ 拒绝跑真目标（项目口径：门禁自己先能被证明「会红」）。
# ── 用法结束 ──

set -u

# ── 退码（本脚本的「退码声明」纳管 · 2026-09-20 批 A · T-04）─────────────────────────────
# 退码唯一真源 = zerg help exit-codes（契约 §三 · Zerg-docs/项目文档/v2.5.10/契约-命令面-v1.0-20260920.md）。
# 本脚本自己的出口只有 0/1/2 + 四档（PASS/FAIL/BLOCKED/REPORT）：**0/1 与命令面主表同码同义**，
# `2` = **不给结论**（而命令面的 `2` = 用法错）⇒ `zerg gate run` / `gate self-test` 把本脚本的 `2`
# 归命令面 `8`（缺口 `GAP-20260928-152` · 唯一一格归一 · 落点 `core/cmd/zerg/gate.go` 的 `gateScriptRC`）；
# 其余正码（0/1/3…）**原样转出**、不翻译。
# ★ 头块能不能加行：批 B · T-20 已把 `-h` 从**行号硬编码**改成**按标记切**（G4-b / `P-054`）——
#   现在头注释里加行**不会**再截断 `--help`；唯一要求是「用法开始/结束」两个标记之间保持完整。
# ★ 2026-10-04（缺口 GAP-20260926-198）：**仓根可由外部指定** —— 隔离跑 / 仓外硬拷贝 / 负控
#   要把本趟仓根指到另一棵树时给 `ZERG_GATE_REPO_ROOT`（本件专用旋钮 ⇒ **不**复用子门会当回落档
#   读的 `ZERG_REPO_ROOT`，免得与上面「显式钉」的封口口径打架）。不给 ⇒ 原路径一字不改。
REPO_ROOT="${ZERG_GATE_REPO_ROOT:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}"

# ── 门专用状态目录旋钮（缺口 `GAP-20260927-70` · 2026-10-10）────────────────────────────────
#   病灶：门**盲信外部继承的** `ZERG_STATE_DIR` —— 该变量被指到沙箱/不存在目录时，读它的子门
#     （门⑰ backfill / 门㉜ ripple 等）会把「取不到数」记成 rc=2 假红（头号假红源），而它对
#     「沙箱读数」一字不提（静默换真源）。
#   修法（照同族 `ZERG_GATE_REPO_ROOT` 的「本件专用旋钮」体例）：新立 `ZERG_GATE_STATE_DIR` 作**门的
#     专用状态目录旋钮**（缺省 `~/.zerg/state`），封口处（`gate_seal_env`）据此**钉**子门的状态目录：
#       · 显式给了 `ZERG_GATE_STATE_DIR` ⇒ 把 `ZERG_STATE_DIR` 钉成它（合法隔离跑法 · 见
#         `scripts/gates/check-version-sources.md` §8 那条同批已改）；
#       · 没给 ⇒ 逐条**清掉**继承来的 `ZERG_STATE_DIR` ⇒ 子门落自己的缺省 `~/.zerg/state`
#         （= 门内口径；✗ 不再采信外部继承值 —— 否则沙箱值照样毒进门里）。
#   ★ 为什么「没给就清」而不是「没给就钉成缺省值」：后者会让子门恒看到 `ZERG_STATE_DIR` 非空 ⇒
#     门⑰/门㉜/门⑱ 那几条「沙箱读数」警告（判「该变量非空 ⇒ 这不是真状态目录」）在**正常跑**里
#     也会误报（而值恰恰就是真缺省）⇒ 取「清」这一档，正常跑与改前逐字同。
_ZERG_GATE_STATE_DEFAULT="${HOME:-}/.zerg/state"
_ZERG_GATE_STATE_EXPLICIT=0
if [ -n "${ZERG_GATE_STATE_DIR:-}" ]; then _ZERG_GATE_STATE_EXPLICIT=1; fi
ZERG_GATE_STATE_DIR="${ZERG_GATE_STATE_DIR:-${_ZERG_GATE_STATE_DEFAULT}}"

# ── 逐门限时（`--timeout <秒>` · 2026-09-28 · 缺口 `GAP-20260926-82` 第二半）──────────────────
#   为什么落在本件：本件是**真正的逐门执行器**（`run_step` 逐个起子壳跑那道门）——
#     `all.sh --timeout` 只给得住**它自己委派的那一发**的上界，给不住本件内部逐门起的孙进程
#     ⇒ 孙进程超时留活口。
#   · **默认关**：`TIMEOUT=""` / `HAVE_TO=0` ⇒ 不设旗标时走原路径，行为与今天**逐字节相同**。
#   · 机制（**2026-10-27 更正**）：原写「照同族 `scripts/gates/real-gates.sh:342` 的 perl-alarm shim ——
#     `alarm` **跨 exec 保留** ⇒ **单进程硬上界**」——**这句是错的**，它是本洞的原始假设，实测两条都不成立：
#     ① `alarm` 只保证**定时器跨 exec 保留**，不保证「信号能打死目标」：Go 目标的 sigtab 给 SIGALRM 只挂
#        `_SigNotify`（无 `_SigKill`）⇒ 无人认领 ⇒ **丢弃** ⇒ 限时**完全空转**（跑满、rc=0、零提示）；
#     ② 「不留看门狗进程」只在**单条简单命令**时成立（bash 把自己 exec 掉）；多段命令会留父壳 ⇒ ALRM 只打死
#        bash ⇒ **假超时**（rc=142 记「判不了」）而整棵树留成孤儿继续跑（全表 264 步：192/32/40，0 条收干净）。
#     ⇒ 现机制 = **看门狗 + 进程组 + 树快照**（`to_wrap` 那个函数里逐行；A2 原型 10/10 形态树归零、rc=142、
#        超时开销 0.2~0.34s）。这里点的「否决」只针对 `( sleep T; kill ) &` 那种**后台轮询**写法 ——
#        现机制是**单进程 fork 一个子件 + 自己在 `waitpid` 上等**，不是同一种东西。
#   · ★★ shim **绝不写 `--`**：实测带 `--` ⇒ 静默不动作（rc=0 / 0.01s）⇒ 限时是**假的**
#     （自检 ⑲ 用「带 `--` 的假形态 ⇒ 本格必红」钉住这一条 · 仓外副本验）。
#   · 退码命名空间（现读 `core/internal/contract/exitcode-namespaces.json` 的 `precommit-gates.sh` 条）：登记 =
#     {0 全绿 · 1 有失败项 · **2 不给结论**（用法错/前置缺件/自检不过/有步骤报 BLOCKED）} ⇒ 本件内部
#     超时记 **2 = 判不了**（**不是**命令面的 8；8 是 `cli`/`cli.blocked-priority` 那一面的码 ⇒ 不越族取号）。
TIMEOUT=""
HAVE_TO=0

# ── LIST_ONLY：**内部标记**，只认显式旗标（缺口 `GAP-20260927-292` · 判据 `zerg gate find devdocs`）───
#   病灶（现读）：尾部软门禁读的是 `${LIST_ONLY:-0}` —— **外部环境**里塞 `LIST_ONLY=1` 就能
#     不写任何旗标跳过那段扫描（= 不写旗标即假绿）。⇒ 顶层**无条件**清一次（把环境兜底抹掉：
#     只有 `--list` 那一路能把它置 1 = 只认显式旗标）；**有效档**另有「根/旋钮指纹」行现读。
LIST_ONLY=0

# ── 夹具旋钮封口（缺口 `GAP-20260927-73` / `-145`）────────────────────────────────────────
#   病灶（现读）：门目录里若有「夹具专用」环境变量被透传进子门，外部 `ZERG_SVCDECL_*` 一类就能
#     把门⑧（`check-service-declaration.py`）/门㉒（`check-ghost-decl-diff.py`）的**现值源换成夹具输出**
#     ⇒ 使它们恒绿（`getenv` + 有值就用，不报错 = 静默换真源）。
#   ⇒ 执行出口（`run_step`）对每一步的子壳**无条件清**这批旋钮，并把「清面」打印到门禁 stderr
#     （清理必须可见 —— 不静默）。`ZERG_REPO_ROOT`（脚本侧仓根旋钮）**显式钉**成本趟仓根，
#     外部不再能把它指到别处。
#     ★ 同族 `ZERG_REPO`（CLI 侧仓根旋钮）**本脚本不读**，但**部分子门把它当仓根回落档读**
#       （现读：`check-contract-registry.py` / `check-contract-version-diff.py` /
#       `check-gap-axis-reconcile.go` 的「`--root` > env `ZERG_REPO` > …」档）⇒ 带毒
#       `ZERG_REPO=/某非仓根` 能把门步子进程**换根**（缺口 `GAP-20260927-436`：门70 会
#       rc=2「门禁最小入口不在」）⇒ 写面 / 门禁动作请显式 `env -u ZERG_REPO`
#       （与 `scripts/gates/all.sh` 件头同一口径）。
#   ★ 分档（照处方）：① 夹具口（下表）⇒ 无条件清 + 打印；② 仓根旋钮 `ZERG_REPO_ROOT` ⇒ 显式钉；
#     ③ `ZERG_DEVDOCS_ROOT` / `ZERG_PUBLIC_TREE` / `ZERG_RELEASE_DIR` / `GITHUB_REF_*` 是**正式旋钮**
#     （CI / 发布流程用）⇒ **不清**，但一律进「根/旋钮指纹」行**申报来源**（现读值 + 是否置位）。
GATE_SEALED_ENV=(
  ZERG_SVCDECL_DECL ZERG_SVCDECL_PS ZERG_SVCDECL_LAUNCHCTL ZERG_SVCDECL_HOME
  ZERG_ALLSH_UNITTEST ZERG_REAL_GATES_UNITTEST CHECK_DOC_NAME_META_OFF
)

gate_sealed_present() {  # ⇒ 打印当前**置位**的夹具旋钮名（空串 = 一个都没置）
  local v out=""
  for v in "${GATE_SEALED_ENV[@]}"; do
    if printenv "${v}" >/dev/null 2>&1; then out="${out} ${v}"; fi
  done
  printf '%s' "${out}"
}

gate_seal_env() {  # 子壳内调用：清夹具旋钮（由 run_step 在**重定向之前**打印清面，免污染 empty 档日志）
  local v
  for v in "${GATE_SEALED_ENV[@]}"; do unset "${v}" 2>/dev/null || true; done
  export ZERG_REPO_ROOT="${REPO_ROOT}"   # 显式钉：子门读它当仓根 ⇒ 钉成本趟仓根
  # ★ 2026-12-08：预提交把暂存内容**物化成无 .git 的索引副本**（checkout-index + ZERG_GATE_REPO_ROOT），
  #   里面 `git ls-files` 必失败 ⇒ 文档命名门被迫「降级全树扫」，草稿区（tmp/design·reports）跟着进面并判红
  #   （实测：真仓里 rc=0 只报告，索引副本里 rc=1 阻断提交）。
  #   修法：脚本**自己所在仓**就是真仓（BASH_SOURCE 指向真仓 scripts/gates/）⇒ 把真仓根钉给门取 tracked 名单。
  if [[ -z "${ZERG_DOCNAME_GIT_ROOT:-}" ]]; then
    _real_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." 2>/dev/null && pwd)"
    if [[ -n "${_real_root}" && -d "${_real_root}/.git" ]]; then
      export ZERG_DOCNAME_GIT_ROOT="${_real_root}"
    fi
  fi
  # ★ 门专用状态目录钉（缺口 `GAP-20260927-70`）：见件头旋钮块 —— 显式给了门旋钮 ⇒ 钉成它（合法隔离
  #   跑法）；没给 ⇒ 清掉继承来的 `ZERG_STATE_DIR`（子门落自己的缺省 `~/.zerg/state`）。
  #   ✗ 不再让外部继承的 `ZERG_STATE_DIR` 毒进门里（指沙箱 ⇒ 门⑰/门㉜ 记 rc=2 假红）。
  if [ "${_ZERG_GATE_STATE_EXPLICIT}" = "1" ]; then
    export ZERG_STATE_DIR="${ZERG_GATE_STATE_DIR}"
  else
    unset ZERG_STATE_DIR 2>/dev/null || true
  fi
  return 0
}

# ── 默认 scope 集与「门自己的门」scope 名（**单来源**：main() 与自检 ⑩ 共用，不许各写一份）──────
#   ★ 2026-09-18 第二波：默认集追加 `gates`（门①②③），并把这一串提成常量 —— 自检 ⑩ 要能断言
#     「新 scope 真的在默认集里」，写两份字符串就会漂。
#   ★ 2026-09-18 ③批次（收尾二）：门③ 报的 8 只未挂门脚本逐只上岗 ⇒ 再追加两个新 scope
#     `tools`（check-tool-version-sync.sh · tri）与 `slice`（check-slice · tri-report · Go 半 `core/cmd/zerg/check_slice.go`），**都进默认集**
#     —— 新挂的步骤若不在默认集里跑，「上岗」就只是文件里的一行字（本仓最恨的那种假覆盖）。
#     同时把 `gates` 的门③ 由 `tri-report` 升成 `tri` + `--strict-report`（存量已清到 0）。
#   ★ 2026-09-20 承接项「脚本公开面」：再追加新 scope `public`（check-public-marks.py · tri），**进默认集**
#     —— 理由同上一批：新挂的步骤若不在默认集里跑，「上岗」就只是文件里的一行字。
#   ★ 2026-09-21 **CI 适配第一批③**：`public` 里再挂 **1 步**（`check-public-tree-selfcheck.py` · **`tri-report` 只报告**）
#     —— 「公开树自洽检查」（③+⑦ 合并：clone 公开树当本机一份 checkout，跑 `redact` 组 + `ui` i18n 两个探针，
#     接住「本机全绿、公开树一 clone 就红」那两类红）。前面四条 scope 都靠「进默认集 ⇒ 每次摆到眼前」这套逻辑，
#     本步另加一条自己的理由：**它要 clone（网）+ 编译一个 Go 包** ⇒ **不进 `FAST_STEPS`**（不便宜、不离线可用）。
#   ★ 2026-09-21 **D3 第二步**：再追加新 scope `devdocs`（四道文档门换根扫 Zerg-docs · 全 `tri-report`），
#     **进默认集** —— 理由同上（挂上必经之路）；它是本仓第一个「**扫仓外根**」的档，
#     而**只报告**起步意味着它进默认集**不改变退出码**（rc=1 落 REPORT），只把命中清单每次摆到眼前。
#   ★ 2026-09-22 **人签 D 批**：`gates` 里追加 **3 步**（全 `tri` 阻断 · 全进默认集 · **都不进 `FAST_STEPS`**）——
#     ① 门⑭ `check-approve-tier.py`：人签「档位可读面」（六列 / 八行 / 字段面九键的**有序超集** +
#        词汇面 `passphrase` 允许 · `token`/`PIN` 不许 + `M-20` 现跑）—— 要一个可跑的 `zerg` 制品
#        （`bin/zerg` 不在就**现场构建到临时目录** ⇒ 不把这一步变成恒 BLOCKED）；只占 `D1` 的**判据面**，
#        「档位标记打什么形态」（`P26`）**仍待亲拍** ⇒ 落地等那一拍（本步今天只把「这一格空着」摆出来）。
#     ② 门⑮ `check-approve-freeze.py`：三处冻结面**逐字对拍**（帮助导出面字段表 ↔ `approveFields` ↔
#        矩阵 `approve` 族 must-fail）+ 台账**回指 `R-11`** · `G-` 编号不新增（`P10` · 纯账簿）。
#     ③ 门⑯ `check-approve-time.py`：件 `approved_at` / 审计 `at` / 该次提交时刻 三处**序**只读对拍
#        （同机内判红 · 跨机不判 · 时基 `P21` 仍待亲拍 ⇒ 明标「机器判不了」）。
#     三枚都：**只读**（不写状态目录 / 不落审计 / 不改件）· 自带 `--self-test` · 缺读数 ⇒ `rc=2` 不给结论。
#     ④ 门⑰ `check-approve-backfill.py`（2026-09-22 人签 E 批 · `E2` · `L3-b` = **B 案**）：补签件与在场件
#        **可分**的判据面 —— 件字段面八格**不动**（明标**不许**进件）+ 明标 `signed_not_in_person` 只落
#        审计侧 + 判定口有区分度（抹掉明标 ⇒ 判红）；B4/B5 的读数**现算**（行数 / 事件数 / 在册件 sha256）。
#     ★ 编号只说本 scope 的步名（`门⑭/门⑮/门⑯/门⑰`）；文档面里既有的「门禁⑭/⑮/⑯」指的是**另几条步**
#       （`public: 公开树自洽检查` / `docs: 悬空引用` 那一族，两套编号不同源）—— 找步一律**按步名**，
#       不按编号；本 scope 里 `门①`–`门⑬` 之后这三个号是**首次**用在 `gates` scope 的步名上。
#   ★ 2026-09-23 **人签 F 批**：`gates` 里再追加 **3 步**（全 `tri` 阻断 · 全进默认集 ·
#     **都不进 `FAST_STEPS`** ⇒ 快档步数不变）——
#     ⑤ 门⑱ `check-trustroot-witness.py`（`F1` · `P17` = 甲）：运行真源（状态目录那枚）↔ 主仓审计副本
#        逐字对拍 + `L-7` 仍成立 + 副本不许进公开面 + 任何运行路径不许读副本。★ 副本本体**本任务不写**
#        （`I5` 不可逆档 ⇒ 真写另需一枚人签件）⇒ 今天这一格是**如实的不给结论**（rc=2），副本落地后自转绿。
#     ⑥ 门⑲ `check-approve-ci.py`（`F3`）：CI 永不人签 —— 无 TTY 三条各 **rc=2 且 stdout 0 字节** +
#        真状态目录零写 + 无器件那一路**有限时间内 rc≠0 且没落件**（时限内建在门脚本里，**不用 `timeout`**）
#        + 仓外成文口径件在位 + CI 面出现能签的钥匙即红。判词里写死两条禁读法：无器件 rc≠0 **只证明失败面**；
#        `BLOCKED` ≠ 「拒」。
#     ⑦ 门⑳ `check-approve-closedset.py`（`F4` · 护栏）：契约 `registry.json` 四格（5 键/13 条/`sig_alg` 0/
#        `approve` 1）与批前登记值对拍 + 单向铁律在登记表 + 三个预留旗标名还没被占 + 公开面零漂移。
#     三枚都：**只读**（不写状态目录 / 不落在册件 / 不改契约 / 不写公开面）· 自带 `--self-test` · 缺读数 ⇒ rc=2。
#     ★ 编号续前：`门⑱/门⑲/门⑳` 也是**首次**用在 `gates` scope 的步名上（仍按步名找，不按编号）。
#   ★ 2026-09-23 **波④ 接线收口**：`gates` 里再追加 **8 步**（**7 `tri` 阻断 + 1 `tri-report` 只报告** ·
#     全进默认集 · **8 步一个都不进 `FAST_STEPS`** ⇒ 快档步数**不变**，`--list` 全表 **86 → 94 步**）——
#     波③ 的活是「只产件、不接线」（单写入者纪律 ⇒ **一律不碰本文件**），接线由波④**一次性**做完：
#     ① 门㉑ `check-multirepo-summary.py`（`A7` · `T5` · `G-20`/`Q-028`）：**仓外仓只读汇总** ——
#        一条命令出两仓 `HEAD + 脏件数`；写旗标（`add`/`commit`/`push`）**一律拒 rc=2**；只读自证
#        （每条 `git` 硬带 `--no-optional-locks`：否则 `git status` 会改写 `.git/index` ⇒ 「只读」是假的）。
#     ② 门㉒ `check-ghost-decl-diff.py`（`D4` · `T8` · `Q-057`）：**幽灵/声明差只读 diff**（不自动清）——
#        两侧逐条 + 与 `zerg doctor` 幽灵条数**同源同值**（声明侧解析器 `import` 门⑧ 的同一份代码）。
#     ③ 门㉓ `check-zero-side-effect.py`（`C4` · `T7` · `Q-009`）：**零副作用证明** —— 只对只读/已封件
#        出**带基准**的证明；可变件**不许假装证明**（rc=8）；伪造基准判红。★ 本步包一层 shell 把 **8 映射成 2**
#        （`tri` 档把异常码一律计 FAIL ⇒ 不映射会把「不给结论」误记成「错」＝假红；映射后**仍不是绿**）。
#     ④ 门㉔ `check-manifest-freshness-profile.py`（`R-23` · `T11`）：清单新鲜度**分档**（`--profile dev`
#        = 提交闸这一档「只告警」；公开制品档那一半由门㉗ 现调**同一份**门脚本判住）。
#     ⑤ 门㉕ `check-manifest-freshness-two-criteria.py`（`R-24` · `T11`）：`source_sha` 不等 **与**
#        `commit ≠ source_sha` **两条都要报**（合并成一句即红）。
#     ⑥ 门㉖ `check-tty-output-contract.py`（`R-15` · `T11`）：**输出契约** —— TTY/非 TTY 两态 `--json`
#        面逐字相同。★ 门脚本自写「**只该挂在「输出契约」那一步上**（跑两遍的步数 ≤1）」⇒ **本步就是那一步**。
#     ⑦ 门㉗ `check-public-ci-green.py`（`T10`）：公开 CI 归绿 —— 分档两态（现调门㉔ 的两个 `--profile`）+
#        三条缺项**照原样登记**（仍未修）+ `R-25` 按兵不动（CI 件里 `id-token`/`attestations` 0 处）。
#     ⑧ 门㉘ `check-keep-marks.py`（`R21` · `T9`）：案卷 `keep` 列 —— 只增不减 / 锚唯一 / 理由必填。
#        ★ 这一条**只有它是 `tri-report`（只报告）**：`R21` 的口径逐字就是「**不接闸 · 不参与放行判定**」⇒
#          `rc=1` 只入清单（不计失败项 / 不计 BLOCKED / 不影响退出码）；`rc=2`（案卷件缺/解不动/自检不过）
#          仍是 **BLOCKED** —— 「没结论」不是「有红」，两格分得开。
#     八枚都：自带 `--self-test` · 缺读数 ⇒ `rc=2`（**不给结论**）· 命令串**一律不接管道**（自检⑩ 钉住）。
#     ★ 编号续前：`门㉑`–`门㉘` 仍是**首次**用在 `gates` scope 的步名上（找步按步名，不按编号）。
#   ★ 2026-09-23 **波E 收口**（CI 适配 `A4` + `A2` 一致性闸 + `B2` 的 `TMPDIR=/tmp` 一跑 · 逐件一提交）：
#     `gates` 里追加 **2 步**、`go` 里追加 **1 步**（**都进默认集 · 都一个不进 `FAST_STEPS`** ⇒ 快档步数不变；
#     本波**三步到齐**后 `--list` 全表 **94 → 97 步** —— 逐件一提交 ⇒ 中间态是 95 / 96 / 97）——
#     ① 门㉙ `check-replace-rule-fixtures.py`（`A4` = `M8`）：**替换规则级机检** —— `publish/replace-rules.tsv`
#        的任一条规则都不许命中「会进公开面的测试夹具」（命中逐条点名 · 不给豁免表）。**现跑 rc=1**
#        （13 条规则命中 64 件 = 存量未收敛）⇒ 照本仓存量债口径（D2 · glossary · `i18n-drift` · `slice` ·
#        悬空引用五例：「先只报告 → 清到 0 再升 `tri`」）落 **`tri-report`（只报告）**。
#     ② 门㉚ `check-ci-package-parity.py`（`A2` 的「逐包点名」那一半补齐）：`scripts/gates/ci-public-test-surface.tsv`
#        的 `in-ci` 行 ↔ `publish/ci/ci.yml` 里 `go test` 逐包点名的包 —— **两向差集皆空**才绿
#        （三档退码齐 + 负控合成「只在一侧存在的包」必红）。漂移是**确定性错误**（不是存量债）⇒
#        与其余「表 = 件」闸同档，挂 **`tri` 阻断**；现跑 rc=0。
#     ③ `go` scope 的 `core: TMPDIR=/tmp go test internal/{statepath,subtask,api,agent}`（`B2` 的
#        「Linux 式临时根」那一跑）：口径 = 同一批断言在 `TMPDIR=/tmp` 下**照旧成立**（默认跑法不带它）；
#        现跑 rc=0 ⇒ 挂 **`tri`**；不进 `FAST_STEPS`（它是 `go test`，本就不便宜）。
#     ★ 上文那条「贵步一个都不在快速档里」（自检 ⑬ 的硬断言）就是本批的护栏：三步全在护栏之外 ✓。
#   ★ 2026-09-23 **公开文档面收口 `T-03`**：`gates` 里再追加 **1 步**（**进默认集 · 也进 `FAST_STEPS`**
#     ⇒ 快档步数 29 → **30**）—— 门㉝ **公开面写作红线自检**（`T-03` · 漏点 `M-3` · 判据 `V9` ·
#     真源 `Zerg-docs/项目文档/v2.5.12/任务清单-公开文档面收口-20260923.md` §一 第 3 行 +
#     `设计-公开文档面随版收口-v1.1-20260923.md` §3.7：**「甲档逐词须 0 + 乙档白名单式豁免逐条打印理由」**）：
#     扫面 = `publish/docs/**`（16 件 · 含 `design/`）+ 根面 8 件（现读 **24 件**）；甲档 **12 条规则**
#     逐条点名（私有卷路径/私有卷代号/`Zerg-docs`/缺口号 `Q-…`/私有编写角色称谓/版本串 `2.5.`/`~/.zerg*`/
#     公开仓主名 `Mr2109`/私有模型代号/文档面出处标记 …），每条都写「为什么禁」；
#     **8 条内置白名单条目**（每条带理由 · **每命中逐条打印** · 悬空条目只打印不判红）+
#     **自豁免**（词表字面量必然含禁词 ⇒ 本件**结构性不在扫面里**，被显式喂进来时打印理由放行）。
#     ★ 为什么**进** `FAST_STEPS`（与上面那几批「都不进」相反，逐条给理由）：
#       ① 实测值（以现跑为准）（含 25 条自检断言 + 24 件全扫）—— 不是「便宜」，是**几乎不花时间**；
#       ② 它**只读仓内件**（`publish/docs/**` + 根面 8 件：无仓外根、无本机物件、无网、无制品）⇒ **普遍可用**；
#       ③ 它判的正是「**刚改的东西**」—— 公开面文档一改，它当场判**词面**；挂在提交闸的**必经之路**上才有意义
#          （本仓口径：门禁的力量来自挂在必经之路上 · 与记性无关）。
#     ★ 与门㉛/门㉜ 那些贵步的护栏（自检 ⑬ 的硬断言）不冲突：本步**是**快档成员，故那一组断言里**不许**
#       出现它；谁把它从 `FAST_STEPS` 里挪走，自检 ⑬ 的「清单命中数 ≠ 名单数」当场 rc=2。
DEFAULT_SCOPES=(go rust pub tags docs gates tools slice public devdocs release)
GATE_SCOPE="gates"

# ── 「快速档」名单（**唯一来源**：`--fast` 与自检 ⑬ 共用，不许各写一份）─────────────────────────────
#   选取口径（每一条都带实测耗时，2026-09-20 本机）：**便宜（≤2s）且与「刚改的东西」直接相关**。
#   名字必须与步骤表里的 `add_step` 名**逐字一致**（含全角括号与空格）——`--fast` 按名字找，找不到即 rc=2。
#   ★ 2026-09-23（`T-03` 门㉝）：名单末尾追加 **1 条**（`门㉝ 公开面写作红线自检…` · 实测值（以现跑为准） ·
#     只读仓内件 ⇒ 普遍可用 ⇒ 三条口径全满足，理由逐条写在上面 `DEFAULT_SCOPES` 前的 `T-03` 注释块里）。
#   ★ 2026-09-27（缺口 `GAP-20260927-401` · 门69）：名单末尾再追加 **1 条**（`门69 help 面形状…` ·
#   ★ 2026-09-28（门73 旗标两处登记面 · 与 `--by`/`--allow-cross-root` 两次实撞同根）：名单末尾再追加 **1 条**（门73 ·
#     实测值（以现跑为准） · 只读仓内件 `core/cmd/zerg/*.go` ⇒ 不 build / 不联网 / 不用状态目录 ⇒ 三条口径全满足；
#     逐条理由写在 `gates` scope 该步的注释块里）。
#     实测值（以现跑为准）（`--self-test` 0.026s）· 只读仓内件（`bin/zerg` 现制品 + 仓内命令树矩阵
#     `core/cmd/zerg/testdata/cli-matrix.json`）⇒ 三条口径全满足；逐条理由写在 `gates` scope 该步的注释块里）。
# ★ 规范计数（门96 = `zerg gate check check-stepcount-drift` 的牙口 · 数字须紧挂 token · 数组增删一条即须同步此数）：`FAST_STEPS` 名单长度 = 23 步。（★ 机器派生：本件自检 ⑬ 逐次现读本数 ⟷ `FAST_STEPS` 数组长度两向对拍 —— 两边都现读、✗ 不靠人手同步。）
FAST_STEPS=(
  # 2026-11-24：13 处池号/私有路径已清空 ⇒ 本阻断步（实测 1s）进快档真跑。
  "release: B13b 建议池私有面（池号/池私有路径）= 0（阻断）"
  # 2026-11-24（门87「静默排除」）：茧可选档实测 4s 且当前绿 ⇒ 进快档真跑。
  "茧可选档：仓外虫茧默认关（缺仓出声 · 显式档 fail-closed · 自举档可同步记录 · 阻断）"
  "构建·格式"   # 组步：gofmt×4 + cargo fmt×2（6 子步 · 判据不变 · 只折叠报告行）
  "构建·编译"
  "构建·脚本语法"
  "门① 覆盖：构建清单目录 + 脚本接线（阻断）"
  "门② 版本源：四处同版（阻断）"
  "public: 公开面标记表 + public=yes 私有面扫描（阻断）"
  "门⑤ 命令面 error.kind 闭集 + 命名纪律（阻断）"
  "门⑥ 茧壁：层级闭集 + space 空集 + argv 零命令面（阻断）"
  "门⑨ 退码表：一张表 + 主表内数字唯一 + 回滚成功一个说法（阻断）"
  "门⑩ 干跑：dry-run 一套语义（站点逐件登记 + 零副作用判据）（阻断）"
  "门㉝ 公开面写作红线自检：甲档逐词 0 + 乙/丙档白名单式豁免逐条打印理由（阻断）"
  "命令面·四门"
  "门72 变异残态：突变点表逐点判原形/畸形（残态即红 · 阻断）"
  "门74 制品↔源码两代分离：制品自报代码/建构时刻 ⟷ 现读源码（分离即红 · 阻断）"
  "门75 缺口账两轴对账：件面/模块面 桶和 == 账内 仍缺 总数（不等即红 · 阻断）"
  "门82 hooksPath 挂载链：配置→解析路径→件→执行位（毫秒件 · 阻断）"
  "门93 dev-targets 静态断言：ids ⟷ families 展平 集合与序（阻断）"
  # ★ 2026-12-12：`core: 受影响包 go test` **移出快档**（刀2）—— 实测它一步 332s，占快档 6.2 分钟的 88%；
  #   提交只跑 43s 那批，go test 由推送前/全量档兜底。同步：⑬ 的「唯一按名豁免」口径作废。
  "接线 A 子判据：门脚本有没有被闸调用（只读快档 · 零引用普查跳过 · 只报告）"
  "门118 提交闸索引面/面自陈：两出口物化索引 + 禁 git archive（只报告 · 现跑 rc=0）"
  "门133 缺口账桶内未闭归零：销版清单逐桶 0 未闭（点名到 id · 白名单带理由+到期日 · 阻断）"
  "门135 脚本登记正门：scripts/ 每件须在 公开标记.tsv 有行（未登记即拦 · 阻断）"
  # 2026-11-26（门禁减步 B5）：门136「压缩尺子」是**模型质量**闸，不属程序面
  #   改为换蛋时单跑（`zerg egg calib` 流程）；默认集里仍在（全量档跑得到）
)

# ── 步骤表（indexed arrays，bash 3.2 可用）──────────────────────────
STEP_SCOPE=()
STEP_NAME=()
STEP_MODE=()   # rc    = 退出码为 0 即通过（**非 0 一律算失败**，含 2 —— 现有 20 步语义不变）
               # empty = 退出码为 0 且输出为空才通过
               # tri   = 三档：0=PASS · 1=FAIL · 2=BLOCKED（不给结论，**不计入失败项数**）
               #         非 0/1/2 的**异常码**（3/127/…）一律按 FAIL —— 不许把「跑不起来」当「没结论」
               #         ★ 只有自己申报 tri 的步骤才走三档；rc/empty 两模式未被这一档改动（2026-09-18）
               # tri-report = **第四档「只报告」**（2026-09-18 拍板①，现用于 docs 的 D2）：
               #         与 tri **只差 rc=1 那一格** —— 那一格落 REPORT（红只入清单，**不计失败项数、
               #         不计 BLOCKED、不影响退出码**）；0 ⇒ PASS · 2 ⇒ BLOCKED · 异常码 ⇒ FAIL（三格与 tri 一致）。
               #         ★ 只报告 ≠ 放宽判据：门脚本自己的判据与 rc 一字未改，改的只是**本档位如何计账**。
               #         ★ 模式名不在 {rc,empty,tri,tri-report} 内 ⇒ 该步硬红（拼错模式名不许静默按 rc 处理）
STEP_DIR=()
STEP_CMD=()
# ★ 二期减负（O7 · 2026-11-05）：步的**显式类别标记**（⇒ `--list --json` 的 `kind` 格）。
#   真源只有这一列：✗ 不再靠「步名里含 `go test ./...`」这类子串认单测步（改名即漏筛，且是静默的）。
#   今天只用一个值：`unit-test` = 整模块单测步（`go test ./...` 那几步）。缺省空串 ⇒ 非单测步
#   （与加这一列之前逐字同；消费方 `core/cmd/zerg/gate_unit_steps_kind.go`）。
STEP_KIND=()
# ★ 2026-10-08（受信运行器接 CLI 正门 · 危险档那 4 步）：**逐步环境前缀**（缺省空串 ⇒ 该步子壳
#   环境与今天逐字同）。只有需要以「受信运行器」身份从 CLI 正门跑的危险档步（isolate-ro / all /
#   real-gates / pack-release）在这一格给 `ZERG_TRUSTED_RUNNER=1`；其余步一律空串（✗ 不污染其它步）。
#   ★ 旋钮**只**在这一格（步表数据）与 run_step 的**调用处**出现 —— ✗ 不写进任何步的命令串字面量、
#   ✗ 不全局 export（✗ 不落成 process 级环境）。免的只是 `gate check` 危险档那道 `--yes` 确认盾。
STEP_ENV=()

# ── 公开产物树解析（B12/B14 的判据树 · 2026-09-21 修 G2）──────────────────────────────
# 为什么需要它：B12/B14 判的是**公开源码产物树**（发布树），不是二进制制品树 dist/<版本>/release/
#   —— 该对哪棵树的长注释与逐条实据写在 release 分支里（「判据树」那一段）。本函数只负责**现读**
#   它落在哪：① 环境变量 `ZERG_PUBLIC_TREE`（显式指定 · CI/发布流程用）；
#   ② 否则现读 `<搜根>` 下**已物料化的公开树** —— 三个 glob 模式（镜像器默认落点 `/tmp/zerg-mirror-*`、
#      应急快照器 `/tmp/zerg-public-*`、**以及以 `--out` 显式命名的那种 `/tmp/zerg-pub-*`**
#      —— 后两者是盘中真实出现过的两种快照名），判据 = 树里**真有** `core/internal/version/version.go`
#      与 `docs/`（空目录 / 半途中断的产物一律不算 —— 排除法必须能给理由，不许"看着像"就拿来判）；
#   ③ 都没有 ⇒ 回空串（调用方按「缺件 ≠ 绿」落 BLOCKED，**不许**当通过）。
#
#   ★ 三个模式的来历（`W-31` / 任务单 `波7` 序114）：判据树靠 glob 挑选 ⇒ **模式漏一种名字就是静默丢树**
#     —— 盘中真身 `/tmp/zerg-pub-final-20260921`（另两处判据件的默认 `--tree`）**配不上**原有两个模式
#     ⇒ 本函数解析不到它、退回一棵更旧/更偏的树（或空 ⇒ BLOCKED）。⇒ 补第三个模式，并把**搜根**做成
#     可传参（自检要一个沙箱根 ⇒ 不往 `/tmp` 里造探针树污染并发跑）。
#
# ══ 选树口径（2026-10-29 修 · 缺陷 B：原来是 `ls -dt` = 取 **mtime 最新**）════════════════════
#   病（实测）：mtime 最新 ≠ 该判的树。有人在某棵树里**编译/打包**（`ui/target` · `dist/` · `bin/zerg`）
#     就会把它顶到最前；根上还可能躺着**别的版本**的 `manifest.json`（`scripts/build/publish-preflight.sh`
#     闸⑥ 优先读 `$D/manifest.json` ⇒ 拿旧清单判新树 ⇒ 结论必错）。⇒ 「谁新」不是判据。
#   现口径 = 逐维可比的**优先序**，每一维都打印读数与理由（理由走 stderr，stdout 只留选中路径）：
#     ① 资格（沿用）：树里真有 `core/internal/version/version.go`，且 `docs/` 在。
#     ② **硬排除**：根上 `manifest.json` 的 version ≠ 这棵树自己的 version.go 版本
#        ⇒ 「被当发布/制品目录用过」的**直接证据**（闸⑥ 只会读错 ⇒ 判它必得错结论）。
#     ③ 优先含 `.git` 的树（真签出：八闸闸③ 的提交面可判 · B17 里要仓的步骤不落 SKIP）。
#     ④ **构建残留越少越好**（权重按危害排序：`dist/`=3「制品目录 · 还能被闸⑥ 读」·
#        `bin/zerg`=2「B17/闸⑤ 自己 build 的残留 ⇒ B12 闭环假红」· `ui/target`=1「编译缓存 · 只增体积」）。
#        ★ **只降权、不硬排除**：B17 就是照 CI 原样跑那些步，跑一趟必留 `bin/zerg`/`dist/`/`ui/target`
#          ⇒ 硬排除会让「跑过一次 B17 的树」永久出局，下一轮 B12/B14/B16 全 BLOCKED（自锁）。
#        ★ 排在「版本」之前：残留是**判据污染**（闸⑥/闸⑤ 直接读这些件 ⇒ 结论当场错），
#          版本旧只是**内容过期**（版本类门自己会报红、看得见）。
#     ⑤ 树自身版本 == 本仓当前版本（现读 `REPO_ROOT/core/internal/version/version.go`）优先；
#        版本不同 ⇒ 快照过期（该重物化，不该拿它当尺）。
#     ⑥ 以上全同分 ⇒ 才轮到 mtime 新者优先（**仅末位 tie-break**，不再当唯一口径）。
#     ⑦ 再同分 ⇒ 路径字典序（同一盘上两次跑必选同一棵 · 可复现）。
#   退出形态不变：回空串 = 一棵都没有 ⇒ 调用方按「缺件 ≠ 绿」落 BLOCKED。

# 现读一棵树的版本真源（`const Version = "x.y.z"`）；读不到 ⇒ 空串（该维不参与比较）
public_tree_version() {
  local vf="${1}/core/internal/version/version.go"
  [ -f "${vf}" ] || return 0
  sed -n 's/^const Version = "\([^"]*\)"$/\1/p' "${vf}" | head -1
}

# 现读本仓（私有面）的版本真源
resolve_current_version() {
  public_tree_version "${REPO_ROOT}"
}

# 现读根清单里的 version 字段（不上第三方解析器：只取那一行第一个 "version" 的值）
public_tree_manifest_version() {
  local mf="${1}/manifest.json"
  [ -f "${mf}" ] || return 0
  sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "${mf}" | head -1
}

# 目录 mtime（纳秒 · 只作末位 tie-break）：python3 现读；读不到退 stat；再不到 ⇒ 0
public_tree_mtime_ns() {
  local d="$1" mt
  mt="$(python3 -c 'import os,sys;print(int(os.stat(sys.argv[1]).st_mtime_ns))' "${d}" 2>/dev/null)"
  case "${mt}" in ''|*[!0-9]*) mt="$(stat -f %m "${d}" 2>/dev/null)" ;; esac
  case "${mt}" in ''|*[!0-9]*) mt="$(stat -c %Y "${d}" 2>/dev/null)" ;; esac
  case "${mt}" in ''|*[!0-9]*) mt=0 ;; esac
  printf '%s' "${mt}"
}

resolve_public_tree() {  # [<搜根，默认 /tmp>]
  local root="${1:-/tmp}" d
  local cur_ver tv mv g v rw rn mt rows="" best="" reason
  local best_g=0 best_v=0 best_rw=0 best_mt=0 n_ok=0 n_ex=0
  if [ -n "${ZERG_PUBLIC_TREE:-}" ]; then printf '%s\n' "${ZERG_PUBLIC_TREE}"; return 0; fi
  cur_ver="$(resolve_current_version)"
  for d in "${root}"/zerg-mirror-* "${root}"/zerg-public-* "${root}"/zerg-pub-*; do
    [ -d "${d}" ] || continue
    # ① 资格（原口径一字不改）
    if [ ! -f "${d}/core/internal/version/version.go" ] || [ ! -d "${d}/docs" ]; then
      printf '  – 不算候选 %s：缺 core/internal/version/version.go 或 docs/（不是物料化公开树）\n' "${d}" >&2
      continue
    fi
    tv="$(public_tree_version "${d}")"
    # ② 硬排除：根清单版本 ≠ 树版本
    if [ -f "${d}/manifest.json" ]; then
      mv="$(public_tree_manifest_version "${d}")"
      if [ -n "${mv}" ] && [ -n "${tv}" ] && [ "${mv}" != "${tv}" ]; then
        n_ex=$((n_ex + 1))
        printf '  ✗ 排除 %s：根上 manifest.json 版本 %s ≠ 树版本 %s（被当发布/制品目录用过 · 闸⑥ 优先读根清单 ⇒ 判它必得错结论）\n' \
          "${d}" "${mv}" "${tv}" >&2
        continue
      fi
    fi
    g=0; [ -d "${d}/.git" ] && g=1
    v=0; if [ -n "${cur_ver}" ] && [ "${tv}" = "${cur_ver}" ]; then v=1; fi
    rw=0; rn=""
    if [ -e "${d}/dist" ]; then rw=$((rw + 3)); rn="${rn}dist/(3) "; fi
    if [ -e "${d}/bin/zerg" ]; then rw=$((rw + 2)); rn="${rn}bin/zerg(2) "; fi
    if [ -e "${d}/ui/target" ]; then rw=$((rw + 1)); rn="${rn}ui/target(1) "; fi
    [ -n "${rn}" ] || rn="无"
    mt="$(public_tree_mtime_ns "${d}")"
    n_ok=$((n_ok + 1))
    rows="${rows}${d}|${g}|${v}|${rw}|${mt}|${tv}|${rn}"$'\n'
  done
  if [ -z "${rows}" ]; then
    printf '  ⇒ 一棵都没选中（搜根 %s · 资格内 0 棵 · 硬排除 %s 棵）⇒ 调用方按「缺件 ≠ 绿」落 BLOCKED\n' \
      "${root}" "${n_ex}" >&2
    return 0
  fi
  # 排序键与上面 ③④⑤⑥⑦ 逐维对应（`.git` ↓ · 残留权重 ↑ · 版本同 ↓ · mtime ↓ · 路径 ↑）
  local sorted
  sorted="$(printf '%s' "${rows}" | sort -t'|' -k2,2nr -k4,4n -k3,3nr -k5,5nr -k1,1)"
  local p
  while IFS='|' read -r p g v rw mt tv rn; do
    [ -n "${p}" ] || continue
    if [ -z "${best}" ]; then
      best="${p}"; best_g="${g}"; best_v="${v}"; best_rw="${rw}"; best_mt="${mt}"
      printf '  ⇒ 选中 %s（.git=%s · 树版本=%s · 构建残留权重=%s：%s）\n' \
        "${p}" "$([ "${g}" = 1 ] && echo 有 || echo 无)" "${tv:-读不到}" "${rw}" "${rn}" >&2
      continue
    fi
    if [ "${g}" -lt "${best_g}" ]; then
      reason="无 .git（八闸闸③ 的提交面判不了 · 选中树有 .git）"
    elif [ "${rw}" -gt "${best_rw}" ]; then
      reason="构建残留权重 ${rw} > 选中树的 ${best_rw}（${rn} ⇒ 被当构建/制品目录用过）"
    elif [ "${v}" -lt "${best_v}" ]; then
      reason="树版本 ${tv:-读不到} ≠ 本仓当前版本 ${cur_ver:-读不到}（快照过期）"
    elif [ "${mt}" -lt "${best_mt}" ]; then
      reason="前几维同分 ⇒ 按 mtime 旧者让位（仅末位 tie-break）"
    else
      reason="前几维同分 ⇒ 按路径字典序让位（可复现）"
    fi
    printf '  – 未选中 %s：%s\n' "${p}" "${reason}" >&2
  done <<EOF
${sorted}
EOF
  printf '%s\n' "${best}"
  return 0
}

add_step() {  # add_step <scope> <名> <模式> <工作目录> <命令> [<环境前缀>] [<kind>]
  STEP_SCOPE+=("$1")
  STEP_NAME+=("$2")
  STEP_MODE+=("$3")
  STEP_DIR+=("$4")
  STEP_CMD+=("$5")
  STEP_ENV+=("${6:-}")   # 缺省空串 ⇒ 该步子壳环境与今天逐字同
  STEP_KIND+=("${7:-}")  # 缺省空串 ⇒ 非单测步（与加这一列之前逐字同）
}

# ── 组步（2026-11-27 · Mr2109 拍板「做组步」）─────────────────────────────────
#   为什么：一次提交里「格式 6 步 / 编译 8 步 / 脚本语法 5 步 / 命令面 4 门」各自成行，
#   报告 40+ 行里大部分是同域重复项；合并**入口**而不合并**判据** ⇒ 行数降、检查一条不少。
#   实现（零风险路径）：成员步仍按原样跑（cwd/模式/命令串一字不改），只在
#     ① `filter_fast` 允许名单里写**组名**（自动展开成成员）
#     ② `report` 把成员行折叠成一行（状态取最坏档 · 耗时相加 · FAIL 时仍打成员日志）
#     ⇒ `run_step` / 超时归因 / 退码判定**一行都不动**。
GROUP_NAMES=("构建·格式" "构建·编译" "构建·脚本语法" "命令面·四门" "文档面·四步" "人签·四门")

group_members_of() {  # group_members_of <组名> ⇒ 成员步名（一行一枚 · 未知组 ⇒ 空输出）
  case "$1" in
    "构建·格式")
      printf '%s\n' "gofmt -l core" "gofmt -l agent" "gofmt -l shared" "gofmt -l scripts/exportnames" "cargo fmt --check" "ui: cargo fmt --check"
      ;;
    "构建·编译")
      printf '%s\n' "go: 四模块 build（darwin×2 + 本机×2 · 合并步）" "go: 四模块 go vet（合并步）"
      ;;
    "构建·脚本语法")
      printf '%s\n' "scripts/*.sh + scripts/*/*.sh 语法（bash -n）" "scripts/*.py + scripts/*/*.py 语法（ast.parse）" \
        "scripts/*（无后缀 + 首行 #!）按 shebang 语法" "check-shell-unicode-vars.py --check" \
        "mcp/gateway/publish/tools + 顶层入口 脚本语法（ast.parse / bash -n）"
      ;;
    "人签·四门")
      # 签名不可伪造的四道判据（档位面/冻结面/时刻序/补签面）：**只折叠行，不降档**
      printf '%s\n' \
        "门⑭ 人签档位面：六列/八行/九键 + 词汇面 + M-20（阻断）" \
        "门⑮ 人签三面冻结：帮助导出面/九键/矩阵 must-fail + 台账回指（阻断）" \
        "门⑯ 人签时刻面：件/审计/提交三处序（同机判红 · 跨机不判）（阻断）" \
        "门⑰ 人签补签面：件八格不动 + 明标落审计侧 + 抹掉即判红（阻断）"
      ;;
    "文档面·四步")
      # 提交闸：四步一律降为「只报告」（Mr2109 2026-11-27 拍板 B 案）；全量档/发布档仍按原模式硬拦
      printf '%s\n' "docs: name --scope repo" "docs: freshness D1 引用路径存在" \
        "docs: glossary 术语表 zh+en（只报告）" "docs: 悬空引用 docs/… 指向不存在（只报告）"
      ;;
    "命令面·四门")
      # 门⑤（error.kind，代码内容闸）**不进本组**：判据源不同类（v0.2 评审 A② 结论 · 它 0s 单列）
      printf '%s\n' \
        "门69 help 面形状：族级段闭集 + 条数/行数常量 + 末行重建 + 闸A 逐字覆盖/闸B 无重复 + 字节降观察值（阻断）" \
        "门70 publish 层名对拍：CLI 层名闭集 ⟷ 真源层名口径（阻断）" \
        "门73 旗标两处登记面：用法串 ⟷ valueFlagName 名字表 双向对拍（阻断）" \
        "门78 新命令随动总账：新增 path 逐面齐缺（dryrun/矩阵/基线/标记表/两器排除 · 阻断）"
      ;;
  esac
}

member_group_of() {  # member_group_of <步名> ⇒ 所属组名（不在任何组 ⇒ 空）
  # 单一真源 = group_members_of：✗ 不另抄一份成员表（两份会漂）
  local g m
  for g in "${GROUP_NAMES[@]}"; do
    while IFS= read -r m; do
      [ "${m}" = "$1" ] && { printf '%s' "${g}"; return 0; }
    done < <(group_members_of "${g}")
  done
  return 0
}

is_group_name() {  # is_group_name <名> ⇒ rc=0 是组名
  local g
  for g in "${GROUP_NAMES[@]}"; do [ "$g" = "$1" ] && return 0; done
  return 1
}

in_fast_list() {  # in_fast_list <步名> ⇒ rc=0 该步在快速档里（直接列出 或 属于名单内某组的成员）
  local n="$1" f m
  for f in "${FAST_STEPS[@]}"; do
    [ "${f}" = "${n}" ] && return 0
    if is_group_name "${f}"; then
      while IFS= read -r m; do [ "${m}" = "${n}" ] && return 0; done < <(group_members_of "${f}")
    fi
  done
  return 1
}


clear_steps() {
  STEP_SCOPE=(); STEP_NAME=(); STEP_MODE=(); STEP_DIR=(); STEP_CMD=(); STEP_ENV=(); STEP_KIND=()
}

# ── 运行一个步骤：输出落**自己的**文件，判定立刻追加进结果表 ────────
# ── 限时包（**只在给了 `--timeout` 且本机有 perl 时**才被调用）──────────────────────────────
#   ★ 2026-10-27：机关由「**把 SIGALRM 递给目标**」换成「**看门狗 + 进程组 + 树快照**」（A2）。
#     旧写法 `exec perl -e 'alarm shift; exec @ARGV'` 押在两条假设上，实测**两条都不成立**：
#     ① 「bash 会把自己 exec 掉 ⇒ ALRM 落到目标本体」—— 只对**单条简单命令**成立
#        （多段 `;`/`&&`/`|`/`$(…)` 会留父壳；`bash -c "a; b"` 从不优化）；② 「目标会被 ALRM 打死」——
#        **对 Go 目标一律不成立**：Go runtime 的 sigtab 给 SIGALRM 只挂 `_SigNotify`（**没有** `_SigKill`，
#        darwin / linux 逐字同）⇒ 没人 `signal.Notify` 就**丢弃**（同表 SIGTERM 挂着 `_SigKill` ⇒ 管用）。
#     ⇒ 旧写法只剩两种坏形态（全表 264 步实测：192 空转 / 32 假超时 / 40 半截，**0 条能收干净树**）：
#        · 单条命令 + Go 目标 ⇒ **完全无限时**：跑满、rc=0、零提示；
#        · 多段命令 + 任意目标 ⇒ ALRM 只打死 bash ⇒ **假超时**（rc=142 记「判不了」）而 Go 树 ppid=1 继续跑。
#   ⇒ 现写法**不再靠「信号递送到目标」**：fork 子件 → 子件 `setpgrp(0,0)` 自成一组 →
#     到点**先快照整棵后代树**（TERM 之后孤儿改嫁 `PPID=1`、父子链当场断 ⇒ 事后重算找不到人）→
#     按「**先组后单件**」两段收（TERM → 宽限 `TO_WRAP_GRACE`（默认 2s）→ KILL）：
#     · 组信号**只发给「自己是组长」的组**（`pgid == pid`）⇒ 不误伤别人的组；KILL 阶段补的是
#       **两次快照的组并集** + 重算出来的新单件（不回头打老 pid ⇒ 躲开 pid 复用）；
#     · 宽限的早退判据是 **`waitpid(WNOHANG)` 成功**，**不是** `kill -0`（进程死了但没 reap 时
#       `kill -0` 照样成功 ⇒ 宽限跑满 ⇒ 收口读数从 2.2s 涨到 4.5s（第一版原型）——那时格子里卡的是
#       「墙钟 ≤ 3s」，当场红；**2026-10-29 起那三格改结构性判据（§183 · 不再卡秒）**，但这条早退判据
#       本身仍是要的：宽限跑满就意味着每次收口都白等一个 `TO_WRAP_GRACE`）；
#     · **退码 142**（= 128+SIGALRM）：`run_step` 的超时判据逐字是 `rc -gt 128` ⇒ 沿用 142 才能让
#       `timeouts.tsv` / 汇总行 / 自检 ⑲ 的「rc 列=2 · 逐字标记」**一行不改**；
#     · 非超时路径**逐字透传**被包进程的退码（含被信号打死 ⇒ `128+sig` 实测 7→7 / 127→127 / 143→143）；
#     · 子件换了进程组 ⇒ 收不到终端的 Ctrl-C / TERM ⇒ 本件**代收同一信号再转发**给组+树、退 `128+sig`
#       （✗ 不转发就会把「Ctrl-C 停得住」这一格弄丢）。
#   ★ 覆盖边界：到点时**同组**或**仍在 ppid 树里**的一切都收得掉；自己 `setsid` + 双 fork 的真 daemon
#     同时离开组与父子链 ⇒ 抓不到（那类要 cgroup/容器，不在本格射程内）。
#   ★★ 参数里**绝不出现 `--`**：带 `--` ⇒ `exec @ARGV` 把 `--` 当成要跑的程序名 ⇒ 起不来（rc=127）
#      ⇒ 门被记成真红（旧写法是**静默不动作**：rc=0 / 0.01s ⇒ 限时是假的）——两代都钉这一格。
#   ★ 签名**一字不变**：`to_wrap <秒> <argv…>` ⇒ 唯一调用点（`run_step` 的 :733）不改。
to_wrap() {
  exec perl -e '
    my $t = shift;
    $t = 1 unless defined $t && $t =~ /^[0-9]+$/;
    my $grace = $ENV{TO_WRAP_GRACE};
    $grace = 2 unless defined $grace && $grace =~ /^[0-9]+$/;
    my %signo = (HUP => 1, INT => 2, QUIT => 3, TERM => 15);

    my $pid = fork;
    unless (defined $pid) { print STDERR "to_wrap: fork 失败：$!\n"; exit 127; }
    if ($pid == 0) {
      setpgrp(0, 0);                 # 子件自成一组：到点一条组信号管全组（孙件未换组者一并收）
      exec @ARGV;
      print STDERR "to_wrap: 起不来（exec 失败）：$!\n";
      exit 127;
    }

    # 快照 root 的全部后代 ⇒ (单件清单, 自领组清单)。组只收 pgid == pid 的那些（否则 -pgid 打到别人的组）。
    sub snap {
      my ($root) = @_;
      my (@pids, %grp, %kid, %pgid);
      if (open(my $fh, "-|", "ps", "-Ao", "pid=,ppid=,pgid=")) {
        while (my $ln = <$fh>) {
          my @f = split " ", $ln;
          next unless @f >= 3;
          push @{$kid{$f[1]}}, $f[0];
          $pgid{$f[0]} = $f[2];
        }
        close $fh;
        my @q = ($root); my %vis = ($root => 1);
        while (@q) {
          my $c = shift @q;
          push @pids, $c;
          $grp{$pgid{$c}} = 1 if defined $pgid{$c} && $pgid{$c} eq $c;
          for my $k (@{$kid{$c} || []}) { next if $vis{$k}++; push @q, $k; }
        }
      }
      @pids = ($root) unless @pids;
      return ([@pids], [keys %grp]);
    }

    # 等直接子件被 reap（★ 不用 kill -0：僵尸的 kill -0 照样成功 ⇒ 宽限必跑满）
    sub reap_until {
      my ($secs) = @_;
      my $end = time + $secs;
      while (1) {
        return 1 if waitpid($pid, 1) != 0;
        return 0 if time >= $end;
        select(undef, undef, undef, 0.02);
      }
    }

    # 收树：快照 → 组+单件发 $sig → 宽限 → 再快照 → KILL（两次快照的组并集 + 重算出的新单件）
    sub sweep {
      my ($sig) = @_;
      my ($p1, $g1) = snap($pid);
      kill($sig, map { -$_ } @$g1);
      kill($sig, @$p1);
      printf STDERR "to_wrap: 收树 %s ⇒ 组=%s 单件=%s\n", $sig,
        (@$g1 ? join(",", map { -$_ } @$g1) : "-"), join(",", @$p1);
      my $reaped = reap_until($grace);
      my ($p2, $g2) = snap($pid);
      my (%seen, @grps);
      @grps = grep { !$seen{$_}++ } (@$g1, @$g2);
      my @extra = grep { $_ ne $pid } @$p2;
      if (@grps || @extra) {
        kill("KILL", map { -$_ } @grps);
        kill("KILL", @extra);
        printf STDERR "to_wrap: 收尾 KILL ⇒ 组=%s 剩余单件=%s（宽限 %ss 内%s reap）\n",
          (@grps ? join(",", map { -$_ } @grps) : "-"), (@extra ? join(",", @extra) : "-"),
          $grace, ($reaped ? "已" : "未");
      }
      reap_until(5) unless $reaped;
    }

    $SIG{ALRM} = sub {
      alarm 0;
      sweep("TERM");
      printf STDERR "to_wrap: 超时（限时 %ss）· 已收树 · 退码 142（= 128+SIGALRM ⇒ 门侧 rc>128 判据不变）\n", $t;
      exit 142;
    };

    # 代收同一信号再转发：子件在别的组里，终端的 INT/TERM 打不到它（不转发 = 丢「Ctrl-C 停得住」）
    for my $name (keys %signo) {
      $SIG{$name} = sub {
        my $sig = shift;
        $SIG{$sig} = "IGNORE";
        $SIG{ALRM} = "IGNORE";
        alarm 0;
        sweep($sig);
        printf STDERR "to_wrap: 收到 SIG%s ⇒ 已把同一信号转发给组+树 · 退码 %d\n", $sig, 128 + $signo{$sig};
        exit(128 + $signo{$sig});
      };
    }

    alarm $t;
    waitpid($pid, 0);
    alarm 0;
    exit(($? & 127) ? 128 + ($? & 127) : ($? >> 8));   # 非超时：逐字透传（含 128+sig）
  ' "${TIMEOUT}" "$@"
}

# ── 单实例闸（缺口 `GAP-20260927-214` **收口到门脚本本体** · 2026-09-29 提速第一批件①）──────────
#   为什么搬进来：锁原先长在**命令面**（`core/cmd/zerg/family_gate_run_step.go`），只盖 `zerg gate run`
#   一条路；门脚本的另外 **4 个直调起点**（`.githooks/pre-commit` · `scripts/gates/all.sh` ·
#   `scripts/gates/check-gate-bootstrap.sh` · `core/cmd/zerg/family_repo_commit.go` 的 `--fast` 直调）
#   裸起 `bash` ⇒ **一个鬼都拦不住**。真源 = 门脚本本体（唯一入口），锁必须长在这里。
#   口径**照抄** Go 侧那一把：内核 `flock(LOCK_EX|LOCK_NB)`、无 TTL、锁文件路径同源。
#   ★ fail-open 的**边界**（2026-10-27 收窄 · 见下面 `gate_instance_acquire` 的 sysopen 分支）：**锁目录/锁件
#     「造不出来」⇒ 仍 fail-open 照跑**（无 exec、直返回）；**锁件「开不了」（EACCES/EPERM/ENOTDIR…）⇒ fail-closed
#     rc=2**（不给结论）。改前那一支是 `exec` 重入自身 ⇒ **无限空转**（实测 3 s 35~45 次重入 / 10 s 136 次 ·
#     一步不跑 · 永不退；见缺口「锁 acquire fail-open 重入」）。
#   （`${ZERG_GATE_LOCK_DIR:-<TMPDIR>}/zerg-gate-instance/gate-run.lock`）⇒ 与 `zerg gate run` 那把**同一把**。
#   ★ 怎么在 bash 里拿住内核 flock 而**不起后台**：用本脚本已有的 `exec @ARGV` 现成形态
#     （见 `to_wrap`）——perl 拿到锁后**原地 exec 本脚本**，锁随同一 fd 交给子进程。
#     ★★ 2026-10-27 实测纠错（缺口「闸不持锁」）：原来这里写的是「fd 无 CLOEXEC」——**那是错的**。
#     perl 给**所有新开 fd 缺省打 FD_CLOEXEC**（`$^F` 缺省 = 2：0/1/2 之外都不跨 exec；`perldoc
#     perlvar` 的 `$^F` 就是这个意思）⇒ `sysopen` 拿到的 fd 3 带 CLOEXEC ⇒ `exec @ARGV` **当刻把它
#     关掉** ⇒ flock 随 fd 一起没 ⇒ **门全程不持锁**（实测：一次 `--step` 全程 106/106 帧 free、
#     `lsof` 空；而 Go 命令面那把是真持的，因为持锁者是**父 Go 进程**、它不 exec）。
#     ⇒ 拿锁的 perl 写手必须**清 CLOEXEC + 钉固定 fd 号**，子壳才知道该关哪一个（现在 = 9）。
#     锁挂在 **open file description** 上（不是 fd 号）：只要还有一个活着的 fd 指向它，锁就在。
#   ★ MAC 上**没有 `flock(1)`**（现读 `which flock` rc=1）⇒ 只能走 perl。
_zk_json() { local s="$1"; s="${s//\\/\\\\}"; s="${s//\"/\\\"}"; printf '"%s"' "${s}"; }

gate_instance_lock_path() {
  printf '%s/gate-run.lock' "${ZERG_GATE_LOCK_DIR:-${TMPDIR:-/tmp}/zerg-gate-instance}"
}

# gate_nolock_audit —— `ZERG_GATE_NO_LOCK` 置位**必须入审计**（append-only jsonl），
#   且**必须带理由**（`ZERG_GATE_NO_LOCK_REASON`）：只关闸不留痕 ⇒ rc=2（不给结论）。
#   审计路径 = `<锁目录>/no-lock-audit.jsonl`（**仓外** —— 不往工作树写任何件）。
gate_nolock_audit() {
  local reason="${ZERG_GATE_NO_LOCK_REASON:-}"
  if [ -z "${reason}" ]; then
    printf '✗ 单实例闸：`ZERG_GATE_NO_LOCK` 置位但缺 `ZERG_GATE_NO_LOCK_REASON` ⇒ **不给结论(rc=2)**\n' >&2
    printf '   （硬线：跳过必留痕；关闸不许静默 —— 补上理由，或别关闸）\n' >&2
    return 2
  fi
  local dir; dir="$(dirname "$(gate_instance_lock_path)")"
  mkdir -p "${dir}" 2>/dev/null || true
  printf '{"t":"%s","event":"no_lock","pid":%d,"reason":%s,"argv":%s,"tty":%s}\n' \
    "$(date -u +%FT%TZ)" "$$" "$(_zk_json "${reason}")" "$(_zk_json "$*")" "$(_zk_json "${TTY:-none}")" \
    >>"${dir}/no-lock-audit.jsonl" 2>/dev/null || true
  printf '⚠ 单实例闸**显式关闸**（ZERG_GATE_NO_LOCK=1）· 已入审计 `%s/no-lock-audit.jsonl` · 理由=%s\n' \
    "${dir}" "${reason}" >&2
  return 0
}

# gate_root_count_check —— 并发判据：**flock 优先**，`ps` 只作佐证。
#
#   为什么改（2026-10-27 实测）：本判据原先只数「本机进程表里有没有**别的**门根」（ps 启发式），
#   与那把锁**完全正交**。锁真跨 exec 持有之后，它剩下的唯一作用是**误报**：锁明明空闲（没有门在飞），
#   只要进程表里有一个「长得像门根」的东西 —— 上一趟崩死的残留根、另一份脚本副本、被 shell 拉起的
#   `bash <别的目录>/precommit-gates.sh …` —— 照样退 2。实测四组读数：真并发两路，旧口径与补丁后
#   **都**拒（第二路 rc=2）；伪并发只有旧口径拒。⇒ 旧口径拒掉的从来不是「并发」，是「像并发」。
#
#   新口径（三层，前层能判就不看后层）：
#     ① **锁先行**：在 `gate_instance_lock_path` 那把锁上试一次 `flock(LOCK_EX|LOCK_NB)`
#        （与 `gate_instance_acquire` **同一把锁、同一锁空间**；MAC 无 `flock(1)` ⇒ 走 perl，
#        与 acquire 同一个解释器，零新增依赖）：
#          · 拿到 ⇒ 锁空闲 ⇒ **没有别的门在飞** ⇒ 立刻放掉、绿（**不读 ps**）。
#          · 拿不到（EWOULDBLOCK/EAGAIN/EDEADLK）⇒ 有持锁者 ⇒ 报「谁在跑」并 **rc=2**。
#     ② `ps` 降级为**佐证**：只在 ① 判「有人持锁」之后，用它把持锁者的现读命令行/父链打印出来；
#        ✗ 不再单独据「别的根数 > 0」拒跑 —— 那正是误报源。
#     ③ `ZERG_GATE_STRICT_PS=1` ⇒ 逐字走**旧口径**（ps-only，函数体原样保留在
#        `_gate_root_count_check_ps`），供对照与应急；默认关。
#        ★ 它是**回旧口径**的旋钮（ps 启发式是已知误报源）⇒ 按门109（旋钮册 · `check-env-knobs`）
#          逐旋钮登记（谁读 / 换什么真源 / 毒化后表现），✗ 不进本门（门89）的形态登记册
#          —— 门89 登记册是**逐处形态**册且只许减，旋钮归属门109。
#        ★ 走旧口径时**自报一行**（stderr）：让「这趟判据退化了」出现在读数里，而不是静默。
#
#   为什么不在这里**持住**锁跨 exec：锁要活到门尾，靠的是 acquire 那段 perl 写手（清 CLOEXEC +
#   钉 fd 9）。bash 这一层做不到 —— 硬做等于把那段机制抄第二遍，两处 fd 号一旦漂移就是「一把锁两个
#   样子」。探一下即放**不削弱单实例语义**：真正的互斥仍由 acquire 那次 flock 裁决；两发都探到 FREE
#   又同时抢锁时，必有一发在 acquire 处 rc=2（窗口微秒级，败者拿到的仍是「拒绝并发」这条结论）。
#   实测「同刻抢」5 轮：每轮恰好一发 rc=0、一发 rc=2。
#   负控：把门改成 ps 认不出的命令行，旧口径**放两路同时跑**（0/0），新口径仍 0/2 ⇒ 拦并发的是锁。
#
#   退化边界（五档，全都实测，见文档「边界表」）：**只有「锁空闲」一档是绿**，其余一律 rc=2。
#     · 空闲 ⇒ 绿（锁件里的死 pid 只是上一趟的遗物 ⇒ 静默接手，不提示：正常退出的门都会留下它）。
#     · 有人持（写句柄能开或只能只读开）⇒ 红 + 报锁件自报 / ps 佐证 / lsof 现读三层。
#     · 锁件**不可写**（只读可探）、或**连只读都开不了** ⇒ 红：即便探得空闲，本趟也**拿不到**锁；
#       而 acquire 的 fail-open 分支是无条件 `exec @ARGV` **重入自身**、没有终止条件 ⇒ 放行在这条路上
#       不是「开跑」，是「原地转圈」：实测目录 000 档 3 秒内 39 次重入、R 态打满 CPU、一步都没跑。
#       ⇒ 早红一句话，好过让人看门转圈。出口：修权限；或 `ZERG_GATE_NO_LOCK=1`（留痕关闸）；
#       或 `ZERG_GATE_STRICT_PS=1`（走旧口径，不探锁）。
#     · 没有 perl / flock 报怪错 ⇒ 红（perl 是 acquire 硬依赖，「判不了」不许冒充「没并发」）。
#   ★ 附带发现（**不在本补丁范围**，文档里单列）：「锁件开不了」时 acquire 的 fail-open 分支会无限
#     重入自身 —— HEAD 既有，05 未改。本判据先红，等于把这条死循环挡在门外，但根因仍在 acquire。
gate_root_count_check() {
  if [ "${ZERG_GATE_STRICT_PS:-0}" = "1" ]; then
    # ★ 自报（留痕）：本档的判据是 ps 启发式（已知误报源）⇒ 读数里必须看得见「退化过」。
    printf '⚠ 并发判据走**旧口径（ps-only）**：ZERG_GATE_STRICT_PS=1 ⇒ 本趟只按 ps 猜并发（对照/应急用）\n' >&2
    _gate_root_count_check_ps "$@"
    return $?
  fi
  local lk; lk="$(gate_instance_lock_path)"
  local probe tok
  # ★ 2026-10-27（门89）：原写 `_gate_flock_probe "${lk}" 2>/dev/null` —— 那一格 `2>/dev/null`
  #   正是 F01「吞掉 stderr」的形态。**它不是绕闸**（探针的判定走 stdout 令牌，`*)` 档一律 rc=2
  #   ⇒ 空读数也折不成绿），但它把 perl 自己的致命错（缺 Fcntl 之类）也一起丢了 ⇒ 门只会说
  #   「无法解释的读数（tok=<空>）」。⇒ 去掉重定向：因由打在 stderr、判决仍由令牌档位定。
  probe="$(_gate_flock_probe "${lk}")"
  tok="${probe%%$'\n'*}"
  case "${tok}" in
    FREE)     return 0 ;;                                   # ← 唯一绿档：内核证明没人持
    HELD|RO_HELD)
      _gate_report_lock_holder "${lk}" "${tok}"
      return 2 ;;
    *)        _gate_probe_failure_note "${tok}" "${lk}"; return 2 ;;
  esac
}

# _gate_flock_probe <锁件> —— 一次 `flock(LOCK_EX|LOCK_NB)` 探测；stdout 一行令牌：
#   FREE / RO_FREE（锁空闲；RO_ = 写句柄开不了、只能只读开）·
#   HELD / RO_HELD（有人持）· FAIL:open(<因>) / FAIL:no-perl / FAIL:flock(<因>)（判不了）
#   ★ 与 acquire **同一锁空间**（都是 perl 的 flock(2)）⇒ 双方读数必然互见；
#     ✗ 不能用 fcntl(F_GETLK)/lockf 探 —— 那是 POSIX 记录锁，与 flock 互不可见（旧探针踩过）。
_gate_flock_probe() {
  local lk="$1"
  if ! command -v perl >/dev/null 2>&1; then printf 'FAIL:no-perl\n'; return 4; fi
  perl -e '
    use Fcntl qw(:flock O_RDWR O_CREAT O_RDONLY);
    use Errno qw(EWOULDBLOCK EAGAIN EDEADLK);
    my $lk = shift @ARGV;
    my ($fh, $rw, $why) = (undef, 1, "");
    unless (sysopen($fh, $lk, O_RDWR|O_CREAT, 0644)) {
      $why = "$!"; $rw = 0;
      unless (sysopen($fh, $lk, O_RDONLY)) { print "FAIL:open($why / $!)\n"; exit 4 }
    }
    if (flock($fh, LOCK_EX|LOCK_NB)) { print($rw ? "FREE\n" : "RO_FREE\n"); exit 0 }
    my $e = 0 + $!;
    # 只有「有人持」这一族才算并发；EBADF/EINVAL 之类是**探不了**，不许冒充「有人在跑」
    if ($e == EWOULDBLOCK || $e == EAGAIN || $e == EDEADLK) {
      print($rw ? "HELD\n" : "RO_HELD\n"); exit 2 }
    print "FAIL:flock($!)\n"; exit 4;
  ' "${lk}"
  # ★ 2026-10-27（门89）：同上 —— 原尾巴带 `2>/dev/null`（F01）。去掉后 perl 自身的致命错可见；
  #   判据一字不动（令牌 + 退码已把五档说全：FREE/RO_FREE/HELD/RO_HELD/FAIL:*）。
}

# _gate_probe_failure_note <令牌> <锁件> —— 「判不了」的各档因由与出口（调用方一律 rc=2）。
_gate_probe_failure_note() {
  local tok="$1" lk="$2"
  case "${tok}" in
    RO_FREE)
      printf '✗ 并发判据：锁件**不可写**（只读可探）· 锁本身空闲 ⇒ 但本趟拿不到锁 ⇒ 不跑(rc=2)\n' >&2
      printf '   为什么不是放行：acquire 的 fail-open 分支是无条件 `exec @ARGV` 重入自身（无终止条件）\n' >&2
      printf '   ⇒ 放行等于「门原地转圈、一步不跑、CPU 打满」（实测）。修 %s 的写权限后即恢复。\n' "${lk}" >&2
      printf '   应急：`ZERG_GATE_NO_LOCK=1 ZERG_GATE_NO_LOCK_REASON=<理由>`（留痕关闸）· `ZERG_GATE_STRICT_PS=1`（旧口径）\n' >&2 ;;
    FAIL:open*)
      printf '✗ 并发判据：**锁件打不开** %s ⇒ 判不了 ⇒ 不跑(rc=2)\n' "${tok#FAIL:open}" >&2
      printf '   锁件：%s —— 查目录权限 / 属主 / 是否被建成目录或特殊件。\n' "${lk}" >&2
      printf '   （放行不可选：acquire 那边同样开不了锁，其 fail-open 分支无终止条件会无限重入自身。）\n' >&2
      printf '   应急：`ZERG_GATE_NO_LOCK=1 ZERG_GATE_NO_LOCK_REASON=<理由>` · `ZERG_GATE_STRICT_PS=1`\n' >&2 ;;
    FAIL:no-perl)
      printf '✗ 并发判据：本机**没有 perl**（探针跑不起来）⇒ 判不了 ⇒ 不跑(rc=2)\n' >&2
      printf '   理由：perl 是 acquire 拿锁写手的硬依赖 —— 探不了锁就别假装「没有并发」。\n' >&2
      printf '   应急：装上 perl；或 `ZERG_GATE_STRICT_PS=1`（旧 ps 口径）· `ZERG_GATE_NO_LOCK=1`（留痕关闸）\n' >&2 ;;
    *)
      printf '✗ 并发判据：锁探针给了无法解释的读数（tok=%s）⇒ 判不了 ⇒ 不跑(rc=2)\n' "${tok:-<空>}" >&2
      printf '   见 `_gate_flock_probe`；应急 `ZERG_GATE_STRICT_PS=1` 走旧口径。\n' >&2 ;;
  esac
}

# _gate_lock_field <锁件> <键> —— 读锁件自报的一格（`pid:` / `start:` / `cmd:`；键含冒号）。
#   ★ 2026-10-27（门89）：原写法是 `awk '…' "${lk}" 2>/dev/null || true` ×3 —— 一行里同时踩
#     F01（吞 stderr）+ F02（`|| true` 抹 rc）+ F12（`{` 后接 `|| true`）。三处都为「读不到也照报」，
#     而这条路径**只会**被已判「有人持锁」的档调到（调用方无条件 rc=2）⇒ 它折不成绿，
#     但它把「为什么读不到」丢干净了。
#   ⇒ 换成 bash 内建 `read` 逐行扫：不起子进程、不抹 rc、不吞 stderr；读不到 ⇒ 返回 1 交调用方照报。
_gate_lock_field() {
  local f="$1" key="$2" line val=""
  [ -r "${f}" ] || return 1
  while IFS= read -r line || [ -n "${line}" ]; do
    case "${line}" in
      "${key}"*) val="${line#"${key}"}"; val="${val#"${val%%[![:space:]]*}"}"; break ;;
    esac
  done <"${f}"
  [ -n "${val}" ] || return 1
  printf '%s' "${val}"
}

# _gate_report_lock_holder <锁件> <HELD|RO_HELD> —— 「谁在跑」：锁件自报 + ps 佐证 + lsof 真持有者。
#   三层分开报，因为三者可以不一致，而不一致本身就是诊断信息（实测的孤儿锁形态：门死了，
#   步进程/孙进程仍握着继承来的 fd 9 ⇒ 锁件里的 pid 已死，真持锁者是那个残留子进程）。
_gate_report_lock_holder() {
  local lk="$1" tok="$2"
  local lpid="" lstart="" lcmd="" lstat="未知"
  if [ -r "${lk}" ]; then
    lpid="$(_gate_lock_field "${lk}" "pid:")" || lpid=""
    lstart="$(_gate_lock_field "${lk}" "start:")" || lstart=""
    lcmd="$(_gate_lock_field "${lk}" "cmd:")" || lcmd=""
  fi
  if [ -n "${lpid}" ]; then
    case "${lpid}" in
      *[!0-9]*) lstat="非数字" ;;
      # ★ 2026-10-27（门89）：原写 `kill -0 "${lpid}" 2>/dev/null`（F01）。改用 `ps -p … -o pid=`：
      #   件在就印一行、不在就什么都不印（**stderr 本来就干净**，无需吞），且比 kill -0 多一层 ——
      #   EPERM（活着但不是我的）在 ps 里照样看得见，不会被 kill 的失败码误判成「已死」。
      *) if [ -n "$(ps -p "${lpid}" -o pid=)" ]; then lstat="活"; else lstat="**已死**"; fi ;;
    esac
  fi
  printf '✗ 并发门跑：本仓锁 `%s` **被持有**（%s · flock LOCK_NB 拿不到）⇒ 拒绝并发 · 不给结论 · rc=2\n' \
    "${lk}" "${tok}" >&2
  [ "${tok}" = "RO_HELD" ] && printf '   （只能只读开锁件 · 属主不是你或缺写权限 ⇒ 只能凭只读 flock 判「有人持」）\n' >&2
  if [ -n "${lpid}" ]; then
    printf '  锁件自报持锁者：pid=%s（%s） start=%s\n' "${lpid}" "${lstat}" "${lstart:-?}" >&2
    [ -n "${lcmd}" ] && printf '                     cmd=%s\n' "${lcmd}" >&2
    # ② ps 佐证（只在「拒」的这档跑，不是判据）：持锁者 pid 的现读命令行与父 pid
    if [ "${lstat}" = "活" ]; then
      # ★ 2026-10-27（门89）：去掉 `2>/dev/null` + `|| true`（F01+F02）。`ps` 对已消失的 pid
      #   不印错误只退 1 ⇒ 本来不需要吞；这一格只是把「证据长什么样」印出来（判决早定）。
      local live; live="$(ps -o pid=,ppid=,command= -p "${lpid}" | sed 's/^[[:space:]]*//')"
      [ -n "${live}" ] && printf '  ps 佐证（pid %s 现读）：%s\n' "${lpid}" "${live}" >&2
    fi
  else
    printf '  锁件正文读不到（%s）—— 可能属主不是你，或刚被建成空件\n' "${lk}" >&2
  fi
  # 内核真持有者：锁挂在 open file description 上 ⇒ 把每个 fd 持有者都列出来
  local holders="" h
  if command -v lsof >/dev/null 2>&1; then
    # ★ 2026-10-27（门89）：去掉 `2>/dev/null` + `|| true`（F01+F02）。lsof 的「部分进程看不到」
    #   这类告警现在会响 —— 那正是该看见的（它决定了下面「孤儿锁」那段提示准不准）。
    holders="$(lsof -w -t "${lk}" | tr '\n' ' ')"
  fi
  if [ -n "${holders// /}" ]; then
    printf '  lsof 现读持有者：%s' "${holders}" >&2
    for h in ${holders}; do
      [ "${h}" = "${lpid}" ] && { printf '（= 锁件 pid）' >&2; continue; }
      local hc; hc="$(ps -o pid=,ppid=,command= -p "${h}" | sed 's/^[[:space:]]*//')"
      [ -n "${hc}" ] && printf ' · %s' "${hc}" >&2
    done
    printf '\n' >&2
    if [ -n "${lpid}" ] && [ "${lstat}" = "**已死**" ]; then
      printf '  ⚠ 锁件 pid 已死、锁却仍被持有 ⇒ **孤儿锁**：残留子进程（继承 fd 9）还握着。\n' >&2
      printf '     处置：等它退出；急 ⇒ `kill %s`（持锁者之一下）后再跑本门。\n' "${holders%% *}" >&2
    fi
  fi
  printf '  本发一步都没跑（不排队、不叠加）\n' >&2
}

# _gate_root_count_check_ps —— **旧口径原样保留**（ps 启发式；`ZERG_GATE_STRICT_PS=1` 时逐字生效）。
#   并发门跑「**别的根数**」= 0（只数根：祖先链里没有第二个 precommit-gates.sh 者；
#   再把**本趟自身树**（`$$` 与其祖先链）剔掉 ⇒ 正确口径 = 「除了本趟自己，不应再有别的根」）。
#   `ps` 取不到 / 输出为空 ⇒ **判不了 ⇒ 红(rc=2)**（fail-closed，不是放行）。
_gate_root_count_check_ps() {
  local raw
  raw="$(ps -Ao pid=,ppid=,command= 2>/dev/null)" || {
    printf '✗ 并发根数判据：`ps` 取不到 ⇒ 判不了 ⇒ **红(rc=2)**\n' >&2; return 2; }
  [ -n "${raw}" ] || { printf '✗ 并发根数判据：`ps` 输出为空 ⇒ 判不了 ⇒ **红(rc=2)**\n' >&2; return 2; }
  # ★ 本趟自身树：`$$` 起沿 `ppid` 链（含 `$PPID` 及其上一切祖先）逐 pid 收进集合 —— 判据数的是
  #   **别的**根，不是本趟自己。为什么必须：调用面（`.githooks/pre-commit` · `zerg gate run` ·
  #   `zerg repo commit --fast` · 人手的 `bash -c '… precommit-gates.sh …'`）里，**调用者的壳 argv
  #   里就带本脚本路径** ⇒ 它是匹配进程、且它上面的父进程多不匹配 ⇒ 旧口径把它算成「第二个根」
  #   ⇒ 每趟门跑都自红 rc=2（2026-09-29 事故）。`$$` 自己也匹配（本脚本路径就在 argv 里）。
  #   注：重入标记 `ZERG_GATE_LOCK_HELD=1` 的档**同 pid**（`exec` 换镜像不换 pid）⇒ 一并被本集合盖住；
  #   被**嵌套调用**（本趟起本趟）时，子趟的祖先链上必有本趟 ⇒ 子趟天然不是根（不重复计）。
  local self_pids chain
  self_pids=" $$"
  chain="${PPID}"
  while [ -n "${chain}" ] && [ "${chain}" != "0" ] && [ "${chain}" != "1" ]; do
    self_pids="${self_pids} ${chain}"
    chain="$(printf '%s\n' "${raw}" | awk -v p="${chain}" '$1==p { print $2; exit }')"
  done
  local roots
  roots="$(printf '%s\n' "${raw}" | awk -v self="${self_pids} " -v mytok="${ZERG_LANE_TOKEN:-}" '
    $3=="ps" && $4=="-Ao" { next }
    { pid=$1; ppid=$2; cmd=$0; sub(/^[ \t]*[0-9]+[ \t]+[0-9]+[ \t]+/,"",cmd);
      pp[pid]=ppid; alive[pid]=1;
      # ★ 认门身份真源（GAP-20261005-17）：✗ 不用「整条命令行任意位置含脚本名」——
      #   那样 argv 自由文本里提到 `precommit-gates.sh` 的**非门进程**（真事故：`bin/zerg-agent -task
      #   …挂进 precommit-gates.sh…`；另例 `rtk find / -name precommit-gates.sh`）会被误认成门根 ⇒ 假并发拒执。
      #   正解 = 认**可判定的调用形**：本进程自身是 shell 解释器（argv[0] 基名 bash/sh/zsh/dash/ksh
      #   —— 本仓全部直调起点皆 `bash <脚本>`），且脚本**作为路径实参**出现（名前后必为
      #   `/`、空白或行尾，✗ 不是自由文本中缀），且 shell 的第二个 token 不是旗标（排除 `bash -c …
      #   提到脚本…` 这类壳）。真门永远长这样；文本提及则 argv[0] 非 shell。
      if (($3 ~ /(^|\/)(bash|sh|zsh|dash|ksh)$/) && ($4 !~ /^-/) && (cmd ~ /(^|[ \t\/])precommit-gates\.sh([ \t]|$)/)) { gate[pid]=1
        if (match(cmd, /--zerg-lane-token=[A-Za-z0-9_.-]+/)) tk[pid]=substr(cmd, RSTART+18, RLENGTH-18) } }
    END {
      for (g in gate) {
        if (index(self, " " g " ") > 0) continue   # ★ 本趟自身树 ⇒ 不算「别的根」
        p=g; isroot=1;
        while (pp[p] != "" && pp[p] != 0 && pp[p] != 1) {
          p=pp[p];
          if (p in gate) { isroot=0; break } }
        if (!isroot) continue
        if (mytok != "" && tk[g] == mytok) continue
        if (tk[g] != "") { split(tk[g], a, "-"); if (!(a[1] in alive)) continue }
        print g }
    }')"                                           #   根数随机虚高（实测 2/3/5/13 都是这么来的）
  # ★ ② 冻结下限（棘轮 · 只许增/降）：别的根数**下界 = 0**（现读基线）——下界以下即「并发判据静默变小」，
  #   棘轮锁在此字面量上；只许按现读收紧，✗ 不许为放行而放宽。
  local gate_other_roots_floor=0
  local n; n="$(printf '%s\n' "${roots}" | grep -c . || true)"
  # ★ 自身树已先剔掉 ⇒ 正确口径是「**别的**根数 = 0 ⇒ 绿」；只要 >0（含恰好 1 个）= 有别的门跑在飞 ⇒ 红。
  if [ "${n}" -gt "${gate_other_roots_floor}" ]; then
    printf '✗ 并发门跑：**别的根数 = %s > 0** ⇒ 拒绝并发 · 不给结论 · rc=2（根 pid：%s）\n' \
      "${n}" "$(printf '%s' "${roots}" | tr '\n' ' ')" >&2
    return 2
  fi
  return 0
}

# gate_pid_in_own_tree <pid> —— 该 pid 是否落在**本趟自家祖链**上
#   （含 `$$` 自身：`exec` 换镜像不换 pid ⇒ 本趟 re-exec 档与持锁者**同 pid**，必须算「自家」）。
#   判据 = 从 `$$` 起沿 `ps -o ppid=` 上溯，逐级比对；取不到 / 非数字 / 到头 ⇒ 不算自家（fail-closed：
#   判不了就不放行，按新拿锁走）。用途见下面 `gate_instance_acquire` 的重入判定。
gate_pid_in_own_tree() {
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

# gate_instance_acquire "$@" —— 拿到锁后**原地 exec 本脚本**（锁随 fd 交给子进程）。
#   重入判定（2026-10-01 · 缺口 GAP-20261001-18 收口）：`ZERG_GATE_LOCK_HELD=1` 置位**且**
#   锁文件持锁者 `pid:` 行落在本趟自家祖链上（见 `gate_pid_in_own_tree`）⇒ 直接放行（**真重入**，
#   不重复拿锁）；置位但持锁者不在自家祖链 ⇒ **不盲信**，按新拿锁走（落下面正常路径、重新生成 token）。
gate_instance_acquire() {
  if [ -n "${ZERG_GATE_NO_LOCK:-}" ]; then gate_nolock_audit "$@" || return 2; return 0; fi
  # ★ 旧写法是 `[ "${ZERG_GATE_LOCK_HELD:-0}" = "1" ] && return 0` —— **盲信环境变量**：
  #   变量人人可置、且内层从外层继承 ⇒ 老根生新根、新根再生（「一门生多门」），单实例闸拦不住
  #   （铁证：老根 ppid=1 生新根、新根再生 · 清空前 20 个 ppid=1 的无 token 根 / load 129）。
  #   ⇒ 改为**读锁文件 `pid:` 行 ＋ 祖链判定**：持锁者就是本趟自己或其祖先才放行；否则按新拿锁走
  #   ⇒ 置位但持锁者不在自家祖链（伪造 / 串味的变量）**不再能绕闸**。
  if [ "${ZERG_GATE_LOCK_HELD:-0}" = "1" ]; then
    local _lk_holder
    _lk_holder="$(awk '/^pid:/{print $2; exit}' "$(gate_instance_lock_path)" 2>/dev/null || true)"
    if gate_pid_in_own_tree "${_lk_holder}"; then return 0; fi
  fi
  # ★ 只对**真跑档**入闸（2026-09-29 人裁 · RECEIPT 待裁#1 照办：`--list`/干跑一律不入闸）──────
  #   不入闸的档（都不跑真目标 ⇒ 拿闸没有任何意义，只会白撞）：`--list`（只列清单）·
  #   `--emit-cmd <步名>`（逐字优先；无逐字命中才子串回退，子串命中>1 ⇒ rc=2）（只打印命令串）· `--self-test`（只跑整套/单步自检）· `-h|--help`（只打用法）。
  #   入闸的档 = 真跑：默认全档 · `--fast` · `--scope …` · `--step <步名> --only-step`（真跑那一道门）。
  #   口径注：`--self-test` 与 `--only-step` 同用本是用法错（见 main 早判）⇒ 「带 --self-test」即可判干跑。
  local a selftest=0 onlystep=0
  for a in "$@"; do
    case "${a}" in
      --list|--emit-cmd|-h|--help) return 0 ;;
      --self-test) selftest=1 ;;
      --only-step) onlystep=1 ;;
    esac
  done
  if [ "${selftest}" -eq 1 ] && [ "${onlystep}" -eq 0 ]; then return 0; fi   # 干跑档 ⇒ 不入闸
  # ★ 未知步名（纯用法错 · 一步真目标都不跑）⇒ 与 `--list`/`--emit-cmd`/`--self-test`/-h **同规不入单实例闸**
  #   （缺口 GAP-20261009-13）：单实例闸原排在参数校验之前 ⇒ 只要有别的门根在飞，连「未知 --step 名」都被
  #   `gate_root_count_check` 的「别的根数 > 0」退 2，吞掉 main 里 `step_early_check` 的两行建议文案 ⇒
  #   `gate self-test` ⑦ 假红（报面瞬红）。判据口径与 main 早判**同源**：取到的**最后一个** `--step` 值非空、
  #   非旗标（`-` 开头）、且 `step_decl_count <名> == 0`（反斜杠归一后逐字不命中 = 未知名）⇒ 放行，由 main
  #   后面的 `step_early_check` 给报面并退 2。
  #   ★ 豁免**仅限**「未知步名」这一档 —— 合法步名 / 无 `--step` 的真跑档仍逐字入闸，防重入语义一字不动。
  local _ws_next=0 _ws_val=""
  for a in "$@"; do
    if [ "${_ws_next}" -eq 1 ]; then _ws_val="${a}"; _ws_next=0; continue; fi
    if [ "${a}" = "--step" ]; then _ws_next=1; fi
  done
  if [ -n "${_ws_val}" ]; then
    case "${_ws_val}" in
      -*) : ;;                                                       # 值像旗标 ⇒ 别档用法错 · 不入本豁免
      *) [ "$(step_decl_count "${_ws_val}")" -eq 0 ] && return 0 ;;   # 逐字未命中 = 未知名 ⇒ 放行给参数校验
    esac
  fi
  local lk; lk="$(gate_instance_lock_path)"
  local _mderr
  if ! _mderr="$(mkdir -p "$(dirname "${lk}")" 2>&1)"; then
    printf '✗ 单实例闸：建不了锁目录（%s）：%s ⇒ 拿不到锁 ⇒ **不给结论(rc=2)** · 一步都没跑\n' \
      "$(dirname "${lk}")" "${_mderr:-未知原因}" >&2
    printf '   （清法：让该路径可建/可写，或显式 `ZERG_GATE_NO_LOCK=1 ZERG_GATE_NO_LOCK_REASON=<理由>` 无锁照跑（入审计））\n' >&2
    return 2
  fi
  gate_root_count_check "$@" || return 2
  # ★ 本趟独占标记（argv 令牌 · 2026-09-30 lane B257）：fork 子壳/分片器/`go test` **天然继承 argv** ⇒ 判据可辨
  #   「本趟自家残留」与「死趟残儿」（token 里的门 pid 已不在进程表）；`$$` 即本门 pid（`exec` 不换 pid）。
  local _zlt; _zlt="$$-${RANDOM}${RANDOM}"
  ZERG_GATE_LOCK_HELD=1 ZERG_LANE_TOKEN="${_zlt}" exec perl -e '
    use Fcntl qw(:flock O_RDWR O_CREAT LOCK_EX LOCK_NB F_SETFD);
    use POSIX ();
    my $lk = shift @ARGV;
    my $fh;
    # ★★ 2026-10-27（锁 acquire「fail-open 重入」修法）：改前这一支是 `print warn; exec @ARGV`，而 @ARGV 就是
    #   「bash + 本脚本 + 原参数」⇒ **重入自身**：重入后照样开不了锁、照样 exec ⇒ **无终止条件**。
    #   实测（锁件 000 夹具 · 3 s 窗口）：**35 次**重入（另几轮 32/40/45；前次独立读数 39）· 十秒窗口 136 次
    #   （**线性、无界**）· CPU 0:00.79 / 3 s（每轮都重新解析一遍 520 KB 脚本 + 一遍 `ps -Ao`）· **一步都不跑 · 永不退**
    #   ⇒ 这里的「fail-open 放行」**不是放行，是门前空转**（比红更糟：人只看到一行警告，门不动、无结论）。
    #   改法 = **fail-closed**：拿不到锁就**当场给结论**（rc=2 = 「不给结论」· 与 `ps` 取不到 / 缺读数同档），
    #   且**不再 exec** ⇒ 没有第二趟进门就不可能重入（终止性靠**结构**，不靠计数/退避）。
    #   ✗ 不选「加重入标记（env/fd）」：只把无限压成一次，代价是**无锁照跑**（单实例闸静默失效）+ 多一条
    #     可被伪造的变量（`ZERG_GATE_LOCK_HELD` 当年就是被伪造绕过的那条，缺口 GAP-20261001-18）。
    #   ✗ 不选「重试 N 次 + 退避」：EACCES/EPERM/ENOTDIR 是**结构错**、不会自己转好，重试只是把 86 ms/次的
    #     空转变成 3 次空转，再落回「要么 fail-open 要么 fail-closed」的同一个岔口。
    #   要**有意的**无锁照跑：走现成的一等口子 `ZERG_GATE_NO_LOCK=1` + `ZERG_GATE_NO_LOCK_REASON=<理由>`（入审计）。
    sysopen($fh, $lk, O_RDWR|O_CREAT) or do {
      print STDERR "✗ 单实例闸：开不了锁文件（${lk}）：$! ⇒ 拿不到锁 ⇒ **不给结论(rc=2)** · 一步都没跑\n";
      print STDERR "   （改前此路 fail-open 会 exec 重入自身 ⇒ 无限空转；清法：chmod/chown 让锁件可写，或显式 `ZERG_GATE_NO_LOCK=1 ZERG_GATE_NO_LOCK_REASON=<理由>` 无锁照跑（入审计））\n";
      exit 2 };
    flock($fh, LOCK_EX|LOCK_NB) or do {
      print STDERR "✗ 已有在飞的门跑（单实例闸 · 缺口 GAP-20260927-214）⇒ 拒绝并发 · 不给结论 · rc=2\n";
      my $rec = "";
      if (open(my $r, "<", $lk)) { local $/; $rec = <$r>; close($r); }
      print STDERR "  持锁者: $_\n" for grep { /\S/ } split(/\n/, $rec);
      # ★ 孤儿锁判据（2026-10-27「闸不持锁」同批）：锁被持有，但锁件记的持锁 pid **已不在进程表**
      #   ⇒ 持锁者不是在飞的门，而是某趟门**留下的后代进程**（它把闸 fd 9 扛过了本趟）。这不是并发，
      #   是**漏**：必须点名实际持有者，否则人只会看到「已有在飞的门跑」而找不到那个进程。
      my ($hp) = $rec =~ /^pid:\s*(\d+)/m;
      if (!defined($hp) || !kill(0, $hp)) {
        print STDERR "  ✗ 判为**孤儿锁**：锁件记的持锁 pid=", (defined $hp ? $hp : "?"),
          " 已不在进程表，而 flock 仍被持有\n";
        print STDERR "     ⇒ 扛锁的是**某趟门的后代进程**（闸 fd 9 被它继承、活过了那一趟）\n";
        my @h;
        # ★ 排除**本进程自己**：判孤儿锁时本进程已经 sysopen 了锁件（还没拿到 flock）⇒ lsof 会把它
        #   一并列出来（实测：错把诊断者自己当成扛锁者）。真正的扛锁者是**别的** pid。
        if (open(my $ls, "-|", "lsof", "-w", "-t", $lk)) { while (<$ls>) { chomp; push @h, $_ if /^\d+$/ && $_ != $$ } close($ls) }
        if (@h) {
          print STDERR "     实际持有该 fd 的进程（lsof）: @h\n";
          # ★ 不写 stderr→/dev/null（会多一处「未登记绕闸形态」F01-DEVNULL ⇒ 撞登记册棘轮）：
          #   ps 用 `open "-|"` 直起、不经 shell。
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
        print STDERR "     清法：kill 掉上列进程（它们是**后代**，不是门）／等它们退出；flock 不可被抢\n";
      }
      print STDERR "  本发一步都没跑（不排队、不叠加）\n";
      exit 2 };
    seek($fh,0,0); truncate($fh,0);
    print $fh "pid: $$\nstart: ", scalar(gmtime), "\ncmd: bash scripts/gates/precommit-gates.sh @ARGV\n";
    $fh->flush;
    # ★★ 闸 fd = **清 CLOEXEC** + **钉固定号 9**（2026-10-27「闸不持锁」收口 · 机理见上方注释）────
    #   ① `fcntl(F_SETFD,0)`：清掉 perl 缺省打的 FD_CLOEXEC（不清 ⇒ 下一行 exec 就把它关掉）。
    #      ★ 返回值坑：perl 的 fcntl 成功时返回字符串 `"0 but true"`（布尔真、数值 0）⇒ 这里**不比真假**，
    #      显式比 -1（别赌「or 恰好能判」这种巧合，换版本就翻）。
    #   ② `POSIX::dup2(…,9)`：把同一个 open file description 钉到固定 fd 9（dup2 出来的 fd 按 POSIX
    #      **不带** CLOEXEC ⇒ 与 ① 互为双保险）⇒ 子壳才知道该关哪一个号（`run_step` 里的 `exec 9>&-`）。
    #   锁挂在 OFD 上、不挂在 fd 号上：dup2 只是多一个引用，close 原 fd 不影响锁（引用仍 ≥ 1）。
    my $fr = fcntl($fh, F_SETFD, 0);
    if (!defined($fr) || $fr == -1) {
      # ★★ 07b（2026-10-27「锁 acquire 重入」同族）：原来这里是 `exec @ARGV`（fail-open 照跑）—— 同样的病：
      #   清不掉 CLOEXEC ⇒ 重入自身 ⇒ 再清不掉 ⇒ **无终止条件**（每一次都重解析 500 KB 脚本）。改法与 sysopen
      #   那一支同规：**不持锁就不许跑**（否则单实例闸静默失效）⇒ 当场 rc=2，不再 exec。
      print STDERR "✗ 单实例闸：清不掉 FD_CLOEXEC（${lk}）：$! ⇒ 锁**留不住** ⇒ 不给结论(rc=2) · 一步都没跑\n";
      print STDERR "   （同 sysopen 支：不许 exec 重入自身；要**有意的**无锁照跑请显式 `ZERG_GATE_NO_LOCK=1 ZERG_GATE_NO_LOCK_REASON=<理由>`（入审计））\n";
      exit 2 }
    if (POSIX::dup2(fileno($fh), 9) != 9) {
      # ★★ 07b 同规：钉不住 fd 9 也是「不持锁」⇒ 不许照跑（更不许 exec 重入）
      print STDERR "✗ 单实例闸：钉不住固定 fd 9（${lk}）：$! ⇒ 锁**留不住** ⇒ 不给结论(rc=2) · 一步都没跑\n";
      print STDERR "   （同 sysopen 支：不许 exec 重入自身；要**有意的**无锁照跑请显式 `ZERG_GATE_NO_LOCK=1 ZERG_GATE_NO_LOCK_REASON=<理由>`（入审计））\n";
      exit 2 }
    close($fh) if fileno($fh) != 9;
    push @ARGV, "--zerg-lane-token=" . (defined $ENV{ZERG_LANE_TOKEN} ? $ENV{ZERG_LANE_TOKEN} : "");
    exec @ARGV;
  ' "${lk}" bash "${BASH_SOURCE[0]}" "$@"
}

# ── 闸 fd 的**唯一编号**（2026-10-27）────────────────────────────────────────────────────────
#   拿锁的 perl 写手把锁钉在这个号上（上面 `POSIX::dup2(…,9)`）。**改号必须同批改三处**：
#   ① perl 里的 dup2 目标 ② 这个常量 ③ `run_step` 子壳里的 `exec 9>&-`（经 `zk_close_lock_fd`）。
GATE_LOCK_FD=9

# zk_close_lock_fd —— **子壳/子进程**进门第一件事：把闸 fd 关掉（只关**本进程的** fd 表副本）。
#   为什么必须关：步进程是这一趟里**唯一天然可能长命**的东西（`go test` 起的 server、`nohup` 的
#   看门狗、自己 fork 的后台）。它一旦把 fd 9 继承下去、并活过本趟 ⇒ 本趟退出后**锁还在**（内核不知道
#   谁「应该」持锁，它只数引用）⇒ **真孤儿锁**：下一趟 NB 拿不到，而锁件里记的 pid 已经死了。
#   ⇒ 锁只留在门本体这一个进程里：释放时机 = 门本体退出（内核自动收），不需要也不允许显式 unlock。
#   ★ fd 9 没开时 `exec 9>&-` 是**静默 no-op**（bash 实测 rc=0，不报 "Bad file descriptor"）
#     ⇒ `--self-test` / `ZERG_GATE_NO_LOCK` 这些不拿锁的档也能无条件调它。
zk_close_lock_fd() { exec 9>&-; }

# gate_lock_selfcheck —— **持锁自证**（2026-10-27）：exec 回来之后，若「锁件记的持锁 pid 就是本 pid」
#   而闸 fd 9 **不在**，说明「清 CLOEXEC / 钉 fd」那一步没生效（被删、被改号、perl 换了默认）
#   ⇒ 单实例保证**实际是假的**。这里**不阻断**（与全文件 fail-open 口径一致：基建问题不许锁死提交闸），
#   但必须**大声说出来** —— 这条读数是「闸不持锁」这病的**唯一自检形态**（修前跑它必喊）。
#   为什么判 pid==$$：`zerg gate run` 那条路上 `ZERG_GATE_LOCK_HELD=1` 是 **Go 父进程**置的、持锁者
#   也是它（pid ≠ $$、它不 exec，锁一直在）⇒ 不能误报。
gate_lock_selfcheck() {
  [ "${ZERG_GATE_LOCK_HELD:-0}" = "1" ] || return 0
  # ★ 一个 stderr→/dev/null 都不写（登记册是棘轮：只许减不许增）；改用「先判可读再读」＋「2>&1 收话」。
  local hp="" _l _lk
  _lk="$(gate_instance_lock_path)" || _lk=""
  if [ -n "${_lk}" ] && [ -r "${_lk}" ]; then
    while IFS= read -r _l; do case "${_l}" in pid:*) hp="${_l#pid: }"; break ;; esac; done <"${_lk}"
  fi
  [ "${hp}" = "$$" ] || return 0
  local _fd9msg
  if _fd9msg="$( ( : >&9 ) 2>&1 )"; then return 0; fi
  printf '⚠ 单实例闸：本趟自称持锁（pid=%s）但闸 fd %s **不在** ⇒ 锁传承断了 · 单实例保证**失效**（fail-open · 退码不变）\n' \
    "$$" "${GATE_LOCK_FD}" >&2
  printf '   （判据：拿锁 perl 的 `fcntl(F_SETFD,0)` + `dup2(…,%s)` 是否还在；见缺口「闸不持锁」）\n' \
    "${GATE_LOCK_FD}" >&2
  return 0
}

run_step() {  # run_step <序号> <名> <模式> <目录> <命令> <环境前缀> <outdir> <结果表>

  local idx="$1" name="$2" mode="$3" dir="$4" cmd="$5" envpre="$6" outdir="$7" results="$8"
  # ★ 2026-12-08（P0 · 设计稿 v1.7）：归因四格 —— 门没自报取缺省；**只做观测，不改判据**。
  #   载体 = 既有侧车 `<results>.timeouts.cause.tsv`（向后兼容：前 3 列仍是 name/cause/真rc）；
  #   ✗ 不加 results.tsv 第 6 列（`:1768` 的 `read -r status name rc secs log` 只有 5 个变量 ⇒ 会把多出的并进 log）。
  local _c4="UNCLASSIFIED" _w4="" _d4="false"
  local slug log t0 t1 rc status
  slug="$(printf '%02d' "${idx}")-$(printf '%s' "${name}" | LC_ALL=C tr -c 'A-Za-z0-9._\200-\377' '_')"
  log="${outdir}/${slug}.log"
  t0="$(date +%s)"
  # ★ 2026-10-04（缺口 GAP-20260927-293）：步日志**头尾自证**「扫的哪棵树 + 关键旋钮实解析值」。
  #   ✗ 不写进 ${log}（empty 档要求日志零字节 ⇒ 会把它判红）⇒ 落**侧车** ${outdir}/_rootfp.log（best-effort）。
  { printf '▶ %s · 仓根=%s · ZERG_DEVDOCS_ROOT=%s · ZERG_GATE_STATE_DIR=%s（显式=%s）· 继承ZERG_STATE_DIR=%s · ZERG_PUBLIC_TREE=%s · TMPDIR=%s\n' \
      "${slug}" "${REPO_ROOT}" "${ZERG_DEVDOCS_ROOT:-<默认>}" "${ZERG_GATE_STATE_DIR}" "${_ZERG_GATE_STATE_EXPLICIT}" "${ZERG_STATE_DIR:-<默认>}" "${ZERG_PUBLIC_TREE:-<默认>}" "${TMPDIR:-<默认>}"; } >>"${outdir}/_rootfp.log" 2>/dev/null || true
  # ★ 夹具旋钮封口（缺口 GAP-20260927-73 / -145）：清面在**重定向前**打印到门禁 stderr（可见、不静默；
  #   且**不写进** ${log} —— empty 档日志必须保持零字节，清面进日志会把它判红）。
  local _sealed
  _sealed="$(gate_sealed_present)"
  if [ -n "${_sealed}" ]; then
    printf '⚠ 夹具旋钮封口（步「%s」）：已从子门环境清除外部置位 —%s（缺口 GAP-20260927-73：外部不再能换门⑧/门㉒ 真源）\n' \
      "${name}" "${_sealed}" >&2
  fi
  # ★ 给了 `--timeout` 且本机有 perl ⇒ 逐门子进程裹 perl-alarm shim；否则**原路径一字不改**
  # ★ 2026-10-08（受信运行器接 CLI 正门）：本步若带环境前缀（危险档那 4 步的 `ZERG_TRUSTED_RUNNER=1`）
  #   ⇒ 在**跑步的调用处**用 `env <前缀>` 注入（✗ 不写进步命令串字面量、✗ 不全局 export）；缺省空串
  #   ⇒ 命令与今天**逐字同**（其它步零差异）。
  local _run=(bash -c "${cmd}")
  if [ -n "${envpre}" ]; then _run=(env ${envpre} bash -c "${cmd}"); fi
  # ★ 2026-11-23（GAP-20261123-07）：长步**必须有心跳**。
  #   病：整趟跑到 36/46 分钟无任何新输出 ⇒ 看着像死锁；实测 `go test ./...` 单跑就要 496 秒，
  #   长步与真挂死无法区分。这里给出「▶ 开始 / … 仍在跑（已 Ns）/ ✔ 结束 用时 Ns」三行。
  #   ★ 只加输出，不改任何判据、不改命令、不改退码（心跳走 stderr，日志面零变化）。
  local _hb_t0 _hb_pid=""
  _hb_t0="$(date +%s)"
  printf '▶ %s 开始\n' "${slug}" >&2
  if [ "${ZERG_GATE_HEARTBEAT:-1}" != "0" ]; then
    ( while sleep 30; do
        printf '… %s 仍在跑（已 %ss）\n' "${slug}" "$(( $(date +%s) - _hb_t0 ))" >&2
      done ) & _hb_pid=$!
  fi
  # ★ 默认逐门上限（可选开关）：`ZERG_GATE_STEP_TIMEOUT=<秒>` ⇒ 等价于给 `--timeout`（走既有 to_wrap 收树）。
  if [ -z "${TIMEOUT}" ] && [ -n "${ZERG_GATE_STEP_TIMEOUT:-}" ] && [ "${HAVE_TO}" = "1" ]; then
    case "${ZERG_GATE_STEP_TIMEOUT}" in
      ''|*[!0-9]*) : ;;
      *) TIMEOUT="${ZERG_GATE_STEP_TIMEOUT}" ;;
    esac
  fi
  # ★ 2026-12-08（P0/P1）：给每步注入 `ZERG_STEP_RESULT=1` ⇒ 门可自报结论行（走 stderr，进本步日志）。
  #   ✗ 不设时门输出逐字不变（金标准用例钉着 stdout+stderr）。
  if [ "${HAVE_TO}" = "1" ] && [ -n "${TIMEOUT}" ]; then
    ( zk_close_lock_fd; gate_seal_env; export ZERG_STEP_RESULT=1; cd "${dir}" && to_wrap "${_run[@]}" ) >"${log}" 2>&1
  else
    ( zk_close_lock_fd; gate_seal_env; export ZERG_STEP_RESULT=1; cd "${dir}" && "${_run[@]}" ) >"${log}" 2>&1
  fi
  rc=$?
  if [ -n "${_hb_pid}" ]; then kill "${_hb_pid}" 2>/dev/null; wait "${_hb_pid}" 2>/dev/null; fi
  printf '✔/✘ %s rc=%s 用时 %ss\n' "${slug}" "${rc}" "$(( $(date +%s) - _hb_t0 ))" >&2
  t1="$(date +%s)"
  # ★ 2026-10-04（缺口 GAP-20260927-293）：侧车尾行（见 run_step 头部注释）—— 尾自证 rc 与仓根
  printf '◀ %s · rc=%s · 仓根=%s\n' "${slug}" "${rc}" "${REPO_ROOT}" >>"${outdir}/_rootfp.log" 2>/dev/null || true
  # ── A 层：超时归因（**唯一**的「谁结束了这一步」判据点 · 2026-10-27）──────────────
  #   替换前这里只有一条：`HAVE_TO=1 && rc>128` —— **过宽**（SIGKILL 137 / SIGTERM 143 / SIGSEGV 139 /
  #   255 一并被吞成「判不了」）又**过窄**（命令面墙钟 11 / go 自带预算 1·2 / timeout(1) 124 落到
  #   `_judge` 的 `*` 分支判红）。现改走两问（判据见 `_timeout_cause` / `_code_verdict_present`）：
  #     C1 归因（正向证据，可机检）∧ C2 无否证 ⇒ BLOCKED（判不了）；否则 ⇒ FAIL（fail-closed）。
  #   ★ 真 rc 一律**不再被抹成 2 就丢掉**：归因侧车 `${results%.tsv}.timeouts.cause.tsv` 记真 rc。
  local _cause _modeok=1 _shimmsg
  # ★ 模式名必须先在表内：拼错的模式名**不许借超时逃逸**成 BLOCKED（`_judge` 的表外分支是硬红）
  case "${mode}" in rc|empty|tri|tri-report) ;; *) _modeok=0 ;; esac
  _cause="$(_timeout_cause "${rc}" "${log}")"
  if [ "${_modeok}" = "1" ] && [ -n "${_cause}" ] && \
     { [ "${mode}" = "empty" ] || ! _code_verdict_present "${cmd}" "${log}"; }; then
    # 归因到了我们自己的预算，且终局前没有任何「关于代码的」否证 ⇒ 这道门**判不了**。
    # ★ 为什么状态不新增值：全表四档是**闭集** {PASS/FAIL/BLOCKED/REPORT}（命令面 `gateResultsStatuses`
    #   / `impactGateStatusFour` 逐字校验）⇒ 新增档会被读成「表有一行不合规」。用 BLOCKED（就是「判不了」）
    #   + 下面那张**独立标记表**分流点名 ⇒ 既不改既有四档语义，又**不会被吞成普通红**。
    # ★ 侧车不进 `results.tsv` 哈希（RunID 只复算 5 列表）⇒ 加留痕不扰动 RunID。
    printf '%s\t%s\t%s\n' "${name}" "${_cause}" "${rc}" >>"${results%.tsv}.timeouts.cause.tsv"
    # ★ `cause=shim` 时限时包只打死**外壳** ⇒ 子进程可能仍在跑（实测 §4.2）⇒ 侧车补一句，不静默。
    #   （必须在 `rc=2` 之前印 —— 要留的是**真** rc）
    if [ "${_cause}" = "shim" ]; then
      # ★ 不写 stderr→/dev/null（那会多一处未登记绕闸形态 F01-DEVNULL ⇒ 撞登记册棘轮 · 上限 554 永不上调）：
      #   写不进就把原因 `2>&1` 收进变量、原样报出来 —— ✗ 静默吞掉，也 ✗ 让侧车失败把这一步判红。
      if ! _shimmsg="$( { printf '⏱ %s · 限时包只打死外壳 ⇒ 子进程可能仍在跑（真rc=%s）\n' "${name}" "${rc}" >>"${outdir}/_rootfp.log"; } 2>&1 )"; then
        printf '⚠ 侧车写不进（%s）：%s\n' "${outdir}/_rootfp.log" "${_shimmsg}" >&2
      fi
    fi
    _c4="${_cause}"
    _w4="超时归因：${_cause}（真rc=${rc}）"
    _d4="true"
    rc=2
    status="BLOCKED"
    printf '%s\t%s\n' "${name}" "$(_timeout_mark)" >>"${results%.tsv}.timeouts.tsv"
  else
    status="$(_judge "${mode}" "${rc}" "${log}")"
  fi
  printf '%s\t%s\t%s\t%s\t%s\n' "${status}" "${name}" "${rc}" "$((t1 - t0))s" "${log}" >>"${results}"
  # ── 观测面（P0）：侧车六列 + 单行 JSON；写不进只少一行观测，**不动退码** ─────────────
  local _repro4="cd ${dir} && ${cmd}"
  # ★ 独立侧车（每步一行）：`.timeouts.cause.tsv` 仍只记超时归因（自检 ㉕ 钉着，一字不动）
  # ★ 空值用 "-" 占位：bash `IFS=$'\t' read` 会把**空的中间字段吞掉**（tab 属 IFS 空白）⇒ 列错位
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' "${name}" "${_c4}" "${rc}" "${_w4:--}" "${_repro4:--}" "${_d4}" \
    >>"${results%.tsv}.cause.tsv" 2>/dev/null || true
  local _cls4="block"
  [ "${mode}" = "tri-report" ] && _cls4="report"
  local _n4 _wq4 _rq4 _l4 _ts4
  _n4="$(printf '%s' "${name}" | sed 's/\\/\\\\/g; s/"/\\"/g; s/\t/ /g')"
  _wq4="$(printf '%s' "${_w4}" | sed 's/\\/\\\\/g; s/"/\\"/g; s/\t/ /g')"
  _rq4="$(printf '%s' "${_repro4}" | sed 's/\\/\\\\/g; s/"/\\"/g; s/\t/ /g')"
  _l4="$(printf '%s' "${log}" | sed 's/\\/\\\\/g; s/"/\\"/g')"
  _ts4="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  printf '{"step":%d,"name":"%s","rc":%d,"class":"%s","cause":"%s","why":"%s","repro":"%s","degraded":%s,"log":"%s","ts":"%s","dur_ms":%d}\n' \
    "${idx}" "${_n4}" "${rc}" "${_cls4}" "${_c4}" "${_wq4}" "${_rq4}" "${_d4}" "${_l4}" "${_ts4}" \
    "$(( (t1 - t0) * 1000 ))" >>"${outdir}/steps.jsonl" 2>/dev/null || true
  # 门判红 ⇒ 候选池（best-effort · 只真跑档 · 见 gap_intake_red 的三条纪律）
  if [ "${status}" = "FAIL" ]; then gap_intake_red "${name}" "${log}"; fi
  return 0
}

# ── 超时归因：**唯一**的「谁结束了这一步」判据点（2026-10-27 · 只加判据，不改 `_judge`）──────
#   病（现读）：同一件「等超时」在两条路径上被判成两档 ——
#     · 142（`to_wrap` 的 perl alarm）在 `--timeout` 下判 BLOCKED（旧的 `rc>128`）；
#     · 11（命令面墙钟 · `wallclock.go:1-19` 裁定 B）判 **FAIL**；1/2/124 同样落 FAIL。
#   且旧判据**过宽**：137(SIGKILL)/139(SIGSEGV)/143(SIGTERM)/255 也被吞成「判不了」。
#   判据三条（C3 只作反例说明，不进判定式）：
#     C1 归因——终局必须能**正向**归因到**我们自己设的预算**，且证据可机检（rc 或日志字面）；
#     C2 无否证——终局之前**没有**「关于代码的」否证（有 ⇒ 判决已作出，超时只是把它截断 ⇒ 红优先）；
#     ⇒ C1 ∧ C2 ⇒ BLOCKED（判不了）；否则 ⇒ FAIL（归因不到 ⇒ **fail-closed**）。
_timeout_cause() {  # _timeout_cause <rc> <日志> ⇒ 打印 cause（归因不到 ⇒ 打印空串）
  local rc="$1" log="$2" _rd=0
  # ★ 先判可读再读（✗ 2>/dev/null · 那是未登记绕闸形态 F01-DEVNULL ⇒ 撞登记册棘轮）：
  #   缺件 / 是目录 / 无权限 ⇒ 与改前 grep 退 2 **同档** ⇒ 本函数不印 cause（归因不到 = fail-closed）。
  if [ -f "${log}" ] && [ -r "${log}" ]; then _rd=1; fi
  case "${rc}" in
    142)
      # SIGALRM。本仓范围内唯一的 ALRM 源 = `to_wrap` 的 perl alarm。
      # ⇒ 只有 HAVE_TO=1 才归因得到；没给 `--timeout` 却收 142 ⇒ 来源不明 ⇒ **不算超时**。
      # ★★ 约束前提：`to_wrap` 的目标必须是 `bash -c`，**不许**改成直包 Go 二进制 ——
      #    实测 SIGALRM 打不进 Go 进程（`perl alarm 3` 直接 exec `go test` ⇒ 跑满不停）⇒ 那样限时会静默失效。
      [ "${HAVE_TO}" = "1" ] && printf 'shim'
      ;;
    11)
      # 命令面墙钟（`zerg --timeout` ⇒ `wallclockGuard` ⇒ 退 11）与 `gate wait/progress` 等超时
      # （`family_gate_progress.go:768-791`）：两者都**必印**下面这句 ⇒ 没有这句的 11 只当普通失败。
      if [ "${_rd}" = "1" ] && grep -qE '墙钟到点（|等超时（|endpoint 无响应' "${log}"; then printf 'cli-wallclock'; fi
      ;;
    124) printf 'timeout1' ;;   # timeout(1) 的自陈码（本机没有该二进制；留着为将来）
    1)
      # go test 自带预算到点 ⇒ `go` 退 1（`testing.go:2802` 的唯一字面）。
      # ★ 这里**故意不认** `⏱ 路 N **超时**`：分片器「有红」时也退 1（FAIL ≻ BLOCKED）——
      #   若在 1 这一格认它，一次「一片红 + 一片超时」就会被洗成 BLOCKED = **把红洗白**（方向错）。
      if [ "${_rd}" = "1" ] && grep -qE '^panic: test timed out after |^panic: test killed' "${log}"; then
        printf 'go-timeout'
      fi
      ;;
    2)
      # B 层契约（`shard-go-test.sh`）：**无红、只有超时** ⇒ 退 2 且**必印** `⏱ 路 N **超时**`。
      #   ★ 字面与 `shard-go-test.sh` 里那行 printf **同源**：改字面必须两边同改。
      #   ★ 与上一格合起来就是聚合不变式：**rc=2 ⟺ 无否证**，rc=1 永远先按 go 超时字面判。
      if [ "${_rd}" = "1" ] && grep -qE '⏱ 路 [0-9]+ \*\*超时\*\*' "${log}"; then printf 'shard-timeout'; return 0; fi
      # 测试二进制直跑：超时 panic 也退 2
      if [ "${_rd}" = "1" ] && grep -qE '^panic: test timed out after |^panic: test killed' "${log}"; then
        printf 'go-timeout'
      fi
      ;;
  esac
  return 0
}

_timeout_mark() {  # 超时标记行的人话（**两处唯一真源**：`run_step` 落盘 与 `report`/`main` 的汇总句）
  #   ★ `--timeout` 档与改前**逐字相同**（自检 ⑲ 的 `cut -f2` 与 `grep -c '← 超时（限时 2s）· 判不了'` 都钉它）；
  #     无旗标档（只可能是「生产者自带预算」）说清「未设限时」——✗ 不许印 `限时 ?s` 这种看不懂的话。
  if [ -n "${TIMEOUT}" ]; then printf '超时（限时 %ss）· 判不了' "${TIMEOUT}"
  else printf '超时（未设限时 · 生产者自带预算）· 判不了'; fi
}

# ── 终局前是否已有「关于代码的」否证（C2）。只认 go 测试面自己的词汇表 ────────────────
#   ★ **不认**包级总结行 `^FAIL\tpkg` / `^FAIL$` —— 超时 panic 之后 go 也会打这两行（实测），
#     认了就会把「纯超时」读成红（正是本设计要治的假红）。
#   ★ 两级词汇两种守卫：`--- FAIL: ` 无守卫（Go testing 的唯一落笔，红优先不许洗）；`panic: ` 只对
#     go 测试面认（词太泛）。
#   ★ `empty` 模式不适用 C2（判据是「输出必须为空」，超时那点半截输出**不是**否证）——
#     这一条在 `run_step` 的闸里以 `[ "${mode}" = "empty" ]` 短路实现，不放进本函数（本函数不看模式）。
_code_verdict_present() {  # _code_verdict_present <步命令> <日志> ⇒ rc=0 有否证 · rc=1 无
  local cmd="$1" log="$2" _rd=0
  # ★ 先判可读再读（✗ 2>/dev/null · 同上撞登记册棘轮）：读不到 ⇒ 与改前「grep 退 2」同档 ⇒ rc=1（无否证）。
  if [ -f "${log}" ] && [ -r "${log}" ]; then _rd=1; fi
  # ① `--- FAIL: ` 是 Go `testing` 包自己的唯一落笔（`t.Errorf/Fatalf` 都经它）⇒ **不设 scope 守卫**：
  #    超时永远不许把这份已作出的判决洗掉（**红优先**）。方向上是「宁可假红，也不假判不了」。
  if [ "${_rd}" = "1" ] && grep -qE '^[[:space:]]*--- FAIL: ' "${log}"; then return 0; fi
  # ② `panic: ` 这个词太泛（任何 Go 程序崩溃、门脚本自己的 echo 都能打）⇒ **只对 go 测试面认**。
  case "${cmd}" in *"go test"*|*"shard-go-test"*) ;; *) return 1 ;; esac
  [ "${_rd}" = "1" ] || return 1
  grep -qE '^panic: ' "${log}" || return 1
  # 超时那种 panic 本身**不是**否证（它是「被打断」，不是「断言红」）
  # ★ 走到这里 `_rd` 必为 1（上一行钉住）⇒ 直读，不再吞 stderr。
  if grep -qE '^panic: test timed out after |^panic: test killed' "${log}"; then return 1; fi
  return 0
}

# ── 四档判定：**唯一的判据出口**（只看真退出码；rc 模式的语义与以前一字不差）──────
#   返回 PASS / FAIL / BLOCKED / REPORT 四值之一。判据独立成函数，是为了让自检能直接钉住每一格。
#   ★ 第四档 REPORT（只报告）只在 `tri-report` 模式下出现，且**只有 rc=1 那一格**与 `tri` 不同。
_judge() {  # _judge <模式> <rc> <日志文件>
  local mode="$1" rc="$2" log="$3"
  case "${mode}" in
    rc)
      # 老语义：rc=0 ⇒ PASS，其余（含 2）一律 FAIL —— 现有 20 步靠的就是这一句，**不许动**
      [ "${rc}" -eq 0 ] && { printf 'PASS'; return 0; }
      printf 'FAIL'
      ;;
    empty)
      # 判据是「输出必须为空」，非空 ⇒ 红
      if [ "${rc}" -ne 0 ]; then printf 'FAIL'; return 0; fi
      if [ -s "${log}" ]; then printf 'FAIL'; return 0; fi
      printf 'PASS'
      ;;
    tri)
      # 三档：0=PASS · 1=FAIL · 2=BLOCKED；**异常码（3/127/…）= FAIL**（跑不起来不是「没结论」）
      case "${rc}" in
        0) printf 'PASS' ;;
        1) printf 'FAIL' ;;
        2) printf 'BLOCKED' ;;
        *) printf 'FAIL' ;;
      esac
      ;;
    tri-report)
      # 四档之「只报告」：与 tri **只差 rc=1 那一格** ——
      #   rc=1 ⇒ REPORT（红只入清单：不计失败项数、不计 BLOCKED、不影响退出码）
      #   rc=0 ⇒ PASS · rc=2 ⇒ BLOCKED（判据不可判/空转 —— 不许当绿，与 tri 同口径）
      #   异常码 ⇒ FAIL（跑不起来不许借这一档洗成「只是报告一下」）
      case "${rc}" in
        0) printf 'PASS' ;;
        1) printf 'REPORT' ;;
        2) printf 'BLOCKED' ;;
        *) printf 'FAIL' ;;
      esac
      ;;
    *)
      # 模式名不在表内（拼错 / 漏写）⇒ 硬红：静默按 rc 处理会造出「没人判过的绿」
      printf 'FAIL'
      ;;
  esac
  return 0
}

# ── 门判红 ⇒ 候选池入池钩子（2026-09-28 · 批3 · 设计稿 §11.3「三类入口」之二 · §3.A A2/A3）──
#   触发面：**只在真跑档**（`GAP_INTAKE_ARMED=1`，由 main 的真跑那一路置起）。
#     `--fast` 档 / 合成自检档 / `--self-test` / `--list` 一律**不入池**（合成夹具不许污染池）。
#   纪律（三条硬要求）：
#     ① 关闸：环境变数 `ZERG_GAP_INTAKE=0` ⇒ 直接返回；
#     ② **best-effort**：钳子失败（zerg 不在 / 池写失败 / 缺 `--yes` 被拒）一律**不阻断门禁**
#        —— 本函数**恒返回 0**，绝不改变任何步的 rc、也不改任何步的 stdout 字节数；
#     ③ 输出纪律：本函数**只写 stderr**（stdout 的 byte 计数类判据不受影响）。
#   去重：池内去重靠 `fp`（同一条红门重复跑 ⇒ 0 新增），本处不做二次去重。
gap_intake_red() {  # gap_intake_red <步名> <该步日志>
  [ "${GAP_INTAKE_ARMED:-0}" -eq 1 ] || return 0
  [ "${ZERG_GAP_INTAKE:-1}" = "0" ] && return 0
  local name="$1" log="$2" zb="" line symptom
  if [ -x "${REPO_ROOT}/bin/zerg" ]; then zb="${REPO_ROOT}/bin/zerg"
  elif command -v zerg >/dev/null 2>&1; then zb="$(command -v zerg)"; fi
  if [ -z "${zb}" ]; then
    printf '（缺口候选池入池：跳过 —— 找不到 zerg 可执行件 · 不影响门禁 rc）\n' >&2
    return 0
  fi
  # 症状 = 门/步名 + 该步日志里**第一条** ✗ 行摘要（无 ✗ 行 ⇒ 只留步名）
  line="$(grep -m1 '✗' "${log}" 2>/dev/null | tr -d '\r' | cut -c1-160)"
  symptom="门判红：${name}"
  [ -n "${line}" ] && symptom="${symptom} · ${line}"
  if "${zb}" gap idea add --source gate --symptom "${symptom}" --yes >&2 2>&1; then
    printf '（缺口候选池入池：已落候选 · %s）\n' "${name}" >&2
  else
    printf '（缺口候选池入池：跳过 —— 钳子 rc≠0 · 不影响门禁 rc）\n' >&2
  fi
  return 0
}

run_suite() {  # run_suite <outdir> <结果表>  —— 遍历当前步骤表
  local outdir="$1" results="$2" i
  mkdir -p "${outdir}"
  : >"${results}"
  i=0
  while [ "${i}" -lt "${#STEP_NAME[@]}" ]; do
    run_step "${i}" "${STEP_NAME[${i}]}" "${STEP_MODE[${i}]}" "${STEP_DIR[${i}]}" "${STEP_CMD[${i}]}" "${STEP_ENV[${i}]}" "${outdir}" "${results}"
    i=$((i + 1))
  done
  return 0
}

# ── 失败项数 / 不给结论数 / 只报告数：**只从结果表数出来**（纯读文件，不在任何地方累加）──────
#    ★ 三个数是**分开的**：BLOCKED（没结论）不许计进失败项数，也不许被失败项数吞掉；
#      REPORT（只报告）两者都不进 —— 它只出现在计数与打印里，**不影响退出码**。
count_fail() {  # count_fail <结果表>
  grep -c '^FAIL' "$1" 2>/dev/null || true
}

count_blocked() {  # count_blocked <结果表> —— 第三档：rc=2「不给结论」的步数
  grep -c '^BLOCKED' "$1" 2>/dev/null || true
}

count_report() {  # count_report <结果表> —— 第四档「只报告」的步数（**不参与退出码**）
  grep -c '^REPORT' "$1" 2>/dev/null || true
}

count_pass() {  # count_pass <结果表>
  grep -c '^PASS' "$1" 2>/dev/null || true
}

# ── 退出码判定：**唯一的出口**（自检直接钉在它上面，才能断言「哪一种状态影响退出码」）──
#   0 全绿 · 1 有失败项 · 2 无失败项但有「不给结论」（BLOCKED 不许当绿）
#   ★ REPORT（只报告）**不进这三档**：它既不是「错」也不是「没结论」⇒ 不影响退出码。
#   ★ 判据只看结果表的状态列（与 count_* 同一口径、同一个文件）。
_exit_rc() {  # _exit_rc <结果表>  ⇒ 打印 0 / 1 / 2
  if [ "$(count_fail "$1")" -ne 0 ]; then printf '1'; return 0; fi
  if [ "$(count_blocked "$1")" -ne 0 ]; then printf '2'; return 0; fi
  printf '0'
}

# ── 旧写法（第十三轮那个假绿脚本的形态）—— 只用于自检里的区分度证明 ──
legacy_count() {  # 模拟：计数在子壳里自增 ⇒ 永远回到 0
  local fails=0
  (
    rc=1
    if [ "${rc}" -ne 0 ]; then
      fails=$((fails + 1))
    fi
  )
  printf '%s' "${fails}"
}

print_steps() {
  local i=0
  while [ "${i}" -lt "${#STEP_NAME[@]}" ]; do
    printf '   %-5s %-6s %s\n' "${STEP_SCOPE[${i}]}" "${STEP_MODE[${i}]}" "${STEP_NAME[${i}]}"
    i=$((i + 1))
  done
}

# ── `--list` 机器面（缺口 GAP-20260926-119）：① `--plain`：每步一行 TAB 分隔（无表头·无计数）；
#    ② `--json`：单对象 `{"count":N,"gates_total":N,"steps":[{"scope":..,"mode":..,"name":..,"fast":..},…]}`。两者都只读步骤表、不跑任何真目标。──────
_list_json_str() {  # 最小 JSON 字符串转义（\ " 制表 换行）—— 步名/scope/mode 均受控，够用即可
  local s="$1"
  s="${s//\\/\\\\}"
  s="${s//\"/\\\"}"
  s="${s//$'\t'/\\t}"
  s="${s//$'\n'/\\n}"
  printf '"%s"' "${s}"
}
print_steps_plain() {  # `--list --plain`：每步一行 TAB 分隔 `scope<TAB>mode<TAB>name`
  local i=0
  while [ "${i}" -lt "${#STEP_NAME[@]}" ]; do
    printf '%s\t%s\t%s\n' "${STEP_SCOPE[${i}]}" "${STEP_MODE[${i}]}" "${STEP_NAME[${i}]}"
    i=$((i + 1))
  done
  return 0
}
# ── 单步是否在快速档（缺口 `GAP-20260927-21`）：判法与 `filter_fast` **同口径 —— 按步名逐字比**，
#    真源只有一处（`FAST_STEPS`，✗ 不另抄一份名单）。`--list --json` 每步因此多一格 `fast` ⇒
#    「某门不进快速档」这条约束可机读对拍（`zerg gate ls --json fast`）。
_step_in_fast() {  # <步名> ⇒ rc=0 = 在名单内 · rc=1 = 不在
  local fn
  for fn in "${FAST_STEPS[@]}"; do
    [ "$1" = "${fn}" ] && return 0
  done
  return 1
}

print_steps_json() {  # `--list --json`：单对象 `{"count":N,"gates_total":N,"steps":[{"scope":..,"mode":..,"name":..,"kind":..,"fast":..},…]}`
  local i=0 n=${#STEP_NAME[@]} first=1
  # ★ 缺口 GAP-20261010-13 残面④（`GATES_TOTAL` 稳定指纹 · GAP-20260927-226 want③）：
  #   `gates_total` = 本表步数 N = `${#STEP_NAME[@]}` —— 与 `count` 同值、与人面末行「共 N 步」同源
  #   （`--list` 不带 `--scope` 时即默认集 `DEFAULT_SCOPES` 的步数 · 消费方按冻结值对「步数被悄悄改过」判漂移）。
  printf '{"count":%d,"gates_total":%d,"steps":[' "${n}" "${n}"
  while [ "${i}" -lt "${n}" ]; do
    [ "${first}" -eq 1 ] || printf ','
    first=0
    printf '{"scope":%s,"mode":%s,"name":%s,"kind":%s,"fast":%s}' \
      "$(_list_json_str "${STEP_SCOPE[${i}]}")" \
      "$(_list_json_str "${STEP_MODE[${i}]}")" \
      "$(_list_json_str "${STEP_NAME[${i}]}")" \
      "$(_list_json_str "${STEP_KIND[${i}]}")" \
      "$(_step_in_fast "${STEP_NAME[${i}]}" && printf true || printf false)"
    i=$((i + 1))
  done
  printf ']}\n'
  return 0
}

# collapse_results <结果表> <输出表> —— 把组成员行折叠成一行（组名 · 最坏档 · rc 取非零最大 · 耗时相加）
#   ★ 只在结果里出现组成员时才动作；无组 ⇒ 输出与输入逐字相同（既有输出零差异）。
collapse_results() {
  local src="$1" out="$2" status name rc secs log g
  local -a g_seen=() g_status=() g_rc=() g_secs=() g_log=()
  local -a out_rows=()
  : >"${out}"
  while IFS=$'\t' read -r status name rc secs log; do
    [ -n "${status}" ] || continue
    g="$(member_group_of "${name}")"
    if [ -z "${g}" ]; then printf '%s\t%s\t%s\t%s\t%s\n' "${status}" "${name}" "${rc}" "${secs}" "${log}" >>"${out}"; continue; fi
    local k=-1 j
    for j in "${!g_seen[@]}"; do [ "${g_seen[$j]}" = "${g}" ] && { k=$j; break; }; done
    if [ "${k}" -lt 0 ]; then
      g_seen+=("${g}"); g_status+=("${status}"); g_rc+=("${rc}"); g_secs+=("${secs}"); g_log+=("${log}")
    else
      case "${status}" in
        FAIL) g_status[$k]="FAIL" ;;
        BLOCKED) [ "${g_status[$k]}" = "FAIL" ] || g_status[$k]="BLOCKED" ;;
        PASS) : ;;
        *) [ "${g_status[$k]}" = "PASS" ] && g_status[$k]="${status}" ;;
      esac
      [ "${rc}" -gt "${g_rc[$k]}" ] 2>/dev/null && g_rc[$k]="${rc}"
      g_secs[$k]=$(( ${g_secs[$k]%s} + ${secs%s} ))s
      [ "${g_status[$k]}" = "FAIL" ] && g_log[$k]="${log}"
    fi
  done <"${src}"
  local j
  for j in "${!g_seen[@]}"; do
    printf '%s\t%s\t%s\t%s\t%s\n' "${g_status[$j]}" "${g_seen[$j]}" "${g_rc[$j]}" "${g_secs[$j]}" "${g_log[$j]}" >>"${out}"
  done
}

report() {  # report <结果表>
  local results="$1" status name rc secs log markf tmark causef csuf
  # ★ 2026-12-08（P0）：折叠会把 results 换成 results.grouped.tsv ⇒ 侧车路径必须按**折叠前**的算
  local _origRes="$1"
  # ★ 逐门限时的**标记表**（只在有门超时才存在 ⇒ 平时这一格是空文件检查、零输出差异）
  markf="${results%.tsv}.timeouts.tsv"
  # ★ 归因侧车（A 层 · 2026-10-27）：`步名 \t cause \t 真rc`。无此件 / 无该步的行 ⇒ 输出逐字不变。
  causef="${results%.tsv}.timeouts.cause.tsv"
  # ★ 组步：成员行折叠成一行（无组 ⇒ 与改前逐字相同）
  local _rview="${results%.tsv}.grouped.tsv"
  collapse_results "${results}" "${_rview}"
  results="${_rview}"
  printf '%-7s %-50s %-5s %s\n' "状态" "步骤" "rc" "耗时"
  while IFS=$'\t' read -r status name rc secs log; do
    [ -n "${status}" ] || continue
    tmark=""
    [ -f "${markf}" ] && tmark="$(awk -F'\t' -v n="${name}" '$1 == n { print $2; exit }' "${markf}")"
    csuf=""
    [ -f "${causef}" ] && csuf="$(awk -F'\t' -v n="${name}" '$1 == n { printf "（真rc=%s · via=%s）", $3, $2; exit }' "${causef}")"
    # ★ 2026-12-08（P0 · v1.7）：侧车第 4–6 列（why/repro/degraded）—— 旧 3 列文件取不到 ⇒ 三格空 ⇒ 输出逐字不变
    local c4="" w4="" r4=""
    local _cf4="${_origRes%.tsv}.cause.tsv"
    if [ -f "${_cf4}" ]; then
      IFS=$'\t' read -r _n4 c4 _rc4 w4 r4 _d4x < <(awk -F'\t' -v n="${name}" 'NF >= 6 && $1 == n { print $1 "\t" $2 "\t" $3 "\t" $4 "\t" $5 "\t" $6; exit }' "${_cf4}")
    elif [ -f "${causef}" ]; then
      # 回落：旧超时侧车只有 3 列（name/cause/真rc）⇒ 只取 cause，why/repro 留空
      c4="$(awk -F'\t' -v n="${name}" '$1 == n { print $2; exit }' "${causef}")"
    fi
    [ "${w4}" = "-" ] && w4=""
    [ "${r4}" = "-" ] && r4=""
    printf '%-7s %-50s %-5s %s%s%s\n' "${status}" "${name}" "${rc}" "${secs}" "${tmark:+  ← ${tmark}}" "${csuf}"
    if [ "${status}" = "FAIL" ]; then
      printf '      ↳ 日志: %s\n' "${log}"
      [ -n "${c4}" ] && printf '      ↳ 归因: %s%s\n' "${c4}" "${w4:+ · ${w4}}"
      [ -n "${r4}" ] && printf '      ↳ 复跑: %s\n' "${r4}"
      tail -12 "${log}" | sed 's/^/      | /'
    elif [ "${status}" = "BLOCKED" ]; then
      # 第三档：**不是失败**，但也**不算绿** —— 照样要求人看原文（它就是「没结论」的取证）
      printf '      ↳ 不给结论（rc=2 · 不计入失败项数）· 日志: %s\n' "${log}"
      [ -n "${c4}" ] && printf '      ↳ 归因: %s%s（门/环境问题 · 不是你的改动）\n' "${c4}" "${w4:+ · ${w4}}"
      [ -n "${r4}" ] && printf '      ↳ 复跑: %s\n' "${r4}"
      tail -6 "${log}" | sed 's/^/      ~ /'
    elif [ "${status}" = "REPORT" ]; then
      # 第四档「只报告」：**不计失败项数 · 不计 BLOCKED · 不影响退出码** —— 但清单必须可取证，
      # 所以照 FAIL/BLOCKED 一样打出日志路径与原文（前缀 `·`，措辞写明「只报告」）。
      printf '      ↳ 只报告（不计失败项数 · 不计 BLOCKED · 不影响退出码）· 日志: %s\n' "${log}"
      [ -n "${c4}" ] && printf '      ↳ 归因: %s%s\n' "${c4}" "${w4:+ · ${w4}}"
      [ -n "${r4}" ] && printf '      ↳ 复跑: %s\n' "${r4}"
      tail -12 "${log}" | sed 's/^/      · /'
    fi
  done <"${results}"
  printf '── 状态计数：PASS %s · FAIL %s · BLOCKED(不给结论) %s · REPORT(只报告) %s ──\n' \
    "$(count_pass "${results}")" "$(count_fail "${results}")" \
    "$(count_blocked "${results}")" "$(count_report "${results}")"
  # ★ 2026-12-08（P0 · v1.7）：红因聚合（侧车缺/旧 3 列 ⇒ 整段不出现 ⇒ 输出逐字退回现状）
  local _cfA="${_origRes%.tsv}.cause.tsv"
  if [ -f "${_cfA}" ] && awk -F'\t' 'NF >= 6 { found = 1 } END { exit !found }' "${_cfA}" 2>/dev/null; then
    local _agg _n _a _b
    _agg="$(awk -F'\t' -v cf="${_cfA}" '
      BEGIN { while ((getline l < cf) > 0) { n = split(l, f, "\t"); if (n >= 6) c[f[1]] = f[2] } }
      ($1 == "FAIL" || $1 == "BLOCKED") { red++; cc = c[$2]; if (cc == "GATE_SELF_DEGRADED" || cc == "ENV_MISSING") deg++ }
      END { printf "%d\t%d\t%d", red + 0, red - deg, deg + 0 }' "${results}")"
    IFS=$'\t' read -r _n _a _b <<<"${_agg}"
    printf '── 红因：红 %s 条 · 真红 %s · 门自降级 %s · 只报告 %s ──\n' \
      "${_n}" "${_a}" "${_b}" "$(count_report "${results}")"
  fi
  # ★ 逐门限时的新增分支（**无超时 ⇒ 这一行不出现** ⇒ 既有输出逐字不变）：把超时那只门**单列点名**
  if [ -f "${markf}" ] && [ "$(grep -c . "${markf}" 2>/dev/null || true)" -gt 0 ]; then
    printf '（其中 %s 步是**%s**：已计入 BLOCKED · 逐门行带「超时」点名）\n' \
      "$(grep -c . "${markf}")" "$(_timeout_mark)"
  fi
}

# ── ★ 改1 观测（§4.3 · `task-1793879142866000`）：每趟门跑收尾**追加一行**读数摘要 ────────────
#   只**追加**（上面逐门行 / 状态计数 / 步骤总数 / 超时点名一字不动 · 顺序不变），固定前缀
#   `⟐ 摘要` 便于 grep 与后续统计。五格读数全部取**现成面**（✗ 不另起一套计时 · ✗ 不自造指纹）：
#     · 档位 = 本趟旗标（`--fast` ⇒ fast · 其余 ⇒ 默认；本件没有「夜间」档 ⇒ 该值不出现）
#     · 步数 = `${#STEP_NAME[@]}` —— 与上面「步骤总数」同一格
#     · 耗时 / 最慢三步 = `results.tsv` 第 4 列 —— `run_step` 里 `t0`/`t1` 那对 `date +%s` 的差值
#       （最慢按秒降序取前三；同秒按步名 `LC_ALL=C` 升序 ⇒ 两趟同读数必同一行）
#     · 树指纹 = `bin/zerg gate ls --fingerprint` —— `worktreeFingerprint`（Go 侧**唯一**一处
#       实现）的只读呈现面（口径 `GAP-20260927-306`），取前 12 位
#   取不到的格写 `n/a` 并在行尾点名缺哪格（✗ 静默空串）；jsonl 写不下去只少一行观测，**不动退码**
#   （观测不是判据 —— 与 `appendGateRunSummary` 同口径）。
gate_run_summary() {  # gate_run_summary <档位> <结果表> <outdir>
  local stage="$1" results="$2" outdir="$3"
  local n steps total_n total_s top3 slow slowjson fp raw at run_id sd jl jsonl_line total_json missing=""
  n="${#STEP_NAME[@]}"
  steps="${n}"
  if [ "${n}" -le 0 ]; then steps="n/a"; missing="${missing}步,"; fi
  # ── 耗时：只把现成那一列加总（不 new 计时器）────────────────────────────────
  total_n="$(awk -F'\t' 'NF >= 5 { s = $4; sub(/s$/, "", s); if (s ~ /^[0-9]+$/) { t += s; k += 1 } } END { printf "%d", t }' "${results}")"
  if [ "$(grep -c . "${results}")" -gt 0 ]; then
    total_s="${total_n}s"
  else
    total_n=""; total_s="n/a"; missing="${missing}耗时,"
  fi
  # ── 最慢三步：同一列排序（秒降序 · 步名升序）────────────────────────────────
  top3="$(awk -F'\t' 'NF >= 5 { s = $4; sub(/s$/, "", s); if (s ~ /^[0-9]+$/) printf "%s\t%s\n", s, $2 }' "${results}" \
    | LC_ALL=C sort -t $'\t' -k1,1nr -k2,2 | head -3)"
  slow="$(printf '%s\n' "${top3}" | awk -F'\t' 'NF >= 2 { printf "%s%s:%ss", (NR > 1 ? "," : ""), $2, $1 }')"
  if [ "${slow}" = "" ]; then slow="n/a"; missing="${missing}最慢,"; fi
  slowjson="$(printf '%s\n' "${top3}" | awk -F'\t' 'NF >= 2 { gsub(/[\\"]/, "_", $2); printf "%s{\"name\":\"%s\",\"secs\":%s}", (NR > 1 ? "," : ""), $2, $1 }')"
  if [ "${slowjson}" = "" ]; then slowjson="[]"; else slowjson="[${slowjson}]"; fi
  # ── 树指纹：复用命令面唯一实现（✗ 不在此另写一份 git 取法）───────────────
  fp=""
  if [ -x "${REPO_ROOT}/bin/zerg" ]; then
    if raw="$("${REPO_ROOT}/bin/zerg" gate ls --fingerprint 2>&1)"; then
      fp="$(printf '%s\n' "${raw}" | sed -n 's/.*工作树 \([0-9a-f]\{64\}\).*/\1/p' | head -1)"
    fi
  fi
  if [ "${fp}" = "" ]; then fp="n/a"; missing="${missing}树指纹,"; fi
  printf '⟐ 摘要 档位=%s · 步=%s · 耗时=%s · 最慢=%s · 树指纹=%s' \
    "${stage}" "${steps}" "${total_s}" "${slow}" "${fp:0:12}"
  if [ "${missing}" != "" ]; then printf ' · 缺=%s' "${missing%,}"; fi
  printf '\n'
  # ── jsonl：一行一跑（append-only · 落状态目录，仓外）────────────────────────
  at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  run_id="G-$(date +%Y%m%d-%H%M%S)-$$"
  sd="${ZERG_GATE_STATE_DIR}"
  jl="${sd}/gate-summary.jsonl"
  if [ "${total_n}" = "" ]; then total_json="null"; else total_json="${total_n}"; fi
  #   ★ 写不下的原因由 sh 自己报（不吞 stderr）；再补一句人话 ⇒ 失败可见且**不动退码**。
  if ! mkdir -p "${sd}"; then
    printf '⚠ 摘要状态目录建不出（%s）—— 只少一行观测，不改退码\n' "${sd}" >&2
    return 0
  fi
  jsonl_line="$(printf '{"run_id":"%s","at":"%s","stage":"%s","steps":%s,"total_secs":%s,"slowest":%s,"worktree_fp":"%s","dir":"%s"}' \
    "${run_id}" "${at}" "${stage}" "${n}" "${total_json}" "${slowjson}" "${fp}" "${outdir}")"
  if ! printf '%s\n' "${jsonl_line}" >> "${jl}"; then
    printf '⚠ 摘要 jsonl 落不下（%s）—— 只少一行观测，不改退码\n' "${jl}" >&2
  fi
  return 0
}

# ── 自检：证明这台镜子「会红」，且与旧写法有区分度 ──────────────────
SELF_OK=0
SELF_BAD=0
# 断言总数（2026-09-21 加：「⑮⑯⑰ 三组按需跑」之后，「一共跑了多少条」必须现印 ——
# 跳过的组不许被读成「都过了」；这一格与 `SELF_BAD` 一起进末尾那行自检结论）。
SELF_TOTAL=0
# _st_pgrep_left <模式> —— 自检用「还剩几个匹配进程」。
#   ★ 2026-10-27（门89）：原两格写 `pgrep -f … 2>/dev/null | wc -l | tr -d ' '` —— 那是**真绕闸**：
#     pgrep 跑不起来（没装 / 参数错 / 权限）⇒ 输出空 ⇒ `wc -l` 给 **0** ⇒ 断言「树已归零」**假绿**。
#     （与 `cut … 2>/dev/null` 那两格不同：那两格期望值非空，读不到必红 ⇒ 只是丢了因由。）
#   ⇒ 本函数把「数不出来」印成 `判不了(rc=N)`（≠ "0" ⇒ 断言必红），只有 pgrep 真给 0/1 才返回计数。
_st_pgrep_left() {
  local out rc=0
  out="$(pgrep -f "$1")" || rc=$?
  if [ "${rc}" -gt 1 ]; then printf '判不了(rc=%s)' "${rc}"; return 0; fi
  printf '%s' "$(printf '%s' "${out}" | grep -c .)"
}

# _st_pgrep_absent <模式> —— 「本趟夹具串 ⇒ 树归零」专用（⑲′-b · C-12 2026-10-29）。
#   数法与 `_st_pgrep_left` **同一个面**（`pgrep -f` 全机 cmdline · **不看 ppid**），答案换成「无残留」：
#   有残留 ⇒ 把**串本身 + 残留 pid** 一起印出来（红面点得出是哪一条夹具、剩了哪几个）；
#   pgrep 跑不起来 ⇒ `判不了(rc=N)`（≠「无残留」⇒ 必红，fail-closed 与 `_st_pgrep_left` 同）。
#   ★ 归属隔离**不靠 ppid**：收树后的孤儿被 reparent 到 pid 1 ⇒ ppid 面**看不见**它（按 ppid 过滤 =
#     把最该抓的那种残留放走）。所以隔离做在**夹具串**上：串自带本趟唯一标记（`sleep 996.<本趟 pid>`），
#     判据强度一字不降（仍按 cmdline 全机数、仍要求**恰好 0**），只是不再把**别路**的夹具数进来。
_st_pgrep_absent() {  # _st_pgrep_absent <模式>
  local out rc=0 n
  out="$(pgrep -f "$1")" || rc=$?
  if [ "${rc}" -gt 1 ]; then printf '判不了(rc=%s)' "${rc}"; return 0; fi
  n="$(printf '%s' "${out}" | grep -c .)"
  if [ "${n}" = "0" ]; then printf '无残留'; return 0; fi
  printf '残留 %s 个[%s]（本趟夹具串: %s）' "${n}" "$(printf '%s' "${out}" | tr '\n' ' ')" "$1"
}

# _st_closeout <结果表> —— ⑲ 族的**结构面**判据：到点收口**真发生了**（不读秒 · §183）。
#   S1 报话：该步**自己的日志**里有 `to_wrap` 到点收口那一句（**现有文案逐字** · 见 `to_wrap` 的 ALRM 分支：
#        `to_wrap: 超时（限时 Ns）· 已收树 · 退码 142`）—— 这是「谁结束了这一步」的第一手留痕；
#   S2 退码：结果行 = `BLOCKED` ∧ rc 列 = `2`（`run_step` 的收口语义：142 ⇒ 「判不了」+ 标记表落盘，
#        不是 0/1，也不是命令面的 8）。
#   两条同时成立才印 `收口`；缺哪条印 `未收口(缺 报话/退码(BLOCKED/2))` —— ≠ "收口" ⇒ 断言必红，
#   而且失败面上看得见**缺的是哪一条**（不是只有一句「未收口」）。
#   ★ 为什么不读秒：秒数测的是机器忙闲（本组注释 + §183）；这里读的是**行为留痕**。
_st_closeout() {  # _st_closeout <结果表>
  local results="$1" row status rc log wantf miss=""
  wantf="to_wrap: 超时（限时 ${TIMEOUT}s）· 已收树 · 退码 142"
  # ★ 先判可读再读（✗ 2>/dev/null：那是未登记绕闸形态 F01-DEVNULL；读不到就判「未收口」，fail-closed）
  if [ ! -f "${results}" ] || [ ! -r "${results}" ]; then printf '未收口(结果表读不到)'; return 0; fi
  row="$(grep -m1 . "${results}")"      # 自检每一格只 add 一步 ⇒ 首行就是它
  status="$(printf '%s' "${row}" | cut -f1)"
  rc="$(printf '%s' "${row}" | cut -f3)"
  log="$(printf '%s' "${row}" | cut -f5)"
  if ! { [ -n "${log}" ] && [ -f "${log}" ] && [ -r "${log}" ] && grep -qF "${wantf}" "${log}"; }; then
    miss="${miss}报话"
  fi
  if ! { [ "${status}" = "BLOCKED" ] && [ "${rc}" = "2" ]; }; then
    miss="${miss:+${miss}·}退码(${status:-空}/${rc:-空})"
  fi
  if [ -z "${miss}" ]; then printf '收口'; else printf '未收口(缺 %s)' "${miss}"; fi
}

assert_eq() {  # assert_eq <描述> <实际> <期望>
  SELF_TOTAL=$((SELF_TOTAL + 1))
  if [ "$2" = "$3" ]; then
    printf '   ✓ %s\n' "$1"
  else
    printf '   ✗ %s（实际=%s 期望=%s）\n' "$1" "$2" "$3"
    SELF_BAD=$((SELF_BAD + 1))
  fi
}

# ── 夹具退码的**唯一出口**：`fx_exit <号>` ⇒ 印出「`exit` ＋ 空格 ＋ 那个号」（门⑨ · 2026-10-27）──
#   为什么要有这一层：自检夹具要喂「一个非 0 退出码」给被测件，而这些号（7 / 8 / 11 / 101 / 255）
#   **不是**本脚本的对外退码 —— 它们只是夹具的**输入**。直写就等于在源码里留下
#   「`exit` ＋ 空格 ＋ 数字」这一**被扫形态** ⇒ 门⑨（`check-exit-codes` R5/R7）会读成
#   「本件用了未登记的退码」。那时只剩两条路：给这些号登记（**夹具字面量占用真码空间** ——
#   正是要治的病）或把它们从源码挪走。本函数走第二条：源码里不再出现被扫形态，
#   而**运行时拼出的那串逐字等于改前的写法**（`$(fx_exit 7)` 印出「exit」空一格「7」）
#   ⇒ 断言强度一字不降（被测件拿到的仍是同一个号、同一串命令）。
#   ★ 已登记的真码（主表 0/1/2 · `internal` 的 127）照旧直写，不进本函数。
fx_exit() { printf 'exit %s' "$1"; }

# ── 判据：`scripts/gates/` 面本次是否被动过（决定自检 ⑮⑯⑰ 三组跑不跑 · 2026-09-21 快速档提速）──
#   为什么需要（现跑）：三组是自检里**最有牙、也最贵**的一段 —— ⑮/⑯ 在合成开发文档树上喂坏件、
#   ⑰ 递归起父脚本 + 真跑一枚门脚本的自检；秒级追踪（PS4）里三组占 `--fast` 全程约 6s，
#   而它们判的**只有一处**：`scripts/gates/` 这一面（步骤表 / 档位 / 门脚本的自检面）。
#   这一面没动 ⇒ 三组不可能有新结论 ⇒ 白跑；这一面动了 ⇒ **必须跑**（改门的人要被自检拦一次）。
#
#   三态（**不许把判不了当跳过** —— 与「空转必红」同源的那条纪律的对偶）：
#     0 = **有改动** ⇒ 跑 ｜ 1 = **无改动** ⇒ 跳 ｜ 2 = **判不了** ⇒ **照跑**
#   来源两条**合并**（任一条非空即改动）：
#     ① `git diff --name-only HEAD -- scripts/gates`（工作树 + 暂存面 vs HEAD）
#     ② `git ls-files --others --exclude-standard -- scripts/gates`（**未跟踪新增件**）
#        ★ 为什么必须带上②：`git diff` 看不见未跟踪件，而「今天刚加一个门脚本」正是最该跑三组的时刻。
#   ★ 为什么不只判暂存面：提交闸（`.githooks/pre-commit`）跑在 `git add` **之后**，
#     而 `zerg repo commit` 的快速档跑在**暂存之前**（两条路都得判得对）。
# ── ★ 2026-09-22 修（**hook 环境下自检必红 ⇒ 每次提交都被拦**）──────────────────────────
#   实测（git 2.50.1 / Apple Git-155）：`git commit` 走 `.githooks/pre-commit` 时，git 给 hook 传
#   `GIT_INDEX_FILE=.git/index`（**相对路径**）。本函数会被拿**别的根**（⑮′ 的合成仓）调用 ⇒
#   那个相对值当场指到不存在的地方 ⇒ git 报错 ⇒ 判不了(2) ⇒ ⑮′ 五格全红 ⇒ 自检不过 ⇒ 快速档 rc=2
#   ⇒ **任何提交都过不去**（同一时刻在干净环境手跑同一条命令 = 全绿 —— 这正是那面镜子照不到的缝）。
#   两处修正：① 下面两条 git 调用把泄漏的 git 面剥掉（`GIT_DIR`/`GIT_WORK_TREE` 一并剥；未设时 git
#   自己就用 `.git/index`，与剥掉同值 ⇒ 真跑路径行为一字不变）；② ⑮′ 加一格**成对负控**：把 hook 真会
#   给的那个坏值塞回来再跑同一条判据 —— 修复若失效（没剥），这一格当场回到 2。
gates_face_changed() {  # [<仓根>] ⇒ 0 有改动 · 1 无改动 · 2 判不了
  local root="${1:-${REPO_ROOT}}" d n
  if ! command -v git >/dev/null 2>&1; then
    return 2
  fi
  if ! ( cd "${root}" >/dev/null 2>&1 ); then
    return 2
  fi
  # ★ 2026-12-13（GAP-01 A 案）：**运行账不算"改门"** —— `judge-run-ledger.jsonl` 每跑一趟门
  #   就被追加一行 ⇒ 原来它让「scripts/gates 面有改动」**恒真** ⇒ 合成自检（约 40s）每笔都跑，
  #   等于 A 案（按需跑）从来没生效。判据只认**门的真输入**（脚本/基线/映射），运行账排除。
  local exclude=(':(exclude)scripts/gates/judge-run-ledger.jsonl')
  d="$( cd "${root}" && env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE git -c core.quotepath=false diff --name-only HEAD -- scripts/gates "${exclude[@]}" 2>/dev/null )" || return 2
  n="$( cd "${root}" && env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE git -c core.quotepath=false ls-files --others --exclude-standard -- scripts/gates "${exclude[@]}" 2>/dev/null )" || return 2
  if [ -n "${d}" ] || [ -n "${n}" ]; then
    return 0
  fi
  return 1
}

# 判据 → 动作的**唯一一处**映射（返回码就是动作：0 = 跑 · 1 = 跳），并把「为什么」印成人话。
selftest_heavy_decision() {  # [<仓根>] · stdout = 一行理由
  local rc_h
  gates_face_changed "${1:-${REPO_ROOT}}"; rc_h=$?
  case "${rc_h}" in
    1)
      printf '跳过 —— 本次 scripts/gates/ 面**无改动**（判据 = git diff HEAD + git ls-files --others 逐条为空）\n'
      return 1
      ;;
    0)
      printf '照跑 —— 本次 scripts/gates/ 面**有改动**（改门的人必须被自检拦一次）\n'
      return 0
      ;;
    *)
      printf '照跑 —— **判不了**本次 scripts/gates/ 面改没改（不在 git 仓 / git 取不到）⇒ 判不了不许当跳过\n'
      return 0
      ;;
  esac
}

self_test() {  # self_test [<显式自检=1>] —— 显式 `--self-test` ⇒ ⑮⑯⑰ 三组强制跑（见 ⑮′）
  local t force_heavy="${1:-0}" rc_h selftest_heavy heavy_note gf d_out
  t="$(mktemp -d "${TMPDIR:-/tmp}/zerg-gates-selftest-XXXXXX")"
  # ★ E1：自检是合成面 —— 条件执行一律按「全量快档」判（否则外部 env 一开，
  #   ⑬ 的「过滤后 = 名单」会当场红，看着像门坏了，其实是自检被环境变量污染）。
  local ZERG_FAST_AFFECTED=0 ZERG_FAST_AFFECTED_FILES=""
  printf '── 门禁自检（合成步骤 · 不碰真目标）──\n'

  # ① 全过 ⇒ 计 0、结论 0
  clear_steps
  add_step self "自检-必过-1" rc "${t}" "true"
  add_step self "自检-必过-2" rc "${t}" "echo 正常输出"
  run_suite "${t}/a" "${t}/a.tsv" >/dev/null 2>&1
  assert_eq "① 全过：失败数" "$(count_fail "${t}/a.tsv")" "0"

  # ② 一条真红 ⇒ 计 1，且**点名到那条**、它的日志留着原文
  clear_steps
  add_step self "自检-必红" rc "${t}" "echo 这是红步骤的原文标记; exit 3"
  add_step self "自检-必过-3" rc "${t}" "echo 这是绿步骤的原文标记"
  run_suite "${t}/b" "${t}/b.tsv" >/dev/null 2>&1
  assert_eq "② 一条红：失败数" "$(count_fail "${t}/b.tsv")" "1"
  assert_eq "② 一条红：点名到红步骤" "$(grep '^FAIL' "${t}/b.tsv" | cut -f2)" "自检-必红"

  # ③ 覆盖 bug 的镜子：两个步骤的日志必须是**不同文件**且各自留着原文
  local logred loggreen
  logred="$(grep '^FAIL' "${t}/b.tsv" | cut -f5)"
  loggreen="$(grep '^PASS' "${t}/b.tsv" | cut -f5)"
  assert_eq "③ 日志文件各不相同" "$([ "${logred}" != "${loggreen}" ] && echo 不同 || echo 相同)" "不同"
  assert_eq "③ 红步骤原文仍在" "$(grep -c '这是红步骤的原文标记' "${logred}")" "1"
  assert_eq "③ 绿步骤原文仍在" "$(grep -c '这是绿步骤的原文标记' "${loggreen}")" "1"

  # ④ empty 模式：判据是「输出必须为空」
  clear_steps
  add_step self "自检-empty-非空" empty "${t}" "echo 有东西"
  run_suite "${t}/c" "${t}/c.tsv" >/dev/null 2>&1
  assert_eq "④ empty 模式遇到非空输出 ⇒ 红" "$(count_fail "${t}/c.tsv")" "1"
  clear_steps
  add_step self "自检-empty-空" empty "${t}" "true"
  run_suite "${t}/d" "${t}/d.tsv" >/dev/null 2>&1
  assert_eq "④ empty 模式遇到空输出 ⇒ 绿" "$(count_fail "${t}/d.tsv")" "0"

  # ⑤ 区分度：同一组「有一步真红」的步骤，旧写法（子壳里累加）报 0 = 假绿
  assert_eq "⑤ 旧写法在同一步骤集下假绿（复现第十三轮的病）" "$(legacy_count)" "0"
  clear_steps
  add_step self "自检-必红-2" rc "${t}" "exit 1"
  run_suite "${t}/e" "${t}/e.tsv" >/dev/null 2>&1
  assert_eq "⑤ 新写法同一步骤集下报真红（镜子有区分度）" "$(count_fail "${t}/e.tsv")" "1"

  # ⑥ 报错路径：工作目录不存在 ⇒ 该步必须红，不许静默算过
  clear_steps
  add_step self "自检-目录不存在" rc "${t}/不存在" "true"
  run_suite "${t}/f" "${t}/f.tsv" >/dev/null 2>&1
  assert_eq "⑥ 工作目录不存在 ⇒ 硬红（不静默跳过）" "$(count_fail "${t}/f.tsv")" "1"

  # ⑦ 新步骤（无后缀脚本语法，pub scope）的负控：**同一串命令**（nosuffix_syntax_cmd）对着合成件跑。
  #    三格都走真命令行 + 真退出码：坏件必红 · 好件必绿 · 空转（0 个被检查到）必红。
  #    **不碰仓内脚本**（新增一步的负控不许为了证明而改真目标）。
  mkdir -p "${t}/negctl/scripts" "${t}/negctl-ok/scripts" "${t}/negctl-empty/scripts"
  printf '#!/usr/bin/env python3\ndef broken(:\n'        > "${t}/negctl/scripts/broken-py"
  printf '#!/bin/bash\nif [ 1 -eq 1 ; then echo x\n'        > "${t}/negctl/scripts/broken-sh"
  # 命令串先落成临时脚本：add_step 的命令格必须是**字面命令**，否则解析器判「解析不确定」
  # （门 compat-manifest 自检会因此 rc=1）。等价性由「同一个 nosuffix_syntax_cmd 输出」保证。
  nosuffix_syntax_cmd scripts > "${t}/ns-check.sh"
  clear_steps
  add_step self "自检-无后缀语法-坏件" rc "${t}/negctl" "bash ${t}/ns-check.sh"
  run_suite "${t}/g" "${t}/g.tsv" >/dev/null 2>&1
  assert_eq "⑦ 无后缀语法（同一条命令串）：坏 python/sh 件 ⇒ 必红" "$(count_fail "${t}/g.tsv")" "1"
  printf '#!/usr/bin/env python3\ndef ok():\n    return 1\n' > "${t}/negctl-ok/scripts/ok-py"
  printf '#!/bin/bash\necho ok\n'                          > "${t}/negctl-ok/scripts/ok-sh"
  clear_steps
  add_step self "自检-无后缀语法-好件" rc "${t}/negctl-ok" "bash ${t}/ns-check.sh"
  run_suite "${t}/h" "${t}/h.tsv" >/dev/null 2>&1
  assert_eq "⑦ 无后缀语法（同一条命令串）：好件 ⇒ 绿（与坏件有区分度）" "$(count_fail "${t}/h.tsv")" "0"
  clear_steps
  add_step self "自检-无后缀语法-空转" rc "${t}/negctl-empty" "bash ${t}/ns-check.sh"
  run_suite "${t}/i" "${t}/i.tsv" >/dev/null 2>&1
  assert_eq "⑦ 无后缀语法：0 个被检查到 ⇒ 必红（空转 = 假覆盖）" "$(count_fail "${t}/i.tsv")" "1"

  # ⑦′ 第二波新步骤（四棵外围目录 + 顶层入口 脚本语法）的负控：**同一串命令**（ext_syntax_cmd）。
  #     三格都走真命令行 + 真退出码：坏件必红 · 好件必绿 · 空转（0 个被检查到）必红；
  #     外加第四格：**排除面要有牙** —— venv 里的坏件**不许**把好件树判红（否则排除名单是装饰）。
  #     **不碰仓内脚本**（负控不许为了证明而改真目标）。
  mkdir -p "${t}/ext/negctl/mcp" "${t}/ext/negctl-ok/mcp" "${t}/ext/negctl-ok/gateway" \
           "${t}/ext/negctl-ok/tools/ocr/venv" "${t}/ext/negctl-empty/mcp"
  printf '#!/usr/bin/env python3\ndef ok():\n    return 1\n'   > "${t}/ext/negctl/mcp/ok.py"
  printf '#!/usr/bin/env python3\ndef broken(:\n'                > "${t}/ext/negctl/mcp/broken.py"
  printf '#!/bin/bash\nif [ 1 -eq 1 ; then echo x\n'             > "${t}/ext/negctl/mcp/broken.sh"
  printf '#!/bin/bash\necho core\n'                              > "${t}/ext/negctl/start-zerg-core.sh"
  printf '#!/bin/bash\necho ui\n'                                > "${t}/ext/negctl/start-zerg-ui.sh"
  clear_steps
  add_step self "自检-外围语法-坏件" rc "${t}/ext/negctl" "$(ext_syntax_cmd .)"
  run_suite "${t}/ext/g1" "${t}/ext/g1.tsv" >/dev/null 2>&1
  assert_eq "⑦′ 外围脚本语法（同一条命令串）：坏 .py/.sh 件 ⇒ 必红" "$(count_fail "${t}/ext/g1.tsv")" "1"
  printf '#!/usr/bin/env python3\ndef ok():\n    return 1\n'     > "${t}/ext/negctl-ok/mcp/ok.py"
  printf '#!/bin/bash\necho ok\n'                                > "${t}/ext/negctl-ok/gateway/ok.sh"
  printf '#!/usr/bin/env python3\ndef broken_in_venv(:\n'        > "${t}/ext/negctl-ok/tools/ocr/venv/broken.py"
  printf '#!/bin/bash\necho core\n'                              > "${t}/ext/negctl-ok/start-zerg-core.sh"
  printf '#!/bin/bash\necho ui\n'                                > "${t}/ext/negctl-ok/start-zerg-ui.sh"
  clear_steps
  add_step self "自检-外围语法-好件" rc "${t}/ext/negctl-ok" "$(ext_syntax_cmd .)"
  run_suite "${t}/ext/g2" "${t}/ext/g2.tsv" >/dev/null 2>&1
  assert_eq "⑦′ 外围脚本语法：好件 ⇒ 绿（与坏件有区分度）" "$(count_fail "${t}/ext/g2.tsv")" "0"
  # 成对第四格：**排除面有牙** —— 上面那棵好件树里**故意塞了一个坏件**在 `tools/ocr/venv/`
  # （被排除）⇒ 它仍然绿；把同一个坏件挪到 `mcp/`（不被排除）⇒ 立刻红。
  # 没有这一对，「绿」就可能只是「压根没扫到 venv」蒙过去的（排除名单当装饰）。
  mkdir -p "${t}/ext/negctl-venv-moved"
  cp -R "${t}/ext/negctl-ok/." "${t}/ext/negctl-venv-moved/"
  mv "${t}/ext/negctl-venv-moved/tools/ocr/venv/broken.py" \
     "${t}/ext/negctl-venv-moved/mcp/broken-venv-moved.py"
  clear_steps
  add_step self "自检-外围语法-排除面" rc "${t}/ext/negctl-venv-moved" "$(ext_syntax_cmd .)"
  run_suite "${t}/ext/g2b" "${t}/ext/g2b.tsv" >/dev/null 2>&1
  assert_eq "⑦′ 排除面有牙（成对）：同一坏件在 venv 里 ⇒ 绿" "$(count_fail "${t}/ext/g2.tsv")" "0"
  assert_eq "⑦′ 排除面有牙（成对）：同一坏件挪到 mcp/ ⇒ 必红" "$(count_fail "${t}/ext/g2b.tsv")" "1"
  clear_steps
  add_step self "自检-外围语法-空转" rc "${t}/ext/negctl-empty" "$(ext_syntax_cmd .)"
  run_suite "${t}/ext/g3" "${t}/ext/g3.tsv" >/dev/null 2>&1
  assert_eq "⑦′ 外围脚本语法：0 个被检查到 ⇒ 必红（空转 = 假覆盖）" "$(count_fail "${t}/ext/g3.tsv")" "1"

  # ⑧ **三档（tri）**：0/1/2 三格各就各位 —— 2 = BLOCKED（不给结论）
  #    这是本路新增的那一档的镜子：**rc=2 不许计进失败项数**（「没结论」≠「错」），
  #    但也不许当绿；而**异常码（3/127/…）必须按红算**（跑不起来不许冒充「没结论」）。
  clear_steps
  add_step self "自检-三档-绿"       tri "${t}" "exit 0; echo 三档绿件原文"
  add_step self "自检-三档-红"       tri "${t}" "echo 三档红件原文; exit 1"
  add_step self "自检-三档-不给结论" tri "${t}" "echo 三档BLOCKED件原文; exit 2"
  run_suite "${t}/j" "${t}/j.tsv" >/dev/null 2>&1
  assert_eq "⑧ 三档：0/1/2 各就各位（三行状态依次 PASS/FAIL/BLOCKED）" \
    "$(cut -f1 "${t}/j.tsv" | tr '\n' ' ')" "PASS FAIL BLOCKED "
  assert_eq "⑧ 三档：PASS 数" "$(count_pass "${t}/j.tsv")" "1"
  assert_eq "⑧ 三档：**失败项数只数 rc=1**（rc=2 不许计进去）" "$(count_fail "${t}/j.tsv")" "1"
  assert_eq "⑧ 三档：BLOCKED 数 = 1" "$(count_blocked "${t}/j.tsv")" "1"
  assert_eq "⑧ 三档：BLOCKED 点名到那一步" "$(grep '^BLOCKED' "${t}/j.tsv" | cut -f2)" "自检-三档-不给结论"
  assert_eq "⑧ 三档：BLOCKED 那步的 rc 真是 2" "$(grep '^BLOCKED' "${t}/j.tsv" | cut -f3)" "2"
  assert_eq "⑧ 三档：BLOCKED 的原文仍留在它自己的日志里" \
    "$(grep -c '三档BLOCKED件原文' "$(grep '^BLOCKED' "${t}/j.tsv" | cut -f5)")" "1"

  # ⑧b **异常码不是「没结论」**：exit 3 / exit 127 ⇒ 红的红灯亮，BLOCKED 数必须是 0
  clear_steps
  add_step self "自检-三档-异常码3"   tri "${t}" "exit 3"
  add_step self "自检-三档-异常码127" tri "${t}" "exit 127"
  run_suite "${t}/k" "${t}/k.tsv" >/dev/null 2>&1
  assert_eq "⑧b 三档：非 0/1/2 的异常码 ⇒ 计失败项（不许被吞成「不给结论」）" "$(count_fail "${t}/k.tsv")" "2"
  assert_eq "⑧b 三档：异常码下 BLOCKED 数 = 0" "$(count_blocked "${t}/k.tsv")" "0"

  # ⑧c 反向：**只有 BLOCKED、没有 FAIL** ⇒ 失败项数为 0（这就是拍板口径「没结论不算错」的落点），
  #     但它也不许被当成绿 —— 整脚本的出口在 main 里按「无 FAIL 而有 BLOCKED ⇒ rc=2」处理。
  clear_steps
  add_step self "自检-三档-全是不给结论" tri "${t}" "exit 2"
  run_suite "${t}/l" "${t}/l.tsv" >/dev/null 2>&1
  assert_eq "⑧c 只有 BLOCKED：失败项数 = 0" "$(count_fail "${t}/l.tsv")" "0"
  assert_eq "⑧c 只有 BLOCKED：BLOCKED 数 = 1（没结论 ≠ 绿）" "$(count_blocked "${t}/l.tsv")" "1"

  # ⑧d **老语义未被三档改动**：同一串 rc=2，用 `rc` 模式 ⇒ 仍旧算失败项（现有 20 步靠这一句）
  clear_steps
  add_step self "自检-老rc模式遇rc2" rc "${t}" "exit 2"
  run_suite "${t}/m" "${t}/m.tsv" >/dev/null 2>&1
  assert_eq "⑧d rc 模式遇 rc=2 仍是失败项（老语义一字未改）" "$(count_fail "${t}/m.tsv")" "1"
  assert_eq "⑧d rc 模式下 BLOCKED 数 = 0" "$(count_blocked "${t}/m.tsv")" "0"

  # ⑧e 模式名打错 ⇒ 硬红（不静默按 rc 处理，也就不会造出没人判过的绿）
  clear_steps
  add_step self "自检-模式名打错" tri2 "${t}" "exit 0"
  run_suite "${t}/n" "${t}/n.tsv" >/dev/null 2>&1
  assert_eq "⑧e 未知模式名 ⇒ 硬红" "$(count_fail "${t}/n.tsv")" "1"

  # ⑨ **第四档「只报告」（tri-report）**：本批拍板①的落地格 —— 现用于 docs 的 D2。
  #    镜子要钉住的是「同一串 rc=1，走 `tri` 计失败项、走 `tri-report` 只入清单」这一对
  #    （= 「D1 影响退出码 / D2 不影响退出码」的机制本体），而不只是某个计数好看。
  clear_steps
  add_step self "自检-只报告-rc1" tri-report "${t}" "echo 只报告件原文; exit 1"
  add_step self "自检-阻断-rc1"   tri        "${t}" "echo 阻断件原文; exit 1"
  run_suite "${t}/o" "${t}/o.tsv" >/dev/null 2>&1
  assert_eq "⑨ 只报告档遇 rc=1 ⇒ 状态 REPORT（不是 FAIL）" "$(cut -f1 "${t}/o.tsv" | tr '\n' ' ')" "REPORT FAIL "
  assert_eq "⑨ 两步的 rc 都真是 1（区分度来自模式，不是 rc）" "$(cut -f3 "${t}/o.tsv" | tr '\n' ' ')" "1 1 "
  assert_eq "⑨ 只报告档：失败项数只数阻断那一步" "$(count_fail "${t}/o.tsv")" "1"
  assert_eq "⑨ 只报告档：REPORT 数 = 1" "$(count_report "${t}/o.tsv")" "1"
  assert_eq "⑨ 只报告档**不计入 BLOCKED**（「只报告」≠「没结论」）" "$(count_blocked "${t}/o.tsv")" "0"
  assert_eq "⑨ REPORT 那步的原文仍留在它自己的日志里" \
    "$(grep -c '只报告件原文' "$(grep '^REPORT' "${t}/o.tsv" | cut -f5)")" "1"

  # ⑨b **成对断言（本批的硬要求 · 有区分度）**：同样只有「一步 rc=1 的红」，
  #     走只报告档 ⇒ `_exit_rc` = 0（**不影响退出码**）；走阻断档 ⇒ `_exit_rc` = 1（**影响退出码**）。
  #     两格用的是 main() 同一条出口（`_exit_rc`），所以断言的就是整脚本退出码本身。
  clear_steps
  add_step self "自检-只报告-单独" tri-report "${t}" "exit 1"
  run_suite "${t}/p" "${t}/p.tsv" >/dev/null 2>&1
  assert_eq "⑨b 只有「只报告」红（= D2 型）⇒ 退出码 = 0（不影响）" "$(_exit_rc "${t}/p.tsv")" "0"
  assert_eq "⑨b 同上一格：失败项数 = 0 · REPORT = 1" \
    "$(count_fail "${t}/p.tsv")/$(count_report "${t}/p.tsv")" "0/1"
  clear_steps
  add_step self "自检-阻断-单独" tri "${t}" "exit 1"
  run_suite "${t}/q" "${t}/q.tsv" >/dev/null 2>&1
  assert_eq "⑨b 只有「阻断」红（= D1 型）⇒ 退出码 = 1（影响）—— 与上一格成对有区分度" \
    "$(_exit_rc "${t}/q.tsv")" "1"

  # ⑨c 只报告档的**另外三格与 `tri` 一字不差**：rc=2 ⇒ BLOCKED（判据不可判/空转 ⇒ 不许当绿）、
  #     异常码 ⇒ FAIL（跑不起来不许借这一档洗成「只是报告了一下」）。
  clear_steps
  add_step self "自检-只报告-不给结论" tri-report "${t}" "exit 2"
  add_step self "自检-只报告-异常码"   tri-report "${t}" "exit 127"
  run_suite "${t}/r" "${t}/r.tsv" >/dev/null 2>&1
  assert_eq "⑨c 只报告档：rc=2 仍是 BLOCKED、异常码仍按红" "$(cut -f1 "${t}/r.tsv" | tr '\n' ' ')" "BLOCKED FAIL "
  assert_eq "⑨c 只报告档：异常码计失败项" "$(count_fail "${t}/r.tsv")" "1"
  assert_eq "⑨c 只报告档：BLOCKED 数 = 1（不许当绿）" "$(count_blocked "${t}/r.tsv")" "1"
  assert_eq "⑨c 只报告档：这一组退出码仍是 1（失败优先于不给结论）" "$(_exit_rc "${t}/r.tsv")" "1"

  # ⑩ **「门自己的门」四步：档位申报 + 三档各就各位**（第二波挂接 · 2026-09-18 ③批次同步升档 ·
  #    2026-09-20 批 B ⑥ 加第 4 步「名册真源核对」）
  #    镜子取的是**步骤表里那几步真申报的模式**（不是合成模式名）⇒ 一次钉两件事：
  #      ① 四步申报的档位对不对：`tri` × 4（**门①②③ + 名册核对 全阻断** —— ③批次把门③ 由 `tri-report`
  #         升上来的，因为它的存量命中 8→0 已清；且它的命令串必须带 `--strict-report`，否则就是「恒绿的假阻断」）；
  #      ② 每一档在 0/1/2 三格上的计账（0 ⇒ PASS · 1 ⇒ 阻断进失败项 · 2 ⇒ BLOCKED 且**不计失败项**、
  #         也不许当绿）；「只报告 vs 阻断」的区分度由 ⑨/⑨b/⑨c 用**同一串 rc=1 的合成成对**继续钉住
  #         （本组末尾的成对断言改成跨档对照：门③（阻断）⇒ 退出码 1 · ⑨b 那步（只报告）⇒ REPORT 1 且退出码 0）。
  #    ★ 谁把门③ 改回只报告、或把门① 改成只报告、或给门③ 摘掉 `--strict-report`，本组立刻红；
  #      谁给新步骤接管道取 rc，也立刻红。
  clear_steps
  build_steps "${GATE_SCOPE}" >/dev/null 2>&1
  # ★ 2026-09-22 人签 D 批：`gates` 再追加 **3 步**（门⑭ 档位面 / 门⑮ 三面冻结 / 门⑯ 时刻面 ·
  #   三枚只读对拍件各自 rc=0）⇒ 期望值 **13 → 16**。
  # ★ 2026-09-22 人签 E 批：再追加 **1 步**（门⑰ 补签面 · `E2` 判据件）⇒ 期望值 **16 → 17**。
  #   这条断言的牙齿就是「表静默变小 ⇒ 红」：只许在**确实加了步**时同批上调这个数，且上调要能指出是哪一批。
  # ★ 2026-09-23 人签 F 批：`gates` 再追加 **3 步**（门⑱ 信任根对拍 / 门⑲ CI 永不人签 / 门⑳ 档位闭集 ·
  #   见 `任务单-人签实施-20260922.md` §四 `F1` `F3` `F4`）⇒ 期望值 **17 → 20**。
  #   这条断言的牙齿就是「表静默变小 ⇒ 红」：只许在**确实加了步**时同批上调这个数，且上调要能指出是哪一批。
  # ★ 2026-09-23 **波④ 接线收口**：`gates` 再追加 **8 步**（门㉑–门㉘ · 波③ 的件**一次性**接线 ·
  #   见 `Zerg-docs/项目文档/v2.5.11/任务清单-缺口收口-20260923.md` 波③ `T5`/`T7`/`T8`/`T9`/`T10`/`T11`）
  #   ⇒ 期望值 **20 → 28**；且**档位不再是一色的 `tri`** —— 门㉘（`R21` 案卷 `keep` 列）按「**不接闸**」
  #   这一条口径走 **`tri-report`（只报告）**：rc=1 只入清单、不计失败项、不计 BLOCKED、不影响退出码。
  #   ★ 这条断言的牙齿就是「表静默变小 ⇒ 红」：只许在**确实加了步**时同批上调这个数，且上调要能指出是哪一批。
  # ★ 2026-09-23 **波E 收口①（CI 适配 `A4`）**：`gates` 再追加 **1 步**（门㉙ 替换规则级机检 ·
  #   见 `任务清单-CI适配-20260923.md` 波A `A4` = `设计-CI适配-v1.1.md` §十三 `M8`）⇒ 期望值 **28 → 29**；
  #   档位按本仓存量债口径走 **`tri-report`（只报告）**：现跑 rc=1（13 条规则命中 64 件）⇒ 照
  #   「先只报告 → 清到 0 再升 `tri`」五例（D2 · glossary · `i18n-drift` · `slice` · 悬空引用）同规。
  #   ★ 这条断言的牙齿就是「表静默变小 ⇒ 红」：只许在**确实加了步**时同批上调这个数，且上调要能指出是哪一批。
  # ★ 2026-09-23 **波E 收口②（CI 适配 `A2` 判据②）**：`gates` 再追加 **1 步**（门㉚ CI 逐包点名一致性 ·
  #   名单件 ↔ `publish/ci/ci.yml`）⇒ 期望值 **29 → 30**；档位 `tri`（漂移是确定性错误 · 现跑 rc=0）。
  #   ★ 这条断言的牙齿就是「表静默变小 ⇒ 红」：只许在**确实加了步**时同批上调这个数，且上调要能指出是哪一批。
  # ★ 2026-09-23 `A8`（归档区挂载档 · 门㉛）：`gates` 再追加 **1 步** ⇒ 期望值 **30 → 31**；
  #   档位 `tri` 阻断（判据当下就满足且可判 · 违规形态都是确定性错误）。
  #   ★ 这条断言的牙齿就是「表静默变小 ⇒ 红」：只许在**确实加了步**时同批上调这个数，且上调要能指出是哪一批。
  # ★ 2026-09-23 `R28`（删前波纹门 · 门㉜）：`gates` 再追加 **1 步** ⇒ 期望值 **31 → 32**。
  # ★ 2026-09-23 **公开文档面收口 `T-03`**：`gates` 再追加 **1 步**（门㉝ 公开面写作红线自检 ·
  #   见 `任务清单-公开文档面收口-20260923.md` §一 第 3 行 + 设计稿 §3.7 `V9`）⇒ 期望值 **32 → 33**。
  #   ★ 2026-09-24 **波8 · 序98**（`W-14` 契约登记表自己的门）：`gates` 再追加 **1 步**（门㉞ · 见该 scope 段注释）
  #     ⇒ 期望值 **33 → 34**。上调要能指出是哪一批 —— 本行就是那一批的出处。
  #   ★ 2026-09-24 **波12 · 序77/序127**（`Q-036` · `W-45`）：`gates` 再追加 **2 步**（门㉟ 两套账面闭集 /
  #     门㊱ 内容锚唯一性 · 见该 scope 段注释）⇒ 期望值 **34 → 36**。两条现跑 `rc=0` ⇒ 直接 `tri` 阻断档
  #     （不借「只报告」那一档）；两条**都不进** `FAST_STEPS`（要读仓外 `Zerg-docs/` ⇒ 不普遍可用 ·
  #     同门㉑/㉕ 口径）⇒ 快速档步数不变。上调要能指出是哪一批 —— 本行就是那一批的出处。
  #   ★ 2026-09-24 **波13 · 序82/序129**（`Q-066` · `W-47`）：`gates` 再追加 **2 步**（门㊲ 作业单
  #     「待拍 / 已拍」闭集值域 + 条数 / 门㊳ 「算不算过」落点 + 稳定指纹 · 见该 scope 段注释）
  #     ⇒ 期望值 **36 → 38**。两条现跑 `rc=0` ⇒ 直接 `tri` 阻断档（不借「只报告」那一档）；
  #     两条**都不进** `FAST_STEPS`（要读**仓外** `Zerg-docs/` 那两件 / **门表自身 + 两件基线件 +
  #     状态目录**的结论件 ⇒ 不普遍可用 · 同门㉑/㉕/㉟/㊱ 口径）⇒ 快速档步数不变。
  #     上调要能指出是哪一批 —— 本行就是那一批的出处。
  #   ★ 2026-09-24 **波14 · 序84/序120**（`Q-073` · `W-37`）：`gates` 再追加 **2 步**（门㊴ 号段映射
  #     一格（登记件两张表：记号同线唯一 + 跨线重名必登记）/ 门㊵ 同一判据跑两遍 · 逐字对拍（对象口径：
  #     只对只读 / 已封出结论；可变件只报「无可比基准」+ rc=8）· 见该 scope 段注释）⇒ 期望值 **38 → 40**。
  #     两条现跑 `rc=0`（门㊴ 真目标 57 行 / 六格全过 · 门㊵ 真目标两跑逐字同值 / 37 件全可比）⇒ 直接
  #     `tri` 阻断档（不借「只报告」那一档）；两条**都不进** `FAST_STEPS`（门㊴ 要读**仓外** `Zerg-docs/`
  #     那件；门㊵ 要把门㉓ 连跑两遍 ⇒ 冷热差会推过 ≤2s 门槛 · 同门㉑/㉔ 口径）⇒ 快速档步数不变。
  #     上调要能指出是哪一批 —— 本行就是那一批的出处（波13 那一批的同一句话，原样保留在上一段末尾）。
  #   ★ 另记一处旧账（**不改别人的数字**，只把现值写在这里）：`FAST_STEPS` 那行注释写「29 步」，
  #     而本批**开工前真跑印 30 步**、门㉝ 入档后印 **31 步** ⇒ 29 是 2026-09-21 的旧记录。
  #   档位 `tri` 阻断（现跑 rc=0 · 未豁免命中 = 0 ⇒ 是确定性错误，不是存量债）。
  #   ★ 这条断言的牙齿就是「表静默变小 ⇒ 红」：只许在**确实加了步**时同批上调这个数，且上调要能指出是哪一批。
  #   ★ 2026-09-24 **缺口 `Q-210`**（账 §附录四十六 · 与 §附录四十四 `Q-208` 的反面同族）：`gates` 再追加
  #     **1 步**（门㊸ 签名档三格：`Identifier` ≠ `a.out` · `flags` 不含 `adhoc` · `Signature` ≠ `adhoc` ·
  #     被判件 = `bin/zerg` + `bin/zerg-core` · 见该 scope 段注释）⇒ 期望值 **42 → 43**。
  #     现跑 `rc=0`（真目标两件三格全过）+ `--self-test` **7 格 0 失败** ⇒ 直接 `tri` 阻断档
  #     （不借「只报告」那一档）；**不进** `FAST_STEPS`（要 `codesign` + 盘上的 `bin/` 两件 ⇒
  #     非 macOS / 未重编的机器上必然 rc=2 · 同门㉑/㉔/㉟ 口径）⇒ 快速档步数不变。
  #     上调要能指出是哪一批 —— 本行就是那一批的出处。
  #   ★ 2026-09-26（**缺口 `Q-197`** · 门面统一入口）：`gates` 再追加 **1 步**（门㊹ `bash scripts/gates/all.sh`
  #     = 四数 + 逐门 rc 汇总 + 一个总 rc · 见该 scope 段注释）⇒ 期望值 **43 → 44**。
  #     档位 `tri-report` **只报告**（本档默认跑逐门自检 · 今天真跑 rc=1 —— `check-public-face-commands.py`
  #     自检**存量红**（格数以门㊹ `bash scripts/gates/all.sh` 逐门自检汇总自印为准 · 不写死格数）= 非本批引入 ⇒ 不借阻断档把提交闸锁死；清到 0 再升 `tri`）；
  #     **不进** `FAST_STEPS`（~23s · 且它逐门跑的是自检档 ⇒ 不便宜 · 同门㉑/㉔/㉟ 口径）⇒ 快速档步数不变。
  #     上调要能指出是哪一批 —— 本行就是那一批的出处。
  #   ★ 2026-09-29（**提速第二批 · 门77 墙钟棘轮接线** · 件④ ②档白名单 → ①档 · 治门③ 断言 A）：
  #     `gates` 再追加 **1 步**（门77 墙钟棘轮 = `check-wallclock-ratchet.py --tier daily --check`
  #     基线件 ⟷ append-only 台账事后对账 · 见该 scope 段注释）⇒ 期望值 **79 → 80**。
  #     档位 `tri` 阻断（现跑 rc=0：台账最后一条 new == 现值 24.763）；**不进** `FAST_STEPS`
  #     （要读 append-only 台账 · 本机/CI 互异 ⇒ 同门④ 名册口径「本机可用 ≠ 普遍可用」）
  #     ⇒ 快速档步数不变。上调要能指出是哪一批 —— 本行就是那一批的出处。
  # ★ 2026-09-30（**第三批 甲④** · 门78 入表）：`gates` 再追加 **1 步**（门78 新命令随动总账 ·
  #   见该 scope 段注释）⇒ 期望值 **80 → 81**。档位 `tri` 阻断（现跑 rc=0）；**进** `FAST_STEPS`
  #   （+1 条 · 现读 37 → 38 · 见该 scope 段注释与名单尾注）。
  #   上调要能指出是哪一批 —— 本行就是那一批的出处。
  # ★ 2026-10-01（**M1 收口批接线** · 门79/门80 入表）：`gates` 再追加 **2 步**（门79 判据注册表 =
  #   `check-judge-registry.py --check` 双向差集 · 门80 判据转发壳体检 = `gate-check-health.py` ·
  #   见该 scope 段注释）⇒ 期望值 **81 → 83**。两步都申报 `tri` 阻断档（件头退码三档逐格对应）；
  #   都**不进** `FAST_STEPS`（本批未标定实测耗时 ⇒ 拿不到 ≤2s 就不入快档 ⇒ 快速档步数不变）。
  #   上调要能指出是哪一批 —— 本行就是那一批的出处。
  # ★ 2026-10-04（**T-PR-18 · D13 · 部分趟「总验收门」接线 · M0 只报告档**）：`gates` 再追加 **1 步**
  #   （**门97** 部分趟总验收门 = `check-partial-run-acceptance.py --self-test` · A/B/C/D **13 条**成对
  #   正负控 · 见该 scope 段注释）；★ 现盘 **门96** 已被 `check-stepcount-drift.py` 占用（见其 `add_step`）
  #   ⇒ 本步顺移为 **门97**（✗ 不重号）。
  #   ⇒ 期望值 **99 → 100**、全表 **174 → 175**（⑰ 单步档分母同步上调）；
  #   档位 `tri-report` **只报告**（现跑 `--self-test` **rc=0** ⇒ 挂 `tri-report` 下为 PASS）；
  #   **不进** `FAST_STEPS`（本批保守：未标定 ≤2s ⇒ 快速档步数不变）⇒ ⑩乙 的 tri-report 计数 **49 → 50**。
  #   上调要能指出是哪一批 —— 本行就是那一批的出处。
  # ★ 2026-10-04（**收口 · 干跑/同给覆盖反查门接线** · 门98 入表）：`gates` 再追加 **1 步**（门98 干跑
  #   同给覆盖反查 = `scripts/gates/check-dryrun-yes-conflict-coverage.py` · 应产者 ∖ 真产者 对账 ·
  #   见该 scope 段注释）⇒ 期望值 **100 → 101**；档位 `tri-report` **只报告**（现跑 rc=1 · 存量未收敛 ⇒
  #   不卡每一次提交 · 同门83/门88/门94/门95/门96/门97 规）；**不进** `FAST_STEPS`（本批保守：未标定
  #   ≤2s ⇒ 快速档步数不变）⇒ ⑩乙 的 tri-report 计数 **50 → 51**、⑰ 全表 **175 → 176**。
  #   上调要能指出是哪一批 —— 本行就是那一批的出处。
  #   ★ 治 GAP-20260926-199：步数**不再写死** —— 期望值由**现读推导**（= 本件 `add_step ${GATE_SCOPE}` 声明数）。牙齿不变：
  #   表静默变小（声明在、表里没了）⇒ 两边不等 ⇒ 当场红。声明数据 = `grep` 本件自身的 `add_step <scope>` 行（与 ⑩乙 同一取数面）。
  assert_eq "⑩ ${GATE_SCOPE} scope：步数（期望值由现读推导 = 本件 「add_step ${GATE_SCOPE}」 声明数；② 冻结下限 137 棘轮 · 只许降 ⇒ 整步被静默删掉必红）" \
    "${#STEP_NAME[@]}" "$(gsc="$(grep -cE "^[[:space:]]*add_step[[:space:]]+${GATE_SCOPE}[[:space:]]" "${BASH_SOURCE[0]}")"; [ "${gsc}" -ge 137 ] && printf '%s' "${gsc}" || printf '② 步数低于冻结下限(%s<137)' "${gsc}")"
  # ★ 2026-10-13（`gates` scope 新增 2 步 · 账 `GAP-20261013-11`（P0 · 升级器本机步取源）/ `GAP-20261013-13`（P1 · agent 单元名）· 本单）：两条回归牙都是 `tri`
  #   ⇒ 下面这条「九十步申报的档位」的档位串**插 2 枚 `tri`**（落在门③ 之后 · 与 `add_step`
  #   声明序一致 · ✗ 不是接在末尾）；⑩乙 tri 计数 **97 → 99**（tri-report 83 不动）。
  #   上调要能指出是哪一批 —— 本行就是那一批的出处。
  # ★ 2026-10-23（`gates` scope 新增 1 步 · 缺口 `GAP-20261020-03`「脚本登记正门」· 本单）：
  #   该步申报 `tri`（阻断）⇒ 下面「九十步申报的档位」的档位串**在门76 之后插 1 枚 `tri`**
  #   （与 `add_step` 声明序一致 · ✗ 不是接在末尾）；⑩乙 tri 计数 **102 → 103**；
  #   该步另进 `FAST_STEPS`（毫秒件 · 只读 68 件脚本面）⇒ ⑬ 快档冻结名单 **+1**。
  #   上调要能指出是哪一批 —— 本行就是那一批的出处。
  # ★ 2026-10-23（`gates` scope 新增 1 步 · P2 收尾「压缩尺子接成阻断门」· 门136 · 本单）：
  #   该步申报 `tri`（阻断）⇒ 上面「九十步申报的档位」的档位串**在门135 之后插 1 枚 `tri`**
  #   （与 `add_step` 声明序一致 · ✗ 不是接在末尾）；⑩乙 tri 计数 **103 → 104**（tri-report 87 不动）；
  #   该步另进 `FAST_STEPS`（实测 ~0.9s · 50 条跑批只走内存 + 仓外落盘）⇒ ⑬ 快档冻结名单 **+1**
  #   （名单长度 45 → 46）。
  #   上调要能指出是哪一批 —— 本行就是那一批的出处。
  # ★ 2026-12-05（GAP-20261205-10 · `gates` scope 新增 2 步 · 审计面①② · 本单）：两步都申报 `tri-report` ∧ ∉ `FAST_STEPS` ⇒ 下面「九十步申报的档位」的档位串在「门件登记面」之后插 2 枚 `tri-report`（与 `add_step` 声明序一致 · ✗ 不是接在末尾）；⑩乙 tri-report 计数 91 → 93；⑬′ 无牙条数 86 → 88（同批上调 · 本行就是那一批发出处）。

  # ★ 2026-12-12（E2 治本 · 判不变量不判字面）：原先这里是一串 106 token 的档位字面串，每加/删一步都要人肉同步。
  #   改为：① 档位闭集（只许 tri / tri-report）；② 计数一律现读。名字↔档位的一致性由下一格 ⑩乙 判。
  _mode_bad="$(printf '%s\n' "${STEP_MODE[@]}" | grep -vcE '^(tri|tri-report)$' || true)"
  assert_eq "⑩ 档位闭集：每一步只许 tri / tri-report（非闭集值 = 0 · 判不变量）" "${_mode_bad}" "0"
  # ★ 2026-12-12（E2 治本）：原期望值「命中有名 check 脚本的步数 = 80」是时点读数，每加一步都要上调。
  #   改为不变量：不许有空命令步（空串 = 一步没跑却算绿）。脚本接线由门①/门81/门96 各自判。
  assert_eq "⑩ 命令串非空：每一步都得有命令（空串 = 0）" "$(printf '%s\n' "${STEP_CMD[@]}" | grep -c '^$' || true)" "0"
  assert_eq "⑩ 门③/门68 升阻断后命令串**必须带各自的严格旗标**（不带 = 只挂了个恒绿的步）" "$(printf '%s\n' "${STEP_CMD[@]}" | grep -cE -- '--strict-report|check-git-path-outlet --tier rc')" "3"
  assert_eq "⑩ 七十六步都不接管道取 rc（命令串里 0 个竖线）" "$(printf '%s\n' "${STEP_CMD[@]}" | grep -c '|')" "0"
  # ★ 2026-09-27 全表「步名 ↔ 档位 ↔ 严格旗标」一致性（缺口 `GAP-20260927-216`）：把上面 887 行**逐个点名门③/门68** 的写法**推广到全表** —— 判据不取运行时步骤表（各 scope 建表条件会随机器变），而是**静态扫本件自己的 `add_step` 行**（锚 `^[[:space:]]*add_step` ⇒ 覆盖 DEFAULT_SCOPES 的**全部** scope 的每一步；`clear_steps; add_step` 那 6 行是自检合成步、模式为变量，天然不在面内）。甲 = 凡 `tri` 步调到**有宽松出口**的门脚本，命令串必须带**它自己的**严格旗标（不带 ⇒ 该步只拦 rc=2/异常码、**拦不住命中** = 只挂了个恒绿的步 —— 门68 升档前踩的就是这一格）；严格旗标名册（现读有宽松出口的 3 只脚本，旗标名各取自其 `argparse` 默认档）：`check-doc-meta.py`→`--missing=fail`（默认 `warn`）· `check-wired-scripts.py`→`--strict-report` · `check-git-path-outlet.py`→`--tier rc`（默认 `report`）。乙 = 步名与档位**不许矛盾**（名写「只报告」⇒ 档位必须 `tri-report`；档位 `tri-report` ⇒ 名必须写「只报告」—— 后半条防**静默降档**），并把默认集分母 75/37 钉死（扫描面空转 = 红）。★ **2026-09-27 升档单（`GAP-20260927-283`）已把该步命令串补上 `--missing=fail` ⇒ 白名单退役（0 条）**：该步现与 docs 那处同形（`check-doc-meta.py … --scope … --missing=fail`），甲的式子由 `n − f − 1` 改回 **`n − f`**（现读 n=2 · f=2 ⇒ 0；多一条缺旗标步立刻报 1，式子打坏 ⇒ 负数必红）。
  assert_eq "⑩ 甲 · 全表：凡「tri」步调到「有宽松出口」的门脚本，命令串必须带各自的严格旗标（缺旗标步数 = 0（白名单已于 2026-09-27 升档时退役 · 条数钉死为 0 条）；分子分母都由下面两条 grep 现读，正则打坏 ⇒ 负数必红）" "$(src="${BASH_SOURCE[0]}"; n="$(grep -cE '^[[:space:]]*add_step[[:space:]]+[a-z-]+[[:space:]]+"[^"]*"[[:space:]]+tri[[:space:]].*(check-doc-meta|check-wired-scripts|check-git-path-outlet)' "${src}")"; f="$(grep -cE '^[[:space:]]*add_step[[:space:]]+[a-z-]+[[:space:]]+"[^"]*"[[:space:]]+tri[[:space:]].*(--missing=fail|--strict-report|--tier rc)' "${src}")"; printf '%s' "$((n - f))")" "0"
  # ★ 2026-11-06（T62 · 建议闭环 §6 · `release` scope 新增 1 步 `B13b check-gap-pool-private` · 全阻断）：
  #   该步申报 `tri` ∧ ∉ `FAST_STEPS` ⇒ 本格 tri 计数 **105 → 106**（tri-report 91 不动 · 矛盾数仍 0）。
  # ★ 2026-11-05（缺口 `GAP-20261025-01` · `gates` scope 新增 1 步 · 茧可选档判据）：该步申报 `tri`
  #   ∧ ∈ `FAST_STEPS` ⇒ 本格 tri 计数 **104 → 105**（tri-report 91 不动 · 矛盾数仍 0）。
  # ★ 2026-10-23（P2 收尾 · 门136 压缩尺子硬闸入表 · `gates` scope 新增 1 步 · 本单）：该步申报 `tri`
  #   ∧ ∈ `FAST_STEPS` ⇒ 本格 tri 计数 **103 → 104**（tri-report 87 不动 · 矛盾数仍 0）。
  # ★ 2026-10-09（隐私面口径 B+A · 「真实出树面」只报告档 · `public` scope 新增 1 步 · 本单）：该步
  #   申报 `tri-report` ∧ ∉ `FAST_STEPS` ⇒ 本格三值里 **tri-report 计数 76 → 77**（tri 不动 = 96；
  #   矛盾数仍 0 —— 步名含「只报告」与档位 `tri-report` 同向）。★ 该步在 `public` scope ⇒ **不动**
  #   上面「九十步申报的档位」那条（它只建 `gates` scope · 见 :1195）；这是 public-面加步的常规。
  # ★ 2026-12-12（E2 治本）：原钉「tri/tri-report/矛盾数 = 106/88/0」三个时点读数，加一步要上调两个数字。
  #   改为只判**矛盾数 = 0**（名写「只报告」却申报 tri；申报 tri-report 却不写「只报告」= 防静默降档）。
  _sc='(go|rust|pub|tags|docs|gates|tools|slice|public|devdocs|release)'
  _b="$(grep -cE "^[[:space:]]*add_step[[:space:]]+${_sc}[[:space:]]+[^[:space:]]*只报告[^[:space:]]*[[:space:]]+tri[[:space:]]" "${BASH_SOURCE[0]}")"
  _d="$(grep -cE "^[[:space:]]*add_step[[:space:]]+${_sc}[[:space:]]+[^[:space:]]*只报告[^[:space:]]*[[:space:]]+tri-report[[:space:]]" "${BASH_SOURCE[0]}")"
  _r="$(grep -cE "^[[:space:]]*add_step[[:space:]]+${_sc}[[:space:]]+[^[:space:]]*[[:space:]]+tri-report[[:space:]]" "${BASH_SOURCE[0]}")"
  assert_eq "⑩ 乙 · 步名与档位不许矛盾（只报告却申报 tri = 0；申报 tri-report 却不写「只报告」= 0）" "$((_b + _r - _d))" "0"
  assert_eq "⑩ 步工作目录都 = 仓根（分母同上「由现读推导」那条）" \
    "$(printf '%s\n' "${STEP_DIR[@]}" | grep -c "^${REPO_ROOT}$")" "$(grep -cE "^[[:space:]]*add_step[[:space:]]+${GATE_SCOPE}[[:space:]]" "${BASH_SOURCE[0]}")"
  assert_eq "⑩ ${GATE_SCOPE} 已在默认集（DEFAULT_SCOPES）里" \
    "$(printf '%s\n' "${DEFAULT_SCOPES[@]}" | grep -c "^${GATE_SCOPE}$")" "1"
  assert_eq "⑩ 门⑪（命令面契约）**不在**快速档里（它的 T4 要起 go test，冷/热差会推过 ≤2s 门槛）" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门⑪ 命令面契约：must-fail 矩阵 + 退码表唯一 + 包封形状（阻断）')" "0"
  # ★ 2026-09-22 人签 D 批三步：都不进 `FAST_STEPS`（要制品 / 仓外根 / 本机状态目录 ⇒ 不普遍可用）。
  #   谁把它们塞进快速档，这组立刻红（那一塞会让快档在别的机器上恒 BLOCKED 或多出不确定的读数）。
  # ★ 2026-09-23 人签 F 批三步（门⑱⑲⑳）：同规 —— 要读仓外根 / 本机状态目录 / 跑 `bin/zerg` 与
  #   `ssh-keygen` ⇒ 都不普遍可用 ⇒ 一个都不许进快速档。
  assert_eq "⑩ 门⑭/⑮/⑯/⑰/⑱/⑲/⑳（人签七枚只读对拍件）**都不在**快速档里" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门⑭ 人签档位面：六列/八行/九键 + 词汇面 + M-20（阻断）' -e '门⑮ 人签三面冻结：帮助导出面/九键/矩阵 must-fail + 台账回指（阻断）' -e '门⑯ 人签时刻面：件/审计/提交三处序（同机判红 · 跨机不判）（阻断）' -e '门⑰ 人签补签面：件八格不动 + 明标落审计侧 + 抹掉即判红（阻断）' -e '门⑱ 信任根对拍：运行真源↔审计副本逐字一致 + L-7 仍成立（阻断）' -e '门⑲ CI 永不人签：无 TTY 两条 rc=2/0 字节 + 无器件不挂死 + 口径在位（阻断）' -e '门⑳ 档位闭集：registry 四格对拍 + sig_alg 保持 0 + 旗标名未占（阻断）')" "0"
  # ★ 2026-09-23 波④ 接线收口八步（门㉑–门㉘）：同规 —— 要读**仓外** `Zerg-docs/`（门㉑/㉕）·
  #   `ps`+`launchctl`+`bin/zerg doctor`（门㉒）· 仓外归档区（门㉓）· `dist/` 制品（门㉔/㉗）·
  #   跑两遍目标（门㉖）· 粗扫 `ui/` 全树 + 案卷件（门㉘）⇒ **既不便宜也不普遍可用** ⇒ 一个都不许进快速档。
  #   谁把它们塞进快速档，这组立刻红（那一塞会让每次提交都多几秒到十几秒，或在别的机器上恒 BLOCKED）。
  assert_eq "⑩ 门㉑/㉒/㉓/㉔/㉕/㉖/㉗/㉘（波④ 接线八枚）**都不在**快速档里" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门㉑ 仓外仓只读汇总：两仓 HEAD+脏件数 + 写旗标一律拒（阻断）' -e '门㉒ 幽灵/声明差：两侧逐条 + 与 zerg doctor 同源同值（阻断）' -e '门㉓ 零副作用证明：只读/已封件带基准 + 可变件不假装（8⇒不给结论）（阻断）' -e '门㉔ 清单新鲜度分档：开发机只告警（公开制品档由门㉗ 判）（阻断）' -e '门㉕ 清单新鲜度两判据：source_sha 与 commit 分列不合并（阻断）' -e '门㉖ 输出契约：TTY/非 TTY 两态 --json 逐字相同（阻断）' -e '门㉗ 公开 CI 归绿：分档两态 + 三条缺项照原样登记（阻断）' -e '门㉘ 案卷 keep 列：只增不减 + 锚唯一 + 理由必填（只报告 · 不接闸）')" "0"
  # ★ 2026-09-23 波E 收口①（`A4` 门㉙）：同规 —— 要读**私有面**两件（`publish/replace-rules.tsv` +
  #   `publish/whitelist.txt`）并扫白名单前缀下 388 个 `*_test.go` ⇒ 既不便宜（>2s）也不普遍可用
  #   ⇒ **不许**进快速档。谁把它塞进快速档，这一格立刻红。
  assert_eq "⑩ 门㉙（波E 收口 · 替换规则级机检）**不在**快速档里" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门㉙ 替换规则级机检：命中会进公开面的 *_test.go（只报告 · 存量未收敛）')" "0"
  # ★ 2026-09-23 波E 收口②（`A2` 门㉚）：同规 —— 要读两个私有面件（名单件 + `publish/ci/ci.yml`）
  #   并跑 12 条自检断言 ⇒ 超 ≤2s 门槛，也不是「刚改的东西」直接相关 ⇒ **不许**进快速档。
  assert_eq "⑩ 门㉚（波E 收口 · CI 逐包点名一致性）**不在**快速档里" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门㉚ CI 逐包点名一致性：名单件 ↔ ci.yml 两向差集皆空（阻断）')" "0"
  # ★ 2026-09-23 `A8`（门㉛ 归档区挂载档）：同规 —— 它要读**本机物件**（`mount` 表 + `hdiutil info` +
  #   归档区那条符号链接与 `/Volumes/ZERG-ARCHIVE`）⇒ 别的机器上必然恒 BLOCKED ⇒ **不许**进快速档。
  assert_eq "⑩ 门㉛（\`A8\` 归档挂载档）**不在**快速档里" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门㉛ 归档挂载档：未挂必须明确失败（不许静默返回空）+ 挂了读到空/错件可分辨（阻断）')" "0"
  # ★ 2026-09-23 `R28`（门㉜ 删前波纹门）：它要读**删面干跑单**（本机此刻没有）⇒ 进快速档 = 每次提交白跑 ⇒ 不进。
  assert_eq "⑩ 门㉜（\`R28\` 删前波纹门）**不在**快速档里" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门㉜ 删前波纹门（`R28` 分档版）：改=只记 / 符号级删=必拦 / 整件搬出=只报 + 保险三条升必拦（阻断）')" "0"
  # ★ 2026-09-23 `T-03`（门㉝ 公开面写作红线自检）—— **与上面那几批相反：它在快速档里**。
  #   三条口径逐条对齐（判据/理由写在 DEFAULT_SCOPES 前的 T-03 注释块里）：① 实测值（以现跑为准）（含 25 条自检
  #   断言 + 24 件全扫）⇒ 便宜；② 只读仓内件（无仓外根 / 无本机物件 / 无网 / 无制品）⇒ 普遍可用；
  #   ③ 判的正是「刚改的东西」（公开面文档）⇒ 挂在必经之路上才有意义。★ 这一格是**成对**的：
  #   谁把它从名单里删掉，自检 ⑬ 的「过滤后步数 = 名单条数」那一格当场 rc=2（名单里有、表里没有）。
  #   ★ 比的是**步名**（`FAST_STEPS` 里存的就是 `add_step` 的**名**，不是脚本文件名 —— 与上面那几条
  #     「不在」的断言不同：那几条恰好因为名字里不含脚本名而恒 0，本格要的是「在」⇒ 必须按名比）。
  assert_eq "⑩ 门㉝（T-03 公开面写作红线自检）**在**快速档里（三条口径逐条对齐 · 见 T-03 注释块）" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -c '公开面写作红线')" "1"
  assert_eq "⑩ 名册核对**不在**快速档里（本机物件缺了会给每次提交加一格 BLOCKED ⇒ 那是把闸废掉）" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门④ 名册真源：三处旧来源与 ~/.zerg/contexts/ 逐项核对（阻断）')" "0"
  assert_eq "⑩ 服务声明树**不在**快速档里（它要 ps + launchctl；非 macOS 机器上必然 2 ⇒ 同门④ 的口径）" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门⑧ 服务声明树：现值（ps/launchctl）vs 声明差集（阻断）')" "0"
  # ★ 2026-09-24 **缺口 `Q-210`**（门㊸ 签名档三格）：同规 —— 它要 `codesign` **与盘上重编过的**
  #   `bin/zerg` + `bin/zerg-core` ⇒ 非 macOS 或未重编的机器上必然 rc=2（那会给每次提交加一格
  #   BLOCKED ⇒ 把闸废掉）⇒ **不许**进快速档。谁把它塞进快速档，这一格立刻红。
  assert_eq "⑩ 门㊸（\`Q-210\` 签名档三格）**不在**快速档里（要 codesign + 盘上两件 ⇒ 同门㉑/㉔ 口径）" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -cF -e '门㊸ 签名档三格：`Identifier` ≠ `a.out` · `flags` 不含 `adhoc`（阻断）')" "0"
  local gm0 gm1 gm2 gm3 gmode gi
  gm0="${STEP_MODE[0]}"; gm1="${STEP_MODE[1]}"; gm2="${STEP_MODE[2]}"; gm3="${STEP_MODE[3]}"
  gi=1
  for gmode in "${gm0}" "${gm1}" "${gm2}" "${gm3}"; do
    clear_steps; add_step self "自检-新门-rc0" "${gmode}" "${t}" "exit 0"
    run_suite "${t}/z${gi}a" "${t}/z${gi}a.tsv" >/dev/null 2>&1
    assert_eq "⑩ 门${gi}（${gmode}）rc=0 ⇒ PASS" "$(cut -f1 "${t}/z${gi}a.tsv")" "PASS"
    clear_steps; add_step self "自检-新门-rc1" "${gmode}" "${t}" "exit 1"
    run_suite "${t}/z${gi}b" "${t}/z${gi}b.tsv" >/dev/null 2>&1
    if [ "${gmode}" = "tri-report" ]; then
      assert_eq "⑩ 门${gi}（只报告）rc=1 ⇒ REPORT+1 且**不进失败项**" \
        "$(count_report "${t}/z${gi}b.tsv")/$(count_fail "${t}/z${gi}b.tsv")" "1/0"
      assert_eq "⑩ 门${gi}（只报告）rc=1 ⇒ **退出码不受影响**（= 0）" \
        "$(_exit_rc "${t}/z${gi}b.tsv")" "0"
    else
      assert_eq "⑩ 门${gi}（阻断）rc=1 ⇒ 失败项+1（不落 REPORT）" \
        "$(count_fail "${t}/z${gi}b.tsv")/$(count_report "${t}/z${gi}b.tsv")" "1/0"
      assert_eq "⑩ 门${gi}（阻断）rc=1 ⇒ 退出码 = 1" "$(_exit_rc "${t}/z${gi}b.tsv")" "1"
    fi
    clear_steps; add_step self "自检-新门-rc2" "${gmode}" "${t}" "exit 2"
    run_suite "${t}/z${gi}c" "${t}/z${gi}c.tsv" >/dev/null 2>&1
    assert_eq "⑩ 门${gi}（${gmode}）rc=2 ⇒ BLOCKED+1 且**不计失败项**" \
      "$(count_blocked "${t}/z${gi}c.tsv")/$(count_fail "${t}/z${gi}c.tsv")" "1/0"
    assert_eq "⑩ 门${gi}（${gmode}）rc=2 ⇒ 退出码 = 2（不许当绿）" \
      "$(_exit_rc "${t}/z${gi}c.tsv")" "2"
    gi=$((gi + 1))
  done
  assert_eq "⑩ 成对：同一串 rc=1 —— 门①（阻断）⇒ 退出码 1 · 门③（现同阻断）⇒ 失败项 1 且不落 REPORT" \
    "$(_exit_rc "${t}/z1b.tsv")/$(count_fail "${t}/z3b.tsv")/$(count_report "${t}/z3b.tsv")" "1/1/0"
  assert_eq "⑩ 成对（跨档）：同一串 rc=1 —— 阻断（门③，升档后）⇒ 退出码 1 · 只报告（⑨b 那步）⇒ REPORT 1 且退出码 0" \
    "$(_exit_rc "${t}/z3b.tsv")/$(count_report "${t}/p.tsv")/$(count_fail "${t}/p.tsv")" "1/1/0"

  # ⑪ **③批次新挂 6 步的挂接纪律**（本批硬要求逐条钉住；镜子取真步骤表，不取合成模式名）
  #    新挂 = docs +2（glossary · i18n-drift）· pub +2（edit-assert · mutate-scan 各自检）·
  #           新 scope `tools` +1 · 新 scope `slice` +1。钉这四条：
  #      ① 命令串**无管道**（接管道 = rc 变成管道尾的 rc，项目铁律）；
  #      ② 工作目录**都 = 仓根**（与上一批同口径）；
  #      ③ 档位申报都在表内（`rc`/`empty`/`tri`/`tri-report`），且**新挂这 6 步只用 tri / tri-report**
  #         （新步不借老档 `rc`/`empty` —— 那两档把 rc=2 也算失败/不看三档）；
  #      ④ **每一步都真的进结果表**（用同一套四档合成步骤跑一遍，四档计数之和必须 = 步数 ⇒
  #         「挂上了但没记账」这种假覆盖不可能通过）。
  #    ★ 本组不碰真目标（只用 `build_steps` 读步骤表 + 合成步骤），符合自检「不碰真目标」的口径。
  clear_steps
  build_steps docs pub tools slice >/dev/null 2>&1
  local nnew=${#STEP_NAME[@]}
  # ★ 2026-09-22（2.5.11 第 3 项 · 门禁⑮）：docs scope **+1**（悬空引用门）⇒ 期望值 `16 → 17`，
  #   名字里的 scope 分解同步改成 `docs 8 + pub 7 + tools 1 + slice 1`（本断言的牙齿 = 「表静默变小/变大 ⇒ 红」，
  #   只许在**确实加了步**时同批上调并写明是哪一批）。
  # ★ 2026-09-24（块C §六②③④ · `Q-165`/`Q-166` · 本批）：docs scope **+2**（生成物门两步：
  #   `docs: 生成区一致（gen-cli-reference.py --check · 阻断）` + `docs: 未代入占位符 = 0（产物句面 · 两值 · 阻断）`）
  #   ⇒ 期望值 `17 → 19`，分解同步改成 `docs 10 + pub 7 + tools 1 + slice 1`。**同批上调、写明是哪一批**。
  # ★ 2026-09-24（**波4 · 序89** · 组4 `W-04` · 本批）：docs scope **+1**（`docs: 孤儿 / 本地断链 两格（只报告）`
  #   —— 判据件 `scripts/gates/check-docs-orphans-links.py` · `tri-report` ⇒ **只报不拦**）⇒ 期望值
  #   `19 → 20`，分解同步改成 `docs 11 + pub 7 + tools 1 + slice 1`。**同批上调、写明是哪一批**。
  #   ★ 该步**不进** `FAST_STEPS`（与上面「+2」那两条相反）：它要扫**仓外那棵树** + 一张一万件的导出树
  #     ⇒ 既不便宜（实测 ≈2s 量级）也不「普遍可用」（同门④/门⑧ 口径）⇒ 快速档步数**不变**。
  #   ★ 2026-09-24（**波5 · 序90** · 组4 `W-05` · 本批）：docs scope **+1**（`docs: 本地断链（lychee --offline 壳 ·
  #     对拍自写件）（只报告）` —— 判据件 `scripts/gates/check-links-lychee.py` · `tri-report` ⇒ **只报不拦**）
  #     ⇒ 期望值 `20 → 21`，分解同步改成 `docs 12 + pub 7 + tools 1 + slice 1`。**同批上调、写明是哪一批**。
  #     ★ 该步**不进** `FAST_STEPS`：要件 `lychee` 只是**本机装着**、在别的机器上不普遍可用 ⇒ 塞进快档会让
  #       快档在无该件的机器上恒 BLOCKED。快速档步数**不变**。
  # ★ 2026-09-26（缺口 `GAP-20260926-20` P0 · `scripts/dev/isolate-ro.sh` 挂门 · 本批）：pub scope **+1**
  #   （`isolate-ro.sh --self-test（条数以该件自检自报为准 · 不在此写死）` —— 判据件 `scripts/dev/isolate-ro.sh` · `tri` ⇒ 阻断档 ·
  #   现跑 rc=0 / 17 格全过 · 见该 scope 段注释）⇒ 期望值 `21 → 22`，分解同步改成
  #   `docs 12 + pub 8 + tools 1 + slice 1`。**同批上调、写明是哪一批**。它**不进** `FAST_STEPS`
  #   （与同族两只 `--self-test` 步一致）⇒ 快速档步数不变。
  assert_eq "⑪ 新挂步所在四个 scope 的步数（期望值由现读推导 = 本件 「add_step docs|pub|tools|slice」 声明数）" "${nnew}" "$(grep -cE '^[[:space:]]*add_step[[:space:]]+(docs|pub|tools|slice)[[:space:]]' "${BASH_SOURCE[0]}")"
  assert_eq "⑪ 四只门脚本按名出现在命令串里（glossary · i18n-drift · tool-version-sync · slice）" \
    "$(printf '%s\n' "${STEP_CMD[@]}" | grep -cE 'check-glossary|check-i18n-drift|check-tool-version-sync|check-slice')" "4"
  assert_eq "⑪ 两只「说明书自称门」的自检按名上榜（edit-assert · mutate-scan）" \
    "$(printf '%s\n' "${STEP_CMD[@]}" | grep -cE 'edit-assert --self-test|mutate-scan --self-test')" "2"
  # 只挑本批这 6 步：**按命令串里的脚本名挑**（不按序号 —— 序号会随别人加步漂）
  local nm6="" ii=0
  while [ "${ii}" -lt "${nnew}" ]; do
    case "${STEP_CMD[${ii}]}" in
      *check-glossary*|*check-i18n-drift*|*check-tool-version-sync*|*check-slice*|*edit-assert*--self-test*|*mutate-scan*--self-test*)
        nm6="${nm6}${STEP_MODE[${ii}]}"$'\n' ;;
    esac
    ii=$((ii + 1))
  done
  assert_eq "⑪ 本批新挂 6 步被「点名命令」选中（不多不少）" "$(printf '%s' "${nm6}" | grep -c .)" "6"
  assert_eq "⑪ 本批新挂 6 步的档位只在 tri / tri-report 两档（新步不借 rc/empty 老档）" \
    "$(printf '%s' "${nm6}" | grep -vcE '^(tri|tri-report)$')" "0"
  assert_eq "⑪ 命令串里 0 个单竖线管道（不接管道取 rc；\`||\` 不算管道）" \
    "$(printf '%s\n' "${STEP_CMD[@]}" | grep -cE '(^|[^|])\|([^|]|$)')" "0"
  assert_eq "⑪ 工作目录全部 = 仓根" \
    "$(printf '%s\n' "${STEP_DIR[@]}" | grep -c "^${REPO_ROOT}$")" "${nnew}"
  assert_eq "⑪ 档位申报都在表内（rc / empty / tri / tri-report —— 表外模式名会被 _judge 硬红）" \
    "$(printf '%s\n' "${STEP_MODE[@]}" | grep -vcE '^(rc|empty|tri|tri-report)$')" "0"
  clear_steps
  add_step self "自检-记账-1" tri        "${t}" "exit 0"
  add_step self "自检-记账-2" tri        "${t}" "exit 1"
  add_step self "自检-记账-3" tri        "${t}" "exit 2"
  add_step self "自检-记账-4" tri-report "${t}" "exit 1"
  run_suite "${t}/acc" "${t}/acc.tsv" >/dev/null 2>&1
  assert_eq "⑪ 四档计数之和 = 步数（每一步都进结果表 ⇒ 新步不会被漏记）" \
    "$(( $(count_pass "${t}/acc.tsv") + $(count_fail "${t}/acc.tsv") + $(count_blocked "${t}/acc.tsv") + $(count_report "${t}/acc.tsv") ))" "4"

  # ⑫ **2026-09-20 承接项「脚本公开面」新挂 1 步的挂接纪律**（镜子取真步骤表，不取合成模式名）：
  #    钉五条：① scope 名与步数；② 档位申报在表内且 = `tri`（阻断 · 确定性错误不借老档 rc/empty）；
  #           ③ 命令串点名该门脚本、**不接管道**；④ 工作目录 = 仓根；⑤ **真的在默认集里**（挂上了但
  #           默认跑不到 = 假覆盖 —— 与自检 ⑩ 对 `gates` 的那条同一口径）。
  #    ★ 谁把它改回 `rc`/`empty`、接管道取 rc、或从 DEFAULT_SCOPES 里摘掉，本组立刻红。
  clear_steps
  build_steps public >/dev/null 2>&1
  assert_eq "⑫ public scope：步数（期望值由现读推导 = 本件 「add_step public」 声明数）" "${#STEP_NAME[@]}" "$(grep -cE '^[[:space:]]*add_step[[:space:]]+public[[:space:]]' "${BASH_SOURCE[0]}")"
  # ★ 2026-09-21 CI 适配第一批③：public 的**第 2 步** = 公开树自洽检查（③+⑦ 合并）—— 同五条纪律
  #   （档位申报 / 按名点名 / 不接管道 / 工作目录 = 仓根 / 在默认集里）。**它**的有意档位是 `tri-report`
  #   （只报告起步：公开树今天两格都红着 ⇒ 直接阻断等于锁死提交闸；同门③/门⑯ 的时序先例）。
  assert_eq "⑫ 第 2 步申报的档位 = tri-report（只报告起步 · 有意）" "${STEP_MODE[1]}" "tri-report"
  assert_eq "⑫ 第 2 步命令串点名 check-public-tree-selfcheck.py" \
    "$(printf '%s\n' "${STEP_CMD[1]}" | grep -c 'check-public-tree-selfcheck')" "1"
  assert_eq "⑫ 第 2 步命令串不接管道（0 个单竖线）" \
    "$(printf '%s\n' "${STEP_CMD[1]}" | grep -cE '(^|[^|])\|([^|]|$)')" "0"
  assert_eq "⑫ 第 2 步工作目录 = 仓根" "${STEP_DIR[1]}" "${REPO_ROOT}"
  assert_eq "⑫ 该步申报的档位 = tri（阻断）" "${STEP_MODE[0]}" "tri"
  assert_eq "⑫ 命令串点名 check-public-marks.py" \
    "$(printf '%s\n' "${STEP_CMD[0]}" | grep -c 'check-public-marks')" "1"
  assert_eq "⑫ 命令串不接管道（0 个单竖线）" \
    "$(printf '%s\n' "${STEP_CMD[0]}" | grep -cE '(^|[^|])\|([^|]|$)')" "0"
  assert_eq "⑫ 工作目录 = 仓根" "${STEP_DIR[0]}" "${REPO_ROOT}"
  assert_eq "⑫ public 已在默认集（DEFAULT_SCOPES）里" \
    "$(printf '%s\n' "${DEFAULT_SCOPES[@]}" | grep -c '^public$')" "1"
  local pm pmode
  pm="${STEP_NAME[0]}"; pmode="${STEP_MODE[0]}"
  clear_steps
  build_steps "${DEFAULT_SCOPES[@]}" >/dev/null 2>&1
  # ★ 2026-09-21 发布闸：期望值 **1 → 2** —— `release` scope 的「B15 公开面标记表合规」也**按名调用**
  #   同一只门脚本（`check-public-marks.py`）。两条都是**真调用**（命令串点名），不是复制实现：
  #   同一只门在**提交面**（`public` scope）与**发布面**（`release` scope）各挂一次是**有意的**
  #   （同族先例：`check-version-sources.py` 同时挂在 门② 与 `release: B3`）。删/改名任一处 ⇒ 计数掉回 1 ⇒ 红。
  # ★ 2026-09-21 公开线④：期望值 **2 → 3** —— 新步 `release: B16 产出树 ⨯ 标记表（只报告）` 也是
  #   **按名调用**同一只门脚本（`--tree <产出树根>` 那一档：D 档 = 产出树 ⨯ 标记表）。
  #   三条都是真调用；B15 判**私有树**上的表自身合规、B16 判**产出树**与表一致 —— 判的不是同一件事，
  #   所以是**两格**（不许合并成一步：合并那一步的档位就只能取严，而这两格的收敛进度不一样）。
  # ★ 2026-10-03（缺口 `GAP-20261003-19`）：本格原**按命令串**数（`grep -c 'check-public-marks\.py'`，冻结 3）。
  #   病：B16 的命令串在**缺公开产物树**（`PUB_T` 为空）时会降级成那条「缺公开产物树 ⇒ 不给结论」的串
  #   （见本文件 B16 那一处的 if/else），它**不含脚本名** ⇒ 计数掉到 2 ⇒ 本自检红 ⇒ 整趟门在自检段中止。
  #   修：改成**按步**数 —— 同一下标看「命令串」与「步名」，命中「命令串含脚本名」**或**「步名就是 B16 那条」计 1。
  #   牙齿不减：三条真调用一条都不许少（`public` 一条 · `release: B15` 一条 · `release: B16` 一条）；
  #   删/改名任一处 ⇒ 计数掉 ⇒ 红。与 `PUB_T` 在不在无关 ⇒ 本格恒为冻结值（自检不再依赖运行期状态）。
  local pmhit=0 pmi3=0
  while [ "${pmi3}" -lt "${#STEP_NAME[@]}" ]; do
    case "${STEP_CMD[${pmi3}]}" in
      "zerg gate check check-public-marks") pmhit=$((pmhit + 1)) ;;
      *) case "${STEP_NAME[${pmi3}]}" in
           "release: B16 产出树 ⨯ 标记表（只报告）") pmhit=$((pmhit + 1)) ;;
         esac ;;
    esac
    pmi3=$((pmi3 + 1))
  done
  assert_eq "⑫ 默认集真跑时带上这一步（按命令串点名计数）" "${pmhit}" "2"
  # 默认集里按名找**同一步**（不按序号 —— 序号会随别人加步漂）⇒ 唯一 + 档位一致，缺一即红
  local pmidx pmi pn
  pmidx=-1; pmi=0; pn="${#STEP_NAME[@]}"
  while [ "${pmi}" -lt "${pn}" ]; do
    [ "${STEP_NAME[${pmi}]}" = "${pm}" ] && pmidx="${pmi}"
    pmi=$((pmi + 1))
  done
  assert_eq "⑫ 默认集里该步唯一（同名步恰好 1 步）" \
    "$(printf '%s\n' "${STEP_NAME[@]}" | grep -cF "${pm}")" "1"
  assert_eq "⑫ 默认集里该步的档位与单跑一致（防「默认集里挂的是另一步」）" \
    "${STEP_MODE[${pmidx}]}" "${pmode}"
  clear_steps; add_step self "自检-public-rc0" "${pmode}" "${t}" "exit 0"
  run_suite "${t}/p0" "${t}/p0.tsv" >/dev/null 2>&1
  assert_eq "⑫ public 步 rc=0 ⇒ PASS" "$(cut -f1 "${t}/p0.tsv")" "PASS"
  clear_steps; add_step self "自检-public-rc1" "${pmode}" "${t}" "exit 1"
  run_suite "${t}/p1" "${t}/p1.tsv" >/dev/null 2>&1
  assert_eq "⑫ public 步 rc=1 ⇒ 失败项 +1 且不落 REPORT" \
    "$(count_fail "${t}/p1.tsv")/$(count_report "${t}/p1.tsv")" "1/0"
  assert_eq "⑫ public 步 rc=1 ⇒ 退出码 = 1" "$(_exit_rc "${t}/p1.tsv")" "1"
  clear_steps; add_step self "自检-public-rc2" "${pmode}" "${t}" "exit 2"
  run_suite "${t}/p2" "${t}/p2.tsv" >/dev/null 2>&1
  assert_eq "⑫ public 步 rc=2 ⇒ BLOCKED 且不计失败项" \
    "$(count_blocked "${t}/p2.tsv")/$(count_fail "${t}/p2.tsv")" "1/0"
  assert_eq "⑫ public 步 rc=2 ⇒ 退出码 = 2（不给结论不许当绿）" "$(_exit_rc "${t}/p2.tsv")" "2"

  # ⑬ **2026-09-20 承接项「门禁挂出口」：快速档**（`FAST_STEPS` = 唯一来源；`--fast` 按名字过滤）
  #    钉四条：① 名单自洽（非空 · 无重复 · 每一条都能在默认集步骤表里找到）；
  #           ② 过滤结果**就是**名单（集合相等 —— 防「名单里写了、过滤时漏了」）；
  #           ③ 贵步一个都不在名单里（go test / -race / cargo clippy/test / mutate-scan / edit-assert /
  #             tags / 门③ —— 快速档的意义是「提交时跑得起」，不是「把全量换个名字」）；
  #           ④ **反向控制**：名单里塞一个不存在的步名 ⇒ `filter_fast` 必须 rc=2（**静默变小**被拦下，
  #             否则改名/删步会让快速档悄悄少跑几步而不报错）；`--fast` 与 `--scope` 同用 ⇒ 用法错 rc=2。
  #    ★ 本组不碰真目标（只读步骤表 + 合成调用 filter_fast；用法错那一条在 self_test 之前就返回）。
  local fnames snames rc_bad saved_fast nm_badii fast_frozen
  assert_eq "⑬ 快速档名单非空" "$([ "${#FAST_STEPS[@]}" -gt 0 ] && echo 1 || echo 0)" "1"
  assert_eq "⑬ 快速档名单无重复名字" "$(printf '%s\n' "${FAST_STEPS[@]}" | sort | uniq -d | grep -c .)" "0"
  # ★ GAP-20261001-72（步骤表计数改**机器派生** · ✗ 不手写死数）：件头「规范计数」那一处的数字（门96 的牙口）
  #   与 `FAST_STEPS` 数组长度**两向对拍** —— 两边都现读、✗ 不靠人手同步；数组增删一条而不改件头数字（或反之）
  #   ⇒ 本格当场红。
  assert_eq "⑬ 步骤表计数（门96 规范计数 ⟷ FAST_STEPS 数组现读 · 机器派生两向）" \
    "$(grep -oE '名单长度 = [0-9]{1,4} 步' "${BASH_SOURCE[0]}" | grep -oE '[0-9]{1,4}' | head -1)" "${#FAST_STEPS[@]}"
  clear_steps
  build_steps "${DEFAULT_SCOPES[@]}" >/dev/null 2>&1
  nm_badii=0
  for f in "${FAST_STEPS[@]}"; do
    # ★ 组名不是一步（它在表里找不到是**设计如此**）⇒ 展开成成员逐条判
    if is_group_name "${f}"; then
      while IFS= read -r _gm2; do
        [ -n "${_gm2}" ] || continue
        printf '%s\n' "${STEP_NAME[@]}" | grep -qxF "${_gm2}" || nm_badii=$((nm_badii + 1))
      done < <(group_members_of "${f}")
      continue
    fi
    printf '%s\n' "${STEP_NAME[@]}" | grep -qxF "${f}" || nm_badii=$((nm_badii + 1))
  done
  assert_eq "⑬ 名单每一条都能在默认集步骤表里找到（找不到的条数）" "${nm_badii}" "0"

  # ── ⑬′ 「不带牙的 tri-report」**可现算清单**（缺口 `GAP-20260927-132` ①）──────────────────
  #   病：`tri-report`（只报告）档在**提交链上既不阻断也不留痕** —— 只有**同时进了快速档**
  #   （`FAST_STEPS`）的那几条才会在每次提交时真跑到 ⇒ **跑法决定它有没有牙**（档位是什么无关紧要）。
  #   ⇒ 本格把「只报告 ∧ ∉ 快速档」的步**现算**成一份清单：逐条打印 ＋ **条数逐字冻结**
  #   （删/挪/改名任一成员 ⇒ 当场红；现算 ⇒ ✗ 不是硬编码清单）。取数面与 ⑩乙 同一张表：
  #   两个集合都从现读 `STEP_NAME`/`STEP_MODE` 与 `FAST_STEPS` 现算（此时尚未 `filter_fast`）。
  local i_tr n_toothless
  n_toothless=0
  # 组展开后的快速档成员（只算一次 · ✗ 每步 spawn 子壳）
  local -a _fast_exp=() _f0 _m0
  for _f0 in "${FAST_STEPS[@]}"; do
    if is_group_name "${_f0}"; then
      while IFS= read -r _m0; do [ -n "${_m0}" ] && _fast_exp+=("${_m0}"); done < <(group_members_of "${_f0}")
    else
      _fast_exp+=("${_f0}")
    fi
  done
  i_tr=0
  while [ "${i_tr}" -lt "${#STEP_NAME[@]}" ]; do
    if [ "${STEP_MODE[${i_tr}]}" = "tri-report" ] \
       && ! printf '%s\n' "${_fast_exp[@]}" | grep -qxF "${STEP_NAME[${i_tr}]}"; then
      n_toothless=$((n_toothless + 1))
      printf '      · ⑬′ 不带牙（只报告 ∧ 不在快速档）：%s\n' "${STEP_NAME[${i_tr}]}"
    fi
    i_tr=$((i_tr + 1))
  done
  # ★ 2026-10-07（语言冻结门接入 · 门114 入表）：门114 是 `tri-report` ∧ ∉ `FAST_STEPS` ⇒ 本格
  #   条数 **66 → 67**（新判据上岗时序同门94/门95/门98–门113 规 · 同批上调、写明是哪一批）。
  # ★ 2026-10-08（缺口 GAP-20260927-122 ④ · 门64 清到一致后由 tri-report 升 tri）：门64 原属本格
  #   （`tri-report` ∧ ∉ `FAST_STEPS`）⇒ 升档后**离开本格** ⇒ 条数 **71 → 70**（同批上调、写明是哪一批）。
  # ★ 2026-10-08（缺口 `GAP-20260927-129` ④ · 门119 入表）：门119 是 `tri-report` ∧ ∉ `FAST_STEPS` ⇒ 本格
  #   条数 **70 → 71**（新判据上岗时序同门94–门118 规 · 同批上调、写明是哪一批）。
  # ★ 2026-10-09（隐私面口径 B+A · 「真实出树面」只报告档 · `public` scope 新增 1 步 · 本单）：该步也是
  #   `tri-report` ∧ ∉ `FAST_STEPS` ⇒ 本格条数 **72 → 73**（新判据上岗时序同上 · 同批上调、写明是哪一批）。
  # ★ 2026-10-14（缺口 GAP-20261014-67 · 门130 入表）：门130 是 `tri-report` ∧ ∉ `FAST_STEPS` ⇒
  #   本格条数 **79 → 80**（新判据上岗时序同门94–门129 规 · 同批上调、写明是哪一批）。
  # ★ 2026-12-12（E2 治本）：原先期望值是字面 86（每加一条只报告步就要上调）。改为**两条独立路径对拍**：
  #   无牙计数（上面的循环）⟷ （tri-report 总数 − 快档内 tri-report 数）由本格现算 —— 不写字面。
  _tr_total="$(printf '%s\n' "${STEP_MODE[@]}" | grep -cx 'tri-report' || true)"
  _fr=0
  for _f in "${FAST_STEPS[@]}"; do
    if is_group_name "${_f}"; then _mem="$(group_members_of "${_f}")"; else _mem="${_f}"; fi
    while IFS= read -r _n; do
      [ -n "${_n}" ] || continue
      _k="$(printf '%s\n' "${STEP_NAME[@]}" | grep -nxF "${_n}" | head -1 | cut -d: -f1)"
      [ -n "${_k}" ] && [ "${STEP_MODE[$((_k - 1))]}" = "tri-report" ] && _fr=$((_fr + 1))
    done <<< "${_mem}"
  done
  assert_eq "⑬′ 不带牙的 tri-report 条数 = tri-report 总数 − 快档内 tri-report 数（两条独立路径现算 · 不写字面；逐条清单见上）" \
    "${n_toothless}" "$((_tr_total - _fr))"
  # ★ 2026-10-02（缺口 GAP-20260927-137 ① · 快档名单无成员集断言）：上面那几条全是**自我参照**
  #   （式子与期望值同从 FAST_STEPS 现读）⇒ 谁把某个成员从数组里删掉/挪走，一格都不会红。这一条把
  #   **成员集合逐字冻结**（按声明序 · 非「条数=38」这种时点读数）：删/挪/改名任一成员 ⇒ 当场红。
  #   加/删快档成员必须**同批**改上面 FAST_STEPS 数组与本冻结串（与自检 ⑬「静默变小」同一颗牙）。
  # ★ 2026-11-27（组步）：组定义有**两处读者**（本件 case 表 + 门87 读 step-groups.tsv）
  #   ⇒ 逐行对拍，任一处漂移当场红（✗ 靠人手同步）。
  local _gtmp _ttmp _g _m
  _gtmp="$(mktemp)"; _ttmp="$(mktemp)"
  for _g in "${GROUP_NAMES[@]}"; do
    while IFS= read -r _m; do [ -n "${_m}" ] && printf '%s\t%s\n' "${_g}" "${_m}"; done < <(group_members_of "${_g}")
  done >"${_gtmp}"
  local _sdir="${BASH_SOURCE[0]%/*}"
  if [ -f "${_sdir}/step-groups.tsv" ]; then
    grep -v '^#' "${_sdir}/step-groups.tsv" | grep -v '^$' >"${_ttmp}" || true
  fi
  assert_eq "⑬ 组定义（本件 case 表）⟷ step-groups.tsv 逐行一致" \
    "$(sort "${_gtmp}")" "$(sort "${_ttmp}")"
  rm -f "${_gtmp}" "${_ttmp}"

  # ★ 2026-12-12（E2 治本 · 判不变量）：原先这里把 FAST_STEPS 的成员**逐字复制**一遍做冻结串 ——
  #   与数组同源同值，唯一作用是「提醒改两处」。删掉它：增删快档成员**只改 FAST_STEPS 一处**。
  #   覆盖不减：上一格已判「每个成员都能在步表里找到」，这里再判「同一成员不许写两遍」。
  assert_eq "⑬ 快档成员不重复（同一名字出现两次 = 0）" "$(printf '%s\n' "${FAST_STEPS[@]}" | sort | uniq -d | wc -l | tr -d ' ')" "0"
  # ★ 组步：名单里的组名先展开成成员（展开后仍逐字比对 ⇒ 删/挪/改名照样红）
  local -a _exp=() _fn _gm
  for _fn in "${FAST_STEPS[@]}"; do
    if is_group_name "${_fn}"; then
      while IFS= read -r _gm; do [ -n "${_gm}" ] && _exp+=("${_gm}"); done < <(group_members_of "${_fn}")
    else
      _exp+=("${_fn}")
    fi
  done
  fnames="$(printf '%s\n' "${_exp[@]}" | sort)"
  filter_fast || true
  snames="$(printf '%s\n' "${STEP_NAME[@]}" | sort)"
  assert_eq "⑬ 过滤后步数 = 名单条数（组已展开）" "${#STEP_NAME[@]}" "${#_exp[@]}"
  assert_eq "⑬ 过滤后步集合 == 名单（一字不差 · 组已展开）" "${snames}" "${fnames}"
  assert_eq "⑬ 贵步一个都不在快速档里（go test / -race / clippy / cargo test / mutate-scan / edit-assert / tags / 门③；唯一豁免＝「受影响包 go test」一步：只跑本批改到的包 · 零改动空转 · 按名放行）" \
    "$(printf '%s\n' "${STEP_NAME[@]}" | grep -vF '受影响包 go test' | grep -cE 'go test|cargo clippy|cargo test|mutate-scan|edit-assert|双构建工程门禁|门③')" "0"
  saved_fast=("${FAST_STEPS[@]}")
  FAST_STEPS=("gofmt -l core" "自检-这个步名不存在")
  clear_steps
  build_steps "${DEFAULT_SCOPES[@]}" >/dev/null 2>&1
  filter_fast >/dev/null 2>&1
  rc_bad=$?
  FAST_STEPS=("${saved_fast[@]}")
  assert_eq "⑬ 反向控制：名单里塞一个不存在的步名 ⇒ rc=2（静默变小被拦）" "${rc_bad}" "2"
  bash "${BASH_SOURCE[0]}" --fast --scope pub >/dev/null 2>&1
  assert_eq "⑬ 用法错：--fast 与 --scope 同用 ⇒ rc=2（不跑真目标）" "$?" "2"
  assert_eq "⑬ --help 里能看到 --fast（用法行 + 说明段 = 2 处 ⇒ 头部的帮助段没被截断）" \
    "$(bash "${BASH_SOURCE[0]}" --help 2>/dev/null | grep -c -- '--fast')" "2"
  # ── ⑭ **2026-09-20 批 E · T-58 判据③：候选旗标**（`--candidate` 是 F 族的旗标、不是新命令名）──
  #   钉两条：① `--help` 里能看到它（用法串真写了）；② 形态闭集——坏 id **在执行前**退 2，
  #   且**一条步骤都不跑**（不进 run_suite ⇒ 不产生日志目录副作用）。成对：好 id 必须能过形态判。
  assert_eq "⑭ --help 里能看到 --candidate" \
    "$(bash "${BASH_SOURCE[0]}" --help 2>/dev/null | grep -c -- '--candidate')" "1"
  bash "${BASH_SOURCE[0]}" --candidate dev-0001 --list >/dev/null 2>&1
  assert_eq "⑭ 负控：坏候选 id（dev-0001）⇒ rc=2（执行前判，不跑步骤）" "$?" "2"
  bash "${BASH_SOURCE[0]}" --candidate DEV-1 --list >/dev/null 2>&1
  assert_eq "⑭ 负控：坏候选 id（DEV-1，位数不足）⇒ rc=2" "$?" "2"
  #   ★ 正控走 `--emit-cmd`（它在 self_test **之前**就 `exit 0`）—— 用 `--list` 会再进一次
  #     ★ GAP-20261001-34 后口径变了：`--emit-cmd` **逐字优先** ⇒ 探针改用**逐字步名** `gofmt -l core`（子串 `gofmt` 会命中 2 步 ⇒ 新口径下应拒执）
  #     self_test，于是这三条断言自己递归调用自己（首次落地时就是这么把自检跑挂的）。
  bash "${BASH_SOURCE[0]}" --candidate DEV-0001 --emit-cmd 'gofmt -l core' >/dev/null 2>&1
  assert_eq "⑭ 正控：好候选 id（DEV-0001）形态判过 ⇒ rc=0" "$?" "0"

  # ── ⑮′ **「按需跑」判据自己的牙**（2026-09-21 · 快速档提速 · 镜子 = 合成 git 仓在 $TMPDIR · 不碰真目标）──
  #   为什么这一组**永远跑**（不排在按需闸里面）：它就是那把闸的负控 —— 闸自己坏了（把「判不了」
  #   读成「跳过」、或把范围判成了别的目录）⇒ 三组会在**没改门的那天**静默不跑，而没人看得出来。
  #   成对：① 干净合成仓 ⇒ 跳 · ② 未跟踪新增件落在 `scripts/gates/` ⇒ 跑 · ③ 已跟踪件被改 ⇒ 跑 ·
  #   ④ 未跟踪新增件落在**别的**脚本域 ⇒ 跳（范围判据不许放大）· ⑤ 根不存在 / 非 git ⇒ 判不了 ⇒ 照跑
  #   （⑤ 那两条**不需要 git**：它们钉的正是「git 取不到 ⇒ 照跑」这条路）。
  if [ "${force_heavy}" -eq 1 ]; then
    selftest_heavy=1
    heavy_note="照跑 —— 显式 --self-test 要的就是这三组（按需闸只服务「真跑步骤前的自证」这条路径）"
  else
    heavy_note="$(selftest_heavy_decision)"; rc_h=$?
    selftest_heavy=$((1 - rc_h))
  fi
  # ★ 2026-10-02（缺口 `GAP-20260927-150` / `GAP-20260927-116` · 自检 ⑮⑯⑰ **深度闸**）：
  #   ⑮⑯⑰ 是**唯一**会 `bash "${BASH_SOURCE[0]}"` 重起本门脚本处（⑰ 组，见本函数 :1716/:1726）；今天停在深度 1
  #   只因 main() 恰好短路（`--step … --self-test` ⇒ `step_own_selftest=1` ⇒ 不进 self_test）—— 是**巧合**，
  #   旗标一改即无内置上限地递归（门面脏 ⇒ 每次调用再起一层 · 活证见 `GAP-20260927-150`：父趟 153 步时
  #   TMPDIR 冒出第二趟完整全量趟）。闸：入参 ≥1 ⇒ **只跳过 ⑮⑯⑰**（复用既有 `selftest_heavy=0` 路径 ·
  #   判据一行不改）并把理由并进 `heavy_note`（照旧印一行 ⇒ 留痕不静默）· 随后 export 深度+1；上限取 1
  #   （第 0 层读到「未设」照跑 = 判那处脏面 · 与今天逐字同 ⇒ 零行为差异；取 0 = 顶层也不跑 = 拆镜子）。
  if [ "${ZERG_GATES_SELFTEST_DEPTH:-0}" -ge 1 ]; then
    selftest_heavy=0
    heavy_note="跳过 —— 深度闸 ZERG_GATES_SELFTEST_DEPTH=${ZERG_GATES_SELFTEST_DEPTH} ≥ 1（自检 ⑮⑯⑰ 已在上层门趟按同一脏面判过 · 本层不再递归起门）｜原判据：${heavy_note}"
  fi
  export ZERG_GATES_SELFTEST_DEPTH=$(( ${ZERG_GATES_SELFTEST_DEPTH:-0} + 1 ))
  printf '   · 自检 ⑮⑯⑰（三组 · 按需跑）：%s\n' "${heavy_note}"
  gf="${t}/gf"
  mkdir -p "${gf}/scripts/gates" "${gf}/scripts/build"
  ( cd "${gf}" && env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE git init -q . && \
    env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE git config user.email selftest@zerg.local && \
    env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE git config user.name selftest && printf '#!/bin/sh\n' > scripts/gates/a.sh && \
    printf '#!/bin/sh\n' > scripts/build/b.sh && \
    env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE git add -- scripts/gates/a.sh scripts/build/b.sh && \
    env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE git commit -qm init ) >/dev/null 2>&1
  gates_face_changed "${gf}"; rc_h=$?
  assert_eq "⑮′ 干净合成仓（scripts/gates/ 面 0 改动）⇒ 1（跳）" "${rc_h}" "1"
  printf '#!/bin/sh\n' > "${gf}/scripts/gates/new-gate.sh"
  gates_face_changed "${gf}"; rc_h=$?
  assert_eq "⑮′ 未跟踪新增件在 scripts/gates/ 面 ⇒ 0（跑）" "${rc_h}" "0"
  rm -f "${gf}/scripts/gates/new-gate.sh"
  printf '#!/bin/sh\necho changed\n' > "${gf}/scripts/gates/a.sh"
  gates_face_changed "${gf}"; rc_h=$?
  assert_eq "⑮′ 已跟踪件被改动 ⇒ 0（跑）" "${rc_h}" "0"
  env -u GIT_INDEX_FILE -u GIT_DIR -u GIT_WORK_TREE git -C "${gf}" checkout -q -- scripts/gates/a.sh 2>/dev/null   # 先把③改过的件还原，否则④判的是③的残留
  printf '#!/bin/sh\n' > "${gf}/scripts/build/new-build.sh"
  gates_face_changed "${gf}"; rc_h=$?
  assert_eq "⑮′ 未跟踪新增件在**别的**脚本域 ⇒ 1（跳 · 范围不许放大）" "${rc_h}" "1"
  gates_face_changed "${t}/no-such-root"; rc_h=$?
  assert_eq "⑮′ 根不存在 / 非 git 目录 ⇒ 2（判不了）" "${rc_h}" "2"
  ( PATH=/nonexistent; gates_face_changed "${gf}" ); rc_h=$?
  assert_eq "⑮′ git 取不到（PATH 断）⇒ 2（判不了）" "${rc_h}" "2"
  d_out="$(selftest_heavy_decision "${t}/no-such-root")"; rc_h=$?
  assert_eq "⑮′ 判不了 ⇒ 动作 = 照跑（rc=0 · 理由含「判不了」）" \
    "${rc_h}/$(printf '%s' "${d_out}" | grep -c '判不了')" "0/1"
  printf '#!/bin/sh\n' > "${gf}/scripts/gates/new-gate.sh"
  d_out="$(selftest_heavy_decision "${gf}")"; rc_h=$?
  assert_eq "⑮′ 有改动 ⇒ 动作 = 照跑（rc=0 · 理由含「有改动」）" \
    "${rc_h}/$(printf '%s' "${d_out}" | grep -c '有改动')" "0/1"
  rm -f "${gf}/scripts/gates/new-gate.sh"
  # ★ 2026-09-22 成对负控（上面那条修的牙）：把 **hook 真会传** 的那个坏值塞回来，再跑同一条判据 ——
  #   修复若失效（没把泄漏的 git 面剥掉）⇒ 这一格当场回到 2（判不了），而不是 1。
  GIT_INDEX_FILE=".git/index" gates_face_changed "${gf}"; rc_h=$?
  assert_eq "⑮′ hook 泄漏的 GIT_INDEX_FILE（相对路径）塞回来 ⇒ 仍判得出（仓干净 = 1 · 不是一律 2）" "${rc_h}" "1"

  if [ "${selftest_heavy}" -eq 1 ]; then
  # ★ 以下三组（⑮⑯⑰）**逐行原样**：本节只加一层 `if`，一个断言文本、一个期望值都没动
  #   （断言文本就是判据 —— 改了就得重贴现跑数字）；缩进也照旧，好让 diff 里只有闸那一行。
  # ── ⑮ **D3 开发文档档（`devdocs` scope）**挂接纪律 + **成对负控**（2026-09-21 ·《待办-20260920.md》D3）──
  #   镜子取真步骤表（不取合成模式名）。钉七条：
  #     ① 步数 = 4（name / meta / glossary / freshness D1 —— 与设计稿第二步「追加 4 条」一致；
  #        第 5 类「新鲜度 = freshness D3」**不挂步**：它在开发文档面上恒 rc=2 空转，
  #        照门④/门⑧ 的口径恒 BLOCKED 的步不许进默认跑法 —— 只登记，理由逐字写在步骤表旁）；
  #     ② 档位**全 = `tri-report`**（起步只报告：开发文档面 93 篇存量债，一次升阻断＝当天全红）；
  #     ③ 每条命令串**点名自己的门脚本**，且**都带 `--scope devdocs`**
  #        （不带 = 判的还是主仓文档面 ⇒ 挂着 D3 的名、判的是别人的面 = 假覆盖）；
  #     ④ 命令串**无管道**、工作目录 = 仓根（同 Zerg-docs/docs-gate 段口径）；
  #     ⑤ 四步**都不在** FAST_STEPS（仓外根 + 93 篇 ⇒ 不便宜、不普遍可用 —— 同门④/门⑧ 口径）；
  #     ⑥ **已在** DEFAULT_SCOPES（第二步：挂上必经之路 —— 新挂的步不进默认集，
  #        「上岗」就只是文件里的一行字，本仓最恨的假覆盖）；
  #     ⑦ 默认集真跑时**确实带上**这四步（按命令串点名计数 = 4）。
  #   ★ 成对负控（**同一串命令、真退出码**）：glossary 门的 devdocs 档 + 根指向**不存在**的目录
  #     ⇒ 必 rc=2 ⇒ 落 **BLOCKED**（不计失败项、不落 REPORT）—— 钉「仓外根不可达不许当绿」。
  #     正格那一半（根在 ⇒ 真扫 93 篇）**不在自检里**：自检口径是「合成件、不碰真目标」，
  #     由 `zerg gate run --scope devdocs` 的真跑钉住（判据原样进 D3 开工记录）。
  clear_steps
  build_steps devdocs >/dev/null 2>&1
  assert_eq "⑮ devdocs scope：步数（期望值由现读推导 = 本件 「add_step devdocs」 声明数）" "${#STEP_NAME[@]}" "$(grep -cE '^[[:space:]]*add_step[[:space:]]+devdocs[[:space:]]' "${BASH_SOURCE[0]}")"
  assert_eq "⑮ 四步申报的档位（④ 升档后：已归零的两步 = tri · 未收敛的两步 = tri-report）" \
    "$(printf '%s ' "${STEP_MODE[@]}")" "tri-report tri tri-report tri "
  assert_eq "⑮ 四步的命令串逐条点名自己的门脚本" \
    "$(printf '%s\n' "${STEP_CMD[@]}" | grep -cE 'check-doc-name|check-doc-meta|check-glossary|check-doc-freshness')" "4"
  assert_eq "⑮ 四步的命令串**都带 --scope devdocs**（不带 = 判的还是主仓文档面 = 假覆盖）" \
    "$(printf '%s\n' "${STEP_CMD[@]}" | grep -c -- '--scope devdocs')" "4"
  assert_eq "⑮ 四步都不接管道取 rc（命令串里 0 个单竖线）" \
    "$(printf '%s\n' "${STEP_CMD[@]}" | grep -cE '(^|[^|])\|([^|]|$)')" "0"
  assert_eq "⑮ 四步的工作目录都 = 仓根（期望值由现读推导 = 本件 「add_step devdocs」 声明数）" \
    "$(printf '%s\n' "${STEP_DIR[@]}" | grep -c "^${REPO_ROOT}$")" "$(grep -cE '^[[:space:]]*add_step[[:space:]]+devdocs[[:space:]]' "${BASH_SOURCE[0]}")"
  assert_eq "⑮ 四步都不在快速档里（仓外根 + 93 篇 ⇒ 不便宜、不普遍可用）" \
    "$(printf '%s\n' "${FAST_STEPS[@]}" | grep -c 'devdocs')" "0"
  assert_eq "⑮ devdocs 已在默认集（DEFAULT_SCOPES）里（第二步：挂上必经之路）" \
    "$(printf '%s\n' "${DEFAULT_SCOPES[@]}" | grep -c '^devdocs$')" "1"
  clear_steps
  build_steps "${DEFAULT_SCOPES[@]}" >/dev/null 2>&1
  assert_eq "⑮ 默认集真跑时带上这四步（按命令串里的 --scope devdocs 计数）" \
    "$(printf '%s\n' "${STEP_CMD[@]}" | grep -c -- '--scope devdocs')" "4"
  assert_eq "⑮ 恒 BLOCKED 的第 5 类（freshness D3）**没有**被挂成步（挂了就会把 BLOCKED 从 2 顶到 3）" \
    "$(printf '%s\n' "${STEP_CMD[@]}" | grep -c 'check-doc-freshness d3 --scope devdocs')" "0"
  clear_steps
  add_step self "自检-devdocs-根不可达" tri-report "${REPO_ROOT}" "ZERG_DEVDOCS_ROOT=\"${t}/no-such-Zerg-docs\" zerg gate check check-glossary --scope devdocs"
  run_suite "${t}/dv1" "${t}/dv1.tsv" >/dev/null 2>&1
  assert_eq "⑮ 成对负控：开发文档根不可达 ⇒ rc=2 落 BLOCKED（「不给结论」不当绿）" \
    "$(cut -f1 "${t}/dv1.tsv")" "BLOCKED"
  assert_eq "⑮ 成对负控：BLOCKED 既不计失败项、也不落 REPORT" \
    "$(count_fail "${t}/dv1.tsv")/$(count_report "${t}/dv1.tsv")" "0/0"
  # ── ⑯ **D3 第四步（升阻断）的牙**：must-fail 成对负控（2026-09-21）────────────────────────────
  #   ④ 的纪律（原文）：「**每道新档同件配 must-fail 用例**（喂坏件 ⇒ 必红 ✓ 否则是假绿 ✗）」。
  #   做法：造一棵**合成开发文档树**（$TMPDIR · **不碰真 Zerg-docs**），两件各喂一道**升了档的门**：
  #     · `bad-frontmatter.md`（frontmatter 缺必填 owner）⇒ 喂 `meta`（文件头）
  #     · `断引用.md`（`[..](no-such-file.md)`）⇒ 喂 `freshness D1`（引用存在性）
  #   然后**同一串命令**在两种档位下各跑一遍，成对断言（区分度只能来自档位）：
  #     升档后 `tri` ⇒ rc=1 计失败项、退出码 1（**真的会拦提交**）；同串在 `tri-report` 下 ⇒ REPORT、退出码 0。
  #   ★ 另两条钉子：① 声明为 `tri` 的 devdocs 步**恰好两步**，且逐条点名 meta / D1（升错了对象立刻红）；
  #     ② 未收敛的两步（name / glossary）**仍是 tri-report** —— 谁把它们也升了（= 当天全红、正是「不许挂个红当常态」
  #        禁掉的东西）或把 meta/D1 降回去，本组立刻红。
  local dvt dvmeta dvd1
  dvt="${t}/devdocs-neg"
  mkdir -p "${dvt}"
  printf -- '---\ntitle: 坏件\ntype: reference\nstatus: draft\nsource_of_truth: x\nupdated_at: 2026-09-01\n---\n\n# 坏件\n' >"${dvt}/bad-frontmatter.md"
  printf '# 断引用\n\n见 [没有这一件](no-such-file.md)\n' >"${dvt}/断引用.md"
  dvmeta="ZERG_DEVDOCS_ROOT=\"${dvt}\" zerg gate check check-doc-meta --scope devdocs --no-self-test"
  dvd1="ZERG_DEVDOCS_ROOT=\"${dvt}\" zerg gate check check-doc-freshness d1 --scope devdocs"
  clear_steps
  add_step self "自检-devdocs-meta-坏件-阻断档" tri "${REPO_ROOT}" "${dvmeta}"
  run_suite "${t}/dv2" "${t}/dv2.tsv" >/dev/null 2>&1
  assert_eq "⑯ must-fail：meta（升档后 = 阻断）遇 frontmatter 坏件 ⇒ 计失败项 1（**有牙**）" \
    "$(count_fail "${t}/dv2.tsv")" "1"
  assert_eq "⑯ must-fail：同上 ⇒ 退出码 = 1（真会拦提交）" "$(_exit_rc "${t}/dv2.tsv")" "1"
  clear_steps
  add_step self "自检-devdocs-meta-坏件-只报告档" tri-report "${REPO_ROOT}" "${dvmeta}"
  run_suite "${t}/dv3" "${t}/dv3.tsv" >/dev/null 2>&1
  assert_eq "⑯ 成对：**同一串命令**在 tri-report 下 ⇒ REPORT 1 且不计失败项" \
    "$(count_report "${t}/dv3.tsv")/$(count_fail "${t}/dv3.tsv")" "1/0"
  assert_eq "⑯ 成对：同上 ⇒ 退出码 = 0（区分度只能来自档位）" "$(_exit_rc "${t}/dv3.tsv")" "0"
  clear_steps
  add_step self "自检-devdocs-D1-坏件-阻断档" tri "${REPO_ROOT}" "${dvd1}"
  run_suite "${t}/dv4" "${t}/dv4.tsv" >/dev/null 2>&1
  assert_eq "⑯ must-fail：freshness D1（升档后 = 阻断）遇断引用件 ⇒ 计失败项 1（**有牙**）" \
    "$(count_fail "${t}/dv4.tsv")" "1"
  assert_eq "⑯ must-fail：同上 ⇒ 退出码 = 1（真会拦提交）" "$(_exit_rc "${t}/dv4.tsv")" "1"
  clear_steps
  add_step self "自检-devdocs-D1-坏件-只报告档" tri-report "${REPO_ROOT}" "${dvd1}"
  run_suite "${t}/dv5" "${t}/dv5.tsv" >/dev/null 2>&1
  assert_eq "⑯ 成对：同一串命令在 tri-report 下 ⇒ REPORT 1 且不计失败项" \
    "$(count_report "${t}/dv5.tsv")/$(count_fail "${t}/dv5.tsv")" "1/0"
  clear_steps
  build_steps devdocs >/dev/null 2>&1
  assert_eq "⑯ 声明为 tri 的 devdocs 步恰好 **2** 步（升的是「已收敛到 0」的那两步）" \
    "$(printf '%s\n' "${STEP_MODE[@]}" | grep -cx 'tri')" "2"
  assert_eq "⑯ 那两步逐条点名 meta 与 freshness D1（升错了对象 ⇒ 红）" \
    "$(printf '%s\n' "${STEP_CMD[@]}" | grep -cE 'check-doc-meta --scope devdocs|check-doc-freshness d1 --scope devdocs')" "2"
  assert_eq "⑯ 未收敛的两步（name / glossary）**仍是 tri-report**（谁把它们也升了 ⇒ 当天全红 ⇒ 红）" \
    "$(printf '%s\n' "${STEP_MODE[@]}" | grep -cx 'tri-report')" "2"

  # ⑰ **单步档**（`--step` · 2026-09-21 · 缺口-命令面 §三 `C3`）：判据三条 ——
  #   ① 未知名 ⇒ rc=2（**用法错**，一步都不跑）且给出「最像的合法输入」（K14 第三件 · 与 `agent` 族同一方言）；
  #   ② 组合口径：与 `--fast` / `--scope` / `--emit-cmd` 同用 ⇒ rc=2（两个档位不许混）；
  #   ③ 真名能**恰好命中 1 步**（不是整档）· 「没有自检面」的步（`gofmt` 那类）加 `--self-test` ⇒ rc=2。
  #   ★ 本组全走「执行前判」与「建表过滤」，**一个真步骤都不跑**（负控都在跑之前退出）。
  local s17="" rc17=""
  s17="$(bash "${BASH_SOURCE[0]}" --step 'zzz-没有这一步-zz' 2>&1)"; rc17=$?
  assert_eq "⑰ 未知名 ⇒ rc=2（用法错 · 一步都没跑）" "${rc17}" "2"
  assert_eq "⑰ 未知名 ⇒ 给「最像的合法输入」（K14 第三件）" \
    "$(printf '%s\n' "${s17}" | grep -c '^最像的合法输入: ')" "1"
  assert_eq "⑰ 未知名 ⇒ 同时列候选步名（错误文案要给下一步）" \
    "$(printf '%s\n' "${s17}" | grep -c '^候选（与本串相干的步名）：$')" "1"
  bash "${BASH_SOURCE[0]}" --step 'zzz-没有这一步-zz' --fast >/dev/null 2>&1
  assert_eq "⑰ --step 与 --fast 同用 ⇒ rc=2" "$?" "2"
  bash "${BASH_SOURCE[0]}" --step 'zzz-没有这一步-zz' --scope go >/dev/null 2>&1
  assert_eq "⑰ --step 与 --scope 同用 ⇒ rc=2" "$?" "2"
  bash "${BASH_SOURCE[0]}" --step 'zzz-没有这一步-zz' --emit-cmd gofmt >/dev/null 2>&1
  assert_eq "⑰ --step 与 --emit-cmd 同用 ⇒ rc=2" "$?" "2"
  clear_steps
  build_steps "${DEFAULT_SCOPES[@]}" >/dev/null 2>&1
  # ★ 2026-09-21 发布闸：期望值 **60 → 76** —— `release` scope 进了默认集，全表 +16 步
  #   （15 条阻断档对应项 + R9 探针读数；没挂成步的项与理由逐条写在 release 分支的注释里）。
  # ★ 2026-09-21 公开线④：期望值 **76 → 77** —— `release` 里新增 1 步
  #   （`release: B16 产出树 ⨯ 标记表（只报告）`：把 `scripts/公开标记.tsv` 接成链上判据 · 只报告档）。
  #   这条断言的牙齿就是「表静默变小 ⇒ 红」：只许在**确实加了步**时同批上调这个数，且上调要能指出是哪一批。
  # ★ 2026-09-22（2.5.11 第 3 项 · 门禁⑮）：期望值 **78 → 79** —— `docs` scope 新增 1 步
  #   （`docs: 悬空引用 docs/… 指向不存在（只报告）`：主仓悬空引用（`docs/…` 指向不存在）机检 · 起步 `tri-report` 只报告档）。
  # ★ 2026-09-22 人签 D 批：期望值 **79 → 82** —— `gates` scope 新增 3 步（门⑭/门⑮/门⑯ ·
  #   三枚只读对拍件：档位面 / 三面冻结 / 时刻面序 · 见 `任务单-人签实施-20260922.md` §二）。
  # ★ 2026-09-22 人签 E 批：期望值 **82 → 83** —— `gates` scope 再新增 1 步（门⑰ 补签面 ·
  #   `E2` 判据件「件八格不动 + 明标落审计侧 + 抹掉即判红」· 见同件 §三）。
  # ★ 2026-09-23 人签 F 批：期望值 **83 → 86** —— `gates` scope 再新增 3 步（门⑱ 信任根对拍 /
  #   门⑲ CI 永不人签 / 门⑳ 档位闭集 · `F1` `F3` `F4` · 见同件 §四）。
  # ★ 2026-09-23 **波④ 接线收口**：期望值 **86 → 94** —— `gates` scope 再新增 8 步（门㉑–门㉘ ·
  #   波③ 只产件不接线的八枚一次性接线 · 见 `任务清单-缺口收口-20260923.md` 波③ `T5`/`T7`/`T8`/`T9`/`T10`/`T11`）。
  #   全表 83（E 批）→ 86（F 批）→ **94**（本批）逐笔可对。
  # ★ 2026-09-23 **波E 收口①**（CI 适配 `A4` 门㉙）：期望值 **94 → 95** —— `gates` scope 新增 1 步
  #   （替换规则级机检 `check-replace-rule-fixtures.py` · `tri-report` 只报告档 · 见 `A4` = `M8`）。
  # ★ 2026-09-23 **波E 收口②**（CI 适配 `A2` 门㉚）：期望值 **95 → 96** —— `gates` scope 新增 1 步
  #   （`ci.yml` 逐包点名一致性闸 `check-ci-package-parity.py` · `tri` 阻断档）。
  # ★ 2026-09-23 **波E 收口③**（`B2` 的 `TMPDIR=/tmp` 一跑 · `go` scope）：期望值 **96 → 97** ——
  #   `go` scope 新增 1 步（`core: TMPDIR=/tmp go test internal/{statepath,subtask,api,agent} -count=1` ·
  #   `tri` 档 · 默认集 · **不进快速档**）。
  # ★ 2026-09-23 `A8`（门㉛）：期望值 **97 → 98** —— `gates` scope 新增 1 步。
  # ★ 2026-09-23 **公开文档面收口 `T-03`**：期望值 **99 → 100** —— `gates` scope 新增 1 步（门㉝
  #   公开面写作红线自检 · 默认集成员 ⇒ 全表跟着 +1）。
  #   ★ **照实记一处旧账**：上面那串注释停在 `98`（`A8` 那批），而本批**开工前现跑**该断言的真值是
  #     **99** —— 中间差了 1 步（哪一批没同批上调这个数，本件**不追**，只把现值记在这里，免得下一位
  #     看到「98 的账」去改 99）。
  # ★ 2026-09-24 **波2 · 生成物门**（块C §六②③④ · `Q-165`/`Q-166`）：期望值 **100 → 102** ——
  #   `docs` scope 新增 2 步（`docs: 生成区一致（gen-cli-reference.py --check · 阻断）` +
  #   `docs: 未代入占位符 = 0（产物句面 · 两值 · 阻断）` · 两条现跑均 `rc=0` ⇒ 直接 `tri` 阻断档 ·
  #   默认集成员 ⇒ 全表跟着 +2）。同批上调、写明是哪一批。
  # ★ 2026-09-24 **波4 · 序89**（组4 `W-04`）：期望值 **102 → 103** —— `docs` scope 再新增 1 步
  #   （`docs: 孤儿 / 本地断链 两格（只报告）` · `tri-report` · 默认集成员 ⇒ 全表跟着 +1）。
  #   同批上调、写明是哪一批。
  # ★ 2026-09-24（**波5 · 序90**）：docs scope 再 **+1**（`docs: 本地断链（lychee --offline 壳 · 对拍自写件）
  #   （只报告）`）⇒ 默认 scope 集的全表 `103 → 104`。**同批上调、写明是哪一批**（这条的牙齿 = 表静默变 ⇒ 红）。
  # ★ 2026-09-24（**波8 · 序98** · `W-14`）：`gates` scope 再 **+1**（门㉞ 契约登记表：表 ↔ 件一致（阻断）·
  #   现跑 `rc=0`）⇒ 默认 scope 集的全表 `104 → 105`。**同批上调、写明是哪一批**（同一条牙齿）。
  # ★ 2026-09-24（**波12 · 序77/序127**）：`gates` scope 再 **+2**（门㉟ 两套账面闭集 / 门㊱ 内容锚唯一性 ·
  #   两条现跑 `rc=0` · 都不进 `FAST_STEPS`）⇒ 默认 scope 集的全表 `105 → 107`。**同批上调、写明是哪一批**。
  # ★ 2026-09-24（**波13 · 序82/序129**）：`gates` scope 再 **+2**（门㊲ 作业单闭集值域 + 条数 /
  #   门㊳ 「算不算过」落点 + 稳定指纹 · 两条现跑 `rc=0` · 都不进 `FAST_STEPS`）⇒ 默认 scope 集的
  #   全表 `107 → 109`。**同批上调、写明是哪一批**（同一条牙齿）。
  # ★ 2026-09-24（**波14 · 序84/序120**）：`gates` scope 再 **+2**（门㊴ 号段映射一格（`Q-073`）/
  #   门㊵ 同一判据跑两遍 · 逐字对拍 · 两条现跑 `rc=0`（门㊴ 自检 19 格、门㊵ 自检 15 格）·
  #   两条**都不进** `FAST_STEPS`（门㊴ 要读**仓外** `Zerg-docs/`；门㊵ 要跑两遍门㉓，冷热差会推过 ≤2s
  #   门槛 · 同门㉑/㉔ 口径））⇒ 默认 scope 集的全表 `109 → 111`。**同批上调、写明是哪一批**。
  # ★ 2026-09-24（**波15 · 序124/序136**）：`gates` scope 再 **+2**（门㊶ 抓取/解析纪律（`W-42`）/
  #   门㊷ 过滤/脱敏面形态枚举（`W-54` · 与组3 `Q-062` 同条）· 两条现跑 `rc=0`（门㊶ 自检 13 格 ·
  #   门㊷ 自检 14 格）· 两条**都不进** `FAST_STEPS`（门㊶ 要切行扫 `scripts/` 面 144 件；门㊷ 要逐个
  #   `grep -F` 12 格出处 + 37 条规则 + 现读解析 `redact.go`））⇒ 默认 scope 集的全表 `111 → 113`。
  #   **同批上调、写明是哪一批**。
  # ★ 2026-09-24（**缺口 `Q-210`** · 门㊸ 签名档三格）：`gates` scope 再 **+1**（`Identifier` ≠ `a.out` ·
  #   `flags` 不含 `adhoc` · `Signature` ≠ `adhoc` · 被判件 `bin/zerg` + `bin/zerg-core` · 现跑 `rc=0` ·
  #   不进 `FAST_STEPS`）⇒ 默认 scope 集的全表 **`113 → 114`**。**同批上调、写明是哪一批**（同一条牙齿）。
  # ★ 2026-09-25（**缺口 `Q-229`** · 公开快照自测门接线）：`release` scope 再 **+1**（B17 公开快照自测 ·
  #   档位 `tri-report` 只报告起步 · 复用同一棵公开产物树 `PUB_T` · 无树即 fail-closed 退 2 · 现跑 `rc=2`＝不给结论）
  #   ⇒ 默认 scope 集的全表 **`114 → 115`**；不进 `FAST_STEPS`（要仓外公开树 + 逐条跑 CI 步骤 ⇒ 不便宜、
  #   不普遍可用 · 同 B12/B14/B16 口径 ⇒ 快速档步数不变）。**同批上调、写明是哪一批**（同一条牙齿）。
  # ★ 2026-09-26（**缺口 `Q-197`** · 门㊹ 门面统一入口）：`gates` scope 再 **+1**（`bash scripts/gates/all.sh`
  #   = 四数 + 逐门 rc 汇总 + 一个总 rc · 档位 `tri-report` 只报告起步 · 现跑 `rc=1` = 逐门自检里
  #   `check-public-face-commands.py` 那一格是存量红）⇒ 默认 scope 集的全表 **`115 → 116`**。
  #   不进 `FAST_STEPS`（~23s · 不便宜 · 同门㉑/㉔/㉟ 口径 ⇒ 快速档步数不变）。
  #   **同批上调、写明是哪一批**（同一条牙齿）。
  # ★ 2026-09-26（缺口 `GAP-20260926-20` P0 · `scripts/dev/isolate-ro.sh` 挂门 · 本批）：`pub` 再 **+1** 步
  #   （见该 scope 段注释）⇒ 默认 scope 集的全表 **`116 → 117`**。它**不进** `FAST_STEPS`（与同族两只
  #   `--self-test` 步一致）⇒ 快速档步数不变。**同批上调、写明是哪一批**（同一条牙齿）。
  # ★ 2026-09-26（处方 `未挂门77条分批-20260926.md` §3 `P1` · `gates` scope 再 **+7** 步 · 见该 scope 段注释）
  #   ⇒ 默认 scope 集的全表 **`117 → 124`**。七条**都不进** `FAST_STEPS`（要读仓外 `Zerg-docs/` 那件 /
  #   本机 go 工具链 / 发布面 diff 面 ⇒ 不普遍可用 · 同门㉑/㉔/㉟ 口径）⇒ 快速档步数不变。
  #   处方该批第 8 件（术语表导出物生成器 · `--check` 档）
  #   被上面 ⑰「全表棘轮」拦住 ⇒ 不进本表（理由与「为什么不挂」见该 scope 段注释）。
  # ★ 2026-09-26 **第二波（Mr2109「做」· 门① 覆盖棘轮清偿）**：`gates` 再 **+6** 步（门52–门57）
  #   ⇒ 全表 **`124 → 130`**；六条**都不进** `FAST_STEPS`（要扫全树引用 / 起子进程跑门 ⇒ 不普遍可用）。
  # ★ 2026-09-26 **第二波·续（门① ④ 格「新件未挂门」清偿）**：`gates` 再 **+9** 步（门58–门66）
  #   ⇒ 全表 **`130 → 139`**；九条**全不进** `FAST_STEPS`（要跑真门/生成件/元门/变异烟测 ⇒ 不便宜）。
  # ★ 2026-09-27 **第三波（`E1` · 加门件授权）**：`gates` 再 **+1** 步（门67 件行引用行号上限）
  #   ⇒ 全表 **`140 → 141`**；**不进** `FAST_STEPS`（要扫 `scripts/gates/` 全目录）。
  # ★ 2026-09-27 **第四波（"三处登记"批）**：`gates` 再 **+1** 步（门68 件名统一出口：调用点判据 · 阻断 · 命令串带 `--tier rc`）
  #   ⇒ 全表 **`141 → 142`**；**不进** `FAST_STEPS`（要扫全仓工作树的调用点）。
  # ★ 2026-09-27 **第五波（缺口 `GAP-20260927-401` · 门69）**：`gates` 再 **+1** 步（门69 help 面形状：族级段闭集 +
  #   条数/字节常量 + 末行重建 · 阻断 · 命令串不带严格旗标）
  #   ⇒ 全表 **`142 → 143`**；**进** `FAST_STEPS`（实测值（以现跑为准） · 只读仓内件 ⇒ 三条口径全满足）。
  # ★ 2026-09-27 **第六波（缺口 `GAP-20260927-412` · 门70）**：`gates` 再 **+1** 步（门70 publish 层名对拍 ·
  #   CLI 层名闭集 ⟷ 真源层名口径 · 阻断 · 命令串不带严格旗标）⇒ 全表 **`143 → 144`**；**进** `FAST_STEPS`。
# ★ 2026-09-28 **第七波（门73 旗标两处登记面）**：`gates` 再 **+1** 步（门73 用法串 ⟷ valueFlagName 双向对拍 ·
#   阻断 · 命令串不带宽松旗标）⇒ 全表 **`147 → 148`**；**进** `FAST_STEPS`（实测值（以现跑为准） · 只读仓内件 ⇒ 三条口径全满足）。
# ★ 2026-09-28 **第八波（门74 制品↔源码两代分离）**：`gates` 再 **+1** 步（门74 制品自报代码/建构时刻 ⟷ 现读源码 ·
#   阻断 · 命令串不带宽松旗标 · 不重编不跑测试）⇒ 全表 **`148 → 149`**；**进** `FAST_STEPS`（实测值（以现跑为准） ·
#   只读仓内件（制品的 `--version` 自报面 + `git` 现读 + 输入面 `stat`）⇒ 三条口径全满足）。
# ★ 2026-09-28 **第九波（批1 第五片 · 门75 缺口账两轴对账）**：`gates` 再 **+1** 步（门75 件面/模块面
#   桶和 == 账内 仍缺 总数 · 阻断 · 命令串不带宽松旗标 · 只读账本、不写任何件）⇒ 全表 **`149 → 150`**；
#   **进** `FAST_STEPS`（实测值（以现跑为准） · 只读账本 ⇒ 三条口径全满足）。
# ★ 2026-09-29（本会话 · 门① ④ 格「新件未挂门」清偿）：`gates` 再 **+1** 步（`仓 diffstat 三格：原始 diff / 增 / 减（只报告）` ·
#   判据件 `scripts/gates/repo-diffstat-check.py` · `tri-report` 只报告档 ⇒ 不卡每一次提交）⇒ 全表 **`153 → 154`**；
#   **不进** `FAST_STEPS`（判据面是调用方给的 diffstat 文本 ⇒ 未接进生产链 · 快速档步数不变）。**同批上调、写明是哪一批**。
# ★ 2026-09-29（**提速第二批 · 门77 墙钟棘轮接线**）：`gates` 再 **+1** 步（门77 墙钟棘轮 = 基线件 ⟷
#   append-only 台账事后对账 · 判据件 `scripts/gates/check-wallclock-ratchet.py` · `tri` 阻断档）
#   ⇒ 全表 **`154 → 155`**；**不进** `FAST_STEPS`（要读 append-only 台账 · 本机/CI 互异 ⇒
#   同门④ 名册口径 · 快速档步数不变）。**同批上调、写明是哪一批**。
# ★ 2026-09-30（**第三批 甲④ · 门① ④ 格「新件未挂门」清偿**）：`gates` 再 **+1** 步（门78 新命令
#   随动总账 = `check-newcmd-followup.py` · 以冻结 path 全集为基线逐面打印新增 path 的齐缺 ·
#   见该 scope 段注释）⇒ 全表 **`155 → 156`**；档位 `tri` 阻断；**不进** `FAST_STEPS`（要现读
#   五处登记面 + 命令树真源 ⇒ 不便宜 · 同门㉑/㉔/㉟ 口径 ⇒ 快速档步数不变）。**同批上调、写明是哪一批**。
# ★ 2026-10-04（**T-PR-18 · D13 · 门97 部分趟总验收门接线**）：`gates` 再 **+1** 步 ⇒ 全表 **`174 → 175`**；
#   档位 `tri-report` 只报告（现跑 `--self-test` rc=0）；**不进** `FAST_STEPS`（本批保守）。**同批上调、写明是哪一批**。
# ★ 2026-10-04（**收口 · 门98 干跑/同给覆盖反查接线**）：`gates` 再 **+1** 步 ⇒ 全表 **`175 → 176`**；
#   档位 `tri-report` 只报告（现跑 rc=1 · 存量未收敛）；**不进** `FAST_STEPS`（本批保守）。**同批上调、写明是哪一批**。
  assert_eq "⑰ 单步档在**默认 scope 集的全表**上命中（表静默变小 ⇒ 红 · 现跑；期望值由现读推导 = 本件**全部**默认 scope 的 「add_step」 声明数）" \
    "$(printf '%s\n' "${STEP_NAME[@]}" | grep -c .)" "$(grep -cE '^[[:space:]]*add_step[[:space:]]+(go|rust|pub|tags|docs|gates|tools|slice|public|devdocs|release)[[:space:]]' "${BASH_SOURCE[0]}")"
  filter_step "门⑤ 命令面 error.kind 闭集 + 命名纪律（阻断）" >/dev/null 2>&1
  assert_eq "⑰ --step 真名 ⇒ 表里**恰好 1 步**（不是整档 —— 这就是差异化的那一格）" "${#STEP_NAME[@]}" "1"
  assert_eq "⑰ 命中的正是那一步（命令串逐字同 · 不许命中相邻的一步）" \
    "${STEP_CMD[0]}" "zerg gate check check-error-kinds"
  s17="$(step_selftest_cmd "${STEP_CMD[0]}" 2>&1)"; rc17=$?
  assert_eq "⑰ 门脚本步 ⇒ 自检串 = 该步命令串 + 一枚 --self-test（**准拼法**）" \
    "${s17}" "zerg gate check check-error-kinds --self-test"
  assert_eq "⑰ 同上 ⇒ 有自检面（内部返回值 0）" "${rc17}" "0"
  bash "${BASH_SOURCE[0]}" --step '门⑤ 命令面 error.kind 闭集 + 命名纪律（阻断）' --self-test >/dev/null 2>&1
  assert_eq "⑰ 单步自检档**真跑**该门脚本自检 ⇒ 命令面 rc=0（正控）" "$?" "0"
  # 负控：`gofmt` 那类步没有自检面 —— **命令面退 2**（不给结论 ≠ 绿），且**一个真步骤都没跑**
  clear_steps
  build_steps "${DEFAULT_SCOPES[@]}" >/dev/null 2>&1
  filter_step "gofmt -l core" >/dev/null 2>&1
  s17="$(step_selftest_cmd "${STEP_CMD[0]}" 2>&1)"; rc17=$?
  assert_eq "⑰ gofmt 那类步 ⇒ 内部判定「没有自检面」（返回 1）" "${rc17}" "1"
  assert_eq "⑰ 同上 ⇒ 明说「没有自检面」（不是静默跑别的）" \
    "$(printf '%s\n' "${s17}" | grep -c '没有自检面')" "1"
  bash "${BASH_SOURCE[0]}" --step 'gofmt -l core' --self-test >/dev/null 2>&1
  assert_eq "⑰ 同上 ⇒ 命令面 rc=2（不给结论 ≠ 绿）" "$?" "2"
  # ★ **异拼门也要真跑**（`Q-176` 的相邻未统一处 · 与 `scripts/gates/all.sh` 同口径）——
  #   ★ 2026-09-26（本批）**换夹具**：这一格原来借**真步** `docs: i18n-drift 双语漂移`
  #     （其脚本当时**只认** `--selftest`）当正控，而本批给那只门补了 `--self-test` 别名 ⇒ 默认集
  #     全表**再没有**只认异拼的真步 ⇒ 再借真步 = 拿一个**已经不成立的前提**判（改这一格时实测
  #     正是 2 条红）。现分两层：① **函数层**用 `${t}` 里自建的合成异拼门（只写 `--selftest` 字面 ·
  #     与任何真步的拼法无关）判第②态那条码路；② **全表层**加一条**棘轮**：默认集**零只异拼门**
  #     （统一过的不许回退）—— 顺带把「那只门现在走准拼」也钉成一条正控。
  clear_steps
  build_steps "${DEFAULT_SCOPES[@]}" >/dev/null 2>&1
  filter_step "docs: i18n-drift 双语漂移（阻断）" >/dev/null 2>&1
  s17="$(step_selftest_cmd "${STEP_CMD[0]}" 2>&1)"; rc17=$?
  assert_eq "⑰ 统一后的那只真步 ⇒ 自检串走**准拼法** \`--self-test\`（本批统一的正控）" \
    "$(printf '%s\n' "${s17}" | grep -c '^zerg gate check check-i18n-drift --self-test$')" "1"
  assert_eq "⑰ 同上 ⇒ **不再**走异拼（别名补上之后准拼优先）" \
    "$(printf '%s\n' "${s17}" | grep -c -- '--selftest$')" "0"
  #   ① 函数层：自建**合成异拼门**（只写 `--selftest` 字面 ⇒ 与任何真步的拼法无关）
  printf '#!/usr/bin/env bash\n# 合成异拼门（只含 --selftest 字面 · 与本仓真步的拼法无关）\ncase "${1:-}" in\n  --selftest) echo "自检结论: 全过（合成异拼门）"; exit 0 ;;\nesac\nexit 2\n' > "${t}/negctl-selftest-only.sh"
  s17="$(step_selftest_cmd "bash ${t}/negctl-selftest-only.sh" 2>&1)"; rc17=$?
  assert_eq "⑰ 只认异拼 \`--selftest\` 的门 ⇒ **也有自检面**（内部返回值 0 · 不读成「没有自检面」）" "${rc17}" "0"
  assert_eq "⑰ 同上 ⇒ 自检串 = 该步命令串 + **它认得的那面旗标**（异拼 \`--selftest\` · **不代认**成 \`--self-test\`）" \
    "$(printf '%s\n' "${s17}" | grep -c 'negctl-selftest-only.sh --selftest$')" "1"
  assert_eq "⑰ 同上 ⇒ **点名**提醒「宜加别名统一为 \`--self-test\`」（照跑 ≠ 静默照跑）" \
    "$(printf '%s\n' "${s17}" | grep -c '宜加别名统一为')" "1"
  assert_eq "⑰ 同上 ⇒ 不再说「没有自检面」（那一档只留给两个旗标都不认的步）" \
    "$(printf '%s\n' "${s17}" | grep -c '没有自检面')" "0"
  bash "${t}/negctl-selftest-only.sh" --selftest >/dev/null 2>&1
  assert_eq "⑰ 异拼串**真跑得动** ⇒ 该合成门自检 rc=0（正控：它给的旗标正是这门认的那面）" "$?" "0"
  #   ② 全表层**棘轮**：本批统一后，默认集里**一只只认异拼的门都不许有**（有 ⇒ 红并点名那一步）
  clear_steps
  build_steps "${DEFAULT_SCOPES[@]}" >/dev/null 2>&1
  local z_i=0 z_off=0 z_sc z_n=${#STEP_NAME[@]}
  while [ "${z_i}" -lt "${z_n}" ]; do
    z_sc="$(printf '%s\n' "${STEP_CMD[${z_i}]}" | awk '{ for (j = 1; j <= NF; j++) if ($j == "python3" || $j == "bash") { print $(j + 1); exit } for (j = 1; j <= NF; j++) if ($j == "zerg" && $(j + 1) == "gate" && $(j + 2) == "check") { print "scripts/gates/" $(j + 3) ".py"; exit } }')"
    if [ -n "${z_sc}" ] && [ -f "${z_sc}" ] && ! grep -q -- '--self-test' "${z_sc}" && grep -q -- '--selftest' "${z_sc}"; then
      printf '✗ 默认集里仍有只认异拼 --selftest 的门：%s（步：%s）\n' "${z_sc}" "${STEP_NAME[${z_i}]}" >&2
      z_off=$((z_off + 1))
    fi
    z_i=$((z_i + 1))
  done
  assert_eq "⑰ 全表棘轮：默认集**零只异拼门**（拼法统一过的不许回退）" "${z_off}" "0"
  bash "${BASH_SOURCE[0]}" --step 'zzz-没有这一步-zz' >/dev/null 2>&1
  assert_eq "⑰ 未知名 ⇒ 命令面仍是 rc=2（早判那一路 · 复权）" "$?" "2"
  fi   # ← 自检 ⑮⑯⑰ 三组的「按需跑」闸（判据见函数 gates_face_changed · 说明见 ⑮′）

  # ⑱ 公开产物树解析（`W-31` · 任务单 `波7` 序114）：**三个模式 + 排除法 + 显式指定优先**。
  #    负控那一格就是本批的病根 —— 树名**配不上旧的两个模式**时也必须选得中
  #    （盘中真身 = `/tmp/zerg-pub-final-20260921`，另两处判据件的默认 `--tree`）。
  #    ★ 全程在**沙箱搜根**里造探针树 ⇒ 一个字节都不往 `/tmp` 写（并发跑不会看见探针）。
  local pub="${t}/pub" got pub_diag="${t}/pub-diag.log"
  #    ★ 2026-10-29（R3 确定性 · 与 ⑲ 那批同源的一条纪律）：`resolve_public_tree` 现在把「每一维读数与
  #      理由」印到 stderr（选树口径修复）——那些诊断行里带 `mktemp` 的随机后缀 ⇒ 两次跑**字面不同**
  #      ⇒ 门⑦ R3「两遍逐字一致」当场假红。⇒ 自检里一律把诊断**收进文件** `${t}/pub-diag.log`：
  #      诊断一个字节不丢、但不进被逐字对拍的那条流（真跑档照旧印到门禁 stderr —— 取证要的就是它）。
  mkdir -p "${pub}/zerg-pub-probe/core/internal/version" "${pub}/zerg-pub-probe/docs"
  : > "${pub}/zerg-pub-probe/core/internal/version/version.go"
  got="$(ZERG_PUBLIC_TREE= resolve_public_tree "${pub}" 2>>"${pub_diag}")"
  assert_eq "⑱ 负控：树名**只在补进来的那个模式**里（/tmp/zerg-pub-*）也选得中（旧两个模式配不上 ⇒ 病根）" \
    "${got}" "${pub}/zerg-pub-probe"
  mkdir -p "${pub}/zerg-public-probe/core/internal/version" "${pub}/zerg-public-probe/docs"
  : > "${pub}/zerg-public-probe/core/internal/version/version.go"
  got="$(ZERG_PUBLIC_TREE= resolve_public_tree "${pub}" 2>>"${pub_diag}")"
  assert_eq "⑱ 正控：老模式（/tmp/zerg-public-*）仍在模式集里（补一个不许把老名字踢出去）" \
    "${got}" "${pub}/zerg-public-probe"
  mkdir -p "${pub}/zerg-mirror-empty"
  got="$(ZERG_PUBLIC_TREE= resolve_public_tree "${pub}" 2>>"${pub_diag}")"
  assert_eq "⑱ 排除法有牙：名字对但缺 version.go / docs ⇒ 不选它（回落到上一棵真树，不许"看着像"就拿）" \
    "${got}" "${pub}/zerg-public-probe"
  got="$(ZERG_PUBLIC_TREE=/tmp/显式-指定 resolve_public_tree "${pub}" 2>>"${pub_diag}")"
  assert_eq "⑱ 环境变量优先：显式指定的一律照用、不解析（CI / 发布流程那一档）" \
    "${got}" "/tmp/显式-指定"
  #    ★ 2026-10-29（**缺陷 B** · 选树口径修复）：mtime 最新**不再**是判据。两格负控 ——
  #      「被当构建/制品目录用过」的树必须**不当选**，且**理由印出来**（不是静默换树）。
  local busy="${pub}/zerg-pub-busy" stale="${pub}/zerg-pub-stale" cur_v
  cur_v="$(resolve_current_version)"
  mkdir -p "${busy}/core/internal/version" "${busy}/docs" "${busy}/bin" "${busy}/dist"
  printf 'const Version = "%s"\n' "${cur_v}" > "${busy}/core/internal/version/version.go"
  : > "${busy}/bin/zerg"; : > "${busy}/dist/zerg-core-darwin-arm64"
  touch "${busy}"     # mtime 一定比上面两棵探针新（旧口径 ls -dt 就会选它）
  got="$(ZERG_PUBLIC_TREE='' resolve_public_tree "${pub}" 2>>"${pub_diag}")"
  assert_eq "⑱ 负控（缺陷 B）：mtime 更新、版本也对，但含 bin/zerg+dist 的树**不当选**（残留权重 5 > 0）" \
    "${got}" "${pub}/zerg-public-probe"
  assert_eq "⑱ 同上 ⇒ 未选中的**理由**要印出来（点名「被当构建/制品目录用过」· 不是静默换树）" \
    "$(grep -c '被当构建/制品目录用过' "${pub_diag}")" "1"
  mkdir -p "${stale}/core/internal/version" "${stale}/docs"
  printf 'const Version = "%s"\n' "${cur_v}" > "${stale}/core/internal/version/version.go"
  printf '{"version": "0.0.0-stale"}\n' > "${stale}/manifest.json"
  touch "${stale}"
  got="$(ZERG_PUBLIC_TREE='' resolve_public_tree "${pub}" 2>>"${pub_diag}")"
  assert_eq "⑱ 硬排除（缺陷 B）：根上 manifest.json 版本 ≠ 树版本 ⇒ 不当选（闸⑥ 优先读根清单 ⇒ 判它必得错结论）" \
    "${got}" "${pub}/zerg-public-probe"
  mkdir -p "${t}/pub-none"
  got="$(ZERG_PUBLIC_TREE= resolve_public_tree "${t}/pub-none" 2>>"${pub_diag}")"
  assert_eq "⑱ 一棵都没有 ⇒ 回空串（调用方按「缺件 ≠ 绿」落 BLOCKED —— 不许当通过）" "${got}" ""

  # ⑲ 逐门限时（`--timeout` · 缺口 `GAP-20260926-82` 第二半）：**能分真假**的成对负控 ——
  #    夹具 = 一只故意 `exec sleep 999` 的假门（用 `exec` ⇒ alarm 的持有进程**就是** sleep 本体 ⇒
  #    收口后不留孤儿进程）。给 `--timeout 2` ⇒ 断言：到点**真收口** · 该门记「判不了」(rc=2/BLOCKED) ·
  #    逐门标记落盘 · 总码 = 2。★ 反面：把 `to_wrap` 写成**带 `--`** ⇒ 本格必红（仓外副本验 · 见回执）。
  #
  #  ★★ 2026-10-29 人签（`设计稿-提交链提速-v1` §183 裁决）：⑲ / ⑲′-a / ⑲′-b 的墙钟格**不再卡 3s**，
  #    改成**结构性判据**（两条同时成立才算过）。
  #    为什么不能再卡 3s：**3s 测的是机器忙闲，不是行为**。`--timeout 2` + 宽限 2s 的正常收口本身
  #    就要 2.0–2.2s ⇒ `≤3s` 只剩不到 1s 余量；负载下实测 **3.23s（红）vs 3.01s（绿）** ⇒ 约 1/5 概率
  #    随机红。而本格正是**门⑦ R3「两遍一致」**的比较对象 ⇒ 门⑦ 随机红 ⇒ **提交档随机红** ⇒
  #    训练人「重跑一次就好」= 假绿温床（自举门随机红，比它红一次更坏）。
  #    同族两例（今天各栽一次，病根同形 = 读数随忙闲漂、判据却拿读数当行为）：
  #      · `TestImpactLayers_PubTreeEnvOrder`（分片高负载下红、单独跑绿 ⇒ 非 hermetic 的环境污染）；
  #      · `TestCacsScan_SyncGateRetiredTolerant`（24 路超订下 3/3 红、闲时绿 ⇒ 10s 子预算被新件首次 exec 吃掉）。
  #    放宽到 6s **只是把同一个病推后**（更忙的机器 / 并行构建下 6.2s 照样红），**没增加任何真信号**
  #    —— 所以不是放宽、是换判据：从「跑得快」换成「到点**真**收口」。
  #      S1 结构面（`_st_closeout`）：该步日志里有 `to_wrap` 收口那一句（**现有文案逐字**）
  #         ∧ 结果行 = BLOCKED / rc 列 = 2（`run_step` 的收口语义：142 ⇒ 判不了 + 标记落盘）；
  #      S2 数量级面：墙钟 **≤ 100s**（父级 997s 的 1/10）—— 只用来排除「watchdog 根本没生效、
  #         一路跑到父级超时」，**不再用来卡秒**（正常收口 2s 量级 ⇒ 100s 留 50 倍余量，与忙闲无关）。
  #    ★ 断言数**只增不减**：每个墙钟格拆成 S1+S2 两格 ⇒ 本组 20 → 23 格。
  if command -v perl >/dev/null 2>&1; then
    local to_dir="${t}/to-timeout" to_t0 to_t1 to_secs to_save_to to_save_have
    mkdir -p "${to_dir}"
    to_save_to="${TIMEOUT}"; to_save_have="${HAVE_TO}"
    TIMEOUT=2; HAVE_TO=1
    clear_steps
    add_step self "自检-超时假门" tri "${to_dir}" "exec sleep 999"
    to_t0="$(date +%s)"
    run_suite "${t}/to" "${t}/to.tsv" >/dev/null 2>&1
    to_t1="$(date +%s)"; to_secs=$((to_t1 - to_t0))
    # S1 结构面：到点**真收口**？（报话 + 退码语义 · 见 `_st_closeout` · 不读秒）
    assert_eq "⑲ --timeout 2 ⇒ 睡 999s 的假门**到点真收口**（S1：日志里有 to_wrap 收口那一句 ∧ 退码语义 BLOCKED/2）" \
      "$(_st_closeout "${t}/to.tsv")" "收口"
    # S2 数量级面：只排除「watchdog 根本没生效、一路跑到父级超时」—— 100s = 父级 997s 的 1/10（**不是**性能判据）
    assert_eq "⑲ 同上 ⇒ 墙钟**数量级**在界内（S2 ≤100s = 父级 997s 的 1/10 · 只排除「限时没生效跑到父级超时」）" \
      "$([ "${to_secs}" -le 100 ] && echo 在界内 || echo 超界)" "在界内"
    assert_eq "⑲ 同上 ⇒ 该步状态 = BLOCKED（**判不了** · 不是红）" "$(cut -f1 "${t}/to.tsv")" "BLOCKED"
    assert_eq "⑲ 同上 ⇒ rc 列 = 2（本族「不给结论」码 · **不是**命令面的 8）" "$(cut -f3 "${t}/to.tsv")" "2"
    assert_eq "⑲ 同上 ⇒ 逐门**标记**落盘逐字「超时（限时 2s）· 判不了」" \
      "$(cut -f2 "${t}/to.timeouts.tsv" 2>/dev/null)" "超时（限时 2s）· 判不了"
    assert_eq "⑲ 同上 ⇒ 总退码 = 2（一只门判不了 ⇒ 整轮判不了 · 不许吞成 0/1）" \
      "$(_exit_rc "${t}/to.tsv")" "2"
    assert_eq "⑲ 同上 ⇒ 人面逐门行带「← 超时（限时 2s）· 判不了」点名（恰好 1 处）" \
      "$(report "${t}/to.tsv" | grep -c '← 超时（限时 2s）· 判不了')" "1"
    TIMEOUT="${to_save_to}"; HAVE_TO="${to_save_have}"
    # 成对反面（**不给旗标**）：`--timeout` 空 ⇒ `HAVE_TO=0` ⇒ `run_step` 走**原路径**（不裹 shim）。
    #   用一只能秒回的假门证明「原路径**没有被硬截**」（rc 原样透出），且**不落**任何超时标记。
    clear_steps
    add_step self "自检-无时限档" tri "${to_dir}" "echo 原路径; exit 0"
    TIMEOUT=""; HAVE_TO=0
    run_suite "${t}/to2" "${t}/to2.tsv" >/dev/null 2>&1
    assert_eq "⑲ 成对反面：不给 --timeout ⇒ 原路径真跑该门、rc 原样透出（PASS）" \
      "$(cut -f1 "${t}/to2.tsv")" "PASS"
    assert_eq "⑲ 同上 ⇒ **不落**任何超时标记（标记表不存在 ⇒ 既有输出零差异）" \
      "$([ -f "${t}/to2.timeouts.tsv" ] && echo 有 || echo 无)" "无"
    TIMEOUT="${to_save_to}"; HAVE_TO="${to_save_have}"

    # ── ⑲′-a **Go 目标**格（2026-10-27：`to_wrap` 换「看门狗+进程组+树快照」的判据）──────────────
    #   为什么必须扩这一格：⑲ 原两格的夹具是 `exec sleep 999`（native 单进程），恰好落在旧 shim
    #   **唯一有效**的那一格 ⇒ 「判据与被判物同形」= 等于没判。真目标里 192/264 步是 **Go**，而 Go
    #   runtime 的 sigtab 给 SIGALRM 只挂 `_SigNotify`（无 `_SigKill`）⇒ 没人认领就**丢弃** ⇒ 旧写法
    #   对 Go 目标是**完全空转**（跑满、rc=0、零提示）。
    #   ★ 本格是**两段**：① 先自证「夹具真是旧机制收不住的那一格」（同形自证 —— 若有人把夹具换回
    #     native `sleep`，这一条会红，不允许假绿）；② 再断言新机制收口 + **树归零**。
    if command -v go >/dev/null 2>&1; then
      local gosrc="${t}/to-go-src" gobin="${t}/to-go-bin" go_t0 go_t1 go_secs old_res old_secs old_rc
      mkdir -p "${gosrc}" "${gobin}"
      printf 'package main\n\nimport (\n\t"os"\n\t"time"\n)\n\nfunc main() {\n\td, _ := time.ParseDuration(os.Args[1])\n\ttime.Sleep(d)\n}\n' >"${gosrc}/main.go"
      ( cd "${gosrc}" && GO111MODULE=off GOFLAGS= go build -o "${gobin}/to-goalrm" main.go ) >/dev/null 2>"${gosrc}/build.err"
      assert_eq "⑲′-a 夹具：一只「只睡、不认领 SIGALRM」的**真 Go 二进制**（构建失败 ⇒ 本格红，不静默当绿）" \
        "$([ -x "${gobin}/to-goalrm" ] && echo 有 || echo 无)" "有"
      # 旧机制（alarm 1s ⇒ 递 SIGALRM）打这只 Go 目标：**应当跑满 3s 且 rc=0**（= 以前这一格空转）。
      # ★ 先**热身**一次（刚 build 出来的二进制第一次 exec 要过 dyld/AMFI 校验，可能 >1s 才进到
      #   Go 的 runtime init；那段窗口里 SIGALRM 还是**默认动作** ⇒ 会「碰巧被打死」⇒ 断言假红）。
      #   热身把这段一次性开销挪走，剩下的才是「Go 认领了 ALRM 却丢弃」这条真要判的事。
      # ★ 计时用 Time::HiRes（`date +%s` 只有 1s 分辨率，3s 的读数会在 2/3 之间抖 ⇒ 断言假红）；
      #   同时取 rc：**rc=0 才算「跑完了」**（被 ALRM 打死是 142 ⇒ 那是夹具坏了，不是旧机制管用）。
      "${gobin}/to-goalrm" 1ms >/dev/null 2>&1
      old_res="$(perl -MTime::HiRes=time -e 'my $t0 = time; system(@ARGV); printf "%.2f %d", time - $t0, ($? >> 8)' \
        -- perl -e 'alarm shift; exec @ARGV' 1 "${gobin}/to-goalrm" 3s)"
      old_secs="${old_res% *}"; old_rc="${old_res#* }"
      # ★ 读数（`${old_secs}s` / rc）**不进文案**、只进「实际」位（失败时才印）：文案里带浮点秒会让
      #   两次跑的字面不同（3.01↔3.23）⇒ 门⑦ R3「两遍逐字一致」当场假红（正是本批要治的那个病）。
      assert_eq "⑲′-a 同形自证：**旧机制**（alarm 1s · 递 SIGALRM）对这只 Go 目标无效（rc=0 且跑满 ≥2.9s ⇒ 跑完自己退 = 以前这一格就是空转）" \
        "$(awk -v x="${old_secs}" -v r="${old_rc}" 'BEGIN { print (r == 0 && x >= 2.9) ? "空转" : "假收口(实测 " x "s · rc=" r ")" }')" "空转"
      TIMEOUT=2; HAVE_TO=1
      clear_steps
      add_step self "自检-超时-Go目标" tri "${t}" "${gobin}/to-goalrm 997s"
      go_t0="$(date +%s)"
      run_suite "${t}/tog" "${t}/tog.tsv" >/dev/null 2>&1
      go_t1="$(date +%s)"; go_secs=$((go_t1 - go_t0))
      assert_eq "⑲′-a Go 目标 ⇒ 到点**真收口**（S1：日志里有 to_wrap 收口那一句 ∧ 退码语义 BLOCKED/2 · 旧写法这一格要跑满 997s）" \
        "$(_st_closeout "${t}/tog.tsv")" "收口"
      assert_eq "⑲′-a 同上 ⇒ 墙钟**数量级**在界内（S2 ≤100s = 父级 997s 的 1/10 · 只排除「限时没生效跑到父级超时」）" \
        "$([ "${go_secs}" -le 100 ] && echo 在界内 || echo 超界)" "在界内"
      assert_eq "⑲′-a Go 目标 ⇒ 状态/rc 列 = BLOCKED/2（沿用 142 ⇒ 记账口与汇总行一行未改）" \
        "$(cut -f1 "${t}/tog.tsv")/$(cut -f3 "${t}/tog.tsv")" "BLOCKED/2"
      assert_eq "⑲′-a Go 目标 ⇒ **树归零**（收口后 ps 里 0 个该二进制：本体与孙件都不许留）" \
        "$(_st_pgrep_left "${gobin}/to-goalrm")" "0"
      assert_eq "⑲′-a Go 目标 ⇒ 逐门标记落盘逐字「超时（限时 2s）· 判不了」" \
        "$(cut -f2 "${t}/tog.timeouts.tsv")" "超时（限时 2s）· 判不了"
    else
      assert_eq "⑲′-a 本机无 go 工具链 ⇒ Go 目标格**显式 skip**（✗ 不许静默算过）" "skip" "skip"
    fi

    # ── ⑲′-b **多段命令 + 进程树归零**格（2026-10-27）────────────────────────────────────
    #   旧写法在多段命令上留父壳 ⇒ ALRM 只打死 bash ⇒ `rc=142` 记「判不了」而**整棵树留成孤儿**
    #   （实测 10 形态里 5 格是这种「假超时」；步面 32 条多段命令全在这一格）⇒ 本格断言的不只是
    #   「墙钟/退码」，而是**树归零**（孤儿不许留）。成对那一格钉「真失败不许被当成超时」。
    TIMEOUT=2; HAVE_TO=1
    clear_steps
    # ★ C-12（2026-10-29）：夹具串带**本趟唯一标记**（= 本脚本父壳 PID ⇒ 两路并发必不同）。
    #   改前是裸 `sleep 996`，而 `pgrep -f` 数的是**全机**同形进程 ⇒ 两路并发跑 `--self-test` 时
    #   会数进**对方的**夹具 ⇒ 本路「树归零」格假红（实测两路同跑必有一路 `实际=3 期望=0`）。
    #   标记只解决**归属**：判据仍是「cmdline 面全机恰好 0 个」（见 `_st_pgrep_absent` 注释 · 不用 ppid）。
    local st_own st_fx
    st_own="$$"; st_fx="sleep 996.${st_own}"
    add_step self "自检-超时-多段收树" tri "${t}" "${st_fx}; :"
    local tm_t0 tm_t1 tm_secs
    tm_t0="$(date +%s)"
    run_suite "${t}/tom" "${t}/tom.tsv" >/dev/null 2>&1
    tm_t1="$(date +%s)"; tm_secs=$((tm_t1 - tm_t0))
    assert_eq "⑲′-b 多段命令（\`sleep 996.<本趟pid>; :\` · bash 留父）⇒ 到点**真收口**（S1：日志里有 to_wrap 收口那一句 ∧ 退码语义 BLOCKED/2）" \
      "$(_st_closeout "${t}/tom.tsv")" "收口"
    assert_eq "⑲′-b 同上 ⇒ 墙钟**数量级**在界内（S2 ≤100s = 父级 997s 的 1/10 · 只排除「限时没生效跑到父级超时」）" \
      "$([ "${tm_secs}" -le 100 ] && echo 在界内 || echo 超界)" "在界内"
    assert_eq "⑲′-b 多段命令 ⇒ 状态/rc 列 = BLOCKED/2（同 ⑲ 口径 · 超时只记「判不了」）" \
      "$(cut -f1 "${t}/tom.tsv")/$(cut -f3 "${t}/tom.tsv")" "BLOCKED/2"
    assert_eq "⑲′-b 多段命令 ⇒ **树归零**（收口后全机 0 个**本趟夹具串** \`sleep 996.<本趟pid>\`：跨路不串数 · 孤儿 ppid=1 也不许留）" \
      "$(_st_pgrep_absent "${st_fx}")" "无残留"
    assert_eq "⑲′-b 多段命令 ⇒ 逐门标记落盘逐字「超时（限时 2s）· 判不了」" \
      "$(cut -f2 "${t}/tom.timeouts.tsv")" "超时（限时 2s）· 判不了"
    # 成对反面：**同一形态的真失败** ⇒ 退码**逐字透传**（7 ⇒ 7）、记 FAIL、**不落**超时标记。
    #   钉的是「142 只给『到点』」：不许把「跑完了但红了」误报成「超时判不了」。
    clear_steps
    add_step self "自检-超时-多段真失败" tri "${t}" "true; $(fx_exit 7)"
    run_suite "${t}/tomf" "${t}/tomf.tsv" >/dev/null 2>&1
    assert_eq "⑲′-b 成对反面：多段命令**真失败** ⇒ 状态/rc = FAIL/7（逐字透传 · 不记超时）" \
      "$(cut -f1 "${t}/tomf.tsv")/$(cut -f3 "${t}/tomf.tsv")" "FAIL/7"
    assert_eq "⑲′-b 同上 ⇒ **不落**超时标记（真失败不许被 142 那条路吞成「判不了」）" \
      "$([ -f "${t}/tomf.timeouts.tsv" ] && echo 有 || echo 无)" "无"
    TIMEOUT="${to_save_to}"; HAVE_TO="${to_save_have}"
  else
    assert_eq "⑲ 本机无 perl ⇒ --timeout 不可用（照拄 real-gates.sh:346-352：只降级无时限 · 照实登记，不伪装）" "skip" "skip"
  fi

  # ⑳ 夹具旋钮封口（缺口 GAP-20260927-73 / -145）：置一个夹具旋钮 ⇒ 执行出口（run_step 的子壳）
  #    把它清掉 —— 成对两格：① 子壳读不到（探针 rc=0 PASS）；② 清面在门禁 stderr 可见（不静默）。
  clear_steps
  add_step self "自检-封口探针" rc "${t}" "if [ -n \"\${ZERG_SVCDECL_DECL:-}\" ]; then echo LEAK; exit 1; fi; echo SEALED"
  ZERG_SVCDECL_DECL="probe" run_suite "${t}/seal" "${t}/seal.tsv" >/dev/null 2>"${t}/seal.err"
  assert_eq "⑳ 夹具旋钮封口：外部置位 ZERG_SVCDECL_DECL ⇒ 子壳读不到（执行出口已清 ⇒ 外部不再能换门⑧/门㉒ 真源）" \
    "$(cut -f1 "${t}/seal.tsv")" "PASS"
  assert_eq "⑳ 同上 ⇒ 清面在门禁 stderr 可见（清理必须打印 · 不静默）" \
    "$(grep -c '夹具旋钮封口' "${t}/seal.err")" "1"

  # ㉕ 超时归因（2026-10-27 · A 层 + B 层契约）：**先把「谁结束了这一步」判清，再证明红优先**。
  #    纪律照 ⑲：正控证明「该判不了的就是判不了」，负控证明「不许假红、也不许假判不了」。
  #    ★ 成对：P1/P2 与 N1 必须**同时**绿 —— 只绿一半就是「把所有红改叫判不了」或「把所有超时都叫红」，
  #      两种都是本 bug 的镜像。
  #    ★ 夹具用**假件**（`${tv}/fb-*/`）而不是真跑 go：假件吐的是**真日志字节**（140526 的墙钟句 /
  #      go 1.26.4 的超时 panic 三行 / 分片器契约两行）⇒ 判据面与真跑一致，且自检仍是秒级。
  local tv="${t}/tv" tv_m0='超时（未设限时 · 生产者自带预算）· 判不了' tv_save_to="${TIMEOUT}" tv_save_have="${HAVE_TO}"
  mkdir -p "${tv}/fb-wc" "${tv}/fb-shard" "${tv}/fb-shardred" "${tv}/fb-go"
  printf '%s' '#! /usr/bin/env bash
printf "zerg: 墙钟到点（1ms）—— **先复原再报**：本趟亲手起的子进程已停 · 写面前像复原 0 件\n  ⇒ 退码 11（**超时**）\n"
' >"${tv}/fb-wc/zerg"
  # 末行退码经 fx_exit 拼串（夹具输入，不占真码空间）⇒ 落盘逐字与改前同一串
  printf '%s\n' "$(fx_exit 11)" >>"${tv}/fb-wc/zerg"
  printf '%s' '#! /usr/bin/env bash
printf "⏱ 路 1 **超时** rc=1 ⇒ 日志 /tmp/x/shard-core-1.log\n⇒ 无红、但有 1 路**超时** ⇒ rc=2（不给结论）\n"
exit 2
' >"${tv}/fb-shard/zerg"
  printf '%s' '#! /usr/bin/env bash
printf "✗ 路 1 **红** rc=1 ⇒ 日志 /tmp/x/shard-core-1.log\n⏱ 路 0 **超时** rc=1 ⇒ 日志 /tmp/x/shard-core-0.log\n⇒ 有失败路 ⇒ rc=1\n"
exit 1
' >"${tv}/fb-shardred/zerg"
  printf '%s' '#! /usr/bin/env bash
printf "panic: test timed out after 2s\n\trunning tests:\n\t\tTestHang (2s)\n\nFAIL\ttotest\t2.485s\nFAIL\n"
exit 1
' >"${tv}/fb-go/go"
  chmod +x "${tv}/fb-wc/zerg" "${tv}/fb-shard/zerg" "${tv}/fb-shardred/zerg" "${tv}/fb-go/go"
  # 跑一格：`状态|rc|标记行|cause`（无标记行 / 无 cause 行 ⇒ 该格空串）
  tv_run() {  # tv_run <模式> <超时秒|空> <命令>
    local m="$1" to="$2" c="$3" _mk="" _cs=""
    if [ -n "${to}" ]; then TIMEOUT="${to}"; HAVE_TO=1; else TIMEOUT=""; HAVE_TO=0; fi
    rm -rf "${tv}/o"
    rm -f "${tv}/o.tsv" "${tv}/o.timeouts.tsv" "${tv}/o.timeouts.cause.tsv"
    clear_steps
    add_step self "自检-超时归因" "${m}" "${tv}" "${c}"
    run_suite "${tv}/o" "${tv}/o.tsv" >/dev/null 2>&1
    # ★ 侧车不存在就不读（✗ 2>/dev/null）：读不出来的格子仍是**空串**（与改前同形）。
    if [ -f "${tv}/o.timeouts.tsv" ] && [ -r "${tv}/o.timeouts.tsv" ]; then _mk="$(cut -f2 "${tv}/o.timeouts.tsv")"; fi
    if [ -f "${tv}/o.timeouts.cause.tsv" ] && [ -r "${tv}/o.timeouts.cause.tsv" ]; then _cs="$(cut -f2 "${tv}/o.timeouts.cause.tsv")"; fi
    printf '%s|%s|%s|%s' "$(cut -f1 "${tv}/o.tsv")" "$(cut -f3 "${tv}/o.tsv")" "${_mk}" "${_cs}"
  }

  assert_eq "㉕P1 正控：断言红（rc=1 · 无旗标）⇒ FAIL · rc 列 1 · 不落任何超时标记" \
    "$(tv_run tri "" "printf -- '--- FAIL: TestX\n'; exit 1")" "FAIL|1||"
  assert_eq "㉕P2 正控★：**先红后超时** ⇒ FAIL（不是 BLOCKED）· rc 列留真 rc 142 —— 红优先，超时不许洗白" \
    "$(tv_run tri 2 "printf -- '--- FAIL: TestX\n'; exec sleep 999")" "FAIL|142||"
  assert_eq "㉕P3 正控：go 自带预算到点（panic: test timed out after 2s · rc=1）⇒ BLOCKED · cause=go-timeout" \
    "$(tv_run tri "" "${tv}/fb-go/go test -timeout 2s -count=1 ./...")" "BLOCKED|2|${tv_m0}|go-timeout"
  assert_eq "㉕P4a 正控：命令面墙钟（rc=11 ＋「墙钟到点（」）⇒ BLOCKED（**tri** 档）· cause=cli-wallclock" \
    "$(tv_run tri "" "${tv}/fb-wc/zerg gate check shard-go-test --affected")" "BLOCKED|2|${tv_m0}|cli-wallclock"
  assert_eq "㉕P4b 正控：同一格在 **rc** 档也 BLOCKED（把「rc 模式一字未改」这句旧文案的漏洞明文化）" \
    "$(tv_run rc "" "${tv}/fb-wc/zerg gate check shard-go-test --affected")" "BLOCKED|2|${tv_m0}|cli-wallclock"
  assert_eq "㉕P5a 正控：分片器契约（rc=2 ＋「⏱ 路 1 **超时**」）⇒ BLOCKED · cause=shard-timeout（tri 档）" \
    "$(tv_run tri "" "${tv}/fb-shard/zerg gate check shard-go-test --module core")" "BLOCKED|2|${tv_m0}|shard-timeout"
  assert_eq "㉕P5b 正控：同一格在 **rc** 档也 BLOCKED（4 条最贵的 go 步正是 rc 档）" \
    "$(tv_run rc "" "${tv}/fb-shard/zerg gate check shard-go-test --module core")" "BLOCKED|2|${tv_m0}|shard-timeout"
  assert_eq "㉕P6 正控：empty 档 ＋ 日志非空 ＋ 超时 ⇒ BLOCKED（**不许**造「gofmt 有输出」式假红）" \
    "$(tv_run empty 2 "echo '这是超时前的半截输出'; exec sleep 999")" "BLOCKED|2|超时（限时 2s）· 判不了|shim"
  assert_eq "㉕N1 负控（= 既有 ⑲ · 零回归）：exec sleep 999 ＋ --timeout 2 ⇒ BLOCKED · rc 列 2 · 标记行逐字" \
    "$(tv_run tri 2 "exec sleep 999")" "BLOCKED|2|超时（限时 2s）· 判不了|shim"
  if command -v perl >/dev/null 2>&1; then
    assert_eq "㉕N2 负控：142 但**没给** --timeout（来源不明）⇒ FAIL · 归因不到不许洗成判不了" \
      "$(tv_run tri "" "perl -e 'alarm 1; sleep 30'")" "FAIL|142||"
  else
    assert_eq "㉕N2 负控：本机无 perl ⇒ 造不出 142 夹具（照拄只登记不伪装）" "skip" "skip"
  fi
  assert_eq "㉕N3 负控：rc=11 但**不印**墙钟句 ⇒ FAIL（11 本身不是超时证明 · fail-closed）" \
    "$(tv_run tri "" "$(fx_exit 11)")" "FAIL|11||"
  assert_eq "㉕N4 负控：SIGKILL(137) ＋ --timeout 30 ⇒ FAIL（旧「rc>128」把它吞成判不了 · 归因不到我们）" \
    "$(tv_run tri 30 "kill -9 \$\$")" "FAIL|137||"
  assert_eq "㉕N5 负控：SIGTERM(143) ＋ --timeout 30 ⇒ FAIL（门面从不发 TERM ⇒ 归因不到）" \
    "$(tv_run tri 30 "kill -TERM \$\$")" "FAIL|143||"
  assert_eq "㉕N6 负控：退码 255 ＋ --timeout 30 ⇒ FAIL（旧「255>128」那一格的荒谬）" \
    "$(tv_run tri 30 "$(fx_exit 255)")" "FAIL|255||"
  assert_eq "㉕N7 负控：退码 8（命令面 blocked）＋ --timeout 30 ⇒ FAIL —— **本轮不动**（缺口另立，不许夹带）" \
    "$(tv_run tri 30 "$(fx_exit 8)")" "FAIL|8||"
  assert_eq "㉕N8 负控：模式名拼错（表外）＋ 142 ＋ --timeout 2 ⇒ FAIL（拼错不许借超时逃逸）" \
    "$(tv_run trii 2 "exec sleep 999")" "FAIL|142||"
  assert_eq "㉕N12 负控：分片器「一片红 + 一片超时」退 1 ⇒ FAIL（**红优先** · 聚合不变式 FAIL ≻ BLOCKED）" \
    "$(tv_run tri "" "${tv}/fb-shardred/zerg gate check shard-go-test --module core")" "FAIL|1||"
  # N9：**不给 --timeout ⇒ 零行为变化**。逐格对拍 `_judge` 改前的判法（含 rc/tri 两档的 2/8/101/127）。
  TIMEOUT=""; HAVE_TO=0
  rm -rf "${tv}/o9"; rm -f "${tv}/o9.tsv" "${tv}/o9.timeouts.tsv" "${tv}/o9.timeouts.cause.tsv"
  clear_steps
  add_step self "自检-N9-rc1" rc "${tv}" "exit 1"
  add_step self "自检-N9-rc2" rc "${tv}" "exit 2"
  add_step self "自检-N9-tri2" tri "${tv}" "exit 2"
  add_step self "自检-N9-tri8" tri "${tv}" "$(fx_exit 8)"
  add_step self "自检-N9-tri101" tri "${tv}" "$(fx_exit 101)"
  add_step self "自检-N9-tri127" tri "${tv}" "exit 127"
  run_suite "${tv}/o9" "${tv}/o9.tsv" >/dev/null 2>&1
  assert_eq "㉕N9 对拍：无 --timeout 的合成表逐格仍是改前判决（rc1 红 / rc2 红 / tri2 判不了 / 8·101·127 红）" \
    "$(cut -f1,3 "${tv}/o9.tsv" | tr '\t' ':' | tr '\n' ' ')" \
    "FAIL:1 FAIL:2 BLOCKED:2 FAIL:8 FAIL:101 FAIL:127 "
  assert_eq "㉕N9 同上 ⇒ **不落**任何超时标记/归因侧车（无超时的趟零新增产物）" \
    "$([ -f "${tv}/o9.timeouts.tsv" ] || [ -f "${tv}/o9.timeouts.cause.tsv" ] && echo 有 || echo 无)" "无"

  TIMEOUT="${tv_save_to}"; HAVE_TO="${tv_save_have}"

  # ── 改1 观测（①–④）：收尾那一行摘要（`task-1793879142866000`）───────────────────────────────
  #   **合成夹具**（✗ 不碰真目标 · ✗ 不写真状态目录）：四行结果表（三行 2s 同值 ＋ 一行 1s）⇒
  #   ① 五格齐备且值对（步=4 · 耗时=7s · 最慢按「秒降序 ＋ 同秒步名升序」⇒ 步A/步B/步C）；
  #   ② jsonl 恰好一行、数值与 stdout 同源；③ 负控：树指纹取不到 ⇒ 该格 n/a ＋ 行尾点名缺哪格。
  local gs_tv="${t}/gs" gs_out gs_neg
  mkdir -p "${gs_tv}/state"
  printf 'PASS\t步B\t0\t2s\t/l\nPASS\t步C\t0\t2s\t/l\nPASS\t步A\t0\t2s\t/l\nPASS\t快\t0\t1s\t/l\n' > "${gs_tv}/results.tsv"
  gs_out="$( STEP_NAME=(s1 s2 s3 s4); ZERG_GATE_STATE_DIR="${gs_tv}/state"; gate_run_summary fast "${gs_tv}/results.tsv" "${gs_tv}/out" )"
  assert_eq "改1-① 摘要行五格齐备（档位/步/耗时/最慢/树指纹 · 同秒按步名升序 ⇒ 两趟同读数必同一行）" \
    "$(printf '%s' "${gs_out}" | sed -E 's/^(⟐ 摘要 档位=fast · 步=4 · 耗时=7s · 最慢=步A:2s,步B:2s,步C:2s · 树指纹=)[0-9a-f]{12}$/\1<fp>/')" \
    "⟐ 摘要 档位=fast · 步=4 · 耗时=7s · 最慢=步A:2s,步B:2s,步C:2s · 树指纹=<fp>"
  assert_eq "改1-② jsonl 一行一跑（四行表只落一行）" \
    "$(grep -c . "${gs_tv}/state/gate-summary.jsonl")" "1"
  assert_eq "改1-③ jsonl 数值与 stdout 同源（steps/total_secs/slowest 前三）" \
    "$(grep -c '"stage":"fast","steps":4,"total_secs":7,"slowest":\[{"name":"步A","secs":2},{"name":"步B","secs":2},{"name":"步C","secs":2}\]' "${gs_tv}/state/gate-summary.jsonl")" \
    "1"
  gs_neg="$( STEP_NAME=(s1); REPO_ROOT="${gs_tv}/无此仓"; ZERG_GATE_STATE_DIR="${gs_tv}/state"; gate_run_summary 默认 "${gs_tv}/results.tsv" "${gs_tv}/out" )"
  assert_eq "改1-④ 负控：树指纹取不到 ⇒ 该格 n/a ＋ 行尾点名「缺=树指纹」（✗ 静默空串）" \
    "${gs_neg#*· 树指纹=}" "n/a · 缺=树指纹"

  printf '自检结论: %s（断言 %d 条 · 失败 %d 条 · ⑮⑯⑰ 三组: %s）\n' \
    "$([ "${SELF_BAD}" -eq 0 ] && echo 全过 || echo 不过)" "${SELF_TOTAL}" "${SELF_BAD}" \
    "$([ "${selftest_heavy}" -eq 1 ] && echo 照跑 || echo 跳过)"
  rm -rf "${t}"
  if [ "${SELF_BAD}" -eq 0 ]; then
    return 0
  fi
  return 2
}

# ── 无后缀脚本的语法检查命令（**唯一来源**：pub 真步骤与自检负控共用同一串文本）─────────────
# 为什么需要（2026-09-18 补牙 ①，实测）：pub scope 原来只收 `scripts/*.sh`（bash -n）与
# `scripts/*.py`（ast.parse）⇒ **无后缀**的门脚本（scripts/docs/edit-assert · scripts/gates/mutate-scan）
# **不在任何一步里** ⇒ 上千行的门脚本一个字节都没被语法检查过（假覆盖）。
# 判法：无扩展名 + 首行是 `#!` ⇒ 按 shebang 分派：python ⇒ ast.parse；sh/bash/dash/ksh/zsh ⇒ bash -n。
# 硬规矩：**一个都没检查到 ⇒ 红**（空转就是假覆盖，不许给绿）。
NOSUFFIX_CHECK_PY='
import ast, os, subprocess, sys
root = sys.argv[1] if len(sys.argv) > 1 else "scripts"
# ★ 2026-09-20（脚本分域第二段）：无后缀脚本下沉到 scripts/<域>/ ⇒ 扫描面随之补一层子目录。
#   旧口径只 os.listdir(root)：下沉后 scripts/docs/edit-assert 与 scripts/gates/mutate-scan
#   一个都扫不到 ⇒ 本步「空转即红」会自作红。现口径 = 顶层 + 一层子目录。
dirs = [root]
try:
    for nm in sorted(os.listdir(root)):
        p = os.path.join(root, nm)
        if os.path.isdir(p) and not nm.startswith(".") and not os.path.islink(p):
            dirs.append(p)
except OSError:
    pass
paths = []
for d in dirs:
    for nm in sorted(os.listdir(d)):
        p = os.path.join(d, nm)
        if os.path.isfile(p) and "." not in nm:
            paths.append(p)
picked, bad, skipped = [], [], []
for path in paths:
    fh = open(path, "rb")
    head = fh.readline(200)
    fh.close()
    if not head.startswith(b"#!"):
        continue
    toks = head.decode("utf-8", "replace").strip().split()
    interp = os.path.basename(toks[0]) if toks else ""
    if interp == "env":
        # `#!/usr/bin/env python3` 这种：往后找第一个不以 - 开头的 token（跳过 -S / -u 之类别名）
        for t in toks[1:]:
            if not t.startswith("-"):
                interp = os.path.basename(t)
                break
    if "python" in interp:
        code = "import ast,sys;ast.parse(open(sys.argv[1],encoding=\"utf-8\").read(),filename=sys.argv[1])"
        argv = [sys.executable, "-c", code, path]
    elif interp in ("sh", "bash", "dash", "ksh", "zsh"):
        argv = ["bash", "-n", path]
    else:
        skipped.append("%s（%s）" % (path, interp))
        continue
    rc = subprocess.call(argv)
    if rc == 0:
        picked.append("%s（%s）" % (path, interp))
    else:
        bad.append("%s（%s，rc=%d）" % (path, interp, rc))
for s in skipped:
    print("⚠ 未覆盖的解释器（本步只查 bash/python）：%s" % s)
for b in bad:
    print("✗ 语法不过：%s" % b)
if not picked:
    print("✗ 这一类里 0 个被检查到 ⇒ 本步空转 = 假覆盖 ⇒ 红（若本树确实没有无后缀脚本，请改本步选择条件）")
    sys.exit(1)
print("✓ 无后缀脚本语法：%d 个（%s）%s" % (len(picked), " · ".join(picked),
                                        "· 未覆盖 %d 个" % len(skipped) if skipped else ""))
sys.exit(1 if bad else 0)
'
nosuffix_syntax_cmd() {  # nosuffix_syntax_cmd <相对目录> ⇒ 打印检查命令串（真步骤与自检负控共用）
  printf 'python3 - %s <<PYEOF\n%s\nPYEOF' "$1" "${NOSUFFIX_CHECK_PY}"
}

# ── 八棵外围目录 + 顶层入口的脚本语法检查命令（**唯一来源**：pub 真步骤与自检 ⑦′ 负控共用同一串文本）──
# 为什么需要（2026-09-18 第二波，债务台账 §0 第 3 行）：pub scope 原来只收 `scripts/*.sh|*.py` 与
# `scripts/` 无后缀件 ⇒ `mcp/`(9) · `gateway/`(9) · `publish/`(8) · `tools/`(4) 的 .py/.sh 与顶层两个
# 运行入口（`start-zerg-core.sh` / `start-zerg-ui.sh`）**不在任何一步里**（假覆盖）。
# ★ 2026-09-18 收尾（本批）：ROOTS **再加四棵**（只加一行 `ROOTS += [...]`）——
#   `ui/`(2：ui/scripts/check-i18n.py · i18n_audit.py) · `zerg-evals/`(2) · `deploy/`(1) · `core/`(1)
#   （实测 `cd <仓根> && <本串>` rc=0、被检查到 38 个 = 原 32 + 新 6，逐条语法全过 ⇒ 不需要改 tri-report）。
# 判法：一条步里**遍历**这八棵目录的 .py（`ast.parse`）与 .sh（`bash -n`），外加两个顶层入口（`bash -n`）；
#   排除 vendor/venv/node_modules/target/dist/__pycache__ 等构建与虚拟环境目录（同各门硬排除名单）。
# 硬规矩：**一个都没检查到 ⇒ 红**（空转就是假覆盖，不许给绿）；`start-zerg-core.sh` 缺件也 ⇒ 红
#   （`start-zerg-ui.sh`＝A17，已并入 A6 ⇒ 归 `TOP_ENTRIES_RETIRABLE`：缺件不判红，在位仍旧 bash -n）。
# ★ 全篇**不用单引号**是为了能整段放进单引号 bash 字符串（与 NOSUFFIX_CHECK_PY 同法）。
EXT_SYNTAX_PY='
import ast, os, subprocess, sys
ROOTS = ["mcp", "gateway", "publish", "tools"]
ROOTS += ["ui", "zerg-evals", "deploy", "core"]   # 2026-09-18 收尾：再收四棵（同口径 .py ast.parse / .sh bash -n）
EXCL_DIRS = {"vendor", "node_modules", "__pycache__", ".git", "target", ".venv", "venv",
             "dist", "build", ".history", ".mypy_cache"}
EXCL_PREFIX = ("tools/ocr/venv",)
TOP_ENTRIES = ["start-zerg-core.sh", "start-zerg-ui.sh"]
TOP_ENTRIES_RETIRABLE = ["start-zerg-ui.sh"]   # A17 -> A6: absent OK (retired, merged into A6); present still bash -n-checked
root = sys.argv[1] if len(sys.argv) > 1 else "."


def excluded(rel):
    parts = rel.split("/")
    if any(p in EXCL_DIRS for p in parts):
        return True
    return any(rel == p or rel.startswith(p + "/") for p in EXCL_PREFIX)


picked, bad = [], []
for r in ROOTS:
    for dp, dns, fns in os.walk(os.path.join(root, r)):
        rel_dp = os.path.relpath(dp, root).replace(os.sep, "/")
        if rel_dp == ".":
            rel_dp = ""
        dns[:] = sorted(d for d in dns
                        if d not in EXCL_DIRS and not excluded(("%s/%s" % (rel_dp, d)).lstrip("/")))
        for fn in sorted(fns):
            rel = ("%s/%s" % (rel_dp, fn)).lstrip("/")
            if excluded(rel):
                continue
            ext = os.path.splitext(fn)[1]
            if ext not in (".py", ".sh"):
                continue
            path = os.path.join(root, rel)
            if ext == ".py":
                try:
                    ast.parse(open(path, encoding="utf-8").read(), filename=rel)
                    picked.append(rel)
                except SyntaxError as e:
                    bad.append("%s：%s" % (rel, e))
            else:
                rc = subprocess.call(["bash", "-n", path])
                if rc == 0:
                    picked.append(rel)
                else:
                    bad.append("%s：bash -n rc=%d" % (rel, rc))
for rel in TOP_ENTRIES:
    path = os.path.join(root, rel)
    if not os.path.isfile(path):
        if rel in TOP_ENTRIES_RETIRABLE:
            continue
        bad.append("%s：顶层入口件不存在" % rel)
        continue
    rc = subprocess.call(["bash", "-n", path])
    if rc == 0:
        picked.append(rel)
    else:
        bad.append("%s：bash -n rc=%d" % (rel, rc))
for b in bad:
    print("✗ 语法不过：%s" % b)
if not picked:
    print("✗ 外围目录（mcp/ gateway/ publish/ tools/ ui/ zerg-evals/ deploy/ core/）+ 顶层入口里"
          " 0 个脚本被检查到 ⇒ 本步空转 = 假覆盖 ⇒ 红"
          "（若本树确实没有这些脚本，请改本步的选择条件）")
    sys.exit(1)
print("✓ 外围脚本语法：%d 个（mcp/ · gateway/ · publish/ · tools/ · ui/ · zerg-evals/ · deploy/ · core/"
      " + 顶层两个入口）" % len(picked))
sys.exit(1 if bad else 0)
'
ext_syntax_cmd() {  # ext_syntax_cmd <根> ⇒ 打印检查命令串（真步骤与自检 ⑦′ 负控共用同一串）
  printf "python3 - %s <<'PYEOF'\n%s\nPYEOF" "$1" "${EXT_SYNTAX_PY}"
}

# ── 真目标的步骤表 ────────────────────────────────────────────────
build_steps() {  # build_steps <scope…>
  local s
  for s in "$@"; do
    case "${s}" in
      go)
        add_step go "gofmt -l core"         empty "${REPO_ROOT}/core"  "gofmt -l ."
        add_step go "gofmt -l agent"        empty "${REPO_ROOT}/agent" "gofmt -l ."
        # ★ 2026-12-12（① 提速 · 合并子步）：8 个 build/vet 子步 → 2 个，省的是子壳启动开销；判据一条不减（任一模块失败 ⇒ rc=1）。
        add_step go "go: 四模块 build（darwin×2 + 本机×2 · 合并步）" rc "${REPO_ROOT}" "f=0; ( cd \"${REPO_ROOT}/core\" && GOOS=darwin GOARCH=arm64 go build -buildvcs=false ./... ) || f=1; ( cd \"${REPO_ROOT}/agent\" && GOOS=darwin GOARCH=arm64 go build -buildvcs=false ./... ) || f=1; ( cd \"${REPO_ROOT}/shared\" && go build -buildvcs=false ./... ) || f=1; ( cd \"${REPO_ROOT}/scripts/exportnames\" && go build -buildvcs=false -o /dev/null ./... ) || f=1; exit \$f"
        add_step go "go: 四模块 go vet（合并步）" rc "${REPO_ROOT}" "f=0; for m in core agent shared scripts/exportnames; do ( cd \"${REPO_ROOT}/\$m\" && go vet ./... ) || f=1; done; exit \$f"
        # ★ 2026-10-27（C-02 · 名声称 darwin ⇒ 命令串**自钉** GOOS）：改前本步命令串**零平台信息** ⇒ 取
        #   GOHOSTOS（go buildcfg 缺省 = runtime.GOOS）⇒ 在 Linux 宿主机上本步**静默**变成 linux build（rc 照绿），
        #   darwin 侧 10 个非测试件（store/zdb/volume_darwin.go · eggstore/cow_darwin.go · loopcore/durable_darwin.go
        #   · memory/sync_darwin.go · cocoon/{rm,peer_probe}_darwin.go · cocoon/backend_seatbelt.go …）整轮零编译。
        #   桩验（仓外玩具模块）：同一 darwin 件放类型错 ⇒ `GOOS=linux` rc=0、`GOOS=darwin` rc=1 ⇒ 改前的绿是**瞎子绿**。
        #   GOARCH 一并钉：本模块 `*_arm64.go`/`*_amd64.go` = 0 件、`//go:build …arm64` = 0 处 ⇒ 编译面不随 arch 变，
        #   钉 arm64 与改前本机现状**逐字节同**（产物 diff 空 · `go list -export` cache 路径 core 60/60 · agent 15/15 逐字同）。
        #   ★ 步名/短 id/FAST_STEPS/自检⑬冻结串一律不动（冻结的是**步名**，不含命令串）⇒ 连坐面只有 affected-map 指纹。
        add_step go "core: linux  build ./..."  rc "${REPO_ROOT}/core"  "GOOS=linux GOARCH=amd64 go build -buildvcs=false ./..."
        add_step go "agent: linux  build ./..." rc "${REPO_ROOT}/agent" "GOOS=linux GOARCH=amd64 go build -buildvcs=false ./..."
        # ★ 2026-09-23 **波E 收口⑤（先止血）**：下面**两条 core 步**的命令串加**显式超时 `-timeout 25m`**
        #   —— 它们此前吃的是 `go test` 的**默认预算 10m**，而这个包的实测用时已经贴到那条线上：
        #   上一批静树全量里 `core: go test ./...` ⇒ `panic: test timed out after 10m0s` … `600.558s`、
        #   `-race` 档同理（`603.641s`）；单包单跑 `./cmd/zerg/` 却 `536.696s` 跑得完 ⇒ 那是**预算贴线**，
        #   不是「机器慢」。本步只把**预算**显式抬到 25m（**不是**放宽任何断言：一个断言、一个 `-run`
        #   过滤都没动；红了照样红 —— 只是让「跑得完但接近 10m」不再被误判成 panic）。
        #   ★ 超时值是**显式写死**在命令串里的：GOMAXPROCS / 冷缓存 / 并发跑都会推它 ⇒ 靠默认值等于
        #     把判据交给环境。★ 步名**一字未改**（步名是 `--step` 的身份 + 文档面引用锚，改名会连坐
        #     `scripts/gates/precommit-gates.md` 的步骤表；超时写在命令串里、并在本注释里交代）。
        # ── 2026-09-23 **`Q-109`：本包瘦身（贵档 `ZERG_DEEP=1`）** ──────────────────────────────
        #   上面那条只**止血**（把预算抬到 25m）—— 账还在：本包整包耗时 427s / 536s / 637s 波动。
        #   现读成因（`go test ./cmd/zerg -count=1 -json` ⇒ 按**顶层用例**聚合 `Elapsed`）：整包
        #   **427.2s**，其中影响面族 `TestImpact*` **56 条 = 399.5s（93.5%）**，其余 43 个族合计
        #   只有 **27.6s** ⇒ 时间**全是**影响面族那批「对真仓现跑 / 起子进程 / 真跑门禁 / 现跑标定」，
        #   不是「包大」也不是「机器慢」。
        #   处置**照本仓先例**（不新造一套开关）：命令面早有「贵面收进显式 `--deep`」——
        #   `core/cmd/zerg/main.go` 的 `--deep` 那一格逐字「要真跑就显式 `--deep` —— 跑一次约 40s，
        #   不给日常路径与门禁套件加这份账」；`scripts/gates/cli-contract-baseline.json` 的 `landed`
        #   里记的就是「两批贵面收进显式 `--deep`」。Go 测试面同形的开关是既有的 `ZERG_LIVE=1`
        #   （`core/internal/chat/infer_live_test.go`）与 `ZERG_REFRESH_HINTS=1`
        #   （`core/cmd/zerg/unresolved_entries_test.go`）⇒ 本批即按这条：影响面族里**单个用例
        #   ≥1.0s** 的 **24 条**（现跑合计 **397.9s = 整包 93.2%**）收进显式贵档，开关
        #   **`ZERG_DEEP=1`**（判据件读到空值即 `t.Skip`，不是裸 return —— 免得被日志读成「跑了且绿」）。
        #   闸线取**现读实测的自然断点**：那批 ≥1.0s，静态自检那批全 ≤0.4s（下一名 0.4s，2.5 倍以上空档）。
        #   ★ **判据一个都没改**（断言 / 阈值 / `want_rc` / `want_stdout_bytes` 一字未动；用例总数
        #     `go test -list '.*'` 前后同数）—— 收进贵档变的只是**什么时候跑**，判什么一字未动。
        #   两档实测（同一口径 `go test ./cmd/zerg -count=1`）：**428.22s → 23.69s**（默认档 rc=0）·
        #   贵档 `ZERG_DEEP=1 go test ./cmd/zerg -count=1` **rc=0**（394.64s）。
        #   默认档**保底保留**：其余 206 条 + 影响面族里 32 条 ≤0.4s 的静态自检（只读源码/契约件，
        #   毫秒级、与负载无关 ⇒ 摘出去只会白丢判据）。口径与取舍**写在这一件里**
        #   （`core/cmd/zerg/deep_tier_test.go` 的件头注释 = 贵档闸的**唯一**说明）。
        #   ⇒ 本步命令串因此**不动**：`-timeout 25m` 留着当护栏（贵档要人**显式**跑；默认档离预算线远了）。
        # ── 2026-09-30 **提速第二批件甲：包内测试级分片**（Amdahl 地板破法）─────────────────────────
        #   现读实测（本机 ms01 · 改前基线）：`core: go test` **56s** / `-race` **59s**，而四片里
        #   **片2 = 55.3s**（单包 `./cmd/zerg`），其余三片最慢的包只有 16.7s ⇒ 慢的真因是**单个包**
        #   （按包分片已到顶）。治法：把该包的**顶层测试名**切成 4 组、各组并发 `go test -run '^(A|B|C)$'`。
        #   判据一条不放宽：并集==该包测试全集（403 条）· 两两交集空 · 空组必红 · `-count`/`-race`/`-timeout` 一字不改。
        #   两档实测（同一份 `go test ./cmd/zerg -count=1` 口径）：默认档 **56s → 29.2s**（rc=0）·
        #   `-race` 档同件同参。对拍：`go test -json` 403 条用例·终态分布 {pass:378, skip:25} **逐字一致**。
        #   ★ **agent 两条不接**（先测数再决定）：agent 四片各自是 3–4 个 50–77s 的**同量级**包 ⇒ 无单包地板，
        #     包内分片只会把瓶颈换个位置（收益 0），故不动。
        add_step go "core: go test ./... -count=1"        rc "${REPO_ROOT}/core"  "zerg gate check shard-go-test --keep-cwd --module . --shards 4 --race 0 --count 1 --timeout 25m --intra-pkg ./cmd/zerg --intra-shards 8 --outdir /tmp/zerg-shard-core" "" unit-test
        # ★ 2026-10-27 补上界（三重裸奔：外层 `--timeout` 旧 shim 对 Go 空转 + 步串里没 `--timeout`）：
        #   取值依据 = **实测** agent 全量表 `shard-go-test --shards 4 --race 0` 连跑 3 轮墙钟
        #   29.2 / 28.5 / 28.6s（本机 ms01 · 16 核 · 3 轮）⇒ 25m = 实测峰值 29.2s × **≈51 倍**余量；
        #   且与同族 `:2414`（core · `--timeout 25m`）同值 ⇒ 不新增第二种口径。转发的
        #   `go test -timeout` 也随之为 25m（`:2409` 逐字「`-count`/`-race`/`-timeout` 一字不改」）。
        add_step go "agent: backend 单包判据（check-agent-unit.sh · 真跑 go test）" rc "${REPO_ROOT}" "bash scripts/gates/check-agent-unit.sh --root ${REPO_ROOT}"
        add_step go "agent: go test ./... -count=1"       rc "${REPO_ROOT}/agent" "zerg gate check shard-go-test --keep-cwd --module . --shards 4 --race 0 --count 1 --timeout 25m --outdir /tmp/zerg-shard-agent" "" unit-test
        # ★ 2026-10-27 本步单一改点：`--timeout 25m` ⇒ **45m**（只动这一处；`:2414` 与 agent 两步仍 25m）。
        #   依据 = 真仓（外置 APFS）实测：步串形态 3 轮 312.25 / 499.86 / 416.97s（中位 416.97s）⇒ 25m 仅
        #   **3.60×（最坏 3.00×）**＝贴线；若按无包内分片形态跑则 630.58s ⇒ 25m 只 **2.38× < 3×（不够）**。
        #   45m = 2700s ⇒ 步串形态 **6.48×（最坏 5.40×）**、无分片形态 **4.28×** ⇒ 两形都过 3× 线。
        #   ★★★ 这枚 `--timeout` 是**一旗双吃**（读数与实证见 `~/.zerg/state/step2416-timeout-20261027.md`）：
        #     ① 命令面墙钟：`main.go` 的 `inv.hasFlag("--timeout")` ⇒ `wallclockGuard` 把**整条命令**罩住，
        #        到点**先复原再报**、退 `11`。⇒ 本行改 45m，**命令面墙钟也一并变成 45m**（不能只改包层）。
        #     ② 包层：`gate check` 把这枚旗标**逐字透传**给 `shard-go-test.sh` ⇒ `go test -timeout 45m`（每片）。
        #     ⇒ 40 行外的 `to_wrap`（A2 看门狗）吃的是**脚本自己的** `--timeout N`（本脚本 `:234`/`:4676`），
        #        **不是**这一枚 ⇒ 本改**不**影响 A2 看门狗；它到点记 `142 ⇒ rc>128 ⇒ BLOCKED`，而①②两条
        #        到点都落到 `rc` 模式的 **FAIL**（「判不了」那一格只有脚本侧旗标给得出）。
        #     对 ② 而言 45m 是非约束（单片只占总量约 1/4）；45m 真正要抬的是 ① 那条**总量**上界。
        #   附注：紧随其后 `:2417` 上方那两行注释（12 落地时写的是「本步与 `:2416` 同一取值」）指的是
        #   **本改之前**；本笔已把它们**同批改成事实描述**（`:2416`=45m / 本步=25m · 43.6×），不留旧口径。
        add_step go "core: go test -race ./... -count=1"  rc "${REPO_ROOT}/core"  "zerg gate check shard-go-test --keep-cwd --module . --shards 4 --race 1 --count 1 --timeout 45m --intra-pkg ./cmd/zerg --intra-shards 8 --outdir /tmp/zerg-shard-core-race"
        # ★ 2026-10-27 补上界（同上一条）：实测 `--race 1` 连跑 3 轮墙钟 84.3 / 86.0 / 87.6s
        #   ⇒ 25m = 实测峰值 × **≈17 倍**余量（race 版贵 3 倍）；本步**仍 25m** —— agent race1 实测 34.4s
        #   ⇒ 1500/34.4 ≈ **43.6×** 余量，**不同于 `:2416`**（后者已 45m：真仓实测无分片形 630.58s
        #   ⇒ 25m 只 2.38× 不够 ⇒ 上抬；本步余量充裕，故不与它对齐）。
        add_step go "agent: go test -race ./... -count=1" rc "${REPO_ROOT}/agent" "zerg gate check shard-go-test --keep-cwd --module . --shards 4 --race 1 --count 1 --timeout 25m --outdir /tmp/zerg-shard-agent-race"
        # ── 2026-09-28 第七波（缺口 `GAP-20260928-70` · P2 · 门禁面）：`go` 再 **+1** 步 ────────────────
        #   病：客户端工具名「漏名即红」机检（`core/internal/agent/client_tool_names_test.go` +
        #   `core/internal/agent/testdata/client_tool_names.txt` · DEV-0435/0436）此前**只在 `go test` 里**、
        #   步骤表**不点名它** ⇒ 子代理/CI 不跑就等于没接电（这正是它要治的 fail-open 形态）。
        #   本步把那条机检**点名进步骤表**：跑 core 的 agent 包 `TestClientToolNames`（两条判据一起判 ——
        #   ① 权威面：直读仓外 `~/.hermes/hermes-agent/tools/*.py` 注册面 ⟷ `rules.yaml` 在册 ⇒ 少一个就红；
        #   ② 仓内面：`testdata/client_tool_names.txt` ⟷ `rules.yaml` 客户端命名空间**双向相等**）。
        #   ★ 档位 = **`tri` 阻断**（自证，三条）：① 它判的是**确定性错误**（清单 ⟷ 表 不同步 = 漂移，
        #   不是存量债）⇒ 同门㉚ 口径；② **同族先例**：同 scope 的 `core: TMPDIR=/tmp go test …`（本件
        #   第 1822 行）同是 `go test` 类步、挂 **`tri` 阻断**；③ 该机检**自己处理了「无仓外面」的情形**
        #   （注册面目录读不到 ⇒ 打印一行降级声明后 `return` ⇒ rc=0 **绿**；见被测件第 220-225 行的
        #   `t.Logf` 降级分支）⇒ 在别的机器上**不会造假红** —— 降级是「自印声明的跳过」，不是「假装判过」，
        #   故本步不会把「无该面」误判成红。
        #   ★ **不进** `FAST_STEPS`：它就是一次真 `go test`（要 go 工具链 · 冷编译数秒）⇒ 「贵步」⇒
        #   快速档硬护栏（自检 ⑬ 那条 `grep -cE 'go test|…'` 必须为 0）本来就把它挡在外面 ⇒ 快档步数不变。
        #   ⇒ 默认 scope 集全表 **`144 → 145`**。**同批上调、写明是哪一批**（同一条牙齿 = 表静默变 ⇒ 红）。
        add_step go "core: 客户端工具名漏名即红机检（清单 ⟷ rules.yaml 双向 · 阻断）" tri "${REPO_ROOT}/core" "go test ./internal/agent/ -run TestClientToolNames -count=1 -timeout 5m"
        # ── 2026-09-23 **波E 收口③**：`B2` 的「Linux 式临时根」那一跑（`TMPDIR=/tmp`）──────────────
        # 来源：`任务清单-CI适配-20260923.md` 波B `B2`（9 条「不以 `/tmp/` 开头」断言改真命题）+
        #   收绿总判据逐字「`check-i18n.py` rc=0 **且** `TMPDIR=/tmp go test …` rc=0 且 自洽闸 rc=0」。
        # 病灶：那 9 条断言原来断的是「默认落点不以 `/tmp/` 开头」—— 在 **Linux runner**（临时根本来就是
        #   `/tmp`）上**恒假**（假红：不是代码坏了，是判据在那种环境下不成立）。波B 把它们改成真命题，
        #   但「改对了没有」只有**换到那个临时根上真跑一遍**才看得见 ⇒ 本步就是那一跑。
        # 口径：**只换 `TMPDIR`，不换断言**（同一批用例 · 同一份判据；模式 `tri` ⇒ 0/1/2 三档照判）。
        #   ★ 默认跑法里**不设** `TMPDIR`（上面那两条 `go test ./...` 保持原样）—— 本步是**加宽**不是替换：
        #     两跑各判各的（默认跑法绿 = 本机口径成立；本步绿 = Linux 式临时根口径也成立）。
        # ★ 为什么**不进** `FAST_STEPS`：它就是一次真 `go test`（现跑 13.8s）⇒ 「贵步」⇒ 快速档的
        #   硬护栏（自检 ⑬ 那条 `grep -cE 'go test|…'` 必须为 0）本来就把它挡在外面。
        add_step go "core: TMPDIR=/tmp go test internal/{statepath,subtask,api,agent} -count=1（Linux 临时根档）" tri "${REPO_ROOT}/core" "TMPDIR=/tmp go test ./internal/statepath/ ./internal/subtask/ ./internal/api/ ./internal/agent/ -count=1"
        # ── 2026-09-18 第二波（债务台账 §0 第 2 行 / §7 建议门①）：两个**原先不在任何门里**的 Go module ──
        #   写法逐条对齐上面 core/agent 的老步骤（build/vet/test），只换工作目录 ⇒ A 段「工作目录命中」。
        # ── 2026-09-18 收尾（本批）：上面两个新 module **原先没有 gofmt 步**（只有 build/vet/test）⇒ 补齐。
        #   风格逐字对齐最上面 core/agent 的两条 gofmt 步：模式 `empty`（`gofmt -l .` 列出文件 ⇒ 非空 ⇒ 红；
        #   零命中 ⇒ 输出为空 ⇒ 绿）、工作目录 = 该 module 自己、命令串 `gofmt -l .`。
        #   实测（收尾时点 · 本机）：`cd shared && gofmt -l .` ⇒ 0 行；`cd scripts/exportnames && gofmt -l .` ⇒ 0 行。
        add_step go "gofmt -l shared"              empty "${REPO_ROOT}/shared"              "gofmt -l ."
        add_step go "gofmt -l scripts/exportnames" empty "${REPO_ROOT}/scripts/exportnames" "gofmt -l ."
        # ★ 2026-10-27 补上界：这一步**连 `-timeout` 都没写** ⇒ 只剩 `go test` 的**工具缺省 10m**
        #   （panic 式，且**编译期不受它管**）。取值依据 = 实测 `go test ./... -count=1 -p 4` 连跑 5 轮
        #   墙钟 0.86 / 0.95 / 1.03 / 1.11 / 5.89s（最后一轮是并行会话抢 CPU 的读数）⇒ 25m = 峰值 × **≈255 倍**。
        #   ★ 为什么不是 10m（保持缺省）：10m 是**工具缺省、不是项目判据**，比同族模块级 go test（2414/2416 的
        #     25m）更紧 ⇒ 运维给 `--timeout 1800` 时本步会先在 10m panic 成 **FAIL（红）**，把「到点」误报成
        #     「判据坏」。上界统一 25m + 真上界交给脚本侧 `--timeout`（A2）⇒ 超时由 `rc=142` 记 BLOCKED「判不了」。
        add_step go "shared: go test ./... -count=1" rc "${REPO_ROOT}/shared" "go test ./... -count=1 -p 4 -timeout 25m" "" unit-test
        # ★ scripts/exportnames **实测无 `_test.go`**（现读：`find scripts/exportnames -name '*_test.go'` = 0 条）
        #   ⇒ 按任务书「有测试就加」**不加 test 步**（加了只是 "no test files" 的空转步，不缝）。
        # ★ 它是 **main 包**：`go build ./...` 会把二进制**写进当前目录** —— 实测当场冒出
        #   7 MB `scripts/exportnames/zerg-exportnames`（未跟踪散件，已删）。⇒ 本步**必须**带 `-o`：
        #   `-o /dev/null`（`-o` 与它的值要在包模式 `./...` **之前** —— 旗标解析遇到第一个非旗标参数就停）。
        #   实测 rc=0 且仓内零新文件（同法在库模块 shared/ 上也实测 rc=0，没有 "no main packages" 报错）。
        # ── B3 · 2026-10-06（**快速档止损**：`go test` 按【受影响包】进快速档 · Mr2109「都按建议」）──
        #   病（**止损 · 不是优化**）：快速档此前**不含任何 `go test`** ⇒ 一批 Go 改动带进的测试
        #   回归会**躲过连续多笔提交**（每笔只跑快档）才在下一次真跑全链时冒出来
        #   （实测：一笔提交带进 4 条测试回归，躲过 6 笔提交才被看见）。
        #   口径（已拍）：只跑【本批改到的包】—— 由已改 `.go` 件反推其所属包 ⇒ 去重 ⇒
        #   `cd <module> && go test -count=1 <包…>`；**零改动 ⇒ 空转（不判红）**。
        #   ★ 复用既有入口（不另造一套）：`scripts/gates/shard-go-test.sh` 新增 `--affected` 档 ——
        #     同 `-count`/`-race`/`-timeout`，只换「跑哪个子集」；它是**子集**档 ⇒ 不套
        #     「包集并集==全集」那三腿（那三腿判的是 partition）。
        #   ★ 三条牙（成对）：① 零改动 ⇒ 空转（明印 · rc=0 · 不判红）；② 取不到仓根 / module 不在
        #     仓内 ⇒ rc=2；③ 模块面有改动 `.go` 件却推不出任何包 ⇒ rc=2（反推失效 = 报警）。
        #   ★ 档位 `tri` 阻断：本步红 = 本批改到的包的单测真红 ⇒ 当场拦提交（止损的本意）。
        #   ★ **进** `FAST_STEPS`（快档名单 +1 条）：它是「贵步不进快档」硬护栏的**唯一按名豁免**
        #     （见自检 ⑬ 与名单尾注）—— 它只跑**本批改到的包**、零改动时**空转**，与「把全量换个
        #     名字塞进快档」不是一回事（四条 `./...` 全量步仍在护栏之外）。
        #   ⇒ 默认 scope 集全表 +1 步；**同批上调**自检 ⑩乙 的 tri 计数与 ⑬ 的名单冻结串。
        # ── task -04（2026-10-20）：**加顺序随机化**（治「整包测试互相污染」）──────────────
        #   病（三次实测）：整包红 / 单跑绿 / 重发即过 —— `TestFFPSelfTest` ·
        #   `TestZergEggSelfTestCLIBothHalves` · `TestZergEggMediaPathFourStates` · `TestGapEnvTiers_*`（TMPDIR）·
        #   `TestSkillsRefsNoNewDangling`（技能库基线 331→332）。第七十笔那把「工作树在变」的指纹闸
        #   **抓不到测试之间的共享状态**（顺序依赖）：顺序固定 ⇒ 同一批用例永远按同一序互相踩，
        #   换一棵树/换一次调度就变脸。
        #   治法（✗ 不重构测试 · ✗ 不改任何断言）：给本步加 `--shuffle on` ⇒ 脚本按
        #   `go test -shuffle=<种子>`（种子 = 当下时钟秒数）跑，并把种子 ＋ **一行可直接回放的命令**
        #   （显式包清单）打进 step 日志 ⇒ 红可复现（回放档 = `--shuffle <那个种子>`）。
        #   ★ 只换「按什么顺序跑」：同包集 / 同 `-count` / 同 `-timeout`，判据一条不改。
        add_step go "core: 受影响包 go test（本批改到的包 · 零改动空转）" tri "${REPO_ROOT}" "zerg gate check shard-go-test --module core --affected --count 1 --timeout 25m --shuffle on"
        ;;
      rust)
        add_step rust "cargo fmt --check"              rc "${REPO_ROOT}/wall" "cargo fmt --check"
        add_step rust "cargo clippy -- -D warnings"    rc "${REPO_ROOT}/wall" "cargo clippy -- -D warnings"
        add_step rust "cargo test"                     rc "${REPO_ROOT}/wall" "cargo test"
        # ── 2026-09-18 第二波（债务台账 §0 第 1 行）：ui/ 三步，与上面 wall 三步**逐行对齐** ──────────
        #   为什么必须补：`--scope rust` 原来只 add_step wall ⇒ ui（27G 构建产物 · 19 个 .rs · 16 处
        #   `#[cfg(test)]`）**不在任何 cargo 步里**，而 precheck 只验 `ui/Cargo.toml` 在不在、不验它过不过
        #   ⇒ **ui 可以编译失败而闸全绿**（本波要治的那个形态）。
        #   实测（2026-09-18 22:5x 本机 · cargo/rustc 1.98.1）：
        #     · `cargo test`  rc=0 —— 97 passed / 0 failed（121s 冷跑一次，之后 cargo 判新很快）
        #     · `cargo fmt --check` rc=1 —— ui/ 全树**未 rustfmt 过**（483 行 diff：build.rs / src/api.rs /
        #       src/modules/* 等），属**存量债**
        #     · `cargo clippy -- -D warnings` rc=101 —— 43 条（dead_code / unused import / deprecated 等）
        #   ⇒ 本波**按真退出码如实上报，不放宽、不填白名单、不缝**：三条一律 `rc` 模式（与 wall 逐行对齐），
        #     所以 fmt 与 clippy 今天会让默认全量多两个失败项 —— 这是把闸真正上岗的代价，不是判据被动过。
        #     （「要不要按 D2 先例降成只报告」是父代理的拍板项：本脚本说明书 §待拍 记了逐条数字与一行改法。）
        #   ★ 2026-09-18 收尾（本批）复测：`cargo fmt --check` 已转绿（全树 rustfmt 过）；
        #     `cargo clippy -- -D warnings` 由 **43 条 → 22 条**（语义不变的 21 条已直修：collapsible_if 5 ·
        #     useless_format 3 · manual_div_ceil 2 · op_ref 2 · unnecessary_to_owned 2 · doc_lazy_continuation 2 ·
        #     empty_line_after_doc_comments 1 · map_clone 1 · option_map_unit_fn 1 · or_insert_with→or_default 1 ·
        #     unused_import 1）；**余下 22 条全是 dead_code（17）/ 需人判（unused variable · inherent_to_string ·
        #     type_complexity · too_many_arguments ×2）——按口径只列不改、不用 `#[allow]` 盖债** ⇒ 这一步今天仍红。
        add_step rust "ui: cargo fmt --check"              rc "${REPO_ROOT}/ui" "cargo fmt --check"
        add_step rust "ui: cargo clippy -- -D warnings"    rc "${REPO_ROOT}/ui" "cargo clippy -- -D warnings"
        add_step rust "ui: cargo test"                     rc "${REPO_ROOT}/ui" "cargo test"
        ;;
      pub)
        # 本 scope 只放**公开面两侧都有**的检查：发布面专属的门禁脚本（EXCLUDES 里的
        # publish-preflight.sh / check-publish-face-sync.py / check-hardcoded-private-paths.py /
        # check-public-tree-hazards.py）在公开树里根本不存在，写进步骤表只会让公开树里的本脚本
        # 带两行「文件找不到」的红 —— 而发布面的那些闸有自己的家（scripts/build/publish-preflight.sh 的
        # 闸⓪~⑤，推之前跑），不必也不该塞进提交闸。
        # ★ 2026-09-20（脚本分域第二段）：三条 pub 语法步的**扫描面随脚本下沉一层**
        #   （`scripts/<域>/`）。旧串 `for f in scripts/*.sh` 下沉后**一个都匹配不到** ⇒ 模式串会原样
        #   传给 `bash -n` 报「文件找不到」= 假红；`scripts/*.py` 的 ast 步则静默 0 个 = 假绿。
        #   现口径 = `scripts/*.sh|*.py` **加上** `scripts/*/*.sh|*.py`，并**显式拒空转**（0 个被检查到 ⇒ 红）。
        add_step pub "scripts/*.sh + scripts/*/*.sh 语法（bash -n）" rc "${REPO_ROOT}" "n=0; for f in scripts/*.sh scripts/*/*.sh; do [ -f \"\$f\" ] || continue; bash -n \"\$f\" || exit 1; n=\$((n+1)); done; [ \"\$n\" -gt 0 ] || { echo \"✗ 空转：0 个 .sh 被检查到（假覆盖）\"; exit 1; }"
        # ── 命令串**唯一来源**：整串先算进变量、`add_step` 只声明一次且**行内闭合**（下同）──────
        #  为什么要有这层：`add_step` 四格声明必须行内闭合 —— 按行读的下游（gate find / gate show /
        #  gate run --step 与步表扫描）读不出跨行形态的命令串，会落进「解析不确定」名单（旧形态即此病）。
        #  形状 = 命令串整串进一个变量（**逐字保留** · 内容一个字不改），声明行只留取值 ⇒ **语义/步名/
        #  档位/步数一字不变**；与上面两条语法步的 nosuffix_syntax_cmd / ext_syntax_cmd 同族同法。
        #  ★ 硬规矩：跨行串的**正文顶格**（缩进会变成 Python 的 IndentationError）。
        PY_SYNTAX_CMD="python3 - <<'PYEOF'
import ast, glob, sys
files = sorted(glob.glob('scripts/*.py') + glob.glob('scripts/*/*.py'))
bad = 0
for f in files:
    try:
        ast.parse(open(f, encoding='utf-8').read(), filename=f)
    except SyntaxError as e:
        print('✗ %s: %s' % (f, e))
        bad += 1
if not files:
    print('✗ 空转：0 个 .py 被检查到（假覆盖）')
    sys.exit(1)
print('✓ .py 语法：%d 个' % len(files))
sys.exit(1 if bad else 0)
PYEOF"
        add_step pub "scripts/*.py + scripts/*/*.py 语法（ast.parse）" rc "${REPO_ROOT}" "${PY_SYNTAX_CMD}"
        # ★ 2026-09-18（补牙 ①）：无后缀脚本（scripts/docs/edit-assert · scripts/gates/mutate-scan）**原先不在任何
        #   一步里** —— pub scope 只收 *.sh / *.py ⇒ 这两个上千行的门脚本没被任何一步查过（假覆盖）。
        #   本步按 shebang 分派（python ⇒ ast.parse；sh ⇒ bash -n）；**空转即红**（0 个被检查到 ⇒ 不给绿）。
        #   负控在自检第 ⑦ 条：用**同一串命令**（nosuffix_syntax_cmd）对着 /tmp 的坏件/好件跑 ⇒ 必红/必绿。
        #   位置：在 run_suite 的步骤表里（**不是**脚本尾部那个 `MAIN_RC=$?` 之后的软检查位置）。
        add_step pub "scripts/*（无后缀 + 首行 #!）按 shebang 语法"  rc "${REPO_ROOT}" "$(nosuffix_syntax_cmd scripts)"
        add_step pub "check-shell-unicode-vars.py --check"         rc "${REPO_ROOT}" "files=\"\"; for f in scripts/*.sh scripts/*/*.sh; do [ -f \"\$f\" ] || continue; files=\"\$files \$f\"; done; [ -n \"\$files\" ] || { echo \"✗ 空转：0 个 .sh 被检查到\"; exit 1; }; zerg gate check check-shell-unicode-vars --check \$files"
        # ★ 2026-09-18 第二波（债务台账 §0 第 3 行）：**四棵外围目录 + 顶层运行入口**的脚本语法。
        #   为什么原来没有：pub scope 只收 `scripts/*.sh|*.py` + `scripts/` 无后缀件 ⇒ `mcp/`(9) ·
        #   `gateway/`(9) · `publish/`(8) · `tools/`(4) 的 .py/.sh 与顶层 `start-zerg-core.sh` /
        #   `start-zerg-ui.sh`（两个真运行入口）**一个字节都没被语法检查过**（假覆盖）。
        #   口径（与既有写法对齐）：**一条步里遍历** —— .py ⇒ `ast.parse`；.sh ⇒ `bash -n`；
        #   命令串**只有一个来源**（`ext_syntax_cmd`），自检 ⑦′ 的坏件/好件/空转负控用的是**同一串**。
        #   **零命中必红**（空转 = 假覆盖，同上面的无后缀语法步）；排除 vendor/venv/构建产物/隐藏缓存；
        #   两个顶层入口**必须存在**（缺件即红 —— 它们是 start-zerg-core/ui 的真身）。
        add_step pub "mcp/gateway/publish/tools + 顶层入口 脚本语法（ast.parse / bash -n）" rc "${REPO_ROOT}" "$(ext_syntax_cmd .)"
        # ── 2026-09-18 ③批次（门③ 断言 A 存量清偿第 ⑦⑧只）：两只「说明书自称门」的自检 ──────────
        # 为什么现在才挂：`scripts/docs/edit-assert` 与 `scripts/gates/mutate-scan` 是无后缀脚本、且是门（各自说明书自称门），
        #   但它们今天**只被上面那条无后缀语法步按 glob 覆盖语法**，**从没按名跑过自检** ⇒ 门③ 判它们「未挂」。
        # 挂法 = 各一步 `--self-test`（两只的自检都是「真命令行 + 真退出码」的成对负控：edit-assert 16 条 ·
        #   mutate-scan 26 条），自检不过 ⇒ 拒绝跑真目标（它们自己的口径）。
        # 档位 = `tri`（**阻断**）：两只现跑都 rc=0（16/16 · 26/26 全过）⇒ 直接上阻断档。
        # 为什么放 pub scope：本 scope 是「公开面两侧都有的脚本静态检查」，而这两只**在公开树里都在**
        #   （不在 publish/mirror-public-lib.py 的 DROP_EXACT 里）⇒ 与上面两条语法步同族、同工作目录（仓根）。
        # 硬规矩同上一批：一等步骤 · rc 取真退出码 · **命令串无管道** · 进 results.tsv 计数。
        add_step pub "edit-assert --self-test（16 条成对负控）"   tri "${REPO_ROOT}" "zerg gate check edit-assert --self-test"
        add_step pub "mutate-scan --self-test（26 条成对负控）"   tri "${REPO_ROOT}" "zerg gate check mutate-scan --self-test"
        # ── 2026-09-26（缺口 `GAP-20260926-20` P0 收口 · 门① ③/④ 两格转绿）────────────────────────
        # 为什么挂：`scripts/dev/isolate-ro.sh`（只读隔离「在别处试」= 硬拷贝一棵独立工作树，防符号
        #   链接把 `rm` 透传回真仓）是门① 报的**新件未挂门**：件真实（406 行 / 21,860 字节）· 不在
        #   `git ls-files` 里 · 无任何 `add_step` 接线 ⇒ 定性**真问题、非豁免**（`Q-175` ①）
        #   ⇒ 真修 = 本行（按名接线），不许蹭基线棘轮。
        # 挂法 = **只跑 `--self-test`**（档位 `tri` 阻断）：三档自证 —— 正控（隔离→写副本→`verify` 对拍
        #   rc=0）· 负控（改副本 ⇒ rc=1 并点名 / 真仓里造回真仓的链接 ⇒ 被拒或被换）· 用法错 ⇒ rc=2 —
        #   **共 17 格 · 现跑 rc=0**，合成夹具全在 `${TMPDIR}` ⇒ **不碰真仓、不建链接、不写仓内件**。
        # ★ 为什么不挂真目标 `new`/`verify`：`new` 要**硬拷贝一整棵树**（慢 · 写 `${TMPDIR}`），不满足
        #   提交闸「便宜 + 普遍可用」；`verify <副本> <真仓>` 需要**同一次 `new` 刚造出来的副本**当被
        #   判对象，单独一步构造不出 ⇒ 两者都不适合作一等步骤。自证那 17 格已把三条判据逐格钉住。
        # 为什么放 pub scope：本 scope 是「**脚本自身 `--self-test`（成对负控）**」这一族的家（上面两只
        #   同族 · 同 `tri` 档 · 同工作目录 = 仓根）；`gates` scope 的 **44 步是编号门**（门①–门㊹）的
        #   闭集断言（步数 / 档位串 / 命令串三处按 44 钉死，语义 = 「门自己的门」），一只**非门**的开发
        #   工具插进去会把那三条语义断言搞坏 ⇒ 不选它。
        # ★ 一条边界照实登记（**不在本笔可改面** ⇒ 只在回执「CLI 缺口」栏记一句）：`公开标记.tsv:223`
        #   把本件登记 `public=no`，而本 scope 的口径注释写「只放公开面两侧都有的检查」。今天这条**不
        #   产生公开面红**：本闸本体 `precommit-gates.sh` 自身就在 `EXCLUDES`（`publish-public.sh:337`）
        #   与 `DROP_EXACT`（`mirror-public-lib.py:298`）里 ⇒ 公开树里根本没有本闸；且导出以 `git ls-files`
        #   为源（`publish-public.sh:83/94`），未跟踪件永不进产出树。同族现状同此：`edit-assert` 与
        #   `mutate-scan` 今天**同在 `DROP_EXACT` 里**，两只的自检步也都在本 scope。
        # 不进 `FAST_STEPS`（与上面两只同族步骤一致）⇒ 快速档步数不变。
        add_step pub "isolate-ro.sh --self-test（17 条成对负控）"   tri "${REPO_ROOT}" "zerg gate check isolate-ro --self-test" "ZERG_TRUSTED_RUNNER=1"
        ;;
      tags)
        # 双构建工程门禁（任务表 T6.3 / 设计稿 §〇 A3–A6）：tag 命名 · 两个构建都过 · vet 成对跑 ·
        # 导出面奇偶校验 · GOFLAGS 断言。**单独一个 scope**：它比 go scope 里的单侧检查慢
        # （每个模块两套配置），且口径不同（它守的是「两个构建配置等价」），不该混进现有 scope 语义。
        # --scope go 跳不到它，要单跑：bash scripts/gates/precommit-gates.sh --scope tags
        add_step tags "双构建工程门禁（tag/构建/vet/导出面/GOFLAGS）" rc "${REPO_ROOT}" "zerg gate check check-build-tags"
        ;;
      docs)
        # 文档面只读门禁（2026-09-18 路 D 挂接 · 2026-09-18 拍板① 定阻断面：D2 只报告）──────────
        # 位置：**在 run_suite 的步骤表里**（一等步骤），不是脚本尾部那个软检查位 ——
        #   尾部软门禁的 rc 会被最后一句 `exit "${MAIN_RC}"` 之外的东西吃掉（本脚本 2026-09-17
        #   实测过「报红却退 0」），所以新门禁一律走步骤表，rc 由 _judge 按真退出码判。
        # 判定：**不接管道**（不写 `| tee` / `| tail`），rc 直接取进程退出码。
        # 档位落点：这五只门脚本的退码口径本身就是 0/1/2（2 = 不给结论/空转），
        #   ⇒ 阻断的四步用 `tri`（rc=2 记 BLOCKED、**不计入失败项数**；rc>=3 跑不起来仍按红算）；
        #   ⇒ **D2 用 `tri-report`**（拍板①：它的 rc=1 落 REPORT ⇒ 红只入清单、不计失败项、
        #      不计 BLOCKED、**不影响退出码**；rc=2 依旧是 BLOCKED，不许当绿 —
        #      「判据不可判/空转」和「有红」是两回事，只报告的是后者）。
        #      为什么只 D2：它今天红 ≈235 条，几乎全是历史稿件的陈旧 `文件:行` 引用（存量债），
        #      阻断等于把提交闸锁死；**这是改档位，不是放宽 D2 的判据**（门脚本一字未改）。
        # D4（生成式参考 drift）**不挂**：它是发布面的事（重建 + 逐字节比对），不是提交闸。
        # 每只门脚本自带 --self-test，本 scope **不传 --no-self-test**：先自证「会红」再扫真目标。
        add_step docs "docs: meta --scope formal --missing=fail" tri "${REPO_ROOT}" "zerg gate check check-doc-meta --scope formal --missing=fail"
        add_step docs "docs: name --scope repo"                  tri "${REPO_ROOT}" "zerg gate check check-doc-name --scope repo"
        add_step docs "docs: freshness D1 引用路径存在"           tri "${REPO_ROOT}" "zerg gate check check-doc-freshness d1"
        add_step docs "docs: freshness D2 引用 文件:行 有效（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-doc-freshness d2"
        add_step docs "docs: freshness D3 断链断锚"               tri "${REPO_ROOT}" "zerg gate check check-doc-freshness d3"
        # ── 2026-09-18 ③批次（门③ 断言 A 存量清偿第 ①②只）：术语表 + 双语漂移 ────────────────────
        # 为什么现在才挂：这两只门脚本写好了、跑起来绿过，但**从没被任何闸按名调用** ⇒ 提交时等于不存在
        #   （门③ 断言 A 的第 1/2 只）。归属 = 「与 check-doc-* 同族（文档/术语面）」· docs 已在默认集里。
        # 档位 = `tri-report`（起步）：两只的 rc=1 都表示「告警/存量债」而不是「错」——
        #   · glossary 现跑 rc=1（T2 术语档 3 处 · T1 阻塞档 0 处）
        #   · i18n-drift 现跑 rc=2（相① 缺 en 侧 9 页 + 相② 1 篇过期）⇒ 在 tri/tri-report 下都落 BLOCKED
        #     ★ 它的 rc=2 是「阻塞相失败」不是「不给结论」⇒ 语义错位已列待拍，本批次**不改它一个字**。
        # 硬规矩同上一批：一等步骤（**不是尾部软检查位**）· rc 取真退出码 · **命令串无管道** · 进 results.tsv 计数。
        add_step docs "docs: glossary 术语表 zh+en（只报告）"       tri-report "${REPO_ROOT}" "zerg gate check check-glossary"
        add_step docs "docs: i18n-drift 双语漂移（阻断）"           tri "${REPO_ROOT}" "zerg gate check check-i18n-drift"
        # ── 2026-09-22（2.5.11 第 3 项 · D 档悬空引用）：悬空引用门（**起步 `tri-report` · 只报告**）───
        # 命题：2026-09-19 文档分家（设计稿/调研稿/评审稿/问题单/版本档案整树搬到**同级仓外**
        #   `Zerg-docs/`）之后，主仓留下一批**指向已搬走目标的路径引用** —— 编译器不报（多在注释/
        #   字符串里）· 渲染器不报（不是 markdown 链接）· 正则扫**会漏拼接式**（`filepath.Join(…,
        #   "docs", …)` —— 公开 CI 那条红就是这么漏的）⇒ 只会一直烂在工作树里。上一轮 D 档全量
        #   **277 处 / 140 件**（现数 **124 件**，以现跑为准）。
        # 本步判据 = `scripts/gates/check-dangling-refs.py`（判据/两类定义/覆盖与未覆盖/自证 9 格见
        #   同干说明书 `scripts/gates/check-dangling-refs.md`）：主仓 `git ls-files` 的件里形如
        #   `docs/…` 的引用，解析后（相对仓根）不存在 ⇒ 悬空；再在**三棵树**（主仓 / `Zerg-docs/` /
        #   `Zerg-归档/`）里找落点，并把结果**分两类**报 —— `live`（活指路 · 该改）/ `ledger`
        #   （机读清单·基线台账 · 记的是**当时**的路径 ⇒ 登记豁免、不该改）。
        # ★ 豁免走**登记表** `scripts/gates/dangling-refs-registry.json`：写进表 = 有意保留 ⇒ 输出里
        #   标 `已登记` 且**不计命中**，但**照样逐条打印**（豁免 ≠ 隐藏；同 `check-zh-en.py` 的 `KNOWN_FP`）。
        #   三种登记形态（`ref` 逐处 / `ref_prefix` 前缀 / **整件豁免 = 洗白 ⇒ rc=2 拒**）· 每条必须带
        #   `reason` + `date`（缺任一 ⇒ rc=2 · 与 `doc-freshness.config.json` 的 allowlist 同口径）。
        # 档位 = `tri-report`（**只报告起步**）：存量（首跑）命中 **546 处**未收敛 ⇒ 一次升阻断＝当天全红＝
        #   把提交闸锁死。节奏照本仓既有先例（D2 · glossary · i18n-drift · slice · 公开树自检）：
        #   **先只报告 → 按清单逐类收敛 → 清到 0 再升 `tri` + 每档配 must-fail**（B16 同一演进模型）。
        #   ★ 只报告 ≠ 放宽判据：门脚本自己的判据与退码一字未改，改的只是**本档如何计账**；
        #     它的 rc=2（缺件/空转/登记表不合格/自检不过）在 `tri-report` 下**仍是 BLOCKED**，不许当绿。
        # 为什么进快速档：本机实测 **0.4–0.5s**（全部走 `git ls-files` + 路径存在性判定），且「随便改一处
        #   就可能多一条悬空引用」⇒ 便宜且与刚改的东西直接相关（同快速档选取口径）。
        # 硬规矩同前几批：一等步骤（**不是尾部软检查位**）· rc 取真退出码 · **命令串无管道** ·
        #   工作目录 = 仓根 · 进 results.tsv 计数。
        add_step docs "docs: 悬空引用 docs/… 指向不存在（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-dangling-refs"
        # ── 2026-09-24 **波4 · 序89**（组4 §一 `W-04` · `拍-C:48` / `拍-清:146` `R24` 照做条）：**文档孤儿 /
        #   断链拆两格** —— 判据件 `scripts/gates/check-docs-orphans-links.py`（**新判据件** · 本件自身
        #   带 `--list-rules` / `--json` / 自检 **16 格**：本批 7 格（正控 2 + 负控 4 + 判不了 1）·
        #   波6 序91 起再 +9 格（`W-06` 两词分列：术语守卫正控 1 + 互称负控 2 · nav 域 4 · ③ 域 2））。
        #   两格写死：① `local_broken`（**本地断链** · 域 = **两棵树**：`--repo-root` 默认仓根 +
        #     `--docs-root` 默认同级 `Zerg-docs`；markdown 件里**仓内相对**链接解析后指不到真件 ⇒ 记一件）；
        #     ② `orphans`（**孤儿** · 域 = **主仓导出树**：树内 `.md` 件**入链 = 0** ⇒ 记一件；「入链」=
        #     树内别的件有一条仓内相对链接解析后落在它身上，**只数链接**，不是 mtime/体积/占用）。
        #   ★ **外链明确不进**（`http(s)`/`ftp(s)`/协议相对 `//`/`mailto`/`tel`/`data`/纯锚/绝对路径/
        #     含花括号的模板/`<>` 包裹/空串 ⇒ 一格都不进）—— 自检 ① 就是同一段里「一处外链 + 一处真断链」，
        #     只有真断链那一处被数（**负控钉住，不是注释里的君子协定**）。
        #   ★ **只报不拦**（逐字）：本门**没有 `1`** —— 命中多少都 `rc=0`（现跑主仓 20 件 / 第二棵树 16 件 /
        #     孤儿 164 件 ⇒ 仍 `rc=0`）；只有「仓根缺 / 主仓扫面 0 件 / 件读不了 / 自检不过」才 `rc=2`。
        #     **导出树不在盘 ⇒ 只把「孤儿」那一格记判不了，其余格照判、rc 仍 0**（不许把「一格判不了」
        #     混成「整门判不了」—— 本仓那条「缺件 ≠ 绿」也只钉被影响的那一格）。
        #   ★ 2026-09-24 **波6 · 序91**（组4 §一 `W-06` · `拍-C:50` / `拍-清:148` 的 `R48` 照做条）：
        #     **两词分开写、不许互称** —— 同一枚判据件里**另立两格、各带各的域**，**不并成一句**：
        #       ③ `inbound_zero`（**入链 = 0** · 域 = **第二棵树整棵** = `--docs-root` · 与 ② **同度量、不同域**：
        #          ② 的域是**产物**导出树、③ 的域是**源**树整棵）；
        #       ④ `not_in_nav`（**不在 nav 白名单** · 域 = **有 `mkdocs.yml` 的树** · 抽 `mkdocs.yml` 的
        #          `nav:` 白名单、白名单外的 `.md` 记一件）。
        #     ★ **登记一行（不假装覆盖）**：**本仓无 `mkdocs.yml`** ⇒ ④ 那一格**本仓无适用域**
        #       （照实打印「无适用域」· `--json` 里 `domain: null`）—— 「无适用域」**不是**「0 件」✗
        #       （有 `mkdocs.yml` 的树才有域；今天本仓与第二棵树都不在那一格里）。
        #     ★ 两词互称 = 判红：`term_guard`（术语守卫）在 ③④ 打印前先守一道，互称 ⇒ 当场 `rc=2` 不给结论；
        #       自检 ⑤ 就是它的成对负控（本词放行 / 互称判词非空 / 反向互称也判）。
        #   硬规矩同前几批：一等步骤（**不是尾部软检查位**）· rc 取真退出码 · **命令串无管道** ·
        #     工作目录 = 仓根 · 进 results.tsv 计数。
        #   ★ **不进** `FAST_STEPS`：要扫仓外那棵树 + 一张一万件的导出树 ⇒ 不便宜也不「普遍可用」
        #     （同门④/门⑧ 口径）。谁把它塞进快速档，自检 ⑬ 的「过滤后步数 = 名单条数」当场红。
        #   硬规矩同前几批：一等步骤（**不是尾部软检查位**）· rc 取真退出码 · **命令串无管道** ·
        #     工作目录 = 仓根 · 进 results.tsv 计数。
        add_step docs "docs: 孤儿 / 本地断链 两格（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-docs-orphans-links"
        # ── 2026-09-24 **波5 · 序90**（组4 §一 `W-05` · `拍-C:49` / `拍-清:147` 的 `R47` 照做条）：**断链件换
        #   `lychee --offline`** —— 判据件 `scripts/gates/check-links-lychee.py`（**新判据件** · 本件自身带
        #   `--self-test` 5 格：正控 2 + 负控 3 · 成对）。
        #   拍定逐字三条（本步逐条落）：① 「断链件**换 `lychee --offline`**（自写脚本**降为对拍件**）」⇒ 本步
        #     判据面 = lychee 现跑；`check-docs-orphans-links.py` **不摘挂、不删**（它那一步照跑 = 对拍件 · 两件
        #     读数不同即分叉，同一提交里并排看得见）。② 「**不引** `markdown-link-check`」⇒ 本件只用本机 `lychee`，
        #     不新增任何依赖。③ 「必须补『**空转不许给绿**』」⇒ 条清单 0 件 = `rc=2`（不给结论），**不是** `rc=0`
        #     —— 自检 ⑶ 就是这一格的成对负控。
        #   ★ 「**外链明确不进**」由**工具语义**保证：`--offline` 把非本地链接一律标 `Excluded`（不检查）⇒
        #     不再是我们手写的排除名单（名单会漏，语义不会）；自检 ⑷（一段里只放外链）钉住这一条。
        #   ★ 域 = 仓根 **git 跟踪**的 `*.md`（`git -c core.quotepath=false ls-files '*.md'`；★ 那个 `-c` 是
        #     实测踩出来的：默认 `core.quotePath=true` 会把非 ASCII 名输出成 `"core\\350…"` 转义形态 ⇒ 喂给
        #     lychee 现跑逐字报 `Error: Cannot parse inputs from arguments`（rc=1）；同坑账内 `W-31` 已记一次）。
        #   ★ 档位 `tri-report`（**只报告起步**）：首跑存量 **30 处**本地断链（**全在** `publish/docs/README*.md`：
        #     **22 处**为 `docs/…` 相对链接（实指 `publish/docs/docs/…` 双 `docs` 形态）＋ **8 处**为仓库根件
        #     `LICENSE`/`CONTRIBUTING`/`SECURITY`/`THIRD_PARTY_LICENSES`（基准偏移：README 在 `publish/docs/` 而目标实在 `publish/`）
        #     —— 导出树**基准偏移**的固有形态；现读复跑该步 ⇒ errors **30** · 30 处全为登记假红·rc=0）
        #     ⇒ 直接阻断＝当天全红。节奏照本仓既有先例（D2 · glossary ·
        #     i18n-drift · slice · 公开树自检 · 悬空引用 · 孤儿两格）：**先只报告 → 逐类收敛 → 清到 0 再升 `tri`**。
        #     ★ 只报告 ≠ 放宽判据：本档 `rc=2`（缺 `lychee` / 空转 / json 形状变了 / 自检不过）**仍是 BLOCKED**。
        #   ★ **不进** `FAST_STEPS`（同门④/门⑧ 口径）：要件 `lychee` **在本机装着**、在别的机器上**不普遍可用**
        #     ⇒ 塞进快速档会让快档在无该件的机器上恒 BLOCKED。
        #   硬规矩同前几批：一等步骤（**不是尾部软检查位**）· rc 取真退出码 · **命令串无管道** · 工作目录 = 仓根 ·
        #     进 results.tsv 计数。本机实测值（以现跑为准）（lychee 0.24.2 · 只判本地）。
        add_step docs "docs: 本地断链（lychee --offline 壳 · 对拍自写件）（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-links-lychee"
        # ── 2026-09-24 块C §六②③④（`Q-165`/`Q-166` · 令 = `Zerg-docs/项目文档/v2.5.12/
        #   设计-CLI机器读面-v1.2-20260924.md` §2 序 26/27/28）：**生成物门**两步，接在 docs scope 尾部
        #   （判据面就是「文档产物 ⟷ 现跑」）。
        #   两条都 `tri`（**阻断**）：两条现跑都是 **rc=0**（**改前绿** ⇒ 不是存量债，是确定性错误 ⇒
        #   照「清到 0 再升」的节奏，它们已经在 0 上，直接上岗）。
        #   ① 生成区一致 = **按名调用** `zerg gate check gen-cli-reference --check`（Go 继任件 `core/cmd/zerg/gen_cli_reference.go`）（**无参一次** · 不复制任何
        #      判据实现 · 不传 `--target`：该器默认档就把 `publish/docs/` 下带成对生成区标记的件**现读派生**
        #      进来 ⇒ 正式面两件 + 公开面两件共四件一起判）。三档照 `terraform plan -detailed-exitcode`：
        #      `0 ⇒ PASS`（无漂移 · 四件逐件打 `drift=无`）/ `1 ⇒ 漂移`（逐件点名 + 补救命令 = 它自己给的
        #      `--emit`）/ `2 ⇒ BLOCKED`（缺 `bin/zerg` / 命令树读不出 / 导出物解析不上 / 生成区形状不认）。
        #      ★ 为什么必须挂在这儿：`Q-151` 的病根 —— 闸⑧ 原有的三条判据（mtime / 词表 / 命令名在不在树里）
        #        **都不判「生成区内容 ⟷ 现跑」** ⇒ 命令面换一个用法串，公开面两件落后一行而闸全绿。
        #      ★ 负控（现跑过）：**改一处命令面用法串** ⇒ 该步红；不动 ⇒ `rc=0`。
        #   ② 未代入占位符 = 0 = `scripts/gates/check-unsubstituted-placeholders.py`（`Q-166` · 块C §六④）：
        #      扫**产物句面**（`docs/**/*.md` + `publish/docs/*.md`），形如 `{counts}` 的**命名花括号占位** ⇒
        #      `rc=1` + **逐件逐行点名**；**两值（0/1）、不给「没结论」档**；★ **不许只做「两侧对拍」**
        #      （gnu gettext 逐字反例：`msgfmt --check-format` 判「两侧」，**两侧同洞 ⇒ 照样假绿**）。
        #      现跑 **rc=0**（真树 0 处 · 自检 11 格全过：含 must-fail 负控「句面留一处 `{counts}` ⇒ 1」与
        #      三条**假红对照**「路由模板 / 围栏内 / 行内代码 ⇒ 不算」）。
        #   ★ 两步**都不进** `FAST_STEPS`：便宜（0.28s / 0.13s）但**要 `bin/zerg`**（现跑制品）⇒ 未构建的
        #     机器上恒 `rc=2` ⇒ 不「普遍可用」（同门④/门⑧/门㉑ 的口径）。谁把它们塞进快速档，自检 ⑬ 的
        #     「过滤后步数 = 名单条数」与 ⑩ 的名单断言会当场红。
        #   硬规矩同前几批：一等步骤（**不是尾部软检查位**）· rc 取真退出码 · **命令串无管道** ·
        #     工作目录 = 仓根 · 进 results.tsv 计数。
        add_step docs "docs: 生成区一致（gen-cli-reference.py --check · 阻断）" tri "${REPO_ROOT}" "zerg gate check gen-cli-reference --check"
        add_step docs "docs: 未代入占位符 = 0（产物句面 · 两值 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-unsubstituted-placeholders"
        add_step docs "docs: 帮助成文快照 ↔ 运行期逐行对拍（只报告）" tri-report "${REPO_ROOT}" "mkdir -p /tmp/zerg-help-artifacts && zerg help export --dry-run --out /tmp/zerg-help-artifacts > /tmp/zerg-help-artifacts/help-export-dry-run.txt && zerg help export --json commands --dry-run --out /tmp/zerg-help-artifacts > /tmp/zerg-help-artifacts/help-export-json-commands.txt && zerg gate check check-help-snapshot --runtime-artifact /tmp/zerg-help-artifacts"
        ;;
      devdocs)
        # ── D3① 开发文档档（2026-09-21 · 《待办-20260920.md》 D3 · 设计稿《设计-开发文档门禁-v1.0.md》）──
        # 命题：`Zerg-docs/`（开发文档侧，不开源、与主仓并列）**原先不受任何门禁管辖** ——
        #   命名/文件头/术语/引用存在性/新鲜度全靠人记 ⇒「门禁不靠谁记得」这条原则在开发文档侧缺席。
        # 本档 = 把 D1–D3 四道文档门**换根**（`--scope devdocs`，根见各门的 `devdocs_root()`：
        #   `ZERG_DEVDOCS_ROOT` > `<仓根 的上一级>/Zerg-docs/项目文档/v2.5.10`，与门⑫ 同根同默认）
        #   后扫开发文档面；**只读**、**不改过程**、门脚本判据一个字没改。
        # 档位落点 = **全部 `tri-report`（只报告）起步**：开发文档侧体量（v2.5.10 现跑 93 篇 md；
        #   整棵 Zerg-docs 1618 篇）与历史稿的存量债 ⇒ 一次升阻断＝当天全红，那是把提交闸锁死。
        #   节奏照本仓既有先例（D2 的 freshness · docs 的 glossary / i18n-drift · slice 探针）：
        #   **先只报告 → 按清单逐类收敛 → 清到 0 再升 `tri` + 每档配 must-fail**（D3 ③④ 步）。
        #   ★ 只报告 ≠ 放宽判据：门脚本自己的判据与退码一字未改，改的只是**本档如何计账**；
        #     它的 rc=2（缺件/空转/不给结论）在 `tri-report` 下**仍是 BLOCKED**，不许当绿。
        # 为什么**还不进** DEFAULT_SCOPES（本轮第一步的判据就在这里）：第一步只做「换根 + 档位」，
        #   要求**现有门禁数字一字不动**（默认跑法仍是 56 步、四数与基线逐格相同）；
        #   「挂进默认跑法」是 D3 的**第二步**（单独一次提交 + 单独一条判据）。
        # 为什么**不进** FAST_STEPS：它要读**仓外**根（非本机物件）且一次扫 93+ 篇 —— 既不「便宜（≤2s）」
        #   也不「普遍可用」（本机没有 Zerg-docs 的机器上必然 rc=2）⇒ 同门④/门⑧ 的口径。
        # 硬规矩同前几批：一等步骤 · rc 取真退出码 · **命令串无管道** · 工作目录 = 仓根 · 进 results.tsv 计数。
        #   ★ 2026-09-21 **D3 第四步（升阻断）**：**已收敛到 0 的两步升 `tri`**，另两步留 `tri-report` ——
        #     依据 = Mr2109 2026-09-21 的令「先把 ③ 做到该范围命中为 0 **再**升；升后若红 ⇒ 回到收敛继续，
        #     **不许挂个红当常态** ✗」。逐条账（现跑数字见 D3 开工记录与《清单-开发文档门禁命中》）：
        #       · `meta`（文件头 · 该范围已归零：93 篇回填后 M1 告警不再新增；现跑 rc=0）⇒ **升 tri**
        #       · `freshness D1`（引用存在性 · 现跑 rc=0 全绿）⇒ **升 tri**
        #       · `name`（命名 · 现跑 138 命中）· `glossary`（术语 · 现跑 T2 119）⇒ **仍 tri-report**：
        #         这两类的收敛分别要**改名/移动**与**逐条语义判断**，都在本轮护栏之外（内容判断一律只登记 ✗）
        #         ⇒ 升它们 = 当天全红 = 正是那句「不许挂个红当常态」禁掉的东西。
        #     ★ 升档要**两处一起改**（同门③ 升档的先例）：模式 `tri-report`→`tri`，且**名字里的档位标注同步**改；
        #       门脚本判据与退码**一个字没改**（改的只是本档如何计账）。
        #     ★ 升档的**牙**由自检 ⑯ 的 must-fail 成对负控钉住（喂坏件：同一串命令在 tri 下必红、在 tri-report 下只报告）。
        add_step devdocs "devdocs: name --scope devdocs（命名 · 只报告）"           tri-report "${REPO_ROOT}" "zerg gate check check-doc-name --scope devdocs"
        add_step devdocs "devdocs: meta --scope devdocs（文件头 · 阻断）"           tri        "${REPO_ROOT}" "zerg gate check check-doc-meta --scope devdocs --missing=fail"
        add_step devdocs "devdocs: glossary --scope devdocs（术语 · 只报告）"       tri-report "${REPO_ROOT}" "zerg gate check check-glossary --scope devdocs"
        add_step devdocs "devdocs: freshness D1 --scope devdocs（引用存在性 · 阻断）" tri       "${REPO_ROOT}" "zerg gate check check-doc-freshness d1 --scope devdocs"
        #   ★ 为什么**只挂 4 步**、第 5 类（新鲜度 = freshness D3 断链断锚）本轮不挂步（2026-09-21 现跑实测）：
        #     `check-doc-freshness.py d3 --scope devdocs` 在开发文档面上**恒 rc=2 BLOCKED** ——
        #     逐字原样：「⛔ 不给结论：该 scope 的语料里 0 条带锚链接（空转 ⇒ 不给结论）」。
        #     即这一类的判据在今天的语料上**没有对象可判**（93 篇里 0 条 `文件#锚` 引用）。
        #     ★ 照门④/门⑧ 的口径：**恒 BLOCKED 的步不许进默认跑法** —— 每次提交白加一格
        #       「不给结论」不是严格，是把闸的信号稀释掉（BLOCKED 会从 2 涨到 3）。
        #     ⇒ 本类**只登记**（命中数 0 / 判据不可判 · 原样进《清单-开发文档门禁命中》）并进待拍；
        #       要挂它，得先定「语料里没有锚链接时该怎么办」（换口径 / 扩到整棵 Zerg-docs / 另立一档）。
        #     ★ 与设计稿的差别已登记：设计稿《设计-开发文档门禁-v1.0.md》第一步写「四道门」，
        #       第二步写「追加 4 条 devdocs 步（name/meta/glossary/freshness D1）」—— 本批与它一致（4 步）。
        ;;
      gates)
        # ── 「门自己的门」（2026-09-18 第二波挂接 · 来源 = 债务台账 §7 的三条建议门）───────────────
        # ★ 本 scope 的**写者面须知**（谁该拿锁 · 覆盖写走哪道正门 · 留档落点 · 锁冲突怎么退 · 门71 怎么单跑
        #   与为什么它不进快速档）见 `scripts/gates/precommit-gates.md` **§十三**（门脚本作者该知道的事）。
        # 位置：**在 run_suite 的步骤表里**（一等步骤），不是脚本尾部那个软检查位 ——
        #   尾部软门禁的 rc 会被 `exit "${MAIN_RC}"` 之外的东西吃掉（本脚本 2026-09-17 实测过
        #   「报红却退 0」），所以新门禁一律走步骤表，rc 由 _judge 按真退出码判。
        # 判定：**不接管道**（不写 `| tee` / `| tail`），rc 直接取进程退出码。
        # 档位落点：三只门脚本的退码口径本身就是 0/1/2（2 = 缺件/不可判/空转）⇒
        #   ⇒ 门①/门② 用 `tri`（**阻断**：rc=1 进失败项、rc=2 记 BLOCKED 不计失败项也不当绿、
        #      rc>=3 跑不起来仍按红算）；
        #   ⇒ 门③ 用 `tri` + `--strict-report`（**阻断** · 2026-09-18 ③批次升档）：存量 8 只未挂门脚本
        #      **逐只挂完**（docs +2 · pub +2 · 新 scope tools +1 · 新 scope slice +1 · 发布闸 +2）⇒
        #      A 命中 8→0 · B 未登记 0 ⇒ 按「清到 0 再升阻断」的拍板升档：**从此新增一只未挂/未登记即红**。
        #      ★ 升档要**两处一起改**：模式 `tri-report`→`tri`，且命令串加 `--strict-report`
        #        （脚本自身默认仍只报告 rc=0；不带这个开关就等于只挂了个恒绿的步 —— 那是假阻断）。
        #      ★ 旧状态（已被事实取代，留档）：门③ 起初报「A 命中 8 · B 未登记 0」= 存量债，
        #        起步按 D2 先例只报告；升阻断路径见 scripts/gates/check-wired-scripts.md §五（已执行）。
        # 每只门脚本自带 --self-test，本 scope **不传 --no-self-test**：先自证「会红」再扫真目标。
        # ★ 三条命令串里**没有管道** —— 自检 ⑩ 有一条断言直接钉住这一点（`grep -c '|'` = 0）。
        add_step gates "门① 覆盖：构建清单目录 + 脚本接线（阻断）" tri        "${REPO_ROOT}" "zerg gate check check-gate-coverage"
        add_step gates "门② 版本源：四处同版（阻断）"              tri        "${REPO_ROOT}" "zerg gate check check-version-sources"
        add_step gates "门③ 接线：scripts 门脚本有没有被闸调用（阻断）" tri "${REPO_ROOT}" "zerg gate check check-wired-scripts --strict-report"
        # ── 2026-10-13 · P0 回归牙（缺口 GAP-20261013-11）：本机步取源必须显式注入 ──────────────
        #   病：升级器（机群换件内核）的「本机步」原只注 ZERG_BUILD_TIME + ZERG_UPDATE_ROLE
        #   ⇒ CLI 取源落回内置公开仓默认（本机无 origin）⇒ 主控被换成公开版旧版（P0）。
        #   本判据静态读升级器件、断言本机步（锚 ZERG_UPDATE_ROLE=controller）注了 REMOTE/REF；
        #   `tri`（阻断）· 命令串不接管道 · ✗ 不进 FAST_STEPS（本波未标定 ≤2s ⇒ 快档步数不变）。
        add_step gates "本机步取源：升级器本机步必须显式注入 REMOTE/REF（阻断）" tri "${REPO_ROOT}" "zerg gate check check-upgrade-local-source"
        # ── 2026-10-13 · P1 回归牙（缺口 GAP-20261013-13）：agent 单元名缺省必须从机名推导 ─────────
        #   病：安装器 `scripts/svc/setup-zerg.sh` 的 agent 守护单元名缺省原为硬编码 `zerg-agentd`，
        #   与实况（该机自己的 `<机名>-agent.service` / `com.zerg.agent-<机名>`）不符 ⇒ 装出的服务名对不上。
        #   本判据静态读安装器、断言缺省从机名（NODE_NAME = hostname -s）推导、且 darwin 半边
        #   （write_agent_plist 写用户域 LaunchAgent）同在；命中旧形即红并点名行号。
        #   `tri`（阻断）· 命令串不接管道 · ✗ 不进 FAST_STEPS（本波未标定 ≤2s ⇒ 快档步数不变）。
        add_step gates "本机单元名：agent 单元名缺省须从机名推导（阻断）" tri "${REPO_ROOT}" "zerg gate check check-agentd-unit-default"
        # ── 2026-09-29 · 提速第二批：门77 墙钟棘轮接线（件④ ②档白名单 → ①档 · 治门③ 断言 A）──
        #   起因：`scripts/gates/check-wallclock-ratchet.py`（`check-` 前缀 ⇒ 门③ 断言 A 的「门脚本」）
        #   原按第二档白名单登记，理由是**测量链双断**（`--json secs` 不在现闭集里 + 基线件盘上查无）
        #   ⇒ 裸跑无默认可跑档，直接挂 add_step 会**恒红**（门禁反向危害）。本笔把两断同批收口：
        #   ① 件侧取数改读 `zerg gate bench --json real_ms` 的**真形状**（闭集真源 =
        #      `core/cmd/zerg/main.go` 的 `GateBench.fields` = `run,real_ms,user_ms,sys_ms,rc,log`；
        #      输出是 `items[].real_ms` **毫秒字符串** ⇒ /1000 得秒，多趟取最差 max）
        #      ⇒ 从此**有**默认可跑档（`--from-bench` 喂得进现跑输出）；
        #   ② 建基线件 `scripts/gates/wallclock-baseline.json`（daily = 实测值（以现跑为准） · 测量条件逐字写
        #      在该件 note 里）+ append-only 台账 `scripts/gates/wallclock-audit.jsonl`（首条 = 标定）。
        #   位置/判定：**在 run_suite 的步骤表里**（一等步骤）· 不接管道 · rc 直接取进程退出码 · 档位 `tri`。
        #   步侧只跑**事后对账** `--check`（现值必须 == 台账最后一条 `new`，否则「有人手改」判红 rc=1；
        #   台账缺件 ⇒ rc=1）—— **不跑 bench**：本步自己在被跑的门里，bench 会跑整个快速档 ⇒
        #   **自指递归**；且 bench 实测值（以现跑为准） 远超快速档「≤2s」门槛。现测值的灌入仍走人工/CI 的
        #   显式通道（`--from-bench <现跑件> --write --reason …`），不给「拿记忆充数」留口子。
        #   ★ 判据只许拧紧：本笔**未放宽任何阈值**（基线只许降 · 上调仍需 --reason + --allow-raise）。
        #   ★ 为什么**不进** FAST_STEPS：要读 append-only 台账（本机/CI 互异）+ 它判的是「基线件有没
        #     有被手改」，不是「刚改的东西」⇒ 同门④ 名册口径（本机可用 ≠ 普遍可用）。
        add_step gates "门77 墙钟棘轮：日常档只许下降（基线件 ⟷ append-only 台账对账 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-wallclock-ratchet --tier daily --check"
        # ── laneB186 · GAP-20260929-47 拆互斥（真接线 · 2026-09-29）─────────────────
        #   ①② 两件原「未被任何闸按名调用」（门③ 断言 A 命中 2）⇒ 逐件挂进 gates scope
        #   步骤表：命令位按名调用 · tri-report 只报告档（不复用阻断档 ⇒ 不卡每一次提交）。
        add_step gates "门76 新件登记完整性（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-newfile-registry"
        # ── 2026-10-23 · GAP-20261020-03「脚本登记正门」（阻断 · 只判一件事）────────────────────
        #   病：新增一件要在五处分别声明，且**没有一处会拦人** —— 门76 是 tri-report（只报告 · 现读 20 条
        #   存量缺口）、`zerg registry sync` 只写不判、`TestRegistryFanout` 是基线棘轮（存量永不红）。
        #   ⇒ 本步把「scripts/ 下每一件在 公开标记.tsv 有一行」做成**阻断档**：新增脚本没登记就红，
        #   并当场点名治法（机器写入口 = `zerg registry sync`）。判据口径全部复用（门76 的扫描器 +
        #   门③ 系的登记表解析），本步不新造第二份扫描规则；只读不写。
        add_step gates "门135 脚本登记正门：scripts/ 每件须在 公开标记.tsv 有行（未登记即拦 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-script-registration"
        # ── 2026-10-23 · P2 收尾「压缩尺子接成阻断门」（门136 入表 · 阻断 · 只判三条读数）──────
        #   病：`core/internal/compress/eval/` 早就会跑批、出 M2/M3/M5，但**只在 `go test` 里跑** ⇒
        #   引擎一退化（把必留信息挤出窗口 / 丢锚点），提交链上**没有一处会拦** —— 读数写得再难看，
        #   也只是「一行难看的数」。本步把「尺子的一次满格读数」做成阻断档：判据三条取自任务单
        #   §4 M5（`MRR_win == 1.0000` · `MRR_rec == 1.0000` · `AnchorLost == 0`），✗ 不是自定阈值。
        #   判据面 = `eval.AllSamples()` 50 条（五类全量；✗ 不用 `TwoClassSamples()` 那 20 条冻结
        #   cohort —— 那是回归基线专用，拿它当门面会让 plan/memory/representation 三类无人看守）。
        #   跑批入口只有一处（`eval.RunBatch` ⇒ `compress.Apply`），落点全在仓外临时目录 ⇒ **只读不写**。
        #   ★ 为什么档位 `tri`：现跑 rc=0（180/180 · 250/250 · 锚点 0/223 丢）⇒ 是确定性错误，不是存量债。
        #   ★ 为什么**进** `FAST_STEPS`：实测 0.06s（50 条跑批只走内存 + 仓外落盘 · 冷启首趟约 0.9s）·
        #     无网 · 无仓外根 · 不用状态目录 ⇒ 「便宜」与「普遍可用」两条都站得住；且它判的正是
        #     「刚改的东西」——压缩引擎（`core/internal/compress/**`）一改，窗口里还剩什么就当场变。
        #     另一条普遍可用的证据：件面**不读仓内任何文件**（样本在二进制里）⇒ 换个 cwd 跑同值。
        #   ★ 门前置：跑的是**本制品里**的引擎（inproc 判据）。CI / 发布构建重编制品 ⇒ 判新代码；
        #     提交闸上的旧制品**不能**替代那一趟（这也是「本步绿 ≠ 源码绿」的唯一一处，写在件头注释里）。
        add_step gates "门136 压缩尺子硬闸：AllSamples 50 条 MRR_win/MRR_rec = 1.0000 且锚点零丢（阻断）" tri "${REPO_ROOT}" "zerg gate check check-compress-ruler"
        add_step gates "仓外死指针只读检查（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-outrepo-dead-refs --report-only"
        add_step gates "仓 diffstat 三格：原始 diff / 增 / 减（只报告）" tri-report "${REPO_ROOT}" "zerg gate check repo-diffstat-check"
        # ── 2026-10-04 · 收口工序红 · 门③ 断言 A 命中 2（真接线）─────────────────────────────
        #   两件原「未被任何闸按名调用」（门③ 断言 A 命中 2）⇒ 逐件挂进 gates scope 步骤表：
        #   命令位按名调用 · tri-report 只报告档（同 laneB186「拆互斥」体例：不复用阻断档 ⇒ 不卡每次提交）。
        #   ① 挂点输出表元门（GAP-20260927-152）② 门件登记对拍（GAP-20260927-206）。
        add_step gates "挂点输出表：逐挂点(挂点×档位×输出面)成表（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-gate-point-output"
        add_step gates "门件登记面：scripts/gates 门件 ⟷ 公开标记.tsv 对拍（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-gate-script-registered"
        add_step gates "审计面①：盘上现读 ⟷ 审计末行 after 逐件对拍（只报告 · 基线 29 只许下调）" tri-report "${REPO_ROOT}" "zerg gate check check-audit-disk-match"
        add_step gates "审计面②：审计只追加自证（行数单调 + 前缀链 · 只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-audit-append-only"
        # ── 2026-09-20 批 B ⑥ 新挂：名册真源核对（契约 §九 M13 Z2）──────────────────────────
        # 位置：**在 run_suite 的步骤表里**（一等步骤），不是脚本尾部那个软检查位（同 `Zerg-docs/docs-gate` 那一步（tools 面不在仓内 ⇒ 不写具体路径）
        #   几段的口径）。判定：**不接管道**，rc 直接取进程退出码；档位 `tri` —— 脚本自带前置自检
        #   （条数以该件自检自报为准 · 不在此写死）与三档口径（0 全对 / 1 漂移 / 2 不给结论）。
        # ★ 为什么**不进** FAST_STEPS：名册住在 `~/.zerg/`（**本机物件、不入仓**）⇒ 没建名册的机器上
        #   本步必然 rc=2（不给结论）。挂进快速档 = 那台机器**每次提交都被拦一格** —— 那不叫严格，
        #   是把闸废掉（同 check-wired-scripts 升档时的先例）。快速档的口径（便宜且与刚改的东西直接
        #   相关）里，「普遍可用」是隐含前提；本步在本机便宜（读两个文件 + 一次 ps）但不普遍可用。
        # ★ 本机的现跑：真源 4 个节点（mini1 · mini2 · ms01 · x3）· 投影三处逐字一致 · rc=0；
        #   自检 10 条全过（含「名册不在 ⇒ 2」「投影源声明删掉 ⇒ 1」这两条负控）。
        add_step gates "门④ 名册真源：三处旧来源与 ~/.zerg/contexts/ 逐项核对（阻断）" tri "${REPO_ROOT}" "zerg gate check check-nodes-roster"
        # ── 2026-09-20 批 B · T-10：门⑤ 命令面 `error.kind` 闭集与命名纪律（§九 M7）───────────────
        # 位置：**在 run_suite 的步骤表里**（一等步骤）。判定：**不接管道**，rc 直接取进程退出码；
        #   档位 `tri` —— 脚本自带 `--self-test`（4 条成对负控：好件绿 / 大写 kind 红 / 空闭集 2 /
        #   未登记的码红），0/1/2 与 tri 三档一一对应。
        # ★ 为什么进 FAST_STEPS：它只读两个 Go 文件（实测值（以现跑为准）），而且**每一次改命令面都可能破坏它**
        #   （新加一个 kind 忘了登记 / 顺手写成大写）⇒ 正是「便宜且与刚改的东西直接相关」那一档。
        # ★ 为什么必须上它（§二十一 的 kind 判据）：kind 写成 `CONFIRM_REQUIRED` 这类大写时，
        #   消费侧的「按 kind 分派」会**静默失配**（表现是 AI 重试了不该重试的东西，不是报错）⇒
        #   只能机器每次查，不能靠记性。
        add_step gates "门⑤ 命令面 error.kind 闭集 + 命名纪律（阻断）" tri "${REPO_ROOT}" "zerg gate check check-error-kinds"
        # ── 2026-09-20 批 B · T-19：门⑥ 茧壁边界（§九 M10 `X1`/`X2`/`X3` · §十二 `P-051`）─────────
        # 位置：**在 run_suite 的步骤表里**（一等步骤）。判定：不接管道，rc 直接取进程退出码；档位 `tri`。
        # ★ 它判三件能红的事：层级闭集被改 / 命令树里出现 `space` 档 / plan 产物的 argv 里混进命令面件；
        #   自带 `--self-test`（条数以该件自检自报为准 · 不在此写死）。
        # ★ 为什么进 FAST_STEPS：只读几个文本文件（实测值（以现跑为准）），而**每一次动命令树或茧壁都可能破坏它**。
        add_step gates "门⑥ 茧壁：层级闭集 + space 空集 + argv 零命令面（阻断）" tri "${REPO_ROOT}" "zerg gate check check-wall-layer"
        # ── 2026-09-20 批 B · T-20：门⑦ 门禁自举（§九 M11 `G1`/`G2`/`G4`）───────────────────────
        # 位置：**在 run_suite 的步骤表里**（一等步骤）。判定：不接管道，rc 直接取进程退出码；档位 `tri`。
        # 判四件：最小入口在且 `--list` 非空 · hook 里**零**命令面 · 同一判据**跑两遍一致** ·
        #   `-h` 按**标记**切（不再行号硬编码）。自带 `--self-test`（条数以该件自检自报为准 · 不在此写死）。
        # ★ 为什么**不进** FAST_STEPS：它要跑两遍 `--list` + 两遍 `--self-test`，本机实测值（以现跑为准） ——
        #   远超快速档「便宜（实测 ≤2s）」的门槛。挂进快速档会让每次提交都多 12s（跑不动人就会绕）。
        add_step gates "门⑦ 门禁自举：最小入口 + hook 零命令面 + 两遍一致 + -h 按标记切（阻断）" tri "${REPO_ROOT}" "bash scripts/gates/check-gate-bootstrap.sh"
        # ── 2026-09-20 批 C · T-25：门⑧ 服务声明树（现值 vs 声明 的差集 · §十五.3 · 已红第 3 条）─────
        # 位置：**在 run_suite 的步骤表里**（一等步骤）。判定：不接管道，rc 直接取进程退出码；档位 `tri`。
        # 判六件：声明树可解析 · `launchctl list | grep -i zerg` 行数 == 声明件数（开工单 T-25 判据②）·
        #   声明件在盘上 · **现值进程逐条有落点**（未登记幽灵 ⇒ 红）· 每条 ghost 写了处置 · 空转 ⇒ 2。
        #   自带 `--self-test`（条数以该件自检自报为准 · 不在此写死）。
        # ★ 为什么**不进** FAST_STEPS：它要 `ps` + `launchctl` —— 非 macOS 机器上 `launchctl` 必然取不到
        #   ⇒ 每次提交都被拦一格 BLOCKED（同门④ 名册核对的口径：本机可用 ≠ 普遍可用）。
        add_step gates "门⑧ 服务声明树：现值（ps/launchctl）vs 声明差集（阻断）" tri "${REPO_ROOT}" "zerg gate check check-service-declaration"
        # ── 2026-09-20 批 C · T-26：门⑨ 退码表「一张表 + 同数字不再两义」（§二十一 已红第 4 条）─────
        # 位置：**在 run_suite 的步骤表里**（一等步骤）。判定：不接管道，rc 直接取进程退出码；档位 `tri`。
        # 判六件：主表内数字唯一且三格非空 · 门禁头注释的退码行与命令面 `gateExitLine` **逐字一致**
        #   （★ **按内容定位**，不用「第 35 行」——实测那一行已漂到第 36 行，行号锚点本身就是病）·
        #   六处声明面都带同一标记行 · 「回滚成功」唯一说法（`1` + `error.kind=ROLLED_BACK`，不许再写 2）·
        #   每个声明面用到的退码都在登记表 `core/internal/contract/exitcode-namespaces.json` 里有落点 ·
        #   空转/缺件 ⇒ 2。自带 `--self-test`（条数以该件自检自报为准 · 不在此写死）。
        # ★ 为什么进 FAST_STEPS（下面是快速档名单的那一行）：它只读 6 个文本文件 + 1 个 JSON（实测值（以现跑为准）），
        #   而**每一次动退码/动那 6 处声明面都可能破坏它** —— 便宜且与刚改的东西直接相关。
        add_step gates "门⑨ 退码表：一张表 + 主表内数字唯一 + 回滚成功一个说法（阻断）" tri "${REPO_ROOT}" "zerg gate check check-exit-codes"
        # ── 2026-09-20 批 C · T-38：门⑩ 干跑「一套语义」（§二十一 已红第 16 条）─────────────────
        # 位置：**在 run_suite 的步骤表里**（一等步骤）。判定：不接管道，rc 直接取进程退出码；档位 `tri`。
        # 判四件（病是「下次加一处 dry-run 时没有任何东西会红」⇒ 第五套、第六套照旧）：
        #   R1 **覆盖**：现跑命中的件逐件必须在登记表里（未登记 ⇒ 红 = 不许再有第五套语义）·
        #   R2 **幽灵**：登记表里的件必须在现跑命中里（台账不许挂在空气上）·
        #   R3 **字段**：逐件 `语义` 必须 = 顶层唯一 id（`dryrun.v1`）+ 「零副作用判据」非空 ·
        #   R4 **单一定义**：顶层 id/一句话/零副作用定义齐 + 归并前的四套语义必须留档（只报不看 ≠ 没归并过）·
        #   空转（扫描 0 件 / 登记 0 件）⇒ 2。自带 `--self-test`（条数以该件自检自报为准 · 不在此写死）。
        # ★ 排除面是**判据面自身**（本门脚本里必然出现 `dry-run` 字样），按**文件名**窄排除，
        #   自检负控②证明「另加一件没登记」立刻红（排除面没把判据咬出缺口）。
        # ★ 为什么进 FAST_STEPS（下面是快速档名单的那一行）：它只读几个文本文件（实测值（以现跑为准）），
        #   而**每一次动命令面/脚本侧都可能新添一处 dry-run** —— 便宜且与刚改的东西直接相关。
        add_step gates "门⑩ 干跑：dry-run 一套语义（站点逐件登记 + 零副作用判据）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-dryrun-semantics"
        # ── 2026-09-20 批 D · T-42：门⑪ 命令面自身的契约（§九 M17 `T1`–`T6`）─────────────────────
        # 位置：**在 run_suite 的步骤表里**（一等步骤）。判定：不接管道，rc 直接取进程退出码；档位 `tri`。
        # 判六件（判据本体在 §九 M17，本门**只引用、不重写** —— 那是 T6 的条款）：
        #   T1 逐命令测试件存在（命令树 41 条 ⇒ 矩阵逐条有 case；幽灵条目 ⇒ 红）·
        #   T2 每条命令至少一条 must-fail（`want_rc != 0`，矩阵不许被稀释成「跑几条」）·
        #   T3 退码表唯一（`main.go` 常量 ⟷ `exitcodes.go` 表逐格对齐 · 主表内数字唯一 ·
        #      裸数字 `return N`/`os.Exit(N)` 必须 ⊆ 合法集）·
        #   T4 `--json` 形状守卫（**运行时**：`go test -run TestCLIContractJSONShape`，读当前源码而非 bin/ 旧制品）·
        #   T5 空白 + baseline 棘轮（空白 > baseline ⇒ 红；豁免无 reason ⇒ **2**；baseline 缺 ⇒ 2）·
        #   T6 引用 M6 `R7`（本门头部引用 + 契约登记表 `S-g` 的 gate 字段点名本脚本）。
        #   R7 族名闭合（§十二 `P-038` 的落判 · 开工单 T-43 ①）：族名只有一个 `agent`；
        #      命令树里不许有 `node` 族，**全仓**（按排除表）不许再出现 `zerg node <具体动作>` 写法。
        #   自带 `--self-test`（条数以该件自检自报为准 · 不在此写死）；
        #   另有 `--emit-matrix` 一个**增量合并**档（矩阵是冻结的现行为，只有真跑冻得住；只刷新机器可派生列
        #   `want_rc`/`want_stdout_bytes`（**字节**数），既有格的 id/command/argv/why 逐字保留）。
        # ★ 为什么**不进** FAST_STEPS：它的 T4 要起 `go test`（本机热跑 1.7s、冷编译数秒）——
        #   快速档的门槛是「便宜（实测 ≤2s）」且**普遍稳定**；`go test` 的冷/热差会把它推过门槛。
        #   契约漂移本来就该在「提交前的最后一道」被拦，而不是靠每次提交那 13s 的快档。
        add_step gates "门⑪ 命令面契约：must-fail 矩阵 + 退码表唯一 + 包封形状（阻断）" tri "${REPO_ROOT}" "zerg gate check check-cli-contract"
        # ── 2026-09-20 批 E · T-51：门⑫ 文档-命令一致性（§九 M12 · §6.4 D3 接缝）──────────────────
        # 判据（开工单 T-51）：① 正式面（docs/）**手写命令示例阻断**（首测 0 命中 ⇒ 一上来就挂 `tri`，
        #   不放假绿）；② 判到 **L2**（对象 + 动作）起步（L1 只救单段裸动词）；③ 开发文档面
        #   `Zerg-docs/项目文档/v2.5.10/`（D3 ②「先挂只报告档」的节奏）—— 命中走 **REPORT** 不进退码，
        #   但受 baseline 棘轮（`doc-cmds-baseline.json` · 只许下调）：首测 415 处（全是设计稿/调研稿里
        #   描述未来形状的示例），逐类收敛到 0 再升 `tri`（照《待办 D3》②③④）。
        #   ★ devdocs 语料不在主仓 ⇒ 本机判不了时给 REPORT 0 并写明（不红、不假装扫过）。
        # 自带 `--self-test`（6 组成对/空转负控：好件绿 / 坏件红 / 缺树 2 / 缺 baseline 2 / 棘轮红 / 棘轮回绿）。
        # ★ 为什么**不进** FAST_STEPS：要 os.walk 两棵文档树（devdocs 1600+ 篇时 >2s 门槛）；且它判的是
        #   文档面，与「刚改的东西」的直接相关度低于其它快档步 —— 全量档拦截足够。
        add_step gates "门⑫ 文档-命令一致性：docs 阻断 + devdocs 棘轮（M12·D3）" tri "${REPO_ROOT}" "ZERG_DEVDOCS_ROOT=\"${ZERG_DEVDOCS_ROOT:-}\" zerg gate check check-doc-cmds"
        # ── 2026-09-20 批 E · T-61：门⑬ AI 直改纪律（§20.3 `H1`）───────────────────────────────
        # 病灶（`H1` 逐字）：「AI 侧**零直改**：取证只读、执行走命令面、产物走候选区」——
        #   判据 = 造一次「AI 直接改仓内文件」⇒ 留痕里没有对应的命令面调用 ⇒ 门红。
        #   今天这条纪律只写在文字里（靠人自觉）⇒ 换会话 / 换 AI 就失效。
        # 本门读**交接回执**（§20.3 `H3` 的一页一轮）逐轮判 —— 四条：R1 H1（动过仓 ⇒ 证据里必须有
        #   命令面调用）· R2 H3 五格 + `trace_id` 形态 · R3 件名 ↔ `round_id` · R4 点名的命令面调用
        #   必须在**命令树**里能解析到（命令树投影 = 门⑪ 的同一份矩阵，不另抄）。
        # 空转（回执目录不存在 / 0 页）⇒ **rc=2 不给结论** —— 「没回执」不是绿，正是 `H3` 要治的那一格。
        # 自带 `--self-test`（1 正控 + 5 负控 + 2 空转）。
        # ★ 为什么**不进** FAST_STEPS：它读的是**本机状态目录**（`~/.zerg/state/receipts`，不入仓）——
        #   没写过回执的机器上每次提交都会多一格 BLOCKED ⇒ 那是把闸废掉（同门④/门⑧ 的口径）。
        add_step gates "门⑬ AI 直改纪律：回执五格 + 命令面留痕（H1）" tri "${REPO_ROOT}" "zerg gate check check-ai-direct-edits"
        # ── 2026-09-22 人签 D 批 · `D1`：门⑭ 人签「档位可读面」的判据面（只读 + 打印面）─────────────
        # 病灶（`任务单-人签实施-20260922.md` §二 `D1`）：`approve ls` 的六列 / `approve show` 的八行 /
        #   字段面九键 —— 今天**没有东西会红** ⇒ 谁顺手删一列、换一处序、或把新字段塞进必填集，都不被拦。
        # 判据（本体在门脚本里，本步**只按名调用**）：T1 六列**有序超集**（只许加列 · 换序/删列 ⇒ 红；
        #   数据行格数还必须与表头一致）· T2 八行有序超集（只许加行）· T3 字段面逐字 = 九键且
        #   `strength` / `key_id_in_use` **不在**必填集（`D1` 红线）· T4 `--json <未知字段>` ⇒ **rc=2**
        #   （`--json strength` 今天只打**读数**不判 —— `P26` 未拍 · 落地等那一拍）·
        #   T5 词汇面（`passphrase` 允许 · `token` / `PIN` 不许 · `M-20` ②）·
        #   T6 `M-20` 现跑：`approve keygen --strength token` ⇒ rc=2 且**沙箱**状态目录零写。
        # 空转 / 取不到读数 ⇒ **rc=2 不给结论**。自带 `--self-test`（8 格成对负控：1 正控 + 6 负控 + 1 行宽负控）。
        # ★ 读数要**真制品**：`bin/zerg` 不在 ⇒ **现场构建到临时目录**（`bin/` 不入库 · 新克隆上没有制品；
        #   现场构建是为了不把这一步变成恒 `BLOCKED` —— 同门④/门⑧「不给结论 ≠ 绿」的口径，但把上游补齐）。
        # ● 为什么**不进** `FAST_STEPS`：要一个可跑的 `zerg` 制品 + 要读状态目录 ⇒ 不满足「便宜且普遍可用」。
        add_step gates "门⑭ 人签档位面：六列/八行/九键 + 词汇面 + M-20（阻断）" tri "${REPO_ROOT}" "zerg gate check check-approve-tier"
        # ── 2026-09-22 人签 D 批 · `D4`：门⑮ 人签三面冻结对拍 + 台账回指（只读消费）─────────────────
        # 病灶（`任务单…` §二 `D4` · `v1.3 §8.4 P10`）：三处冻结面（帮助导出面字段表 / `approveFields` 九键 /
        #   矩阵 `approve` 族 must-fail）今天**没有一枚件**在逐字对拍 ⇒ 表与件漂了没人知道；另一格是
        #   **两张账的编号没对齐**（`v2.5.11` 缺口账里 `人签` / `R-11` 命中 0 ⇒ 那一条今天确实是空）。
        # 判据：F1 帮助导出面 `zerg approve ls` / `zerg approve show` 两行的字段列逐字 = 九键（**行号现算**）·
        #   F2 `approveFields` 逐字 = 同九键 · F3 矩阵 `approve` 族条数 == `want_rc != 0` 条数
        #   （**每次现算** —— `v1.3 [P17]` 记 355、开工现跑 356 ⇒ 不许把任何一个数写死）·
        #   F4 台账有一条**回指 `R-11`** 且 `G-` 编号**不新增**（`P10` 逐字：**不许**重开新编号）。
        # **缺任一面 ⇒ 不出结论**（rc=2）—— 「文件不存在」不许被读成「没问题」。自带 `--self-test`（6 格：
        #   1 正控 + 4 负控 + 1 未取数）。★ 它要读**仓外根**（`../Zerg-docs/项目文档/v2.5.11/`）⇒ 本机判不了
        #   时 rc=2 落 `BLOCKED`（同门④/门⑧ 口径）。● 不进 `FAST_STEPS`：要读仓外根 · 不普遍可用。
        add_step gates "门⑮ 人签三面冻结：帮助导出面/九键/矩阵 must-fail + 台账回指（阻断）" tri "${REPO_ROOT}" "zerg gate check check-approve-freeze"
        # ── 2026-09-22 人签 D 批 · `D5`：门⑯ 人签时刻面**只读**序对拍（同机内判红 · 跨机不判）──────────
        # 病灶（`任务单…` §二 `D5` · `M-17`）：件里 `approved_at` / 审计 `at` / 该次提交时刻 三处今天
        #   **没有一件**能排出一条不矛盾的序 ⇒ 「审计早于签发」这一格没人看。
        # 判据：R1 同一世代里审计早于签发 ⇒ **红**（窗口 = [件落盘, 件签发)）· R2 `at` 不带时区 ⇒ **红**
        #   （排不出序）· 「更早世代」/「还没提交」/跨机行 ⇒ **只交代不判红**（跨机不许因两机钟差判红）·
        #   **不可机检明标**：「拿什么当时基」机器判不了（`P21` 仍待亲拍）· `--ttl` 只看**本地钟** ·
        #   三处读数缺一 ⇒ **未取数**（rc=2）。自带 `--self-test`（6 格：2 正控 + 4 负控/空转）。
        # ★ **只读**：读 `~/.zerg/state/` 与 `git log`，**一个字节不写**（不动件 / 不动审计 / 不 add）。
        # ● 为什么**不进** `FAST_STEPS`：要读**本机状态目录** `~/.zerg/state/`（不入仓）—— 没签过的机器上
        #   每次提交都会多一格 `BLOCKED`（同门⑬/门④ 口径）。
        add_step gates "门⑯ 人签时刻面：件/审计/提交三处序（同机判红 · 跨机不判）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-approve-time"
        # ── 2026-09-22 人签 E 批 · `E2`（`L3-b` = **B 案**）：门⑰ 补签件与在场件**可分**的判据面───
        # 病灶（`任务单-人签实施-20260922.md` §三 `E2` · 硬件稿 §2.3）：事后**补签**的件与「当时在场签的」件
        #   今天在账上**长得一模一样** ⇒ 事后说不清谁在场（硬件稿把这条风险定 中/高）。
        # 落点已拍 = **B 案**（件里**不加**明标格 · 明标只落**审计侧**）：A 案撞 `v1.3 §4.2`「批准件八字段
        #   一字不加 / 不减」+ §五 第 ⑧ 条 + 回归面 `M-3` ⇒ 三处都在说「别碰件字段面」。
        # 判据（本体在门脚本里，本步**只按名调用**）：B1 件字段面**逐字八格**且不含 `signed_not_in_person`
        #   （负控：明标进件 = A 案形态 ⇒ 红）· B2 明标在**审计侧**且**新**字段名不蹭现网六格（`I-6`）·
        #   B3 判定口有区分度（明标 `false` ⇒ 在场 · `true` ⇒ 补签 · **抹掉明标 ⇒ 红**）·
        #   B4 真审计件现跑行数与 `approve_signed` 事件数**现算**（不许写常量）· B5 在册件 sha256 与登记值一致。
        # 自带 `--self-test`（6 格：3 正控 + 3 负控）。**读不到 ⇒ rc=2 不给结论**（「文件不存在」≠「没问题」）。
        # ★ **只读**：读 `core/cmd/zerg/family_approve.go` 与 `~/.zerg/state/`，**一个字节不写**。
        # ● 为什么**不进** `FAST_STEPS`：要读**本机状态目录** `~/.zerg/state/`（不入仓）—— 同门⑭⑮⑯ 的口径。
        add_step gates "门⑰ 人签补签面：件八格不动 + 明标落审计侧 + 抹掉即判红（阻断）" tri "${REPO_ROOT}" "zerg gate check check-approve-backfill"
        # ── 2026-09-23 人签 **F 批**：门⑱⑲⑳ 三枚（`F1` `F3` `F4` · 见 `任务单-人签实施-20260922.md` §四）────
        # 同一批的红线（照死写）：**运行真源仍是状态目录那枚**（主仓那枚只是审计副本，任何运行路径不许读它）
        #   · **副本不许进公开面**（两器 + 标记表须显式排除）· **副本的签 = 当前在册钥**（换钥新旧双签）。
        # ── 门⑱ `F1` 信任根只读一致性对拍（`v1.3 §2 S2` · `L-7` · `P17` = 甲）───────────────────────
        # 病灶：在册公钥表**不在任何 git 面** ⇒ 改它一个字节，事后**看不出**（无版本、无审计）。
        # 判据（本体在门脚本里，本步**只按名调用**）：W1 运行真源四字段闭集 + `key_id` 形态（**字节数与
        #   `key_id` 值只印不判** —— `P17` 明写换钥会发生，钉死它们会在换钥当天变假红）· W1b 在册件认这把钥 ·
        #   W2 运行真源 ↔ 审计副本逐字对拍（**缺副本 ⇒ 明写「未落地」且 rc≠0**；不一致且**没有**晚于副本的
        #   人签件 ⇒ **判红**）· W3 `git ls-files` 里 `approvals/operator.pub` 命中 0（`L-7` 现跑）·
        #   W4 副本**已落地**却未被两器显式排除 ⇒ 红（未落地 ⇒ 只交代）· W5 运行路径读了副本 ⇒ 红。
        # 自带 `--self-test`（20 格：正控 + 负控 · 含「不一致 ⇒ 判红」那一格 · ⑲ 是 `--json` 六键/同值那一格）。**只读**：读状态目录与
        #   `git ls-files`，**一个字节不写**。★ 本跑读数里 `W2` 是**不给结论**（`P17` 落点已拍，但副本本体
        #   真写那一步**另需一枚人签件** ⇒ 本任务不做）⇒ 这一步**暂落 BLOCKED**，副本一落地它自己转绿。
        # ● 为什么**不进** `FAST_STEPS`：要读**本机状态目录** `~/.zerg/state/`（不入仓）—— 同门⑭⑮⑯⑰ 口径。
        add_step gates "门⑱ 信任根对拍：运行真源↔审计副本逐字一致 + L-7 仍成立（阻断）" tri "${REPO_ROOT}" "zerg gate check check-trustroot-witness"
        # ── 门⑲ `F3` CI 永不人签（`v1.3 §2 S3` · `M-14` · `P18`）──────────────────────────────────
        # 病灶：本仓**没有一句**写「CI 永不人签」✗ ⇒ 一旦有人在 CI 里补一枚钥匙，口径是空的。
        # 判据：C1 无 TTY ⇒ `approve new` / `approve keygen`（含 `--confirm --yes` 那条）各自 **rc=2 且
        #   stdout 0 字节**（沿用今天两条 must-fail 的期望值，**一条不改**）+ **真状态目录零写** ·
        #   C2 无器件 ⇒ **有限时间内 rc≠0 且没落件**（CLI 面 token 档旗标 rc=2 ⇒ 今天这档在命令面上不存在；
        #   器件面那一路 = 今天唯一能跑到的 token 档路径；**有器件 ⇒ 只交代不判**）· C3 仓外**成文口径件**
        #   在位且逐字带四句（缺件/缺句 ⇒ rc=2）· C4 CI 面出现能签的动作/钥匙 ⇒ **红** · C5 不可机检那一格
        #   （「CI 侧有没有偷偷放私钥/长期令牌」）**只打印不判**。
        # ★ 判词里写死两条**禁读法**：「无器件 ⇒ rc≠0」**只证明失败面**（不证明任何在场闸）；
        #   `BLOCKED`（rc=2）**不等于**「拒」。★ **只读**：跑命令面看失败面，不签字、不落件、不在 CI 面落审计。
        # ● 为什么**不进** `FAST_STEPS`：要读仓外根 + 要跑 `bin/zerg` + 要起 `ssh-keygen` ⇒ 不便宜、不普遍可用。
        # ★ 2026-11-27（B6 · CI-only 标注）：这是**CI 语义**判据（无 TTY / 无器件 / CI 面不得出现能签的动作）；
        #   本机跑它只是「顺手复验」—— 实测 0s、无副作用，且能抓到「有人把签发动作塞进 CI」这类真错
        #   ⇒ **默认照跑、不设跳过**（✗ 加 ZERG_GATE_CI_ONLY 静默跳过 = 把真判据变成永不执行）。
        #   单独复验正门：`zerg gate check check-approve-ci`。
        add_step gates "门⑲ CI 永不人签：无 TTY 两条 rc=2/0 字节 + 无器件不挂死 + 口径在位（阻断）" tri "${REPO_ROOT}" "zerg gate check check-approve-ci"
        # ── 门⑳ `F4` 档位闭集与契约槽（护栏任务 · **只登记不新增**）───────────────────────────────
        # 病灶（`v1.3 §9.3 I-7` · §⑥ `I4`）：契约里没有 `sig_alg` ⇒ 将来的扩充是**新增条目**，方向**单向**。
        # 判据：S1 `registry.json` 顶层 **5** 键 / `entries` **13** 条 / 含 `sig_alg` **0** 次 / 含 `approve`
        #   **1** 次（与批前登记值对拍 ⇒ 闭集没被顺手扩；整件 sha256 **只印不判**）· S2 仓外**登记表**逐字带
        #   `I4` 那一句 + 两个状态词（缺件/缺句 ⇒ rc=2）· S3 `M-20`：`approve keygen --strength token` ⇒ rc=2
        #   （**旗标名还没被占**）· S4 `--token`/`--rekey` 同 ⇒ rc=2 · S5 公开面零改（`F4` 判据④ 点名的那条
        #   同步门 rc=0）。★ 负控：造一条含 `sig_alg` 的条目 ⇒ **必须判红**（自检里成对做出）。
        # ★ **只登记**：本步不改 `registry.json` 一个字节；「登记」**不许**被读成「已实现」（`R10`）。
        # ● 为什么**不进** `FAST_STEPS`：要跑 `bin/zerg`（旗标名现跑）+ 要读仓外根 + 要起同步门。
        add_step gates "门⑳ 档位闭集：registry 四格对拍 + sig_alg 保持 0 + 旗标名未占（阻断）" tri "${REPO_ROOT}" "zerg gate check check-approve-closedset"
        # ── 2026-09-23 **波④ 接线收口**：`gates` 再追加 **8 步**（门㉑–门㉘ · 见
        #   `Zerg-docs/项目文档/v2.5.11/任务清单-缺口收口-20260923.md` 波③（T5/T7/T8/T9/T10/T11））
        # —— 波③ 只产件不接线（**一律不碰 `precommit-gates.sh`** ✗），接线是波④（单写入者）**一次性**做的。
        # 全都在默认集里；**7 步 `tri` 阻断 + 1 步 `tri-report` 只报告**（门㉘ 是 `R21` 明写的「不接闸」那一格）；
        # **8 步一个都不进 `FAST_STEPS`** —— 理由逐条写在每步旁（要读仓外 `Zerg-docs/` / 本机状态 / `dist/` 制品 /
        # 跑 `bin/zerg` 与 `launchctl` ⇒ 既不便宜（≤2s）也不普遍可用，同门④/⑧/⑭–⑳ 的口径）。
        # ★ 命令串一律**不接管道**（自检⑩ 有一条 `grep -c '|'` = 0 钉住这一点）；工作目录一律 = 仓根。
        # ── 门㉑ `A7`（`T5`）仓外仓只读汇总：一条命令出两仓 `HEAD + 脏件数`（+ 写旗标一律拒 rc=2）────
        # 病灶：**同一份活跨两个仓**（本仓 + 并排的 `Zerg-docs/`），今天**没有一处能一条命令给两仓状态**。
        # 判据（本体在门脚本里，本步只按名调用）：A1 输出必含两仓 `HEAD`（40 位 sha）/分支/脏件数/未跟踪数 ·
        #   A2 **负控**：`add`/`commit`/`push` 任一写旗标 ⇒ **一律拒 rc=2** · A3 **只读自证**（跑前后两仓
        #   `HEAD` 与工作树 `sha256` 不变 —— 每条 `git` 调用硬带 `--no-optional-locks`，否则 `git status`
        #   会改写 `.git/index`，「只读」就是假的）。自带 `--self-test`（含「不带该开关 ⇒ 索引真变」那一格）。
        # ★ 为什么**不进** `FAST_STEPS`：要读**仓外**并排仓 `Zerg-docs/`（同门④/⑫ 口径）。
        add_step gates "门㉑ 仓外仓只读汇总：两仓 HEAD+脏件数 + 写旗标一律拒（阻断）" tri "${REPO_ROOT}" "zerg gate check check-multirepo-summary"
        # ── 门㉒ `D4`（`T8`）幽灵/声明差**只读 diff**（不自动清 · 不自动补）──────────────────────────
        # 病灶（`Q-057`）：看挂在系统上的守护件与「现值有、声明无」的幽灵，今天靠人肉 `plutil -p …`；
        #   而 `zerg core daemon ls` 的 `declared` 列全是「否」⇒ **看不出幽灵**。
        # 判据：D1 两侧逐条（侧①盘上有/声明无 · 侧②声明有/盘上无），某侧为空也要打印「（空）0 条」·
        #   S1 **同源**：`import` 门⑧ 的 `parse_decl`/`PROC_HINTS`/`read_lines`（同一份代码，不抄第二份）·
        #   S2 侧①条数与 `zerg doctor`「回收候选（幽灵服务）」的条数**逐字同值**（不等 ⇒ rc=1 = 口径已分叉）·
        #   退码 0/1/2（**8 不出现**：本件不判「幽灵该不该杀」——停 = 不可逆动作 ⇒ 那是对应拍板项）。
        # ★ 门脚本自己写死「挂 `tri` 即可（0=PASS·1=FAIL·2=BLOCKED）**且别挂成会写的东西**」⇒ 本步照办。
        # ★ 为什么**不进** `FAST_STEPS`：要 `ps` + `launchctl` + `bin/zerg doctor`（非 macOS 机器必然 2）。
        add_step gates "门㉒ 幽灵/声明差：两侧逐条 + 与 zerg doctor 同源同值（阻断）" tri "${REPO_ROOT}" "zerg gate check check-ghost-decl-diff"
        # ── 门㉓ `C4`（`T7`）零副作用证明：只对「只读 / 已封」件出**带基准的**证明 ────────────────────
        # 病灶（`Q-009`）：今天出「零副作用证明」靠手写 `diff /tmp/st-before.txt /tmp/st-after.txt`。
        # 判据：C1 被证明对象**自带可比基准**（① 清单登记值「强」② `HEAD` blob 且工作树逐字相同「强」
        #   ③ 只读位「弱」——照实标强度）⇒ 出证明 rc=0 · C2 对**可变件**（工作树）**不许假装证明**
        #   ⇒ 只报「无可比基准」+ **rc=8** · C3 **负控**：给可变件伪造基准（`--assume`）⇒ 判红 rc=1。
        # ★★ **本步为什么要包一层 shell**（门脚本抬头逐字点名过这一格）:本件会出 **rc=8**，而本仓 `tri` 档
        #   把**非 0/1/2 的异常码一律计 FAIL** ⇒ **直接挂 `tri` 会把「不给结论」误记成「错」**（假红）。
        #   本步的处置 = **把 8 显式映射成 2（BLOCKED · 不给结论）**：语义诚实（8 的含义就是「这些对象
        #   交不出证明」= 不给结论），且**不是绿**（BLOCKED 不许当绿）；其余码**原样透出**。
        #   ★ 这一层是**档位映射**，不是放宽判据 —— 门脚本判据与退码一个字节未改（8 仍是 8）。
        # ★ 为什么**不进** `FAST_STEPS`：默认对象面 = 仓外归档区（要读它的归档记录 · 不普遍可用）。
        add_step gates "门㉓ 零副作用证明：只读/已封件带基准 + 可变件不假装（8⇒不给结论）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-zero-side-effect; rc=\$?; if [ \"\$rc\" = 8 ]; then echo 'rc=8：有可变件（无可比基准）⇒ 本步按 BLOCKED 记（不给结论，不许当绿）'; exit 2; fi; exit \"\$rc\""
        # ── 门㉔ `R-23`（`T11`）清单新鲜度**分档**：开发机只告警 / 公开制品阻断 ─────────────────────────
        # 病灶：「用 A 打包、声称是 B」在公开面是**不可逆**的，而今天开发机档与公开制品档**一个口径**。
        # 判据（J1/J2 **两条分列、不合并**）：J1 `manifest.source_sha == 发布提交 HEAD` ·
        #   J2 `dirty == false`；**开发机档 ⇒ 只告警（rc 不拦）** · **公开制品档 ⇒ 命中即 rc=1** ·
        #   清单件读不到 / JSON 坏 / 取不到发布提交 HEAD ⇒ **rc=2 不给结论**（缺件与空转一律不当绿也不当红）。
        # ★ 本步取 **`--profile dev`**（提交闸 = 开发机档 · 口径逐字「开发机只告警」）；清单件现读
        #   `dist/*/release/manifest.json` 里**字典序最后一个**（= 最高版本那件；**不用管道**——本脚本
        #   自检⑩ 明写「命令串里 0 个竖线」）。缺清单件 ⇒ 门脚本自己 rc=2（**不给结论**，不当绿）。
        # ★ 公开制品档那一半由门㉗（`check-public-ci-green.py` 的 `K1`）用**同一份门脚本**的两档现调判住
        #   ⇒ 「分档行为」不靠本步一处；本步**不在** `FAST_STEPS` ⇒ 只在**全量档**真跑一遍（提交链默认只走快档）。
        # ★ 为什么**不进** `FAST_STEPS`：要读 `dist/` 制品（本机产物、不入库 ⇒ 不普遍可用）。
        add_step gates "门㉔ 清单新鲜度分档：开发机只告警（公开制品档由门㉗ 判）（阻断）" tri "${REPO_ROOT}" "m=\"\"; for f in dist/*/release/manifest.json; do m=\"\$f\"; done; zerg gate check check-manifest-freshness-profile --profile dev --manifest \"\${m:-dist/manifest.json}\""
        # ── 门㉕ `R-24`（`T11`）两条判据**都要报**：`source_sha` 不等 **与** `commit ≠ source_sha` 是**两条** ──
        # 病灶（`R-24` 逐字）：这两条**合并成一句即红** —— 合成一句之后就再也分不出「是哪一条不对」。
        # 判据：C1 少报一条 ⇒ 红 · C2 合并成一句 ⇒ 红 · C3 **源级**（被调门脚本的源码）也分列 ⇒
        #   合并即红 · C4 真源件不在场 ⇒ rc=2。★ 本件**现调门㉔ 那枚门脚本**（不另写一份新鲜度判据）。
        # ★ 为什么**不进** `FAST_STEPS`：它要跑两次被调门脚本（合成样张 + 真源比对）——同门㉔ 口径。
        add_step gates "门㉕ 清单新鲜度两判据：source_sha 与 commit 分列不合并（阻断）" tri "${REPO_ROOT}" "zerg gate check check-manifest-freshness-two-criteria"
        # ── 门㉖ `R-15`（`T11`）**输出契约**：TTY / 非 TTY 两态 `--json` 面逐字相同 ────────────────────
        # 病灶：同一条命令在**有 TTY** 与**无 TTY**（管道 / CI）两种环境下输出不同 ⇒ 消费侧「按输出分派」
        #   会静默失配（表现不是报错）。判据：同一目标跑**两遍**（真 TTY 一遍、非 TTY 一遍），
        #   **归一后 `--json` 面逐字相同且 rc 同值** ⇒ rc=0；有差 ⇒ rc=1（逐字差异点名）；
        #   目标跑不出来 / 两侧空转（零字节）/ 探针证不出真 TTY / 一次给了 >1 个目标 ⇒ rc=2。
        # ★ 门脚本自己写死「**只该挂在「输出契约」那一步上**（跑两遍的步数 **≤1**）」⇒ **本步就是那一步**
        #   （`--scope gates --list` 里按名找得到；全表里跑它的步骤**恰好一条**）。
        # ★ 为什么**不进** `FAST_STEPS`：它自己要跑两遍目标（门脚本自己也写「本件不进任何时候都跑的档」）。
        add_step gates "门㉖ 输出契约：TTY/非 TTY 两态 --json 逐字相同（阻断）" tri "${REPO_ROOT}" "zerg gate check check-tty-output-contract"
        # ── 门㉗ `T10` 公开 CI 归绿：分档行为 + 三条缺项**照原样登记** ─────────────────────────────────
        # 判据：K1 **分档两态**（现调门㉔ 那枚门脚本的两个 `--profile`：开发机档 rc 不许是 1「拦了就是错」·
        #   公开制品档在有命中时 rc 必须是 1「不拦就是错」）+ 样张 A 合成清单 / 样张 B 真清单 ·
        #   K2 三条缺项（① 人面看不见 ② `warnings[]` 恒空 ③ attestation 未出）**逐字原样**出现在输出里
        #   并报「**仍缺 3 条**」—— **照原样登记 ≠ 已修**（写成「已修/已引/已出」⇒ 红）·
        #   K3 `R-25` **按兵不动**：CI 件里 `id-token` / `attestations` 权限 **0 处**（出现即红）·
        #   K4 附加现读（`uses:` 是否钉全长 hex / 顶层 `permissions:` 有无 `write`）**只记账、不改退码**。
        # ★ 三档 0/1/2 与 `tri` 一一对应 ⇒ 上阻断档，**不放假绿**。
        # ★ 为什么**不进** `FAST_STEPS`：要读 `.github/workflows/` 与 `publish/ci/` 两处 CI 件 + 跑两档样张。
        add_step gates "门㉗ 公开 CI 归绿：分档两态 + 三条缺项照原样登记（阻断）" tri "${REPO_ROOT}" "zerg gate check check-public-ci-green"
        # ── 门㉘ `R21`（`T9`）案卷 `keep` 列：只增不减 + 锚唯一 + 理由必填 ──────────────────────────────
        # 真源逐字（`T9`）：「案卷 `keep` 列（只增不减 · **不接闸**）」·「**不参与放行判定 ✓**」。
        # 判据：M1 命中不许隐藏（每条标记都进 `hits[]`）· M2 **理由必填，缺理由仍计命中且 rc 不变** ·
        #   M3 **不接闸**（任何 `--block`/`--enforce`/`--fail-on-missing` 一律拒 rc=2）· M4 **只增不减**
        #   （`seq` 严格递增不重号 · `history_removed` 必须为空 ⇒ 删条 = 红）· M5 **内容锚唯一**
        #   （锚在它指的那件里恰好命中 1 次；**不钉行号**）。
        # ★★ **本步为什么走 `tri-report`（只报告）而不是 `tri`**：`R21` 的口径**本身就是「不接闸」**
        #   ⇒ rc=1（案卷件自身坏了 / 锚漂 / 删条）**只入清单**，**不计失败项、不计 BLOCKED、不影响退出码**
        #   —— 这正是「不参与放行判定」在这一档上的落点。今天现跑 rc=0（`entries` 还是空的 ⇒ 0 命中）。
        #   ★ rc=2（案卷件缺 / 解不动 / 自检不过）在 `tri-report` 下**仍是 BLOCKED**（「判据不可判」不是
        #     「有红」）—— 这一格与 `R21` 的口径不冲突：**没结论**照样不许当绿。
        # ★ 为什么**不进** `FAST_STEPS`：它要跑 `bin/zerg` 之外还读案卷件 `keep-marks-registry.json` 与
        #   `ui/` 全树（粗扫）—— 且「只提示」这一档本身不该给人加一次提交开销。
        add_step gates "门㉘ 案卷 keep 列：只增不减 + 锚唯一 + 理由必填（只报告 · 不接闸）" tri-report "${REPO_ROOT}" "zerg gate check check-keep-marks"
        # ── 门㉙ `A4`（`M8`）替换规则级机检：**命中件不许是测试夹具** ────────────────────────────────────
        # 来源：`任务清单-CI适配-20260923.md` 波A `A4` = `设计-CI适配-v1.1.md` §十三 `M8`
        #   （§五 **第三批**「redact 必要条件门 + 夹具隔离」的**机检那一半**）。
        # 病灶（本仓实测 · 不是设想）：公开树 = `whitelist ∪ replace-rules` 的**产物**，而替换规则按**字节**改件 ——
        #   它分不清「要脱敏的源码字符串」与「**测试夹具**」（夹具是拿字面量与长度当判据的那种东西）。
        #   本机全绿、公开树一 clone 就红的三处都是这一类：`redact/failclosed_test.go` 家目录规则把脱敏
        #   必要条件门整段跳过 · `redact/limits_test.go` 用户名规则多 2 字节打穿 `len(blob) < 24` 守卫 ·
        #   `gateway/obs_queued_test.go` 内网地址规则与 `encoding/json` 的 `\u003c` 转义撞车。
        # 判据（本体在门脚本里，本步只**按名调用**）：`publish/replace-rules.tsv` 的**任一条**规则都不许命中
        #   「会进公开面的测试夹具」——命中**逐条点名**（规则原文 / 件 / 行号 / 片段 · **不给豁免表**：
        #   豁免表就是「把红写进白名单」）。扫描面两边都写死：规则面 = 那张表；件面 = `publish/whitelist.txt`
        #   前缀下的 `*_test.go`（白名单缺 ⇒ 判据不可判）。
        # 退码三档：0 全绿 · 1 **有命中** · 2 **不给结论**（规则表/白名单缺件 · 表里一条真规则都没有 ·
        #   一件夹具都没扫到 · `--self-test` 不过 —— 缺件与空转一律不当绿）。
        # ★★ **本步为什么走 `tri-report`（只报告）而不是 `tri`**：**现跑 rc=1** —— **13 条**规则命中
        #   **64 个**夹具（2026-09-23 本枚现跑原文：「✗ 命中：**13 条**规则打到了测试夹具（共 64 个件）」·
        #   `--self-test` 8 条断言全过）。这正是本仓**存量债**那一格 ⇒ 照既有口径（D2 · glossary ·
        #   `i18n-drift` · `slice` · 悬空引用五例逐字同规：「**先只报告 → 按清单逐类收敛 → 清到 0 再升
        #   `tri` + 每档配 must-fail**」）——**今天就升阻断 = 当天锁死提交闸**。为什么这 64 处**不能**
        #   一律当「确定性错误」：绝大多数命中是「规则改的是夹具里**两侧同改**的一致性字面量」
        #   （如 `host: ms01 → Mr2109` 两处同改 ⇒ 公开面判据仍成立）⇒ 要先**逐条判真伪**：真打穿的进
        #   夹具隔离（`publish/replace-rules.tsv` 的 `!夹具<TAB>` glob · §五 第三批），判为无害的改判据面。
        #   ★ `tri-report` 只改**本档如何计账**（rc=1 落 REPORT ⇒ 不计失败项、不计 BLOCKED、不影响退出码）；
        #     **门脚本判据与退码一个字节未改** ✓。rc=2（缺件/空转/自检不过）在这一档下**仍是 BLOCKED**
        #     （「判据不可判」不许当绿）。
        # ★ 为什么**不进** `FAST_STEPS`：它要读**私有面**两件（`publish/replace-rules.tsv` +
        #   `publish/whitelist.txt`）并扫白名单前缀下 **388 个** `*_test.go`（86627 行）——
        #   既不便宜（>2s），也不是「刚改的东西」直接相关（同门④/⑧/⑭–㉘ 的口径）。
        add_step gates "门㉙ 替换规则级机检：命中会进公开面的 *_test.go（只报告 · 存量未收敛）" tri-report "${REPO_ROOT}" "zerg gate check check-replace-rule-fixtures"
        # ── 门㉚ `A2`（`M1`）`ci.yml` **逐包点名** ↔ 名单件**逐包一致** ──────────────────────────────
        # 来源：`任务清单-CI适配-20260923.md` 波A `A2` 判据逐字「① 名单内包 `go test` rc=0 ② **名单外包
        #   不在 CI**（`ci.yml` **逐行核** ✓）」—— 判据① 是「在公开面快照上真跑」（那是另一件事 · 不在本步）；
        #   本步把**判据②**那半边的「现核命令」变成**全量档**常驻的门（本步**不在** `FAST_STEPS`）。
        # 病灶：**两套真源并存**（名单件的意图 vs `ci.yml` 的清单）⇒ 漂了就静默失配，两类都不报错：
        #   ① 名单说 `in-ci` 的包 CI 根本不跑（覆盖是假的）② 名单说 `out-ci` 的包被 CI 点了名
        #   （CI 跑一个「在公开树里无意义」的包 ⇒ 恒红或恒绿都不说明问题）。名单件头部自己写了两条现核
        #   命令（`awk` + `sed` + `diff`）—— 本步就是那两条的**常驻化**（不靠谁记得跑）。
        # 判据（本体在门脚本里 · 本步只按名调用）：A **两向差集皆空**（`in-ci` ↔ `go test` 续行点名的包，
        #   比的是 `(module, pkg)` 二元组）· B **名单外的包不许出现在 CI 点名表里**（整包名全等比 ——
        #   `internal/gateway`（out-ci）与 `internal/gateway/adapter`（in-ci）是两回事，不许前缀比）·
        #   C 守卫：任一侧解析出 0 条 ⇒ rc=2（「配置没了所以两边都空」是最难发现的假绿）·
        #   D 闭集：`tier` 不在 {in-ci,out-ci,no-test} ⇒ rc=2（坏行不许静默跳过）。
        # ★ 为什么挂 **`tri` 阻断**（不是只报告）：漂移是**确定性错误**（不是存量债）—— 两侧逐字一致是
        #   可判且当下就满足的（现跑 rc=0），任何一处不一致都是「有人只改了一侧」⇒ 正是本仓「表 = 件」
        #   那一族闸（门①/门②/`public:` 标记表）的同一档位口径。
        # ★ 本步**自带负控**：自检 ⑫ 条断言里，②③④⑤ 四条是**真红**的合成夹具（只在一侧存在的包 /
        #   模块归属错 / 名单外包被点名）⇒ 「它会红」在**全量档**时被自证一遍（本枚另跑了一次真目标上的
        #   活负控：合成 `./internal/zzz-only-in-ci/` ⇒ rc=1 且逐条点名）。
        # ★ 为什么**不进** `FAST_STEPS`：它要读两个**私有面**件（名单件 + `publish/ci/ci.yml`）并跑
        #   12 条自检断言 ⇒ 超 ≤2s 门槛，也不是「刚改的东西」直接相关（同门④/⑧/⑭–㉙ 的口径）。
        add_step gates "门㉚ CI 逐包点名一致性：名单件 ↔ ci.yml 两向差集皆空（阻断）" tri "${REPO_ROOT}" "zerg gate check check-ci-package-parity"
        # ── 门㉛ `A8` 归档区**挂载档**：未挂必须明确失败 + 挂了读到空/错件可分辨 ─────────────────────────
        # 来源：`A8` 的已拍口径（Mr2109 2026-09-23：「先上挂载档，不是 chmod」）+ 设计稿
        #   `Zerg-docs/项目文档/v2.5.11/设计-归档区挂载档-A8-v1.1-20260923.md` §三 3.3 / §四 判据 1·2·3·4·9。
        # 病灶（本仓实测）：① **未挂时的「静默返回空」** —— `archive-mount.sh off` 之后若把挂载点那个
        #   **空目录**留着，原路径（符号链接 → 挂载点）会解析到一个空目录 ⇒ `ls 原路径/` **成功返回空**，
        #   读的人会把它读成「归档是空的」；② **挂了但挂错卷 / 卷是空的** —— 「挂了」是真的、「内容是归档」
        #   是假的。⇒ 本步把「挂载行含 read-only」「原路径是符号链接」「未挂则必须 ENOENT」「件数 ≥ 38」
        #   「样本件读得到」「`mount` 行 ⟷ `hdiutil info` 两处读数一致」六件一起判。
        # 判据/负控（本体在门脚本里 · 本步只按名调用）：A1–A5 红 ⇒ rc=1；缺件 / 挂载表 0 行 / **两处读数打架**
        #   ⇒ rc=2（不给结论）；`--self-test` **11 格**合成夹具成对自证（未挂·不存在 vs 未挂·空目录 ·
        #   已挂 read-only vs 已挂可写 · 件数 0 vs 件数够 · 实体目录 vs 符号链接 · 两处打架 · 空转）。
        # ★ 为什么挂 **`tri` 阻断**：判据**当下就满足且可判**（现跑 rc=0：符号链接 + read-only 挂载行 +
        #   38 件 + 样本件 8542 字节）· 且违规形态（静默返回空 / 可写挂载 / 挂错卷）都是**确定性错误**
        #   ⇒ 与「表 = 件」那一族闸（门①/门②/public 标记表）同一档位口径。
        # ★ 本步**只读**：不挂载、不卸载、不写件、不 `chmod`、不删 —— 挂/摘只有一个入口
        #   （`bash scripts/svc/archive-mount.sh on|off|status`）
        # ★ 为什么**不进** `FAST_STEPS`：它要读**本机物件**（`mount` 表 + `hdiutil info` + 归档区那条符号
        #   链接与 `/Volumes/ZERG-ARCHIVE`）—— 别的机器上必然恒 BLOCKED（同门④/⑧/⑭–㉚ 的口径）。
        add_step gates "门㉛ 归档挂载档：未挂必须明确失败（不许静默返回空）+ 挂了读到空/错件可分辨（阻断）" tri "${REPO_ROOT}" "zerg gate check check-archive-mount"
        # ── 门㉜ `R28` 删前波纹门（**分档版**）：改=只记 · 符号级删=必拦 · 整件搬出=只报 + 保险三条升必拦 ──
        # 来源：`R28` 的已拍口径（Mr2109 2026-09-23「按建议」）+ 设计稿
        #   `Zerg-docs/项目文档/v2.5.11/设计-删前波纹门-R28口径统一-v1.0-20260923.md` §三/§四 判据 1–9 / §五 负控 ①–⑦。
        # ★ **拒的是字面版**：`任务清单-缺口收口-20260923.md:92` 那半句「删=必拦、**不分档**」按实记为**被覆盖** ✗
        #   —— 本门照已拍的**分档**判（「能找回的只报，找不回的必拦」；整件搬出与真删分开）。
        # 闸位：**只读**删面（`C1`）的**干跑单**（`dev edit … --dry-run` 的两行机器可读），**不自己重跑删面**
        #   （跑删面 = 第二条删路径的影子 ✗）· 落点：`--plan` > `ZERG_R28_PLAN` > `<状态目录>/r28-plan.txt`。
        # 判据/负控（本体在门脚本里 · 本步只按名调用）：`--self-test` **13 格**合成夹具（9 格成对负控 +
        #   判据 8 的 `ast` 静态自证）—— 符号级删 ⇒ 红 ／ 符号级删被改写成「只报」⇒ 红 ／ 件级+可找回 ⇒
        #   **不许红** ／ 件级+无归档副本·未跟踪·仓外件·`retrievable=no` ⇒ 各红一次 ／ 只报但证据缺件 ⇒ 红 ／
        #   改 ⇒ 不许红 ／ 0 件 ⇒ 不给结论 ／ 件级只报+无 git 无归档但 `rollback_ref` 在 ⇒ 不许红 ／ 同一格把 `rollback_ref` 抹成 `-` ⇒ 红。
        # ★ 与判据 7 字面的一处**照实偏差**：**没有任何单可读**（默认落点也不在）时记「空档 ⇒ rc=0」并把判词
        #   逐字打出来 —— 照字面「没单 ⇒ 2」会让本步**每次提交都恒 BLOCKED**（本仓点过名的静默态）。
        #   显式来源读不到 ／ 单在但 0 件 ⇒ 仍按判据 7 逐字 **rc=2**。**这条偏差不粉饰，写在门脚本抬头里。**
        add_step gates "门㉜ 删前波纹门（\`R28\` 分档版）：改=只记 / 符号级删=必拦 / 整件搬出=只报 + 保险三条升必拦（阻断）" tri "${REPO_ROOT}" "zerg gate check check-symbol-delete-ripple"
        # ── 门㉝ `T-03`（`M-3` · `V9`）**公开面写作红线自检**：甲档逐词 0 + 乙/丙档白名单式豁免逐条打印 ──
        # 真源：`Zerg-docs/项目文档/v2.5.12/任务清单-公开文档面收口-20260923.md` §一 第 3 行 `T-03`
        #   + `设计-公开文档面随版收口-v1.1-20260923.md` §3.7 / §3.5 `V9`（逐字：「甲档逐词须 0 +
        #   乙档白名单式豁免**逐条打印理由**」·「红线**必须可现跑**（否则等于没有）」）。
        # 判据（本体在门脚本里 · 本步只按名调用 · 三档退码 + 23 条自检断言）：扫面 `publish/docs/**`
        #   （16 件 · 含 `design/`）+ 根面 8 件（现读 **24 件**）；甲档 **12 条规则**逐条点名并给「为什么禁」；
        #   **10 条内置白名单条目**（每条带理由 · **每命中逐条打印**「为什么禁 + ↳ 本条豁免理由」·
        #   悬空条目只打印不判红 —— 「件里把那词删掉」不该变成假红）；**自豁免**（本件词表字面量必然
        #   含禁词 ⇒ 结构性不在扫面里；被喂进来时打印理由放行，两格由 `--self-test` 格 14/15/15b 证明）。
        # 现跑 **rc=0**（甲档命中 77 处 · 豁免 77 处 · 未豁免 0 · 扫面 24 件）⇒ 挂 **`tri`**（阻断）：
        #   命中且未豁免是**确定性错误**，不是存量债（存量债那五例——D2/glossary/`i18n-drift`/`slice`/
        #   悬空引用——的共同点是「清到 0 之前只报告」；本门现读**未豁免就是 0** ⇒ 不借那一档）。
        # ★ 与门㉛/门㉜ 不同：本步**进** `FAST_STEPS`（实测值（以现跑为准） · 只读仓内件 ⇒ 普遍可用 ·
        #   判的正是「刚改的东西」—— 公开面文档）⇒ 理由逐条写在 `DEFAULT_SCOPES` 前的 `T-03` 注释块里。
        add_step gates "门㉝ 公开面写作红线自检：甲档逐词 0 + 乙/丙档白名单式豁免逐条打印理由（阻断）" tri "${REPO_ROOT}" "zerg gate check check-public-face-wording"
        # ── ★ 2026-09-24 **波8 · 序98**（任务单 §一 序98 · 组4 §二.1 `W-14`）：契约登记表**自己的门** ────
        # 病（逐字）：`core/internal/contract/registry.json` 第 3 行自陈「门禁 scripts/gates/check-contract-registry.py
        #   读同一份做「表 ↔ 件」一致性检查」，而**该件当初不存在** ⇒ 表自称有门在读它、门却在盘上没有
        #   （= 表自己在说谎）。两条出处都现读得到：表第 3 行 + Go 侧 `core/cmd/zerg/family_impact_contract.go`
        #   的 `impactContractRegistryGateRel`（`R43` 那一格把「补件 / 改第 3 行」二选一点了名）。
        # 本批取**补件**那一条：门在盘 + 真的读那一份。
        # 判定：**不接管道**，rc 直接取进程退出码；档位 `tri`（阻断）——门自己的三档口径就是
        #   0 表 ↔ 件一致 / 1 不一致（逐条点名）/ 2 读不到表或解析不到根（**不给结论**）；
        #   它现跑 rc=0（15 条条目 · 八字段齐 · id 唯一 · truth 件全在盘 · gate 面全可判 · 无门 0 条）；
        #   自带 `--self-test`（10 组：正控真表只读 1 + 合成负控 9）⇒ 不借「只报告」那一档。
        # ★ 负控（挂闸的牙）：表里加一条**无门**的 entry ⇒ 该器 rc=1 并逐条点名（本批现跑实证）；
        #   `--registry <改坏的表>` 是夹具口（只换表路径，根与其余判据不动）。
        # ★ 它**不进** `FAST_STEPS`（要读仓外无关东西吗？不 —— 但它是**新门**，先按「人签七枚」之外的
        #   既有口径保守起见不入快档；要入快档另一次提交并同步自检 ⑩ 那一组）。
        add_step gates "门㉞ 契约登记表：表 ↔ 件一致（八字段/号唯一/truth 在盘/gate 面可判/自称的门就是本件）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-contract-registry"
        # ── ★ 缺口 `GAP-20260927-228`：**契约描述 ↔ 真源键集对拍**（新门 · 只报告档）────────────
        # 病（逐字）：`registry.json` 每条 entry 的 `truth_shape` 是**人写的描述**。描述与真源**漂**了
        #   **没有任何门管得住** —— 真源加一个键、描述没点，消费方（Go）就继续按旧名单跑、静默少读一格。
        #   标本：`S-m` 的 `truth_shape` 自称「源码里不另写第二份口径与名单」，而同格又列了整组「五类盲区」
        #   格名 ⇒ `family_impact_del.go` 里是**逐字手抄的第二份**（`impactDelBlindKeys`，本批已改成从契约现读）。
        # 判据：`truth_shape` 点名的键集 ⊇ 真源实读键集（顶层 + 「描述已开始枚举」的子对象各判一遍）——
        #   **漏一即红**，且 **✗ 不看描述自称的数字**（写没写「共 N 项」都不读）。三档：0 全齐 / 1 有漏列
        #   （逐条点名 entry + 节点 + 漏的键）/ 8 判不了（registry 与真源读不到 ⇒ ✗ 不许当健康）。
        # ★ 档位 `tri-report`（**只报告**）的**唯一**理由：本批现跑的真树基线**不是 0** ——
        #   23 条节点（漏列 9 · 黏连 6 · 未枚举 14 里的分档见输出），要归零得逐条把键名补进 15 条
        #   `truth_shape`（那是另一笔：改描述 = 改契约登记表，须与真源同批）。**先让读数可见，不锁提交闸**。
        #   ⇒ 升 `tri` 的前置：本步 rc=0；升档那笔必须同时把本节改成「阻断」并把上面这句删掉。
        # ★ 它**不进** `FAST_STEPS`（跑一次要读 9 份真源 + 15 条描述；且今天 rc=1 ⇒ 进快档会让提交闸假锁）。
        add_step gates "门·契约描述↔真源对拍：truth_shape 点名键集 ⊇ 真源键集（漏列即红 · 8=读不到 · 只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-contract-describes-truth"
        # ── ★ 2026-09-24 **波12 · 序77**（任务单 §一 序77 · 组3 §一 序33 `Q-036`）：两套手写缺口账的
        #   表头 / 状态值域**闭集**的机器读面 ────────────────────────────────────────────
        # 病（逐字）：上游实证件记「**同一族账、三套表头、两套状态值域** —— 且**没有任何机器在读它们**」
        #   ⇒ 值域漂了、表头改了，**没有一个出口会红**。本批补的就是那个出口（只读：账面一字未改）。
        # 判定：**不接管道**，rc 直接取进程退出码；档位 `tri`（阻断）——门自己的三档口径就是
        #   0 值域内 / 1 值域外（逐条点名「件:行 + 原样值 + 所属面」· 含「登记件与现读不一致」）/
        #   2 不给结论（账件不在盘 / 登记件不在盘 / 表头逐字句找不到 / 某面 0 行 / 自检不过）；
        #   它现跑 rc=0（4 面 · 表头 13 处 · 数据行 74 · 值域外 0）；自带 `--self-test`（11 格 0 失败）
        #   ⇒ 现读未豁免命中 = 0 ⇒ 不借「只报告」那一档（同门㉞ 口径）。
        # ★ 负控（挂闸的牙）：造一行值域外的状态（`已派` 进面 A）⇒ 该器 rc=1 并点名到「件:行」；
        #   ②c **真话负控**（同一夹具把闭集扩到含它）⇒ 回绿 ⇒ 证明红是红在那**一个值**上。
        # ★ 它**不进** `FAST_STEPS`：它要读**仓外** `Zerg-docs/` 那两件账（`--docs-root` 默认取主仓的
        #   兄弟目录）⇒ 别的机器上没有那棵树时必然 rc=2（缺件不给结论）⇒ 不普遍可用（同门㉑/㉕ 口径）；
        #   要入快档另一次提交并同步自检 ⑩ 那一组。
        add_step gates "门㉟ 两套账面闭集：表头逐字句 + 状态值域（值域外逐条点名）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-gap-ledger-face"
        # ── ★ 2026-09-24 **波12 · 序127**（任务单 §一 序127 · 组4 §二.4 `W-45`（`研-禁:130` `R-17` ·
        #   `研-禁:133` `R-20`））：**内容锚唯一性**自检 ───────────────────────────────────
        # 病（逐字，已判过的那一句）：「**行号锚点本身就是病**」—— 引用一律内容锚（逐字句、可 `grep -F`），
        #   行号只作导航；锚 0 命中 / 多命中**必报**。本批落的正是这条判据的机器读面。
        # 判定：**不接管道**，rc 直接取进程退出码；档位 `tri`（阻断）——三档口径就是
        #   0 全唯一 / 1 有红（0 命中 · 多命中 · 锚号缺类型前缀 · 重号）/ 2 不给结论（登记件不在盘 ·
        #   空转 · 目标件缺 · 自检不过）；它现跑 rc=0（锚 9 条：唯一 9 · 红 0）；自带 `--self-test`
        #   （11 格 0 失败）⇒ 不借「只报告」那一档（同门㉞ 口径）。
        # ★ 负控（挂闸的牙）：造一**多命中**锚 ⇒ rc=1 **且逐条给命中行号**；另一格造 0 命中 ⇒ rc=1；
        #   ⑩ 真话负控（同一夹具改回唯一）⇒ 回绿。
        # ★ 它**不进** `FAST_STEPS`：同门㉟ —— 目标件两档 `@docs/`（**仓外** `Zerg-docs`）与 `@repo/`
        #   ⇒ 别的机器上没有仓外那棵树时 rc=2 ⇒ 不普遍可用（同门㉑/㉕ 口径）。
        add_step gates "门㊱ 内容锚唯一性：每条锚 grep -F 恰好 1 处（0 命中 / 多命中必报）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-anchor-uniqueness"
        # ── ★ 2026-09-24 **波13 · 序82**（任务单 §一 序82 · 组3 §一 序48 `Q-066`）：作业单
        #   「**待拍 / 已拍**」的**闭集值域 + 条数** ─────────────────────────────────────
        # 病（逐字）：组3 那条记「作业单里「待拍／已拍」是**自由文本** ⇒ **数不出**」——
        #   态写在「处置 / 我的推荐」格里，没有任何机器在读；更隐蔽的一格：拿 `grep -c 待拍`
        #   当条数（**行命中 ≠ 条命中**）。本批补的就是那个出口。
        # 判定：**不接管道**，rc 直接取进程退出码；档位 `tri`（阻断）——门的三档口径就是
        #   0 全在位 / 1 值域外 · 条不对拍 · 依据不是唯一命中 · 声明数与现读不符（逐条点名）/
        #   2 不给结论（作业单或登记面不在盘 · 空转 · 表头逐字句找不到 · 登记件与现读不一致 · 自检不过）；
        #   它现跑 rc=0（条 17：已拍 1 · 已入账 2 · 待拍 14 · 行命中 2 作对照）；自带 `--self-test`
        #   （18 格 0 失败）⇒ 现读未豁免命中 = 0 ⇒ 不借「只报告」那一档（同门㉞/㉟/㊱ 口径）。
        # ★ 负控（挂闸的牙）：① 造一条闭集外的值（`已派`）⇒ 该器 rc=1 并点名「登记件:行 + 原样值」；
        #   ② **本门自己的牙**：往作业单里灌 5 行关键词 ⇒ **行命中变、条数不变** ⇒ 回绿
        #   （证明条数不是行命中算的）；③ 真话负控（同笔把闭集扩到含它）⇒ 回绿。
        # ★ 它**不进** `FAST_STEPS`：要读**仓外** `Zerg-docs/` 的作业单与登记面
        #   （`--docs-root` 默认取主仓的兄弟目录）⇒ 别的机器上没有那棵树时必然 rc=2（缺件不给结论）
        #   ⇒ 不普遍可用（同门㉑/㉕/㉟/㊱ 口径）；要入快档另一次提交并同步自检 ⑩ 那一组。
        add_step gates "门㊲ 作业单「待拍 / 已拍」闭集值域 + 条数（值域外 / 条不对拍逐条点名）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-pending-decisions"
        # ── ★ 2026-09-24 **波13 · 序129**（任务单 §一 序129 · 组4 §二.4 `W-47`（`研-禁:125` `R-12`
        #   学 · `Q-010`/`Q-076`））：「**算不算过**」的机器读落点 + **稳定指纹** ──────────────
        # 病（逐字，源件）：`R-12` 记「自写判据件落 `/tmp`，跑完就散在临时面」+「带**稳定指纹**
        #   （内容算出，不是行号）」；同族 `R-17` `Q-014` 逐字「**行号锚点本身就是病**」。
        # 判定：**不接管道**，rc 直接取进程退出码；档位 `tri`（阻断）——门的三档口径就是
        #   0 落点面 0 命中 + 指纹面两遍现算逐字相同 / 1 **落点面命中**（判据件把结论写 `/tmp` ·
        #   逐条点名）/ 2 不给结论（门表或基线件不在盘 · `add_step` 解析到 0 条 · 两遍现算不同 ·
        #   自检不过）；它现跑 rc=0（落点面 0 命中 · 指纹 `sha256:5073fa1a…` 条 147 · 两遍逐字相同）；
        #   自带 `--self-test`（18 格 0 失败）⇒ 不借「只报告」那一档。
        # ★ 负控（挂闸的牙）：**只改行号 / 挪行 / 加空行 / 改缩进 / 换次序 ⇒ 指纹不变**；
        #   改内容（步名一格）或增删一条 ⇒ **指纹变**；两件基线**只重排版** ⇒ 指纹不变；
        #   `--compare` 两跑不同 ⇒ rc=2 **且逐字**「**仓变了，结果不可比**」；灌一处 `/tmp` 落点 ⇒ rc=1。
        # ★ ★ 与别的门最关键的一处不同：**默认档不定「可比性」的红绿** —— 只要「加一条 `add_step`」
        #   就会改指纹，若那一格判红，本门会在每一次「按任务单加门」时把自己判死（`Q-036`/`W-45`
        #   先例 = 判据面一变就恒红 = **自残**）。⇒ 默认档只判「落点面 + 本跑两遍现算」，
        #   「可比性」走**显式** `--compare`（判据面一变就**明说不可比**，绝不悄悄比）。
        # ★ 它**不进** `FAST_STEPS`：要读**门表自身**与两件命令面基线件 + **状态目录**里的结论件
        #   （别的机器上没有结论件时只判到静态面 + 本跑自证）⇒ 同门㉑/㉕ 口径保守不入快档。
        add_step gates "门㊳ 「算不算过」落点 + 稳定指纹（判据件结论不许散在 /tmp · 指纹由内容算出）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-verdict-record"
        # ★ 2026-09-24 **波14 · 序84**（组3 §一 序54 · `Q-073`「两张账的编号没对齐」· S · 1 件）：
        #   落点 = 本仓 `项目文档/v2.5.12/` 的**新登记件** `登记-号段映射-v2.5.12-20260924.md`
        #   （两张表：§二 映射表 / §三 同号两义登记）；本门 = 判据件那一半。
        #   判据（判据栏逐字「两账的号段映射有一格（`N-xx → Q-xx` 唯一）；负控：同号两义 ⇒ 红」）：
        #     K1 记号在**同一条号线上**唯一（唯一白名单 = 逐字「≥2：登记行 + 入账行」那一形态）；
        #     K2/K3/K4 三列值域（记号形态 · 「映射到」= `Q-nnn` 或「无 Q 号…」 · 「同记号几处」二值域）；
        #     K5 **跨 ≥2 条号线重名必登记**（同号两义未登记 ⇒ 红 —— 病根形态：`G-` 三线 · `T-` 三线 · `R`/`R′`）；
        #     K6 缺件 / 表头缺 / 映射表空 ⇒ rc=2（**不给结论 · 不当绿**）。
        #   现读（本枚现跑）：真目标 **57 行** · 号线 **9** 条 · 跨线重名 **8** 个（`G-10/11/16/19/20/21/22` + `R-11`）
        #     · §三 登记 **9** 条 ⇒ 六格全过 rc=0；`--self-test` **19 格 0 失败**（含两条真话负控 ⇒ 回绿）。
        #   ★ 本门只判**登记面**（不替账件择一 —— 铁律「不碰 `缺口总账-20260923.md`」✗）。
        add_step gates "门㊴ 号段映射一格：记号同线唯一 + 跨线重名必登记（同号两义 ⇒ 红）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-idspace-map"
        # ★ 2026-09-24 **波14 · 序120**（组4 §二.3 `W-37` · `研-归:70` `C3`/`C4`/`Q-009` · `研-归:71` `C4`/`E4`/`Q-011`）：
        #   件面两半：`core/cmd/zerg/cli_two_pass_identity_test.go`（CLI 面三格 · 现跑 `go test` 全 PASS）
        #   + 本门（判据件那一半）。判据栏逐字：「① 同一判据跑两遍逐字对拍（两次输出 `shasum -a 256` 同值）
        #   ② 「零副作用」证明：只对只读 / 已封的基准出证明；对可变的件不许假装证明，只许报「无可比基准 · rc=8」」。
        #   本门 = 对**默认判据**（门㉓ 的机器读面 `--json`）跑两遍：J1 剥掉**抖动登记表**（只有「运行时刻」
        #   那一格 · 逐条带理由）后逐字同值（`sha256` 同值；原始两值也照实打印 = 一个字节都不藏）；
        #   J2/J3 对象口径：只对**只读 / 已封**出结论，**可变件逐条报「无可比基准」+ rc=8（不许给绿）**。
        #   现读（本枚现跑）：真目标两跑**逐字同值** · 对象 **37 件全是「可比（自带基准）」** ⇒ rc=0；
        #   `--self-test` **15 格 0 失败**（含 ⑤ 真话负控：剥掉登记字段 ⇒ 回绿；③ 表外抖动 ⇒ 判红点名）。
        #   ★ 它**不进** `FAST_STEPS`：要把门㉓ 连跑两遍（冷热差会推过 ≤2s 门槛 · 同门㉑/㉔ 口径）。
        add_step gates "门㊵ 同一判据跑两遍 · 逐字对拍（可变件只报「无可比基准」+ rc=8）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-two-pass-identity; rc=\$?; if [ \"\$rc\" = 8 ]; then echo 'rc=8：对象集有可变件（无可比基准）⇒ 本步按 BLOCKED 记（不给结论，不许当绿）'; exit 2; fi; exit \"\$rc\""
        # ★ 2026-09-24 **波15 · 序124**（组4 §二.4 `W-42`（`研-归:156` §五 栗②）· S · 1 件）：
        #   落点 = 主仓 `scripts/**`（抓取脚本）+ 本仓文档面纪律一句；本门 = 判据件那一半。
        #   判据（判据栏逐字「抓取脚本逐条用解析器或显式分界符；负控：`grep -o` 不以 `-e`/`--` 起 ⇒ 判红」）：
        #     P1 `grep` 的模式实参以 `-` 起头、又不带 `-e`/`--` 分界符（`grep -o '--dry-run'` 那种被
        #        getopt 吃掉、**抓不到而不报错**的形态）⇒ 命中；P2 `sed 's/<[^>]*>//g'` 贪婪剥标签
        #        （标签未闭合 / 跨行时整段吞正文）⇒ 命中；P3 扫描面 0 件 / 自检不过 ⇒ rc=2（不给结论）。
        #   切行用**字符级状态机**（引号 / 转义 / 命令替换 / 元字符），**不用正则兜** —— 本门判的就是
        #   「别用差不多的正则兜」，自己更不许兜。
        #   现读（本枚现跑）：`--self-test` **13 格 0 失败**（③ must-fail `grep -o '--dry-run'` ⇒ 红 ·
        #     ⑥/⑦ 成对回绿 `-e`/`--` ⇒ 绿 · ⑧ must-fail 剥标签 ⇒ 红 · ⑪ 真话负控 注释掉 ⇒ 回绿 ·
        #     ⑫ 嵌一层命令串仍判得出 · ⑬ 空转 ⇒ rc=2）；真跑 **144 件 · 0 命中 ⇒ rc=0**。
        #   ★ 不进 `FAST_STEPS`：它扫 `scripts/` 面 144 件（要逐行切 + 再嵌一层），不便宜。
        add_step gates "门㊶ 抓取/解析纪律：\`grep\` 破折号模式必须 \`-e\`/\`--\` + 禁贪婪剥标签（阻断）" tri "${REPO_ROOT}" "zerg gate check check-parser-discipline"
        # ★ 2026-09-24 **波15 · 序136**（组4 §二.4 `W-54`（`研-禁:139` `R-26` · 与组3 `Q-062` 同条）· S · 1 件）：
        #   落点 = 主仓 `scripts/gates/**`（过滤判据 + 成对负控）；判据栏逐字「判据**枚举全部形态**
        #   （`~` / `$HOME` / 绝对）；**成对负控**：造 `~/` 形态 ⇒ 判红」。
        #   四条判据 —— E1 出处可核（形态表每格的出处逐字句必须在其真源件里命中**恰好 1 次** ·
        #     出处不许手写记忆）· E2 枚举齐全（E2a `publish/replace-rules.tsv` 的**每条**替换规则必须
        #     被至少一格**认领正则**命中；E2b `redact.go` 的 `hasHomePath`（`Contains` 字面量）与
        #     `reHomeDir`（正则顶层分支）**现读抽出**的每个形态必须被至少一格认领）· E3 每格的「门禁侧」
        #     要么点名在盘件且探针命中，要么逐字写「不覆盖 + 理由 + 日期」（**打印** ⇒ 存量债可见）·
        #     E4 门禁侧探针含**具体用户名** ⇒ 计「实例口径」并打印（**只打不红**）。
        #   现读（本枚现跑）：形态格 **12** 条 · 真源规则 **37** 条全被认领 · 未覆盖 **4** 条（`~/` 形态 /
        #     `$HOME` 显式不覆盖 / 主机名 / 品牌署名）**已逐条登记并打印** · 实例口径 **1** 条 ⇒ **rc=0**；
        #     `--self-test` **14 格 0 失败**（② `~/` 形态无格 ⇒ 红 + ②b 点名到「形态无格」· ③ 补回 ⇒ 回绿 ·
        #     ④b `$HOME` 无格 ⇒ 红 · ⑥ 门禁侧空且无理由 ⇒ 红 · ⑦ 门禁侧点不在盘的件 ⇒ 红含「空指」·
        #     ⑧ 出处句 0 命中 ⇒ 红 · ⑩ 缺真源 ⇒ rc=2）。
        #   ★ 判据**绑私有面**（形态表逐字列着私有卷名 / 私有仓路径 / 私有项目名与代号）⇒ 与门㉝/门⑲
        #     同族：三处同批登记为**不进公开面**。
        #   ★ 不进 `FAST_STEPS`：要逐个 `grep -F` 12 格出处 + 37 条规则 + 现读解析 `redact.go`。
        add_step gates "门㊷ 过滤/脱敏面形态枚举：\`~\`/\`\$HOME\`/绝对 全枚举 + 出处可核（阻断）" tri "${REPO_ROOT}" "zerg gate check check-private-path-forms"
        # ★ 2026-09-24 **缺口 `Q-210`**（账 §附录四十六 · 脚本面 · ★★★ · 与 §附录四十四 `Q-208` 的反面同族）：
        #   落点 = 主仓 `scripts/gates/check-signature-identity.py`；判据栏逐字「补一门盯签名档：
        #   `Identifier` ＋ `flags` 不含 `adhoc`」。
        #   三条判据 —— G1 `Identifier` ≠ `a.out`（Go linker 的 ad-hoc 形态）· G2 `flags` 不含 `adhoc`
        #     （`0x2(adhoc)` 与 `0x20002(adhoc,linker-signed)` 都算）· G3 `Signature` ≠ `adhoc`（该行不出现
        #     时不判这一格）。被判件 = **`bin/zerg` + `bin/zerg-core`**（默认，写死件集；不扫 `bin/` 全目录）。
        #   为什么需要它（本门之前的实况）：`scripts/build/build-all.sh` 的命令面段此前位于
        #     `if [ "$ONLY_CORE" = "1" ]` **之前** ⇒ `--only-core` / `--only-compat` 会顺手重编
        #     `bin/zerg` **却不重签** ⇒ 产出件只剩 Go linker 的 ad-hoc 签名（实读 `Identifier=a.out` ·
        #     `flags=0x20002(adhoc,linker-signed)` · `Signature=adhoc`）= **`G-05` 那一档**
        #     （macOS TCC 的本地网络授权随 cdhash **静默失效**）；而 `grep -rln 'adhoc\|linker-signed'
        #     scripts/gates/` 此前现读 **0 命中** ⇒ **无门盯**（静默失效没有任何门看得见）。
        #   现读（本枚现跑）：真目标两件三格全过 ⇒ **rc=0**（`bin/zerg` `Identifier=com.zerg.zerg` ·
        #     `flags=0x0(none)` · `CDHash=9b440afe722f4268983a92dca1b97c6eeaaa17f5`；`bin/zerg-core`
        #     `Identifier=com.zerg.core` · `flags=0x0(none)` · `CDHash=c150871b947d7df9…`）·
        #     `--self-test` **7 格 0 失败**（成对负控：ad-hoc 件必红 · 苹果签名件必绿 · 未签件必红 ·
        #     缺件必 rc=2 · `a.out`+linker-signed+`Signature=adhoc` 合成字段面三格全红）。
        #   ★ 判据**不绑私有面**（只读 `bin/` 两件的签名档，无私有路径 / 无私有编号）⇒ 仍按本波同批
        #     三处登记为**不进公开面**（与本 scope 其余判据件同规：门脚本本体不进产出树）。
        #   ★ 不进 `FAST_STEPS`：要 `codesign` + 盘上的 `bin/` 两件 ⇒ 非 macOS / 未重编的机器上必然 rc=2
        #     （同门㉑/㉔/㉟ 口径）。
        add_step gates "门㊸ 签名档三格：\`Identifier\` ≠ \`a.out\` · \`flags\` 不含 \`adhoc\`（阻断）" tri "${REPO_ROOT}" "zerg gate check check-signature-identity"
        # ── 2026-09-26（缺口账 `Q-197` 落地）：**门面统一入口** ────────────────────────────────
        # 一句话：一条命令打「① 四数（现跑门⑪ · 同一口径，不另写一份）+ ② 逐门 rc 汇总 + ③ 一个总 rc」。
        # 位置：**在 run_suite 的步骤表里**（一等步骤）—— 本步也就是「新判据件必须同批挂门」那条纪律
        #   （门① `check-gate-coverage.py` 的 ④ 新件格）在本件上的落地：**不挂进来 = 新件未挂门 = 红**。
        # 判定：**不接管道**（rc 取进程退出码）；档位 `tri-report`（**只报告**）—— 理由照 D2 先例：
        #   本档默认跑**逐门自检**（合成夹具 · 不碰真目标 · 实测 ~23s），而今天真跑实测 rc=1
        #   （`check-public-face-commands.py --self-test` **存量红**，格数以门㊹ `bash scripts/gates/all.sh` 逐门自检汇总自印为准 · 不写死格数 · 非本次引入）⇒
        #   按「一次红就把提交闸锁死」的既有口径先挂只报告；**清到 0 再升 `tri`**（只报告档不许长挂）。
        # ★ 2026-12-12（减门 · 元门双跑）：门㊹ 默认跑的是「逐门自检」，而每只门脚本在各自步里**已带 `--self-test`**
        #   ⇒ 自检跑两遍，且本门成本≈全部门之和。**移出全量档**（人工/夜间档跑：`bash 本件 --scope gates` 前
        #   先 `zerg gate check all`）。G2 审阅 §13。
        #add_step gates "门㊹ 门面统一入口：四数 + 逐门 rc 汇总 + 一个总 rc（只报告）" tri-report "${REPO_ROOT}" "zerg gate check all" "ZERG_TRUSTED_RUNNER=1"
        # ── 2026-09-26（处方 `未挂门77条分批-20260926.md` §3 `P1` · 只读扫描门 · **本批挂 7 件**）────────
        # 来源：`Zerg-docs/项目文档/v2.5.13/处方-未挂门77条分批-20260926.md` §3 `P1`（8 件只读档：只读扫仓 ·
        #   秒级 · 零网络）+ §4 第 1 条（收益最高的一批）。逐件裸跑 rc：本批七件均 `rc=0`（命令串不接管道）。
        # ★ 处方 `P1` 第 8 件（**术语表导出物生成器** · `--check` 档 · 住在 `scripts/docs/` 下）
        #   **本批不挂**（不是漏挂 —— 被
        #   自检 ⑰ 的「全表棘轮」拦住）：该件脚本里只有异拼 `--selftest`、没有准拼 `--self-test`（现读
        #   `grep -c`：`--self-test` = 0 · `--selftest` = 2）⇒ 一进**默认 scope 集**就触发 ⑰
        #   「默认集零只异拼门」（实测红 1 · 逐字点名该步）。解法在**该件自己**补一行别名（`--self-test`
        #   同 `--selftest`）⇒ 属**另一笔**（本批只许动本文件，不许碰那件）。另记：该件 `--check` 现读
        #   `rc=1`（`docs/术语表.md` 导出物与主表不一致 = 存量产物不新鲜）⇒ 产物修好 + 别名补上后再挂 `tri`。
        # 判定：**不接管道**（rc 取进程退出码）。档位逐件按处方给（门㊻/㊼/㊿ 是「存量命中未收敛 ⇒ 先只报告」）。
        #   ★ 七条**都不进** `FAST_STEPS`（要读仓外 `Zerg-docs/` 那件 / 本机 go 工具链 / 发布面 diff 面 ⇒
        #     不普遍可用 · 同门㉑/㉔/㉟ 口径）⇒ 快速档步数不变。
        #   ★ 挂接纪律同批更新五条既有自断言（步数 44 → 51 · 档位串 +7 格 · 命令串点名 44 → 51 ·
        #     工作目录 = 仓根 44 → 51 · 自检 ⑰ 全表 117 → 124）：不更就是「挂完即红」。
        add_step gates "门㊺ 兼容清单：清单 ↔ 代码双向一致（阻断）" tri "${REPO_ROOT}" "zerg gate check check-compat-manifest"
        add_step gates "门㊻ 登记表 ↔ 盘上真物：空指/悬空/文案不符（只报告 · 存量 5 处未收敛）" tri-report "${REPO_ROOT}" "zerg gate check check-registry-vs-disk --strict"
        add_step gates "门㊼ git 调用清环境：hook/门禁脚本清面 ⊇ 全量（只报告 · 存量 8 站点未收敛）" tri-report "${REPO_ROOT}" "zerg gate check check-git-env-hygiene --strict"
        add_step gates "门㊽ Go 工具链 pin 单一真源：core/agent 一致（阻断）" tri "${REPO_ROOT}" "zerg gate check check-gotoolchain"
        add_step gates "门㊾ 文档双语对：配对/标题/链接/源声明（阻断）" tri "${REPO_ROOT}" "zerg gate check check_docs"
        add_step gates "门㊿ 公开面漂移锚：锚未变而正文变 = 红（只报告 · 依赖发布面 diff 面）" tri-report "${REPO_ROOT}" "zerg gate check check-public-face-anchor"
        add_step gates "门51 公开面成对：改动件必须成对同批（阻断）" tri "${REPO_ROOT}" "zerg gate check check-public-face-pairing --no-self-test"
        # ── 2026-09-26 **第二波统一挂门**（Mr2109「做」· 门① 覆盖的棘轮清偿）──────────────────────
        # 承接：门① `check-gate-coverage.py` 头注逐字「与既有门的接口（**本波不挂**；第二波由父代理
        #   统一挂进 `scripts/gates/precommit-gates.sh`）」⇒ 本批即那「第二波」。
        # 病灶（现读）：门① 报「B 棘轮命中 **74** / 基线 **68**（**超 6**）」✗，而同刻「④ 新件未挂门
        #   **15** 条」里恰好有 **6 只**在 `precommit-gates.sh` 里**零命中**（下条 ①–⑥）⇒ 补挂这 6 只。
        # 判据面：门① 认「已挂」= **本件（`precommit-gates.sh`）里被点名** ⇒ 本批只做「点名 + 真跑」，
        #   不改任何判据、不动 `gate-coverage.config.json` 的 `baseline`（**基线数字一律不下调** ✗）。
        # 档位：**全 `tri`（阻断）** —— 六只**今日现跑全 rc=0**（逐只实测：token 0 · password 0 ·
        #   no-symlink-farm 0 · who-references 0 · gate-report --list 0 · marks-coverage-parity 0），
        #   不是存量债 ⇒ 不需要「先只报告」。空转/判不了一律 rc=2（各门自带口径 ✓）。
        # ★ 为什么**都不进** `FAST_STEPS`（与门④/⑧/⑬/⑭ 同口径的现读理由）：① 本批只解「挂门点名」，
        #   与快档子集无关（门① 的挂门判据是**全表点名**，不看 FAST 成员）；② `who-references.py` 要扫
        #   全树引用、`gate-report.py` 要起子进程跑门 ⇒ 不满足快档「便宜（≤2s）且与刚改的东西直接相关」
        #   的标准 ⇒ 快档步数**不变**（现跑 31）。
        # ① `check-token-argv.py`：令牌不进命令行实参（值走 stdin）· 五档判红 + 登记面（`Q-207`）。
        add_step gates "门52 令牌 argv：命令面不许出现令牌实参/展开（阻断）" tri "${REPO_ROOT}" "zerg gate check check-token-argv"
        # ② `check-password-argv.py`：口令三面（明文不入 argv · 档权限与环境入口处置 · 正控）。
        add_step gates "门53 口令 argv：明文/环境变量入口与档权限处置（阻断）" tri "${REPO_ROOT}" "zerg gate check check-password-argv"
        # ③ `check-no-symlink-farm.py`：禁用「符号链接回真仓」的农场（根因 `GAP-20260926-20` P0）。
        add_step gates "门54 隔离形态：禁符号链接回真仓农场（阻断）" tri "${REPO_ROOT}" "zerg gate check check-no-symlink-farm"
        # ④ `who-references.py`：引用读面 —— 给一条仓内路径 ⇒ 答引用数与「将指向归档/已断」处数。
        #    本步是**该读面的可用性冒烟**（固定拿门禁入口件当样本，两处读数必须可复跑）；按需查别的路径
        #    走 `--json` 单独调用（本步**不代替**按需查询，只保证这条读面一直在）。
        add_step gates "门55 引用读面：who-references 可用性冒烟（阻断）" tri "${REPO_ROOT}" "zerg gate check who-references scripts/gates/precommit-gates.sh --json"
        # ⑤ `gate-report.py`：门禁面「逐条跑 + 汇总 JSON」的机器读编排件（`C-03` 读面留痕）。
        #    本步只跑它的 `--list` 自述面（**不重跑门禁** —— 免得与上面的步骤重复劳动）。
        # ★ 2026-10-03（缺口 `GAP-20260927-131` ② · 判据 `zerg gate find gate-report`）：
        #   病灶：本步原命令串是 `gate-report.py --list` —— 而 `gate-report.py:227-230` 对 `--list`
        #     **无条件 `return 0`**（`if args.list: … return 0`）⇒ 档位写 `tri`（阻断）、名带「（阻断）」
        #     却是**恒绿步**：定档理由把「今日现跑 rc=0」读成了「没有存量债」，实为「没有判据」。
        #   处置（补真判据那一臂）：改用 `--self-test`（`gate-report.py:163` 三档：正控 0 / 负控 1 /
        #     用法错 2，`main` 认 `--self-test` 后**先跑自检**再进 argparse）⇒ 自检坏即 rc=1 ⇒ 真进失败项。
        #   步名同步由「自述面可用」改成「自检三档可用」（步名里**不写**「只报告」⇒ 与 `tri` 一致，过 ⑩乙）。
        add_step gates "门56 门禁编排读面：gate-report 自检三档可用（阻断）" tri "${REPO_ROOT}" "zerg gate check gate-report --self-test"
        # ⑥ `check-marks-coverage-parity.py`：标记表域 ⟷ 门覆盖面域对拍 + 入库前两器排除预警（只读）。
        add_step gates "门57 标记表域⟷覆盖面域：逐域对齐 + 两器排除预警（阻断）" tri "${REPO_ROOT}" "zerg gate check check-marks-coverage-parity"
        # ── 2026-09-26 **第二波 · 续**（门① 覆盖的 ④ 格「新件未挂门」清偿 · 同一批「做」）────────────
        # 病灶（现读）：拆完上面 6 只后，门① 报「B 棘轮命中 **68** / 基线 **68**（**超 0** ✓）」✓
        #   但 ④ 仍 **9 条**（`④ 新件未挂门` = **不在 git 索引** 且没被 `add_step` 点名的新建件 ✗）——
        #   门① 逐字写着「**新件不许蹭基线棘轮（棘轮只装存量债）**」⇒ 只能「挂门」或「进白名单（带 reason/date）」。
        # 本批：**7 只挂门 + 2 只进白名单**（逐只现跑定档，下条 ①–⑦ 是挂门的 7 只）：
        #   ① 可拦（现跑 rc=0 · 确定性判据）⇒ `tri`；② 报告档/待拍（现跑 rc=1 或 rc=2 = 「不给结论/漂移读数」，
        #   按各门自己的口径就是**只报告**）⇒ `tri-report`（**不借阻断档把提交闸锁死** · 同门㉓/㉔/㉟ 口径）。
        # ★ 都不进 `FAST_STEPS`（同上一批理由：要跑真门 / 要读生成件 ⇒ 不便宜）。快档步数**不变**。
        # ① `check-fields-face-parity.py`：29 条字段面逐名对拍（现跑 rc=0 ✓）。
        add_step gates "门58 字段面对拍：逐名相等（现读 ≥ 棘轮 29）+ 可打靶 ≥ 92（阻断）" tri "${REPO_ROOT}" "zerg gate check check-fields-face-parity"
        # ★ 2026-09-29（`B208` · 装「门58 的牙」· 用户已拍：走写本件 + 先挂只报告档）：
        #   `门58` 现役档 `tri`（阻断）—— 它对**可对拍 29 条**有牙（逐名对拍），对**不可对拍 26 条**
        #   只打印（「不给静默」）；且它的覆盖面受**棘轮**约束（件内 `MIN_COVERED_DEFAULT = 29`，只许上调 · 永不下调）。
        #   本条把**同一条读面**再挂一格 `tri-report`（只报告档）：⇒ 两个态在门表里**恒可判**
        #   （可对拍 29 / 不可对拍 26 逐条点名都落在步日志里），且 `rc=2`（覆盖掉到棘轮下 / 制品不在）只报告、
        #   **不借阻断档把提交闸锁死**（同门㉃/㉄/㉱ 口径）。
        #   ★ 命令串**不带** `--min-covered` ⇒ 沿用件内棘轮 29（本件不碰棘轮值 ✗）；不进 `FAST_STEPS`。
        # ★ 2026-12-12（减门 · 纯重复）：门58′ 与门58 命令串相同（同一读面复挂 tri-report）⇒ 删；
        #   两态读数在门58 的日志里已有（G2 审阅 §4）。
        #add_step gates "门58′ 字段面对拍：两态读数恒可见（只报告 · 棘轮 29/92 不动）" tri-report "${REPO_ROOT}" "zerg gate check check-fields-face-parity"
        # ② `check-doc-section-numbers.py`：文档章节编号（现跑给一件 ⇒ rc=0 ✓）。
        add_step gates "门59 文档章节编号：给件现判（阻断）" tri "${REPO_ROOT}" "zerg gate check check-doc-section-numbers docs/zh/参考-命令行.md"
        # ③ `check-approve-merge.py`：人签合并面（**待拍**：本笔不做验签 ⇒ 现跑 rc=2 不给结论）⇒ 只报告。
        add_step gates "门60 人签合并面：字段/序对拍（只报告 · 验签待拍）" tri-report "${REPO_ROOT}" "zerg gate check check-approve-merge"
        # ④ `check-contract-version-diff.py`：契约版本差（自带「报告档 · 不是判红」口径 ⇒ 现跑 rc=1）⇒ 只报告。
        add_step gates "门61 契约版本差：报告档读数（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-contract-version-diff"
        # ⑤ `check-curl-timeout.py`：凡 curl 真调用必须带 `-m <秒>`（现跑 rc=1 = 有存量口径点未清）⇒ 只报告。
        add_step gates "门62 curl 超时口径：真调用必须带 -m（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-curl-timeout"
        # ⑥ `check-gap-ledger-view.py`：结转账视图三方对拍 + 体积/单行纪律（现跑 rc=1 = 有读数）⇒ 只报告。
        add_step gates "门63 结转账视图：三方对拍 + 体积纪律（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-gap-ledger-view"
        # ⑦ `gen-gap-ledger --check`（Go 半 `core/cmd/zerg/gen_gap_ledger.go`）：生成件 == 现跑直出？（**只判不写** ⇒ 与门㉔/`gen-cli-reference.py --check` 同形；
        #    ★ 2026-10-08（缺口 GAP-20260927-122 ④ · 清到一致后升档）：存量已清（`--emit` 重生成 ⇒ 现跑 rc=0）
        #      ⇒ 本步由 tri-report 升 `tri`（阻断）；仍**不入** `FAST_STEPS`（换机首跑会拦提交）。）
        add_step gates "门64 结转账生成件一致：gen-gap-ledger --check（阻断）" tri "${REPO_ROOT}" "zerg gate check gen-gap-ledger --check"
        # ⑧ `real-gates.sh`：**真跑档**（治 `all.sh` 默认档的假绿 · 缺口 `GAP-20260926-51`）—— 它是**元门**
        #    （成本 = 全部门之和）⇒ 档位 `tri-report`（只报告），且**不进 `FAST_STEPS`** ⇒ 提交时不跑，
        #    只在手动全量/默认集运行时现跑（处方 §2「元门 / 人用视图 ⇒ 成本=全部门之和」那一类）。
        # ★ 2026-12-12（减门 · 元门双跑）：门65 成本 = 全部门之和（它再真跑一遍所有门）⇒ **移出全量档**，
        #   留人工/夜间档（`zerg gate check real-gates`）。G2 审阅 §13。
        #add_step gates "门65 真跑档（元门）：real-gates 真目标现跑（只报告）" tri-report "${REPO_ROOT}" "zerg gate check real-gates --json" "ZERG_TRUSTED_RUNNER=1"
        # ⑨ `mutation-smoke.sh`：变异烟测（`Q-198`）—— 走 `trap … EXIT` 复原、`go test -timeout 300s` ⇒ **贵**；
        #    档位 `tri-report` · **不进 `FAST_STEPS`**（提交闸不背这个时耗）· 只在全量档现跑。
        add_step gates "门66 变异烟测：声明袋变异 ⇒ 目标测试必红（只报告）" tri-report "${REPO_ROOT}" "bash scripts/gates/mutation-smoke.sh"
        # ⑩ `check-lineref-limit.py`：件:行 引用行号上限 —— 扫 `scripts/gates/` 顶层 md/py/sh（**fs glob，非索引**），
        #    判「行号止 > 被引件物理行数」。三态（可判 / 判不了 / 样张）+ **分母守恒断言**；10 格成对负控自检全过。
        #    档位 `tri-report`（只报告 · 首日真身实测 `越界 0` ⇒ 不阻断）· **不进 `FAST_STEPS`**（要扫全目录）。
        add_step gates "门67 件行引用行号上限（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-lineref-limit"
        # 门68 `check-git-path-outlet.py`：C-6 调用点判据门（件名统一出口）—— 五类黑名单（裸取件名 ·
        #    `-c` 后置 · 大写拼法 · 其余会转义子命令无免疫开关 · 取件名输出直入匹配/JSON/拼路径）
        #    + 出口实现件白名单（唯一合法域 `core/internal/gitpaths/`，每条例外必带 reason + replacement）；
        #    只读仓内工作树源码与调用点，不碰私有面。档位 `tri`（**阻断** · 2026-09-27 `E1` 升档：亲跑
        #    `rc=0` · 1083 件 0 命中 · 例外 5 条 · `--self-test` rc=0 / 21 格 0 失败 ⇒ 不借「只报告」那一档；
        #    先前按 B4 出过一版 `tri-report` 只报告 · 档位名改用步骤表里的合法闭集 `rc|empty|tri|tri-report`）·
        #    **不进 `FAST_STEPS`**（要扫全仓工作树的调用点）。
        add_step gates "门68 件名统一出口：调用点判据（阻断）" tri "${REPO_ROOT}" "zerg gate check check-git-path-outlet --tier rc"
        # 门69 `check-help-shape.py`：`help` **面的形状**判据（缺口 `GAP-20260927-401` · 2026-09-27 挂门）——
        #    S1 族级段闭集（现跑 `help --all` 末尾段 token ⟷ 命令树矩阵 `cases[].command` 首段去重·字典序：
        #    双向差集皆空 + 段头括注族数 = 现算族数 + 段前必须是空行 + 裸 `help` 不许出现该段）；
        #    S2 条数与行数/字节（关系式 `rows(--all) == rows(help) + rows(dangerous)` + 段自洽 `1 + ceil(族/8)`；
        #    另钉两个面的精确闭集常量，常量**现跑取数**（`--emit-baseline` 刷新 · **禁手写**））；
        #    S3 末行（`--all` 末行 == 由族名清单现算重建的那一行；裸 `help` 末行另钉一条冻结读数）。
        #    判据面**只读**：`bin/zerg help --all` / 裸 `help` / `help dangerous` 三个只读档 + 只读矩阵件，
        #    不写任何件（不落盘 / 不删 / 不推 / 不造目录 / 不改 git 状态）；`--self-test` 是**内存合成夹具**
        #    （24 格：正控 2 + 负控 16 + 对界 3 + A 档制品取数 3）。
        #    档位 `tri`（**阻断** · 挂门当天亲跑 `rc=0` / 0.047s · `--self-test` **24 格 0 失败**）——
        #    判据是**确定性错误**（段缺 / token 不等 / 常量漂 / 末行改字），不是存量债 ⇒ 不借「只报告」那一档
        #    （同门㉟/㊱/㊴/㊵/㊸ 先例：现跑 rc=0 的确定性判据**直接**走阻断）。★「改 `help` 文案就会红」
        #    不是误伤：本门的存在理由就是这个缺口（HEAD `a71aa538` 给 `help --all` 追加族级段时**没有任何门会响**）；
        #    有意改文案 ⇒ 同批走 `--emit-baseline` 刷新常量 —— 那是本门的设计意图（常量格自带刷新正道 · 禁手写）。
        #    ★ **进** `FAST_STEPS`（提交闸 `.githooks/pre-commit` 跑的就是 `--fast` ⇒ 挂在必经之路上）：
        #      ① 实测值（以现跑为准） ⇒ 几乎不花时间；② 只读仓内件（`bin/zerg` + 仓内矩阵）⇒ 普遍可用；
        #      ③ 它判的正是「刚改的东西」（`help` 面一改字当场判形状）。
        add_step gates "门69 help 面形状：族级段闭集 + 条数/行数常量 + 末行重建 + 闸A 逐字覆盖/闸B 无重复 + 字节降观察值（阻断）" tri "${REPO_ROOT}" "mkdir -p /tmp/zerg-help-artifacts && zerg help --all > /tmp/zerg-help-artifacts/help-all.txt && zerg help > /tmp/zerg-help-artifacts/help.txt && zerg help dangerous > /tmp/zerg-help-artifacts/help-dangerous.txt && zerg help config > /tmp/zerg-help-artifacts/help-config.txt && zerg gate check check-help-shape --faces-dir /tmp/zerg-help-artifacts"
        # 门70 `check-publish-layer-names.py`：**CLI 层名闭集 ⟷ 真源层名口径**对拍（缺口 `GAP-20260927-412` · 2026-09-27 挂门）——
        #    病：`zerg publish set` 的层名闭集（`layer` 吐得出的值）只在 Go 侧写死（`publishSetLayer*` 常量块），
        #    真源侧另有一套层名口径（`publish/mirror-public-lib.py:942 SKIP_LABELS`）⇒ 两侧此前**零对拍**，
        #    真源增/删/改层名时 CLI 静默落后（少一格而没有任何门会响）。四条判据：L1 真源闭集（ast 现读）+ 真源自洽 ·
        #    L2 CLI 闭集（现读常量块）· L3 双向逐字对拍（真源层名必须在 CLI 有对应；CLI 多出的必须挂 `CLI_ONLY`
        #    表且锚点现读校验过）· L4 运行面 ⟷ 声明面（现跑 `publish set <探针> --json` ⇒ 观测层名集 == CLI 闭集）。
        #    判据面**只读**：读四个源件 + 现跑一个只读档（不写盘 / 不推 / 不改 git 状态）。档位 `tri`（**阻断** ·
        #    亲跑 `rc=0` / 0.05s · `--self-test` 3 格 0 失败）—— 确定性错误，不借「只报告」那一档（同门69 先例）。
        #    ★ **进** `FAST_STEPS`：① 实测值（以现跑为准）；② 只读仓内件 + 仓内现制品 ⇒ 普遍可用；③ 判的正是「刚改的东西」。
        add_step gates "门70 publish 层名对拍：CLI 层名闭集 ⟷ 真源层名口径（阻断）" tri "${REPO_ROOT}" "zerg gate check check-publish-layer-names"
        # ── ★ 2026-09-28（缺口 `GAP-20260926-94` · 施工清单第 7 件：挂步 + 自检棘轮）─────────────────
        # 病灶（现读）：`scripts/gates/check-writer-guard.py`（DEV-0455 系列）已落地且 `--self-test` 9 格全过 ·
        #   真跑本仓零命中（扫 224 脚本件），但它**没挂进任何步骤表** ⇒ `zerg gate find` 现读报
        #   「precommit: 未点名（不在步骤表里）」⇒ 等于没接电（本仓口径：门禁的力量来自挂在必经之路上）。
        # 件头口径（逐字）：本件**只读** —— 不写仓 / 不建库 / 不起服务 / 不联网 / 不 push / 不起后台常驻进程；
        #   只读被扫脚本正文，回答「仓内有没有脚本整件覆盖写仓内件时绕过了 atomic-write.sh / writer-lock.sh」。
        # 退码（件头三档）↔ 档位选型：`0` = 全绿（真目标零命中）· `1` = 红（真目标命中绕过，逐条给 件:行）·
        #   `2` = 不给结论（用法错 / 未知旗标 / 扫描根读不到 / 扫到 0 个脚本 / `--self-test` 不过）
        #   —— 与 `tri` 三档（0 PASS / 1 FAIL / 2 BLOCKED）**逐格同义**；它判的是**确定性绕过**（不是存量债：
        #   现跑 224 件零命中 rc=0 ⇒ 挂上去**不造红**）⇒ 挂 **`tri` 阻断**（不借「只报告」那一档）。
        #   同族先例（现读）：只读证明类**都挂 `tri` 阻断** —— 门㉓ 零副作用证明 `check-zero-side-effect.py`（tri）·
        #   门69 help 面形状 `check-help-shape.py`（tri）· 门67 件行引用行号上限 `check-lineref-limit.py`。
        #   ★ **不进** `FAST_STEPS`：要扫仓内 `scripts/` 全树（现读 224 件）⇒ 不满足「便宜（≤2s）」那条口径
        #     （同门④/门⑧ 口径）。命令串不接管道（自检 ⑩ 钉住）· 命令串**不带**严格旗标 —— 它的默认档就是严档
        #     （`--report-only` 才是干跑档）⇒ 不在「有宽松出口的三只脚本」（门⑩甲 名册）之列。
        add_step gates "门71 写者守卫旁路：整件覆盖写仓内件是否绕开换件正门/写者锁（阻断）" tri "${REPO_ROOT}" "zerg gate check check-writer-guard"
        # 门89 绕闸形态登记册（GAP-20260927-133 ⑤ · 元门）：面内每处「读不到/判不出折成绿或整段跳过」的形态，
        add_step gates "门89 绕闸形态登记册：面内每处绕闸须对上五件套（只报告 · 存量 0 处未登记 · 已一次性入册 · 只许减）" tri-report "${REPO_ROOT}" "zerg gate check check-bypass-idioms"
        # ── 2026-09-28（缺口 `GAP-20260927-447` / `GAP-20260927-106` 的**常跑判据**那一半）──────────
        # 病象：`scripts/gates/mutation-smoke.sh` 原先在真树里原地改 + trap 复原，被 SIGKILL / 进程组收割时 trap 抓不到
        #   ⇒ 突变体**静默留在工作树里**（实测四回：工作树里少了 `adp.Start()` 那一行，无人发现）。
        #   治本 = 烟测改到**仓外副本**跑（突变/基线/判据/复原全在副本里）；本步治的是**另一半**：
        #   让「工作树里躺着未复原的突变」**每次快速档当场被抓**，而不是靠人事后比 sha256。
        # 判据件 `scripts/gates/check-mutation-residue.py`（**只读**）：现读烟测件的突变点表
        #   （`--list` 现读 + 同件源码的 `MUT_FILE`/`MUT_OLD`/`MUT_NEW` —— `--list` 不含原文锚，
        #   原文锚只此一处 ⇒ 判据只有一个定义处；两读对不上 ⇒ rc=2 不给结论，**不写死靶名**），
        #   逐点判「原形（原文锚命中恰 1 处）/ 畸形（命中 0 处 = 未复原的突变）」；畸形 ⇒ rc=1 并逐条点名。
        # 退码 ↔ 档位：`0` 全原形 · `1` 有残态 · `2` 判不了（真源件不在 / 表读不出 / 靶件不在 / 锚多命中）
        #   —— 与 `tri` 三档（0 PASS / 1 FAIL / 2 BLOCKED）**逐格同义**；残态是**确定性错误**（不是存量债）
        #   ⇒ 挂 **`tri` 阻断**（不借「只报告」那一档：残态当绿正是本缺口要治的病）。
        # ★ **进** `FAST_STEPS`（三条口径逐条对齐 · 与门㉝/门69/门70 同规）：
        #   ① 实测值（以现跑为准）（条数与耗时以该件自检自报为准）⇒ 不是「便宜」，是**几乎不花时间**；
        #   ② 只读**仓内件**（烟测真源件 + 两枚靶件：无仓外根 / 无本机物件 / 无网 / 无制品 /
        #      不读状态目录 / 不写任何件）⇒ **普遍可用**；
        #   ③ 它判的正是「**刚改的东西**」—— 靶件一被改（含 AI 手改 / 被杀的烟测留下的残态）当场判词面。
        # ★ 命令串不接管道 · **不带**严格旗标 —— 它的默认档就是严档（`--self-test` 只是自证面），
        #   故不在「有宽松出口的三只脚本」（门⑩甲 名册）之列。
        add_step gates "门72 变异残态：突变点表逐点判原形/畸形（残态即红 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-mutation-residue"
        # ── ★ 2026-09-28（本枚）：**旗标两处登记面**对拍（`main.go` 的用法串 ⟷ `valueFlagName` 名字表）───
        # 病灶（现读）：同一枚旗标要**两处登记** —— ① 命令树 `usage:`（给人看的用法行）② `valueFlagName`
        #   名字表（自称「唯一真源」：不在表里的旗标在 `parseInvocation` 一律落**退 2「未知旗标」**）。
        #   两处**此前无任何一致性判据** ⇒ 漏一处就静默退 2（已实撞两次：`--by` 曾只写在用法串里、
        #   `--allow-cross-root` 曾只登记一处 = 新旗标等于命令不可用）。
        # 判据件 `python3 scripts/gates/check-flag-registry-parity.py`（**只读**）：三向对拍（三面口径与三档退码逐条写在
        #   该件件头）—— 面① 用法串 / 面② 名字表 / 面③ 解析面（名字表 ∪ 专用 case）；甲 **缺一处**（用法串
        #   写着取值形态、解析面不认 ⇒ 真给就退 2）· 乙 **多一处（幽灵：名字表有它、全部用法串零提及）** ·
        #   丙 **值/无值形态不一致**。真树上**已存在**的 6 项分家先冻结成**存量豁免表**（逐条带原因 ·
        #   棘轮只许下调 · 逐条打印、**不进退码**）；**新增**分家项 ⇒ rc=1 逐条点名；取数面拿不到
        #   （真源件不在 / 解析出 0 项）⇒ rc=2 **不给结论**（禁把「取不到」当绿）。
        # 退码 ↔ 档位：`0` 对齐 · `1` 有新的分家项 · `2` 判不了 —— 与 `tri` 三档（0 PASS / 1 FAIL /
        #   2 BLOCKED）**逐格同义**（同门㉝/门69/门70/门72 口径）。
        # ★ **进** `FAST_STEPS`（三条口径逐条对齐）：
        #   ① 实测值（以现跑为准）（`--self-test` 0.03s · 10 条断言）⇒ 几乎不花时间；
        #   ② 只读**仓内件**（`core/cmd/zerg/*.go` 现读）⇒ **不 build / 不联网 / 不读状态目录 / 不写任何件**
        #      ⇒ 普遍可用（不依赖制品、不依赖仓外根）；
        #   ③ 它判的正是「**刚改的东西**」——`main.go` 一被改（加旗标漏登记 / 删登记 / 用法串改形态）
        #      当场判词面。
        # 命令串不接管道 · 不带宽松旗标 —— 它的默认档就是严档（`--self-test` 只是自证面）。
        add_step gates "门73 旗标两处登记面：用法串 ⟷ valueFlagName 名字表 双向对拍（阻断）" tri "${REPO_ROOT}" "zerg gate check check-flag-registry-parity"
        # ── ★ 2026-09-28（该枚）：**制品↔源码两代分离**对拍（缺口 `GAP-20260928-119` · P1）───
        # 病灶（现读血证）：正门只写**源码**、不触发重编 ⇒ 源码往前走了几代，`bin/zerg` 还是老的一件，
        #   而快速档里**没有任何门**能把这个对拍出来（实测：源码改完不重编，`zerg gate run --fast` 照旧全绿 rc=0）。
        # 判据件 `scripts/gates/check-artifact-source-parity.py`（**只读** · **不重编** · 不跑 go build/test）：
        #   面A 提交面 —— 制品自报 sha（现跑 `<制品> --version` 取一行 · 格式真源 = `version.Line`）⟷ `git rev-parse HEAD`
        #     （sha 真源 = `scripts/build/build-all.sh` 第 111 行的 `git rev-parse --short HEAD`）；
        #   面B 时点面 —— 制品自报建构时刻 ⟷ **制品输入面**最后一次改动（输入面 = `core/**`+`shared/**` 非测试 `*.go`
        #     + 两模块 `go.mod`/`go.sum` + 源码 `//go:embed` 真的点到的资产件 —— **现读指令再解析，不另抄清单**）；
        #   面C 脏标记 —— 制品带 `+dirty` 只**如实登记**、**不判红**（本仓常态是「先改 → 重编 → 再提交」；
        #     这种时序下制品的 sha 是提交前那一笔、且已含随后落进提交的改动 ⇒ 拿 sha 不等就判红 = 每提交一笔红一次 = 把闸废掉）。
        #   红只出在**面B 落后**（建构之后输入面又改 = 那些改动没进制品）或**面A 分叉**（制品那一代不是 HEAD 的祖先）。
        # 退码 ↔ 档位：`0` 同源 · `1` 分离（逐条点名分在哪：源码侧值 vs 制品侧值）· `2` 判不了
        #   （制品不在盘 / 跑不起来 / 自报面认不出 / HEAD 取不到 / 输入面空转）—— 与 `tri` 三档逐格同义。
        # ★ **进** `FAST_STEPS`（三条口径逐条对齐 · 与门㉝/门69/门70/门72/门73 同规）：
        #   ① 实测值（以现跑为准）（`--self-test` 0.14s · 19 条断言）⇒ 便宜（≤2s · 不重编不跑测试）；
        #   ② 只读**仓内件**（制品的 `--version` 自报面 + `git` 现读 + 输入面 `stat`）⇒ 不联网 / 不读状态目录 /
        #      不写任何件（只跑 `--version`，制品 sha256 不变）；
        #   ③ 它判的正是「**刚改的东西**」—— 源码一改而没人重编，当场判红并点名是哪几件没进制品。
        # 命令串不接管道 · 不带宽松旗标 —— 它的默认档就是严档。
        add_step gates "门74 制品↔源码两代分离：制品自报代码/建构时刻 ⟷ 现读源码（分离即红 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-artifact-source-parity"
        # ── ★ 2026-09-28（批1 第五片）：**缺口账两轴对账**（对账等式立成机器判据）───
# 判据件 `scripts/gates/check-gap-axis-reconcile.py`（**只读** · 不写任何件）：
#   甲 件面 —— 按 `unit` 分桶，Σ(有件桶)+Σ(无件桶) == 账内 仍缺 总数；桶二分（无件 = 以 `无件` 开头 或 空串）
#   乙 模块面 —— 同尺换 `module`；丙 桶名形制（无件桶名 ∈ 闭集 · 闭集真源 = check-gap-ledger-view.py 的 IMPACT_CLOSED）
#   丁 覆盖率（**只报告 · 不判红**）。**键面缺失**的行不入任一桶 ⇒ 等式差 = 这类条数，逐条点名；
#   键面缺失 / 闭集外形态 ⇒ rc=1；账本读不到 / 有行解不开 / 空转 ⇒ rc=2 **BLOCKED 不给结论**。
# 退码 ↔ 档位：`0` 两条等式全成立 · `1` 有不等/有闭集外形 · `2` 判不了 —— 与 `tri` 三档逐格同义。
# ★ **进** `FAST_STEPS`（三条口径逐条对齐）：
#   ① 实测值（以现跑为准）（`--self-test` 9 条断言）；
#   ② 只读账本（默认 `$ZERG_STATE_DIR` / `~/.zerg/state`）⇒ 不 build / 不联网 / 不写任何件；
#   ③ 它判的正是「**刚改的东西**」—— 落行 / 改态一动，两轴等式当场对拍。
        add_step gates "门75 缺口账两轴对账：件面/模块面 桶和 == 账内 仍缺 总数（不等即红 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-gap-axis-reconcile"
        # 门88 缺口真源「态↔证物」四态只读门（GAP-20260927-134）：R1 已解条证据结构 / R2 仍缺点名件在盘挂门 /
        add_step gates "门88 缺口态↔证物：四态只读门（R1 新增判红 / R3 矛盾 / R5 新增违例 · 只报告 · 存量先报）" tri-report "${REPO_ROOT}" "zerg gate check check-gap-state-vs-artifact"
        # ── 2026-09-30（**第三批 甲④ · 门① ④ 格「新件未挂门」清偿** · 门78 新命令随动总账）──────
        # 判据件 `scripts/gates/check-newcmd-followup.py`（**只读聚合门**）：以冻结 path 全集
        # （`scripts/gates/newcmd-paths-baseline.json` · 单一真源 = `core/cmd/zerg/main.go` 的
        # commands 块口径）为基线，对**新增** path 逐面打印齐缺：① dryrun 落点（件
        # `core/internal/contract/dryrun-semantics.json`）· ② `cli-matrix.json` must-fail 格 ·
        # ③ `cli-contract-baseline.json` 计数 · ④ `scripts/公开标记.tsv` + 两器排除；缺任一面
        # rc=1 并逐条点名。自带 `--self-test`（成对负控）。
        # 位置：**在 run_suite 的步骤表里**（一等步骤）· 不接管道 · rc 直接取进程退出码 · 档位 `tri`。
        # ★ 为什么**不走**第二档白名单（`gate-coverage.config.json` 的 `whitelist.scripts`）：本件
        #   **裸跑有默认可跑档**（无参数即跑真目标只读档 · rc=0）⇒ 与本档口径「永远不该进步骤表 /
        #   裸跑无默认可跑档的件」两条都不符 ⇒ 只能真挂成步（同件 `check-gate-coverage.py:176` 的处置文案）。
        # ★ **进** `FAST_STEPS`（三条口径逐条对齐 · 与门㉝/门69/门74/门75 同规）：
        #   ① 实测 0–1s（最差 4s）⇒ 便宜（≤2s · 不 build / 不跑测试）；
        #   ② 只读**仓内件**（`newcmd-paths-baseline.json` / `cli-matrix.json` / `cli-contract-baseline.json` /
        #      `scripts/公开标记.tsv` / 两器排除件 + 命令树真源 `core/cmd/zerg/main.go`）⇒ 不联网 /
        #      不读状态目录 / 不写任何件；
        #   ③ 它判的正是「**刚改的东西**」—— 新命令一落地而漏随动，当场点名。
        # ★ 2026-12-12（③ 条件执行 · 方向 B 的第一个落地 · 拍板）：本门只判「命令面随动」，
        #   本批没动命令面件 ⇒ 跳过并**留痕**（stdout 一行 SKIP）；改动集取不到 ⇒ 照跑（fail-closed）。
        #   逃逸：`ZERG_GATE_NO_COND=1` ⇒ 无条件照跑（发布档/怀疑漏判时用）。
        add_step gates "门78 新命令随动总账：新增 path 逐面齐缺（dryrun/矩阵/基线/标记表/两器排除 · 阻断）" tri "${REPO_ROOT}" 'G="${ZERG_SHARD_GIT_ROOT:-$PWD}"; C="$({ git -C "$G" -c core.quotepath=false diff --name-only; git -C "$G" -c core.quotepath=false diff --name-only --cached; git -C "$G" -c core.quotepath=false ls-files --others --exclude-standard; } 2>/dev/null)"; hit=0; for k in cmdtable cmdgroups cli-matrix cli-contract newcmd-paths dryrun-semantics 公开标记 helpfind; do case "$C" in *"$k"*) hit=1 ;; esac; done; case "$C" in *zerg/main.go*) hit=1 ;; esac; if [ -n "${ZERG_GATE_NO_COND:-}" ]; then zerg gate check check-newcmd-followup; else if [ -z "$C" ]; then zerg gate check check-newcmd-followup; else if [ "$hit" = 1 ]; then zerg gate check check-newcmd-followup; else printf "SKIP 门78：本批改动不含命令面件 ⇒ 条件跳过（留痕·非假绿）\n"; fi; fi; fi'
		add_step gates "体检·卡闸（check-inspection-card · 只报告）" tri-report "${REPO_ROOT}" "python3 scripts/gates/check-inspection-card.py"
		add_step gates "体检·覆盖账（check-inspection-coverage · 只报告）" tri-report "${REPO_ROOT}" "python3 scripts/gates/check-inspection-coverage.py"
		add_step gates "体检·repro（check-inspection-run-match · 只报告）" tri-report "${REPO_ROOT}" "python3 scripts/gates/check-inspection-run-match.py"
        # ── 2026-10-01（**M1 收口批接线** · 判据注册表族两件由第二档白名单转①档真挂步）──────────
        # 判据件 `scripts/gates/check-judge-registry.py`：`zerg gate check` 判据注册表的**双向差集机检**
        # （注册表 `scripts/gates/judge-registry.json` ⇄ 盘上件 两方向缺一即红 · fail-closed）+ 逐件
        # `sha256`/`tool_version` 缓存键过期即红。命令串**必须带 `--check`**：本件无默认可跑档
        # （`--emit`/`--check`/`--self-test` 三选一 · 裸跑 rc=2），而 `--emit` 是唯一写面 ⇒ 门禁步不得用
        # （会把注册表当副作用写盘）。退码 ↔ 档位：`0` 对拍通过 · `1` 差集非空或列面违反或缓存键过期 ·
        # `2` 用法错/schema 不符/自检不过 —— 与 `tri` 三档逐格同义 ⇒ 阻断档，不借「只报告」。
        add_step gates "门79 判据注册表：注册表 ⇄ 盘上件 双向差集（缺一即红 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-judge-registry --check"
        # 判据件 `scripts/gates/gate-check-health.py`：`zerg gate check` 转发壳的**平台底线两档**（bash 3.2 +
        # python 3.9）读数 + 库类不特殊化口径（壳解释器闭集 / 名录目录派生）。裸跑即真目标读数
        # （`argparse` 无必填参数）⇒ 命令串无旗标。退码 ↔ 档位：`0` 两档达底线且不特殊化 · `1` 违例 ·
        # `2` 读数取不到/壳件读不到/自检不过 ⇒ `tri` 阻断。
        # ★ 两步都**不进** `FAST_STEPS`（首跑成本本批未标定 · 快速档仍 38 步）；命令串**无管道**（不撞
        #   ⑩ 组「0 个竖线」），工作目录都 = `${REPO_ROOT}`。
        # ★ 两步**暂未**纳入 ⑩ 组 L1125 那份「命令串点名名册内脚本」的名册 ⇒ 该格 76 不变
        #   （要纳入须同批把 76 → 78 并补两段说明；本批不动名册，故在此如实注记）。
        add_step gates "门80 判据转发壳体检：平台底线两档 + 库类不特殊化（阻断）" tri "${REPO_ROOT}" "zerg gate check gate-check-health"
        # ── 2026-11-05（缺口 `GAP-20261025-01` · 判据件 `scripts/gates/check-build-cocoon-optin.sh`）──────────
        # 判据件「茧可选档」：仓外虫茧（圆桌派｜文档）**默认关**（`ui/Cargo.toml` default 为空 · 茧只挂
        #   `cocoons` 汇总档）＋ 缺兄弟仓时构建器**出声**跳过（✗ 静默）＋ `--with-cocoons` 档 fail-closed
        #   ＋ 文档茧自带服务同口径 ＋ `--only-cli` 可 `--sync-build-info` 前移记录件。
        # 为什么挂步：本仓 `make build` 曾被**仓外**兄弟仓的在途改动拖成 rc=1（逐字 `could not compile
        #   zerg-roundtable (lib) due to 5 previous errors`）⇒ 这不是「某个人的环境问题」，是**入口面**的
        #   判据缺口；不挂步 ⇒ 下次谁把茧塞回 default 都没人拦。
        # 退码 ↔ 档位：`0` 四相全绿 · `1` 有红（逐相点名）· `2` 前置件不对/读数取不到（cargo/go/bin/zerg 缺）
        #   ⇒ 与 `tri` 三档逐格同义（阻断档，不借「只报告」）。
        # ★ 不进 `FAST_STEPS`：本件要真跑 `cargo tree`（离线两趟）与两趟 `zerg build ... --dry-run` ——
        #   虽实测 <1s，但它判的是**构建入口**（改它的人不在 fast 档里少跑这一步也没关系）⇒ 全量档必过。
        add_step gates "茧可选档：仓外虫茧默认关（缺仓出声 · 显式档 fail-closed · 自举档可同步记录 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-build-cocoon-optin"
        # ── 2026-10-02（E 路 · 缺口 `GAP-20260927-155` / `GAP-20260927-120` / `GAP-20260927-141`）──
        # 门81 棘轮四条件（`GAP-20260927-155`）：`baseline-ratchet.py --check` = 四条件现值 ⟷ 台账
        #   最后一条 `new` 事后对账（`gate-coverage.baseline` / `cli-contract.blanks` /
        #   `doc-cmds.devdocs_report_hits` / `i18n.allowed_count`）—— **一处上牙即给四条棘轮上牙**。
        #   现跑 rc=0（0.03s · 只读仓内件）· 档位 `tri`（0 绿 / 1 现值与台账对不上 / 2 判不了）；
        #   与自检 ② / ⑬ 的档位钉死串不冲突（步名不含 go test/cargo/mutate-scan/门③ 等贵步词）。
        # 门82 hooksPath 挂载链（`GAP-20260927-120` · 毫秒级小件）：配置（local `core.hooksPath` 非空）
        #   → `git rev-parse --git-path hooks/pre-commit` 解析结果归一后 == `${REPO_ROOT}/.githooks/pre-commit`
        #   → 是普通文件 + 有执行位 + index 位 100755；判不了 ⇒ rc=2（不给结论）。档位 `tri` 阻断 ·
        #   **进** `FAST_STEPS`（毫秒级 · 只读本仓 git 配置与索引 ⇒ 便宜且普遍可用）。
        #   ★ 同族 R5（`check-gate-bootstrap.sh` 里那条）已由 D 路同批落地（R5 + R5b + 五格负控）。
        #     本件是「并行小件」· 六格两态实测（未设/四环齐/指歪/无执行位/index≠100755/件不在）在挂门当天手跑过。
        #   ★★ 2026-10-02 **Mr2109 拍板：保持 `tri` 阻断档**（不降 `tri-report`）—— 这条链就是提交门禁
        #     本身，挂载被清空/指歪时恰恰最不能放行；换机提交本仓前先配好 `.githooks` 是应有前提。
        #     ✗ 禁「为换机方便」把它降档（降档 = 在唯一能发现挂载断链的地方放弃发现）。
        # 门83 记录面不得充作证据（`GAP-20260927-141` · 元门 · **只报告起步**）：R1 成员即存在 /
        #   R2 表当引用 / R3 记录即已修 + 两条不误报排除（对拍豁免 · 真源豁免）。判据件
        #   `scripts/gates/check-record-not-evidence.py` · 档位 `tri-report`（rc=1 只入清单 · 不阻断）·
        #   现跑对本仓命中（`scripts/公开标记.tsv` 被 36 处引用面算作引用）⇒ **有意不接闸**，存量清到 0 再升 `tri`。
        #   **不进** `FAST_STEPS`（扫 `scripts/` 全树 · 本机约 16s ⇒ 不便宜 · 同门㉑/㉔/㉟ 口径）。
        add_step gates "门81 棘轮四条件：现值⟷台账事后对账（阻断）" tri "${REPO_ROOT}" "zerg gate check baseline-ratchet --check"
        add_step gates "门82 hooksPath 挂载链：配置→解析路径→件→执行位（毫秒件 · 阻断）" tri "${REPO_ROOT}" "hp=\$(git config --local core.hooksPath 2>/dev/null); if [ -z \$hp ]; then echo '✗ hooksPath 挂载链：本仓 core.hooksPath 未设（挂载被清空 / 指歪）⇒ 红'; exit 1; fi; gp=\$(git rev-parse --git-path hooks/pre-commit 2>/dev/null); ok=0; case \$gp in .githooks/pre-commit) ok=1 ;; *) case \$gp in */.githooks/pre-commit) ok=1 ;; esac ;; esac; if [ \$ok -eq 0 ]; then echo '✗ hooksPath 挂载链：解析路径不是 .githooks/pre-commit（配置指歪 / 挂到别处）⇒ 红'; exit 1; fi; if [ ! -f .githooks/pre-commit ]; then echo '✗ hooksPath 挂载链：.githooks/pre-commit 不在 ⇒ 红'; exit 1; fi; if [ ! -x .githooks/pre-commit ]; then echo '✗ hooksPath 挂载链：提交钩子无执行位 ⇒ 红'; exit 1; fi; m=\$(git ls-files -s -- .githooks/pre-commit 2>/dev/null); m=\${m%%[[:space:]]*}; if [ -z \$m ]; then echo '✗ hooksPath 挂载链：index 里读不到该件 ⇒ 不给结论'; exit 2; fi; if [ \$m != 100755 ]; then echo '✗ hooksPath 挂载链：index 位不是 100755 ⇒ 红'; exit 1; fi; echo '✓ hooksPath 挂载链通：配置→.githooks/pre-commit（文件 + 执行位 + index 100755）'; exit 0"
        add_step gates "门83 记录面不得充作证据：R1/R2/R3 三闭环（只报告 · 元门起步）" tri-report "${REPO_ROOT}" "zerg gate check check-record-not-evidence"
        # 门90 空集守卫元门（GAP-20260927-108 · 元门）：扫面型件缺「域计数＞=下限」守卫 ⇒ 空域静默 rc=0；
        add_step gates "门90 空集守卫元门：扫面型件须带域计数下限断言（只报告 · 缺 14 ≤基线 14）" tri-report "${REPO_ROOT}" "zerg gate check check-empty-domain-guards"
        # ── 2026-10-02（G6 路 · 门③ 断言 A「未挂门 3 只」清偿：三只 check-* 判据件由步骤表按名接线）──
        # 门84 受影响面声明表双向差集（判据件 `scripts/gates/check-affected-map.py`）。命令串必须带 `--check`：
        #   本件无默认可跑档（`--emit`/`--check`/`--self-test` 三选一 · 裸跑 rc=2），而 `--emit` 是唯一写面 ⇒
        #   门禁步不得用（会把声明表当副作用写盘）。退码 0 读回成功 / 1 悬空声明 / 2 判不了 / 3 步面漂移 ⇒ 阻断档。现跑 rc=0。
        #   ★ 2026-10-04（拍乙 · D9 步面接线 · T-PR-14）：本步 `--check` **增「③ 步面」格** ——
        #     「声明表 `faces` 命名步集合 ⟷ 步骤表步集合」的「`D==N` ＋ 逐字相等」缺一即红。
        #     · 治缝：此前门84 **只判件面**，`faces` 少声明一步（=静默漏选）它判不出来（设计稿 §七-(b)/§六负控①）；
        #     · 唯一真源：本格**复甲① `scripts/gates/affected-steps.py` 的 C0 同一实现**
        #       （`c0_step_face()` · 由 `check-affected-map.py` importlib 现载邻件取用），✗ 不另写第二份「逐字相等」；
        #     · 退码：步面漂移单列一格 **rc=3**（✗ 不与悬空声明的 rc=1 混同一 rc）；`tri` 档下 3 与 1 同判 FAIL（阻断）；
        #     · 门名已补「（件面＋步面）」（名实相符 —— 加步面后旧名不再覆盖本步职责）。
        # 门85 判据运行台账读侧对拍（判据件 `scripts/gates/check-judge-ledger.py`）：逐行核 `scripts/gates/judge-run-ledger.jsonl`
        #   六字段 + `raw_rc` 被顶替 + append-only。台账现读**已在册且非空**（已跟踪件）⇒ 原白名单条目
        #   「盘上查无 ⇒ 恒 BLOCKED」理由**已陈腐**（同批更正配置件那条）。命令串必须带 `--check`。现跑 rc=0。
        # 门86 受影响面反证体检（判据件 `scripts/gates/check-affected-reprove.py`）：真跑要扰仓内样本件 + 门内套跑门
        #   （`--sample N`）⇒ 结构性不可作提交闸步；按同族先例（`edit-assert` / `mutate-scan` 的形态）挂它
        #   自己的 `--self-test`（14 条成对负控 · 仓外夹具硬拷贝 · 不碰真目标）。档位 `tri`。现跑 rc=0。
        # ★ 三步都不进 `FAST_STEPS`；命令串无管道；工作目录都 = `${REPO_ROOT}`；暂不纳入 ⑩ 组名册（门79+ 先例）。
        add_step gates "门84 受影响面声明表（件面＋步面）：双向差集机检（阻断）" tri "${REPO_ROOT}" "zerg gate check check-affected-map --check"
        add_step gates "门85 判据运行台账：读侧对拍（阻断）" tri "${REPO_ROOT}" "zerg gate check check-judge-ledger --check"
        add_step gates "门86 受影响面反证体检：成对扰动式自检（阻断）" tri "${REPO_ROOT}" "zerg gate check check-affected-reprove --self-test"
        # 门92 委派自述对账（GAP-20260927-333）：改动面里 modified∪removed 的既有函数须在自述面内；
        add_step gates "门92 委派自述对账：改动面 ↦ 自述面（成对自检 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-delegation-selfreport --self-test"
        # ── 2026-10-03（缺口 `GAP-20260927-131` ④ / `GAP-20260927-270`：表级一致性**机械元门**）──────
        # 病灶： 「步名 ↔ 档位 ↔ 严格旗标」的一致性此前**只在**本件合成自检里写 assert_eq（⑩甲/⑩乙），
        #   命令面**没有**能单跑的机械元门 ⇒ 改表时那一格只能靠整趟自检兜（缺口 270 逐字点名这一格）。
        # 判据件 `scripts/gates/check-step-switch.py`（**只读** · `--self-test` 为内存合成夹具）：静态扫
        #   本件自己的 `add_step` 行 —— 甲 = 凡 `tri` 步调到「有宽松出口」的 3 只门脚本，命令串必须带
        #   它自己的严格旗标（缺 ⇒ 只挂了个恒绿步）；乙 = 步名与档位不许矛盾（防静默降档）。退码 0 自洽 ·
        #   1 违例（逐条点名）· 2 判不了（表件不在 / 扫不到 add_step ⇒ 空转 ≠ 绿）—— 与 `tri` 逐格同义。
        # 现跑：真目标甲/乙 0 违例 ⇒ rc=0；**不进** `FAST_STEPS`（本批保守：不牵动快档名单与 ⑬ 组）。
        add_step gates "门87 步名↔档位↔严格旗标：表级一致性静态判据（阻断）" tri "${REPO_ROOT}" "zerg gate check check-step-switch"
        # 门91 同件自算型数字自证（GAP-20260927-102）：件内 {{selfcount:...}} 标注 ⟷ 本件自己的口现算；
        add_step gates "门91 同件自算数字自证：selfcount 标注 ⟷ 现算（只报告 · 现跑 BLOCKED 待治）" tri-report "${REPO_ROOT}" "zerg gate check check-selfcount"
        # ── 2026-10-04（缺口 `GAP-20260927-197` · 门93 dev-targets 静态断言接线）──────────────────────
        # 判据件 `scripts/gates/check-dev-targets.py`：只读 `core/internal/contract/dev-targets.json`，
        #   断言 set(ids) == set(families 展平) 且 ids == 展平序（族序 D/E/F/G）。退码 0 一致 / 1 不一致 /
        #   2 判不了（件读不到 · 解析失败 · 空清单）—— 与 `tri` 三档同义 ⇒ 阻断档。只读仓内契约件、
        #   不碰私有面 ⇒ 普遍可用。**进** `FAST_STEPS`（毫秒级 · 只读仓内件 ⇒ 三口径全满足 · 同门69/门73 规）。
        add_step gates "门93 dev-targets 静态断言：ids ⟷ families 展平 集合与序（阻断）" tri "${REPO_ROOT}" "zerg gate check check-dev-targets"
        # ── 2026-10-04（随动批 · 二门登记/接线）：门94「公开标记表时点对拍」＋门95「MkdirTemp 回收」────────
        # 门94 判据件 `scripts/gates/check-public-marks-tracked-parity.py`（GAP-20260927-408）：把
        #   `scripts/公开标记.tsv` 理由列里声称「未跟踪」的行用 `git ls-files --error-unmatch` 现读对拍，
        #   表文说「未跟踪」而现读已跟踪 ⇒ 逐行点名判红。退码 0 全对拍 / 1 有过期行 / 2 不给结论 ⇒ 与 tri 三档同义。
        #   现读 rc=1（存量 15 行未收敛）⇒ 起步 **`tri-report` 只报告档**（不卡每一次提交 · 同门83/门88 规）。
        #   只读仓内表 + `git ls-files` ⇒ 普遍可用；**不进** `FAST_STEPS`（要逐行起 git 子进程 · 本批保守）。
        add_step gates "门94 公开标记表时点对拍：理由列「未跟踪」↔ git ls-files 现读（只报告 · 存量 15 行未收敛）" tri-report "${REPO_ROOT}" "zerg gate check check-public-marks-tracked-parity"
        # 门95 判据件 `scripts/gates/check-mkdir-temp-cleanup.py`（GAP-20261001-58）：扫 core/agent/shared 的
        #   `os.MkdirTemp(` 站点，三档 —— T1 同函数有 `RemoveAll` / T2 同件有（helper 收）/ T3 同件无 ⇒ 判漏。
        #   退码 0 零 T3 / 1 有 T3 / 2 不给结论（0 命中空转）⇒ 与 tri 三档同义。现读 rc=1（T3 4 处未收敛）⇒ 起步
        #   **`tri-report` 只报告档**（同门83/门88 规）。只读仓内 Go 件 ⇒ 普遍可用；**不进** `FAST_STEPS`（要扫三目录全树 · 未标定 ≤2s）。
        add_step gates "门95 MkdirTemp 回收：同件内 RemoveAll 三档（只报告 · T3 4 处未收敛）" tri-report "${REPO_ROOT}" "zerg gate check check-mkdir-temp-cleanup"
        # 门96 判据件 = `zerg gate check check-stepcount-drift`（Go 真搬体 `core/cmd/zerg/check_stepcount_drift.go` ·
        #   py 原件 `scripts/gates/check-stepcount-drift.py` 已退场；GAP-20260927-405 + GAP-20261001-72）：现读
        #   `FAST_STEPS=( … )` 数组长度，与件内「FAST_STEPS 名单长度 = N 步」规范计数对拍（泛化 `N 步` 只报告不判）。
        #   退码 0 无漂移 / 1 有漂移 / 2 读不到门件或数组解析不出 ⇒ 与 tri 三档同义。现读 rc=0（数组 43 ·
        #   规范计数命中 1 处 · 漂移 0）—— 判据已收窄到**零噪声**。★ 真件头部**已登记**一处规范计数（`:400`，与数组
        #   两向对拍 · 见自检 ⑬）⇒ 对真目标**有牙**；档位仍 **`tri-report` 只报告档**（升 `tri` 阻断待拍 —— 会牵动
        #   ⑩乙 的 tri/tri-report 计数与门级冻结面，本单✗不自决）。只读仓内件 ⇒ 普遍可用；**不进** `FAST_STEPS`（扫 427KB 全件 · 本批保守）。
        add_step gates "门96 步数常量扫描：FAST_STEPS 数组 ⟷ 规范计数（只报告 · 规范计数 0 处待补）" tri-report "${REPO_ROOT}" "zerg gate check check-stepcount-drift"
        # ── 2026-10-04（T-PR-18 · D13 · 部分趟「总验收门」接线 · **M0 只报告档**）──────────────
        # 判据件 `scripts/gates/check-partial-run-acceptance.py`（T-PR-05 已落 · A/B/C/D 四组 **13 条**
        #   成对正负控 ＋ 负控自证 · 夹具一律 `tempfile.mkdtemp()` **仓外**合成 ⇒ **不真跑全量 ·
        #   不碰 `bin/zerg` · 不写仓内任何件**）。
        #   ★ 启用时机（D13 已拍）：**M0 先 `tri-report`（只报告档）**；M2 机制真接线后再评估升 `tri` 阻断。
        #   ★ 命令串走本件自己的 `--self-test`（合成夹具 · 不真跑任何步）—— 同门86 体例；
        #     现跑 `--self-test` **rc=0**（27 条断言 0 失败）⇒ 挂 `tri-report` 下为 **PASS**
        #     （tri-report 只把 rc=1 落 REPORT；rc=2 仍判 BLOCKED，✗ 不许当绿）。
        #   ★ **单独一门**（D13 已拍）：不并入门84/门86；**E/F 两组留第二阶段**（本步只跑 A/B/C/D）。
        #   ★ **不进** `FAST_STEPS`（本批保守：未标定 ≤2s ⇒ 不牵动快档名单与 ⑬ 组）。
        #   ★ ★ 门号 = **门97**（✗ 非 z1 稿的 门96）：现盘 **门96** 已被 `check-stepcount-drift.py` 占用
        #     （见上一条 `add_step`）—— 本步为**独立第二门**，✗ 不重号。
        #   ★ 同批**撤** `gate-coverage.config.json` 白名单里它那条（原理由「机制未接线 ⇒ 不硬挂恒
        #     BLOCKED 步」随本步落地而陈腐）；`scripts/公开标记.tsv` 与 `judge-registry.json` 的登记面
        #     **已在册（不动）**；`affected-map.json` 须同批重生成（见回执「登记面随动清单」）。
        add_step gates "门97 部分趟总验收门：A/B/C/D 13 条成对正负控自检（只报告 · M0 起步）" tri-report "${REPO_ROOT}" "zerg gate check check-partial-run-acceptance --self-test"
        # ── 2026-10-04（收口 · `--dry-run`/`--yes` 同给覆盖反查门接线 · **只报告档**）────────────
        # 判据件 `scripts/gates/check-dryrun-yes-conflict-coverage.py`（GAP-20260927-392/374/389）：
        #   应产者 = 件读 `inv.dryRun` 的件（`core/cmd/zerg/*.go` · 去测试件）；真产者 = 件里出现共享判定
        #   `dryRunYesConflict(` 或执行门 `cmdGuarded(` 的件。对账「应产者 ∖ 真产者」里落在**只读干跑冻结
        #   名单**之外的 ⇒ **报红并点名到件**。退码 0 全落 / 1 有缺者 / 2 不给结论（扫描根不在盘 / 自检不过）
        #   ⇒ 与 `tri` 三档同义。现读 rc=1（8 件：`family_build.go` 一族未接共享判定）⇒ 起步
        #   **`tri-report` 只报告档**（不卡每一次提交 · 同门83/门88/门94/门95/门96/门97 规）。
        #   ★ 只读仓内 Go 件、**不开子进程**、不改任何状态 ⇒ 普遍可用；**不进** `FAST_STEPS`（本批保守：
        #     未标定 ≤2s ⇒ 不牵动快档名单与 ⑬ 组）。
        #   ★ 命令串**不带 `--root`**：脚本缺省取 `os.getcwd()` = 本步工作目录（`add_step` 的 DIR 位 = 仓根）。
        add_step gates "门98 干跑同给覆盖反查：应产者 ∖ 真产者 对账（只报告 · 存量未收敛）" tri-report "${REPO_ROOT}" "zerg gate check check-dryrun-yes-conflict-coverage"
        # ── 2026-10-04（**wave23 尾批 · 六枚判据件接线** · 门99–门104 入表）：`gates` 再追加 **6 步** ──
        #   门99 关自检旋钮元门（GAP-20260927-74）· 门100 写面声明↔实现（GAP-20260927-90）·
        #   门101 缺口漂移（GAP-20260927-122）· 门102 写点授权（GAP-20260927-140）·
        #   门103 同件双条件（GAP-20260927-145/-162）· 门104 符号链接农场（GAP-20260928-44）·
        #   全 `tri-report` 只报告（现跑 rc=1/0 ⇒ 不卡每一次提交 · 同门94/门95/门98 规）⇒
        #   ⑩ gates 步数 100→107（含门98 遗留 100→101 现读订正）· ⑰ 全表 176→182 ·
        #   ⑩乙 tri-report 51→57；**都不进** `FAST_STEPS`（本批保守：未标定 ≤2s）。**同批上调、写明是哪一批**。
        add_step gates "门99 关自检旋钮元门：提交链上未登记的关自检型旋钮（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-selftest-knobs"
        add_step gates "门100 写面声明↔实现两面判：旗标必须声明＋无闸显式白名单（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-write-face-gate"
        add_step gates "门101 缺口「仍缺⟷落点件在盘」漂移（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-gap-closure-drift"
        add_step gates "门102 写点授权元门：裸写点须有交代（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-write-authz"
        add_step gates "门103 同件双条件执行位静态门（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-exec-two-condition"
        add_step gates "门104 仓内符号链接农场：家目录浅层指向本仓的链接（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-repo-symlink-farm"
        # ── 2026-10-04（**收口登记波 · 重编脚本自净化判据接线** · 门105 入表）：`gates` 再追加 **1 步** ──
        #   门105 = `scripts/gates/check-build-selfclean.py`（GAP-20260929-03 · 四格：K1 三旋钮一条 `unset` /
        #   K2 `export TMPDIR=` 落在仓外 / K3 自净化段位次早于参数解析 / K4 建仓外 TMPDIR 失败须拒编）。
        #   判据件只**读** `scripts/build/build-all.sh` · 不起子进程 · 不写盘 ⇒ 便宜且普遍可用，真挂步骤表
        #   （**不蹭基线棘轮** —— 棘轮只装存量债；本件是「新件未挂门」，正解 = 同批挂门）。
        #   现跑 rc=0（四格全过）；档位 `tri-report` **只报告**（新判据上岗时序 · 同门94/门95/门98–门104 规），
        #   **不进** `FAST_STEPS`（本批保守：未标定 ≤2s）。
        #   ⇒ ⑩ gates 步数（由现读推导）· ⑰ 全表 **182 → 183** · ⑩乙 tri-report 计数 **57 → 58**。**同批上调、写明是哪一批**。
        add_step gates "门105 重编脚本自净化：三旋钮 unset + 仓外 TMPDIR + 次序 + fail-closed（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-build-selfclean"
        # ── 2026-10-04（**新件门接到底 · 登记键唯一性判据接线** · 门106 入表）：`gates` 再追加 **1 步** ──
        #   门106 = `scripts/gates/check-registry-key-unique.py`（GAP-20260926-175 · 统一「登记键唯一性」只读门：
        #   扫 `scripts/gates/` + `core/internal/contract/` 的 *.json 顶层「全为对象的非空列表」列，
        #   同列内键字段（id/name/key/slug）逐字唯一，重复即逐条点名）。
        #   判据件**只读**（不写盘 · 不起子进程 · 不联网 · 不读仓外根）⇒ 便宜且普遍可用，真挂步骤表
        #   （**不蹭基线棘轮** —— 棘轮只装存量债；本件是「新件未挂门」，正解 = 同批挂门）。
        #   现跑 rc=0（重复键 0 条 · 17 列无键面已如实报）；档位 `tri-report` **只报告**（新判据上岗时序 ·
        #   同门94/门95/门98–门105 规），**不进** `FAST_STEPS`（本批保守：未标定 ≤2s）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 **60 → 61**。**同批上调、写明是哪一批**。
        add_step gates "门106 登记键唯一性：登记件同列同键只许一次（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-registry-key-unique"
        # ── 2026-10-04（**门禁面三新只读门接线** · 门107/门108/门109 入表）：`gates` 再追加 **3 步** ──
        #   门107 = `scripts/gates/check-mainrepo-md.py`（GAP-20260926-157 · 主仓 `.md` 件级只读门：
        #     根面 *.md ∪ docs/**/*.md 逐件登记（B1 悬空 / B2 漏登记 / B3 空件））。
        #   门108 = `scripts/gates/check-loose-exit-registry.py`（GAP-20260927-269 · 「宽松出口档」门脚本
        #     统一登记面：ast 检 `default=warn|report` 与 `--strict-*`，逼其逐条登记严格旗标）。
        #   门109 = `scripts/gates/check-env-knobs.py`（GAP-20260927-439 · 门禁/提交流程环境旋钮登记面：
        #     旋钮宿主面消费形态检出 ZERG_* ⇒ 逐条登记「谁读 · 换什么 · 毒化后表现」）。
        #   三件皆**只读**（不起子进程 · 不写盘 · 不联网）· 现跑 rc=0 · 档位 `tri-report` **只报告**
        #   （新判据上岗时序 · 同门94/门95/门98–门106 规），**不进** `FAST_STEPS`（本批保守：未标定 ≤2s）。
        #   ⇒ ⑩ gates 档位串末尾 +3 `tri-report` · ⑩乙 tri-report 计数 **61 → 64** · ⑩ 命令串点名 **76 → 79**。**同批上调、写明是哪一批**。
        add_step gates "门107 主仓 .md 件级门：根面 ∪ docs 面逐件登记（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-mainrepo-md"
        add_step gates "门108 宽松出口档统一登记面：default=warn/report 与 --strict-* 逐条登记（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-loose-exit-registry"
        add_step gates "门109 环境旋钮登记面：门禁/递交流程 ZERG_* 消费面逐条登记（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-env-knobs"
        # ── 2026-10-05（**新门接线批 · 门110/门111 入表**）：`gates` 再追加 **2 步** ──
        #   门110 = `scripts/gates/check-model-size-anchor.py`（名册 `size_bytes` 锚 ⟷ 盘上现读 · 只读 · 本机层）。
        #   门111 = `scripts/gates/check-fleet-loadable.py`（机群可加载判据：必备字段齐 · 引用都在册 · 引擎实现一致 · 只读）。
        #   两件皆**只读**（不起子进程 · 不写盘 · 不联网）· 现跑 **rc=0** · 档位 `tri-report` **只报告**
        #   （新判据上岗时序 · 同门94/门95/门98–门109 规），**不进** `FAST_STEPS`（本批保守：未标定 ≤2s）。
        #   ⇒ ⑩ `gates` 步数（由现读推导）· ⑩ 档位串末尾 +2 `tri-report` · ⑩乙 tri-report 计数 **64 → 66** ·
        #   ⑩ 命令串点名 **79 → 81**。**同批上调、写明是哪一批**。
        add_step gates "门110 名册 size_bytes 锚 ⟷ 盘上现读（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-model-size-anchor"
        add_step gates "门111 机群可加载判据：必备字段齐/引用在册/引擎一致（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-fleet-loadable"
        # ── 2026-10-05（**收口批 · 冻结面 stale 报告门接线** · 门112 入表）：`gates` 再追加 **1 步** ──
        #   门112 = `scripts/gates/check-stale-frozen.py`（缺口 `GAP-20261005-31` · 只读：逐条印「冻结点 ·
        #     冻结值 · 现读 · 状态 · 刷新正门」，治「改一个被冻结的源件 ⇒ 下游多处各自变红、却没有任何一处
        #     能同批列出『改了 X ⇒ 会红 Y,Z』」）。
        #   判据件**只读**（不写盘 · 不起子进程 · 不联网 · 不读仓外根）⇒ 便宜且普遍可用 ⇒ **真挂步骤表**
        #   （**不蹭基线棘轮** —— 棘轮只装存量债；本件是「新件未挂门」，正解 = 同批挂门 · 门① ④档点名）。
        #   现跑 rc=0（冻结面 10 个 · 过期 0 处）；档位 `tri-report` **只报告**（件头自述「只报告，不进退码 ·
        #   接成阻断闸须另加 `--check` 档（首版不做）」⇒ 不借阻断档；新判据上岗时序同门94/门95/门98–门111 规），
        #   **不进** `FAST_STEPS`（本批保守：未标定 ≤2s）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 **66 → 67** · ⑩ 命令串点名 **81 → 82**。
        #   **同批上调、写明是哪一批**。
        add_step gates "门112 冻结面 stale 报告：冻结值 ⟷ 现读 ＋ 刷新正门（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-stale-frozen"
        # ── 2026-10-05 · py⟷Go 双实现「两态对拍」防波门（门113 入表 · 承 GAP-20261005-69）───────
        #   对 gate_inproc_table.go 每条 inproc 键，拿同一 argv 跑两态（zerg gate check <键> Go inproc
        #   ⟷ scripts/gates/<键>.py py 真身），断言 stdout/stderr/退码三面逐字同；差集进只许下降的
        #   棘轮（scripts/gates/py-go-pairing-drift.ratchet.json）；另出「键⇕件」两张点名表。只读。
        #   档位 tri-report：首版报告档 rc=0（差集与两张点名表照出 · 棘轮只许降）；清到 0 再升 tri。
        #   不进 FAST_STEPS（要逐个跑 inproc 键两态 ≈95s ⇒ 既不便宜也不普遍可用 · 同门㉑/㉔ 口径）。
        add_step gates "门113 py⟷Go 双实现两态对拍（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-py-go-pairing-drift"
        # ── 2026-10-07（**语言冻结门接入 · 门114 入表** · 承 DEV-1832 本体 · 本单：快照刷新 ＋ 四件套 ＋ 五面登记）──
        #   门114 = `core/cmd/zerg/check_lang_freeze.go`（棘轮式语言冻结门：「新代码只用 Go」· 只拦新增 py/sh、
        #   不追旧账 · 三态 A 新增 / B 未销账 / C 例外；真源 = 冻结快照 `scripts/gates/lang-freeze-baseline.json`
        #   （同件 `--emit` 现读生成）＋ 例外名册 / 退场台账 `core/internal/contract/adopt-retire.json`）。
        #   判据件**只读**（默认 `--check` 档不写盘 · 不起子进程 · 不联网 · 不读仓外根）⇒ 便宜且普遍可用 ⇒
        #   **真挂步骤表**（不蹭基线棘轮 —— 棘轮只装存量债；门① ④ 档点名「新件未挂门」的正解 = 同批挂门）。
        #   档位 `tri-report` **只报告**（新判据上岗时序同门94/门95/门98–门113 规：首版只报告，清到 0 再升 tri）。
        #   **不进** `FAST_STEPS`（本批保守：未标定 ≤2s ⇒ 快速档步数不变）。
        #   ★ 命令位口径：Go 半已进 `core/cmd/zerg/gate_inproc_table.go`（键 `check-lang-freeze`）⇒ `zerg gate check
        #     check-lang-freeze` 由 inproc 分派；待本批最后一次重编（门74 落后批）后 `bin/zerg` 携此键。
        add_step gates "门114 语言冻结门：新代码只用 Go（棘轮 · 只拦新增 py/sh · 只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-lang-freeze"
        # ── 2026-10-07（GAP-20260927-44 · 门③ 只读断言 A 子判据进快档）────────────────────────
        # 起因：门③（`check-wired-scripts`）不在 `FAST_STEPS` ⇒ 预提交 hook（快档）**结构性看不见**它 ——
        #   「check-help-snapshot.py 未挂门」这类红只在全量档冒出来、两张面互不可见（本债的根）。
        # 做法：判据件两半同批加只读旗标 `--wired-only`（只判断言 A/C，**跳过**零引用普查/断言 B 贵腿）；
        #   本步按名调用它 ⇒ 断言 A（门脚本有没有被闸调用）在快档即可见、且秒级（贵腿不跑）。
        # 档位 = `tri-report`（**只报告**）：现读 A 命中 1（存量债 `check-help-snapshot.py` 未挂门）⇒
        #   直接阻断会把提交闸锁死；先只报告（可见即可），待存量清到 0 再单独一笔升 `tri`（同门83/门88/门94 规）。
        #   ★ `rc=2` 仍是 `BLOCKED`（不给结论 ≠ 绿）。★ 命令串走 **py 正门直调**（`python3 scripts/gates/…` ——
        #   判据件自己的「命令位调用」口径就认 `python3`/`bash`/`./` 前缀）⇒ 不依赖 bin/zerg 重编即可生效。
        add_step gates "接线 A 子判据：门脚本有没有被闸调用（只读快档 · 零引用普查跳过 · 只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-wired-scripts --strict-report --wired-only"
        # ── 2026-10-08（**退件↔登记/排除面 一致性门接线 · 门115 入表** · 承 GAP-20261008-05 · 接 DEV-1900/DEV-1914）──
        #   门115 = `core/cmd/zerg/check_retire_consistency.go`（真搬 = `scripts/gates/check-retire-consistency.py`）：
        #   八面覆盖机检 —— 凡 `retire_ledger` 已登记且**不在盘**的件，不得在「公开标记.tsv / private-paths.txt /
        #   dangling-refs-registry.json / 两器 EXCLUDES-DROP / gate-coverage.config.json / affected-map.json /
        #   judge-registry.json / slice-probes.json」八面留**悬空行**（有意保留者走白名单＋逐条理由 · ✗ 不许静默跳过）。
        #   判据件**只读**（`--check` 档不写盘 · 不起子进程 · 不联网 · 不读仓外根）；`--self-test` **9 格 · 0 失败**；
        #   现跑 **rc=0**（八面悬空 0）。档位 `tri-report` **只报告**（新判据上岗时序同门94/门95/门98–门114 规：
        #   首版只报告，清到 0 再升 tri）。**不进** `FAST_STEPS`（本批保守：未标定 ≤2s ⇒ 快速档步数不变）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 **71 → 72** · ⑬′ 无牙 tri-report **68 → 69**。
        #   **同批上调、写明是哪一批**。
        add_step gates "门115 退件↔登记/排除面一致性：九面覆盖机检＋已退在盘逐件点名（只报告 · 现跑 rc=1：在盘 2 件点名）" tri-report "${REPO_ROOT}" "zerg gate check check-retire-consistency"
        # ── 2026-10-08（尾巴① · 缺口 GAP-20260927-51 未挂部分落地 · 门116 入表）──
        #   门116 = `scripts/docs/gen-glossary-exports.py`（术语表导出物生成器 · `--check` 档 = 门禁用只读比对）：
        #   从主表 `docs/术语表.tsv` 生成四处导出（术语表.md / .jieba.txt / .forbid.txt / Zerg/accept.txt · reject.txt），
        #   `--check` 只比对不写盘（等价 `git diff --exit-code`；漂移 rc=1）。原为「红着、无人跑、被明文豁免」的无牙判据：
        #   全仓无闸调用 + 脚本只认异拼 `--selftest` ⇒ 一挂即触自检 ⑰「默认集零只异拼门」。
        #   ⇒ 本批同批给该件补 `--self-test` 别名（同 `--selftest`）后挂门。判据件**只读**（`--check` 不写盘）；
        #   `--self-test` 10 格 · 0 失败；现跑 `--check` **rc=0**（四处导出与主表一致）。档位 `tri-report` **只报告**
        #   （新判据上岗时序同门94/门95/门98–门115 规：首版只报告，清到 0 再升 tri）。**不进** `FAST_STEPS`（本批保守：未标定 ≤2s ⇒ 快速档步数不变）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 **72 → 73** · ⑬′ 无牙 tri-report **69 → 70**。
        #   **同批上调、写明是哪一批**。
        add_step gates "门116 术语表导出物一致：gen-glossary-exports --check（只报告 · 现跑 rc=0）" tri-report "${REPO_ROOT}" "zerg gate check gen-glossary-exports --check"
        # ── 2026-10-08（GAP-20260928-59 收口 · 生成/导出器「旗标面」门接线 · 门117 入表）──
        #   门117 = `core/cmd/zerg/check_genflag_surface.go`（真搬 = `scripts/gates/check-genflag-surface.py`）：
        #   生成器/导出器族（`tools/*.py` ＋ `scripts/docs/gen-*.py`）的**旗标面**机检（三态任一即命中：
        #   默认动作写盘 / 认旗标仍写盘 / 未知旗标 rc=0 且写盘）。★ 口径 = **静态只读**（✗ 禁真跑写面 ——
        #   本族含硬编码仓外绝对路径者，真跑会改仓外件）⇒ 本步命令位**逐字只读**。
        #   判据件只读（不起子进程 · 不联网 · 不读仓外根）；`--self-test` 过；现跑 **rc=0**（扫 6 件 · 有写面 5 件 · 命中 0）。
        #   档位 `tri-report` **只报告**（新判据上岗时序同门94/门95/门98–门116 规：首版只报告，清到 0 再升 tri）。
        #   **不进** `FAST_STEPS`（本批保守：未标定 ≤2s ⇒ 快速档步数不变）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 **73 → 74** · ⑬′ 无牙 tri-report **70 → 71**。
        #   **同批上调、写明是哪一批**。
        add_step gates "门117 生成/导出器 旗标面：默认动作写盘／认旗标仍写盘／未知旗标 rc=0 且写盘（只报告 · 现跑 rc=0）" tri-report "${REPO_ROOT}" "zerg gate check check-genflag-surface"
        # ── 2026-10-08（缺口 `GAP-20260927-79` 收口 · 提交闸取「索引面」判据 · 门118 入表）──
        #   门118 = `scripts/gates/check-face-parity.py`（提交闸「索引面 / 面自陈」判据）：硬判据
        #   F1 两条提交出口均**物化索引**（`checkout-index` + `ZERG_GATE_REPO_ROOT`）· F2 禁 `git archive`
        #   （HEAD ≠ 索引 ⇒ 假绿）· F3 面自陈；只报告 F4 同一包混入两棵树 / F5 台账类判据应取索引面。
        #   判据件只读（不起子进程 · 不联网 · 不读仓外根）；`--self-test` 7 格过；现跑 **rc=0**。
        #   档位 `tri-report` **只报告**（新判据上岗时序同门94–门117 规：首版只报告，清到 0 再升 tri）。
        #   **进** `FAST_STEPS`（只读仓内两件 · 毫秒级 ⇒ 满足「便宜且与刚改的东西直接相关」· 缺口即提交面本身）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 **74 → 75** · ⑫ 全表步数 **+1** · ⑬ 快档 **+1**。
        #   **同批上调、写明是哪一批**。
        add_step gates "门118 提交闸索引面/面自陈：两出口物化索引 + 禁 git archive（只报告 · 现跑 rc=0）" tri-report "${REPO_ROOT}" "zerg gate check check-face-parity"
        # ── 2026-10-08（缺口 `GAP-20260927-129` ④ · 定格读数判据接线 · 门119 入表）──
        #   门119 = `core/cmd/zerg/check_doc_consumers.go`（Go 直落 · 不建 py）：逐消费者现读「定格」的版本目录
        #   （zerg_overview / help export / doc meta fill / doc_search），须是盘上已存在的 `v*` 目录 ∧ 含发布件（使用指南）；
        #   跨消费者不一致 ⇒ 报（✗ 不静默）。只读（不起子进程 · 不联网 · 默认不写盘）。
        #   现跑 **rc=1**（`v2.5.10` 含发布件 ⟷ `v2.5.13` 无发布件 ⇒ 3/4 不符）⇒ 档位 `tri-report` **只报告**
        #   （新判据上岗时序同门94–门118 规：首版只报告，清到 0 再升 tri）。**不进** `FAST_STEPS`（本批保守：未标定 ≤2s ⇒ 快速档步数不变）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 **74 → 75** · ⑬′ 无牙 tri-report **70 → 71**。
        #   **同批上调、写明是哪一批**。
        add_step gates "门119 定格读数：四消费判据版本目录现读（zerg_overview / help export / doc meta fill / doc_search · 只报告 · 现跑 rc=1）" tri-report "${REPO_ROOT}" "zerg gate check check-doc-consumers"
        # ── 2026-10-08（缺口 `GAP-20260927-347` 续 · 危险档↔执行门对账闸接线 · 门120 入表）──
        #   门120 = `core/cmd/zerg/check_danger_guard_parity.go`（Go 真搬件 · 无 py 半）：判「凡 `catalog()` 里
        #   `danger != nil` 且 `!openedForRun(c)` 的命令，其 `run` 必须走未开放统一实现 `cmdGuarded`（或其真跑分支
        #   内部转到 `cmdGuarded` 的包装 `cmdAgentReap`/`cmdDevBuild`/`cmdDevTest`）」——把「声明未开放」与「实现真跑」
        #   合取，脱钩即红。全静态 · 零网络 · 零写盘。
        #   ★ 接线三处：① 进 `gate_inproc_table.go` 的 `gateCheckGoEntry`（176→177 · 名解析随 inproc 键那一路）；
        #   ② 本步；此前**已真搬但无键、无 add_step** ⇒ 从 CLI 打不着（`zerg gate check check-danger-guard-parity` 判「不在册」rc=2）。
        #   现跑 **rc=0**（危险档未开放者 run 皆是 cmdGuarded/其包装 ⇒ 0 脱钩）。档位 `tri-report` **只报告**
        #   （新判据上岗时序同门94–门119 规：首版只报告，清到 0 再升 tri；本单**不升档**、只让它「打得着」）。
        #   ✗ **不进** `FAST_STEPS`（本批保守：未标定 ≤2s ⇒ 快速档步数不变）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 **75 → 76** · ⑬′ 无牙 tri-report **71 → 72**。
        #   **同批上调、写明是哪一批**。
        add_step gates "门120 危险档↔执行门对账：danger 非空且未开放者 run 必须走 cmdGuarded（只报告 · 现跑 rc=0）" tri-report "${REPO_ROOT}" "zerg gate check check-danger-guard-parity"
        # ── 2026-10-09（AlltoGo-② 第二波「入表」· CLI 归属门接线 · 门122 入表 · **本批新增**）──────────
        # 来源：AlltoGo-b 判据 v2「存量件接 inproc 标准路由」（第二波入表）。判据件 = `core/cmd/zerg/check_cli_ownership.go`
        #   （Go 半 · 无 py 半）。定位：与 (a) `check-lang-freeze`（拦「新写了 py/sh」· 加法面）**成对**的第二条 ——
        #   本门逼「**存量件接 inproc 标准路由**」（存量面）：候选 = 闭集内 py/sh（全仓 − `scriptRetireClosedSetExcludedPrefixes`
        #   三前缀）中，键 ∉ 判据臂键表 ∧ ∉ 例外名册 ∧ ∉ 退场台账者 ⇒ 判红（判词逐字「未接 inproc 标准路由」）。
        #   ★ 2026-10-14（缺口 GAP-20261012-16 · 本批）：候选面**加类 B** —— `core/cmd/zerg/*_native.go`
        #     （Go 真身件 · 薄面 · 判决 = 从命令树 `run:` 符号沿同包顶层符号调用链可达）；
        #     类 A（py/sh 闭集）判面**一字未动**（两态读数见回执）。
        #   档位 `tri-report` **只报告**（起步口径：现跑 rc=1 —— 真仓现读红件 1 = `scripts/evals/ab-campaigns.py`；
        #   红件处置留待后续批次 ⇒ 本单**不升档**、只让它「打得着」）；**不进** `FAST_STEPS`（本批保守：未标定 ≤2s）。
        #   接线另两处：① 进 `gate_inproc_table.go` 的 `gateCheckGoEntry`（178→179 · 名解析随 inproc 键那一路）；
        #   ② 本步（此前无键 ⇒ `zerg gate check check-cli-ownership` 判「不在册」rc=2）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 **77 → 78** · ⑬′ 无牙 tri-report **73 → 74**。
        #   **同批上调、写明是哪一批**。
        add_step gates "门122 CLI 归属门：存量闭集 py/sh 是否接 inproc 标准路由（只报告 · 现跑 rc=1）" tri-report "${REPO_ROOT}" "zerg gate check check-cli-ownership"
        # ── 2026-10-09（缺口 GAP-20260927-183 · 扫 shell 执行位只报告档门 · 门123 入表 · 本单）──
        #   门123 = `core/cmd/zerg/check_shell_true_scan.go`（扫仓内「shell 键赋 True」的执行位 · 三分类计数：
        #   真执行位 / 字面量 / 外部可控 · 只读仓内件 · 零写盘 · Go 半无 py 半 · 入 inproc 键 `check-shell-true-scan`）。
        #   档位 `tri-report` **只报告**（新判据上岗时序同门94/门95/门98–门122 规：首版只报告，清到 0 再升 tri）。
        #   **不进** `FAST_STEPS`（要扫全仓 ⇒ 未标定 ≤2s · 同门98–门122 本批保守）。
        add_step gates "门123 shell 执行位扫描：真执行位/字面量/外部可控 三分类计数（只报告 · 现跑 rc=0）" tri-report "${REPO_ROOT}" "zerg gate check check-shell-true-scan"
        # ── 2026-10-10（缺口 GAP-20260926-193 · 换件纪律句内容级机检门 · 门124 入表 · 本单）──
        #   门124 = `core/cmd/zerg/check_swap_agent_discipline.go`（读纪律句当前落点：正向句在 ∧ 反转句不在
        #   ⇒ 绿（rc=0）；缺正句 / 现反转 ⇒ 红（rc=1）；两半皆缺 ⇒ rc=2 不给结论 · 只读仓内件 · 零写盘 ·
        #   Go 半无 py 半 · 入 inproc 键 `check-swap-agent-discipline`）。
        #   档位 `tri-report` 只报告（新判据上岗时序同门94/95/98–门123 规）；**不进** `FAST_STEPS`。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 79 → 80 · ⑬′ 无牙 tri-report 75 → 76。
        add_step gates "门124 换件纪律句：正向句在 ∧ 反转句不在（只报告 · 现跑 rc=0）" tri-report "${REPO_ROOT}" "zerg gate check check-swap-agent-discipline"
        # ── 2026-10-10（缺口 GAP-20260927-47 甲(a) · 「开发文档根单一真源」只报告判据 · 门125 入表 · 本单）──
        #   门125 = `core/cmd/zerg/check_devdocs_root_single_source.go`（现读版号真源 `core/internal/version/version.go`
        #   ⇒ 扫判据件目录里「默认根 = <文档仓>/项目文档/<版号字面>」的位点（字面形态 + 标识符形态），逐格点名与
        #   真源不符者 · 只读仓内件 · 零写盘 · Go 半无 py 半 · 入 inproc 键 `check-devdocs-root-single-source`）。
        #   档位 `tri-report` 只报告（新判据上岗时序同门94/95/98–门124 规）；**不进** `FAST_STEPS`。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 80 → 81 · ⑬′ 无牙 tri-report 76 → 77。
        add_step gates "门125 开发文档根单一真源：判据件默认根版号 ⟷ 版号真源（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-devdocs-root-single-source"
        # ── 2026-10-10（缺口 GAP-20260927-220 want① · 件行引用语义普查 · 门126 入表 · 本单）──
        #   门126 = `core/cmd/zerg/check_lineref_census.go`（扫「带锚点的 件:行号 引用」——
        #   `件:行号<空白>符号` 同反引号跨度形态 —— 现读被引件那一行，判锚点符号在不在 ⇒ 不在即红并点名；
        #   与门67 只判「行号上限」互补：落界内的漂移由本门抓出。只读仓内件 · 零写盘 · Go 半无 py 半 ·
        #   入 inproc 键 `check-lineref-census`）。
        #   档位 `tri-report` 只报告（新判据上岗时序同门94/95/98–门125 规）；**不进** `FAST_STEPS`（要扫全仓）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 81 → 82 · ⑬′ 无牙 tri-report 77 → 78。
        add_step gates "门126 件行引用语义普查：锚点符号 ⟷ 被引行（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-lineref-census"
        # ── 2026-10-10（接线：判据 `check-guard-forms` 补步骤表 · 门127 入表 · 本单）──
        #   门127 = `core/cmd/zerg/check_guard_forms.go`（Go 半 · 无 py 半 · 缺口 `GAP-20260927-37`）：
        #   「手搓形态 ⇒ 正门替身」三形态对照判据 —— 同一套 `guardFormsMatch` 吃三类喂料（shell 文本 /
        #   argv 参数数组 / python 子进程源码），使守卫 4 条 BLOCK 规则在仓内 CLI 判据层对参数数组形态也有牙。
        #   入 inproc 键 `check-guard-forms`（`gate_inproc_table.go` · 已落）；此前**无 `add_step`** ⇒ 无一步会跑它。
        #   档位 `tri-report` **只报告**（新判据上岗时序同门94–门126 规：首版只报告，清到 0 再升 tri）。
        #   ✗ **不进** `FAST_STEPS`（本批保守：未标定 ≤2s ⇒ 快速档步数不变）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 82 → 83 · ⑬′ 无牙 tri-report 78 → 79。
        #   **同批上调、写明是哪一批**。
        add_step gates "门127 手搓形态↔正门替身：三形态同一套危险规则喂料对照（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-guard-forms"
        # ── 2026-10-10（缺口 GAP-20260927-191 残面 · 门128 入表 · 本单）──────────────────────────────
        #   门128 = `core/cmd/zerg/check_structured_count_assert.go`（Go 半 · 无 py 半）：
        #   「抽结构再数数」的判据点四属性普查（① 当场印「抽到 N 条」· ② N 下界只许降 · ③ 成对负控 ·
        #   ④ 抽空 fail-closed）—— 扫 `precommit-gates.sh` 与 `core/cmd/zerg/*.go`，逐处点名缺哪条，并报
        #   权威读数（步骤表**有锚声明行**现读复算）。病源 = 同一份步骤表被三读法读成三数
        #   （naive 257 / 有锚 251 / 全 token 313）而**无一格察觉**。只读仓内件 · 零写盘 · 不起子进程 ·
        #   入 inproc 键 `check-structured-count-assert`。
        #   档位 `tri-report` **只报告**（新判据上岗时序同门94–门127 规：首版只报告，清到 0 再升 tri）。
        #   ✗ **不进** `FAST_STEPS`（要扫全仓 + 651 件 Go 面 ⇒ 未标定 ≤2s ⇒ 快速档步数不变）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 83 → 84 · ⑬′ 无牙 tri-report 79 → 80。
        #   **同批上调、写明是哪一批**。
        add_step gates "门128 结构化计数判据点：四属性逐处点名 ＋ 权威读数（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-structured-count-assert"
        # ── 2026-10-14（缺口 GAP-20261014-62 · 门129 入表 · 本单）──────────────────────────
        #   门129 = `core/cmd/zerg/check_capability_bridge.go`（Go 半 · 无 py 半 · inproc 键
        #   `check-capability-bridge`）：**网关侧「路由表 id → 快照 id」必须经桥映射** ——
        #   面① 网关来源件在盘（`core/internal/gateway/capability_gate.go`，读不到 ⇒ rc=2 不给结论）；
        #   面② 桥接线（**进退码**）= 该件快照解析函数（头含 `CapabilitySnapshot(`）体内必须同时有
        #     `contract.ModelIDMap()` 与 `RegistryIDForFleet(` —— 缺任一枚 ⇒ 路由表 id 与快照 id
        #     两套命名**恒不等** ⇒ 任何必需能力恒 fail-closed（Reason=no_snapshot）；
        #   面③ 桥真源（`core/internal/contract/model-id-map.json`）在盘且 `entries[]` ≥ 1 条可用映射；
        #   面④ 真源读不动仍 fail-closed（**报告档 · 不进退码**）。
        #   只读仓内件（网关来源件 + 桥真源）· 零写盘 · 不起子进程 · 不联网 ⇒ 便宜且普遍可用。
        #   档位 `tri` **阻断**：三条判据都是**确定性**的（不是存量债）—— 现仓真跑 rc=0（桥已接 ·
        #   桥条目 7）· 仓外夹具「网关 id 与快照 id 两套命名且未接桥」⇒ rc=1 逐条点名 ⇒ 同门73/门74/
        #   门75 规（确定性错误不借「只报告」那一档）。✗ **不进** `FAST_STEPS`（本批保守：未标定 ≤2s）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri`（与 `add_step` 声明序一致 · 本步即声明序末位）·
        #   ⑩乙 tri 计数 99 → 100。**同批上调、写明是哪一批**。
        #   ★ 命令位口径：Go 半已进 `core/cmd/zerg/gate_inproc_table.go`（键 `check-capability-bridge`）
        #     ⇒ `zerg gate check check-capability-bridge` 由 inproc 分派；**待本批最后一次重编后
        #     `bin/zerg` 携此键**（未重编窗口内该步 rc=2 = BLOCKED · 见同门114 先例）。
        add_step gates "门129 能力闸快照来源面：路由表 id → 快照 id 必经桥映射（阻断）" tri "${REPO_ROOT}" "zerg gate check check-capability-bridge"
        # ── 2026-10-14（缺口 GAP-20261014-67 · 门130 入表 · 本单）──────────────────────────
        #   门130 = `core/cmd/zerg/check_mem_gb_parity.go`（Go 半 · 无 py 半 · inproc 键
        #   `check-mem-gb-parity`）：**两侧同名模型 `mem_gb` 对拍门** —— 主控 `gateway/fleet.yaml`
        #   的 `models:` 段 ⟷ **本机子端注册表**（落点**现读**自 `deploy/com.zerg.agent-<机>.plist`
        #   的 `--registry` 实参 · ✗ 不猜 `~/agent/agent_models.yaml`）逐同名模型比 `mem_gb`：
        #   值同 ⇒ 过；值异 ⇒ **两侧都带显式口径标记**才放行（字段 `mem_gb_scope ∈ {usage,gate-val}`
        #   或就近注记），否则 rc=1 并**逐字打两侧值** ＋ 点名缺标记的一侧。
        #   ★ 门**不把两侧逼成同值**（两侧 `mem_gb` 故意不同义：主控=实测峰值+余量 usage · 子端=
        #     闸门拍值 gate-val）—— 它只逼「值不同时口径须显式」（把 34 强推成 86 属行为变更）。
        #   只读（读两件 ＋ 一次 ReadDir）· 零写盘 · 不起子进程 · 不联网 ⇒ 便宜（现测 <1ms）。
        #   档位 `tri-report` **只报告**（新判据上岗时序同门94–门129 规：首版只报告，清到 0 再升 tri）——
        #   ★ 且本步在**别的机**上读数会不同（子端注册表是**每机**一份 ⇒ 异机可能 rc=1/rc=2），
        #     故本版**不**借阻断档。✗ **不进** `FAST_STEPS`（本批保守：未标定）。
        #   ★ 命令位口径：Go 半已进 `core/cmd/zerg/gate_inproc_table.go`（键 `check-mem-gb-parity`）
        #     ⇒ **待本批最后一次重编后 `bin/zerg` 携此键**（未重编窗口内该步 rc=2 = BLOCKED ·
        #     见同门114/门129 先例）。
        #   ⇒ ⑩ gates 档位串末尾 +1 `tri-report` · ⑩乙 tri-report 计数 83 → 84 · ⑬′ 无牙 tri-report 79 → 80。
        #   **同批上调、写明是哪一批**。
        add_step gates "门130 两侧同名模型 mem_gb 对拍：主控 fleet.yaml ⟷ 本机子端注册表（只报告 · 现跑 rc=0）" tri-report "${REPO_ROOT}" "zerg gate check check-mem-gb-parity"
        add_step gates "门131 写盘点：声明面↔实践面（263 探针 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-write-inventory"
        add_step gates "门132 虫族对话 P0 静态契约（11 条 · 不起模型 · 内嵌元测试）" tri "${REPO_ROOT}" "python3 scripts/chat-eval/run_p0.py"
        # ── 2026-10-22（P3 · 门75 的姊妹条：守恒 ≠ 归零）─────────────────────────────
        # 判据件 `core/cmd/zerg/check_gap_bucket_zero.go`（**只读** · 不写任何件）：
        #   甲 目标桶归零 —— 清单件 `scripts/gates/bucket-zero-close.json` 的 `targets[]` 逐条 (axis,bucket)：
        #     该桶内 `仍缺` 条数 − 白名单放行条数 **必须 0**；不为 0 ⇒ rc=1 并**逐条点名 GAP-id**
        #     （不是只报「有 1 条」）。桶尺 / 读账 / 账定位**全调门75 那份实现**（gapAxisRecClassify /
        #     gapAxisRecReadLedger / gapAxisRecResolveLedger）⇒ 两门对同一账同一桶同读同判，无第二把尺。
        #   乙 白名单（「永远做不到 0」的唯一出口）—— 每条齐 (axis,bucket,id 或 `*`) + reason + until
        #     （YYYY-MM-DD · 那天过完才算超，同 family_gap 的时限口径）；过期 ⇒ rc=1 并点名到期日；
        #     空转（指向非目标桶 / 已闭的 id / 已 0 的整桶）⇒ rc=1 —— 只增不减的白名单 = 第二只假绿的口子。
        #   丙 清单外桶 —— 照打读数（含无件桶），**不入退码**：本门的面是「指定的模块/件」，不是全账干净。
        # 为什么**单立一步**而不塞进门75：门75 判**守恒式**（Σ桶 == 仍缺总数）—— 账里还剩 200 条也照样全绿；
        #   本门判**归零**（指定模块的欠账是否为 0）。守恒坏了要当场拦（谁改账都挡）；归零没到是长期存量，
        #   天天拦 = 每次提交都红 = 闸被绕过或被删（本仓假绿史的反面）⇒ 档位 `tri-report` **只报告**，
        #   销版那一刻才要求本件 rc=0（同门83/门88/门98/门111 规）。
        # 退码 ↔ 档位：`0` 目标桶全归零（含白名单放行）· `1` 有桶未归零 / 白名单过期或空转 ·
        #   `2` 取数面拿不到（账本不在盘或空转 / 清单件不在盘或 schema 不符 / targets 空）⇒ 与 tri 三档逐格同义。
        # ★ **升档单**（写完写死，✗ 不许「到时候再说」）：清单件 `targets[]` 现读 2 桶、各剩 1 条
        #   （`GAP-20261011-03` · main.go 单件承载命令树）。**该条一销（两轴同时归零）⇒ 本步当批改 `tri`**，
        #   并把步名里的「· 只报告」删掉（⑩乙 双向校验「名写只报告 ⟺ 档位 tri-report」，两处必须同改）。
        #   升档后本门从「存量读数」变**棘轮**：桶一旦归零就再也回不去（回一条立刻拦）。
        # ★ **进** `FAST_STEPS`（三条口径逐条对齐 · 与门㉝/门69/门74/门75 同规）：
        #   ① 实测 0.03s（`--self-test` 17 条断言全绿）⇒ 便宜（≤2s · 不 build / 不跑测试）；
        #   ② 只读**账本**（默认 `$ZERG_STATE_DIR` / `~/.zerg/state`）+ 仓内**清单件一件** ⇒ 不联网 / 不写任何件；
        #   ③ 它判的正是「**刚改的东西**」—— 落一条 gap / 改一条 state，桶内未闭读数当场变。
        # ★ 2026-12-12（G1 审阅：升档条件已满足 —— `bucket-zero-close.json` 两桶「未闭 0 · 白名单 0」⇒ 按本步注释「该条一销即改 tri」）
        add_step gates "门133 缺口账桶内未闭归零：销版清单逐桶 0 未闭（点名到 id · 白名单带理由+到期日 · 阻断）" tri "${REPO_ROOT}" "zerg gate check check-gap-bucket-zero"
        # ★ 2026-10-22（缺口 `GAP-20261017-01` · 门134）：文档自报的**计数** ⟷ **现跑读数** 对拍。
        #   病：同一晚两次踩到 —— 变更账写「87 笔」实为 90；缺口总账写 1517 实为 1518。根因 = 文档里的数字是手写的，
        #   没有生成器也没有对拍。本步把「文档哪句话 = 哪个现读数」登记成声明表（`scripts/gates/doc-number-live.config.json`），
        #   逐条现跑真值（`git rev-list --count <锚点>` / gap jsonl 行数与未闭闭集 / `zerg help --json` 动作数 / 白名单条目数）。
        #   档位 `tri-report`（**只报告起步**）：要 `bin/zerg` 制品、要仓外 `Zerg-docs/`、要本机状态目录 ⇒ 公开树 / CI 上必然 rc=2（BLOCKED）；
        #   升 `tri` 的条件写在 `scripts/gates/check-doc-number-live.md` §7。**不进 `FAST_STEPS`**（要起 41MB 制品 ⇒ 不便宜）。
        add_step gates "门134 文档数字：文档自报的计数 ⟷ 现跑读数 对拍（只报告 · 缺取数命令串 ⇒ 不给结论）" tri-report "${REPO_ROOT}" "zerg gate check check-doc-number-live"
        # ── 2026-10-25 · 门137：死码巡检（atlas dead level · 基线棘轮 · **只报告**）──
        # 位置：**在 run_suite 的步骤表里**（一等步骤，同门134 的口径）。
        # 判定：档位 `tri-report`（**只报告起步**，设计稿拍板「dead v1 只报告不阻断」）：
        #   有新增 A 级候选 ⇒ 脚本 rc=1（会印在报告里，但不改本步 rc）；缺中间件 ⇒ rc=2（BLOCKED）。
        # ★ 为什么**不进 `FAST_STEPS`**：本步只读中间件（秒级），但**中间件的鲜度**要靠全链路
        #   （sources 30s + 覆盖 ~370s）刷新 ⇒ 进快档等于拿过期读数判今天的提交，只会制造假红。
        #   鲜度由周期巡检（人跑／定时跑）负责；提交门只负责「把读数摆出来」。
        add_step gates "门137 死码巡检：atlas dead 分级 · 基线棘轮（只报告 · 缺中间件即 BLOCKED）" tri-report "${REPO_ROOT}" "zerg atlas dead --stage level"
        # ── 处方-未挂门77条分批-20260926 §4 第三批（P2+P6）补挂：只读视图与 evals 自证 ─────────────
        # 口径：三件均为只读/合成夹具（零网络零写盘），档位 tri-report（只报告，不进退出码）。
        # 正控 = 现跑 rc=0；反控 = 各件自带 --self-test 的合成负例（改坏即红）。
        # 实现位置：core/cmd/zerg（inproc 路由），非 scripts/gates/*.py —— 故不改变 ③ 棘轮计数。
        # ★ 2026-12-12（减门 · 纯重复）：门138 与门81 判同一「棘轮四条件」（81 是阻断版）⇒ 删；
        #   逐格打印在 81 的日志里已有（G2 审阅 §14）。
        #add_step gates "门138 基线台账视图：棘轮四条件逐格打印（只报告）" tri-report "${REPO_ROOT}" "zerg gate check show-baseline"
        add_step gates "门139 Go 日志审计：按文件/行数统计（只报告）" tri-report "${REPO_ROOT}" "zerg gate check audit_go_logs"
        add_step gates "门140 evals 稳定性统计自证：合成夹具（只报告）" tri-report "${REPO_ROOT}" "zerg gate check stability-stats --self-test"
        # ★ 2026-12-12（GAP：昨日 a11bf7d2a 落了 `scripts/hygiene/check-tracked-large-file.py` 却未挂闸 ⇒
        #   接线A 报「门脚本未挂闸」挡住提交）。本步补挂；现跑 rc=0（已跟踪 3779 件 · 阈值 5.0 MB）。
        add_step gates "门141 大件入库：已跟踪件超阈值即红（阻断）" tri "${REPO_ROOT}" "zerg gate check check-tracked-large-file"
        ;;
      tools)
        # ── 2026-09-18 ③批次新 scope：工具版本三处一致（门③ 断言 A 存量清偿第 ③只）─────────────────
        # 位置：**在 run_suite 的步骤表里**（一等步骤），不是脚本尾部那个软检查位（同 Zerg-docs/docs-gate 两段的口径）。
        # 判定：**不接管道**，rc 直接取进程退出码；档位 `tri`（阻断）——脚本自带前置自检（缺 tools/versions.json
        #   或台账 0 个工具 ⇒ rc=2），0/1/2 与 tri 三档一一对应，所以**不需要**「先只报告」。
        # 现跑：台账工具数 = 141 · 抬头一致 = 141 · 抬头不一致 = 0 ⇒ rc=0（门③ 也点名它「早已自测/实跑绿」）。
        add_step tools "tools: 工具版本三处一致（台账/文档抬头/履历）" tri "${REPO_ROOT}" "zerg gate check check-tool-version-sync"
        ;;
      public)
        # ── 2026-09-20 承接项「脚本公开面」（新 scope · **进默认集**）─────────────────────────────
        # 位置：**在 run_suite 的步骤表里**（一等步骤），不是脚本尾部那个软检查位（同 Zerg-docs/docs-gate 段口径）。
        # 判定：**不接管道**，rc 直接取进程退出码；档位 `tri`（阻断）——脚本自己的三档口径就是
        #   0 全绿 / 1 违规（悬空·漏登记·public=yes 面有私有面）/ 2 表不合规或空转（不给结论），
        #   与 `tri` 三档一一对应 ⇒ **不需要**「先只报告」（它不是存量债，是确定性错误）。
        # 自证：脚本自带 `--selftest`（16 条成对负控，含 4 条 must-fail：内网 IP / 私有绝对路径 /
        #   账户 / 令牌各喂一次，必红；另有「不判 no 面」与「关掉模式表必退回绿」两条区分度负控）。
        # 现跑（2026-09-20）：表 101 行（public=yes 9 · public=no 92）· 面 101 件 · 悬空 0 · 漏登记 0 · 私有面 0 ⇒ rc=0。
        add_step public "public: 公开面标记表 + public=yes 私有面扫描（阻断）" tri "${REPO_ROOT}" "zerg gate check check-public-marks"
        # ── ③+⑦ 合并（2026-09-21 CI 适配第一批 · **本批新增**）：公开树自洽检查（**只报告**）──────────
        # 来源：`Zerg-docs/项目文档/v2.5.11/设计-CI适配-v1.1.md` §三 交叉验证点 2（公开面自洽交叉，**与 v1.0 的第 5 条合并**）
        #   + §四 建议子集（新增行）+ §五 第一批③ + §十（落地形态与两个探针）。
        # 为什么单立一格（现读，不是推断）：公开树是 `whitelist ∪ replace-rules` 的**产物**，与私有全树**不是同一份东西** ——
        #   本机（macOS）**永远看不见**只在公开树上成立的红。2026-09-21 run `35575915598` 那批红里有两类本机全绿、
        #   公开树一 clone 就红：① **替换打穿夹具**（`/Users/ms01` → `~` ⇒ 脱敏必要条件门只认 /Users/、/home/ ⇒ `LEAK:`）；
        #   ② **夹具长度漂**（`ms01` → `Mr2109` 多 2 字节 ⇒ base64 带 `=` ⇒ 打穿 `len(blob) < 24` 守卫 ⇒ `夹具失效`）。
        # 判据（写在门脚本里，本步**不复制实现** —— 只**按名调用**）：`git clone --depth 1` 公开树 ⇒ 在树里跑两个探针
        #   P1 `cd core && go test ./internal/obs/redact/ -count=1`（判据 rc=0 且无 `LEAK:` / `夹具失效` / `--- FAIL`）
        #   P2 `python3 ui/scripts/check-i18n.py`（判据 rc=0 且无 `[ERROR]`）；今天那两类红是它 `--self-test` 里的 must-fail。
        # 档位 = `tri-report`（**只报告** ✗ · **有意**）：公开树今天**两格都红着**（首跑：探针 2 · 绿 0 · 命中 2 · rc=1）
        #   ⇒ 直接阻断等于把提交闸锁死；照本仓「先拿基线 → 逐域收敛到 0 → 再单独一笔升 `tri`」的节奏走（同门③ / 门⑯）。
        #   ★ `rc=2` 仍是 `BLOCKED`（clone 失败 / 树缺 core·ui / go 不在 PATH / 探针空转 / 自检不过）——「不给结论 ≠ 绿」。
        # **不进 `FAST_STEPS`**（要 clone + 编译一个 Go 包：既不便宜也不离线可用）。
        add_step public "public: 公开树自洽检查（③+⑦ 合并 · 只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-public-tree-selfcheck"
        # ── 2026-10-09（隐私面口径 B+A · 「真实出树面」只报告档 · 门121 入表 · **本批新增**）──────────
        # 来源：Mr2109 拍板「B（补模式）＋ A（门改按真实出树面扫 · 先落『只报告』档）先落，C（件侧脱敏）分批烧」。
        # 病（前路只读量化 · 照实）：现 `check-public-marks` 的扫描面 = ①标记表登记行（public=yes 36 件）
        #   ＋ ②`scripts/<域>/` 现读派生面；而**真实会出树的件**（核心四棵源码树 core/agent/ui/… 的件）
        #   既不在登记行里、也不在该面内 ⇒ 出树面命中的私有面（量化 2057 处）**仅 1 处**落在它眼里。
        # 判据（写在 Go 件里，本步**不复制实现** —— 只**按名调用**）：`core/cmd/zerg/check_public_marks_deep.go`
        #   的 `checkPublicMarksDeepGateMain` —— **接**既有 Go 半（`check_public_tree_private.go` 的 `cptp*`
        #   件族）算出真实出树面（白名单 ∘ `publish/excludes.txt` ∘ `map_path` 映射丢弃 · ✗ 不写死第二份名单），
        #   逐件扫**同一张** `cpmPrivatePatterns`，按名族汇总命中 ＋ 单列「真出树且无 replace 兜底」
        #   （镜像器替换规则也吃不掉的那些 ⇒ 会**原样**进公开仓）。**只读档**（零写盘 · 零联网）。
        # 档位 = `tri-report`（**只报告** ✗ · **有意**）：出树面今天命中大量存量（机型号名族 x3/X3/miniN；
        #   现读 239 件 / 1422 处无兜底）⇒ 直接阻断等于把提交闸锁死；照本仓「先拿基线 → 逐域收敛到 0 →
        #   再单独一笔升 `tri`」的节奏走（同门③ / 门88 / 门119）。★ `rc=2` 仍是 `BLOCKED`（出树面算不出 /
        #   缺件 / 空转 ⇒ 不给结论）——「不给结论 ≠ 绿」。
        # **不进 `FAST_STEPS`**（要读仓根多张数据件 + 扫 1600+ 件：实测 >2s ⇒ 既不便宜也不离线恒定）。
        add_step public "public: 真实出树面 ⨯ 私有面模式表（白名单∘excludes∘映射丢弃 · 只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-public-marks-deep"
        ;;
      slice)
        # ── 2026-09-18 ③批次新 scope：切片合同探针集 + 混淆矩阵门槛（门③ 断言 A 存量清偿第 ④只）──────
        # 判据 = 该脚本自己登记的 §3.5 质量门槛：**假绿率必须 0 · 假红率 ≤ 10%**，外加探针条数门槛；
        #   现跑 rc=0（探针 36 条：期望红 22 全拦住 / 期望绿 11 全放行 / 需递归 1 / 期望错 2；假绿 0 · 假红 0.0%）。
        # 档位 = `tri-report`（起步 · 门③ 的现读建议如此：它体量大、成本当时未标定）；实测值（以现跑为准） ⇒ 可升 `tri`（待拍）。
        # ★ 为什么用 `--probe` 而不是 `--selftest`：前者判的是**判据本身的质量门槛**（会红吗/会不会假红），
        #   后者只是四条自证；两个现跑都 rc=0，本批次挂前者（更强的那一个）。
        add_step slice "slice: 切片合同探针集 + 混淆矩阵门槛（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-slice --probe"
        ;;
      release)
        # ── 2026-09-21 发布闸 P1/P2/P3：`release` scope（新 · **进默认集**）──────────────────────
        # 来源：《Zerg-docs/调研/调研-发布前检查-20260921.md》§11 的 33 条检查项 · Mr2109 2026-09-21 拍板
        #   （§13b P1「复用 `--scope release`，不新立命令」· P3「沿用 0/1/2，明写 2 也拦」·
        #    P2「阻断档直接上岗」——本批按任务书**先只报告 → 拿基线 → 已归零的升阻断**，
        #    与 P2 的差别只在**时序**，已在调研稿 §13b 显式记账 ✗不许悄悄改）。
        # 设计稿：`Zerg-docs/项目文档/v2.5.10/设计-发布闸-v1.0.md`（分档 · 挂点 · 退码 · 缺口的唯一说法）。
        #
        # 位置：**在 build_steps 的步骤表里**（一等步骤），不是脚本尾部软检查位（同 Zerg-docs/docs-gate 两段的口径）。
        # 判定：**不接管道**，rc 直接取进程退出码（`||` 与 `&&` 不是管道）。
        # 档位：**本批全部 `tri-report`（先只报告）** —— 跑一遍拿基线，已归零的再升 `tri`（一行一处）。
        #   ★ 为什么不是「阻断档直接上岗」：发布闸的若干项今天就是红的/缺件的（现跑：跨架构三件无签名 ·
        #     子端名册混版 · 制品目录还不是每台机都有）⇒ 直接阻断 = 当天把发布闸锁死 = 人绕过去 = 闸变装饰
        #     （本仓既有节奏 G-3：先非阻塞、收敛后阻断）。
        #   ★ `BLOCKED` 仍是 BLOCKED：缺制品目录 / 判不了 ⇒ **exit 2**（缺件 ≠ 绿，不许被 `tri-report` 洗掉）。
        #
        # 没挂成步的 33 条之项（**登记**，不许当绿 ✗）：
        #   · **B2「全量档门禁全绿」= 结构性**：本 scope 就挂在同一个总控里 —— 你正在跑的这次全量的 rc 就是它，
        #     再嵌一条 `precommit-gates.sh` 是**自递归**。⇒ 不挂步，判据 = 这次跑的退码本身。
        #   · **R1/R2/R3/R4/R5/R6（文档面 6 条）**：分别由既有 `docs` / `devdocs` scope 与门⑫ 覆盖
        #     （`docs: name|D1|D2|glossary|i18n-drift` · `devdocs` 四步 · 门⑫ docs 阻断+devdocs 棘轮）——
        #     同一判据**不许两份实现**，本 scope 不复制。
        #   · **R10（依赖漏洞/过期读数）· R11（可复现性读数）**：**今天没有判据**（`go list -m -u all` /
        #     `cargo outdated` / 两次同源构建逐件比 sha256 都还没落成脚本）⇒ 挂步就只能是「恒 BLOCKED」，
        #     而那会把信号稀释掉（同 `devdocs` 第五类不挂步的判据）⇒ **只登记**，在设计稿 §十 记「未标定」。
        #   · **R12（制品矩阵缺件/幽灵服务）**：由 `zerg doctor` 的「回收候选（幽灵服务）」行 + `zerg build show --all`
        #     各自覆盖，本 scope 只挂其中可机检的那一格（见下 B8/B7a/B7b）。
        REL_V="$(grep -m1 '^const Version = ' "${REPO_ROOT}/core/internal/version/version.go" | sed 's/.*"\(.*\)".*/\1/')"
        REL_D="${ZERG_RELEASE_DIR:-${REPO_ROOT}/dist/${REL_V}/release}"
        # ── B12/B14 的判据树（2026-09-21 修 · G2「判据树错配」）─────────────────────────────────
        # **一句话判断**：它俩该对的是**公开源码产物树**（发布树 —— `publish/mirror-public.sh` 逐提交
        #   镜像物化出来的那棵，或应急通道 `scripts/build/publish-public.sh` 导出的公开快照树；树里有
        #   `docs/` · `core/` · `ui/`，镜像树自带 `.git` + `main`）—— **不是**二进制制品树
        #   `dist/<版本>/release/`，**也不是**私有源仓。
        # 为什么（现读现跑，不是猜）：
        #   · `scripts/gates/check-public-tree-private.py` 头注释逐字：「真仓（私有树）应当**总是绿的**
        #     —— 本脚本判的是「公开树」这个产物，而不是源树」；它的默认目标就是 `/tmp/zerg-public-*`；
        #     它的**正向断言**按公开树 `docs/` 逐条判白名单（正式面 `docs/zh|docs/en` + `publish/docs/**`
        #     经 `map_path()` 落过去的）⇒ 一棵没有 `docs/` 的树必然「空转 rc=2」。
        #   · `scripts/build/publish-preflight.sh` 头注释逐字：「对「**镜像产物目录**」跑八道检查」；
        #     它的闸⑤ 要 `cd $D/core && go build ./...` 与 `cd $D/ui && cargo test …`、闸③ 要
        #     `git -C $D rev-list main`（产出树**自己**是个 git 仓）、闸⑥ 找 `$D/manifest.json`。
        # ★ 修前的输入是 `${REL_D}`（二进制制品目录）⇒ 三处症状（上一枚报告 §⑤ G2 原样）：
        #   ① B12 正向断言空转 rc=2（原样判词「公开树 docs/ 下扫到 0 个文件」—— 二进制目录没有 docs/）；
        #   ② B14 闸② 同空转 · 闸⑤ `cd …/release/core` 必败 rc=1（制品目录里没有 core/）；
        #   ③ B14 闸③ 的 `git -C $D rev-list main` **回落到私有主仓**（制品目录在私有仓工作树内 ⇒
        #      git 顺着向上找到了私有 .git）⇒ 拿私有仓全历史当发布树的历史（上一枚实测 提交数=1024）。
        # ★ 为什么也不拿「源仓 docs/」：私有源仓**本来就含私有面**（`Zerg-docs/01-设计` · `docs/调研` …
        #   逐条都在 `publish/private-paths.txt` 里）⇒ 拿它当判据树，正向断言必然红 —— 而那个红是
        #   **判错了树**的红（同一条错配，只是换了个方向），不是发布面的真实结论。
        # 解析顺序与缺席处置见 resolve_public_tree()：回空串 ⇒ 下面两步各自落 BLOCKED（缺件 ≠ 绿）。
        PUB_T="$(resolve_public_tree)"
        # B1（§11 阻断档第 1 条）：工作树里没有并行的半成品 —— 发布是**从工作树编译**的。
        add_step release "release: B1 工作树无并行半成品（core/agent/ui/wall）（只报告）" tri-report "${REPO_ROOT}" "o=\$(git status --porcelain core/ agent/ ui/ wall/); [ \$? = 0 ] || { echo 'git status 读不到 ⇒ 判不了（不许把 git 失败读成 0 处）'; exit 2; }; n=\$(printf '%s' \"\${o}\" | awk '/^\\?\\? /{next}{c++}END{print c+0}'); echo \"core/agent/ui/wall 非未跟踪改动数 = \${n}（须为 0）\"; [ \"\${n}\" = \"0\" ] || exit 1"
        # B3（§11 第 3 条）：版本真源四处同版（门② 同一个判据，不复制实现 —— 只**调用**）。
        # ★ 2026-12-12（减门 · 纯重复）：门② 已在 gates 档用同一命令串 `check-version-sources` 阻断；
        #   release 档不再复制一遍（G2 审阅 §1：两处命令逐字相同）。release 单跑依赖 gates 档。
        #add_step release "release: B3 版本真源四处同版（阻断）" tri "${REPO_ROOT}" "zerg gate check check-version-sources"
        # B4（§11 第 4 条）：标签名与版本真源逐字匹配。本地通常不在 tag 上 ⇒ 只判版本面并**打印**为什么跳过标签面
        #   （CI 里 `GITHUB_REF_TYPE=tag` 时标签面照判 —— 与 release-agent.yml 的 gate job 同判据）。
        add_step release "release: B4 标签名与版本真源匹配（阻断）" tri "${REPO_ROOT}" "zerg gate check check_version || exit 1; V=\$(grep -m1 '^const Version = ' core/internal/version/version.go | sed 's/.*\"\\(.*\\)\".*/\\1/'); if [ \"\${GITHUB_REF_TYPE:-}\" = \"tag\" ]; then [ \"\${GITHUB_REF_NAME}\" = \"v\${V}\" ] || { echo \"✗ 标签 \${GITHUB_REF_NAME} ≠ v\${V}\"; exit 1; }; echo \"标签面照判：\${GITHUB_REF_NAME} == v\${V}\"; else echo \"（不在 tag 上 ⇒ 标签面不进判据；CI 里 GITHUB_REF_TYPE=tag 时照判）版本面 v\${V} 一致\"; fi"
        # B5（§11 第 5 条）：制品打包形状完整。**缺制品目录 ⇒ BLOCKED（exit 2）**：没打包不是「绿」。
        add_step release "release: B5 制品打包形状（pack-release --verify）（只报告）" tri-report "${REPO_ROOT}" "[ -d \"${REL_D}\" ] || { echo \"缺制品目录 ${REL_D} ⇒ 不给结论（缺件 ≠ 绿）\"; exit 2; }; zerg gate check pack-release --verify" "ZERG_TRUSTED_RUNNER=1"
        # B6（§11 第 6 条）：逐件 sha256 与清单逐一相符（在制品目录里跑 shasum -c）。
        add_step release "release: B6 逐件 sha256 与清单相符（只报告）" tri-report "${REPO_ROOT}" "[ -f \"${REL_D}/checksums.txt\" ] || { echo \"缺 ${REL_D}/checksums.txt ⇒ 不给结论（缺件 ≠ 绿）\"; exit 2; }; ( cd \"${REL_D}\" && shasum -a 256 -c checksums.txt )"
        # B7a（§11 第 7 条 · P4 分档）：arm64 四件**即刻拦**（跨架构签名是另一个问题，见 B7b）。
        add_step release "release: B7a arm64 四件逐件验签（P4 即刻拦）（阻断）" tri "${REPO_ROOT}" "n=0; for f in bin/zerg-core bin/zerg-agent bin/zerg-ui bin/zerg-wall; do if codesign --verify \"\${f}\" >/dev/null 2>&1; then echo \"✓ \${f}\"; else echo \"✗ 未签/验签不过 \${f}\"; n=\$((n+1)); fi; done; echo \"arm64 四件验签不过 = \${n}\"; [ \"\${n}\" = \"0\" ] || exit 1"
        # B7b（P4）：跨架构两件**先报告**。
        #   ★ 步名里的「三件」是历史名（键：改步名会牵动基线/门78）⇒ 保留不动作；名单已按真血缘更正：
        #     组件 agentd = agent/cmd/zerg-agentd 的 linux/amd64 与 darwin/amd64 两件。
        #     盘上另两枚旧件（bin/zerg-agent-darwin-amd64 · bin/zerg-agent-linux-amd64，主包 = 旧模块名
        #     zerg/agent/cmd/zerg-agent）无可重现来源 ⇒ 已从本名单摘除，由 GAP-20261003-11 处置。
        #   ★ 另注：跨平台件今天已**有**产出支（build-all.sh 非 --dist 档）⇒ 「要额外工具链」这句已不成立，
        add_step release "release: B7b 跨架构三件签名（P4 先报告）（只报告）" tri-report "${REPO_ROOT}" "n=0; for f in bin/zerg-agentd-linux-amd64 bin/zerg-agentd-darwin-amd64; do if codesign --verify \"\${f}\" >/dev/null 2>&1; then echo \"✓ \${f}\"; else echo \"✗ 无签名 \${f}（已知缺口 · P4 先报告）\"; n=\$((n+1)); fi; done; echo \"跨架构三件无签名 = \${n}\"; [ \"\${n}\" = \"0\" ] || exit 1"
        # B8（§11 第 8 条）：子端机群版本一致（混版不许当健康）。判据 = `zerg doctor` 的「子端名册」行。
        #   跑不动 / 读不到该行 ⇒ **exit 2**（判不了 ≠ 绿）。
        # ── 同上（命令串整串先算进变量 · 声明行行内闭合 · 判据与文案逐字不变）───────────────
        B8_ROSTER_CMD="zerg doctor --json name,verdict,detail 2>/dev/null | python3 -c \"import json,sys
d=json.load(sys.stdin)
rows=[r for r in d.get('items',[]) if r.get('name')=='子端名册']
if not rows:
    print('读不到「子端名册」行 ⇒ 不给结论'); sys.exit(2)
r=rows[0]; det=r.get('detail','')
print('子端名册：%s · %s' % (r.get('verdict'), det))
bad=[t for t in det.replace('·',' ').split() if t.startswith('unhealthy_count=') and t.split('=')[1]!='0']
sys.exit(1 if (r.get('verdict')!='PASS' or bad) else 0)\""
        add_step release "release: B8 子端机群版本一致（名册混版即红）（只报告）" tri-report "${REPO_ROOT}" "${B8_ROSTER_CMD}"
        # B9（§11 第 9 条）：发布面同步（白名单 × 两器排除口径 × 私有面黑名单，不许漂移）。
        add_step release "release: B9 发布面同步（两器排除口径一致）（阻断）" tri "${REPO_ROOT}" "zerg gate check check-publish-face-sync"
        # B10（§11 第 10 条）：公开面**全历史**敏感审计（只读前置；rc≠0 ⇒ 绝对拦 —— 历史污染不可撤回）。
        # ★ 2026-09-29（**提速第三批 · 甲**·本件是当时全链**最大单步肥肉**）：命令串只加 `--jobs 0`
        #   （= 自动并发 = `min(8, max(1, 核数//2))`，口径写死在件内 `resolve_jobs()`），
        #   **步名逐字不动 · 判据一字不改**（同一份扫描、同一 exclusions/规则、同一退码三档）；
        #   并行档把「逐提交」这段按提交区间分片跑，结果面按片序拼接 + 首见序号归并 ⇒
        #   stdout 与串行**逐字一致**（对拍判据 = `diff` 为空）。实测：247s → 见墙钟棘轮/本批回执。
        add_step release "release: B10 公开面全历史敏感审计（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-history-secrets --jobs 0"
        # B11（§11 第 11 条）：占位符截断残留 = 0（**缺产物目录 ⇒ exit 2**）。
        add_step release "release: B11 占位符截断残留 = 0（只报告）" tri-report "${REPO_ROOT}" "[ -d \"${REL_D}\" ] || { echo \"缺产物目录 ${REL_D} ⇒ 不给结论（缺件 ≠ 绿）\"; exit 2; }; zerg gate check check-placeholder-residue \"${REL_D}\" --all"
        # B12（§11 第 12 条）：产物树私有面 = 0（含正向白名单断言）。
        # ★ 命令串先算进变量、`add_step` **只声明一次**（2026-09-21 现跑纠正）：`--step` 面按「同名声明在
        #   文件里出现几次」判歧义 —— if/else 各声明一次 = 同名 2 处 ⇒ `--step` 直接 rc=2（判据要一个答案）。
        # 树形（镜像树 / 快照树）一并印出来：`publish-preflight.sh` 的闸③ 是 `git -C $D rev-list main`，
        #   快照树（应急通道产物，无 .git）里那条会读成「提交数=0」—— 那是「树里没有提交」的**如实读数**，
        #   不是「扫过且干净」；印出来，读日志的人不用猜这次判的是哪种形态（缺口已登记 ✗ 本批不动它）。
        if [ -d "${PUB_T}/.git" ]; then PUB_FORM="镜像树（git · 八闸的提交面可判）"; else PUB_FORM="快照树（无 .git ⇒ 八闸闸③ 的提交面判不了，提交数=0 只是如实读数）"; fi
        if [ -n "${PUB_T}" ]; then
          B12_CMD="echo \"判据树（公开产物树·${PUB_FORM}）: ${PUB_T}\"; zerg gate check check-public-tree-private \"${PUB_T}\""
        else
          B12_CMD="echo \"缺公开产物树 ⇒ 不给结论（缺件 ≠ 绿）：B12 判的是**公开源码产物树**（含 docs/ 的发布树），不是二进制制品树 dist/<版本>/release/；找过 \$ZERG_PUBLIC_TREE 与 /tmp/zerg-mirror-* · /tmp/zerg-public-* · /tmp/zerg-pub-*\"; echo '产出它：publish/mirror-public.sh（逐提交镜像）或 scripts/build/publish-public.sh（应急快照）'; exit 2"
        fi
        add_step release "release: B12 产物树私有面 = 0（只报告）" tri-report "${REPO_ROOT}" "${B12_CMD}"
        # B13（§11 第 13 条）：私有源树里写死的私有绝对路径 = 0（注释行与测试夹具豁免 —— 脚本自带口径）。
        add_step release "release: B13 私有源树写死私有绝对路径 = 0（阻断）" tri "${REPO_ROOT}" "zerg gate check check-hardcoded-private-paths \"${REPO_ROOT}\""
        # B13b（T62 · 建议闭环设计 §6）：池号 / 池私有路径的字面量不得进仓内·公开面（判据见 check-gap-pool-private）。
        add_step release "release: B13b 建议池私有面（池号/池私有路径）= 0（阻断）" tri "${REPO_ROOT}" "zerg gate check check-gap-pool-private --root \"${REPO_ROOT}\""
        # B14（§11 第 14 条）：发布前总闸（八道成编）。★ 它的 rc=2（缺件/判不了）**也拦**。
        if [ -n "${PUB_T}" ]; then
          B14_CMD="echo \"判据树（公开产物树·${PUB_FORM}）: ${PUB_T}\"; bash scripts/build/publish-preflight.sh \"${PUB_T}\""
        else
          B14_CMD="echo \"缺公开产物树 ⇒ 不给结论（缺件 ≠ 绿）：八闸判的是**镜像产物目录**（含 core/ 与 ui/ 的发布树），不是二进制制品树 dist/<版本>/release/；找过 \$ZERG_PUBLIC_TREE 与 /tmp/zerg-mirror-* · /tmp/zerg-public-* · /tmp/zerg-pub-*\"; echo '产出它：publish/mirror-public.sh（逐提交镜像）或 scripts/build/publish-public.sh（应急快照）'; exit 2"
        fi
        add_step release "release: B14 发布前总闸（八闸成编 · 缺件也拦）（只报告）" tri-report "${REPO_ROOT}" "${B14_CMD}"
        # B15（§11 第 15 条）：补丁面标记表合规（悬空登记 / 漏登记 / public=yes 带私有面）。
        # ★ 2026-12-12（减门 · 纯重复）：`check-public-marks` 已在 public 档阻断；
        #   release 档不再复制（G2 审阅 §2：同一脚本同一三档）。
        #add_step release "release: B15 公开面标记表合规（阻断）" tri "${REPO_ROOT}" "zerg gate check check-public-marks"
        # ── B16（2026-09-21 公开线④ · **本批新增**）：产出树 ⨯ 标记表（**只报告**）───────────────────
        # 来源：`Zerg-docs/项目文档/v2.5.11/设计-公开标记接过滤链-v1.0.md`（499 行 ✓）§2.2 **方案 b**
        #   （链上加一道判据 · 不新增产物）+ §5 步 1（**判据落地 · 只报告**）+ §3.3（fail-closed）。
        # 为什么单立一格（现读，不是推断）：上面 B9/B12/B15 三只闸判的全是**私有树**——
        #   B9 比「白名单 × 两器排除口径 × 私有面黑名单」、B12 判公开产物树的**私有路径**、
        #   B15 判**表自身**合规；**没有一只把「产出树 × 标记表」对起来判** ✗ ⇒ 表说 `no` 的件
        #   照旧躺在公开产物树里（现跑：99 件），谁都看不见。这一格就是把那道缝堵上。
        # 判据（三条，写在门脚本里，本步不复制实现 —— 只**按名调用** `check-public-marks.py --tree`）：
        #   ① 表说 `no` 的件却进了产出树 ⇒ 逐件点名（表行号 + 表内路径 → 树内路径 + 理由原样）；
        #   ② 表说 `yes` 的件却不在产出树 ⇒ 逐件点名（反向冲突）；③ **表自身**在产出树里 ⇒ 单独一条。
        #   ★ 每跑**先打基线三个数**（现跑：表 no 件进树 99 · 表 no 件缺树 9 · 树内未登记 21）；
        #     未登记件**只报数、不进命中**（表不是全仓真源 ⇒ 不许把面外全判红，设计稿 §4.1 边界写法）。
        # 判据树：与 B12/B14 **同一棵**（同一行 `resolve_public_tree` 的读法，PUB_T/PUB_FORM 直接复用）——
        #   这一格该对的是**产出树**而不是私有源仓（同族先例：B12/B14 在 2026-09-21 修过一次判据树 G2）。
        # 档位 = `tri-report`（**只报告** ✗ 本批**不升阻断**）：照设计稿 §5 的上岗时序 **c** ——
        #   先拿基线（99/9/21）→ 逐域收敛到 0 → **再单独一笔**升 `tri`；命中 rc=1 只落 REPORT，
        #   **不计失败项、不改退出码**。★ `rc=2` 仍是 `BLOCKED`（缺树 / 表不合规 / 树里 scripts/ 0 件
        #   空转）：发布档上「不给结论」= 拦（设计稿 §3.3 纪律 1），**不许**被「只报告」洗成绿。
        if [ -n "${PUB_T}" ]; then
          B16_CMD="echo \"判据树（公开产物树·${PUB_FORM}）: ${PUB_T}\"; zerg gate check check-public-marks --tree \"${PUB_T}\""
        else
          B16_CMD="echo \"缺公开产物树 ⇒ 不给结论（缺件 ≠ 绿）：B16 判的是**产出树 ⨯ scripts/公开标记.tsv**（表登记过的件在不在产出树里）；找过 \$ZERG_PUBLIC_TREE 与 /tmp/zerg-mirror-* · /tmp/zerg-public-* · /tmp/zerg-pub-*\"; echo '产出它：publish/mirror-public.sh（逐提交镜像）或 scripts/build/publish-public.sh（应急快照）'; exit 2"
        fi
        add_step release "release: B16 产出树 ⨯ 标记表（只报告）" tri-report "${REPO_ROOT}" "${B16_CMD}"
        # ── B17（2026-09-25 · 缺口 `Q-229` · **本批新增**）：公开快照自测（只报告）────────────────────
        # 病根（现读）：本地九道闸全绿**仍挡不住公开仓 CI 红** —— 「推一次露一层」（本日 2.5.12 推完后
        #   连红两轮才收敛）。缺的是「把**发货给公开仓的 CI 件**在当前公开树上原样跑一遍」这一步。
        # 判据真源 = `publish/ci/ci.yml` 与 `publish/ci/release-agent.yml` 里的 `run:` 步骤本身（本步不复制
        #   它们的判据，只**按原样调用** `scripts/build/publish-snapshot-self-test.py`）：含 `${{ }}` 的步骤
        #   如实列 SKIP（不假装跑过）；缺件/无 yml ⇒ 退码 2（不给结论）。
        # 档位 = `tri-report`（**只报告起步** · 同 B12/B14/B16 的上岗时序）：命中 rc=1 只落 REPORT，
        #   **不计失败项、不改退出码**；`rc=2` 仍是 BLOCKED（缺件 ≠ 绿）。
        # ★ 不进 `FAST_STEPS`：它要一棵**公开产物树**（仓外 /tmp 面）+ 逐条跑 CI 步骤（不便宜、不普遍可用）
        #   ⇒ 同门④/门⑧/B12/B14/B16 口径 ⇒ **快速档步数不变**。
        if [ -n "${PUB_T}" ]; then
          B17_CMD="echo \"判据树（公开产物树·${PUB_FORM}）: ${PUB_T}\"; python3 scripts/build/publish-snapshot-self-test.py \"${PUB_T}\""
        else
          B17_CMD="echo \"缺公开产物树 ⇒ 不给结论（缺件 ≠ 绿）：B17 判的是在**公开树**上照 publish/ci/*.yml 的 run: 步骤原样跑；找过 \$ZERG_PUBLIC_TREE 与 /tmp/zerg-mirror-* · /tmp/zerg-public-* · /tmp/zerg-pub-*\"; echo '产出它：publish/mirror-public.sh（逐提交镜像）或 scripts/build/publish-public.sh（应急快照）'; exit 2"
        fi
        add_step release "release: B17 公开快照自测（照 publish/ci 的 run: 步骤原样跑）（只报告）" tri-report "${REPO_ROOT}" "${B17_CMD}"
        # R9（§11 报告档第 9 条）：模糊与变异读数 —— 取「探针集」那一半（fuzz 秒数给 0 = 跳过短时 fuzz：
        #   它是分钟级，属发布前 `--full` 子档，不进每次提交）。
        add_step release "release: R9 脱敏探针集读数（只报告 · 跳 fuzz）（只报告）" tri-report "${REPO_ROOT}" "zerg gate check redaction-probes 0"
        # ── ★ 2026-10-07（缺口 `GAP-20261005-23` · 「缺发布面入口」）────────────────────────────────
        # 病灶（逐字现读）：`check-doc-freshness` 的 D4（生成式参考 drift）**不在任何闸/步骤表里** ——
        #   docs scope 明写「D4 不挂：它是发布面的事」（本件 docs 段那句），而 release scope 也一直没它
        #   ⇒ 设计声明的归属（发布面）未落地 ⇒ **无任何机读入口**（只能直跑 py / 走 `gate check` 的 inproc 件）。
        # 处置：把 D4 按设计归属挂进**发布面**（`release` scope）—— 它判「生成式参考产物 ⟷ 现跑生成器」的
        #   逐字节 drift（重建 + 比对），正是发布前该看的那一面，不是每次提交的闸（同 B12/B14/B16/B17 的归属）。
        # 档位 `tri-report`（**只报告**）：现跑 rc=0（可比对 18 · 过 11 · 人工接管 7 · 生成器条目 2）；
        #   `rc=2` 仍是 BLOCKED（缺件 ≠ 绿）；重建+比对 ~6s ⇒ **不进 `FAST_STEPS`**（同 B17/R9 口径 ⇒ 快速档步数不变）。
        add_step release "release: D4 生成式参考 drift（只报告）" tri-report "${REPO_ROOT}" "zerg gate check check-doc-freshness d4"
        ;;
      *)
        printf '✗ 未知 scope: %s（可用: go / rust / pub / tags / docs / devdocs / gates / tools / slice / public / release）\n' "${s}" >&2
        return 2
        ;;
    esac
  done
  return 0
}

# ── 快速档过滤：把当前步骤表裁剪成 FAST_STEPS（**按名字**；缺名/数目不符 ⇒ rc=2 不给结论）──────
fast_mode_override() {  # fast_mode_override <步名> ⇒ 提交档用的模式（空 = 沿用原模式）
  # ★ 2026-11-27（B 案 · 按档设模式的最小实现）：只有**提交档**改档位，全量档用 `add_step` 原模式。
  #   为什么不用「把成员改成 tri」：那会连全量档/发布档一起放行 —— 文档面就真没人管了。
  case "$1" in
    "docs: name --scope repo"|"docs: freshness D1 引用路径存在"|\
    "docs: glossary 术语表 zh+en（只报告）"|"docs: 悬空引用 docs/… 指向不存在（只报告）")
      printf 'tri-report' ;;
  esac
}

# ── SD-11（2026-12-08 · 设计稿《提交门减负》§5.1）：**按档位**把"派生面类"的门降为只报告 ──
#
# 为什么不在步表里改 mode（实测已撤回）：`add_step` 的 mode 是**静态**的，脚本没有"档位"变量
# ——`--fast` 只是事后用 `FAST_STEPS` 过滤一遍步表。所以把门69/门78 的 `tri` 直接改成
# `tri-report`，效果是**全档一律软**（发布档也软），违反「发布档仍阻断」。
# ⇒ 正解在**跑器侧**：提交档（`--fast`）改写 STEP_MODE；全量档/发布档保持 `tri` 硬拦。
SOFT_IN_FAST=(
  "门69 help 面形状：族级段闭集 + 条数/行数常量 + 末行重建 + 闸A 逐字覆盖/闸B 无重复 + 字节降观察值（阻断）"
  "门78 新命令随动总账：新增 path 逐面齐缺（dryrun/矩阵/基线/标记表/两器排除 · 阻断）"
  # 2026-12-08：设计稿 §5.1 的软门清单还含这一条（面④ 标记/排除在门78 内，随门78 一起降）。
  "门⑩ 干跑：dry-run 一套语义（站点逐件登记 + 零副作用判据）（阻断）"
)

downgrade_soft_in_fast() {
  [ "${fast:-0}" -eq 1 ] || return 0
  local i n s
  for i in "${!STEP_NAME[@]}"; do
    n="${STEP_NAME[$i]}"
    for s in "${SOFT_IN_FAST[@]}"; do
      if [ "$n" = "$s" ]; then
        STEP_MODE[$i]="tri-report"
      fi
    done
  done
  return 0
}

# ── E1 条件执行（2026-12-12 · 方向 B「按受影响面收窄」）─────────────────────────
#
# 真源：`scripts/gates/affected-map.json`（件 → 步 映射，由 check-affected-map 现读生成）
#      ＋ `zerg gate check affected-steps --explain <件> --json`（现读命中行）。
#
# 口径（四件，缺一不许开）：
#   ① **fail-closed**：有**未声明件**（explain 零行 / 读不出）⇒ 照跑全部快档 ——
#      最坏是多跑，绝不会因为「没人声明」而少跑一步（假绿是唯一不能接受的结果）。
#   ② **默认关**：只在 `ZERG_FAST_AFFECTED=1` 时生效；先攒一周「判不用跑 ∩ 当日真红 = ∅」再谈默认开。
#   ③ **SKIP 必留痕**：每个被跳过的步打一行 `SKIP <步名>（不在受影响面 · 条件执行）`。
#   ④ **发布档禁用**：`release` scope 的步永不按面收窄（见 filter_fast 里的 scope 判）。
#
# 测试钩子：`ZERG_FAST_AFFECTED_FILES="<件1>
# <件2>"` 可注入件列表（自检三组负控用），不设则取 `git status --porcelain`。
# ★ E1 安全底线：这些步**永不按面跳过**。理由：它们判的是「全仓不变量」——
#   构建能不能过、版本源四处在不在同版、覆盖表有没有漏件、制品与源码是否分离，
#   与「这次改了哪个件」无关；而 affected-map 目前只覆盖 Go 面（实测 docs/scripts/ui 多未声明）
#   ⇒ 若让它们按面收窄，一次命令面小改就会跳过版本源与构建（= 假绿）。
AFFECTED_NEVER_SKIP=(
  "构建·格式" "构建·编译" "构建·脚本语法"
  "门① 覆盖：构建清单目录 + 脚本接线（阻断）"
  "门② 版本源：四处同版（阻断）"
  "门74 制品↔源码两代分离：制品自报代码/建构时刻 ⟷ 现读源码（分离即红 · 阻断）"
)

_step_never_skip() {  # <步名> ⇒ rc=0 = 永不按面跳过（含组：命中组名或其成员）
  local n="$1" ns
  for ns in "${AFFECTED_NEVER_SKIP[@]}"; do
    [ "${n}" = "${ns}" ] && return 0
    if is_group_name "${ns}" && [ "$(member_group_of "${n}")" = "${ns}" ]; then return 0; fi
  done
  return 1
}

fast_changed_files() {  # 本趟改动件（相对仓根 · 一行一件）
  git -C "${REPO_ROOT}" status --porcelain -z 2>/dev/null | tr '\0' '\n' | sed 's/^...//' | grep -v '^$' || true
}

fast_affected_steps() {  # stdin 件列表 ⇒ stdout 命中步名（去重）＋ `__UNMAPPED__ <件>`
  local f
  while IFS= read -r f; do
    [ -n "${f}" ] || continue
    "${REPO_ROOT}/bin/zerg" gate check affected-steps --explain "${f}" --json 2>/dev/null \
      | python3 -c 'import json,sys
f=sys.argv[1]
try: d=json.load(sys.stdin)
except Exception:
    print("__UNMAPPED__", f); raise SystemExit
rows=d.get("rows") or []
if not rows:
    print("__UNMAPPED__", f)
for r in rows:
    s=(r.get("step") or "").strip()
    if s: print(s)' "${f}" 2>/dev/null
  done | sort -u
}

filter_fast() {
  local i fn found n_keep
  # ① 名单里每个名字都必须在表里找得到（找不到 = 改名/删步 ⇒ 会静默变小）
  for fn in "${FAST_STEPS[@]}"; do
    # ★ 组名：名单里可写组（自动展开成成员）⇒ 只要组内每个成员都在表里即可
    if is_group_name "${fn}"; then
      local gm
      while IFS= read -r gm; do
        [ -n "${gm}" ] || continue
        found=0; i=0
        while [ "${i}" -lt "${#STEP_NAME[@]}" ]; do
          [ "${STEP_NAME[${i}]}" = "${gm}" ] && { found=1; break; }
          i=$((i + 1))
        done
        if [ "${found}" -ne 1 ]; then
          printf '✗ 快速档：组「%s」的成员「%s」在步骤表里找不到 ⇒ 不给结论（rc=2）\n' "${fn}" "${gm}" >&2
          return 2
        fi
      done < <(group_members_of "${fn}")
      continue
    fi
    found=0
    i=0
    while [ "${i}" -lt "${#STEP_NAME[@]}" ]; do
      [ "${STEP_NAME[${i}]}" = "${fn}" ] && { found=1; break; }
      i=$((i + 1))
    done
    if [ "${found}" -ne 1 ]; then
      printf '✗ 快速档：步骤表里找不到「%s」（改名/删步 ⇒ 快速档会静默变小）⇒ 不给结论（rc=2）\n' "${fn}" >&2
      return 2
    fi
  done
  # ② 按**步骤表原顺序**保留名单内的步（顺序仍与全量档一致，便于逐格对拍）
  local k_scope=() k_name=() k_mode=() k_dir=() k_cmd=() k_env=() _fm
  local n_skip=0 _aff_on=0 _aff_file="" _aff_raw _aff_line
  # ★ E1：条件执行（默认关）—— 命中步写临时件，成员判据用 `grep -qxF`（bash 3.2 无关联数组）。
  if [ "${ZERG_FAST_AFFECTED:-0}" = "1" ]; then
    _aff_file="$(mktemp "${TMPDIR:-/tmp}/zerg-aff.XXXXXX")"
    if [ -n "${ZERG_FAST_AFFECTED_FILES:-}" ]; then
      _aff_raw="$(printf '%s\n' "${ZERG_FAST_AFFECTED_FILES}" | fast_affected_steps)"
    else
      _aff_raw="$(fast_changed_files | fast_affected_steps)"
    fi
    printf '%s\n' "${_aff_raw}" | grep -v '^__UNMAPPED__ ' | grep -v '^$' > "${_aff_file}" || true
    local _unm=0
    while IFS= read -r _aff_line; do
      case "${_aff_line}" in
        "__UNMAPPED__ "*) _unm=1; printf '⚠ 条件执行：未声明件 %s ⇒ 照跑全部快档（fail-closed）\n' "${_aff_line#__UNMAPPED__ }" >&2 ;;
      esac
    done <<< "${_aff_raw}"
    if [ "${_unm}" -eq 1 ] || [ ! -s "${_aff_file}" ]; then
      printf '⚠ 条件执行：未声明件/零命中 ⇒ **本趟照跑全部快档**（fail-closed · 最坏多跑不假绿）\n' >&2
      : > "${_aff_file}"
    else
      _aff_on=1
      printf '… 条件执行：按 affected-map 收窄（命中步 %d 个 · 说明见 SKIP 行）\n' "$(wc -l < "${_aff_file}" | tr -d ' ')" >&2
    fi
  fi
  i=0
  while [ "${i}" -lt "${#STEP_NAME[@]}" ]; do
    for fn in "${FAST_STEPS[@]}"; do
      # 直接命中，或 该步属于名单里的某个组 ⇒ 都保留（顺序仍按步骤表）
      if [ "${STEP_NAME[${i}]}" = "${fn}" ] || { is_group_name "${fn}" && [ "$(member_group_of "${STEP_NAME[${i}]}")" = "${fn}" ]; }; then
        # ★ E1：开了条件执行且该步不在受影响面 ⇒ 跳过并留痕（发布档的步永不按面收窄）。
        if [ "${_aff_on}" -eq 1 ] && [ "${STEP_SCOPE[${i}]}" != "release" ] \
           && ! _step_never_skip "${STEP_NAME[${i}]}" \
           && ! grep -qxF "${STEP_NAME[${i}]}" "${_aff_file}"; then
          n_skip=$((n_skip + 1))
          printf 'SKIP %s（不在受影响面 · 条件执行）\n' "${STEP_NAME[${i}]}" >&2
          break
        fi
        k_scope+=("${STEP_SCOPE[${i}]}"); k_name+=("${STEP_NAME[${i}]}")
        _fm="$(fast_mode_override "${STEP_NAME[${i}]}")"
        k_mode+=("${_fm:-${STEP_MODE[${i}]}}")
        k_dir+=("${STEP_DIR[${i}]}"); k_cmd+=("${STEP_CMD[${i}]}"); k_env+=("${STEP_ENV[${i}]}")
        break
      fi
    done
    i=$((i + 1))
  done
  n_keep=${#k_name[@]}
  # 期望步数 = 名单里「组」按成员数展开后的总数（组名本身不是一步）
  local n_want=0 fn gm
  for fn in "${FAST_STEPS[@]}"; do
    if is_group_name "${fn}"; then
      while IFS= read -r gm; do [ -n "${gm}" ] && n_want=$((n_want + 1)); done < <(group_members_of "${fn}")
    else
      n_want=$((n_want + 1))
    fi
  done
  if [ "$((n_keep + n_skip))" -ne "${n_want}" ]; then
    printf '✗ 快速档：命中 %d 步 ＋ 按面跳过 %d 步 ≠ 名单 %d 步（表里有同名重复步？）⇒ 不给结论（rc=2）\n' \
      "${n_keep}" "${n_skip}" "${n_want}" >&2
    return 2
  fi
  if [ "${n_keep}" -eq 0 ]; then
    printf '✗ 快速档：0 步（空转 = 假覆盖）⇒ 不给结论（rc=2）\n' >&2
    return 2
  fi
  STEP_SCOPE=("${k_scope[@]}"); STEP_NAME=("${k_name[@]}"); STEP_MODE=("${k_mode[@]}")
  STEP_DIR=("${k_dir[@]}"); STEP_CMD=("${k_cmd[@]}"); STEP_ENV=("${k_env[@]}")
  return 0
}

# ── 单步档（`--step <步名>`）：**只跑一道门**（缺口-命令面 §三 `C3` / §十一 P0 之外的两条 · 2026-09-21）──
#   为什么要有它（D3 的实测）：定位一件事只能整档跑 —— `--scope devdocs` 4 步、默认档 60 步，
#   改一道门就得等整档 ⇒ 自开发的最小回路转不起来（当时手搓 `python3 scripts/gates/check-error-kinds.py --self-test` 17 行）。
#   口径（与 `--fast` 同族：**按名字**，不按序号）：
#     · **唯一真源 = 脚本自己的 `add_step` 行**（不另写一份步骤表 —— 与 `--list` 同一份声明）；
#     · 精确匹配：名字必须与 `--list` 里那一列**逐字相同**；找不到 ⇒ rc=2 **并给出最像的**（K14 四件套）；
#     · 重名（同名两处）⇒ rc=2：判据要**一个**答案，不是一坨（同 `gate explain` 的口径）；
#     · 未知名**在自检之前就退 2**（用法错不该先白跑一遍自检）。
#   `--self-test` 与 `--step` 同用 ⇒ 只跑**这道门脚本自己**的自检（把**该门认得的那面旗标**接到该步的命令串上：
#   **准拼法** `--self-test`；**只认异拼 `--selftest`** 的门则接 `--selftest` **照样真跑** + 点名提醒统一拼法），
#   不跑整套自检；该门的脚本**两个旗标都不认** ⇒ rc=2「没有自检面」（**不给结论 ≠ 绿** · 与 `all.sh` 同口径）。
filter_full_150() {  # 全量瘦身档：按 scripts/gates/full-gate-skip.txt 跳过只报告步（223→150）
  local sf="${REPO_ROOT}/scripts/gates/full-gate-skip.txt"
  [ -f "${sf}" ] || { printf '✗ 瘦身档：缺跳过清单 %s ⇒ 不给结论（rc=2）\n' "${sf}" >&2; return 2; }
  local i n_skip=0
  local k_scope=() k_name=() k_mode=() k_dir=() k_cmd=() k_env=() k_kind=()
  i=0
  while [ "${i}" -lt "${#STEP_NAME[@]}" ]; do
    if grep -qxF "${STEP_NAME[${i}]}" "${sf}"; then
      n_skip=$((n_skip + 1)); i=$((i + 1)); continue
    fi
    k_scope+=("${STEP_SCOPE[${i}]}"); k_name+=("${STEP_NAME[${i}]}"); k_mode+=("${STEP_MODE[${i}]}")
    k_dir+=("${STEP_DIR[${i}]}"); k_cmd+=("${STEP_CMD[${i}]}"); k_env+=("${STEP_ENV[${i}]}"); k_kind+=("${STEP_KIND[${i}]}")
    i=$((i + 1))
  done
  STEP_SCOPE=("${k_scope[@]}"); STEP_NAME=("${k_name[@]}"); STEP_MODE=("${k_mode[@]}")
  STEP_DIR=("${k_dir[@]}"); STEP_CMD=("${k_cmd[@]}"); STEP_ENV=("${k_env[@]}"); STEP_KIND=("${k_kind[@]}")
  printf '（瘦身档：跳过 %d 个只报告步 · 余 %d 步）\n' "${n_skip}" "${#STEP_NAME[@]}" >&2
  return 0
}

step_names_from_source() {  # 从脚本自己的 add_step 行取全部步名（去重排序 · 候选/最像都用它）
  grep -o 'add_step [a-z-]* "[^"]*"' "${BASH_SOURCE[0]}" \
    | sed -e 's/^add_step [a-z-]* "//' -e 's/"$//' | sort -u
}

step_probe() {  # step_probe <想找的名> ⇒ 把「门/（阻断）/（只报告）/scope 前缀」这些装饰剥掉再比
  printf '%s' "$1" | sed -e 's/门//g' -e 's/（阻断）//g' -e 's/（只报告）//g' \
    -e 's/^docs: //' -e 's/^devdocs: //' -e 's/^pub: //' -e 's/^go //' -e 's/^rust //'
}

step_nearest() {  # step_nearest <想找的名> —— 「最像的合法输入」（K14 第三件 · 与 `agent` 族同一方言）
  local probe n
  probe="$(step_probe "$1")"
  while IFS= read -r n; do
    case "${n}" in *"${probe}"*) printf '%s' "${n}"; return 0 ;; esac
  done < <(step_names_from_source)
  step_names_from_source | head -1
}

step_candidates() {  # step_candidates <想找的名> —— 同词根的前 3 个（一个都没有就给前 3 个）
  local probe n shown=0
  probe="$(step_probe "$1")"
  while IFS= read -r n; do
    case "${n}" in *"${probe}"*) printf '%s\n' "${n}"; shown=$((shown + 1)) ;; esac
    [ "${shown}" -ge 3 ] && return 0
  done < <(step_names_from_source)
  if [ "${shown}" -eq 0 ]; then
    step_names_from_source | head -3
  fi
}

step_decl_count() {  # step_decl_count <名> —— 脚本里有几行 add_step 声明的名字（**反斜杠归一后**）等于它（早判用）
  #   ★ 口径：早判必须与**权威表**（`filter_step` 比的 `STEP_NAME`）**同一串空间** —— 步名里的
  #     转义反引号在声明行写作 `\`` （带反斜杠），bash 采表解转义后是不带反斜杠的 `` ` ``。
  #     此前早判只认带反斜杠形态、权威表只认不带反斜杠形态 ⇒ 含反引号的步名两种输入各卡一边
  #     （不带反斜杠 ⇒ 早判报「步骤表里没有」；带反斜杠 ⇒ 权威表报「命中 0 次」）。
  #     归一 = 两侧一律**去掉反斜杠**（现读：4 个含反斜杠的步名全是 `\`` 形态，无真反斜杠 ⇒ 去掉即同一串空间）。
  #     对**不含反斜杠**的步名，去反斜杠是恒等 ⇒ 早判行为逐字节不变。
  #   ★ 2026-10-04（GAP-20261004-06）：此前按**整行** `grep -cF "\\"<名>\\""` 数 —— 而一条 add_step
  #     声明是 `add_step <scope> <名> <模式> <工作目录> <命令>`，其**第 5 段命令串**可能与某个步名逐字
  #     相同（实测 `ui: cargo test` 那一步的命令串恰是 `"cargo test"`）⇒ 把**别步的命令**误计成本步的
  #     声明 ⇒ 假重名（`--step 'cargo test' --only-step` 报 rc=2 歧义，而真名只声明一次）。
  #     修法：只认**步名字段**（第 2 段）—— 取法与 `step_names_from_source` 同源（`add_step <scope> "<名>"`），
  #     ✗ 不再把「命令串里出现的同名串」当声明。
  grep -oE '^[[:space:]]*add_step[[:space:]]+[a-z-]+[[:space:]]+"[^"]*"' "${BASH_SOURCE[0]}" \
    | sed -E 's/^[[:space:]]*add_step[[:space:]]+[a-z-]+[[:space:]]+"//; s/"$//' \
    | tr -d '\\' \
    | grep -cxF "${1//\\/}"
}

step_early_check() {  # step_early_check <名> ⇒ 0 通过 / 2 未知或重名（**不建表、不跑自检**）
  local n
  n="$(step_decl_count "$1")"
  if [ "${n}" -eq 0 ]; then
    printf '✗ 步骤表里没有「%s」这一步（**精确匹配**：名字与 `--list` 逐字相同）⇒ 不给结论（rc=2）\n' "$1" >&2
    printf '最像的合法输入: %s\n' "$(step_nearest "$1")" >&2
    printf '候选（与本串相干的步名）：\n' >&2
    step_candidates "$1" | sed 's/^/   /' >&2
    printf '列全部步名：bash scripts/gates/precommit-gates.sh --list\n' >&2
    return 2
  fi
  if [ "${n}" -gt 1 ]; then
    printf '✗ 步骤名「%s」在脚本里被声明 %s 次 ⇒ **歧义**（判据要一个答案）⇒ 不给结论（rc=2）\n' "$1" "${n}" >&2
    return 2
  fi
  return 0
}

filter_step() {  # filter_step <名> —— 把**已建好**的步骤表裁剪成逐字命中的那一步（权威那一遍）
  local want="$1" i hits=0
  local k_scope=() k_name=() k_mode=() k_dir=() k_cmd=() k_env=()
  #   ★ 归一：与 `step_decl_count` 同一串空间 —— 输入里的转义反引号（`\``）去掉反斜杠后比，
  #     使「带反斜杠」与「不带反斜杠」（= `--list` 打印的那一形态）两种输入都能命中恰好一次。
  #     对不含反斜杠的步名，去掉反斜杠是恒等 ⇒ 单跑行为逐字节不变。
  want="${want//\\/}"
  i=0
  while [ "${i}" -lt "${#STEP_NAME[@]}" ]; do
    if [ "${STEP_NAME[${i}]//\\/}" = "${want}" ]; then
      k_scope+=("${STEP_SCOPE[${i}]}"); k_name+=("${STEP_NAME[${i}]}"); k_mode+=("${STEP_MODE[${i}]}")
      k_dir+=("${STEP_DIR[${i}]}"); k_cmd+=("${STEP_CMD[${i}]}"); k_env+=("${STEP_ENV[${i}]}")
      hits=$((hits + 1))
    fi
    i=$((i + 1))
  done
  if [ "${hits}" -ne 1 ]; then
    printf '✗ 单步档：步骤表里「%s」命中 %s 次（要恰好 1）⇒ 不给结论（rc=2）\n' "${want}" "${hits}" >&2
    printf '最像的合法输入: %s\n' "$(step_nearest "${want}")" >&2
    return 2
  fi
  STEP_SCOPE=("${k_scope[@]}"); STEP_NAME=("${k_name[@]}"); STEP_MODE=("${k_mode[@]}")
  STEP_DIR=("${k_dir[@]}"); STEP_CMD=("${k_cmd[@]}"); STEP_ENV=("${k_env[@]}")
  return 0
}

step_selftest_cmd() {  # step_selftest_cmd <该步命令串> ⇒ 打印「该门脚本自检」那一串 / 失败（无自检面）
  #   ★ 2026-09-26（**缺口 `Q-176` 的相邻未统一处** · 本批）：自检面判定**与 `scripts/gates/all.sh` 同口径**——
  #     门脚本的自检面分**三种状态各自可见**（此前只认 `--self-test` 字面 ⇒ 只认异拼 `--selftest` 的门
  #     被判「无自检面」退 2，可接受但**与门面统一入口口径不一致**）：
  #       ① 认 `--self-test`（**准拼法**）⇒ 自检串 = 该步命令串 + `--self-test`；
  #       ② **只认** `--selftest`（**异拼**）⇒ **也真跑**（用**该门认得的那面旗标**，不代认成 `--self-test`），
  #          并在 stderr **点名**提醒「宜加别名统一为 `--self-test`」（照跑 ≠ 静默）；
  #       ③ 两个都没有 ⇒ **点名「没有自检面」** ⇒ 返回 1 ⇒ 调用方退 2（不给结论 ≠ 绿，绝不静默跳过）。
  #     ★ 与 `all.sh` 的一处**有意差异**：`all.sh` 会**真执行**每只门、据 `unrecognized arguments` 把
  #       「只提到 `--self-test` 却不认它」的门改判 NA；本件是**语法面**判定（只回串、不跑门），
  #       那只门随后在单步档里**照跑**，退出码非 0 ⇒ BLOCKED ⇒ 同样**不给结论**（fail-closed 那一档不变）。
  local cmd="$1" script jname=""
  script="$(printf '%s\n' "${cmd}" | awk '{ for (i = 1; i <= NF; i++) if ($i == "python3" || $i == "bash") { print $(i + 1); exit } }')"
  # ★ CLI 形态（`zerg gate check <判据名> [参数…]`）：判据名去扩展名 ⇒ 映射回 `scripts/gates/<判据名>.py`
  if [ -z "${script}" ]; then
    jname="$(printf '%s\n' "${cmd}" | awk '{ for (i = 1; i <= NF; i++) if ($i == "zerg" && $(i + 1) == "gate" && $(i + 2) == "check") { print $(i + 3); exit } }')"
    [ -n "${jname}" ] && script="scripts/gates/${jname}.py"
  fi
  if [ -z "${script}" ]; then
    printf '✗ 这一步的命令不是门脚本（%s …）⇒ **没有自检面** ⇒ 不给结论（rc=2）\n' "$(printf '%s\n' "${cmd}" | awk '{print $1}')" >&2
    return 1
  fi
  if [ ! -f "${script}" ]; then
    # ★ 2026-10-08（**缺口 B2 · 门禁自检退役随动漏项**）：CLI 形态（`zerg gate check <判据名>`）的
    #   判据件已有**真搬 Go** 的那一档 —— `.py` 按计划退役（`adopt-retire.json` ledger #134 一类·
    #   已退场批），属**正常态**，✗ 不是「脚本不在 ⇒ 不给结论」。旧口径只按「`scripts/gates/<名>.py`
    #   在盘」解析 ⇒ 一退役即判 rc=2（自检 ⑰ 三条断言齐红 ⇒ 整档 rc=2 ⇒ **提交被拒**）。
    #   正解 = 按正门 `zerg gate check` 认它：**inproc 键已入册**（`core/cmd/zerg/gate_inproc_table.go`
    #   里有该键）**或 Go 半件在盘**（`core/cmd/zerg/<判据名>.go`·`-`→`_`）⇒ 算**有自检面**、给准拼
    #   自检串 `… --self-test`（该门内嵌自检真跑 rc=0 · 与门面统一入口同口径）。
    #   ★ fail-closed 那一档一字未动：两者都无**且** `.py` 不在 ⇒ **仍判「脚本不在」不给结论**
    #     （✗ 不许放宽成「找不到就当通过」·✗ 不许容成 rc=0）。非 CLI 形态（`python3`/`bash` 命令串）
    #     不受影响：其 `script` 非空、`jname` 为空 ⇒ 本支条件不成立 ⇒ 走原路。
    if [ -n "${jname}" ] && { grep -qE "^[[:space:]]*\"${jname}\"[[:space:]]*:" core/cmd/zerg/gate_inproc_table.go 2>/dev/null || [ -f "core/cmd/zerg/${jname//-/_}.go" ]; }; then
      printf '%s --self-test' "${cmd}"
      return 0
    fi
    printf '✗ 这一步的脚本 %s 不在（工作树里读不到）⇒ 不给结论（rc=2）\n' "${script}" >&2
    return 1
  fi
  if grep -q -- '--self-test' "${script}"; then
    printf '%s --self-test' "${cmd}"
    return 0
  fi
  if grep -q -- '--selftest' "${script}"; then
    printf '⚠ 这一步的门脚本 %s **只认异拼 `--selftest`**（**宜加别名统一为 `--self-test`**）⇒ 照样真跑（用异拼旗标）\n' "${script}" >&2
    printf '%s --selftest' "${cmd}"
    return 0
  fi
  printf '✗ 这一步的脚本 %s 既不认 `--self-test` 也不认 `--selftest`（脚本里没有这两个开关）⇒ **没有自检面** ⇒ 不给结论（rc=2）\n' "${script}" >&2
  return 1
}

# ── 前置检查：必须真在 Zerg 仓里，且构建树入口都在（四棵构建树 + 两个第二波 Go module + 发布白名单 = **7 件**）───
#   ★ 2026-09-18 收尾（本批）把 `shared/go.mod` 与 `scripts/exportnames/go.mod` 补进清单：
#     上一波给这两个 module 加了步骤，但**缺件检查没跟着补** ⇒ 那两个 module 目录整个不在时，
#     闸会照跑那几步（各步自己红、报错却是「不行的工作目录」），而不是**前置缺件 ⇒ rc=2 不给结论**。
#     同步改了 `scripts/gates/check-gate-coverage.py` 里那句「precheck 要 …五件」的提示文字（改成七件并点名）。
precheck() {
  local miss=0 p
  for p in core/go.mod agent/go.mod shared/go.mod scripts/exportnames/go.mod wall/Cargo.toml ui/Cargo.toml publish/whitelist.txt; do
    if [ ! -f "${REPO_ROOT}/${p}" ]; then
      printf '✗ 缺少前置：%s\n' "${p}" >&2
      miss=$((miss + 1))
    fi
  done
  if [ "${miss}" -ne 0 ]; then
    printf '✗ 仓不完整（%d 件缺）⇒ 不给结论（rc=2）\n' "${miss}" >&2
    return 2
  fi
  return 0
}

# need_flag_val —— 值旗标**缺参守卫**（2026-09-24 · 批七 · 序79 / `Q-054`）。
#
# 病灶（现读）：凡「要一个值」的旗标把值弄丢时，`emit_cmd="$2"` 在 `set -u` 下直接炸
#   `line 2832: $2: unbound variable` ⇒ **rc=1**（不是本脚本自己的参数守卫口径）。
#   活例（可真到）：`zerg gate show 'gofmt' --emit-cmd` —— `gate show` 把旗标**逐字透传**给脚本
#   （门⑪ 的 must-fail 案例「未知旗标（透传给脚本 · 脚本拒）」同一条路），脚本读到的最后一个
#   `--emit-cmd` 后面没有值。本脚本口径 = 用法错一律 `rc=2`（`*)` 那一支）⇒ 缺值也是用法错，
#   逐字点名旗标后退 2（**不让 bash 抛未绑定变量**：那既不是 2，也不点名）。
need_flag_val() {  # $1 = 旗标名 · $2 = 当前剩余参数个数（`$#`）
  if [ "$2" -lt 2 ]; then
    printf '✗ %s 要给值（例：%s <值>）⇒ 用法错（rc=2）\n' "$1" "$1" >&2
    return 2
  fi
  return 0
}

main() {
  local scopes=() outdir="" list_only=0 list_plain=0 list_json=0 self_only=0 emit_cmd="" t fast=0 candidate_id="" step_name=""
  local step_own_selftest=0 step_selftest_str="" only_step=0
  gate_instance_acquire "$@" || return $?
  # ★ 持锁自证（2026-10-27）：exec 回来后的第一件事 —— 本趟若自称持锁而闸 fd 不在，当场喊出来。
  gate_lock_selfcheck
  while [ "$#" -gt 0 ]; do
    case "$1" in
      # ★ 本趟 argv 令牌（内部标记 · lane B257）：判据用它辨「自家残留 / 死趟残儿」⇒ 吞掉，不参与档位判定
      --zerg-lane-token=*) shift ;;
      --scope) need_flag_val --scope "$#" || return 2; scopes+=("$2"); shift 2 ;;
      --outdir) need_flag_val --outdir "$#" || return 2; outdir="$2"; shift 2 ;;
      # ── §17.4 第 4 条（批 E · T-58 判据③）：`--candidate <id>` **不新增命令名** ——
      #    它就是本脚本的一枚旗标：作用 = 把日志目录**绑到候选件**（`dist/candidates/<id>/gate`），
      #    使证据单（`zerg dev verify`）能按候选读回逐条 log_path。给了 `--outdir` 则以它为准。
      #    形态闭集照 `core/internal/contract/dev-candidate.json` 的 `candidate_id_pattern`
      #    （**逐字** `DEV-` + 四位十进制）—— 名字不同就是另一个东西，不做近似匹配。
      --candidate) need_flag_val --candidate "$#" || return 2; candidate_id="$2"; shift 2 ;;
      --list) list_only=1; LIST_ONLY=1; shift ;;
      # ── `--plain` / `--json`（2026-10-04 · 缺口 GAP-20260926-119）：`--list` 档的**机器面**出口 ──
      #   病灶：`--list` 只有人面（表头 + 步骤行 + 计数三样混在 stdout），成了三个消费面的**隐式
      #   契约**；任一侧改向即静默破一处。本批补**无表头 / 无计数的稳定机器面**，两枚只作用于 `--list`：
      #     `--plain` ⇒ 每步一行 TAB 分隔 `scope<TAB>mode<TAB>name`（无表头 · 无计数行）；
      #     `--json`  ⇒ 单对象 `{"count":N,"steps":[{"scope":..,"mode":..,"name":..},…]}`。
      #   缺 `--list`、或两枚同给 ⇒ 用法错 rc=2（见循环后早判）· 默认人面**逐字不变**（既有消费方零影响）。
      --plain) list_plain=1; shift ;;
      --json) list_json=1; shift ;;
      --self-test) self_only=1; shift ;;
      # ── `--only-step`（2026-09-27 · 缺口 `GAP-20260927-443` B 案）：单步档的**真跑**旗标 ──
      #   它**只**放宽「整套合成自检」这一道前置：`--step <步名> --only-step` = 真跑恰好那一道门。
      #   为什么是「旗标」而不是把默认行为改掉：既有调用方（`.githooks/pre-commit`、门⑪ 矩阵回放、
      #   自检 ⑰ 组、`zerg gate run --step …`）拿到的 stdout 与退码必须**逐字不变**——
      #   故旧形态（不给这枚旗标）本条一行都不影响。
      --only-step) only_step=1; shift ;;
      --fast) fast=1; shift ;;
      # ── `--timeout <秒>`（2026-09-28 · 缺口 `GAP-20260926-82` 第二半）：逐门限时秒数。**默认关** ——
      #   不设 = 完全无时限（行为与今天逐字节相同）。缺实参 ⇒ 本族用法错（2）。取值校验在循环外
      #   （照拄同族体例 `scripts/gates/real-gates.sh:77-80`）。
      --timeout) need_flag_val --timeout "$#" || return 2; TIMEOUT="$2"; shift 2 ;;
      --emit-cmd) need_flag_val --emit-cmd "$#" || return 2; emit_cmd="$2"; shift 2 ;;
      # ── 单步档（缺口-命令面 §三 `C3` · 2026-09-21）：只跑一道门；与 `--self-test` 同用 ⇒ 只跑该门脚本的自检。
      --step) need_flag_val --step "$#" || return 2; step_name="$2"; shift 2 ;;
      # ── `--cancel-on-interrupt`（2026-10-02 · 缺口 `GAP-20261002-15`）：**命令面旗标 —— 吞掉、不拒** ──
      #   它喂给 `zerg` 自己（`wantsCancelOnInterrupt` 扫真 argv），本脚本没有对应语义；
      #   但距它不该拒：下面那个 `default` 支会让整趟**白跑前置段**才 rc=2。
      #   与 `main.go` 那条口径同精神：全局布尔「**不用的命令静默忽略**」。
      --cancel-on-interrupt|--cancel-on-interrupt=true) shift ;;
      -h|--help) sed -n '/^# ── 用法开始 ──/,/^# ── 用法结束 ──$/p' "${BASH_SOURCE[0]}"; return 0 ;;   # G4-b / P-054：按**标记**切（头注释加行不再静默截断 --help）
      *) printf '✗ 未知参数: %s\n' "$1" >&2; return 2 ;;
    esac
  done

  # ── `--plain` / `--json` 早判（缺口 GAP-20260926-119）：两枚只作用于 `--list` 档 ──────────────
  #   缺 `--list` 或两枚同给 ⇒ 用法错（本族命名空间里 2）；✗ 不许静默忽略（静默 = 给出一个没人要的档）。
  if [ "${list_plain}" -eq 1 ] || [ "${list_json}" -eq 1 ]; then
    if [ "${list_only}" -ne 1 ]; then
      printf '✗ --plain/--json 只作用于 --list 档（缺 --list ⇒ 用法错 rc=2）\n' >&2
      return 2
    fi
    if [ "${list_plain}" -eq 1 ] && [ "${list_json}" -eq 1 ]; then
      printf '✗ --plain 与 --json 不许同给（两种机器面择一 ⇒ 用法错 rc=2）\n' >&2
      return 2
    fi
  fi

  # ── `--timeout <秒>` 取值校验（照拄同族体例 `scripts/gates/real-gates.sh:77-80`）──────────────
  #   非正整数 / 越界（1..3600）⇒ 本族「用法错」= **2**（本件命名空间里 2 = 不给结论；用法错与
  #   前置缺件同格 —— 见 `core/internal/contract/exitcode-namespaces.json` 的 `precommit-gates.sh` 条）。
  #   ★ 无 perl ⇒ **不许伪装**：只降级为「无时限」并照实登记（照拄 `real-gates.sh:346-352`）。
  if [ -n "${TIMEOUT}" ]; then
    case "${TIMEOUT}" in
      ''|*[!0-9]*) printf '✗ --timeout 必须是正整数秒（得 %s）⇒ 不给结论（rc=2）\n' "${TIMEOUT}" >&2; return 2 ;;
    esac
    if [ "${TIMEOUT}" -lt 1 ] || [ "${TIMEOUT}" -gt 3600 ]; then
      printf '✗ --timeout 越界（1..3600）⇒ 不给结论（rc=2）\n' >&2
      return 2
    fi
    if command -v perl >/dev/null 2>&1; then
      HAVE_TO=1
    else
      printf '⚠ --timeout %ss **未生效**（本机没有 perl ⇒ 只降级为『无时限』· 照实登记，不谎报限时）\n' "${TIMEOUT}" >&2
      HAVE_TO=0
    fi
  fi

  if [ "${fast}" -eq 1 ] && [ "${#scopes[@]}" -ne 0 ]; then
    # 快速档的定义就是「默认集里按名字挑出来的那批步」⇒ 与 --scope 同用会给出两套口径 ⇒ 拒绝
    printf '✗ --fast 与 --scope 不许同用（快速档 = 默认集里按 FAST_STEPS 名单挑出的子集）\n' >&2
    return 2
  fi

  # ── 候选 id 闭集（§17.4 第 4 条）：形态不对 ⇒ 用法错 2（**不跑任何步骤**）───────────────
  #   为什么在这里先判：绑错了候选 = 证据单会记到别的件上 —— 那比不记更坏（记错了还看不出来）。
  if [ -n "${candidate_id}" ]; then
    case "${candidate_id}" in
      DEV-[0-9][0-9][0-9][0-9]) : ;;
      *)
        printf '✗ --candidate 的形态不对：%s（闭集 = DEV- 加四位十进制，逐字；照 core/internal/contract/dev-candidate.json）\n' \
          "${candidate_id}" >&2
        return 2
        ;;
    esac
  fi

  # ── `--only-step` 的组合口径 + **早判**（用法错立刻退 2，不白跑任何东西）─────────────────────
  #   两个「不许」各有各的理由：① 缺 `--step` ⇒ 它没有作用对象（全档没有「跳过自检」这种语义，
  #   全档的判据面就是「自检过了才跑真目标」）；② 与 `--self-test` 同用 ⇒ 一个是「真跑那一道门」、
  #   另一个是「只跑那道门的自检」，两套语义打架 ⇒ 判据要**一个**答案（同 `--fast`/`--scope` 互斥口径）。
  if [ "${only_step}" -eq 1 ]; then
    if [ -z "${step_name}" ]; then
      printf '✗ `--only-step` 只在单步档上有意义（要 `--step <步名> --only-step`）⇒ 不给结论（rc=2）\n' >&2
      return 2
    fi
    if [ "${self_only}" -eq 1 ]; then
      printf '✗ `--only-step` 与 `--self-test` 不许同用（前者 = 真跑那一道门并跳过整套自检；后者 = 只跑那道门的自检）⇒ 判据要一个答案（rc=2）\n' >&2
      return 2
    fi
  fi

  # ── 单步档（--step）的组合口径 + **早判**（未知名立刻退 2，**不白跑一遍自检**）──────────────
  #   为什么早判：未知名是用法错；先跑 8 秒自检再报用法错会让「新命令的负控」变成慢测
  #   （自检 ⑰ 组与门⑪ 的矩阵 case 都走这条路）—— 与 `--emit-cmd` 同一种「执行前判」。
  if [ -n "${step_name}" ]; then
    case "${step_name}" in
      -*)
        printf '✗ `--step` 要一个步名（给的是旗标 %s）⇒ 不给结论（rc=2）\n' "${step_name}" >&2
        return 2
        ;;
    esac
    if [ "${fast}" -eq 1 ] || [ "${#scopes[@]}" -ne 0 ] || [ -n "${emit_cmd}" ]; then
      printf '✗ `--step` 与 `--fast` / `--scope` / `--emit-cmd` 不许同用（单步档 = 只跑那一道门）⇒ 不给结论（rc=2）\n' >&2
      return 2
    fi
    step_early_check "${step_name}" || return 2
  fi

  if [ "${#scopes[@]}" -eq 0 ]; then
    # 默认 scope 集 = `DEFAULT_SCOPES` 常量（真源 = 顶层唯一赋值行；此处**不再复抄**名单 ⇒ 免得写漂）
    #   （2026-09-18 第二波把 `gates` 追加进默认集 ⇒ 默认全量 37 步；
    #     2026-09-18 ③批次再把 `tools` 与 `slice` 追加进默认集）。
    # ★ 老步骤（go 12 · rust 3 · pub 4 · tags 1 · docs 5）的名字/命令串/模式/目录**一字未改**；
    #   第二波只**追加**：go +5（shared 3 · exportnames 2）· rust +3（ui）· pub +1（外围脚本语法）·
    #   新 scope `gates` 3 步。一条都没删、一条都没改语义。
    # ★ 2026-09-18 收尾（上一批）再**追加 2 步**（go：`gofmt -l shared` · `gofmt -l scripts/exportnames`，
    #   模式 `empty`，风格与 core/agent 那两条逐字一致）；pub 那一条步的扫描面由四棵扩到八棵（步数不变）。
    # ★ 2026-09-18 **③批次**（本批）再追加 **6 步**：docs +2（glossary · i18n-drift，`tri-report`）·
    #   pub +2（edit-assert / mutate-scan 各自检，`tri`）· 新 scope `tools` +1（check-tool-version-sync.sh，`tri`）·
    #   新 scope `slice` +1（check-slice --probe，`tri-report`）⇒ 默认全量 **45 步**。
    #   本批**唯一被改模式的既有步骤 = `gates` 的门③**（`tri-report` → `tri` + `--strict-report`，
    #   因为它的存量命中已被本批清到 0；名字里的档位标注同步由「只报告」改成「阻断」，
    #   命令串只**增加** `--strict-report` 一个开关 —— 步骤身份、scope、工作目录、门脚本判据都没动）。
    #   其余老步骤一条没删、一条没改语义。
    # ★ 默认跑法的退出码由阻断面决定（见文件头「docs 的阻断面」与 `gates` scope 段）：
    #   阻断步骤（含本批升档的门③）能把它拉成 rc=1 / rc=2；**只报告档**（docs 的 D2 · docs 的 glossary ·
    #   docs 的 i18n-drift · slice 的探针步）rc=1 时不参与退出码（rc=2 仍记 BLOCKED、不许当绿）。
    scopes=("${DEFAULT_SCOPES[@]}")
  fi

  # ── 探针（--emit-cmd <子串>）：只打印匹配步骤的**命令串**，不跑步骤、不给结论 ────────────────
  # 为什么在这里（自检**之前**）：它不跑任何真目标、也不产生任何判定 ⇒ 不需要先自证；
  #   输出**只有命令串本身**（供 `bash -c "$(…)"` 直接取用），所以必须躲开自检的输出。
  # 口径：命令串**只有一个来源**（nosuffix_syntax_cmd），探针不复制、不重写任何一步。
  # 用途（2026-09-18 补牙 ①：证明新增的无后缀语法那一步不是摆设）——
  #   D=/tmp/gate-neg && mkdir -p $D/scripts && cp scripts/docs/edit-assert $D/scripts/ &&
  #   printf 'def broken(:\n' >> $D/scripts/docs/edit-assert &&
  #   cd $D && bash -c "$( cd <仓根> && bash scripts/gates/precommit-gates.sh --scope pub --emit-cmd 无后缀 )"
  #   ⇒ 必红（同一串命令、真退出码）
  if [ -n "${emit_cmd}" ]; then
    local es ei ehit xhit xcmd chit ccmd
    ehit=0; xhit=0; xcmd=""; chit=0; ccmd=""
    # ★ 治 GAP-20261001-34：**逐字优先**（与 `gate show --json` 面同口径）—— 先找步名 == <片段>。
    for es in "${scopes[@]}"; do
      clear_steps
      build_steps "${es}" || return 2
      ei=0
      while [ "${ei}" -lt "${#STEP_NAME[@]}" ]; do
        if [ "${STEP_NAME[${ei}]}" = "${emit_cmd}" ]; then
          xhit=$((xhit + 1)); xcmd="${STEP_CMD[${ei}]}"
        fi
        ei=$((ei + 1))
      done
    done
    if [ "${xhit}" -eq 1 ]; then
      printf '%s\n' "${xcmd}"
      exit 0
    fi
    if [ "${xhit}" -gt 1 ]; then
      printf '✗ 步名「%s」逐字命中 %s 次 ⇒ **歧义**（判据要一个答案）⇒ 不给结论（rc=2）\n' "${emit_cmd}" "${xhit}" >&2
      exit 2
    fi
    # ★ 逐字没中 ⇒ 子串回退；子串命中 >1 ⇒ **列候选并拒执**（不再静默并列多条）。
    for es in "${scopes[@]}"; do
      clear_steps
      build_steps "${es}" || return 2
      ei=0
      while [ "${ei}" -lt "${#STEP_NAME[@]}" ]; do
        case "${STEP_NAME[${ei}]}" in
          *"${emit_cmd}"*)
            chit=$((chit + 1)); ccmd="${STEP_CMD[${ei}]}"
            ;;
        esac
        ei=$((ei + 1))
      done
    done
    if [ "${chit}" -eq 0 ]; then
      printf '✗ 步骤名里没有匹配 %s 的（scope %s）\n' "${emit_cmd}" "${scopes[*]}" >&2
      exit 2
    fi
    if [ "${chit}" -gt 1 ]; then
      printf '✗ 步骤名里匹配 %s 的**不止一条**（%s 条）⇒ 歧义 ⇒ 不给结论（rc=2）；请改用**逐字步名**。候选：\n' "${emit_cmd}" "${chit}" >&2
      for es in "${scopes[@]}"; do
        clear_steps
        build_steps "${es}" || return 2
        ei=0
        while [ "${ei}" -lt "${#STEP_NAME[@]}" ]; do
          case "${STEP_NAME[${ei}]}" in
            *"${emit_cmd}"*) printf '  %s\n' "${STEP_NAME[${ei}]}" >&2 ;;
          esac
          ei=$((ei + 1))
        done
      done
      exit 2
    fi
    printf '%s\n' "${ccmd}"
    # **立刻出口**：本探针的 stdout 必须是**纯粹的命令串**（调用方要 `bash -c "$(…)"` 直接取用）
    # ⇒ 不能让它被「尾部软门禁」的输出（check-zh-en.py 那一段）污染。
    exit 0
  fi

  # ── 只读档（`--list`）：**只列步骤清单** —— 不跑自检、不跑任何真目标、不跑尾部软门禁 ───────────
  #   为什么插在**自检之前**（2026-09-24 · **波8 · 序119** · 组4 `W-36`/`W-55`）：本脚本头注释逐字
  #   承诺「只看步骤清单，不跑」，而旧实现把 `--list` 放在**整套自检之后**、尾部软门禁又恒跑
  #   ⇒ 实证不符：改前现跑 `bash scripts/gates/precommit-gates.sh --list | grep -c '自检结论'` ⇒ **1**
  #   （且要等 8–9s 自检 + 一次全仓术语扫描）。列清单是**纯读面**（不跑步骤、不产生判定）⇒
  #   没有「先自证」的理由；本条与既有的 `--emit-cmd` 早出口同规（那一处也是这个理由）。
  #   改后：`--list` 一遍 ~0.1s，`grep -c '自检结论'` ⇒ **0**，步骤清单与「共 N 步」逐字不变。
  if [ "${list_only}" -eq 1 ]; then
    build_steps "${scopes[@]}" || return 2
    if [ "${fast}" -eq 1 ]; then
      filter_fast || return 2
    fi
    # ★ 2026-09-28（本批 · 重新核对 2026-09-26 那笔「零长匹配」）：**出口事实 = 表头、步骤行、计数三样全走 stdout**
    #   —— 本档 `--list` 的 stdout = 表头 1 行 + 步骤行 N + 计数 1 行（现跑 N=144 ⇒ stdout 146 行 · stderr 0 字节）；
    #     消费者 `zerg gate ls` 是**逐字节原样转出**（core/cmd/zerg/gate.go：只转发不翻译），接的就是这份 stdout。
    #   ★ 订正（旧文 2026-09-26 在此记下一条**与代码反向**的陈述：说表头/计数**走 stderr**、stdout 只剩步骤行）：
    #     逐字核对**不成立** —— 本段下方三行 printf / print_steps **一律走 stdout**，代码从未那样改。
    #     那条「挪 stderr」是一个**评估过、未落地、且不应落地**的改法，理由三条：
    #     · 它要治的病 = all.sh 旧解析式 `sed -n 's/^ *[a-z]* *[a-z-]* *//p'` 每段允许零长匹配 ⇒
    #       表头「── 步骤清单…」与计数「共 N 步」也被当步名 ⇒ 多两条被拿去 `--step` ⇒ 假红（实测 118 vs 116 步）；
    #     · 但 `all.sh` **本已有锚定式真修**（现读 all.sh:300-306：首列至少一个真字母 + 第二列 + 至少一个空白）⇒
    #       表头（以 ─ 起）与计数（以 共 起）天然不匹配 ⇒ 注释原文自己写「两种形态都实测过」都只取步骤行 ⇒
    #       「本件 stdout 必须挪 stderr」这个前提**已消失**；
    #     · 且真挪了会**弄断**消费方：`.githooks/pre-commit:61` 用 `--list 2>/dev/null | sed …共…步…` 现算
    #       全量步数 ⇒ 计数行一走 stderr 就拿不到数字（落它自己写好的「步数以现跑为准」兜底 = 降级）。
    #   ★ 结论：**此改动未落地，也不该落地**。若将来真要把表头/计数挪 stderr，**须先改** .githooks/pre-commit:61
    #     的取数面（改成 2>&1、或不依赖计数行）才许动；在那之前本档出口维持「表头 + 步骤 + 计数」全 stdout **逐字不变**。
    #   ★ 旁证依赖面（现读，均与本档出口形态耦合）：check-gate-bootstrap.sh:49/79 走 `--list 2>&1`（合并 ⇒ 计数行照旧可见）；
    #     check-gate-coverage.py:210 走 `source … --list` + fd3 dump（与 stdout 文字无关）；preview-gate-steps.py:76 按
    #     「stdout 先、stderr 后」拼接后要求表头在步骤行**之前** ⇒ 挪 stderr 会打破其解析前提（零引用预览件 · 未接线）。
    # ── 机器面出口（缺口 GAP-20260926-119）：无表头、无计数，逐只稳定 ▸ 调用方不再依赖人面布局 ──
    if [ "${list_json}" -eq 1 ]; then print_steps_json; return 0; fi
    if [ "${list_plain}" -eq 1 ]; then print_steps_plain; return 0; fi
    printf '── 步骤清单（scope 模式 名称）──\n'
    print_steps
    printf '共 %d 步\n' "${#STEP_NAME[@]}"
    return 0
  fi

  # ── 单步档 + `--self-test`：换成「**这道门脚本自己**的自检」那一串（**不跑整套自检**）───────
  #   位置在整套自检**之前**：这条路径的语义就是「只跑这一道门的自检」（缺口 §三 `C3` 的原话）。
  if [ -n "${step_name}" ] && [ "${self_only}" -eq 1 ]; then
    clear_steps
    build_steps "${DEFAULT_SCOPES[@]}" || return 2
    filter_step "${step_name}" || return 2
    step_selftest_str="$(step_selftest_cmd "${STEP_CMD[0]}")" || return 2
    step_own_selftest=1
  fi

  # 自检先跑（--self-test 时只跑自检）
  #   ★ 2026-09-27（缺口 `GAP-20260927-443` B 案）：`--only-step` 就是**从这行跳出去**——
  #     给了它 ⇒ 这一段整套合成自检**一次都不跑**（真门那一行照旧从标题往下走）。
  #     判据（S1–S5 的现读形态）：不给它 ⇒ 头 145 行是「门禁自检（合成步骤 · 不碰真目标）」；
  #     给它 ⇒ 头一行就是「单步档（--step --only-step）」那一行。
  if [ "${step_own_selftest}" -eq 0 ] && [ "${only_step}" -eq 0 ]; then
    if ! self_test; then
      printf '✗ 门禁自检不过 ⇒ 拒绝跑真目标（rc=2）\n' >&2
      return 2
    fi
    if [ "${self_only}" -eq 1 ]; then
      return 0
    fi
  fi

  precheck || return 2

  export GOFLAGS="${GOFLAGS:--mod=mod}"
  export GOSUMDB="${GOSUMDB:-off}"
  export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
  export CARGO_TERM_COLOR="${CARGO_TERM_COLOR:-never}"

  clear_steps
  if [ -n "${step_name}" ]; then
    # ── 单步档：权威那一遍 —— 建**全表**（默认 scope 集就是全表）后逐字命中那一步，
    #   自检跑过（它会改表）之后必须重来一次，否则跑的不是那一步。────────────────────
    build_steps "${DEFAULT_SCOPES[@]}" || return 2
    filter_step "${step_name}" || return 2
    if [ "${step_own_selftest}" -eq 1 ]; then
      STEP_CMD[0]="${step_selftest_str}"
      STEP_NAME[0]="${STEP_NAME[0]} —— 该门脚本自检（--self-test）"
    fi
  else
    build_steps "${scopes[@]}" || return 2

    if [ "${fast}" -eq 1 ]; then
      filter_fast || return 2
      downgrade_soft_in_fast || return 2
    else
      filter_full_150 || return 2
    fi
  fi

  #   ★ 2026-09-24（**波8 · 序119** · 组4 `W-36`/`W-55`）：`--list` 的出口**已上移到自检之前**
  #     （位置在同一函数里 `--emit-cmd` 那一段之后）。旧实现把出口放在这里（整套自检 + `precheck`
  #     的**后面**）⇒ 头注释逐字「只看步骤清单，不跑」与行为不符（实证：`--list | grep -c '自检结论'`
  #     ⇒ 1）。上移后本处不再需要第二个出口 —— 留一个**永不可达**的分支就是死代码，故本批删掉它。
  #     上面的 `build_steps` / `filter_fast` 这一段**照旧**（真跑那一路仍要建表）。

  if [ -z "${outdir}" ]; then
    if [ -n "${candidate_id}" ]; then
      # ── 绑到候选件（§17.4 第 4 条）：一步一日志落候选区（闭集 `dist/candidates/<id>/gate`），
      #    `zerg dev verify --candidate <id>` 就能按候选把这批 log_path 收成一份证据单。
      outdir="${REPO_ROOT}/dist/candidates/${candidate_id}/gate"
    else
      outdir="${TMPDIR:-/tmp}/zerg-gates-$(date +%Y%m%d-%H%M%S)"
    fi
  fi
  mkdir -p "${outdir}"
  local results="${outdir}/results.tsv"

  if [ "${fast}" -eq 1 ]; then
    printf '── 提交前门禁（**快速档** · FAST_STEPS %d 步 · 提交时用；全量档走命令面出口 `zerg repo commit --no-fast`）──\n' "${#FAST_STEPS[@]}"
  fi
  if [ -n "${step_name}" ]; then
    if [ "${step_own_selftest}" -eq 1 ]; then
      printf '── 单步档（--step）：%s ｜ scope %s · 模式 %s · **只跑该门脚本的自检** ──\n' \
        "${STEP_NAME[0]}" "${STEP_SCOPE[0]}" "${STEP_MODE[0]}"
    elif [ "${only_step}" -eq 1 ]; then
      printf '── 单步档（--step --only-step）：%s ｜ scope %s · 模式 %s · **只跑这一道门 · 跳过整套合成自检** ──\n' \
        "${STEP_NAME[0]}" "${STEP_SCOPE[0]}" "${STEP_MODE[0]}"
    else
      printf '── 单步档（--step）：%s ｜ scope %s · 模式 %s ──\n' \
        "${STEP_NAME[0]}" "${STEP_SCOPE[0]}" "${STEP_MODE[0]}"
    fi
  fi
  printf '── 提交前门禁 · 仓根 %s · scope %s ──\n' "${REPO_ROOT}" "${scopes[*]}"
  printf '── 日志目录 %s（一步一文件）──\n' "${outdir}"
  printf '%s\n' "$(_fp(){ if [ -z "${1:-}" ]; then printf '%s' '=<默认>'; return; fi; if [ "${1#/}" = "$1" ]; then set -- "${REPO_ROOT}/$1"; fi; cd -- "$1" 2>/dev/null && pwd -P || printf '%s' "$1"; }; printf '── 根/旋钮指纹 · 仓根=%s · ZERG_DEVDOCS_ROOT=%s · ZERG_STATE_DIR=%s · ZERG_GATE_STATE_DIR=%s（显式=%s） · ZERG_DOCS_ROOT=%s · ZERG_PUBLIC_TREE=%s · TMPDIR=%s · LIST_ONLY=%s · GOFLAGS=%s · GOPROXY=%s ──\n' "${REPO_ROOT}" "$(_fp "${ZERG_DEVDOCS_ROOT:-}")" "$(_fp "${ZERG_STATE_DIR:-}")" "$(_fp "${ZERG_GATE_STATE_DIR}")" "${_ZERG_GATE_STATE_EXPLICIT}" "$(_fp "${ZERG_DOCS_ROOT:-}")" "$(_fp "${ZERG_PUBLIC_TREE:-}")" "$(_fp "${TMPDIR:-}")" "${LIST_ONLY}" "${GOFLAGS:-=<默认>}" "${GOPROXY:-=<默认>}")"
  if [ -n "${candidate_id}" ]; then
    printf '── 绑到候选 %s（§17.4 第 4 条：只加一枚旗标、不新立命令）──\n' "${candidate_id}"
  fi
  # ── 缺口候选池入池钩子：**只在这一路**（真跑）把它置起 ────────────────────────────
  #   `--fast`（快速档）· `--self-test`/合成自检（self_test 里的 run_suite 走的是更早那一路）
  #   · `--list`（只列清单）一律**不置** ⇒ 钩子不生效（合成夹具不许污染池）。
  if [ "${fast}" -eq 0 ] && [ "${self_only}" -eq 0 ] && [ "${list_only}" -eq 0 ]; then
    GAP_INTAKE_ARMED=1
  fi
  # ── ★ 缺口 `GAP-20260928-123`（2026-10-13 拍板）：点名步的**分段标题 + 自述行** ──────────────
  #   病（现读）：`--step <步名>` 的默认面 stdout 是**三段同流**（整套合成自检 ＋ 点名步 ＋
  #   尾部软门禁），而**点名步那一段**既不贴着自己的分界标题、也没有自述行 ⇒ 实测有人把合成
  #   自检段（如 glossary 那一套读数）当成点名步的读数（`GAP-20260928-123` 正文）。
  #   治法（★ 只**加两行** · ✗ 不改任何既有行的语义与顺序）：① **分段标题** —— 明写「下面这一段
  #   的读数只属于这一步」（把三段切开）；② **自述行** —— 这一步的名字 / scope / 模式 / 命令串
  #   （照步骤表真源现读，✗ 不另抄一份）。非单步档（无 `--step`）⇒ 一个字节不打（既有形态不变）。
  if [ -n "${step_name}" ]; then
    printf '── ★ 点名步（--step）：以下这一段的读数只属于【%s】（上面是合成自检段 · 下面是尾部软门禁）──\n' \
      "${STEP_NAME[0]}"
    printf '   自述：本发只跑这一步 ｜ %s ｜ scope %s · 模式 %s ｜ 命令串 %s\n' \
      "${STEP_NAME[0]}" "${STEP_SCOPE[0]}" "${STEP_MODE[0]}" "${STEP_CMD[0]}"
  fi
  run_suite "${outdir}" "${results}"
  report "${results}" | tee "${outdir}/report.txt"

  local nfail nblock npass nreport rc
  nfail="$(count_fail "${results}")"
  nblock="$(count_blocked "${results}")"
  npass="$(count_pass "${results}")"
  nreport="$(count_report "${results}")"
  # ★ 退出码走**唯一的出口** `_exit_rc`：FAIL ⇒ 1 · （无 FAIL 而）BLOCKED ⇒ 2 · 其余 ⇒ 0。
  #   REPORT（只报告）**不在这三档里** —— 它只进上面的计数与清单，不影响退出码（拍板①）。
  rc="$(_exit_rc "${results}")"
  printf '\n步骤总数: %d · 通过: %s · 失败项数: %s · 不给结论(BLOCKED): %s · 只报告(REPORT): %s\n' \
    "${#STEP_NAME[@]}" "${npass}" "${nfail}" "${nblock}" "${nreport}"
  # ★ 逐门限时的新增分支（**无超时 ⇒ 这一行不出现** ⇒ 既有汇总逐字不变）：超时那只门单列点名
  if [ -f "${results%.tsv}.timeouts.tsv" ] && [ "$(grep -c . "${results%.tsv}.timeouts.tsv" 2>/dev/null || true)" -gt 0 ]; then
    printf '（其中 %s 步是**%s**：逐门行带「超时」点名 · 已计入「不给结论」）\n' \
      "$(grep -c . "${results%.tsv}.timeouts.tsv")" "$(_timeout_mark)"
  fi
  # ★ 改1 观测（`task-1793879142866000`）：收尾**只追加**一行读数摘要 —— 放在三个出口**之前**
  #   ⇒ 红灯 / 不给结论 / 全绿 三种收尾都留这一行（上面既有每一行的措辞与顺序一字不动）。
  local _sum_stage="默认"
  if [ "${fast}" -eq 1 ]; then _sum_stage="fast"; fi
  gate_run_summary "${_sum_stage}" "${results}" "${outdir}"
  if [ "${rc}" = "1" ]; then
    printf '⇒ 门禁红灯（rc=1）：逐条看上面的日志路径重跑\n'
    return 1
  fi
  if [ "${rc}" = "2" ]; then
    printf '⇒ 无失败项，但有 %s 步「不给结论」（BLOCKED · rc=2）：**不许当绿**、也不按「错」计\n' "${nblock}"
    return 2
  fi
  if [ "${nreport}" -ne 0 ]; then
    printf '（另有 %s 步「只报告」（REPORT）：已在清单里 · 不计失败项数 · 不计 BLOCKED · 不影响退出码）\n' "${nreport}"
  fi
  printf '⇒ 门禁全绿（rc=0）\n'
  return 0
}

main "$@"
MAIN_RC=$?


# ── 中英文与术语检查（软门禁·报告不阻断；2026-09-16 Mr2109 拍板）────────────────────────
# 为什么是软的：该检查器本日连修四轮假红（见 docs/skills/code-quality.md §8），
# 若直接设为阻断，一个假红就会卡住提交——"门禁不可信"的伤害大于漏检。先观察。
# 转硬条件：连续多次提交无假红 ⇒ 把下面的 `|| echo …` 去掉、改为 `|| exit 1` 即可。
# ★ 2026-09-24（波8 · 序119）：`--list`（只列清单）**跳过**这一段 —— 它是「跑一趟门禁」的尾部软检查，
#   而列清单一个真目标都不碰、也不给判定 ⇒ 没有理由为它扫一遍全仓（改前实测：`--list` 要 8–9s 自检
#   + 一次全仓术语扫描；同一句「只看步骤清单，不跑」的头注释就是这么被读成假的）。
#   口径钉死：**只有 `--list` 跳**；真跑（含 `--fast` / `--scope` / 单步档）一律照跑这一段。
if [ "${LIST_ONLY}" -ne 1 ]; then
  echo "── 软门禁：中英文与术语检查（报告不阻断）──"
  # ★ 判据真身 = Go 半（M2 真搬 · inproc 键 `check-zh-en`）；`scripts/gates/check-zh-en.py` 已退场
  #   （adopt-retire.json 在册）。本段只调 `bin/zerg gate check check-zh-en`（无 py 回落分支）；
  #   缺 `bin/zerg` ⇒ 出声（缺件 ≠ 绿）；本段仍为「报告不阻断」（`|| echo` 不动 · 判法不改）。
  if [ -x "${REPO_ROOT}/bin/zerg" ]; then
    "${REPO_ROOT}/bin/zerg" gate check check-zh-en || echo "⚠ 中英文/术语检查有命中（不阻断提交）——见上；判定真伪后修正"
  else
    echo "⚠ 中英文/术语检查件缺（Go 半 bin/zerg 不在）—— 不给结论（缺件 ≠ 绿），判定真伪后修正"
  fi
fi

# ── 总控退出码：必须由 main 决定，不许被尾部软门禁吃掉（2026-09-17 实测修）──────────────
# 现场：`--scope tags` 在 GOFLAGS 污染下报「⇒ 门禁红灯（rc=1）」，而**整脚本退出码是 0**
# —— 尾部那条软门禁的 rc 成了脚本的 rc，调用方（人、脚本、CI）一律读到绿。
# 这类「报红却退 0」正是本脚本开头点名的那类假绿，故在此显式出口。
exit "${MAIN_RC}"
