# 变更日志（Changelog）

> 格式照 **Keep a Changelog 1.1.0**〔S28〕：固定六类（`Added` / `Changed` / `Deprecated` / `Removed` / `Fixed` / `Security`）
> + 顶部保留 `[Unreleased]` 段 + 每个版本带日期版本头。版本号语义照 **SemVer 2.0.0**〔S27〕。
>
> ★ **两件并存、各司其职**（P9 · 2026-09-21 Mr2109 拍板「按你意见」）：
> 本 `CHANGELOG.md` 是**机检面**（六类分节 + `[Unreleased]` + 版本头，判据可机读）；
> **人写成文的版本档案**在 `Zerg-docs/项目文档/v<版本>/变更-v<版本>.md`（**不进本文件**，本文件只挂指针）。
>
> ★ **别把 `git log` 倒进这里**〔S28 的第一句口号〕—— OpenSSF 通过级也明文：release notes 必须是**人可读**的改动总结，
> **不得**是版本控制日志的原始输出〔S37〕。本文件每条都回答「**该不该升、升了会怎样**」。
>
> ★ **不编历史**：`[Unreleased]` 之前的版本只收录**档案里真记过**的条目，逐条带出处；档案里没有的不写。
>
> ★ **路径现值加注（2026-10-09 现读 · 只加注不改写）**：本文件各版本条目里出现的 `scripts/gates/check-*.py` / `check-*.sh`
> 等是**当时**的脚本形态；这些件已退场（Go 真搬）⇒ 现值 = Go 半 `core/cmd/zerg/check_*.go` + `zerg gate check <判据名>`。历史条目原文一字未动。

## [Unreleased]

> 在建版本 **v2.5.16**（**未发布** · 不写发布日期；版本真源 `core/internal/version/version.go` 的 `const Version` 现读 `"2.5.16"`；四处同版由门② 机检）。
> 完整账见 `Zerg-docs/项目文档/v2.5.11/变更-v2.5.11.md`（人写面）与同目录 `收尾-v2.5.11-20260923.md`（收官账）。
> 本节只列**已记账**的条目，逐条带出处。

### Added

- **缺口收口四波 + 波H（主仓五件）**：归档/仓外仓命令面（`archive hash` / `archive manifest` / `archive verify`）·
  加模型与热加载（`model add` / `config reload`）· 卵面开放**只读投影**（`egg ls` / `egg show`）·
  现值面 ↔ 声明面**两列并给**（`core ps` / `core daemon ls --declared`）· `core restart` 接真执行体
  （D3 族 `--confirm` 必填）· `repo commit --only <点名路径>` + `--waive <步名> --reason`（带审计）。
  出处：`变更-v2.5.11.md` §一 第 1–8/21 条 · §二 第 1–2 条 · 主仓提交 `505b9b86` / `84ec1678` / `0c8a397f` /
  `e1cab8f9` / `56dda97f` / `16b9b845` / `531a5ef6`。
- **`gap` 族命令面**（`gap ls` / `gap add` / `gap verify`）：缺口账从「只在文档里记」变成「命令面读得到」——
  只读档与干跑档齐备，`--json` 机器面同批。出处：主仓提交 `4fbb6037`（族面）· `05a835cb`（判据件 + 门⑩ 三态登记）·
  `07ec3de6`（契约面 13 格 + 基线现算同步）· `237fcebc`（`gap add` 干跑档 `--json`）。
- **门禁的机器读面**：`gate show <步名> --json`（闭集四格 `scope` / `mode` / `criterion` / `log`）·
  新命令 `gate results [--last] [--json]`（上一趟四数 + 逐步读数）· 门⑱ 判据件加 `--json`（v1.1.0 → v1.2.0）。
  为什么升：门禁跑出来的结论要能被**别的程序**读走，写在终端里等于只有人看得到。
  出处：主仓提交 `1787e30e` · `3b198d6b` · `382f72ff` · `b1dddf37`。
- **UI 立 launchd 常驻服务**（`~/Library/LaunchAgents/com.zerg.ui.plist` · 照 `com.zerg.core` 逐项对读）：
  界面进程改由系统服务托管（裸启的那一枚 pid 83695 已退 · 新 pid 6675），服务声明面随之两处归零（门⑧ 3==3 · 门㉒ S2 1==1）。
  出处：主仓提交 `2e97c83f`（`a5482ece` 为其前置登记）。
- **归档区按需装载命令面**：`scripts/svc/archive-mount.sh`（`on` / `off` / `status` · 三档退码 0/1/2/64 · 幂等 ·
  未挂即悬空符号链接 fail-closed）；归档形态由「mode 位只读」升为「挂载档只读」（owner 也写不回），**不常驻 · 不装 launchd**。
  出处：主仓提交 `3f554e45` · `7c0e4f6a` · 主仓提交 `9fb0cec1`。
- **公开面 CI 适配 v1.1（波A–F）**：公开面测试面白/黑名单 61 行（逐包写明「为什么它在公开树里无意义」）·
  契约矩阵**分档**（同一 case 允许「本机期望 1 / 公开面期望 8」两值并存）· 自洽闸加**双方 HEAD sha** ·
  替换规则级机检（门㉙）· 逐包点名一致性（门㉚）· 公开树台账加「公开面对应件」列。
  出处：`变更-v2.5.11.md` §一 第 9–14/16 条 · 主仓提交 `59642a59` / `e4e4c571` / `b7598d1a` / `6088b332` / `ad711669`。

**2026-10-27 落件批（在建设版本 `2.5.16` · 下列四条工作树已改、未提交）：**

- **`zerg gate ps` 锁段加 5 个证据格（`--json` 字段 15 → 20）**：锁段由「5 格 + 一个一问两答的 `lock_held`」
  改成 **10 格** —— 新加 `lock_state`（`held` / `free` / `unknown`）· `lock_file`（锁件自身的存废 ——
  **旧 `lock_held` 的全部信息**）· `lock_pid_alive` · `lock_start_match` · `lock_probe`（非空 = 这一格是猜的/探不动）。
  **只增不改**：旧 5 个键名（`lock_held` / `lock_pid` / `lock_start` / `lock_step` / `lock_cmd`）一个未动。
  ★ **外部使用者怎么办**：按名取字段的消费方无影响；**按位置取、按固定键集合枚举、或对人面表格列序做断言**的
  消费方要补这 5 格；`lock_probe` 非空的格子先别当结论读（那是「探不动」，不是「没问题」）。
  出处：`core/cmd/zerg/family_gate_ps.go` 的 `gatePSFields` · 新件 `core/cmd/zerg/family_gate_lock_read.go`（三合一探针）。
- **`zerg gate check check-affected-map --check` 加 ④ 指纹格 + ④′ 全文对拍格（退码 `4`）**：
  旧 `--check` 只比三类（悬空声明 · `faces ⟷ add_step` 的 `D==N`），`input_fingerprint` **只打印、截 16 位、从不重算**
  ⇒ 盘上旧表叠一行手改指纹，实测仍 `rc=0`。新 ④ 用生成器**同一个** `afmBuildMap`（不另写第三份入键算法）现算
  **64 位全串**逐字比、点名盘上 `<件>:<行>` 并把两枚值并印；④′ 再逐字段比其余正文（豁免 `source_head`〔自指〕与
  `input_fingerprint`〔归 ④〕）。两格同码 `4`，退码阶梯 `2 > 4 > 3 > 1`；**缺读数 ⇒ `1`**（fail-closed）。
  代价：门84 由 ≈0.04s → ≈0.9s（**不进** `FAST_STEPS` ⇒ 快速档一字不变）。
  ★ **外部使用者怎么办**：改过 `go.mod` / `gate-coverage.config.json` / 门脚本却没 `--emit`，从此在本格**一律 `rc=4`**
  （以前是静默绿）；收到 4 的正解 = 重跑 `zerg gate check check-affected-map --emit --yes` 并把
  `scripts/gates/affected-map.json` **同批**提交。④/④′ 是**必要**条件、不是充分条件 —— `source_head` 与派生面
  （`undeclared` / `evidence` / `faces` / `dropped_ghosts`）不在指纹入键，别把它当「整表已对过」。
  出处：`core/cmd/zerg/check_affected_map.go`（④ 指纹格 · `afmCheckFulltext`）。
- **新件：夜间全量门 `scripts/nightly-gate.sh`（+ `scripts/nightly-gate.README.md`）**：
  提交闸只跑 `--fast`（便宜子集），全量档与两棵 Go module 的 `go test ./... -count=1` **不在必经路径**上
  ⇒ 全量面的红会被拖到发布前才炸。本件把「全量」钉在**时间**上（launchd 03:00），产物全落仓外
  （`ZERG_NIGHTLY_STATE`，默认 `~/.zerg/state/nightly/<YYYYMMDD>/`），stdout 末行恒为机器可读
  `NIGHTLY_RESULT=OK|FAIL steps=…`；`--dry-run` 只打印计划（**不建目录、不跑任何一步**）。
  与提交门的关系：**不与提交抢锁** —— 跑前先探「有没有本仓这一把门在飞」，判据是**分层收窄**的三条：
  形状（`argv[1]` 基名恰为 `precommit-gates.sh` · 非自家祖链 · 排除干跑档）+ 持续（`etime ≥ 3s`，
  `ZERG_NIGHTLY_GATE_MIN_AGE`）+ 语境（`lsof` 取 cwd 解析到本仓这一把）；在飞就等
  （上限 `ZERG_NIGHTLY_WAIT_MAX`，默认 1800s），等满**放弃门步（rc=75）而绝不叠跑**。
  ★ **外部使用者怎么办**：判「有没有门在跑」请读 `zerg gate ps --json lock_state`（或本脚本退出码），
  **不要 grep 进程表** —— `pgrep -f` / `ps|grep` 那一族正是本件修掉的误判源（开着锁件的 `tail -f`、扫日志的
  `grep`、`pkill -f`、乃至**判定命令自己那条 `ps|grep`** 都会被「命令行里出现 gate 字样」的旧判法读成「门在飞」而空等）。
  锁件整个不在时存在 fail-open 窗口（门才跑 <10s 会判空闲并行）⇒ 本件改要该进程**自证跑满**
  `ZERG_NIGHTLY_GATE_NOLOCK_AGE`（默认 10s）。退出码 `0` 全绿 · `1` 有失败步（含等锁超时放弃 = 75）·
  `2` 用法错/前置缺件 · `90` 自身语法自检（`bash -n`）不过。
  出处：`scripts/nightly-gate.sh` 件头「三条硬规矩」「退出码」两段 · `scripts/nightly-gate.README.md`「等锁条件」。
- **新件：确定性盘点尺 `scripts/checks/determinism-lint.sh`（+ 守则 `docs/zh/规范-确定性测试.md`）**：
  从**一把尺**变**两把尺** —— 除既有 `HITS`（`time.Now(` / `time.Sleep(` 裸墙钟面）外，新增第三计数量
  `WALKS`（`_test.go` 里对**真仓根**发起的 `Walk` / `WalkDir` / `ReadDir`；`t.TempDir()` 派生的夹具根**不计**、
  带 `determinism-lint:allow` 的计 `WAIVED`）。`--baseline` 两把尺**各认各的键**（`[hit]` / `[walk]` 标记分流、
  互不覆盖），`--fail-on-new` **两个量都判**。现跑：`bash scripts/checks/determinism-lint.sh` ⇒
  `HITS=209` / `WALKS=98`（2026-10-27 本笔现跑 · **活数**，随用例增删变动，别抄成固定基线）；
  `--self-test` 全过（含 ⑦「两个计数量的基线互不串」）。
  ★ **外部使用者怎么办**：只用 HITS 的老用法不受影响；一旦吃 `--fail-on-new`，**必须同时给两个键设基线** ——
  否则新增一处走树就会被判「新增」（这不是误报，是原先没被计量的第二类放大器）。形参根 helper 一律被
  **保守计入**（宁可多数不可漏数），夹具专用 helper 请在那一行写 `determinism-lint:allow`。
  出处：`scripts/checks/determinism-lint.sh` 件头「计数量」段 · `docs/zh/规范-确定性测试.md`。

### Changed

- **门禁步骤表 83 → 97 步**（**快速档仍 30 步**，提交速度不变）；**契约矩阵 363 → 408 格**；
  **命令树 108 → 118 条**。为什么升：本版新接的三道（门㉙ / 门㉚ / `TMPDIR` 步）**都不进快速档** ——
  贵步留在全量档，日常提交只跑便宜且与「刚改的东西」直接相关的那批。
  出处：`变更-v2.5.11.md` §二 第 4–5 条 · 现读：`bash scripts/gates/precommit-gates.sh --list | grep -cE '^\s+[a-z-]+\s+(tri|rc|tri-report|empty)\s+'` ⇒ `97`；`FAST_STEPS` 现读 **30** 条；
  `core/cmd/zerg/testdata/cli-matrix.json` 的 `cases` 现读 **408**；`core/cmd/zerg/main.go` 的 `path:` 现读 **118** 条。
- **信任级别取值 ASCII 化**：服务端发机器码（`new` / `official` / `unknown`）+ UI 比码 + 显示层补 i18n 键
  ⇒ 代码里**不再直比中文字面量**（界面文字不变）；同批收回 i18n 基线两条登记，基线 **11 → 9 行**。
  出处：`变更-v2.5.11.md` §二 第 1–3 条 · 主仓提交 `4fdbdf00` / `66e93cfe`。
- **公开面 CI 机器行钉死 runner**：`publish/ci/ci.yml` ×6 与 `release-agent.yml` ×3，共 **9 处**浮动镜像改
  `ubuntu-24.04`。出处：`变更-v2.5.11.md` §二 第 6 条 · 主仓提交 `71843d9b`。
- **`--json` 不给字段的退码 `1 → 2`（语义归位 · `K2` 甲档归一）**：给了 `--json` 却不给字段
  （如 `zerg gate run --json`）⇒ 退码由 `1` 归到 **`2`**（用法错）；stdout 仍是 **0 字节**（危险动作档是机器可读错误包封），
  字段清单仍走 `stderr`。**为什么升**：退码表（`zerg help exit-codes` · 唯一真源）说「用法错 = `2`」，
  旧实现这一格却写 `1` ⇒ 与自家表不同向（属「**规格自身有错**」，**以表为准**）。
  ★ **这是可被外部脚本观察到**的行为变更（照 `AIP-180` `Semantic changes` + Hyrum）：按 `rc == 1` 判「参数没给全」的
  脚本/CI **要改判 `rc == 2`**（或用 `zerg help exit-codes` 的语义名，别把数字抄进判据）—— **不静默改**。
  同批（一笔）：实现（`requireFields` **回码** ⇒ 36 个调用点只转发码，码**不再在各调用点决定**）· 契约与自描述面
  （`exitcodes.go` 的**表不动**，文案里的码**取自表**：`grep -rn 'exit 1' core/cmd/zerg/helptext.go core/cmd/zerg/contract.go` ⇒ 0 命中）·
  矩阵**同批重冻**（`want_rc` `1 → 2` 的格 **26** · 四数 **415 / 119 / 0 / 0 不动** · 单列一格
  `script/inventory/sync#--json 不给字段` 的 stdout 字节数 `293 → 292`：包封兜底 `kind` 随真退码派生 `failed → usage`，逐字节少 1）·
  公开面照会（`publish/docs/CLI.zh-CN.md` / `CLI.en.md` §0「本版须知」）。
  出处：`Zerg-docs/项目文档/v2.5.12/设计-CLI机器读面-v1.2-20260924.md` §六 `R-1`–`R-6` / `R-8`–`R-12`（2026-09-24
  Mr2109 拍：**`K2` 甲档归一 = 归退码表（`2`）**；正解 = 把码搬回漏斗，**不是**把 36 处 `1` 手改成 `2`）。

**2026-10-27 落件批（续 · 同上，工作树已改、未提交）：**

- **`lock_held` 语义修正：从「锁件在不在」改成「真有人在持锁」；锁态判不了退 `8`**：
  旧 `lock_held` = **锁件存不存在**，而该件按设计**永不 unlink** ⇒ 恒 `yes`（实测锁件里写着 `pid: 99999`、
  该 pid 根本不存在，旧实现仍报 `held=yes, lock_pid=99999`）。新 = **flock 现读 ∧ pid 活 ∧ `lstart` 对拍**
  三合一，只有活锁出 `yes`；旧那条信息**完整保留**在新格 `lock_file`。
  「残件 / 死 pid / PID 重用（`start_match=no`）/ 探不动」这类**判不了**的格子：读数照印、**结论退 8**
  （三态原则 —— 判不了 ≠ 没问题，**不用 0 洗白**）；`gate progress` 与 `ps` 共用**同一探针**（删掉自读锁件的
  那一份），证据互斥时人面写「判不出」，`gate progress --json` 的 `alive=false` **不再等于「确认没活」**。
  `gate ps` 的 summary 一句随之改写（**四件命令参考页的派生源**）。
  ★ **外部使用者怎么办**：`lock_held=yes` 从此是「**真有人在持锁**」，**不要再把它当「锁件在不在」**
  （那层意思读 `lock_file`）；`set -e` 脚本要显式区分 `8`（锁态未知 = 不给结论）与真红；
  人面 `gate ps` **多一行 `锁：…`**，按行号/行数解析的要改。
  出处：`core/cmd/zerg/family_gate_ps.go` · `family_gate_progress.go` · 新件 `family_gate_lock_read.go`。
- **受影响图补上 `go.mod` 的 `replace` 闭包：改 `shared/**` 现在会选中 `core` / `agent` 的步**：
  旧边表只认**本面**的步 ⇒ 本仓实测「改 `shared/**` 只影响 4 步」（漏跑）。新 `afmModEdges` 从仓内**所有**
  `go.mod` 现读 `replace`（单行 + 块式；只认 `./` `../` `/` 开头且盘上在仓内的目录目标，**零硬编模块名**），
  步集合 = 本面步 ∪ 消费者闭包步（传递 + 环保护），边表并入指纹入键（只取语义、不取 `go.mod` 原文）。
  实测本仓得 `{shared: {core, agent}}`：改 `shared/resources/fit.go` 由 **4 步 → 18 步**
  （`18/223` = 8.07%，不触发转全量）；方向性成立 —— 改 `core/go.mod` **不**拉 `agent`；
  `kind` / `pattern` 与步面总数 **223 一字未变**。
  ★ **外部使用者怎么办**：`zerg affected-steps` 对 `shared/**` 的输出会明显变长，
  `zerg repo commit --only shared/...` 会多跑 core/agent 那一批步（**一趟更贵，但以前是漏跑**）；
  对步数/步名做硬断言、或缓存了「shared 只影响 4 步」的脚本，请按 **18 步**重建基线。
  出处：`core/cmd/zerg/check_affected_map.go`（`afmModEdges` / `afmModEdgeLines`）。
- **`zerg ui start` 的回读等待可注入：新增 `ZERG_UI_START_WAIT`（不设 = 行为逐字不变）**：
  `ui_start.go` 的 ④ 那次 `time.Sleep(4*time.Second)` 改为 `uiStartWait()` —— 读 `ZERG_UI_START_WAIT`
  （`time.ParseDuration` 语法：`0` / `5ms` / `4s`），**未设 ⇒ 4s**；非法值 / 负数 **静默退回 4s**
  （不报错、不改退码、不动 stdout / stderr）。该旋钮**不进 `zerg help`**、只在 ④ 这一处读取 ⇒
  生产不设 env 时行为、耗时、三面输出与改前**逐字节相同**（收益全在测试侧：原先被判成「冷启 8/16 次」的
  12 秒其实是 3 次产品回读等待）。
  ★ **外部使用者怎么办**：不设就什么都不会变；只在测试/自动化里想缩短耗时才设 —— 注意它**不是**命令面旗标
  （`zerg help` 里查不到），且同时依赖「UI 真起来」的断言别把它调到 `0`（会提前回读）。
  出处：`core/cmd/zerg/ui_start.go`（`uiStartWait` / `uiStartWaitEnv`）· 测试侧 `TestUiStartWaitKnob*`。

**2026-10-27 落件批（续二 · 门面语义与提速 · 落件状态逐条见「出处」行）：**

- **`gate wait` / `gate progress` 判不出 ⇒ 三态 `alive_state` + 等满 + 退 `8`（不再「假装收工」）**：
  旧：「`pid` 已死但 flock 仍被持」「疑 PID 重用」「锁件读不到」这三类判不出来 —— `gate wait` **51ms 就返回 `rc=0`**（假绿），
  `--exit-status` 退 `1`（假红），`gate progress --json` 只有一个布尔 `alive=false`，读不出「没活」还是「不知道」。
  新：新增恒在三态 `alive_state ∈ {alive,dead,unknown}`（唯一判定口 `gateProgressAliveState`，人面与 JSON 同源），
  `gate progress` / `gate wait` 两个 `fields:` 各插一格（**必须同批**：`check_fields_face_parity` 拿二进制「合法字段」表与命令表声明对拍），
  schema `1.1 → 1.2`；`gate wait` 循环改成 **unknown 继续等、dead 才 break**，unknown 到点**退 8**，
  `--exit-status` 加防线不许漏成 `1`；`gate ps` 的退 8 判据同步扩到 `lk.State == "unknown" || lk.Held == "unknown"`
  ⇒ 三口径一致。四档实测：修前 `progress 0 / wait 0（51ms）/ --exit-status 1` ⇒ 修后 **8/8/8**，
  判不出档**等满 2.91–2.94s**（`--timeout 3`，不是 0.1s 就回来）。`alive` / `alive_known` **零改动**（后者仍只是合成标记，不进字段表）。
  ★ **外部使用者怎么办**：把 `gate wait` 的 `rc=0` 当「门跑完了」的脚本，从此在**判不出**的格子上会收到 **`8`**（不是 `0`）——
  请显式区分 `8`（不给结论）与真红 `1`；吃 `gate progress --json` 的按 `alive_state` 三态判，**别再用 `alive=false` 推「确认没活」**；
  判不出档会**等满** `--timeout`（实测 2.91–2.94s / 3s），按「秒回」写的超时补偿要放宽。
  出处：`core/cmd/zerg/family_gate_progress.go`（`gateProgressAliveState`）· `core/cmd/zerg/cmdtable_gate.go`（两处 `fields:`）·
  新件 `core/cmd/zerg/gate_wait_unknown_test.go`（钉 N4b/N5/N6 三档）· 设计稿 §69。**落件状态：工作树已改、未提交。**
- **门112 加牙：判据侧件取不到（A 档）⇒ `rc=2`；真过期（C 档）仍不拦**：
  旧：`check-stale-frozen` 件头自述「只报告，不进退码」，`csfRun` 把攒出来的过期清单**一个都没用** ⇒ 直接 `return 0`，
  JSON 里 `rc` / `mode` 还是写死 ⇒ 面级空转（`scripts/gates/` 在、冻结件全缺）也返回 `0` = **假绿**。
  新：把同一函数里**已经存在的** fail-closed 判据下沉到面级 —— **A 档（判据 / 量具侧件取不到）⇒ `rc=2` 并点名缺面**；
  **C 档（真过期）不加码**（硬理由：7 个子类里 6 个已被 owner 门在同一事实面判；第 7 个 help `bytes` 门69 明文「降级为观察值 · ✗ 不进 rc」，
  而真仓 3 处过期里 2 处正是 bytes-only ⇒ 拦了会推翻主判据、造出假红）。四格夹具实测 fx-A1/A2/A3 `rc=0 → 2`（A+C 并存时 C 仍标 C、互不吞），
  真仓（3 处 C、0 处 A）**`rc=0` 行为不变**，只多一列「档：」。同批跟改 3 格自检形状（人面 / `--json` / 字段面），**不放宽**。
  ★ **外部使用者怎么办**：`rc=2` 的语义是「**这道门判不了**（件缺）」，**不是「有过期」** —— 按 rc 分流 FAIL/BLOCKED 的看板要把它归 BLOCKED；
  `--json` 的 `rc` / `mode` 不再写死，按字段读；**真过期仍是 `rc=0`**，别把 0 当「过期已清」。
  出处：`core/cmd/zerg/check_stale_frozen.go` · `core/cmd/zerg/check_stale_frozen_test.go` ·
  `~/.zerg/state/stale-frozen-teeth-design-20261027.md` · 设计稿 §73。**落件状态：工作树已改、未提交。**
- **门脚本两条 `go build` 步钉死 `GOOS=darwin GOARCH=arm64`（结果不再随宿主 env 漂）**：
  旧：`core: darwin build ./...` / `agent: darwin build ./...` 的命令串是裸 `go build -buildvcs=false ./...`
  ⇒ `GOOS` / `GOARCH` 一旦被别的东西置位，这两步验的就不是 darwin（`A′` 那条 `-o /dev/null` **不加**：多包模式本就丢弃输出，加了只改指纹不改行为）。
  新：两步命令串改为 `GOOS=darwin GOARCH=arm64 go build -buildvcs=false ./...`；linux 两条与 `shared: build` **不变**，
  `go test` ×7 / `TMPDIR` 步 / B7a·B7b / `go vet` 命令串**逐字未变**。实测：步级 core `PASS 4s→4s`（各 2 次）、agent `PASS 1s`；
  语义等价（产物 `diff -rq` 无差异 10/2 件 · `go list -export` core 60/60 · agent 15/15 缓存路径逐字同）；
  有牙（玩具 darwin 件放类型错 ⇒ `GOOS=linux` `rc=0` / `GOOS=darwin` `rc=1`）。冻结串只含步名、不含命令串 ⇒ 步名冻结表无需同步。
  ★ **外部使用者怎么办**：按**命令串逐字**对拍 `--list` 或冻结表的消费方要接受这两行的新前缀（步名 / 步数 / 档位 / 工作目录都没动）；
  改完脚本**必须重跑** `zerg gate check check-affected-map --emit --yes` 并把 `scripts/gates/affected-map.json` 同批提交 ——
  `input_fingerprint` 吃的是 `precommit-gates.sh` **整件 sha256**，**只改注释也会变**（`05b` 那条单行补丁已废：map 现由 `--emit` 生成）。
  出处：`/tmp/tofix/patches/05-goos-pin.patch` · 设计稿 §72。**落件状态：仍是补丁 · 未 apply。**
- **`check-affected-map --check` 提速：p50 991 ms → 78 ms（12.7×）**：
  旧：`afmModEdges` 为了找 5 个 `go.mod` 走**整棵全树** `WalkDir` —— **246,348 个目录项**，其中 `ui/target` 166,168 ＋ `wall/target` 55,609
  ＋ `tools/ocr/venv` 20,616 = 全树 **98.5%**；且 `afmBuildMap` **走了两遍**（`afmFingerprint` 内部又走一次）⇒ 边表 371 ms（静场）～1131 ms（忙场）。
  新：A `git ls-files` 清单（pathspec 写法实测 **5143 ms** ⇒ 必须全量列 + Go 侧过滤）＋ B **一趟只算一遍** ＋ C 剪枝 `target`/`venv`/`.venv`
  ⇒ 边表 **13.9 ms**、建表 **29.3 ms**、端到端 **p50 78 ms（12.7×）** / mean 81（16.6×）/ max 117（旧 5650）。
  进程级全局缓存**被否**（自检 ⑫ 在同一夹具 root 删 `replace` 后要求新表，全局记忆会让它静默假绿）。
  ★ **外部使用者怎么办**：`--emit` 逐字节相同（27,308 B · sha `bcb581ef…`）、`--check` stdout 逐字节相同 ⇒ 消费方可无感升级；
  但两条边界**已知且未改**：A 案**不扫 git 忽略面**、C 案**看不见 `target/` 下的 `go.mod`** ⇒
  换一个「靠 `.gitignore` 藏 `go.mod`」或「把 `go.mod` 放进 `target/`」的仓，边表会漏（本仓差集 0）。
  出处：`core/cmd/zerg/check_affected_map.go`（`afmModEdges` / `afmBuildMap`）· `~/.zerg/state/afm-edges-perf-20261027.md` · 设计稿 §67。
  **落件状态：工作树已改、未提交。**
### Deprecated

- （本版档案里**无已记账的弃用条目**。）★ 口径不是「这一节可以省」—— 一旦本轮动了契约主号，
  **必须**在本节点名并写明**四步**（标 `deprecated` 进 `warnings[]` → 文档删示例 → 导出处删字段 → 下个大版本删字段），
  见 `core/internal/contract/registry.json` 的 `change_flow.breaking_change_deprecation`。

### Removed

- （本版档案里**无已记账的删除条目**。）★ 口径同 `Deprecated`：删任何对外面都**必须**在此点名，
  且受「先建后删」（新系统就位 + 有落点 + 逐项清单交拍）这条铁律约束。

### Fixed

- **门㉓ 对象集订正（缺口 `Q-117` · Mr2109 已拍「甲」）**：归档区 3 枚**自述元文件**搬进只读镜像后三条基准来源
  全落空 ⇒ 门㉓ 判「无可比基准」rc=8。订正 = **对象集逐条写死**（归档记录里登记的正文件 37 件为被证明对象 ·
  元文件**显式登记**为「不属被证明对象」并逐条打印理由，不静默过滤）。
  为什么单列：**新红不是门禁变严，是改动把对象的基础弄没了** —— 对象集不写死的判据会凭空冒红。
  出处：主仓提交 `9fb0cec1` · `收尾-v2.5.11-20260923.md` §6.2。
- **门⑱ 判据面互斥（缺口 `Q-114` · 已闭）**：`W4`（落地）与 `W5`（排除）同时做对时 `W5` 必红 ⇒
  豁免窄到「表元素行」并把「排除声明里的字面串」不算运行源读取 · 自检补第 ⑱ 格。
  出处：主仓提交 `6eeee7e7` · 门⑱ 判据件 v1.1.0。
- **归档区挂载点路径现读现算**：启动时一次性取值会把挂载点定死成未归一形态 ⇒ `on` 首次回读假红 rc=1；
  同批给动作后读数加**有界等待**（≤3s，非轮询）。出处：主仓提交 `7c0e4f6a`。
- **两条 core 长跑测试步加显式超时**（`-timeout 25m`）止血：`core/cmd/zerg` 整包用时压在 `go test` 默认十分钟线上
  （缺口 `Q-109` · **已定案 ⇒ 不结转**（账 `§一.6`）—— `gate results` 出口已落 ✓ · 余「瘦身」归 `C-01`；实证：24 条影响面收进显式贵档 `ZERG_DEEP=1`（提交 `0467871f`）⇒ 默认档整包 `428.22s → 23.69s`。出处：主仓提交 `14c4c488` · `Zerg-docs/项目文档/v2.5.12/缺口总账-20260923.md` `§一.6`。）

**2026-10-27 落件批（续 · 同上，工作树已改、未提交）：**

- **`zerg gate ps --json <字段>`（空格形式）恒退 `2`**：旧实现拿**原始 argv** 判位置参数，把旗标值当位置参数
  ⇒ 文档自己登记的用法串 `--json lock_state` 跑不通（只有 `--json=…` 等号形式可用），而同族的
  `gate progress --json alive` 早已判过（同一解析面，纯自伤）。现两种形态都 `rc=0`。
  ★ **外部使用者怎么办**：可以放心用文档里的**空格写法**；为绕这个 bug 改成等号、或自建 argv 预处理的脚本可以回退。
  出处：`core/cmd/zerg/family_gate_ps.go`（`cmdGatePS` 只判 `inv.args`，不看原始 tail）。
- **`gate ps` 人读面不印锁 / `gate results` 硬编码锁路径**：锁行 append 进 `rows` 而人面只印四格
  ⇒ 多一行空白、锁信息人看不见；现人面印 `锁：…` 一行（含 5 个证据格）。`family_gate_results.go` 里
  **硬编码**的锁路径已被实测证伪（`ZERG_GATE_LOCK_DIR` 指向死锁件时仍从趟根读出活 pid），现统一走
  `gateLockPathForRunRoot(root)`（与 `gateInstanceLockPath()` 同源，**不另造解算**）。
  ★ **外部使用者怎么办**：`gate ps` 人面输出**多一行**（按行数/行号解析的要改）；用**非默认**
  `ZERG_GATE_LOCK_DIR` 的场景从此读数正确（以前读的是另一把锁）。
  出处：`core/cmd/zerg/family_gate_results.go` · `family_gate_ps.go`。
- **`zerg audit hardcoded-addr --json` 缺字段先报用法错（那 ≈1.1s 的读面不再白跑）**：在写旗标牙之后、
  **读面之前**插 `requireFields` 早退（沿用同族 81 处既有写法）⇒ 真仓 `--json` 由 1.14–1.20s 降到
  **0.02–0.03s**（三跑）；退码 / stdout / 包封与旧序逐字同（仍 `2` · 0 字节 · `json_fields_required`）。
  唯一行为差：「`--json` 缺字段 ∧ 仓根不认」**双错同存**从 `rc=8 / 355B 包封` 变 `rc=2 / 0B`
  （拍板：问题本身都问错了，就不该假装能评估）。
  ★ **外部使用者怎么办**：同时踩「缺字段 + 仓根不认」两个错的调用方，退码从 **8 变 2** —— 按 8 处理
  「仓根不认」的分支请把用法检查提到它前面；**只缺字段**（单错）的退码与包封**未变**。
  ★ **落件状态**：本件在 `top30-batch1a §9-2` 记「**待拍**」（G7）—— 若该件出笔，本条**同批删除**。
  出处：`core/cmd/zerg/family_audit_addr.go`（`cmdAuditHardcodedAddr` 的 `requireFields` 早退）。

**2026-10-27 落件批（续三 · 脚本面：三份补丁已仓外实测 · 本仓未 apply）：**

- **并发判据改「flock 优先」：伪并发不再误拒，旧 `ps` 启发式也不再能被改名绕过**：
  旧：拿锁**之前**扫 `ps -Ao` 全表（695 行 / 19.8 ms），用「`bash` + 脚本路径实参」的 awk 启发式数「别的门根」，`>0` 就 `rc=2`。
  它与锁**完全无关**（锁修好后只剩误报），更糟的是：**把门脚本改个名，`ps` 就认不出来 ⇒ 直接放行**（实测 base `0/0`）。
  新：判据改成 **flock 优先、`ps` 只作佐证**。四组实测 —— ① 单发全 `rc=0`，把 `ps` 换成 `exit 127` ⇒ base 变 `rc=2`（挂）、新 `rc=0`，
  耗时 **5.2 ms vs 19.8 ms**；② **真并发** base/lock/新 都 `0/2`，**门改名 ⇒ base `0/0` 放行、新仍 `0/2`**；③ **伪并发**（脚本副本 / argv 带脚本名、均不持锁）
  base/lock **误拒 `rc=2`**、新 `rc=0`；④ 脏锁件 + 锁空闲 ⇒ 三档 `rc=0` 接手，锁被残留子进程握着 ⇒ `rc=2` + `lsof` 报出真持有者。
  五档里只有「锁空闲」是绿；`ZERG_GATE_STRICT_PS=1` 可恢复旧口径。
  ★ **外部使用者怎么办**：判「有没有门在跑」请读**锁**（或 `zerg gate ps --json lock_state`），**别 `grep` 进程表** ——
  `pgrep -f` / `ps|grep` 那一族正是本件修掉的误判源；`ZERG_GATE_STRICT_PS=1` 只是回旧口径的旋钮，别当生产配置；
  `rc=2` 的文案现在带持锁者 pid，按旧文案逐字匹配的脚本要改。
  ★ **叠加约束**：**语义上必须锁补丁先落**（只加 06 时真并发是 `0/0` ⇒ 会把锁的拦截能力废掉）。
  出处：`/tmp/tofix/patches/06-root-count-flock-first.patch` · `~/.zerg/state/root-count-check-patch-20261027.md` · 设计稿 §68。
  **落件状态：仍是补丁 · 未 apply。**
- **锁件打不开时不再无限 `exec` 重入：44 次 / 3s → 1 次 · 0.08s 退 `rc=2`（fail-closed）**：
  旧：`acquire` 的 `sysopen` fail-open 分支照抄了正路 `exec @ARGV` 的惯用法 —— 但那时**什么也没拿到** ⇒ `exec` = **从头再走一遍门**；
  重入后唯一守卫（`ZERG_GATE_LOCK_HELD=1` + 读锁件 `pid:` 行）**必然失效**（病因正是「锁件读不了」）⇒ 无守卫、无深度计数、无一次性标记，
  每 67–86 ms 一拍、**不封顶**。实测锁件 `000`：3 秒窗口 **44 次重入**（多轮 35–45）、**永不退**、一步不跑、
  CPU 0.88s/3s（≈29% 一核，随时间线性增长），10 秒 **149 次**；`--self-test` 不是「漏测」而是**挂死**（>7 分钟）。
  新：走 **B（fail-closed，`rc=2`）** —— 锁件打不开就**不给跑**并打印出口。实测 **1 次 · 0.08s 退 · `rc=2`**（锁件 `000` / `444` 两档同）；
  负控：正常路径 6 轮 `rc` 全 `0/0`，stdout / stderr / 锁件**逐字相同**，并发拒执 stderr 逐字相同。
  否掉 A（只把 ∞ 压成 1，代价是锁坏时**无锁照跑** = 单实例闸静默失效 + 新可伪造 env）与 C（EACCES 是结构错，重试 3 次回到同一岔口）。
  ★ **外部使用者怎么办**：以前「锁件坏了也照跑」的环境（只读挂载 / 权限错 / 同名目录占位）从此**一律 `rc=2` 不给跑** ——
  这是有意的 fail-closed，**没有 `--force` 口**，请修锁件或权限；`ZERG_GATE_STRICT_PS=1` **不能**绕过这一条
  （**06 不能替代 07**：只落 06 并开该旋钮 ⇒ 实测 **45 次 / 3s 又回来**）。
  ★ **已知边界**：Go 侧 `mpAcquireLock` **仍 fail-open** ⇒ bash 与 Go 在「锁件开不了」上**口径不同**（建议另单）；
  `mkdir` 的 fail-open 保持原样（有意不对称）；`05` 新增的两支 fail-open（fcntl / dup2）实测**不循环**，
  但仍会**静默无锁跑完整套门** —— `07b` 是对它们的**可选**同规件，不与 07 混提。
  出处：`/tmp/tofix/patches/07-lock-no-reexec.patch`（＋ 可选 `07b`）· 设计稿 §76。**落件状态：仍是补丁 · 未 apply。**
- **超时看门狗（04 / A2）：Go 目标不再「跑满、`rc=0`、零提示」，到点后整棵树归零；`03` 废**：
  旧：`to_wrap` 是 `exec perl -e 'alarm shift; exec @ARGV'` —— 押两条假设「bash 会 exec 掉自己」「目标会被 SIGALRM 打死」，**两条都不成立**：
  单条命令 + Go 目标 ⇒ **完全无限时**（实测跑满、`rc=0`、一个字都不提示）；多段命令（`;`/`&&`/`|`/`$(…)`）⇒ **假超时**
  （`rc=142` 记「判不了」，但整棵树含 Go 留成孤儿 `ppid=1` 继续跑）。全部 264 步：192 空转 / 32 假超时 / 40 半截 / **0 条收干净树**。
  新：`to_wrap` 换成 **A2 看门狗**（**签名一字不变**，唯一调用点不改）：fork 子件 → 子件 `setpgrp(0,0)` 自成组 →
  到点**先快照整棵后代树**（`ps -Ao pid=,ppid=,pgid=`）→ TERM（先组后单件）→ 宽限 `TO_WRAP_GRACE`（默认 2s；
  早退判据是 **`waitpid(WNOHANG)`**，**不用** `kill -0` —— 僵尸的 `kill -0` 照样成功）→ **再快照一次** →
  KILL **两次快照的组并集 + 重算出的新单件**（不回头打老 pid）→ 退 **142**；非超时**逐字透传**（7→7 / 127→127 / 143→143），
  INT/TERM/HUP/QUIT **代收转发**（子件在别的组里，终端的 Ctrl-C 打不到它）。16 格矩阵：新实现 **8/8 树归零 · `rc` 全 142 ·
  3.12~3.22s（超时开销 0.12~0.22s）**；旧实现 8 格里 **5 格留孤儿（1~3 个 `ppid=1`）+ 2 格完全空转**；见证件 16 格全活（**无误伤**）。
  自检 ⑲ 扩两格（⑲′-a 真 Go 目标 + 同形自证 · ⑲′-b 多段命令 + 树归零 + 真失败透传）＝ **+12 条**，原 9 条断言**零改动**；
  两个变异体分别打红 4 条 / 2 条。
  ★ **外部使用者怎么办**：① 门脚本这层现在对 Go 目标也有硬上界（`--timeout 2` 打 `sleep 999` 的墙钟实测 **2.21s**）；
  ② 但 **`--timeout` 默认仍是关的**（`HAVE_TO=1` 才装配看门狗）⇒ **「默认有超时」仍不成立**，本次没有改这个口径；
  ③ **真 `setsid` + 双 fork 的 daemon 仍可逃逸**（同时离开组与父子链，要 cgroup / 容器），pid 复用窗口压到最小但**非零**；
  ④ `to_wrap` 到点日志行变了（新增 `to_wrap: 收树 …` / `超时（限时 Ns）· 已收树 · 退码 142`），按 stderr 逐字匹配超时原因的脚本要改；
  ⑤ **`03-timeout-kill-pgroup` 不落**（与 04 改同一段、实测撞 `:509`；且只 `kill(-pgid)` 收不到「子件自己换组」的形状 —— 本仓 `zerg` 每层子件都 `Setpgid`）。
  出处：`/tmp/tofix/patches/04-towrap-a2.patch` · `~/.zerg/state/towrap-a2-patch-20261027.md` · 设计稿 §74。**落件状态：仍是补丁 · 未 apply。**
### Security

- **公开面替换 vs 脱敏必要条件门**：取数面增认 `~/` 写法 + 夹具隔离落到 `replace-rules.tsv`
  ⇒ 公开树 redact 由 rc=1 转 **0**、公开树台账由 rc=12 破转 **0**。出处：主仓提交 `ad711669` · `6088b332`。
- **信任根审计副本落地**：`operator.pub` 只读拷贝 + 件旁标记 + 三处同批排除（门⑱ 对拍运行真源 ↔ 审计副本逐字一致）。
  出处：主仓提交 `d4382349`。
- **发布闸把「发布前必须做的事」变成机检**（本版随动）：公开面全历史敏感审计 · 占位符截断残留 · 产物树私有面 ·
  私有源树写死路径 · 逐件 sha256 · 逐件验签。为什么单列一节：这些项**后果不可逆**（发出去的件收不回来）。
  出处：`Zerg-docs/调研/调研-发布前检查-20260921.md` §13c · `publish/ci/release-agent.yml` 的 `release` job。

## [2.5.10] — 2026-09-21

> 已发布版本 **v2.5.10**（公开面 tag `v2.5.10` = `0bed0233` · annotated · 远端现读；发布件构建见本仓
> `dist/2.5.10/build-info.json`）。本节标题此前写作 `[Unreleased]`，2.5.11 收版时改为**日期版本头** ——
> **本节条目一个字未动** ✓。
> 完整账见 `Zerg-docs/项目文档/v2.5.10/变更-v2.5.10.md`（人写面）。本节只列**已记账**的条目，逐条带出处。

### Added

- **内建调试版 41/41 全量施工**：脱敏叶包（分级门控 + 值长上限守扠）· compaction 三态事件 ·
  工具执行录播层 · 约束保留率与分段落账。出处：`变更-v2.5.10.md` §「2026-09-17（深夜）内建调试版 —— 41/41 全量施工完成」。
- **门禁挂出口 ② + must-fail 补齐**：新增 `.githooks/pre-commit`（挂法 `git config core.hooksPath .githooks`）
  与**快速档** `bash scripts/gates/precommit-gates.sh --fast`（便宜且与「刚改的东西」直接相关的 29 步；
  贵步留在全量档）。为什么升：门禁挂在**你绕不过去的那一步**才有力量，写在文档里的建议等于没有。
  出处：`变更-v2.5.10.md` §「门禁挂出口 + must-fail 补齐（2026-09-20 Mr2109 拍板「好」）」。
- **脚本公开面：标记表 + 机械门禁**：`scripts/公开标记.tsv`（逐件 `文件 → public: yes|no → 理由`）+
  `scripts/gates/check-public-marks.py` + 提交闸新 scope `public`。出处：同上一节。
- **开发文档纳入机器管辖**：`devdocs` scope 四步（name / meta / glossary / freshness D1）——
  `Zerg-docs/` 虽不开源，同样受命名/文件头/术语/引用存在性约束。出处：`Zerg-docs/项目文档/v2.5.10/设计-开发文档门禁-v1.0.md`。
- **发布闸（本次）**：`--scope release` 档 + 子端/UI 两份换件闸工装（只报告）+ 仓根 `CHANGELOG.md` 与
  `publish/SECURITY.md` 的支持矩阵。出处：`Zerg-docs/调研/调研-发布前检查-20260921.md` §13b/§13c 与
  `Zerg-docs/项目文档/v2.5.10/设计-发布闸-v1.0.md`。

### Changed

- **术语表只有一份**：全局术语只留主表 `docs/术语表.tsv`（导出物 `docs/术语表-说明.md`），正文**只引用不复制**；
  机械检查 = `check-glossary.py` 的 T3 W5 档。出处：`变更-v2.5.10.md` §「术语表只有一份（2026-09-20 Mr2109 拍板「好」）」。
- **命令面整条 Go**：`zerg` 成为虫族地基形态（契约 + 唯一入口），100+ 脚本 / HTTP 面一律**收编为命令的内部实现**，
  不新增对外面。出处：`变更-v2.5.10.md` §「子代理：云端 / X3 DS4 分时间段切换」同批的命令面决议与 `设计-命令面与契约`。

### Deprecated

- （本版档案里**无已记账的弃用条目**。）★ 口径不是「这一节可以省」—— 一旦本轮动了契约主号，
  **必须**在本节点名并写明**四步**（标 `deprecated` 进 `warnings[]` → 文档删示例 → 导出处删字段 → 下个大版本删字段），
  见 `core/internal/contract/registry.json` 的 `change_flow.breaking_change_deprecation`，以及 §6-8 的「弃用公告进发布说明」纪律。

### Removed

- （本版档案里**无已记账的删除条目**。）★ 口径同 `Deprecated`：删任何对外面都**必须**在此点名，
  且受「先建后删」（新系统就位 + 有落点 + 逐项清单交拍）这条铁律约束。

### Fixed

- **缺陷 A：思考通道与正文通道混流**（对话层把 `reasoning` 并进了 `content`）——
  定性 → 根因确证 → 分离修复 → 三轮终验全干净。出处：`变更-v2.5.10.md` §「2026-09-17 凌晨 · 缺陷 A 收官（三轮终验全干净）」。
- **网关线两个真缺陷定位与修复**（第三次换件 + D1 真机验收）。出处：`变更-v2.5.10.md` §「2026-09-18（凌晨）网关线」。
- **硬编码路径治理（一批五件）** + 一条既有 flake 修复。出处：`变更-v2.5.10.md` §「2026-09-18 · 硬编码路径治理（一批五件）」。

### Security

- **供应链：`publish/ci/*.yml` 全 20 条 `uses:` 钉全长 commit SHA**（禁浮动 tag —— `@v4`/`@stable` 级可被上游改写；
  公开树一被人动过就**不可逆**）· `release-agent.yml` 权限按 job 收敛（顶层 `contents: write` → `read`，
  只有建 Release 的 `release` job 保留 `write`）。出处：`调研-发布前检查-20260921.md` §13c（P15）·
  `设计-发布闸-v1.0.md` §四。
- **发布闸把「发布前必须做的事」变成机检**：公开面全历史敏感审计 · 占位符截断残留 · 产物树私有面 ·
  私有源树写死路径 · 逐件 sha256 · 逐件验签。为什么单列一节：这些项**后果不可逆**（发出去的件收不回来），
  按 OpenSSF 通过级「任何重大生产发布前必须至少跑一种静态分析」〔S37〕与 secret scanning〔S38〕同族。

## [2.5.9] — 2026-09-11

> 最近一版**已发布**的版本（公开面 tag `v2.5.9` = `fb3bea7`，见 `变更-v2.5.10.md` §三 起点状态）。
> 条目照 `Zerg-docs/项目文档/v2.5.9/变更-v2.5.9.md` 的**真实章节**收录，未在该档案里的不写。

### Added

- **D 批：发布流水线落地**（`publish/ci/*.yml` 双工作流 + 快照发布链，Mr2109「按你建议执行」）。
  出处：同档案 §「D 批：发布流水线落地（2026-09-11）」。
- **C 批：公开文档**：`publish/docs/` 双语文档（由 `publish-public.sh` 映射进快照）。
  出处：同档案 §「C 批：公开文档（2026-09-11）」。

### Changed

- **module 改名**：`github.com/Mr2109/zerg-swarm`（92 个 Go 文件 + 2 个 `go.mod`）。
  出处：同档案 §「② module 改名」。
- **环境无关化（B1）**：新增统一解析层，硬编码变为「合理默认 + 环境变量覆盖」。
  出处：同档案 §「B1 环境无关化」。

### Deprecated

- （v2.5.9 档案里无已记账的弃用条目。）

### Removed

- **仓库登记层清理**（Mr2109「都摘」）。出处：同档案 §「进展：仓库登记层清理（2026-09-11）」。

### Fixed

- **UI 代码审计与修复**（遗留清理主项，2026-09-10）。出处：同档案 §「UI 代码审计与修复」。
- **`agent/app` 去私人化**（10 处 → 0）。出处：同档案 §「② agent/app 去私人化」。

### Security

- **A 批：凭据处理 —— 库内零明文**（三源解析 + 启动期强制校验，全端一致）。
  出处：同档案 §「A 批：凭据处理——库内零明文（2026-09-11）」。
- **A2：共享令牌真实轮换**。出处：同档案 §「A2：共享令牌真实轮换（2026-09-11）」。

<!--
  往下的版本（[2.5.8] 及更早）**本轮不补**：那要先逐版读它的档案（`Zerg-docs/项目文档/v2.5.8/变更-v2.5.8.md` …）
  才能保证「不编历史」。补法 = 一版一条，照上面 [2.5.9] 那种「条目 + 出处」的形状，逐版单独提交。
-->
