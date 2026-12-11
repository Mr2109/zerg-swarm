# precommit-gates — 提交前门禁总控（四档 · `docs`+`gates` 进默认集 · D2 只报告 · 门③ 已升阻断）

> 脚本本体：`scripts/gates/precommit-gates.sh`（本文件是它的说明书，改动必须与脚本同步）
> 本文件由 **2026-09-18 路 D（门禁挂接 · Q14）** 新增；**2026-09-18 拍板①**（「按建议走」）后更新为
> 「**`docs` 进默认 scope 集** + **D2 改为只报告**（第四档 `tri-report`）」。
> **2026-09-18 第二波**（`scripts/gates/precommit-gates.sh` 的 **第二波**）：**补真缺口**（`ui/` 三个 cargo 步 ·
> `shared/`+`scripts/exportnames/` 两个 Go module · 四棵外围目录+顶层入口的脚本语法）＋ **挂上「门自己的门」
> 三条**（门①②③ · 新 scope `gates` · 进默认集）⇒ 默认全量 **37 步**。逐条见 §二之二、§三、§四。
> **2026-09-18 ③批次（收尾二）**：门③ 报的 **8 只未挂门脚本逐只上岗**（docs +2 · pub +2 · 新 scope `tools` +1 ·
> 新 scope `slice` +1 · 发布闸 闸②b/闸⑥）⇒ 门③ 存量 **8→0** 并**升为阻断 `tri` + `--strict-report`**；
> 默认全量 39 → **45 步**（两个新 scope 都进默认集）。逐条见 **§七**（本批自查节）与 §二/§二之二/§五的 ★ 行。
> 其余（一步一文件日志 · 失败数只从结果表读 · 尾部软门禁的来龙去脉）见脚本头部注释与 `docs/` 内相关稿。
>
> ★ **数字声明口径（2026-09-21 立 · 收掉「46 步」这类过期声明）**：本文件里所有「**N 步**」类数字**一律以现跑为准**，
> 正文里的具体数字只是**当时那一跑的记录**（别当现状读）。现读两条命令：
> 全量 = `bash scripts/gates/precommit-gates.sh --list`（末尾现印「共 **N** 步」）·
> 快速档 = `bash scripts/gates/precommit-gates.sh --fast` 的输出行「**FAST_STEPS N 步**」。
> 立这一条的理由：那种数字**没人会记得同步**，而过期的数字比没有数字更坏（读的人以为自己知道现状）。
>
> ★ **命令形态声明（2026-10-09）**：判据件 `.py` / `.sh` 半已陆续 **Go 真搬退场**（例 `check-doc-meta.py` → `core/cmd/zerg/check_doc_meta.go`）⇒ 本文件**时间戳节**（「那一跑的记录」「本批取证」「时点」）里的「脚本路径式」门命令（`…/gates/check-*.py` · `…/gates/check-*.sh` 形态）皆是**当时形态**；**现役形一律 `zerg gate check <判据名>`**（判据名 = 门名去扩展名）。当前 scope 的步骤定义表（§二 / §二之二）**已同步为现役形**。

## 一、步骤级四档：PASS · FAIL（失败项）· BLOCKED（不给结论）· **REPORT（只报告）**

| 模式 | rc=0 | rc=1 | rc=2 | 异常码（3/127/…） | 计失败项数 | 计 BLOCKED | 影响退出码 |
|---|---|---|---|---|---|---|---|
| `rc`（老） | `PASS` | `FAIL` | **`FAIL`**（老语义：含 2 一律失败） | `FAIL` | ✓ | ✗ | ✓ |
| `empty`（老） | 输出空⇒`PASS`，非空⇒`FAIL` | `FAIL` | `FAIL` | `FAIL` | ✓ | ✗ | ✓ |
| `tri`（三档） | `PASS` | `FAIL` | `BLOCKED` | `FAIL` | 仅 rc=1 | ✓ | ✓（无 FAIL 而有 BLOCKED ⇒ rc=2） |
| **`tri-report`（本次新增·第四档「只报告」）** | `PASS` | **`REPORT`** | `BLOCKED` | `FAIL` | **✗（rc=1 不计）** | **✗（rc=1 不计）** | **✗（rc=1 不影响）** |
| 模式名不在 `{rc,empty,tri,tri-report}` | — | — | — | — | ✓ | ✗ | ✓（硬红） |

**`tri-report` 与 `tri` 只差 rc=1 那一格**：0/2/异常码三格的判定与 `tri` **一字不差** ——
「有红」才降为只报告；**「判据不可判 / 空转」仍是 BLOCKED，不许当绿**（rc=2 依旧把整脚本拉成 rc=2）。

**五条拍板口径（写死在代码里）**

1. **BLOCKED 不计入失败项数**。「没结论」不是「错」：`count_fail` 只数 `^FAIL`，`count_blocked` 只数 `^BLOCKED`
   （`count_*` 全是**纯读结果表**的函数，全脚本没有任何地方累加）。来自 Q14 的 Ø14 加强版。
2. **BLOCKED 也不许当绿**。无失败项、但有 BLOCKED ⇒ 整脚本 `rc=2`（不是 `rc=0`），并且**不打印「门禁全绿」**。
3. **REPORT 只入清单**（本批新增）：不计失败项数、不计 BLOCKED、**不进 0/1/2 这三档 ⇒ 不影响退出码**。
   它照 FAIL/BLOCKED 一样在报告里给出日志路径 + 尾部原文（前缀 `·`，措辞写明「只报告」），并进
   `状态计数`／`步骤总数` 两个汇总行（新增 `REPORT(只报告)` 一格）—— **可见，但不拦截**。
4. **异常码不许冒充「没结论」**。进程根本跑不起来（127）、被信号打断、脚本自己崩（3）——都是**红**；
   同理在 `tri-report` 下也**不许**借这一档洗成「只是报告了一下」。自检 ⑧b / ⑨c 钉住。
5. **老模式一字未改**。`rc` 模式下 `rc=2` **仍旧算失败项**——现有 20 步（go 12 · rust 3 · pub 4 · tags 1）的
   名字、命令串、模式、目录全部原样（`grep -c 'add_step \(go\|rust\|pub\|tags\) '` = **20**）；自检 ⑧d 钉住。

**可选型说明：为什么是「给 `_judge` 加第四档」，不是「另拆一个只报告子 scope」**

- 拆子 scope（如 `docs-report`）会让 D2 从 `--scope docs` 里消失 ⇒ 「docs = 5 步」这条既有契约被打散，
  默认集还要再加一个 scope 名；而 D2 的 `rc=2` 仍需按 BLOCKED 处理，子 scope 表达不了这件事。
- 第四档精确表达：**只动 rc=1 那一格的计账方式**，步骤本身（在 `docs` scope 里、照旧扫真目标、照旧打清单）一字不动。
- 命名选 `tri-report` 而非 `warn`：它明确是 `tri` 家族的一员（三格同 `tri`），`warn` 会掩盖它保留的 BLOCKED 语义。

**实现位置（一次说清，避免再找）**

★ **本表不写死行号**（2026-09-24 · `Q-159` 治本）：原表那一列行号**已整体过期** —— 表里点名的函数/常量
真身**全体漂到后面去了**（`self_test()` / `_judge()` 这些定义行一个都没对上）。理由与本文件开头那条
「数字声明口径」同一条：**行号没人会记得同步，而过期的行号比没有行号更坏**（读的人以为自己知道现状）。
⇒ 定位一律给**可现读的锚**（函数定义行 / 唯一赋值行 / 标记串），把「定位」那一列喂给 `grep -n` 即得现读行号：
`grep -n '^_judge()' scripts/gates/precommit-gates.sh` 一条就够。

| 东西 | 定位（**现读锚** · 不写死行号） | 说明 |
|---|---|---|
| 文件头：退出码 / 四档 / 默认集 / docs 阻断面 / 第二波各 scope 段 | `# ── 用法开始 ──` 与 `# ── 用法结束 ──` **两个标记之间**（脚本自己也是按这两个标记切，见 G4-b / `P-054`） | `-h`\|`--help` 打印的就是这一段；头注释里加行**不会**再截断 `--help` |
| `DEFAULT_SCOPES` / `GATE_SCOPE`（默认集与「门自己的门」scope 名的**单来源**） | 顶层唯一赋值行 `DEFAULT_SCOPES=(…)` / `GATE_SCOPE=…`（`grep -nE '^(DEFAULT_SCOPES\|GATE_SCOPE)='`） | main() 与自检 ⑩ 共用这一串，写两份就会漂 |
| `STEP_MODE` 四档说明 | `STEP_MODE=()` 那一行**本身带的注释**（`grep -n '^STEP_MODE=()'`） | 步骤表旁的口径注释 |
| **`_judge()`** | 函数定义 `_judge() {`（`grep -n '^_judge()'`） | **唯一的判据出口**：`<模式> <rc> <日志>` ⇒ `PASS/FAIL/BLOCKED/REPORT`；`tri-report` 分支在其中 |
| `run_step()` | 函数定义 `run_step() {` | 调 `_judge` 取状态，立刻追加一行到 `results.tsv`（无子壳累加） |
| `count_fail` / `count_blocked` / **`count_report`** / `count_pass` | 四个函数定义（`grep -n '^count_'` 一次列全） | 四个数**都只从结果表 grep 出来** |
| **`_exit_rc()`** | 函数定义 `_exit_rc() {` | **退出码的唯一出口**：FAIL⇒1 · 无 FAIL 而 BLOCKED⇒2 · 其余⇒0（REPORT 不参与；自检直接钉它） |
| `report()` | 函数定义 `report() {` | `REPORT` 行同 `FAIL/BLOCKED` 一样打日志路径 + 尾部原文（前缀 `·`）；末行状态计数含 `REPORT(只报告)` |
| 自检 ①–⑦ | `self_test()` 内的组标记 `# ①` 段 … 到 `# ⑦′` **之前**（`self_test()` 本身：`grep -n '^self_test()'`） | 原有 14 条（empty 模式两侧 · 旧写法假绿对照 · 目录不存在硬红 · 无后缀脚本语法三步负控…） |
| 自检 **⑦′（第二波新增）** | `self_test()` 内的组标记 `# ⑦′` 段 | 外围脚本语法的负控 5 条（坏件红 / 好件绿 / **排除面成对** / 空转红） |
| 自检 ⑧/⑧b/⑧c/⑧d/⑧e（三档） | `self_test()` 内 `# ⑧` … `# ⑨` **之前** | 原有 14 条三档断言 |
| 自检 ⑨/⑨b/⑨c（第四档） | `self_test()` 内 `# ⑨` … `# ⑩` **之前** | 只报告档 + **「D2 不影响退出码 / D1 影响」成对断言** |
| 自检 **⑩（第二波新增）** | `self_test()` 内 `# ⑩` 段 | **新挂三门的档位申报 + 0/1/2 三格各就各位**（22 条断言；见 §三） |
| `NOSUFFIX_CHECK_PY` / `nosuffix_syntax_cmd` | 顶层常量 `NOSUFFIX_CHECK_PY=` 那一串 + 同名函数定义 `nosuffix_syntax_cmd() {` | 无后缀脚本语法（单一来源，真步骤与自检 ⑦ 共用） |
| **`EXT_SYNTAX_PY` / `ext_syntax_cmd`（第二波新增）** | 顶层常量 `EXT_SYNTAX_PY=` 那一串 + 同名函数定义 `ext_syntax_cmd() {` | 四棵外围目录 + 顶层入口的脚本语法（单一来源，真步骤与自检 ⑦′ 共用） |
| 默认 scope 集（**真跑处**） | `main()` 内的 `scopes=("${DEFAULT_SCOPES[@]}")` | 常量同上表 `DEFAULT_SCOPES` 那一行 |
| 出口判定 + `exit` | `main()` 尾：`rc="$(_exit_rc "${results}")"` → 紧接的三行 printf（步骤总数 / 通过 / 失败项数 / BLOCKED / **REPORT**）→ 脚本**最后一行** `exit "${MAIN_RC}"` | `_exit_rc` 的唯一调用点；`MAIN_RC` 不许被尾部软门禁吃掉 |

脚本退出码因此仍是一句话：**`0` 全绿 · `1` 有失败项 · `2` 不给结论**（用法错 / 前置缺件 / 自检不过 / 有步骤报 BLOCKED）。
**第四档 REPORT 不进这三值** —— 它既不是「错」也不是「没结论」。

## 二、`docs` scope（文档面只读门禁 · **7 步**〔③批次 +2〕）+ 阻断面

> ★ **③批次（2026-09-18 收尾二）**：本 scope 追加 **2 步**（`glossary` · `i18n-drift`）⇒ **5 → 7 步**，
> 两条都用 **`tri-report`**（起步只报告）。下表第 6/7 行是新增；1–5 行**名字/命令串/模式一字未改**。

> **现状（2026-09-18 22:5x）**：这 5 步里 `meta`/`name`/`D1`/`D2` **已全绿**，只有 `D3` 仍是 **BLOCKED**（空转：main scope
> 语料里 0 条带锚链接）——`name`/`D1`/`D2` 是**并行的 docs 路**修的（本波没碰 docs 面任何文件）。
> 下面「为什么 D2 只报告」的理由段是**当时的存量债记录**（D2 曾红 69/235 条），档位是否收严仍属待拍。

```bash
cd "/Volumes/AHZ/00 项目/模型类/Zerg"
bash scripts/gates/precommit-gates.sh --scope docs --list        # 看这 5 步
bash scripts/gates/precommit-gates.sh --scope docs --outdir /tmp/zerg-gate-d/docs
```

| # | 步骤名 | 模式 | 命令（工作目录 = 仓根） | 阻断面 |
|---|---|---|---|---|
| 1 | `docs: meta --scope formal --missing=fail` | `tri` | `zerg gate check check-doc-meta --scope formal --missing=fail` | **阻断** |
| 2 | `docs: name --scope repo` | `tri` | `zerg gate check check-doc-name --scope repo` | **阻断** |
| 3 | `docs: freshness D1 引用路径存在` | `tri` | `zerg gate check check-doc-freshness d1` | **阻断** |
| 4 | `docs: freshness D2 引用 文件:行 有效（只报告）` | **`tri-report`** | `zerg gate check check-doc-freshness d2` | **只报告** |
| 5 | `docs: freshness D3 断链断锚` | `tri` | `zerg gate check check-doc-freshness d3` | **阻断**（rc=2 维持 BLOCKED：不计失败项、也不当绿） |
| 6 | `docs: glossary 术语表 zh+en（只报告）` | **`tri-report`** | `zerg gate check check-glossary` | **只报告**（③批次新增；现跑 rc=1 = T2 术语档 3 处 ⇒ 正好落 REPORT 那一格） |
| 7 | `docs: i18n-drift 双语漂移（阻断）` | **`tri`** | `zerg gate check check-i18n-drift` | **阻断**（③批次新增；★ **2026-10-13 拍板「统一档位名」**（账 `GAP-20261003-03`）**把档位名改成真拦**：该步原挂 `tri-report`（名标「只报告」）却因阻塞相 rc=2 落 `BLOCKED` ⇒ 名与行为矛盾 ⇒ 升 `tri` + 名改「阻断」；门脚本判据/退码一字未改） |

**为什么单独把 D2 降成只报告（拍板①，落地 = 步骤模式）**：D2 今天**本地红 69 条**（门脚本自报计数跨域红 235：
文件不存在 162 · 无此文件 60 · 行号越界 13），几乎全是历史稿件里的陈旧 `文件:行` 引用（`docs/INDEX.md:14`、
`ui/src/app.rs:3136-3164` 这类）⇒ 属**存量债**，直接阻断等于把提交闸锁死。
★ **这是改判定档位，不是放宽 D2 的判据** —— `check-doc-freshness.py` 的判据与退码一字未改（本批只动
`precommit-gates.{sh,md}` 两个文件）；待存量债清到可接受，把该步模式改回 `tri` 即恢复阻断（一行）。

**三条硬规矩（挂接时特意守住的，本次未变）**

- **ⓐ 不进尾部软检查位**：这 5 步是 `build_steps()` 里 `docs)` 分支的一等步骤，rc 由 `_judge` 取真退出码。
  脚本尾部「`|| echo …` 报告不阻断」的位置是 2026-09-17「报红却退 0」事故的同款，新门禁一律不进。
- **ⓑ 判定不接管道**：命令串里没有 `| tee` / `| tail` / `| head`，所以 `$?` 就是门脚本自己的退出码。
  （第四档也没有绕过这条：`_judge` 拿到的仍是真退出码。）
- **ⓒ 现有 20 步不动**：加 scope、改 D2 档位都是**增量**改动；老 20 步在本轮真跑里 **20/20 PASS**。
- **每只门脚本自带 `--self-test`，本 scope 不传 `--no-self-test`**：先自证「会红」，再扫真目标。
- **D4 不挂**：`zerg gate check check-doc-freshness d4`（生成式参考 drift）要临时重建 + 逐字节比对，是**发布面**的事。

## 二之二、第二波补的三类步骤 + `gates` scope（「门自己的门」）

**增量不变量**：老 25 步（go 12 · rust 3 · pub 4 · tags 1 · docs 5）的名字 / 命令串 / 模式 / 工作目录**一字未改** +
**一条都没删**；本波只**追加 12 步**（go +5 · rust +3 · pub +1 · 新 scope `gates` +3）⇒ 默认全量 25 → **37 步**。
命令串一律**不接管道**（自检 ⑩ 有一条断言直接钉 `grep -c '|'` = 0）。逐条实测数字见下（时点 = 2026-09-18 22:4x–23:0x）。

### ⓐ `ui/` 三个 cargo 步（scope `rust` · 模式 `rc` · 工作目录 `ui/`，与 wall 三步逐行对齐）

| 步骤 | 命令（工作目录 = `ui/`） | 实测（2026-09-18 22:4x–22:5x · cargo/rustc 1.98.1） |
|---|---|---|
| `ui: cargo fmt --check` | `cargo fmt --check` | **rc=1 ⇒ FAIL**（全树未 rustfmt 过：483 行 diff——`build.rs` / `src/api.rs` / `src/modules/*`…） |
| `ui: cargo clippy -- -D warnings` | `cargo clippy -- -D warnings` | **rc=101 ⇒ FAIL**（43 条：`dead_code` / `unused import` / `deprecated` 等） |
| `ui: cargo test` | `cargo test` | **rc=0 ⇒ PASS**（97 passed / 0 failed） |

**为什么原来没有**：`--scope rust` 只 `add_step wall/`（债务台账 §0 第 1 行），而 `precheck` 只验 `ui/Cargo.toml`
**在不在**、不验它**过不过** ⇒ **ui 可以编译失败而闸全绿**（本波要治的形态本体）。
★ 三条**逐行对齐 wall 三步**（同命令串、同 `rc` 模式）⇒ 前两条的**真红照实进失败项**，**不放宽、不填白名单、不缝**；
要不要按 D2 先例降档，见 §待拍 ①（含「clippy 的 rc=101 属异常码 ⇒ `tri-report` 对它无效」这条机制事实）。
★ `ui/.cargo/config.toml` 的 `RUST_TEST_THREADS=1`（UI 有全局状态型用例）是仓内既有设置，本波没动。

### ⓑ 两个 Go module（scope `go` · 模式 `rc`）

| 步骤 | 命令（工作目录） | 实测 |
|---|---|---|
| `shared: build ./...` | `go build -buildvcs=false ./...`（`shared/`） | rc=0 · 0s |
| `shared: go vet ./...` | `go vet ./...`（`shared/`） | rc=0 · 0s |
| `shared: go test ./... -count=1` | `go test ./... -count=1 -p 4`（`shared/`） | rc=0 · 1s（`ok …/shared/resources`） |
| `scripts/exportnames: build ./...` | `go build -buildvcs=false -o /dev/null ./...`（`scripts/exportnames/`） | rc=0 · 0s |
| `scripts/exportnames: go vet ./...` | `go vet ./...`（`scripts/exportnames/`） | rc=0 · 0s |

- ★ `go` scope 五步的 `--timeout` 现读：`:2416` 45m、其余 25m、shared 25m（`:2457` 直连 `go test`、不经 `shard-go-test.sh`）；其中 `:2416` 的 45m 随 **32** 落地 —— **12 落地时它仍是 25m**，其余四步全程 25m。
- **`exportnames` 不加 test 步**：实读 `find scripts/exportnames -name '*_test.go'` = **0 条**
  ⇒ 按任务书「有测试就加」**不加**（加了只是 `no test files` 的空转步，不缝）。
- **`exportnames` 那一步必须带 `-o`**：它是 **main 包** ⇒ `go build ./...` 会把二进制**写进当前目录**
  （实测当场冒出 7 MB `scripts/exportnames/zerg-exportnames`，未跟踪散件，已删）。`-o /dev/null` 实测 rc=0 且
  **仓内零新文件**；`-o` 与其值必须在包模式 `./...` **之前**（go 的旗标解析遇到第一个非旗标参数就停）。
- 两个 module 的 `gofmt -l .` 实测**零命中**（干净）—— 本波按任务书只加 build/vet(+test)，
  **没顺手加 gofmt 步**（那属扩面，见 §待拍 ③）。

### ⓒ 四棵外围目录 + 顶层入口的脚本语法（scope `pub` · 模式 `rc` · 一条步里遍历）

| 步骤 | 命令（工作目录 = 仓根） | 实测 |
|---|---|---|
| `mcp/gateway/publish/tools + 顶层入口 脚本语法（ast.parse / bash -n）` | `$(ext_syntax_cmd .)`（**单来源**：`EXT_SYNTAX_PY`） | rc=0 · 1s · **32 个被检查到** |

- 判法：遍历 `mcp/`(9) · `gateway/`(9) · `publish/`(8) · `tools/`(4) 的 `.py`（`ast.parse`）/`.sh`（`bash -n`）
  ＋ 顶层两个运行入口 `start-zerg-core.sh` / `start-zerg-ui.sh`（`bash -n`，**缺件即红**）。
- 排除 `vendor` / `venv` / `node_modules` / `target` / `dist` / `__pycache__` / `.venv` …（前缀 `tools/ocr/venv`）。
- **零命中必红**（空转 = 假覆盖）；自检 ⑦′ 用**同一串命令**做负控：坏件红 / 好件绿 / 空转红 ＋
  **排除面成对**（同一个坏件放在被排除的 `tools/ocr/venv/` 里 ⇒ 仍绿；挪到 `mcp/` ⇒ 立刻红）——
  「绿」不能靠「压根没扫到」蒙过去。
- 本波**只收任务书点名的四棵 + 两个顶层入口**；债务台账 §0 第 3 行还列了 `ui/`(2) · `zerg-evals/`(2) ·
  `deploy/`(1) · `core/`(1) ⇒ 见 §待拍 ②。

### `gates` scope —— 门自己的门（新 scope · **进默认集**）

| # | 步骤名 | 模式 | 命令（工作目录 = 仓根） | 档位 |
|---|---|---|---|---|
| 1 | `门① 覆盖：构建清单目录 + 脚本接线（阻断）` | `tri` | `zerg gate check check-gate-coverage` | **阻断** |
| 2 | `门② 版本源：四处同版（阻断）` | `tri` | `zerg gate check check-version-sources` | **阻断** |
| 3 | `门③ 接线：scripts 门脚本有没有被闸调用（阻断）` | **`tri`** | `zerg gate check check-wired-scripts --strict-report` | **阻断**（③批次**升档**：升档前是 `tri-report` + 不带开关） |

- 三条都**进默认集**（`DEFAULT_SCOPES` 常量，`main()` 与自检 ⑩ 共用同一来源）；三条都**自带 `--self-test`**，
  本 scope **不传 `--no-self-test`**（先自证「会红」再扫真目标）。
- **不接管道**（自检 ⑩ 断言命令串里 0 个竖线）、**不进尾部软检查位**（是 `build_steps()` 里 `gates)` 分支的一等步骤，
  rc 由 `_judge` 取真退出码）。
- **门③ 的档位史（③批次升档）**：它起初按自己的建议**只报告**（首跑如实报「A 命中 8」= 存量债，阻断等于锁死提交闸）；
  ③批次把这 8 只**逐只上岗** ⇒ A 命中 0 · B 未登记 0 ⇒ 升成 **`tri` + `--strict-report`**（阻断）。
  ★ **两处必须一起改**：模式 `tri-report`→`tri` **且**命令串加 `--strict-report` ——
  脚本自身默认仍是「只报告 rc=0」，**漏掉那个开关就等于挂了个恒绿的步**（自检 ⑩ 组直接钉住这一点）。
  ★ 升档过程与「同一夹具同命中、只换开关 ⇒ rc 0/1」的成对证据见 `scripts/gates/check-wired-scripts.md` §五之一。
- ★ 本波**没动那三只门脚本**（只往闸的步骤表里加调用）——它们不在本路允许改动面内；因此它们说明书里
  「本波不挂 / 第二波由父代理统一挂进」那句已过期，见 §待拍 ⑤。
- 挂上后**门① 的 A 段回绿**（`ui` / `shared` / `scripts/exportnames` 三个目录第一次被某步收进）：见 §四 ①。

## 三、自检：**条数以该件自检自报为准 · 不在此写死**（`--self-test`）

`bash scripts/gates/precommit-gates.sh --self-test` ⇒ 全过才允许跑真目标。**79 条** = 路 D 的 41 条（①–⑨c）
＋ 第二波新增 **27 条**（**⑦′ 5 条** + **⑩ 22 条**）＋ ③批次新增 **11 条**（**⑩ +2**〔门③ 升阻断：档位改判 +
`--strict-report` 开关钉死〕+ **⑪ 9 条**），实测 `--self-test` rc=0、断言失败 0 条（`✓` 行计数 = 79）。

| 组 | 断言 | 期望 |
|---|---|---|
| ①–⑦ | 全过计 0 · 一条真红计 1 且点名 · 一步一日志 · empty 模式两侧 · 旧写法假绿对照 · 目录不存在硬红 · 无后缀脚本语法三步负控 | 原有 |
| **⑦′（第二波新增）** | 外围脚本语法（`ext_syntax_cmd` **同一串命令**）：坏 `.py`/`.sh` 件 ⇒ 必红 · 好件 ⇒ 必绿 · **排除面成对**（同一坏件在 `tools/ocr/venv/` 里 ⇒ 绿，挪到 `mcp/` ⇒ 红）· 0 个被检查到 ⇒ 必红 | 5 条 |
| ⑧/⑧b/⑧c/⑧d/⑧e | `tri` 三格各就各位 · 异常码按红 · 只有 BLOCKED ⇒ 失败项 0 · **rc 模式遇 rc=2 仍是失败项（老语义）** · 模式名打错硬红 | 原有 |
| **⑨** | `tri-report` 遇 rc=1 ⇒ 状态 `REPORT`（不是 FAIL）；两步 rc 都是 1（区分度来自模式）· 失败项数只数阻断那步 · REPORT 数=1 · **不计 BLOCKED** · REPORT 原文仍在自己日志里 | 第四档格位 |
| **⑨b** | **成对断言（本批硬要求）**：只有「只报告」红 ⇒ `_exit_rc` = **0（不影响退出码）**；只有「阻断」红 ⇒ `_exit_rc` = **1（影响退出码）**。同一组 rc=1、只换模式 ⇒ **有区分度** | D2 不影响 / D1 影响 |
| **⑨c** | 只报告档的另外三格与 `tri` 一致：rc=2 仍落 `BLOCKED`（不许当绿）· 异常码仍计失败项 · 该组退出码仍是 1（失败优先） | 第四档边界 |
| **⑩（第二波新增）** | **新挂三门**（镜子取步骤表里那三步**真申报的模式**）：① 结构性 6 条 —— 步数 3 · 档位申报逐字 `tri tri tri-report ` · 三条命令分别点名三只新门脚本 · 命令串 **0 个竖线**（不接管道）· 工作目录都 = 仓根 · `gates` **在 `DEFAULT_SCOPES` 里**；② 逐档 15 条 —— 门①/门②/门③ 各跑 rc=0/1/2 三格：`PASS` · rc=1 ⇒（阻断）失败项+1 且退出码 1 /（只报告）`REPORT`+1 且**不计失败项、退出码仍 0** · rc=2 ⇒ `BLOCKED`+1、**不计失败项**、退出码 2（不许当绿）；③ 成对 1 条 —— 同一串 rc=1：门① ⇒ 退出码 1 · 门③ ⇒ `REPORT` 1 且失败项 0 | **22 条** · 档位申报被 pinned（谁把门③改成阻断、或把门①改成只报告，立刻红） |
| **⑩ 的 ③批次修订（+2 条）** | ① 档位申报逐字改为 **`tri tri tri`**（门③ 升阻断：谁改回只报告立刻红）；② **门③ 命令串必须含 `--strict-report`**（漏了 = 挂了个恒绿步 ⇒ 红）。成对断言改为**跨档**：门③（阻断）⇒ 退出码 1 · ⑨b 那步（只报告）⇒ `REPORT` 1 且退出码 0（区分度仍由 ⑨/⑨b/⑨c 的合成成对扛） | **+2 条**（22 → 24） |
| **⑪（③批次新增）** | **本批新挂 6 步的挂接纪律**（镜子取 `docs/pub/tools/slice` 四个 scope 的**真步骤表**）：① 步数 16（docs 7 + pub 7 + tools 1 + slice 1）；② 四只门脚本按名出现在命令串里（glossary · i18n-drift · tool-version-sync · slice）；③ 两只自称门脚本的自检按名上榜（edit-assert · mutate-scan）；④ 本批 6 步被「点名命令」选中（不多不少）+ 它们的档位只在 `tri`/`tri-report` 两档；⑤ 命令串里 **0 个单竖线管道**（不接管道取 rc；`\|\|` 不算管道 —— 现存 pub 那条 `for … \|\| exit 1` 步就是靠这条才不会被误判）；⑥ 工作目录全部 = 仓根；⑦ 档位申报都在表内（`rc`/`empty`/`tri`/`tri-report`）；⑧ **四档计数之和 = 步数**（跑一遍四档合成步骤 ⇒ 「挂上了但没记账」不可能通过） | **9 条** |

**变异验证（证明这 13 条镜子有牙齿 —— 在 `/tmp` 副本上做，不碰仓内脚本）**

| 变异 | 注入（最小语义变异） | 结果 |
|---|---|---|
| ① | `tri-report` 里 `1) printf 'REPORT' ;;` → `'FAIL'`（只报告退化成阻断） | 自检 rc=2 · **断言失败 6 条**（含 ⑨b 退出码 `实际=1 期望=0`） |
| ② | 整段删掉 `_judge` 的 `tri-report)` 分支（第四档不存在 ⇒ 命中「未知模式名硬红」） | 自检 rc=2 · **断言失败 9 条**（⑨ 6 条 + ⑨c 3 条） |

两次变异都**先落 `/tmp` 副本 + `bash -n` 过了才跑**；恢复不需要动作（仓内文件从未被变异）。

## 四、真跑数字（本机 · **2026-09-18 22:58–23:01 那跑 = 本波** · 数字带时点）

### ① 默认全量（`go rust pub tags docs gates` ⇒ **37 步**）

命令：`bash scripts/gates/precommit-gates.sh --outdir /tmp/zerg-gates-w2`（挂钟 = `date +%s` 前后差；**不接管道取 rc**）。

| 步骤总数 | 通过 | 失败项数 | BLOCKED | **REPORT（只报告）** | 脚本 rc | 挂钟 |
|---|---|---|---|---|---|---|
| **37** | **34** | **2** | **1** | **0** | **1** | **144s** |

汇总行（脚本原文）：`步骤总数: 37 · 通过: 34 · 失败项数: 2 · 不给结论(BLOCKED): 1 · 只报告(REPORT): 0` ⇒ **rc=1**。

- **非 PASS 的只有 3 步**（逐条原文摘要）：

| 步骤 | 状态 | rc | 原文摘要 |
|---|---|---|---|
| `ui: cargo fmt --check` | **FAIL** | 1 | 全树未 rustfmt 过（483 行 diff） |
| `ui: cargo clippy -- -D warnings` | **FAIL** | 101 | `error: could not compile `zerg-ui` (bin "zerg-ui") due to 43 previous errors` |
| `docs: freshness D3 断链断锚` | **BLOCKED** | **2** | 空转（不给结论 —— **不计失败项**，也不许当绿） |

- **老 25 步逐条**：go 12 全 PASS · wall 3 全 PASS · pub 4 全 PASS · tags 1 PASS ·
  docs 5 = `meta`/`name`/`D1`/`D2` **全 PASS** + **`D3` BLOCKED**。
  ★ 与路 D 那跑（25 步 · 通过 21 · 失败项 2 = `name`/`D1` · BLOCKED 1 · REPORT 1 = `D2` · rc 1 · 108.78s）相比：
  docs 面的 `name` / `D1` / `D2` 现在全绿 —— 那是**并行的 docs 路**修的（本波**没碰 docs 面任何文件**），
  所以「本波对既有门禁零回归」这句话在这里是**逐条可比**的，不是印象。
- **本波 12 步逐条**：`shared` 3 PASS · `exportnames` 2 PASS · `ui` 3 = **fmt FAIL / clippy FAIL / test PASS** ·
  pub 外围语法 1 PASS · **`gates` 3 全 PASS**：
  门①（rc=0 · `A 未收进：0` · `B 棘轮命中 69 / 基线 69`）· 门②（rc=0 · `结果: OK（全绿）`）·
  门③（rc=0 · 只报告档 · `【结论】A 命中 8 · B 未登记 0 · 配置错 0`）。
- **红灯的 2 个失败项全是 ui 的存量债**（本波按 wall 逐行对齐把它照实挂上，没为绿放宽任何判据）；
  BLOCKED 那 1 步是 docs 侧的空转（与路 D 时点一致，非本波引入）。

### ② 三门进默认集的挂钟增量（本波唯一被要求「先贴数字再定」的那一项）

| 口径 | 三门合计 | 门① | 门② | 门③ |
|---|---|---|---|---|
| 本次**全量跑内**（`results.tsv` 逐步骤耗时） | **+23s** | 2s | 2s | 19s |
| **单跑**（直接 `python3 scripts/…` 计时 · 本机） | **+8s** | 1.6s | 0.15s | 6.1s |

⇒ 两个口径**都 < 30s**（阈值内）。门③ 在全量跑里明显更慢（19s vs 6s：它的扫描面大、又与前面几步的 I/O 叠在一起）—— 两个数并列给出，不挑好看的报。
本波 **12 步合计 ≈ +31s**（其中 ui 三步 ≈ +7s **暖跑**；冷跑实测 `cargo test` **121s** · `cargo clippy` **57s**，
即「换机/清 target 后第一次跑全量」会明显更久，这也如实记在案）。

### ③ 逐 scope 步数自证（`--list`）

| scope | 步数 | 变化 |
|---|---|---|
| go | **17** | 12 + **5**（shared 3 · exportnames 2） |
| rust | **6** | 3 + **3**（ui） |
| pub | **5** | 4 + **1**（外围脚本语法） |
| tags | 1 | 不变 |
| docs | 5 | 不变 |
| **gates** | **3** | **新增**（门①②③） |
| **默认全量** | **37** | **25 + 12** |

### ④ 自检（`--self-test` ⇒ rc=0）

| 项 | 实测 |
|---|---|
| `bash scripts/gates/precommit-gates.sh --self-test` | **rc=0** · 断言 **68 条全过**（`✓` 行计数 = 68）· 失败 0 条　★ ③批次后为 **79 条**（见 §七 ④） |
| **⑦′**（外围语法负控 · 新增 5 条） | 坏件 ⇒ 红 · 好件 ⇒ 绿 · **排除面成对**（同一坏件在 `tools/ocr/venv/` ⇒ 绿；挪到 `mcp/` ⇒ 红）· 0 个被检查到 ⇒ 红 |
| **⑩**（新门三门 · 第二波 22 条 + ③批次 +2 条 = **24 条**） | 档位申报逐字 **`tri tri tri`**（门③ 已升阻断）+ **门③ 命令串必带 `--strict-report`** + 三档三格各就各位 + 跨档成对断言「同一串 rc=1：阻断（门③）⇒ 退出码 1 · 只报告（⑨b 那步）⇒ REPORT 1 且退出码 0」 |
| **⑪**（③批次新增 · 9 条） | 本批 6 步的挂接纪律：步数 16 · 四只门脚本+两只自称门脚本按名上榜 · **0 个单竖线管道** · 工作目录全 = 仓根 · 档位都在表内且新步只用 `tri`/`tri-report` · **四档计数之和 = 步数** |

★ 两组的每条断言都走**真命令行 + 真退出码**（合成步骤），**不碰真目标**；闸本身的 `_judge`/`_exit_rc` 语义由路 D 那批 ⑧/⑨ 覆盖（§三 表）。

### 历史（路 D 那跑 · 25 步 · 2026-09-18 那两个时点）—— 原样保留，别当现状读

#### 史-① 三种跑法（路 D 时点 · 25 步）

| 跑法 | 步骤总数 | 通过 | 失败项数 | BLOCKED | **REPORT（只报告）** | 脚本 rc | 挂钟 |
|---|---|---|---|---|---|---|---|
| `--scope docs` | 5 | 1 | **2** | 1 | **1** | **1** | **3.70s** |
| 默认全量（`go rust pub tags docs`） | **25** | 21 | **2** | 1 | **1** | **1** | **108.78s**（25 步逐步耗时合计 107s） |
| 用法 `-h`（无 `--version` 这个参数） | 0（不跑步骤、无计数） | — | — | — | — | **0** | **0.63s** |

- **默认全量不是 0，如实报出**：因为 **D1 与 name 真红（rc=1）+ D3 报 BLOCKED（rc=2）** ——
  **没有为绿放宽任何判据**；D2（只报告）已从失败项里退出（详见下条）。
- 老 20 步在本轮真跑里 **20/20 PASS**（`go 12 · rust 3 · pub 4 · tags 1`）⇒ 本次改动对既有门禁**零回归**。
- 25 步里非 PASS 的只有 4 步：`name`(FAIL) · `D1`(FAIL) · `D2`(**REPORT**) · `D3`(BLOCKED)。
- 默认 `--list` ⇒ 「共 **25** 步」；`--scope docs --list` ⇒ 「共 **5** 步」（D2 行显示模式 `tri-report`）。

#### 史-② `--scope docs` 逐步状态（路 D 时点；`name`/`D1`/`D2` 现已由 docs 路修绿）

| 步骤 | 状态 | rc | 在跑的那件事（原文摘要） |
|---|---|---|---|
| `docs: meta --scope formal --missing=fail` | **PASS** | 0 | `OK：合规 19 篇（告警 2 条不阻断）`（M16 告警 2：type 与目录默认值不一致） |
| `docs: name --scope repo` | **FAIL** | 1 | FAIL：**1 个不合规命中**（另有 N5/N6/N7 告警与豁免计数） |
| `docs: freshness D1 引用路径存在` | **FAIL** | 1 | 计数：相对引用 399 · 过 381 · **断链=9**（命中域：外部 2 · 本地 18）⇒ **本地红 7 条** |
| `docs: freshness D2 引用 文件:行 有效（只报告）` | **REPORT** | 1 | 红 235 / 黄 53（跨域计数）；**本地红 69**（打印 40 + 「还有 29 条红」）· 本地黄 49；外部引用域命中 170 单列不进退码 |
| `docs: freshness D3 断链断锚` | **BLOCKED** | **2** | **空转**：main scope 语料 295 篇里 0 条带锚链接 ⇒ 不给结论 |

汇总行：`步骤总数: 5 · 通过: 1 · 失败项数: 2 · 不给结论(BLOCKED): 1 · 只报告(REPORT): 1` ⇒ rc=1。

#### 史-③ D2 只报告：前后对照 + 真目标成对探针

**前后对照（同一批 25 步、口径相同）**：路 D 那次（D2 走 `tri`）＝ 通过 21 · **失败项数 3** · BLOCKED 1 · rc=1；
本批 ＝ 通过 21 · **失败项数 2** · BLOCKED 1 · **REPORT 1** · rc=1 ⇒ **签名正是「D2 从失败项退出、改入只报告」**。

**真目标成对探针：同一串红、只换模式 ⇒ rc = 0 / 1**

默认 5 步/25 步跑法里 D1 与 name 同时红 ⇒ rc 无论如何都是 1，**D2 的影响在那两个跑法里观察不到**；
所以另做一对**真目标**探针（同一串真命令 `python3 scripts/gates/check-doc-freshness.py d2` 扫**真 docs 树**，步骤表只留 D2，
两份副本**只差该步的判定模式**）：

| 探针 | D2 的模式 | D2 那步自报 | 步骤总数 / 通过 / 失败项 / BLOCKED / REPORT | 脚本 rc | 挂钟 |
|---|---|---|---|---|---|
| A | `tri-report` | **rc=1 真红**（打印 40 条 + 「还有 41 条红」） | 1 / 0 / **0** / 0 / **1** | **0**（门禁全绿） | 1.46s |
| B | `tri` | 同上（同命令、同树） | 1 / 0 / **1** / 0 / 0 | **1**（门禁红灯） | 1.45s |

⇒ **真目标上、同一串红、只换模式：只报告 ⇒ rc=0、阻断 ⇒ rc=1** —— 与自检 ⑨b 的合成成对断言互为印证。
探针实现：`/tmp/r1-gates/probe-D2-{A,B}.sh` = 仓内脚本的**副本**，只做两处改动 —— ① 钉住 `REPO_ROOT`
（副本在 `/tmp`，否则 `precheck` 必失败）；② 步骤表只留 D2（B 再把该步模式改成 `tri`）。
**仓内脚本与真步骤表未被改动**（两份副本只在 `/tmp`）。
（D2 本地红数在两个时点间由 69 → 81，正是别的路正在改 docs 的痕迹 —— 本表数字都带时点。）

#### 史-④ D1 当时红 7 条（路 D 时点 · 逐条清单；**现已全绿**）

| # | 位置 | 目标 | 类别 |
|---|---|---|---|
| 1 | `docs/index-nav.md:29` | `00-总览/` | 红·断链 |
| 2 | `docs/index-nav.md:32` | `03-计划/` | 红·断链 |
| 3 | `docs/index-nav.md:33` | `04-实施/` | 红·断链 |
| 4 | `docs/index-nav.md:34` | `05-问题/` | 红·断链 |
| 5 | `docs/index-nav.md:35` | `06-版本/` | 红·断链 |
| 6 | `docs/site/nav.md:178` | `变更-v2.5.9.md` | 红·断链 |
| 7 | `docs/site/nav.md:179` | `../../01-设计/设计-文件浏览器虫茧-20260913.md` | 红·断链 |

另有 **2 条外部引用域断链**（D1 计数里的「外部 2」）—— 非本地域默认不进退码（`--strict-all` 才判）。
这 7 条**一条都没被放宽**：D1 仍是 `tri`，仍把 rc 拉成 1。

#### 史-⑤ `docs` 进默认集时每次提交多花多久（路 D 的逐命令计时）

`docs` scope 整体 **≈3.5s**（本次实跑 3.70s，含各门 `--self-test` ≈1.3s + 总控自检 ≈0.35s + 5 个门脚本净耗时 ≈2.6s）
⇒ `docs` 进默认集后，每次提交多花 **≈+2.6s 净 / ≈+3.5s 含脚手架**，相对 ≈105s 的全量基线 ≈ **+3%**。

## 五、默认 scope 集

```bash
# 脚本常量（`DEFAULT_SCOPES` / `GATE_SCOPE`）· main() 只引用常量，不写第二份：
DEFAULT_SCOPES=(…)   # 真源 = `scripts/gates/precommit-gates.sh` 顶层唯一赋值行（此处不再复抄名单，免得写漂）
GATE_SCOPE="gates"
```

⇒ `bash scripts/gates/precommit-gates.sh`（不带 `--scope`）的现跑步数**以现跑为准**（`--list` 末尾现印；
该跑记录 46 步）。下面几行给的是**各批累加口径**的来历（不是现读值）：
老 25 步（go 12 · rust 3 · pub 4 · tags 1 · docs 5）+ 第二波 12 步（go +5 · rust +3 · pub +1 · **gates 3**）
+ 收尾 2 步（go 的 shared/exportnames `gofmt -l`）+ **③批次 6 步**（docs +2 · pub +2 · **tools 1** · **slice 1**）
+ **2026-09-20 public 1 步**（`public` scope：公开面标记表门禁，见 §八）。
其中**只报告档 4 步**：`docs` 的 D2 · `docs` 的 glossary · `docs` 的 i18n-drift · `slice` 的探针步
（rc=1 只入清单、不进退出码；**rc=2 仍是 BLOCKED**）。
- 若要把 D2 恢复阻断：把该步模式从 `tri-report` 改回 `tri`（一行，且要先把存量债清掉）。
- 门③ **已升阻断**（③批次）：要临时只报告就摘掉 `--strict-report`（**别忘改回来**，自检 ⑩ 会红）。
- `--scope public --list` ⇒ 「共 1 步」（模式 `tri`）。
- `--scope gates --list` ⇒ 「共 3 步」（门③ 显示模式 `tri`）· `--scope docs --list` ⇒ 「共 7 步」·
  `--scope tools --list` ⇒ 「共 1 步」· `--scope slice --list` ⇒ 「共 1 步」。

## 六、本路（第二波）声明

- **只改两个文件**：`scripts/gates/precommit-gates.sh`（+ 本说明书同步更新）。**未碰** `docs/`、`core/`、`agent/`、
  `ui/`、`wall/`、`shared/`、`publish/`、`mcp/`、`gateway/`、`tools/` 任何文件；**未碰**任何门脚本
  （`check-*.py` 的判据一字未改 —— 本波只是**调用**它们）。
- **未做任何 git 操作**（未 `add` / 未 `commit`；入库由父代理统一做）。
- **未删步骤**：老 25 步的名字 / 命令串 / 模式 / 工作目录**一字未改、一条未删**
  （逐条比对：本轮把老 25 步的 `(scope, 模式, 名)` 拿 `--scope <老 scope> --list` 的输出现读对账，全中；
  `git diff -U0 -- scripts/gates/precommit-gates.sh` 里**没有被本波删掉的 `add_step` 行**）。
  现在的 scope 步数是**加过的**：go **17** · rust **6** · pub **5** · tags **1** · docs **5** · gates **3**（见 §四 ③）。
- **不接管道取 rc**：本波新增的 12 条命令串里 **0 个竖线**（自检 ⑩ 直接钉住），也没有任何一步落在脚本尾部软检查位。
- **没为凑绿填白名单 / 没放宽判据**：门① 的白名单一条没加（`whitelist.scripts` 仍空）；ui 的 fmt/clippy 真红照实进失败项。
- **只改了 `scripts/gates/gate-coverage.config.json` 的 `baseline` 一个数字**（74 → 69，附自述更新）+ 该文件里原来的两个白名单条目**未动**。
  ★ 该文件不在「只许改两个文件」的字面清单里，但它就是门① 的**入参清单**、且任务书 §1 明写「把 baseline 改成新值」——
  除 baseline 与自述外**没有任何判据改动**（基线只许下调、永不上调）。
- **只在 `/tmp` 试跑**：日志与自检夹具在 `/tmp/zerg-gates-w2/` 与 `/tmp/zerg-gates-selftest-*`；
  未装任何全局包、未起后台常驻进程、**未删任何仓内文件**（唯一删掉的是自己跑出来的构建散件 `scripts/exportnames/zerg-exportnames`，
  未跟踪 · 非仓内既有件）。
- **未做（留给父代理/后继路）**：见 §待拍。

## 待拍（本波逐条列出的、不由本路决定的）

| # | 待拍项 | 现况（实测） | 本路已做的 | 需要拍的是什么 |
|---|---|---|---|---|
| ① | **`ui` 的 `fmt` / `clippy` 要不要降为只报告** | 两步今天**真红**：`cargo fmt --check` rc=1（483 行 diff）· `cargo clippy -- -D warnings` rc=101（43 条） | 按 wall 三步**逐行对齐**用 `rc`（阻断档）⇒ 默认全量**多两个失败项**，如实报 | 二选一：(a) 认下这两个红、排一批 UI 侧格式/告警清理；(b) 降档。★ **机制事实**：`tri-report` 只吃 rc=1 —— clippy 的 **rc=101 属「异常码 ⇒ FAIL」**（第四档不许把它洗成「只是报告」）⇒ 要降 clippy 的档必须另设形态（不是改一个词的事） |
| ② | **还有 4 棵目录的脚本没有语法门** | 债务台账 §0 第 3 行列全 9 处：`mcp(9) gateway(9) publish(8) tools(4)` ✓ 本波已收 + `ui(2) zerg-evals(2) deploy(1) core(1)` **仍未收** | 按任务书**只收点名的四棵 + 两个顶层入口**（不顺手扩面） | 要不要把剩下 4 棵（尤其 `core/*.sh`、`ui/scripts/*`）也并进同一步（改 `ROOTS` 一行） |
| ③ | **`shared/` / `scripts/exportnames/` 要不要加 `gofmt -l` 步** | 两处 `gofmt -l .` 实测**零命中**（现在加 = 立即绿、近乎零成本） | 任务书只点名 build + vet(+test) ⇒ **没加** | 要不要补齐（与 core/agent 的两条 `gofmt -l` 对齐） |
| ④ | **`precheck()` 要不要把两个新 module 的 `go.mod` 也列入前置** | precheck 现验 5 件（core/agent 的 go.mod · wall/ui 的 Cargo.toml · publish/whitelist.txt） | **没改** —— 改了会让 `scripts/gates/check-gate-coverage.py` 里那句「precheck 要 …五件」的报错提示过期，而**那个文件不在本路允许改动面内** | 要么同时改两处（含门① 的提示文字，属另一路的文件面），要么维持现状（缺件时表现为 go 报错 ⇒ FAIL，而不是 BLOCKED） |
| ⑤ | **三只门的说明书里「本波不挂」已过期** | `check-gate-coverage.md` 等三份写「与既有门的接口（**本波不挂**；第二波由父代理统一挂进）」 | **没改**（不在本路允许改动面内） | 三份 .md 的属主路改一句「**已挂**：`gates` scope · `tri`/`tri-report`」 |
| ⑥ | **`ui/Cargo.lock` 被 cargo 顺带同步** | `zerg-ui` 版本 `2.5.9 → 2.5.10`；`ui/Cargo.lock` mtime = **22:48:53**，正落在本路第一次跑 `ui` 的 `cargo clippy`（22:4x）窗口内 ⇒ **本路跑 cargo 时 Cargo 自己写的**（`Cargo.toml` 早已是 2.5.10，锁文件落后一格）。与 `wall/Cargo.lock`（第一波那批 cargo 跑同步的，mtime 22:43:20）**同族 · 机械同步物** | 未回退、如实报出（`git status` 里它是 ` M`，不是本路手改） | 入库时把它算作机械同步（门② 明写不管锁文件）；若要回退，`git checkout -- ui/Cargo.lock` 会在下一次跑 ui 步时被再写一遍 |

## 七、③批次（2026-09-18 收尾二）：门③ 存量清偿 + 升阻断 + 两个新 scope

> 本节是 **③批次**的自查节。上面 §一–§六 是**路 D / 第二波 / 收尾一**的原文（一字未改，只有被 ★ 行点名的
> 计数/档位处同步）。本批**新挂 6 步**并**改 1 处既有步骤的档位**（门③）。

### ① 改了哪些步骤（逐条可验收）

| # | 步骤 | scope | 模式 | 命令（工作目录 = 仓根） | 首跑 rc（真目标 · 现跑） |
|---|---|---|---|---|---|
| 新 1 | `docs: glossary 术语表 zh+en（只报告）` | `docs` | `tri-report` | `python3 scripts/gates/check-glossary.py` | **1** ⇒ `REPORT` |
| 新 2 | `docs: i18n-drift 双语漂移（阻断）` | `docs` | `tri`（2026-10-13 由 `tri-report` 升 · 见 ⑧） | `zerg gate check check-i18n-drift` | **2** ⇒ **`BLOCKED`**（真拦 · 与档位名一致） |
| 新 3 | `edit-assert --self-test（16 条成对负控）` | `pub` | `tri` | `python3 scripts/docs/edit-assert --self-test` | **0** ⇒ `PASS` |
| 新 4 | `mutate-scan --self-test（26 条成对负控）` | `pub` | `tri` | `python3 scripts/gates/mutate-scan --self-test` | **0** ⇒ `PASS` |
| 新 5 | `tools: 工具版本三处一致（台账/文档抬头/履历）` | **`tools`（新 scope）** | `tri` | `bash scripts/gates/check-tool-version-sync.sh` | **0** ⇒ `PASS` |
| 新 6 | `slice: 切片合同探针集 + 混淆矩阵门槛（只报告）` | **`slice`（新 scope）** | `tri-report` | `zerg gate check check-slice --probe` | **0** ⇒ `PASS` |
| 改 1 | `门③ 接线：scripts 门脚本有没有被闸调用（阻断）` | `gates` | **`tri`**（原 `tri-report`） | `zerg gate check check-wired-scripts --strict-report`（**加开关**） | **0**（A 命中 **0**）⇒ `PASS`；命中即 `FAIL` |

- **两个新 scope 都进默认集**（`DEFAULT_SCOPES`，`main()` 与自检 ⑩/⑪ 共用同一来源）——
  新挂的步若不在默认集里跑，「上岗」就只是文件里的一行字。
- **硬要求逐条守住**：6 条命令串**无管道**（自检 ⑪ 直接钉 `grep -cE '(^|[^|])\|([^|]|$)'` = 0）·
  全部是 `build_steps()` 里的**一等步骤**（**不在**脚本尾部那个软检查位）· 工作目录一律仓根 ·
  6 步都进 `results.tsv` 计数（自检 ⑪ 的「四档计数之和 = 步数」那一条）。
- **发布闸侧另挂 2 步**（不进提交闸默认集，在 `scripts/build/publish-preflight.sh` 里）：
  **闸②b** `check-hardcoded-private-paths.py`（紧跟闸② 私有面）· **闸⑥** `check-manifest-freshness.py --strict`
  （发布制品清单新鲜度；缺件 ⇒ `BLOCKED`，见 ⑤）。两处的现跑与负控见 `scripts/gates/check-wired-scripts.md` §五之一。

### ② 默认全量复跑（本机 · 2026-09-18 23:52–23:56）

命令：`bash scripts/gates/precommit-gates.sh --outdir /tmp/zerg-gates-b3`（挂钟 = 前后 `date +%s` 差；**不接管道取 rc**）。

| 步骤总数 | 通过 | 失败项数 | BLOCKED | REPORT | 脚本 rc | 挂钟 |
|---|---|---|---|---|---|---|
| **45** | **42** | **0** | **2** | **1** | **2** | **233s** |

汇总行（脚本原文）：`步骤总数: 45 · 通过: 42 · 失败项数: 0 · 不给结论(BLOCKED): 2 · 只报告(REPORT): 1` ⇒ rc=2。

★ **末次复跑（同一批改动的**最终状态**）**：`--outdir /tmp/zerg-gates-final` ⇒
**45 · 通过 42 · 失败 0 · BLOCKED 2 · REPORT 1 · rc=2 · 挂钟 181s**（两组数字完全一致，只差挂钟 ——
第一次 233s 含冷一点的 cargo 目标树，第二次 181s 是暖跑）。逐 scope 从 `results.tsv` 分组数：
`go 19=PASS19 · rust 6=PASS6 · pub 7=PASS7 · tags 1=PASS1 · docs 7=PASS4/BLOCKED2/REPORT1 · gates 3=PASS3 ·
tools 1=PASS1 · slice 1=PASS1`。

**非 PASS 的 3 步（逐条原文摘要；**没有为绿放宽任何判据**）**

| 步骤 | 状态 | rc | 原文摘要 | 归因 |
|---|---|---|---|---|
| `docs: freshness D3 断链断锚` | **BLOCKED** | 2 | 空转（main scope 语料 0 条带锚链接） | **存量**（上一批就有；非本批引入） |
| `docs: glossary 术语表 zh+en（只报告）` | **REPORT** | 1 | T1 阻塞档 0 · **T2 术语档 3 处**（全在 `docs/zh/概念-虫卵与孵化.md`：正名「虫卵」）· T3 0 | 本批新挂；`rc=1` 正落「只报告」那一格 ⇒ **不进退出码** |
| `docs: i18n-drift 双语漂移（阻断）` | **BLOCKED** | 2 | 相① 缺 en 侧 **9 页** · 相② **1 篇**译页 `source_commit` 过期 · 相③ 缺注释 0 | 本批新挂；`rc=2` 是「阻塞相失败」= **真拦**（2026-10-13 拍板把档位名改成真拦 · 名与行为自此一致，见 ⑧），红照实进清单 |

**逐 scope 步数自证（`--list` 与单 scope 跑，现读）**

| scope | 步数 | 本批变化 | 单跑 PASS/FAIL/BLOCKED/REPORT | rc | 挂钟 |
|---|---|---|---|---|---|
| go | **19** | 不变（上一批 +2 gofmt） | — | — | — |
| rust | 6 | 不变 | — | — | — |
| pub | **7** | 4+1（外围语法）+ **2（本批：edit-assert · mutate-scan 各自检）** | — | — | — |
| tags | 1 | 不变 | — | — | — |
| docs | **7** | 5 + **2（本批：glossary · i18n-drift）** | **4/0/2/1** | **2** | 4s |
| gates | 3 | 不变（门③ 只改档位） | **3/0/0/0** | **0** | 10s |
| **tools** | **1** | **新增**（工具版本三处一致） | **1/0/0/0** | **0** | 2s |
| **slice** | **1** | **新增**（切片合同探针集） | **1/0/0/0** | **0** | 1s |
| **默认全量** | **45** | 39 + **6** | **42/0/2/1** | **2** | **233s** |

**成本（本批 6 步在默认全量里的逐步骤耗时，现读 `results.tsv`）**：
edit-assert **5s** · mutate-scan **24s** · glossary 0s · i18n-drift 0s · tools 0s · slice 0s ⇒ **合计 ≈29s**
（相对上一批 39 步 ≈190s 的基线，本批的真实增量主要在 mutate-scan 自检那 24s）。

### ③ 门③ 真目标复跑（升阻断后）

    zerg gate check check-wired-scripts --strict-report   ⇒ rc=0
      【结论】A 命中 0 · B 未登记 0 · 配置错 0（已挂门脚本 25 只）
    zerg gate check check-wired-scripts --self-test        ⇒ rc=0 · 16/16 通过

（升档前的首跑是「A 命中 8 · B 未登记 0」；前后对照与「同一夹具同命中、只换开关 ⇒ rc 0/1」的成对证据
见 `scripts/gates/check-wired-scripts.md` §五之一。）

### ④ 自检（`--self-test` ⇒ rc=0）

| 项 | 实测 |
|---|---|
| `bash scripts/gates/precommit-gates.sh --self-test` | **rc=0** · 断言 **79 条全过**（`✓` 行计数 = 79）· 失败 0 条 |
| **⑩ 的 ③批次 +2 条** | 档位申报逐字 **`tri tri tri`**（门③ 升阻断）+ **门③ 命令串含 `--strict-report`**（漏了 ⇒ 红）+ 跨档成对 |
| **⑪（新增 9 条）** | 本批 6 步的挂接纪律：步数 16 · 点名脚本上榜 · **0 个单竖线管道** · 工作目录 = 仓根 · 档位在表内且新步只用 `tri`/`tri-report` · **四档计数之和 = 步数** |

### ⑤ 本批待拍（不由本批决定 / 已查实但需一句话令）

| # | 待拍项 | 现况（实测） | 本批已做的 | 需要拍的是什么 |
|---|---|---|---|---|
| ⑦ | **发布闸 闸⑥ 的「缺件 ⇒ BLOCKED」要不要照此长期化** | 真镜像树 `$D` 没有同一版的 `manifest.json`（找过 `$D/manifest.json` · `dist/<ver>/release/manifest.json` · `dist/<ver>/manifest.json`，`<ver>` 取自被推的那棵树）⇒ 现在会 `BLOCKED`（rc=2 ⇒ **不许推**） | 按「缺件 ≠ 绿」实现（**不是**静默跳过、也不是 FAIL）；正/负控夹具已验证（缺件 ⇒ BLOCKED · 新鲜同源 ⇒ rc=0 · `dirty=true` ⇒ rc=1） | 二选一：**(a)** 推之前先 `scripts/build/pack-release.sh` 出同版清单（本闸按现形态长期化）；**(b)** 给 `publish-preflight.sh` 传第二个参数（制品目录）—— 后者改的是用法，不在本批允许改动面内 |
| ⑧ | **`check-i18n-drift` 的 rc=2 语义错位**（**2026-10-13 已拍 · 落定**） | 它的三档是 `0` 干净 / `1` 告警（相③）/ **`2` 阻塞相失败**；仓内三档把 `2` 定义为**「不给结论」** ⇒ 「真红」与「不给结论」在同一条命令上共用 `2`（两义未分） | 原按门③ 现读建议挂上（`docs` scope · `tri-report`），一个字没改它 | **拍定（账 `GAP-20261003-03`）：走「把档位名改成真拦」**——① 该步档位名由「只报告」统一为「阻断」（`tri-report` → `tri`，判据/退码/命令串一字未改）；② 那 9 页缺 en 侧按同拍板**登记豁免并留痕**（`docs/zh/README.md` §6），**判据一格未放宽**（新缺一侧仍照红）。★ 副作用照实记账：升 `tri` 后相③ 的 `rc=1` 由「只报告」变为**计失败项** |
| ⑨ | **`slice` 步要不要升 `tri`** | `check-slice --probe`（Go 半 `core/cmd/zerg/check_slice.go`）现跑 rc=0 · 0.05s · 探针 36 条（假绿 0 / 假红 0.0%）；门③ 的现读建议是「成本未标定 ⇒ 起步只报告」 | 起步 `tri-report`（`PASS`） | 要不要升 `tri`（改一处模式；升了之后探针失守即红） |
| ⑩ | **门① 的 scripts 基线没同步下调** | 本批新挂 6 条脚本进「档① 真被某步跑」⇒ 门① 的「档③ 查无此名」命中数下降，而 `scripts/gates/gate-coverage.config.json` 的 `baseline` 保持原值（现跑 门① rc=0 · 未超基线） | **没改**（那个文件不在本批允许改动面内） | 要不要随手把基线按新命中数下调（棘轮口径：只许下调、永不上调 ⇒ 现在只是留了余量，不影响判据） |
| ⑪ | **公开树（镜像）侧未复跑** | 公开树白名单里**没有 `docs/`**（只有 `publish/docs/*` 映射过去的几篇）⇒ 新挂的 `docs` 两步在公开树里会红：`check-glossary.py` 扫到 0 篇 ⇒ ~~rc=3（异常码 ⇒ `FAIL`）~~ **rc=2（⇒ `BLOCKED`，不给结论）—— 2026-09-20 已统一（承接项第 4 条）**；`check-i18n-drift.sh` 同族亦已统一 | 本批**未做镜像**（发布暂缓；也不许 git 操作），所以这是**推断 + 现读白名单**得出的结论，未实跑 | 要不要在公开树侧给这两步做排除/换挂（属发布面），或把 `docs/zh|docs/en` 纳入公开面——**两条都超出本批允许改动面** |

### ⑥ 本批声明

- **只改 3 个脚本 + 各自的说明书**：`scripts/gates/precommit-gates.sh`（+ 本 .md）· `scripts/gates/check-wired-scripts.py`
  （+ 其 .md：**只改挂接说明**，判据/退码/白名单一字未改；★ 该 py 后于 2026-10-08（退役批9 · DEV-2013）真搬 Go 退场 ⇒ 现役 = `core/cmd/zerg/check_wired_scripts.go`）· `scripts/build/publish-preflight.sh`（**只增两道闸步** +
  一个 `BLOCKED` 计数）。
- **未碰**：`ui/` · `docs/` 其它正文 · 任何门脚本的**判据** · `publish/` 其它件；**未做任何 git 操作**；**未删任何步骤**。
- **唯一被改动的既有步骤** = `gates` 的门③：模式 `tri-report` → `tri`、命令串**增加** `--strict-report`、
  名字里的档位标注「只报告」→「阻断」（步骤身份/scope/工作目录/门脚本判据都没动）。
- **没为凑绿填白名单 / 没加 allow / 没放宽判据**：门③ 的 `WHITELIST` 一条未加（仍是 4 条）；
  i18n-drift 的 9 页缺 en 侧与 1 篇过期、glossary 的 3 处术语档**照实进清单**。
- **只在 `/tmp` 落件**：日志 `/tmp/zerg-gates-b3*` · 夹具 `/tmp/wired-pair` · `/tmp/pf6-fx-*` · `/tmp/hcp-negctl`
  （未装任何全局包、未起常驻进程、未删仓内文件）。

## 八、2026-09-20 承接项「脚本公开面：标记表 + 机械门禁」（新 scope `public` · 进默认集）

来源：`Zerg-docs/项目文档/v2.5.10/变更-v2.5.10.md` §「脚本公开面：标记表 + 机械门禁」（Mr2109 2026-09-20 拍板「好」）。

### ① 新增了哪些件（逐条可验收）

| 件 | 是什么 | 判据/口径 |
|---|---|---|
| `scripts/公开标记.tsv` | **标记表**（逐文件 `文件 → public: yes|no → 理由`；风格对齐 `docs/术语表.tsv`） | 101 行（**该批时点**：表头 1 + 数据 100 = `scripts/<域>/` 面的全部件；另 1 行 = 本门脚本自身）<br>★ **2026-09-21 现跑**（本节外的一处过期数字，机器可算）：**118 行** = 表头 1 + 数据 **117**（`public=yes` **10** · `public=no` **107**）—— 表随 `scripts/` 面长大而长大，判据（悬空 / 漏登记 / 私有面三条）一字未改 |
| `scripts/gates/check-public-marks.py` | **机械门禁**（判据与用法写在该脚本文件头） | 详见下「② 三档」 |
| 新 scope `public` · 1 步 | `public: 公开面标记表 + public=yes 私有面扫描（阻断）`（模式 `tri` · 工作目录 = 仓根 · **不接管道**） | 进 `DEFAULT_SCOPES`（挂上但默认跑不到 = 假覆盖，同自检 ⑩ 的口径） |

### ② 三档判据（写死在门脚本里，读侧可复算）

```
A 表自身不合规 ⇒ rc=2 不给结论：缺表 / 空表 / 表头不符 / 字段数不符 / 文件列空 /
                路径写法不是仓相对 / public 非 yes|no / 理由空 / 同一件重复登记
B 违规 ⇒ rc=1 红：
  B1 悬空登记（表里点名、盘上无此件）
  B2 漏登记（`scripts/<域>/` 面里有件没进表 —— 面 = 分域第二段的 9 个域，
     排除域 exportnames/sandbox-probes 同 check-wired-scripts / check-doc-name 口径；
     第三棵 253 已于 2026-09-20 退役删除（T-56 决议⑤），两处名单同批收成两棵）
  B3 私有面：**public=yes 的件**里出现私有 IP / 绝对路径 / 账户 / 令牌模式（逐条点名模式 + 行号 + 片段）
       ★ 只判 public=yes 的面；★ 不给注释豁免（公开面 = 整件字节）
```

### ③ 「导出公开面时按表过滤」的说明（不搬物理文件；沿用既有「白名单 + 路径映射」）

1. 导出器（`scripts/build/publish-public.sh` + `publish/whitelist.txt` + `publish/mirror-public-lib.py`）
   在 scripts/ 面**只取表里 `public=yes` 的行**；`public=no` 与未登记的件一律不进导出。
2. 路径映射照旧（`map_path()`）：公开树里脚本仍落 `scripts/<域>/<名>` ⇒ 表里的路径**直接可用**（无需二次换算）。
3. 本门挂在提交闸（本 scope）⇒ 表与件一旦不一致（悬空 / 漏登记 / public=yes 面有私有面）**在提交前就拦下**，
   不再靠「导出前记得跑一遍」。

### ④ 现跑数字（2026-09-20 · 本机）

```
$ python3 scripts/gates/check-public-marks.py
表：…/scripts/公开标记.tsv（101 行 · public=yes 9 · public=no 92）· 面：scripts/<域>/ 101 件
B1 悬空登记 0 处 · B2 漏登记 0 处 · B3 public=yes 面里的私有面 0 处  ⇒ 全绿 rc=0
```

`public=yes` 9 件（A 类 = 构建/安装/启动链，逐条带理由在表里）：`build-all.sh` · `build-wall.sh` ·
`pack-release.sh` · `start-watchdog.sh` · `start-zerg-core.sh` · `start-zerg-ui.sh` · `setup-zerg.sh` ·
`watchdog.sh` · `zerg-core-daemon.sh`。

**分类不是拍脑袋**（这条数字就是证据）：`public=no` 的 92 件里有 **21 件真含私有面**（合计 **180 处**命中：
私有卷路径 / 家目录 / 机型名 / Gitee 账号…）⇒ A/B 分界与「是否暴露私有面」这条判据一致。

### ⑤ must-fail / 自检（本门自带，**同件交付**）

- ★ **2026-09-21 公开线④ 起本门是 23 条**（`16 → 23`：新增 ⑰–㉓ 七条 **D 档**「产出树 ⨯ 标记表」用例 ——
  含 3 条 must-fail + 2 格「不给结论」+ 1 正控 + 1 反向控制；逐条见 §十二②）。下面这段是**该批（16 条）的原文**，保留为历史读数：

- `--selftest` **16 条成对负控**（合成夹具，不碰真目标）：4 条 must-fail（public=yes 面分别塞内网 IP /
  私有卷绝对路径 / 账户与机型名 / GitHub 令牌 ⇒ **必红且点名模式与行号**）+ 2 条区分度负控
  （同一段坏文本放进 `public=no` 面必须绿；把私有面模式表关掉后那条 must-fail 必须**退回绿**）。
- 真目标 must-fail（父级复核用，原文见交付报告）：把 `scripts/calib/calib-local-model.sh` 临时改成 `public=yes`
  ⇒ `B3 public=yes 面里的私有面：5 处`（点名「用户家目录绝对路径」1 处 + 「机群机型名」4 处，逐条带行号）· `rc=1`；
  改回 ⇒ `rc=0`（表 sha256 逐字节复原）。

### ⑥ 本批声明

- 只增件、只增步：`scripts/公开标记.tsv` · `scripts/gates/check-public-marks.py` · 本 `.md` 的 §八 ·
  `scripts/gates/precommit-gates.sh`（+1 scope/+1 步/+自检 ⑫/注释与用法行）。**没有改任何既有步骤的判据**。
- **未碰** `gateway/fleet.yaml` · `publish/` 任何件（导出链只写说明、**不实现**、不搬物理文件）· `bin/` ·
  `ui/` · 其它门脚本的判据；**未做任何 git push**。
- 表里 `public=yes` 的 9 件**为什么可以开源**逐条写在表的「理由」列（可复核）；标 `no` 的件不因本门被判据约束
  —— **本门不代替全仓其它门**（私有面全扫仍是 `check-history-secrets.py` / `check-public-tree-private.py` 的活）。

### ⑦ 本批销案/新增待拍

- **待拍 ⑪（公开树侧 rc=3）已部分销案**：`check-glossary.py` 与 `check-i18n-drift.sh` 的 `rc=3` 已统一成 `rc=2`
  ⇒ 公开树（无 `docs/` 面）里落 **BLOCKED（不给结论）**而不是 `FAIL`（承接项「术语表只有一份」第 4 条）。
- **待拍 ⑧（i18n-drift 的 rc=2 语义错位）已于 2026-10-13 拍定落定**（账 `GAP-20261003-03`）：走「把档位名改成真拦」——该步名由「只报告」统一为「阻断」、档位 `tri-report` → `tri`（门脚本判据/退码一号没改）；9 页缺 en 侧**登记豁免并留痕**、判据一格未放宽。★ 本节原记「本次只统一了『异常/空转』那一档」仍成立，新增的是「阻塞相失败」这一档的**命名统一**
  这件事**未动**（属门脚本本体判据，需一句令）。
- **新增待拍**：`public` 步要不要在**导出前**再加一道「按表过滤」的机械断言（本批只写说明、未实现导出侧过滤——
  导出链改动不在本批允许改动面内）。

## 十、2026-09-21 发布闸：`release` scope（新 · **进默认集** · 16 步）

> 来源：`Zerg-docs/调研/调研-发布前检查-20260921.md` §11 的 33 条检查项 · Mr2109 2026-09-21 拍板
> （§13b P1「复用 `--scope release`，不新立命令」· P3「沿用 0/1/2，**明写 2 也拦**」）。
> 设计稿（分档 / 挂点 / 退码 / 缺口的唯一说法）：`Zerg-docs/项目文档/v2.5.10/设计-发布闸-v1.0.md`。

### ① 探针（放最前，先不说结论）

```bash
cd "/Volumes/AHZ/00 项目/模型类/Zerg"
bash scripts/gates/precommit-gates.sh --scope release --list   # 看这 16 步与逐步档位
bash scripts/gates/precommit-gates.sh --scope release          # 真跑（B10 全历史审计 ≈150s，其余秒级）
zerg gate explain 'release: B15 公开面标记表合规（阻断）'        # 命令面侧的逐条讲解
```

### ② 16 步与逐步档位（**两跑的实测数字见 ③**）

| # | 步 | 对应 §11 | 档位 | 为什么是这个档 |
|---|---|---|---|---|
| 1 | `release: B1 工作树无并行半成品（core/agent/ui/wall）（只报告）` | B1 | `tri-report` | 它今天**必红**（开发期工作树总有未提交改动）⇒ 起步只报告；发布前那一刻它才是绿的 |
| 2 | `release: B3 版本真源四处同版（阻断）` | B3 | **`tri`** | 首跑 rc=0 ⇒ 升阻断 |
| 3 | `release: B4 标签名与版本真源匹配（阻断）` | B4 | **`tri`** | 首跑 rc=0 ⇒ 升阻断（本地不在 tag 上时只判版本面并**打印**为什么跳过标签面） |
| 4 | `release: B5 制品打包形状（pack-release --verify）（只报告）` | B5 | `tri-report` | 缺制品目录 ⇒ `BLOCKED`（**缺件 ≠ 绿**）；先只报告，等有真制品目录再升 |
| 5 | `release: B6 逐件 sha256 与清单相符（只报告）` | B6 | `tri-report` | 同上 |
| 6 | `release: B7a arm64 四件逐件验签（P4 即刻拦）（阻断）` | B7（一半） | **`tri`** | 首跑 rc=0 ⇒ 升阻断；P4 拍板：arm64 四件**即刻拦** |
| 7 | `release: B7b 跨架构三件签名（P4 先报告）（只报告）` | B7（另一半） | `tri-report` | 今天**必红**（跨架构三件无签名）⇒ P4 拍板「先报告」 |
| 8 | `release: B8 子端机群版本一致（名册混版即红）（只报告）` | B8 | `tri-report` | 今天真红（`zerg doctor` 名册 `FAIL`：`healthy_count=1 · unhealthy_count=1` · 混版不许当健康）⇒ 先报告 |
| 9 | `release: B9 发布面同步（两器排除口径一致）（阻断）` | B9 | **`tri`** | 首跑 rc=0 ⇒ 升阻断 |
| 10 | `release: B10 公开面全历史敏感审计（只报告）` | B10 | `tri-report` | 今天真红（历史提交 `723ffe37ba` 的 `limits_test.go` 合成夹具被扫成「疑似明文口令」）⇒ 先报告；**升它之前必须先治那一笔** |
| 11 | `release: B11 占位符截断残留 = 0（只报告）` | B11 | `tri-report` | 缺产物目录 ⇒ `BLOCKED` |
| 12 | `release: B12 产物树私有面 = 0（只报告）` | B12 | `tri-report` | 同上 |
| 13 | `release: B13 私有源树写死私有绝对路径 = 0（阻断）` | B13 | **`tri`** | 首跑 rc=0 ⇒ 升阻断 |
| 14 | `release: B14 发布前总闸（八闸成编 · 缺件也拦）（只报告）` | B14 | `tri-report` | 缺产物目录 ⇒ `BLOCKED` |
| 15 | `release: B15 公开面标记表合规（阻断）` | B15 | **`tri`** | 首跑 rc=0 ⇒ 升阻断 |
| 16 | `release: R9 脱敏探针集读数（只报告 · 跳 fuzz）` | R9 | `tri-report` | §11 的**报告档**条目（fuzz 秒数给 0 = 跳过短时 fuzz：分钟级，属发布前 `--full` 子档） |

**33 条里没挂成步的（**登记，不许当绿** ✗ —— 理由逐条写在脚本 `release)` 分支的注释里）**：

- **B2「全量档门禁全绿」= 结构性**：本 scope 就挂在同一个总控里 —— 你正在跑的那次全量的 rc 就是它；
  再嵌一条 `precommit-gates.sh` 是**自递归**。⇒ 不挂步。
- **R1–R6（文档面 6 条）**：由既有 `docs` / `devdocs` scope 与门⑫ 覆盖（同一判据**不许两份实现**）。
- **R10（依赖读数）· R11（可复现性读数）**：今天**没有判据**，挂步只能恒 `BLOCKED` ⇒ 只登记（设计稿 §十 记「未标定」）。
- **R12（制品矩阵缺件 / 幽灵服务）**：由 `zerg build show --all` 与 `zerg doctor` 的「回收候选」行各自覆盖。

### ③ 两跑实测（2026-09-21 · 本机 · 数字原样）

| 跑法 | 步骤总数 | 通过 | 失败项数 | BLOCKED | REPORT | 脚本 rc |
|---|---|---|---|---|---|---|
| **首跑（全部 `tri-report`）** | **16** | **7** | **0** | **5** | **4** | **2** |
| **升阻断后（6 步 → `tri`）** | **16** | **7** | **0** | **5** | **4** | **2** |
| 坏制品目录探针（`ZERG_RELEASE_DIR=/tmp/rel-fx` · `tri` 版） | 16 | **9** | **0** | **1** | **6** | 2 |

汇总行原文（升阻断后那跑）：`步骤总数: 16 · 通过: 7 · 失败项数: 0 · 不给结论(BLOCKED): 5 · 只报告(REPORT): 4`
⇒ `⇒ 无失败项，但有 5 步「不给结论」（BLOCKED · rc=2）：**不许当绿**、也不按「错」计`。

- **5 格 BLOCKED 全是「缺件」**：`B5/B6/B11/B12/B14` —— 逐条原文都是
  `缺产物目录 …/dist/2.5.10/release ⇒ 不给结论（缺件 ≠ 绿）`。**不是绿**。
- **4 格 REPORT 是真红**：`B1`（工作树有未提交改动）· `B7b`（跨架构三件无签名）· `B8`（子端名册混版）·
  `B10`（历史那一笔敏感扫描命中 · 149s）。
- **两跑四数相同**是**预期**：升阻断只改「rc=1 怎么记账」，而这 16 步入今天**没有一条 rc=1**（红的都落 rc=2 或缺件）。
  ⇒ 升阻断的**牙**要用**故意的 rc=1** 才看得见 —— 见 ④。

### ④ must-fail（本档的牙 · 逐条现跑）

| 探针 | 喂什么 | 断言 | 实测 |
|---|---|---|---|
| **A 真红（坏制品目录）** | `/tmp/rel-fx/checksums.txt` 里写一个全 0 的 sha，指向一个真件 | B6 的**判据**必须红 | `--step 'release: B6 …（只报告）'` ⇒ 步内原文 `zerg-core-darwin-arm64: FAILED` · `shasum: WARNING: 1 computed checksum did NOT match`（**命令真退 1**）；该步落 `REPORT`、`--step` 面 rc=0 —— 这正是「只报告档」该有的样子 |
| **B 区分度（同一串红、只换档位）** | 同上那棵坏目录，跑**整个 scope** | 红进清单、**不改退码** | `PASS 9 · FAIL 0 · BLOCKED 1 · REPORT 6`（B5/B6/B14 由 `BLOCKED` 转 `REPORT`）⇒ 报告档**确实不拦** |
| **C 结构（档位申报）** | 步骤表本身 | `--list` 里逐行档位与 ② 的表**逐字一致** | 见 ② （16 行） |

★ **本档**的**已知 must-fail 缺口**（如实记账，不许当绿）：`B1` / `B7a` / `B7b` / `B8` 四条内联判据
**没有独立负控** —— 要构造它们的反例就得动**生产件的签名**或**机群版本**，那正是本仓禁止的动作
⇒ 只保留 ④-A 那一条（`B6` 的真红）。**何时补**：给 `release` 档照 ⑩/⑫ 的形态加一组 **`⑱` 自检断言**
（把 16 步的档位申报与三格计账做成合成步骤），**未排期**。

### ⑤ 本批声明

- **只改一个脚本 + 本 .md**：`scripts/gates/precommit-gates.sh`（`release)` 分支 + `DEFAULT_SCOPES` 追加 `release`
  + 自检 ⑫/⑰ 两处**期望值**随步数上调 · 逐条注明原因）。**未改任何既有步骤的名字/命令串/档位/工作目录**。
- **两处自检期望值上调是必须的**（不上调 = 自检红 = 拒绝跑真目标）：`⑫ 默认集真跑时带上这一步` `1 → 2`
  （release 的 B15 也按名调用 `check-public-marks.py`）· `⑰ …表静默变小 ⇒ 红` `60 → 76`（全表 +16 步）。
- **未改**任何门脚本的判据 · **未碰** `core/` `agent/` `ui/` `wall/` `publish/` · **未做任何 git push**。
- **生产零改动**：本批**没有**换件、**没有**重启主控/子端/UI、**没有**删任何文件（只读 + `/tmp` 夹具）。
- **旧账不变**：46 步口径的 `已配 19 · 未配 27` 与 §九③之二 的 60 步口径 `已配 33 · 未配 27` **都保留**；
  本次新增的 16 步**不在那两张表里**（它们不是「门脚本步」而是「调用既有门 + 内联判据」），
  其 must-fail 单独记在本节 ④。

## 九、2026-09-20 承接项「门禁挂出口 + must-fail 补齐」

来源：`Zerg-docs/项目文档/v2.5.10/变更-v2.5.10.md` §「门禁挂出口 + must-fail 补齐」（Mr2109 2026-09-20 拍板「好」）。

### ① 出口②：git hook（新增 `.githooks/pre-commit`）

| 项 | 内容 |
|---|---|
| 挂法（一次性 · 本地） | `git config core.hooksPath .githooks`（hook 随仓走，但 git 默认只读 `.git/hooks/` ⇒ 换机/克隆后重跑这一句；撤销 `git config --unset core.hooksPath`） |
| 本机现状 | `git config --get core.hooksPath` ⇒ `.githooks`（本批已设） |
| 跑什么 | `bash scripts/gates/precommit-gates.sh --fast`（**快速档**，见 ②） |
| 口径 | ① 只看真退出码：`rc=0` 放行 · `rc=1` 拦住 · **`rc=2` 也拦住**（不给结论 ≠ 绿）；② 不通过时打印日志目录（一步一文件）+ 复核命令；③ 绕行必须**显式** `git commit --no-verify` |
| 缺件 | 找不到 `scripts/gates/precommit-gates.sh` ⇒ **rc=1 拦下**（缺件不许静默放绿，与 `precheck` 同口径） |

**实测「故意喂错能被拦下」**（真 `git commit`，不是直跑脚本）：临时把 `scripts/_negctl-probe.py`（第 2 行 `def broken(:`）`git add` 后提交 —— 原样输出：

```text
FAIL    scripts/*.py + scripts/*/*.py 语法（ast.parse） 1     0s
      | ✗ scripts/_negctl-probe.py: invalid syntax (_negctl-probe.py, line 2)
── 状态计数：PASS 23 · FAIL 1 · BLOCKED(不给结论) 0 · REPORT(只报告) 1 ──
步骤总数: 25 · 通过: 23 · 失败项数: 1 · 不给结论(BLOCKED): 0 · 只报告(REPORT): 1
✗ pre-commit **拦下本次提交**（快速档 rc=1）—— 逐条看上面报红/不给结论的步骤
```

⇒ `git commit` 退出码 **rc=1** · **HEAD 未变（未产生提交）** · 探针件已删、未留残留（`git status` 复核）。
正侧（干净工作树）：`bash .githooks/pre-commit` ⇒ `✓ pre-commit 通过（快速档 rc=0）⇒ 放行本次提交`（11.7s）。

### ② 「快速档」（`--fast` · `FAST_STEPS` = **唯一来源**）

选取口径：**便宜（实测 ≤2s）且与「刚改的东西」直接相关**。名单写死在 `scripts/gates/precommit-gates.sh` 的 `FAST_STEPS` 数组里，
`--fast` 按**名字**（不是序号）去步骤表里挑，**找不到 / 命中数 ≠ 名单数 ⇒ rc=2 拒绝给结论**（防「静静变小」）。

| # | 步 | 本次实测 |
|---|---|---|
| 1–4 | `gofmt -l core` · `gofmt -l agent` · `gofmt -l shared` · `gofmt -l scripts/exportnames` | 0–1s（4 条） |
| 5–10 | `core/agent: darwin build` · `core/agent: go vet` | 0–2s（4 条） |
| 11–16 | `shared/exportnames: build` · `shared/exportnames: go vet` | 0–1s（4 条） |
| 17–18 | `cargo fmt --check`（wall）· `ui: cargo fmt --check` | 0s（2 条） |
| 19–23 | 五条脚本语法步（`scripts/**` 的 sh/py/无后缀 + `check-shell-unicode-vars.py --check` + 外围八棵+顶层入口） | 0s（5 条） |
| 24–26 | `docs: name --scope repo` · `docs: freshness D1` · `docs: glossary`（只报告档） | 0–2s（3 条） |
| 27–29 | `门① 覆盖` · `门② 版本源` · `public 公开面标记表` | 0–3s（3 条） |

⇒ 该跑的合计 **25 步 · 实测 11.8s**（含门前自检 ~2s）· `PASS 24 · FAIL 0 · BLOCKED 0 · REPORT 1 · rc=0`；
全量**步数与时耗以现跑为准**（该跑记录 46 步 · 2m30s–4m01s，同一台机、同一时点区间）⇒ 收窄 12–20 倍。

**故意不进快速档的步**（贵或会在每次提交上误拦）：`go test` / `-race`（85s）· `ui: cargo clippy` + `ui: cargo test`（≈25s）·
`cargo clippy` / `cargo test` · `mutate-scan`（23–37s）· `edit-assert`（5s）· `tags`（7s）· `门③`（3s）·
`freshness D2/D3` 与 `i18n-drift`（**当前 D3 与 i18n-drift 是 BLOCKED** —— 挂进快速档会让每一次提交都被拦，那不是严格，是把闸废掉）。
⇒ 这些留在**全量档**（提交前最后一道 / 发布前 / CI）。

**★ 2026-09-23 `Q-109`（`core/cmd/zerg` 瘦身 · 贵档 `ZERG_DEEP=1`）**：本包整包耗时实测 427s / 536s / 637s
波动（贴着 `go test` 的预算线，曾 `panic: test timed out after 10m0s`）。现读按**顶层用例**聚合 `Elapsed`
（`go test ./cmd/zerg -count=1 -json`）：那笔账 **93.5% 全在影响面族 `TestImpact*`（56 条 = 399.5s）**，
其余 43 个族合计只有 27.6s。照本仓先例（命令面 `zerg impact --deep` —— `scripts/gates/cli-contract-baseline.json`
的 `landed` 逐字「两批贵面收进显式 `--deep`（跑一次约 40s ⇒ 不给日常路径与门禁套件加这份账）」；
Go 测试面同形的开关 = `ZERG_LIVE=1` / `ZERG_REFRESH_HINTS=1`）把其中**单个用例 ≥1.0s 的 24 条**
（现跑合计 397.9s）收进显式贵档：开关 **`ZERG_DEEP=1`**，判据件读到空值即 `t.Skip`。闸线是**现读实测的
自然断点**（那批 ≥1.0s；静态自检那批全 ≤0.4s）。★ **判据一个都没改 · 用例总数不变**
（`go test -list '.*'` 前后同数）。两档实测（同一口径 `go test ./cmd/zerg -count=1`）：**428.22s → 23.69s**
（默认档 rc=0）· 贵档 `ZERG_DEEP=1 go test ./cmd/zerg -count=1` rc=0（394.64s）。默认档**保底保留**
其余 206 条 + 影响面族里 32 条 ≤0.4s 的静态自检（只读源码/契约件，毫秒级且与负载无关）。口径与取舍写在
`core/cmd/zerg/deep_tier_test.go` 的件头注释（贵档闸的唯一说明）。

**自检 ⑬**（新增 9 条断言，钉住快速档不自欺）：名单非空 · 无重复 · 每条都能在默认集里找到 · 过滤后步数 = 名单数 ·
**过滤后集合 == 名单（一字不差）** · 贵步一条都不在名单里 · **反向控制**（名单塞一个不存在的步名 ⇒ `filter_fast` 必 rc=2）·
`--fast` 与 `--scope` 同用 ⇒ 用法错 rc=2 · `--help` 里能看到 `--fast`（头部帮助段没被截断）。

### ③ 逐门 must-fail 清单（**逐行**：已配 / 未配 / 何时补 —— 行号与「N 步」**以现跑为准**）

口径：**已配（自动）**= 该步一跑就自带负控（门脚本默认跑自检）；**已配（在册）**= 反例在脚本里、需显式开关（本批已复跑取证）；
**未配**= 没有任何反例（「会红」这件事没被证明过）⇒ 逐条写「何时补」。

| # | 步（scope） |本次状态 | must-fail | 证据 / 何时补 |
|---|---|---|---|---|
| 0 | `gofmt -l core` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 1 | `gofmt -l agent` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 2 | `core: darwin build ./...` | PASS（rc=0 · 2s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 3 | `core: linux  build ./...` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 4 | `agent: darwin build ./...` | PASS（rc=0 · 1s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 5 | `agent: linux  build ./...` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 6 | `core: go vet ./...` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 7 | `agent: go vet ./...` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 8 | `core: go test ./... -count=1` | PASS（rc=0 · 19s） | **未配** | **何时补**：下次动对应模块测试时，顺手加一条「必失败用例 + 断言 rc=1」的负控探针（现在只靠「真跑真结果」，没有反例证明这条步会红） |
| 9 | `agent: go test ./... -count=1` | PASS（rc=0 · 22s） | **未配** | **何时补**：下次动对应模块测试时，顺手加一条「必失败用例 + 断言 rc=1」的负控探针（现在只靠「真跑真结果」，没有反例证明这条步会红） |
| 10 | `core: go test -race ./... -count=1` | PASS（rc=0 · 20s） | **未配** | **何时补**：下次动对应模块测试时，顺手加一条「必失败用例 + 断言 rc=1」的负控探针（现在只靠「真跑真结果」，没有反例证明这条步会红） |
| 11 | `agent: go test -race ./... -count=1` | PASS（rc=0 · 24s） | **未配** | **何时补**：下次动对应模块测试时，顺手加一条「必失败用例 + 断言 rc=1」的负控探针（现在只靠「真跑真结果」，没有反例证明这条步会红） |
| 12 | `gofmt -l shared` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 13 | `gofmt -l scripts/exportnames` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 14 | `shared: build ./...` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 15 | `shared: go vet ./...` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 16 | `shared: go test ./... -count=1` | PASS（rc=0 · 1s） | **未配** | **何时补**：下次动对应模块测试时，顺手加一条「必失败用例 + 断言 rc=1」的负控探针（现在只靠「真跑真结果」，没有反例证明这条步会红） |
| 17 | `scripts/exportnames: build ./...` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 18 | `scripts/exportnames: go vet ./...` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 19 | `cargo fmt --check` | PASS（rc=0 · 0s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 20 | `cargo clippy -- -D warnings` | PASS（rc=0 · 0s） | **未配** | **何时补**：下次动对应模块测试时，顺手加一条「必失败用例 + 断言 rc=1」的负控探针（现在只靠「真跑真结果」，没有反例证明这条步会红） |
| 21 | `cargo test` | PASS（rc=0 · 1s） | **未配** | **何时补**：下次动对应模块测试时，顺手加一条「必失败用例 + 断言 rc=1」的负控探针（现在只靠「真跑真结果」，没有反例证明这条步会红） |
| 22 | `ui: cargo fmt --check` | PASS（rc=0 · 1s） | **未配** | 原语工具步（判据=真退出码，工具自带编译器/格式器兜底）；**何时补**：要补就按 `--emit-cmd` 那套父级负控——同一条命令串跑在**含故意坏件的临时树**上 ⇒ 必红（**未排期**） |
| 23 | `ui: cargo clippy -- -D warnings` | PASS（rc=0 · 0s） | **未配** | **何时补**：下次动对应模块测试时，顺手加一条「必失败用例 + 断言 rc=1」的负控探针（现在只靠「真跑真结果」，没有反例证明这条步会红） |
| 24 | `ui: cargo test` | PASS（rc=0 · 1s） | **未配** | **何时补**：下次动对应模块测试时，顺手加一条「必失败用例 + 断言 rc=1」的负控探针（现在只靠「真跑真结果」，没有反例证明这条步会红） |
| 25 | `scripts/*.sh + scripts/*/*.sh 语法（bash -n）` | PASS（rc=0 · 0s） | **已配** | 本批以真实提交负控取证（见 ① 原文：坏 .py ⇒ `FAIL scripts/*.py … rc=1` ⇒ 提交被拦）；父级未加常规负控 |
| 26 | `scripts/*.py + scripts/*/*.py 语法（ast.parse）` | PASS（rc=0 · 0s） | **已配** | 本批以真实提交负控取证（见 ① 原文：坏 .py ⇒ `FAIL scripts/*.py … rc=1` ⇒ 提交被拦）；父级未加常规负控 |
| 27 | `scripts/*（无后缀 + 首行 #!）按 shebang 语法` | PASS（rc=0 · 0s） | **已配** | 父级负控（自检 ⑦）：坏 python/sh 件 ⇒ 必红 · 好件 ⇒ 绿 · 0 个被检查到 ⇒ 必红（同一条命令串） |
| 28 | `check-shell-unicode-vars.py --check` | PASS（rc=0 · 0s） | **未配** | 脚本**没有自检开关**；其反例此前只有一次性双向自证（真隐患探针 rc=1 / 良件 rc=0）。**何时补**：给它加 `--selftest`（成对），像 `check-glossary.py` 那样 —— 属下一批 |
| 29 | `mcp/gateway/publish/tools + 顶层入口 脚本语法（ast.parse / bash -n）` | PASS（rc=0 · 0s） | **已配** | 父级负控（自检 ⑦′）：坏 .py/.sh ⇒ 必红 · 好件 ⇒ 绿 · 排除面有牙 · 空转 ⇒ 必红 |
| 30 | `edit-assert --self-test（16 条成对负控）` | PASS（rc=0 · 5s） | **已配** | 步内**显式** `--self-test`：16 条成对负控（本批实跑 rc=0） |
| 31 | `mutate-scan --self-test（26 条成对负控）` | PASS（rc=0 · 37s） | **已配** | 步内**显式** `--self-test`：26 条（本批实跑 rc=0；★ 见 ④ 负载下 T3 偶发 BLOCKED 的记账） |
| 32 | `双构建工程门禁（tag/构建/vet/导出面/GOFLAGS）` | PASS（rc=0 · 7s） | **已配** | `check-build-tags.py` 自带 1 正 4 负：实测 `自检结论: 全过（用例 5 条，失败 0 条）`（步内自动跑） |
| 33 | `docs: meta --scope formal --missing=fail` | PASS（rc=0 · 1s） | **已配** | `check-doc-meta.py --self-test`：`自检用例：期望 23 条 · 实跑 23 条`（docs scope 不传 `--no-self-test`） |
| 34 | `docs: name --scope repo` | PASS（rc=0 · 1s） | **已配** | `check-doc-name.py --self-test`：23 条（含好件必绿/坏件必红/缺件 rc=2 三层，+ 例外表条数自证） |
| 35 | `docs: freshness D1 引用路径存在` | PASS（rc=0 · 0s） | **已配** | `check-doc-freshness.py --self-test`：`23 条通过 / 0 条失败`（好件/坏件/缺件 三格 × 四条） |
| 36 | `docs: freshness D2 引用 文件:行 有效（只报告）` | REPORT（rc=1 · 0s） | **已配** | 同上（同一只门脚本；本步是只报告档 ⇒ rc=1 不进退出码） |
| 37 | `docs: freshness D3 断链断锚` | BLOCKED（rc=2 · 0s） | **已配** | 同上；★ 本步当前 **BLOCKED**（语料里 0 条带锚链接 ⇒ 空转不给结论），属基线现状、非本批引入 |
| 38 | `docs: glossary 术语表 zh+en（只报告）` | REPORT（rc=1 · 0s） | **已配** | `check-glossary.py --selftest`：**27 条**（本批由 19 加到 27，新增 8 条 W5 含 3 命中 + 5 反例；实跑 `自证：通过 ✓`） |
| 39 | `docs: i18n-drift 双语漂移（阻断）` | BLOCKED（rc=2 · 0s） | **已配** | 该门（Go 半 `core/cmd/zerg/check_i18n_drift.go`）自带 `--self-test`（6 条成对负控）；本行 rc=2 是阻塞相真红（2026-10-13 起档位名 = 阻断） |
| 40 | `门① 覆盖：构建清单目录 + 脚本接线（阻断）` | PASS（rc=0 · 2s） | **已配** | `check-gate-coverage.py --self-test`：`自检结论: 全过（断言 28 条 · 失败 0 条）`（含零引用/空转/计数自证负控） |
| 41 | `门② 版本源：四处同版（阻断）` | PASS（rc=0 · 0s） | **已配** | `check-version-sources.py --self-test`：`结果: 通过（16/16 条断言通过）` |
| 42 | `门③ 接线：scripts 门脚本有没有被闸调用（阻断）` | PASS（rc=0 · 3s） | **已配** | `zerg gate check check-wired-scripts --self-test`：`成对负控 · 真命令行 + 真退出码：16/16 通过`（含登记自证：登记前 rc=1 ↔ 登记后 rc=0） |
| 43 | `tools: 工具版本三处一致（台账/文档抬头/履历）` | PASS（rc=0 · 0s） | **未配** | 只有**前置自检**（台账解析失败 / 0 个工具 ⇒ rc=2 拒绝假绿），没有「不一致真的会红」的反例。**何时补**：加 `--selftest`（台账改一行 ⇒ 必报不一致 rc=1；台账空 ⇒ rc=2）—— 属下一批 |
| 44 | `slice: 切片合同探针集 + 混淆矩阵门槛（只报告）` | PASS（rc=0 · 1s） | **已配** | 步内跑 `--probe`（比 `--selftest` 更强）：探针 36 条 · 假绿 0 · 假红 0.0% 过门槛；另 `--selftest` 9 条全过 |
| 45 | `public: 公开面标记表 + public=yes 私有面扫描（阻断）` | PASS（rc=0 · 0s） | **已配** | `check-public-marks.py --selftest`：**16 条**含 4 条 must-fail（内网 IP/绝对路径/账户/令牌 ⇒ 必红）+ 2 条区分度负控（本批新增）· ★ **2026-09-21 公开线④ 起 23 条**（+7 条 D 档「产出树 ⨯ 标记表」用例，见 §十二） |

**小结（原样计数 · 该跑记录）**：**已配 19 步 · 未配 27 步**（那是在**该跑的 46 步**上数的；**全量步数以现跑为准** ——
★ **2026-09-21 已在现跑 60 步上重数：见下方「③之二」**；本节这组 19/27 与句中「现读 56 步」都是 **46 步口径**的历史读数，别当现状读）。其中未配的三类：
1. **原语工具步 18 步**（gofmt ×4 · build ×6 · vet ×4 · cargo fmt ×2 · 其它拼装命令）：判据就是真退出码、
   工具自带编译器/格式器兜底；要补就按 `--emit-cmd` 那套父级负控（**未排期**）。
2. **测试类 6 步**（go test ×3 · `-race` ×2 · cargo test/clippy）：补法 = 「必失败用例 + 断言 rc=1」探针，**排期**：下次动对应模块测试时顺手加。
3. **门脚本缺开关 2 步**：`check-shell-unicode-vars.py`（无自检开关）· `check-tool-version-sync.sh`（只有前置自检，没有「不一致会红」的反例）
   ⇒ **排期**：下一批各加 `--selftest` 成对负控（照 `check-glossary.py` 的样本）。
★ 另有 1 步**本批现取的真实负控**（不在清单的「已配（在册）」里也结了）：`scripts/*.py + scripts/*/*.py 语法（ast.parse）`
   —— 见 ① 的提交负控原文（坏 `.py` ⇒ `FAIL … rc=1` ⇒ 提交被拦）；同族的 `bash -n` 步尚未取到同样的实证（**如实记账**）。

### ③之二 现跑 **60 步**重数（2026-09-21 发布闸 P14 · 逐门复跑取证）

> **为什么重数**：上面 ③ 那张表的 46 行是 **46 步口径**的当时记录（`已配 19 · 未配 27`，另有一句「现读 56 步」也是当时读数）。
> 2026-09-21 现跑 `bash scripts/gates/precommit-gates.sh --list` ⇒ **共 60 步** —— 比 46 步多出的 **14 步**是
> **门④–门⑬（10 步 · `gates` scope）** 与 **`devdocs` 四步**。本节**只重数这新增的 14 步**，
> **③ 的 46 行一字未改**（那是历史记录，删了就没法对拍）；两节的**步序对应关系写死在下表**（否则「第 43 步」在两节里指两件事）。

**步序对应（「46 步口径的序号」→「现跑 60 步的序号」）**

| 46 步口径 | 现跑 60 步 | 说明 |
|---|---|---|
| 0–42 | **0–42** | 一一对应，原位未动（含 `docs` 七步 33–39） |
| — | **43–52** | **新增 10 步**：门④–门⑬（`gates` scope） |
| 43（`tools: 工具版本三处一致`） | **53** | 顺移 10 位（档位未变：仍是**未配**） |
| 44（`slice: 切片合同探针集`） | **54** | 同上（仍是**已配**） |
| 45（`public: 公开面标记表`） | **55** | 同上（仍是**已配**） |
| — | **56–59** | **新增 4 步**：`devdocs`（name / meta / glossary / freshness D1） |

**新增 14 步的 must-fail 逐门清点（现跑取证 · 时点 2026-09-21）**

| 现跑序号 | 步（scope · 档位） | must-fail | 本批取证（原样） |
|---|---|---|---|
| 43 | `门④ 名册真源`（`gates` · `tri`） | **已配（在册）** | `python3 scripts/gates/check-nodes-roster.py --self-test` ⇒ **rc=0**（11 条通过行） |
| 44 | `门⑤ 命令面 error.kind 闭集`（`gates` · `tri`） | **已配（在册）** | `python3 scripts/gates/check-error-kinds.py --self-test` ⇒ **rc=0** |
| 45 | `门⑥ 茧壁`（`gates` · `tri`） | **已配（在册）** | `python3 scripts/gates/check-wall-layer.py --self-test` ⇒ **rc=0** |
| 46 | `门⑦ 门禁自举`（`gates` · `tri`） | **已配（在册）** | `bash scripts/gates/check-gate-bootstrap.sh --self-test` ⇒ **rc=0** |
| 47 | `门⑧ 服务声明树`（`gates` · `tri`） | **已配（在册）** | `python3 scripts/gates/check-service-declaration.py --self-test` ⇒ **rc=0**（7 条通过行） |
| 48 | `门⑨ 退码表`（`gates` · `tri`） | **已配（在册）** | `python3 scripts/gates/check-exit-codes.py --self-test` ⇒ **rc=0**（8 条通过行） |
| 49 | `门⑩ 干跑`（`gates` · `tri`） | **已配（在册）** | `python3 scripts/gates/check-dryrun-semantics.py --self-test` ⇒ **rc=0**（7 条通过行） |
| 50 | `门⑪ 命令面契约`（`gates` · `tri`） | **已配（在册）** | `python3 scripts/gates/check-cli-contract.py --self-test` ⇒ **rc=0**（脚本内 19 处 must-fail 登记 + 40 处负控） |
| 51 | `门⑫ 文档-命令一致性`（`gates` · `tri`） | **已配（在册）** | `python3 scripts/gates/check-doc-cmds.py --self-test` ⇒ **rc=0**（**组数以门件自印为准**：末行现印「门⑫ 自检全过（N 组…）」。★ 2026-09-24 `Q-158` 起**不写死数字** —— 原来在这里写死了一个「负控处数」，与门件自印对不上（自印数本身也随 `Q-152` 变过）；这种数字没人会记得同步） |
| 52 | `门⑬ AI 直改纪律`（`gates` · `tri`） | **已配（在册）** | `python3 scripts/gates/check-ai-direct-edits.py --self-test` ⇒ **rc=0**（1 正控 + 5 负控 + 1 空转） |
| 56 | `devdocs: name`（`devdocs` · `tri-report`） | **已配（口径承 §九 ③ 第 34 行）** | 与 `docs: name` **同一只门脚本**（`check-doc-name.py`），不另立第二套负控 —— 该门的 24 条用例见 ③ 的 34 行 |
| 57 | `devdocs: meta`（`devdocs` · `tri`） | **已配（同 ③ 第 33 行）** | 同 `check-doc-meta.py`（自检用例 23 条） |
| 58 | `devdocs: glossary`（`devdocs` · `tri-report`） | **已配（同 ③ 第 38 行）** | 同 `check-glossary.py --selftest`（27 条） |
| 59 | `devdocs: freshness D1`（`devdocs` · `tri`） | **已配（同 ③ 第 35 行）** | 同 `check-doc-freshness.py`（23 条 · 好件/坏件/缺件三格 × 四条） |

**重数结果（两节相加 —— 这就是「现跑 60 步」的口径）**

| 口径 | 步数 | 已配 | 未配 |
|---|---|---|---|
| ③ 的 **46 步**口径（历史记录，未改） | 46 | 19 | 27 |
| 本节新增 **14 步**（现跑） | 14 | **14** | **0** |
| **现跑 60 步 合计** | **60** | **33** | **27** |

⇒ **未配仍是 27 步，且 27 步全部落在 ③ 那张表里** —— 新增的 14 步**一条未配都没有**（每一条都跑得出 rc）。
三类分期补的分法**一字不变**（原语工具步 · 测试类步 · 门脚本缺开关），逐条「何时补」见 ③。

★ **两处口径诚实交代（不许含糊）**

1. **门④–门⑬ 落「已配（在册）」而不是「已配（自动）」**：负控**在脚本里**，但**步骤表的命令串没有传 `--self-test`**
   ⇒ 跑一次门禁**不会**自动跑一遍负控；上表的 rc=0 是**本批逐只显式复跑**取到的。要升成「自动」= 在命令串里加
   `--self-test`（10 处）——**本轮没动命令串**（步骤表一字未改），按 ③ 的定义如实记「在册」。
2. **`devdocs` 四步的负控是「承」不是「新配」**：它们与 `docs` 那四步**共用同一只门脚本**，
   负控各自只有一套（③ 的 33/34/35/38 行已取证）。本节**没有**、也不该有「第二套 devdocs 专用负控」——
   写了反而是同一判据两份实现（本仓明令禁止）。

### ④ 本批声明 / 记账 / 待办

- **只增件、只增开关**：`.githooks/pre-commit`（新增）· `scripts/gates/precommit-gates.sh`（`--fast` + `FAST_STEPS` + `filter_fast()` + 自检 ⑬ + 用法/注释）· 本 `.md` 的 §九。
  **没有改任何既有步骤的判据**；`DEFAULT_SCOPES` 与本批 §八 的 `public` 一字未动。
- **本机 git 配置改动（如实记账）**：`git config core.hooksPath .githooks`（这是「挂出口」的**生效条件**，属本地环境改动、不进仓）。
  ★ 影响：**从此本仓每次 `git commit` 都会跑 11.7s 的快速档**，不通过则提交被拦（急事用 `git commit --no-verify` 显式绕行）。
- **未碰**：`gateway/fleet.yaml` · `bin/` · `ui/` · `publish/` · 任何门脚本的判据；**未 push 任何远端**。
- **观察到的既有 flake（非本批引入，如实记账）**：`mutate-scan --self-test` 的 T3 在**高负载**下会
  `BLOCKED_MUTANT_TIMED_OUT`（本批第一次全量跑时出现 ⇒ 该步落 BLOCKED；单独复跑 3/3 全过、再跑全量回到基线口径）。
  ⇒ 属「测试夹具的墙钟上界」问题，**下一批**可考虑给 T3 的单点变异放宽系数或改成确定性夹具。
- **待办（本批未做，已登记）**：① 未配的 27 步按上面三类分期补反例；② 「导出时按表过滤」目前只有说明、
  导出链（`scripts/build/publish-public.sh`）**未接**本表（属发布面改动，不在本批允许改动面内）；
  ③ `docs` 面的对外口径段（`docs/skills/code-quality.md`）本批已补（出口②/③ + 快速档 + must-fail 纪律）。

## 十一、2026-09-21 · 快速档提速：自检 ⑮⑯⑰ 三组改「按需跑」

> 出处：A 批任务书 ⑤（《待办-20260920.md》`E3` 同族）。命题一句话：**快速档每次都在白跑自检里最贵的那几秒** ——
> 而那三组判的对象**只有一处**（`scripts/gates/` 这一面）。

### ① 改了什么（逐条可验收）

| # | 件 | 改法 |
|---|---|---|
| 1 | `precommit-gates.sh` | 新增 `gates_face_changed()`（**三态判据**）与 `selftest_heavy_decision()`（判据 → 动作的**唯一一处**映射，并把「为什么」印成人话） |
| 2 | 同 | `self_test()` 收一枚入参：**显式 `--self-test` ⇒ 三组强制跑**；其余路径（默认 / `--fast` / `--scope` / `--step`）走按需闸 |
| 3 | 同 | 自检 ⑮⑯⑰ 三组**外包一层 `if`** —— 三组的**断言文本 / 期望值 / 缩进逐字未动**（断言文本就是判据，改了就得重贴现跑数字 ⇒ 只加闸那一行） |
| 4 | 同 | 新增 **⑮′ 组**（8 条断言 · **永远跑** · 合成 git 仓在 `$TMPDIR` · 不碰真目标）：它就是那把闸的负控 |
| 5 | 同 | `assert_eq` 加 `SELF_TOTAL` 计数；末尾结论行改成「断言 N 条 · 失败 M 条 · **⑮⑯⑰ 三组: 照跑\|跳过**」—— **跳过的组不许被读成「都过了」** |
| 6 | 本 `.md` | 本节 |

### ② 判据（三态 · 写死在脚本里 · 读侧可复算）

```
gates_face_changed()   0 = scripts/gates/ 面**有改动**                                ⇒ 三组 跑
                       1 = **无改动**                                                ⇒ 三组 跳
                       2 = **判不了**（不在 git 仓 / git 取不到 / 根不存在）         ⇒ 三组 照跑（**判不了不许当跳过**）
```
两条来源**合并**（任一条非空即「有改动」）：`git diff --name-only HEAD -- scripts/gates` ＋
`git ls-files --others --exclude-standard -- scripts/gates`。

- ★ **为什么必须带上「未跟踪件」**：`git diff` 看不见未跟踪件，而「今天刚加一只门脚本」正是**最该跑三组**的时刻。
- ★ **为什么不只判暂存面**：提交闸（`.githooks/pre-commit`）跑在 `git add` **之后**，而 `zerg repo commit` 的快速档跑在**暂存之前** —— 两条路都得判得对。

### ③ 两种情形实测（2026-09-21 · 本机 · 数字原样）

| 情形 | 怎么造出来 | 自检首行原样 | 快速档 rc | 快速档 `real` |
|---|---|---|---|---|
| ① **有改动** ⇒ 照跑 | 正在改本件（`precommit-gates.sh` 相对 HEAD 是 `M`） | `· 自检 ⑮⑯⑰（三组 · 按需跑）：照跑 —— 本次 scripts/gates/ 面**有改动**（改门的人必须被自检拦一次）` | **0** | **0m31.45s**（同跑第二遍 0m32.07s） |
| ② **无改动** ⇒ 跳过 | 本件入库后、`scripts/gates/` 面干净时现跑 | `· 自检 ⑮⑯⑰（三组 · 按需跑）：跳过 —— 本次 scripts/gates/ 面**无改动**（判据 = git diff HEAD + git ls-files --others 逐条为空）` | **0** | **0m19.24s**（同跑第二遍 0m19.37s） |

**情形① 的四数**：`步骤总数: 29 · 通过: 28 · 失败项数: 0 · 不给结论(BLOCKED): 0 · 只报告(REPORT): 1` ·
自检 `全过（断言 160 条 · 失败 0 条 · ⑮⑯⑰ 三组: 照跑）`。

### ③b 情形②的补记（**本笔现跑**·2026-09-21 14:23 提交之后）

`git status --porcelain` ⇒ 只剩一个与本批无关的 `M gateway/fleet.yaml`（`scripts/gates/` 面干净）⇒ 现跑：

```
$ time bash scripts/gates/precommit-gates.sh --fast      # 第一遍
real 0m19.24s · rc=0
$ time bash scripts/gates/precommit-gates.sh --fast      # 第二遍
real 0m19.37s · rc=0
── 状态计数：PASS 28 · FAIL 0 · BLOCKED(不给结论) 0 · REPORT(只报告) 1 ──
步骤总数: 29 · 通过: 28 · 失败项数: 0 · 不给结论(BLOCKED): 0 · 只报告(REPORT): 1
自检结论: 全过（断言 122 条 · 失败 0 条 · ⑮⑯⑰ 三组: 跳过）
```

⇒ **两情形差 = 31.45 − 19.24 = 12.21s**（三组 30 条断言 + 一次真跑门脚本自检的代价）。
断言条数**现印**（照跑 160 · 跳过 122）—— 跳过的组不许被读成「都过了」，这是本节存在的理由。

### ④ must-fail（**⑮′ 组** · 合成 git 仓 · 条数以该件自检自报为准 · 不在此写死 · 逐条现跑）

```
· 自检 ⑮⑯⑰（三组 · 按需跑）：照跑 —— 本次 scripts/gates/ 面**有改动**（改门的人必须被自检拦一次）
   ✓ ⑮′ 干净合成仓（scripts/gates/ 面 0 改动）⇒ 1（跳）
   ✓ ⑮′ 未跟踪新增件在 scripts/gates/ 面 ⇒ 0（跑）
   ✓ ⑮′ 已跟踪件被改动 ⇒ 0（跑）
   ✓ ⑮′ 未跟踪新增件在**别的**脚本域 ⇒ 1（跳 · 范围不许放大）
   ✓ ⑮′ 根不存在 / 非 git 目录 ⇒ 2（判不了）
   ✓ ⑮′ git 取不到（PATH 断）⇒ 2（判不了）
   ✓ ⑮′ 判不了 ⇒ 动作 = 照跑（rc=0 · 理由含「判不了」）
   ✓ ⑮′ 有改动 ⇒ 动作 = 照跑（rc=0 · 理由含「有改动」）
```
★ ⑮′ 组**不排在按需闸里面**：闸自己坏了（把「判不了」读成「跳过」、或把范围判成了别的目录）⇒
三组会在**没改门的那天**静默不跑，而没人看得出来 —— 这一组就是防它的。

### ⑤ 本批声明 / 待拍

- **只加一层闸**：`scripts/gates/` 面两件（`precommit-gates.sh` + 本 `.md`）。**未改任何既有步骤的
  名字 / 命令串 / 档位 / 工作目录 / 判据**；三组的断言一条没删、一条没改。
- **未碰**：`core/` · `ui/` · `wall/` · `bin/` · `publish/` · `docs/`（公开面）；**未 push 任何远端**。
- **待拍**：① 「显式 `--self-test` 强制跑三组」是本批的**加固**（不是任务书原话）—— 若要「显式也按需跳」，一句话即可改；
  ② 快速档剩余的贵步：`门① 覆盖：构建清单目录 + 脚本接线` 现跑 **13s**（超出「≤2s/步」的快速档预算，
  与本次三组同源的那句「跑不动 ⇒ 人就会绕过去」），要不要把它移出 `FAST_STEPS` —— **不在本批授权范围**，只记数不擅动。

## 十二、2026-09-21 公开线④：产出树 ⨯ 标记表（`release` 新 1 步 · **只报告档** · 不升阻断）

> 来源：`Zerg-docs/项目文档/v2.5.11/设计-公开标记接过滤链-v1.0.md`（499 行）§2.2 **方案 b**（链上并列加一道判据 ·
> 不新增产物）· §5 步 1（判据落地 · **只报告**）· §六 P4（上岗时序 c：先拿基线 → 逐域收敛到 0 → 再升阻断）·
> §六 P7（`publish/whitelist.txt` 三处残件的顺带一笔）。台账目标 = `《待办-20260920.md》E2`
> （「脚本公开标记表出口 + 导出器真接表」）；提案件 `DEV-0025`。

### ① 为什么要有这一格（现读，不是推断）

- 表 `scripts/公开标记.tsv` 现读 **118 行**（`public=yes` **10** · `public=no` **108**）。
- 今天**没有一只闸把「产出树 × 标记表」对起来判** ✗ —— `B9` 比「白名单 × 两器排除口径 × 私有面黑名单」、
  `B12` 判公开产物树的**私有路径**、`B15` 判**表自身**合规：三条全在**私有树**那一侧。
- ⇒ 表说 `no` 的件照旧躺在公开产物树里（现跑 **99** 件），而**没有任何一格**会把它报出来。
  本格补上这道缝：**输入 = 产出树 + 表**，**输出 = 逐件点名**（表行号 · 表内路径 → 树内路径 · 理由原样），
  且**每跑先打基线三个数**。

### ② 判据与自证（写死在门脚本里 · 读侧可复算）

`check-public-marks.py` 新增 **D 档**（`--tree <产出树根>`）；**不带 `--tree` 时 A/B/C 三判一字未变**
（现跑 `diff` 与改前**逐字节相同**）：

```
D1 表说 no 的件，却进了产出树   ⇒ 逐件点名（表第 N 行 · 表内路径 → 树内路径 · 理由原样）
D2 表说 yes 的件，却不在产出树   ⇒ 逐件点名（反向冲突：表说该发、链没发）
D3 表自身在产出树里             ⇒ 单独一条（判据的真源跟着出公开面）
D4 树内未登记件                 ⇒ **只报数、不进命中**（设计稿 §4.1：不新增「没登记的就不许发」✗）
退码：0 全绿 · 1 命中（挂 `tri-report` ⇒ 落 REPORT，**不计失败项、不改退出码**）· 2 判不了
      （产出树缺件 / 表不合规 / 树里 scripts/ 面 0 件空转 —— **不给结论 ≠ 绿**，发布档按「拦」）
基线三数（**打在最前**）：表 no 件进产出树 · 表 no 件缺产出树 · 树内未登记件
```

**成对负控 23 条**（`--selftest`：原 16 条 + D 档 7 条）—— ⑰ 正控（只有 `yes` 件 + 一件未登记 ⇒ 绿，
钉「未登记不进命中」）· ⑱ **must-fail**（`no` 件进树 ⇒ 必红且点名 `件:行` + 理由原样）·
⑲ **must-fail**（`yes` 件缺树 ⇒ 必红）· ⑳ **must-fail**（表自身在树 ⇒ 单独一条 + 必红）·
㉑ **must-fail**（产出树缺件 ⇒ rc=2）· ㉒ **must-fail**（`scripts/` 面 0 件 ⇒ rc=2 空转）·
㉓ **反向控制**（关掉命中判定 ⇒ ⑱ 那棵必红的树必须**退回绿**：证明 ⑱ 既不是恒红也不是恒绿）。
现跑 `--selftest` ⇒ **23 过 / 0 红**（断言用例条数 23，少跑即失效）。

★ 顺带修掉一个**会假绿**的坑（已写进脚本注释）：产出树的排除面**不能借** `SKIP_DIRS`（那里含
`build`/`dist`/`target`）—— 借了会把 `scripts/build/` **整段吃掉**：表里 `yes` 件被误判成「缺产出树」（假红）、
`no` 件被误判成「不在树里」（**假绿**）。现跑实测：借用时 8 件凭空消失、基线从 `99` 掉到 `91`。

### ③ 现跑数字（2026-09-21 · 本机 · 数字原样）

判据树三态（**同一只门脚本的 D 档** · 命令串与步骤表里 B16 那一行逐字相同）：

| 跑法 | 判据树 | 基线（no 进树 · no 缺树 · 未登记 · 表自身） | 步内 rc |
|---|---|---|---|
| `--tree /tmp/zerg-pub-final-20260921` | 任务书指定的那棵产出树（有 `.git`） | **99 · 9 · 21 · 1** | **1** |
| `--tree /tmp/zerg-public-20260921-r3` | 快照树（`resolve_public_tree()` 现读**默认**解析到的那棵） | **99 · 9 · 20 · 0** | **1** |
| `--tree /tmp/zerg-public-20260916-165426` | 16 日旧树（树里**没有** `scripts/`） | ——（拒绝给结论） | **2**（空转 = 假覆盖不许当绿） |
| `--tree /tmp/没有这棵树` | 缺件 | ——（缺件 ≠ 绿） | **2** |

`release` 档两跑（档位 `tri-report` ⇒ `rc=1` 落 `REPORT`）：

| 跑法 | 步数 | 通过 | 失败项数 | BLOCKED | REPORT | 脚本 rc | 挂钟 |
|---|---|---|---|---|---|---|---|
| `--scope release`（默认判据树 = `/tmp/zerg-public-20260921-r3`）· 本批**落定后**那跑 | **17** | **12** | **0** | **0** | **5** | **0** | 3m44s |
| `--scope release`（本批落定**前**、B16 首次上岗那跑） | 17 | 12 | 0 | 0 | 5 | 0 | 3m21s |
| `zerg gate run --step 'release: B16 产出树 ⨯ 标记表（只报告）'` + `ZERG_PUBLIC_TREE=/tmp/zerg-pub-final-20260921` | 1 | 0 | 0 | 0 | **1**（该步） | 0 | 1s |

- 5 格 `REPORT` = `B7b`（跨架构三件无签名）· `B8`（子端名册混版）· `B10`（全历史审计 176s）· `B14`（八闸）·
  **`B16` 本格**（现跑 `rc=1` ⇒ 只报告，**不改退出码** —— 这就是「不升阻断」的实证）。
- `B16` 的步内原文（默认那跑）首两行逐字：
  `判据树（公开产物树·快照树（无 .git ⇒ 八闸闸③ 的提交面判不了，提交数=0 只是如实读数））: /tmp/zerg-public-20260921-r3`
  `/ 基线（现跑 · 产出树 ⨯ 标记表）：表 no 件进产出树 = 99 · 表 no 件缺产出树 = 9 · 树内未登记件 = 20`
- 显式给树那跑（同一只门 · 同一格）首两行逐字：
  `判据树（公开产物树·镜像树（git · 八闸的提交面可判））: /tmp/zerg-pub-final-20260921`
  `/ 基线（现跑 · 产出树 ⨯ 标记表）：表 no 件进产出树 = 99 · 表 no 件缺产出树 = 9 · 树内未登记件 = 21`
  ⇒ 该步落 `REPORT`（`rc=1` · 不计失败项 · 不改退出码）。

**全量（`DEFAULT_SCOPES` · 77 步）现跑**：`步骤总数: 77 · 通过: 66 · 失败项数: 0 · 不给结论(BLOCKED): 2 · 只报告(REPORT): 9`
（脚本 rc=2 · 挂钟 11m10s）。与**本批前**的同机全量（76 步 · `/tmp/zerg-full-fix.log`：`通过 62 · 失败项数 0 ·
BLOCKED 7 · REPORT 7`）逐格对拍：**步数 +1（本批 B16）· PASS 62→66 · BLOCKED 7→2 · REPORT 7→9 · FAIL 0 未变** ——
逐格归因：公开产物树今天**真的存在了** ⇒ 原先缺件落 `BLOCKED` 的 5 步（`B5/B6/B11/B12/B14`）里 4 步转 `PASS`、
`B14` 转 `REPORT`；本批 `+1` 步落 `REPORT`。**FAIL 数没动** ✓（全量目标 = FAIL 0，保持）。

### ④ 本批声明 / 待拍 / 缺口

- **只改 3 件 + 本 .md**：`scripts/gates/check-public-marks.py`（新增 D 档 + 7 条自检用例；A/B/C 判据一字未改）·
  `scripts/gates/precommit-gates.sh`（`release)` 分支 +1 步 `B16` · 自检 `⑫`/`⑰` 两处期望值上调并注明原因）·
  `publish/whitelist.txt`（三处残件里的 ③ 与 ①，**逐行原地改** —— 行数与 `shared/` 落位（第 35 行）都没动）。
- **自检期望值上调是必须的**（不上调 = 自检红 = 拒绝跑真目标）：`⑫ 默认集真跑时带上这一步` `2 → 3`
  （B16 也按名调用 `check-public-marks.py --tree`）· `⑰ …表静默变小 ⇒ 红` `76 → 77`（全表 +1 步）。
  现跑 `--list` 自检结论：`全过（断言 160 条 · 失败 0 条）`。
- **未升阻断** ✗：本格申报 `tri-report`（**只报告**）—— 照设计稿 §5 的时序 c：先拿基线（`99/9/21`）→
  逐域收敛到 0 → **再单独一笔**升 `tri`。**红线**：不许为了让判据变绿去放宽判据 ✗（设计稿 §3.3 纪律 3）。
- **白名单两处残件的判据**：`check-publish-face-sync.py` 现跑 `通过`（**候选 1207 条 · 白名单 14 条**（改前 15）·
  漂移 0 · 两边都漏 0 · 清单语法 0 处不合格）；改前/改后解析对拍 = **消失的只有 `app/` 那一条空指**
  （去掉它之后两条清单逐条相同）；`app/` 盘上确无此目录（现读 `isdir` = False）。
- **未碰**：`scripts/公开标记.tsv`（本批**只作为判据输入**，一行未改 ✗）· `/tmp/zerg-*-final-20260921` 两棵产出树
  （**只读**）· `bin/` · `core/` · `agent/` · `ui/` · 其它门脚本的判据 · `gateway/fleet.yaml` 与
  `publish/ci/*.yml`（工作树里**别人的**改动，一件都没暂存）。
- **未做**：`push` / `tag` / 换件 / 重启 / 删件 —— 一件都没有。
- **新缺口（登记，不许当绿 ✗）**：
  1. `resolve_public_tree()` 的目录面**不含 `/tmp/zerg-pub-*`**（今天真·产出树的实际落点）⇒ 默认解析落到
     `zerg-public-*` 那棵**快照树**；要判任务书指定的那棵得显式给 `ZERG_PUBLIC_TREE`（本批未改解析面：
     改它等于同时搬 `B12`/`B14` 的判据树，属另一件）。
     - **已收（2026-09-24 · 任务单 `波7` 序114）**：`resolve_public_tree()` 补**第三个模式** `/tmp/zerg-pub-*`，
       并把**搜根**做成可传参（`resolve_public_tree [<搜根，默认 /tmp>]` —— 自检要沙箱根，不往 `/tmp` 造探针树）。
       现跑：真 `/tmp` 选中的那棵从 `zerg-public-*` 快照树**改成** `…/zerg-pub-final-20260921`（= 另两处判据件的
       默认 `--tree` ⇒ **口径统一**）；自检补 ⑱ 组五格（负控 = 名字只在补进来的模式里也选得中 · 正控 = 老模式仍在
       模式集里 · 排除法有牙 = 缺 `version.go`/`docs` 不选 · 环境变量优先 · 都没有 ⇒ 回空串）⇒ `--self-test`
       `全过（断言 177 条 · 失败 0 条）`。
     - ★ **本笔不搬红**（实测）：B14 对**旧树与新树都** `rc=1`，红在 `⑧b` 存量债 `R8_STALE=2`（逐件点名
       `publish/docs/design/格式反馈协议-FFP.md` · `publish/docs/design/记忆体系.md`；判据吃 **git 提交日**、
       与判据树是哪一棵**无关**）⇒ 换树只对齐口径，不改结论。
     - ◇ **残余缺口（照实 · 未做）**：`scripts/gates/check-public-tree-private.py:335` **自带**默认 glob 仍是
       `/tmp/zerg-public-*`（只在**不传参**时生效；门表两条路径都显式传参 ⇒ 不构成分叉，人为手跑才会踩）。
  2. **两棵树之间差的那一格 = 表自身**（`…-pub-final-20260921` 里有 `scripts/公开标记.tsv`、`…-public-20260921-r3` 里没有）
     ⇒ 「表会不会被发出去」取决于**产出器与时间点**；而表里含**逐条私有理由**（「B 类·内部评测（私有任务集与机型口径）」
     这类文本）⇒ 若要一致收口，得先拍「表本身算不算 `public=no`」（本批**只报** D3 ✗ 不动表）。
  3. 「未登记件」的处置 = **待拍**：现读 `scripts/exportnames/` **2** 件 + `scripts/sandbox-probes/` **18** 件 +
     表自身 **1** 件 = **21**（另一棵树 20 = 差的正是表自身）。设计稿 §六 P9 的推荐是**先不扩面、只登记为缺口**；
     本档只**报数**（D4 段），不判、不动表。
  4. 面外件 `core/cmd/compressor_demo/main.go`（表 `no`、却在产出树里）照判并标「★面外件」，
     处置照设计稿 §六 P6（收进排除清单）**待拍** —— 本批不动它，但它在 `D1` 的 99 件里占 1 件（98 件面内 + 1 件面外）。

## 十三、写者面须知：换件正门 · 写者锁 · 门71（门脚本作者该知道的事）

> 本节只讲**写面**三问：谁在写门脚本 / 留档落在哪 / 锁档怎么退。路径与命令一律写**相对仓根**的相对路径，
> 逐条以现读脚本的 `--help` 与 `--self-test` 为准（本文不写任何时点读数、不写绝对日期）。

### ① 谁该拿锁 · 读面为什么不拿

- 工具：`scripts/dev/writer-lock.sh`（`mkdir` 原子锁，锁目录默认 `scripts/gates/.writer-lock`）。
- 动作：`acquire`（取锁）· `release`（放锁）· `status`（只读查锁）；旗标闭集 `--dir` 与 `--who`。
- 持有者名默认取环境变量 `ZERG_WRITER`，退回 hostname。
- 退码：`0` 成功 · `1` 确实的坏形态（非持有者放锁 / 锁落点被非目录占着）· `2` 不给结论（锁已存在 / 用法错 / 未知旗标 / 自检不过）。
- **该拿**：任何要**覆盖写仓内件**的那一小段动作。
- **不该拿**：纯**读面** —— 门脚本被跑起来核真目标、`--list`、只读探测器扫描。读的人在等写的人等于把提交闸整个卡住；门脚本自身**只读**，不取锁。

### ② 覆盖写必须走哪个工具（换件正门）

- 工具：`scripts/dev/atomic-write.sh`（**换件正门**，旗标闭集 `--target` / `--from` / `--help` / `--self-test`）。
- 用法：`--target` 给要换的**仓内相对路径**，`--from` 给**仓外新件的绝对路径**。
- 步骤逐字：算旧件 sha256 → 落 `scripts/gates/_history/` 留档 → 回读校验 → 失败即拒写（目标件一个字节不动）→ 写前预校 → 临时件落目标 → 写后回读对拍。
- 退码：`0` 换件成功 · `1` 拒写（越界 / 留档失败 / 回读不符 / 写后对拍不符）· `2` 不给结论（用法错 / 缺件 / 自检不过 / 预校发现中途被改）。
- **没有 `--lock`**：锁与换件是两件分开的工具 —— 换件正门自己不留锁；谁要独占，先 `acquire`、换完再 `release`。

### ③ 留档落在哪 · 锁冲突怎么退

- 留档落点 = `scripts/gates/_history/`：每次换件留一枚该件的旧版备份（件名带时间戳后缀），**只增不删**（回退靠它）。
- 锁冲突：`acquire` **绝不自动破锁**，只报告**三件事** —— 锁在不在 / 持有者是谁 / 已持有多久（`status` 只读，随时可查）。
- 拿不到锁 ⇒ **停手**：把这三件事报给主事人，**不代放、不破锁、不删锁目录**。
- `release` 只放**自己**的锁：你不是持有者 ⇒ 拒（`rc=1`），锁目录原样不动。

### ④ 门71 单跑 · 为什么它不进快速档

- 门71 逐字步名见 `scripts/gates/precommit-gates.sh` 的 `gates` 段 `add_step` 行；scope `gates` · 模式 `tri`（阻断）。
- 命令串：`zerg gate check check-writer-guard`（**只读旁路探测器**：只读被扫脚本正文，回答「仓内有没有脚本整件覆盖写仓内件时绕过了 `atomic-write.sh` / `writer-lock.sh`」）。
- 单跑：`bash scripts/gates/precommit-gates.sh --step '<门71 逐字步名>'`（单步档只跑这一道门；步名从 `--list` 现取，本件不抄第二份）。
- **不进快速档**（`FAST_STEPS`）：理由同门④ / 门③ 先例 —— 快速档口径是「便宜且与刚改的那一件直接相关」，而本步是**全仓脚本面扫描**、与「刚改的那一件」不直接相关；放进每次提交会拖慢而不增覆盖。

## 十四、报数口径（GF-F2 · T06 · 只增文案面 · 非机检）

- 行数一律**三格并报**：**原始 diff 行数** / **增行数** / **减行数**。三格各自成数、**分开写**。
- 只给**净数**（或只给其中一两格）⇒ 判为**未报**（不是「差一点」，是「没报」）。
- 口径理由：净数会把「改了三行又删了三行」抹成 0，读的人看不出动过手 —— 三格并列才让「动没动、动多大」一眼可见。
- 机检半边见 `T20`（建议 `zerg repo diffstat --check`，现读**无**该族）；本段**只落文案**，不挂闸、不改任何既有面的退码。
- 本段**不在**任何 `add_step` 步骤名/命令串里 ⇒ 照本件 §五 口径：**要被知道的进文档**，本条属**非机检档**面。

## 十五、新闸登记两格（GF-F3 · T08 · 只增登记面 · 非机检）

- 口径（照稿 §附录-反模式与度量 C1「本节对冲一条」）：**每一道新闸登记时必须同时带两格**，缺任一格**不得**登记 ——
  ① **「它红了会怎样」**：这道门判红时**拦什么**、给**哪一枚退码**、**谁**被挡在门外（写不出人话 ⇒ 不许登记）；
  ② **「它多久没红过就退役」**：连续多久（或多少跑）不红即判为**恒绿闸**、走退役 / 降档（没写 ⇒ 不许登记）。
- 登记面 = 本件（`scripts/gates/precommit-gates.md`）：两格**逐门写在对应门的小节里**，与 `scripts/gates/precommit-gates.sh` 的 `add_step` 行**同件同批**改（说明书与脚本不同步＝登记无效）。
- 机检半边：`门③ 接线`（cmd 件 `zerg gate check check-wired-scripts --strict-report` · `precommit-gates.sh:2706` 点名）机检「scripts 门脚本有没有被闸调用（阻断）」；**这两格本身是登记面文案**，现读**不落**任何 `add_step` 步骤名 / 命令串 ⇒ 照本件 §五 口径「**要被知道的进文档**」，本段属**非机检档**面。
- 与 `T17`（阳性 / 阴性对照升通则 · 并入现有片 `GB-B6`）同面：退役那一格是「恒绿检测」的人工前置，机械化判定归 `T10` 的自证面（现读**未落**）。

## 十六、2026-10-08 门120 危险档↔执行门对账闸接线（`check-danger-guard-parity`）

- 门120 逐字步名与命令串见 `scripts/gates/precommit-gates.sh` 的 `add_step` 行（scope `gates` · 模式 `tri-report` · 只报告 · 现跑 rc=0）：`zerg gate check check-danger-guard-parity`。
- 判据体 = `core/cmd/zerg/check_danger_guard_parity.go`（Go 真搬件 · 无 py 半）：凡 `catalog()` 里 `danger != nil` 且 `!openedForRun(c)` 的命令，其 `run` 必须走未开放的统一实现 `cmdGuarded`（或其真跑分支内部转到 `cmdGuarded` 的包装 `cmdAgentReap` / `cmdDevBuild` / `cmdDevTest`）—— 把「声明未开放」与「实现真跑」**合取**，脱钩即红。全静态 · 零网络 · 零写盘。
- 自检面：`zerg gate check check-danger-guard-parity --self-test`（同型形态 · 成对正负控 · 合成夹具不碰真目标 · 现跑 `自检 PASS（5 格）` · rc=0）。

**登记两格（照本节 §十五 口径 · 两格缺一不得登记）**：

- ① **「它红了会怎样」**：`danger` 非空且未开放、但 `run` 既非 `cmdGuarded` 也不在白名单（`cmdAgentReap` / `cmdDevBuild` / `cmdDevTest`）⇒ 判 `rc=1`（逐条点名 命令路径 · 档 · opened · run · 应为）。档位 `tri-report` ⇒ 提交链上**只报告不阻断**：**没有谁被挡在门外**（被摆到报告里的，是「声明未开放 ↔ 实现真跑 脱钩」这条事实本身）。
- ② **「它多久没红过就退役」**：本档首版即 `tri-report`（只报告 · 新判据上岗时序同门94–门119 规），**退役窗口未标定 ⇒ 待拍**；升 `tri`（阻断）前须先清到 0 再单独一笔（本单**不升档**，只让它「打得着」）。

## 十七、2026-10-27 超时归因（A/B 两层）· `rc=142` 语义 · `rc=11` 归 BLOCKED · 脚本层看门狗（A2 · fork + `setpgrp` · 树快照两轮）⟷ 命令面墙钟的边界

> ★★ **先读这一行，别把本节当现状**：本节写的是**门脚本侧超时判据的完整语义**，判据来自**九份补丁里的三份** ——
> `01-prime`（A 层归因；取代 `01-timeout-cause`）· `02-prime`（B 层分片归因；取代 `02-shard-go-test`）·
> `04-towrap-a2`（脚本层看门狗 · **A2**）。**现读 `scripts/gates/precommit-gates.sh` / `shard-go-test.sh` 都还是净件**
> （九份补丁尚未 `git apply`）⇒ 本节标「**改后**」的读数现在在本仓跑不出来；标「**现读**」的才是 HEAD 上跑得出来的。
> 补丁一落，本节与两枚脚本**同批**改（说明书与脚本不同步 = 登记无效，见 §十五 口径）。
>
> ★★ **`03-timeout-kill-pgroup` 已废，不落**（本节旧稿把它写成「P5 · 单独拍、单独一笔」，**那条已作废**）：
> 03 与 04 改**同一段 `to_wrap`**（`git apply` 实测撞 `:509`），做法是「fork + `setpgrp` + `kill(-pgid)` 整组收」= 取证的 **A1**；
> 而本仓 `zerg` 的每一层子件都 `Setpgid` ⇒ 孙件天然在**别的组**里 ⇒ A1 只收得掉自己那一组，实测漏 `/bin/sleep`。
> `04` = **A2（组 + 树快照）**，同一段代码、更强语义 ⇒ **两者互斥：落 04，不落 03**。
>
> **最终叠加顺序**（只认文件名、不认编号 —— `05` 一词两义：设计稿 §72 里 = `05-goos-pin`，§76 里 = 锁补丁）：
> `gate-lock-exec → shard-lock → 01-prime → 02-prime → 04-towrap-a2 → 05-goos-pin → 06-root-count-flock-first → 07-lock-no-reexec → 07b（可选同规件）`
> —— 仓外副本现读实测：九份 `git apply` 全 `rc=0` · `bash -n` 过 · 落完 **5738 / 726 行**（2026-10-27）。
> `05b-affected-map-fingerprint` **也不打**：map 由 `--emit` 现生成（`input_fingerprint` 吃脚本**整件** sha256 ⇒ 只改注释也会变）。
>
> 取证（仓外稿，都在 `~/.zerg/state/`）：
> `go-step-timeout-hole-20261027.md` —— 两层时限的**逐行事实**、10 格判据台、「谁该杀谁」实测表（全部 264 步：192 空转 / 32 假超时 / 40 半截 / **0 条收干净树**）；
> `timeout-fix-patch-20261027.md` —— 01/02 补丁原文 + **63 条真日志回放**的判决对照表 + 12 组成对正负控；
> `towrap-a2-patch-20261027.md` —— 04 补丁原文 + **16 格矩阵** + 两个变异体 + 03/04 互斥的证据。

### ① 三层时限：同名不同义（这是误判的入口）

| 层 | 旗标 | 消费者 | 到点手段 | 该杀谁 | 现读实测（HEAD） |
|---|---|---|---|---|---|
| **一** 命令面墙钟 | `--timeout 25m` / `6s` | `core/cmd/zerg/wallclock.go` 的 `wallclockGuard`（`main.go` 的唯一咽喉点：任何声明了 `--timeout` 的命令都过这一格） | 子件 `Setpgid` 自成组 ⇒ `TERM` 整组 → 宽限 → `KILL` 整组（未成组时沿 `ppid` 树收） | 本趟**亲手起的那一棵** | ✅ **干净**（实测外层 alarm 3s 被吞、内层 `--timeout 6s` 到点杀净、`rc=11`、无残留） |
| **二** 门脚本逐门限时 | `precommit-gates.sh --timeout N` | `to_wrap()`（HEAD = `perl -e 'alarm shift; exec @ARGV'` —— `exec` 掉自己，`alarm` 跨 `exec` 保留到被包进程，**不留看门狗**） | **把 SIGALRM 递给目标**（**改后**换成 A2 看门狗，见 ②） | 被包进程 —— 押两条假设：「bash 会 exec 掉自己」「目标会被 ALRM 打死」 | ❌ **两种坏形态**：单条命令 + **Go 目标** ⇒ **完全无限时**（跑满、`rc=0`、零提示）；多段命令（`;`/`&&`/`\|`/`$(…)`）⇒ **假超时**（`rc=142` 记 BLOCKED，但整棵树含 Go 留成孤儿 `ppid=1` 继续跑） |
| **三** `go test` 自带预算 | 步串里的 `--timeout`（**两值 · 落地后 5 条 go 步全带**）：core race0（`:2414`）`25m` · core race1（`:2416`）`45m` · agent race0（`:2415`）/ agent race1（`:2417`）各 `25m` —— 这四步**转发给** `shard-go-test.sh` ⇒ `go test -timeout <同值>`；另有 `shared: go test`（`:2457`）**不经转发件**、直连 `go test ./... -count=1 -p 4 -timeout 25m` | `go` 本体 | `panic: test timed out after …` | **单个测试二进制**（转发件里每片 / 每个包内组各一份；`shared` 直连步只有一份） | 部分：只管测试二进制，**编译期与并发支无上界**；且只在**步串里显式写了 `--timeout` 的 go 步**上存在 —— **落地后 = 5/5 条**（4 条 shard 步 + 1 条 shared 直连步，`--emit-cmd` 逐条核过）。★ **历史对照：HEAD = 2/4 条**（只有 `:2414`/`:2416` 两条 shard 步带旗标，agent 两步与 shared 步都不带）—— `12` 落地补上 agent 两步（⇒ 4/4 条 shard 步）并给 shared 步补 `-timeout 25m`，`32` 再把 `:2416` 抬到 `45m`；故「2/4」是 `12` **落地之前**的读数，**不是现状** |

★ 三层**同名不同义**是这条洞藏这么久的第二个原因：运维敲 `--timeout 600` 以为是「每道门 10 分钟上界」，
而步串里的 `--timeout 25m` 看上去像「已经护住了」—— 两个 `--timeout` 三个含义；注意**同一类旗标内部现有两值**（`45m` 只属 core race1 一步，其余四步 —— core race0 / agent ×2 / shared 直连 —— 仍是 `25m`）。
★ 层三为何是两值（2026-10-27 · core race1 真仓实测）：**416.97s**（步串形）/ **630.58s**（无分片形）⇒ `25m`=1500s 仅 **2.38×**（最坏形）＝**不够**；`45m`=2700s ⇒ **4.28×**（最坏形）/ **6.48×**（步串形）⇒ 两形都过 3× 线。故 core race1 单抬 `45m`、其余四步仍 `25m` —— **core 与 agent 的两条 race1 不同值**，属已知两值状态；`:2417` 上方那句「同一取值」的旧口径是 `12` 落地**当时**的事实（两条都 `25m`），`32` 之后**已不成立**（core race1 `45m`、agent race1 仍 `25m`）—— 本笔已**同批把该处注释改成事实描述**（`:2416` = `45m` / 本步 = `25m` · 余量 43.6×）⇒ **代码注释与本节一致**，不再有「以文档为准、注释留假」的尾巴。
★ 上表「层二」那一列是 **HEAD 的机制**（本节写它，是因为「为什么以前判不对」必须留档）；`04` 落后的机制见 ②。

### ② `to_wrap` 换成 A2 看门狗：**03 不落、04 落**（改后）

**签名一字不变**：`to_wrap <秒> <argv…>`，唯一调用点（`run_step` 里那一处）不改 ⇒ 264 步的步定义零改动。

**机制**（补丁 `04-towrap-a2` 里逐行）：

1. **fork 子件**，子件 `setpgrp(0,0)` **自成一组** ⇒ 到点一条组信号管全组（孙件未换组者一并收）；父（perl）不再 `exec` 掉自己。
2. 到点 `sweep(TERM)`：**先快照整棵后代树** —— `ps -Ao pid=,ppid=,pgid=` 建父子索引后从被包 pid 走 BFS，得「单件清单 + 自领组清单」
   （**组只收 `pgid == pid` 的那些**，否则 `-pgid` 会打到别人的组）；信号**先组后单件**。
3. **宽限** `TO_WRAP_GRACE`（默认 **2s**；非数字退 2）：早退判据是 **`waitpid(WNOHANG)` 成功**，**不是** `kill -0`
   —— 进程死了但没 reap 时 `kill -0` 照样成功 ⇒ 宽限跑满 ⇒ 自检 ⑲ 的「墙钟 ≤ 3s」当场红（第一版原型 4.5s，改判据后 **2.21s**）。
4. **再快照一次**（TERM 之后孤儿改嫁 `PPID=1`、父子链当场断 ⇒ 只在事后重算会找不到人），
   然后 KILL **两次快照的组并集** + 重算出来的新单件；**不回头打老 pid** ⇒ 躲开 pid 复用窗口。
5. 未 reap ⇒ 再等 5s；无论如何**退 `142`**（`= 128 + SIGALRM`）—— 见 ③，记账口一行未改。
6. **非超时路径逐字透传**被包进程的退码（含被信号打死 ⇒ `128+sig`，实测 7→7 / 127→127 / 143→143）；
   子件换了组 ⇒ 收不到终端的 Ctrl-C / TERM ⇒ 本件**代收 HUP/INT/QUIT/TERM 再转发**给组 + 树、退 `128+sig`
   （03 那条「Ctrl-C 收不到」的已知代价，04 用这一条补掉）。

**自检**：⑲ 段 **9 → 21 条（+12）** —— 新增 ⑲′-a（真 Go 目标 + **同形自证**：旧机制对它跑满 3.01s/`rc=0`、这一格以前就是空转）
与 ⑲′-b（多段命令 + **树归零** + 真失败透传）；**原 9 条断言 diff 零改动**（`git diff` 里那 9 行没有 `-` 前缀）⇒ 总断言 **201 → 213**。

**必测读数**（`towrap-a2-patch-20261027.md` 现读）

| 证据 | 结果 |
|---|---|
| **全矩阵** 3 目标 × 2 形态 × 2 代 = 16 格 | 新实现 **8/8 树归零 · `rc` 全 142 · 墙钟 3.12~3.22s（超时开销 0.12~0.22s）**；旧实现 8 格里 **5 格留孤儿（1~3 个 `ppid=1`）+ 2 格完全空转（`rc=0` 跑满）**；见证件 16 格全活（**无误伤**） |
| 真失败不被误判 | `rc` 透传 **7→7 / 127→127 / 143→143** + ⑲′-b 端到端 `FAIL/7` 且**不落**超时标记 |
| 变异体① 机制回退（换回 alarm 一行） | **4 条红**（⑲ 原 9 条仍全绿 ⇒ 只有新两格抓得住；其中「假超时」只有**树归零**那条能打红） |
| 变异体② 恒返 142 | **2 条红**（真失败被吞成 BLOCKED/2） |

★ **为什么 03 修不掉而 04 能**：03 只 `kill(-pgid)`，而本仓 `zerg` 每层子件都 `Setpgid`
⇒ 「子件自己换组」的形状（矩阵里 `gospawn -pg` 格）根本不在同一个组里，实测漏 `/bin/sleep`；
04 收的是「**组 ∪ 树快照**」，换组也还在父子树里。

### ③ `rc=142` 的语义：**沿用，不改**

- `142 = 128 + SIGALRM`。`run_step` 的超时判据**逐字**是 `[ "${HAVE_TO}" = "1" ] && [ "${rc}" -gt 128 ]`
  ⇒ 142 必命中 ⇒ 记 `rc=2` + `status=BLOCKED` + 追加 `<results>.timeouts.tsv`（逐字「超时（限时 Ns）· 判不了」）。
- **为什么改后仍用 142**：`timeouts.tsv`、汇总行「其中 N 步是超时（限时 Ns）」、自检 ⑲ 的「rc 列 = 2 / 逐字标记」
  **一行都不用改** —— 沿用 142 是这次修法能「不碰既有面」的全部原因。04 的到点出口因此**故意**不另造新码。
- ★★ **但 142 本身不是证据**：改前它同时意味着「真超时」「假超时（只杀了 bash、整树留孤儿）」
  「Go 目标压根没被杀（连 142 都没有）」三种互不相干的事。⇒ 改后**判据从「码」变成「归因」**（见 ④），
  142 只当「超时这一类」的**入口条件**，不再单独定状态。
- **状态不新增值**：全表四档是**闭集** `{PASS / FAIL / BLOCKED / REPORT}`（命令面 `gateResultsStatuses` 逐字校验）
  ⇒ 超时一律记 `BLOCKED`（=「判不了」），分流靠**独立标记表**点名，不靠加档。

### ④ 归因判据：`C1 ∧ C2 ⇒ BLOCKED`，否则 `FAIL`（fail-closed）

```
C1 归因：rc 或日志字面能机检指向「我们自设的预算」
C2 无否证：终局前没有任何「关于代码的」否证
C1 ∧ C2 ⇒ BLOCKED（不给结论）          否则 ⇒ FAIL（失败项）
```

- **`rc=11` ⇒ BLOCKED**（**改后** · 改前是 `FAIL`）：11 是命令面墙钟的退码，日志带「`墙钟到点（`」「`等超时（`」
  「`endpoint 无响应`」三者之一即 `cause=cli-wallclock` ⇒ 记 `BLOCKED` / rc 列 `2`，**真 rc 移入新侧车**
  `<results>.timeouts.cause.tsv`（`步名\tcause\t真rc` · append-only · **不进** RunID 哈希），人面写
  「超时 · 判不了（真rc=11 · via=cli-wallclock）」。
- **`137` / `143` / `255` ⇒ FAIL**（**改后** · 改前因 `>128` 被当 BLOCKED）：这三枚**归因不到我们自设的预算**
  ⇒ 一律按红算（`8` / `130` / `139` 同理）。这条是**把「归因不到我们」的假宽容收回来**，不是新 bug。
- **红不许被超时洗白**：日志里出现 `--- FAIL:` ⇒ 无论后面有没有超时，**仍 `FAIL`**；
  分片器「一片红 + 一片超时」退 `1` 也按红算（认 `⏱ 路 N **超时**` 只在**无红**的那一支）——
  这两格都有成对正负控（`P2` / `N12`）。
- **cause 词表**（写死在脚本里，读侧可复算）：`shim` · `cli-wallclock`（rc 11）· `go-timeout`（`panic: test timed out after`）
  · `shard-timeout`（分片器 `⏱ 路 N **超时**`）· `timeout1`。
- **`shard-go-test.sh` 退码域新增 `2`** = 「无红、只有超时」（改前没有这个号）；**有红仍 `1`**。
- **零行为变化的那一半**：不带 `--timeout` 的趟 ⇒ 结果表**逐字节相同**、**零新增侧车**（`N9` 硬证据：
  改前/改后 `timeouts.tsv` 与 `cause.tsv` 都是「无」）。★ 但**含超时**的趟其 `gate_run_id`（整表 sha256 前 16）
  会与旧版不同 —— 历史趟目录不动，旧 RunID 仍可复算。

### ⑤ 两层各管什么：脚本层看门狗（04/A2）⟷ 命令面墙钟（**边界表**）

| 问 | 脚本层看门狗（层二 · **改后 = 04/A2**） | 命令面墙钟（层一 · 现读即有效） |
|---|---|---|
| 谁在等 / 何时存在 | 只在**给了** `--timeout` 时存在（`HAVE_TO=1`；**默认关，不设就零代价 —— 本次没有改这个口径**） | 只在命令**声明了** `--timeout` 时存在（`inv.hasFlag`） |
| 到点杀谁 | 「这道门命令起的那**一整组 + 一整棵树**」：两轮快照的组并集 + 重算出的新单件（bash 也在组里 ⇒ 一起收） | 「本趟亲手起的那一棵」（已 `armChildGroup`；未成组时沿 `ppid` 树收） |
| 看护对象 | 门脚本自己起的**每一条步命令**（含 `env` 前缀、多段 `;`/`&&`/`\|`/`$(…)`） | 命令面**这一条命令**（一个 `zerg …` 进程及其子件） |
| **不**管 | `go test` 的 `-timeout`（层三）；**编译期**与并发支 | 门脚本自己起的**别的**子件（它只认「本趟亲手起的」）；`-timeout`（层三） |
| 两层撞车时 | 层二到点**先 TERM 后 KILL**，不给内层商量的余地 ⇒ 这一格记 142；若内层 wallclock **先**到 ⇒ 透传 `11`，再走 ④ 的 `cli-wallclock ⇒ BLOCKED` | 旧写法下把 ALRM 递给内层 `zerg` 本体 ⇒ `main()` 不 `signal.Notify(SIGALRM)` ⇒ **按 Go runtime 规矩丢弃**（实测外层 3s → 实际跑满 6s） |

⇒ **两条硬结论**：① 别把两层当冗余 —— 层二现在是「自己的看门狗自己杀组+树」（对 Go 目标同样硬），
层一是「本趟亲手起的那一棵」；② **别拿「给了 `--timeout`」当「有超时」的证据这句话，改后只对旧版成立** ——
门脚本这层对 Go 目标已有硬上界，但**默认不装配**（见 ⑦）。
★ 旧稿这一格写的「内层吞掉外层 ALRM」是**旧写法**的实测：A2 到点发的是 **TERM→KILL** 而不是 ALRM，那一格只剩历史价值。

### ⑥ 读结论的人怎么办（运维 / 外部消费者）

- 判「这趟是超时还是红」：**看 `results.tsv` 的 rc 列 + `*.timeouts.cause.tsv` 的 cause**，
  **不要**用 rc 数字反推 —— BLOCKED 的 rc 列是**折叠后**的常量 `2`，真 rc 只在侧车里。
- **跨版本别用 `gate_run_id` 认「同一趟」**：含超时的趟 ID 必变（哈希含结果表全文）；拿它做缓存键/去重的要重算。
- 按 FAIL/BLOCKED 计数做看板或告警的：**先重跑一份基线再比** —— `rc=11` 那批从红转「判不了」，
  `137/143/255` 反过来进红（63 条真日志回放里只有 **1 条**翻转：`rc=11` 那条）。
- **自检期望数**（两格都实测过，别抄中间态）：
  - **现读** HEAD ⇒ `bash scripts/gates/precommit-gates.sh --self-test` ⇒ 「断言 **201** 条 · 失败 0 条」；
  - **最终栈**（`gate-lock-exec · shard-lock · 01-prime · 02-prime · 04 · 05-goos-pin · 06 · 07 · 07b`）
    ⇒ 「断言 **232** 条 · 失败 0 条」—— **232 是最终栈的实测值**（2026-10-27 仓外副本现跑，`tail` 末行原样）。
    构成：**201 基线 ＋ 04 的 +12（⑲′-a/⑲′-b）＋ 01′ 的 +19 = 232**；`02′ / 05 / 06 / 07 / 07b` **不新增断言**
    （逐份 patch 现读新增 `assert_eq` 行为 0）。
  - ★ **别再写 220**：220 = 201 + 19，只覆盖「`01+02`（＋04 之前的 03）」那一态；03 废掉后**最终栈是 232**。
  - **本节不改任何「当时那一跑」的历史数字**（§四 / §七 / §十 那些 37 / 45 / 46 步与 201 都原样保留）。
- **改法必须过的线**：自检 ⑲ 的「墙钟 ≤ 3s」（`--timeout 2` 打 `sleep 999`）—— 实测新形态 **2.21s** 过线；
  ★ 宽限早退判据**不能用 `kill -0`**（进程死了但没 `waitpid` 收就是僵尸，`kill -0` 照样成功 ⇒ 宽限跑满 ⇒ ⑲ 当场红，
  第一版原型实测 4.5s）。

### ⑦ 本节**不**解决的问题 · **已知边界**（明写，免得被当成已闭）

- **旧稿那条「`--timeout` 对 4 条 go 步完全空转」已由 04 闭合**：⑲′-a 的同形自证就是它 ——
  旧机制对真 Go 目标跑满 3.01s、`rc=0`；新机制墙钟 ≤3s、`rc=142`、树归零。**本节不再宣称「建议独立立项」**（已立、已落补丁）。
- ★ **`--timeout` 默认态仍是不开**（`HAVE_TO=1` 才装配看门狗）：本次**没有**改这个口径，也不建议在本笔改 ——
  默认开 = 所有没有预算的步都会被一个猜出来的数值截断。**别把本节读成「超时默认已护住」。**
- ★ **真 `setsid` + 双 fork 的 daemon 仍可逃逸**：A2 的覆盖是「**同组**或**仍在 `ppid` 树里**」；
  一个自己 `setsid` 再双 fork 的进程同时离开组与父子链 ⇒ 抓不到（那一类要 cgroup / 容器，不在本格射程内）。
- **pid 复用窗口压到最小但非零**：KILL 只用「两次快照里见过、且组是自领组」的 pid，不回头打老 pid。
- **层三（`go test -timeout`）不动**：只管测试二进制，编译期与并发支无上界 —— 本节不假装它护住了整步。
- **旧稿「P5 的语义变更（待拍）」条作废**：那条待拍的是 **03** 的代价（Ctrl-C 收不到）；
  04 已用「代收同一信号再转发」补掉（见 ②.6），**不需再拍、也不再挂着**。

### ⑧ 本批声明（逐条可验收）

- **本节自身不挂任何 `add_step`**：只是把「本来要被人猜的三层同名旗标 + 142 的三种含义 + A2 的收树边界」写成可核对的一张表
  ⇒ 照 §五 口径属**非机检档**面；它要机检的那一半（`rc=11 ⇒ BLOCKED`、`137/143/255 ⇒ FAIL`、树归零）在补丁的**成对正负控**里。
- **本节不改任何既有步骤的名字 / 命令串 / 档位 / 工作目录**，也不改 `_judge` 的四档闭集
  （04 的 `+12` 全是 `自检-*` 夹具，`add_step` 的真门步零增减 ⇒ 步名冻结表与 `affected-map.json` 均不需重生成）。
- **未落状态如实在此**：九份补丁现读 `git apply --check` 全过但**未 apply**（本仓两枚脚本仍是净件）；
  本节与它们**同批**落。**03 与 05b 不打**（03 与 04 同段相撞；05b 已由 `--emit` 取代）。
- ★ **本节旧稿写的「断言 220」已作废**（见 ⑥）：最终栈实测 **232**；旧稿把 `03` 当解法的那三处叙述（抬头 / ③ 后的读法 / ⑦）**一并改写**。
