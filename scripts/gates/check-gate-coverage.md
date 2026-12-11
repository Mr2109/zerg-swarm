# check-gate-coverage — 门覆盖自检（《债务台账-20260918》§7 建议门①）

> **脚本本体（2026-10-09 现读更正 · 只加注不改写）**：`core/cmd/zerg/check_gate_coverage.go` —— **Go 真搬 · 唯一真源**（inproc 键 `check-gate-coverage`@`core/cmd/zerg/gate_inproc_table.go:68`；原 py 件 `scripts/gates/check-gate-coverage.py` 已登记退场 · 2026-10-08 退场批3 · 真源 `core/internal/contract/adopt-retire.json` 的 `retire_ledger`）。本文件 §用法/§7 命令现值一律以 `zerg gate check check-gate-coverage …` 为准；§6 首跑真数字 / §8 交叉影响 / §9 声明 / §7 各条 ★ 更新日志 段是**当时现跑日志摘录（史书）**，其中 `python3 scripts/gates/check-gate-coverage.py …` 与其数字**原文一字未动**。

> **规格（真源，只读）**
> `Zerg-docs/项目文档/v2.5.10/债务台账-20260918.md` **§0**（「哪些域在所有门之外」11 行）与 **§7** 建议门①；
> 机读件 `Zerg-docs/项目文档/v2.5.10/债务台账-20260918.tsv`。
> ★ 2026-09-19 「项目文档」二次分家批5：台账两件（`.md` / `.tsv`）随该目录整目录移出工作树
> ⇒ 上面的出处路径已改指仓外取源根；本门**判据值一个字没动**（这里只改措辞，脚本不读该件内容）。
> 被扫的「门」本身：`scripts/gates/precommit-gates.sh`（步骤表的**唯一来源**，本门不复制第二份步骤表）。
> 入参清单：`scripts/gates/gate-coverage.config.json`（扫描面 / 硬排除 / 白名单 / 基线棘轮）。
> 本门**只读**（除 `/tmp` 自检夹具外不写盘），**从不改任何已有文件**。

## 0. 一句话

**断言「该被门收进来的东西，真的被某一步收进来了」。**
其余所有门守的是仓里的代码；本门守的是**门自己**（有没有漏掉一整个目录 / 一整个 module / 一整类脚本）。

**为什么必须有这一层**（台账 §0 的共性根因，逐字）：

> 所有域的判定都靠「脚本里手写的 add_step 步骤表」；**没有一处能发现「一个新目录/新 module 没被任何 add_step 收进来」**。

⇒ 这就是「假绿」的形态本体：`ui/` 可以**编译失败**而闸全绿（`precheck` 只验 `ui/Cargo.toml` **在不在**、不验它**过不过**）。

## 1. 两条断言

### A 构建清单目录必须被某步收进 —— `[FAIL · 阻断]`

**候选集** = 全仓含 `go.mod` / `Cargo.toml` 的目录（`config.scan.build_manifests`），剪掉第一档硬排除。

**命中口径（三条，任一条成立即算「被收进」，报告逐条给「是哪一步」作证）**

| 口径 | 判据 | 例 |
|---|---|---|
| **A-a 工作目录命中** | 某步 `add_step` 的**工作目录** == 该构建目录 | `add_step go … rc "${REPO_ROOT}/core" "go build ./..."` |
| **A-b 命令串路径参数命中** | 命令串里**点名**该目录（按路径边界） | `shared` · `./shared` · `cd shared` · `shared/...` 都算；`ui` **不许**被 `build` 之类的子串蹭到 |
| **A-c 通配命中** | 命令串里的 shell 通配 token 经 `fnmatch` 后覆盖该目录 | `for d in core agent shared; do …` 里的 `shared` |

**★ 口径写死一条（被咬过的地方）：上级目录的 `./...` 不收下级嵌套 module。**
这是 Go 的多 module 语义（`./...` **不跨 `go.mod` 边界**）⇒「core 被收进」**不能**证明「shared 被收进」。
若哪天把这条放宽成「上级覆盖下级」，本门立刻失去意义（`core/…` 一挂就能把整个仓洗绿）。

### B scripts 脚本必须要么在步骤表、要么在白名单 —— `[FAIL · 阻断 · 基线棘轮]`

**候选集** = `scripts/*.sh` + `scripts/*.py`（`config.scan.script_globs`）+
`scripts/` 下**无后缀可执行件**（有执行位**或**首行 shebang 才算脚本）。

**四档（★ 计数自证：① + ② + ③ ≡ 候选总数，其中 ② = ②a + ②b；报告里直接打印恒等式）**

| 档 | 判据 | 意义 |
|---|---|---|
| **①** | 脚本名出现在某个 `add_step` 的**命令串**里 | **真被某步跑** —— 最强 |
| **②a** | 出现在 `precommit-gates.sh` 里、**不在任何 add_step 命令串**里，且名字落在闸文件的**命令位**上（启动器 `python3`/`bash`/`${PY}`/`./` + 路径 + 名，逐条与门③ `core/cmd/zerg/check_wired_scripts.go:857-871`（断言 A 命令位调用形态）同口径） | **真接线（弱挂载）**：它**真被闸体调用**，只是不走 add_step 命令串 |
| **②b** | 出现在 `precommit-gates.sh` 里、**不在任何 add_step 命令串**里，且名字只在**注释 / 文案 / 清单项**里出现（非命令位的任意出现） | **只被提一下**：**不算接线**（「写在注释里的门」）★ ②b 里**新件**（不在 git 索引）也落 ④「新件未挂门」⇒ rc=1（治「名字被提一下即永久静默」） |
| **③** | 闸文件里**查无此名** | **棘轮命中数**的来源（扣掉②档白名单后与 `baseline` 比）。★ **逐件点名**（名单 + 每件一行 reason），不再只给一个数 |
| **④** | **新件未挂门**（③ 档里**不在 git 索引**的那些 ＋ **②b 只被提一下**里**不在 git 索引**的新件） | **与存量债分开判**（见下）：新件落 ③/②b ⇒ **rc=1 且逐字点名该件**；存量债走基线棘轮 |

**★ ② 拆两档（2026-10-03 · 缺口 `GAP-20260927-123` 落地 · 仓外候件 `check-gate-coverage.py` 已改、本 .md 同批随动）**
旧口径「名字在闸文件**全文出现**即算 ②」= **静默洞**：分不清「真接线」与「只被提一下」。现将 ② 拆为
**②a 真接线**（名字落在闸文件**命令位**上 = 启动器 `python3`/`bash`/`${PY}`/`./` + 路径 + 名，
逐条与门③ `core/cmd/zerg/check_wired_scripts.go:857-871`（断言 A 命令位调用形态）同口径 —— 它**真被闸体调用**，只是不走 add_step 命令串）与
**②b 只被提一下**（名字只在**注释 / 文案 / 清单项**里出现 —— **不算接线**）。`script_tier` 由 3 值改
**4 值**（`in_steps` / `wired`(②a) / `mention`(②b) / `unmentioned`(③)）；**计数自证不变**
（① + ② + ③ ≡ 候选总数，其中 **② = ②a + ②b**）。★ **②b 里「新件」（不在 git 索引）也落 ④「新件未挂门」⇒ rc=1**
—— 治「名字被提一下即永久静默」（旧口径里它落 ② ⇒ 既不进棘轮也不进 ④）。

**★ 「新件 ⟷ 存量债」分开（2026-09-26 · 缺口账 `Q-175` 落地）**
③ 档今天只给总数 ⇒ **存量债（56 条，只许还）与新件（同一批交付里刚写的门脚本）在面上同形**，
「新件必须同批挂门」这条纪律**只能靠人口头记**。现在判据面写死：

- **新件** = **③ 档**（闸文件查无此名）或 **②b 只被提一下** 命中里 **`git ls-files` 查无此件**的
  （= 本门开张后新建、且未与代码同批挂门）。★ `GAP-20260927-123`：②b 里的**新件**也属此列
  （旧口径里它落 ② ⇒ 既不进棘轮也不进 ④ ⇒ **永久静默**）。
- **存量债** = ③ 档命中里 **已在 git 索引**的（走 `baseline` 棘轮，只许下调）。
- **退码**：`新件未挂门 > 0` ⇒ **rc=1**（**不许蹭棘轮** —— 棘轮只装存量债）；
  **负控**：把该新件写进 `add_step` ⇒ 该件由 ③/②b 落 ① ⇒ **回绿**。
- **判不了就当判不了**：仓根不是 git 仓 / `git` 不可用 ⇒ **不按新件论处**，报告里照实记一句
  （自检夹具即此形态 ⇒ 成对负控仍用真 `git init` 的夹具跑 ⑯/⑰ 两条）。


**★ 第四档：通用语法步的 glob 兜底 `不计入` ①②③。**
`scripts/*.sh 语法（bash -n）` 与 `scripts/*.py 语法（ast.parse）` 两条步骤用**通配**覆盖了全部 `scripts/*.sh|*.py` ——
但**语法过 ≠ 接了门**：一只门脚本只要没人 `add_step` 它就永远不会有人跑它。
把 glob 当「在表里」正是本门要治的那个假绿，所以 glob 命中**单独打印**（「注：另 N 条被通用语法步的 glob 兜住」）。

**★ 2026-10-21 现读（gap6face ＋ mkcp 合笔 · 本批 +2 glob）**：`scan.script_globs` **22 → 24** 条 —— 新增
`scripts/chat-eval/*.py`（对话评测两件）与 `scripts/ops/*.sh`（主控看门狗）；空指 glob **仍 11 条**
（两条新 glob 各实测 ≥1 件；「每域一对」口径的另一半 `scripts/chat-eval/*.sh` / `scripts/ops/*.py`
**尚未落件** ⇒ 按 `_scan_note` 的「预留位」原则**不加空 glob**，免得空指数往上抬）。
B 候选 **42 → 45**：① 13 → **14**（`run_p0.py` 落 ① —— 门132 的命令串点名它）· ② 3 不变 ·
③ 26 → **28**（新入 ③ 的两件 `run_smoke.py` / `core-watchdog.sh` 按第二档白名单登记 ⇒
**棘轮命中 22 不变** ≤ baseline 55）。A 候选 7 · ④ 新件未挂门 0 条，均不变。
★ 三态（同批实测）：改前 判据⑥ rc=1（5 件）· 判据57 rc=1（R1-b 2 ＋ R2-a 5）⇒ 改后两门都 rc=0；
负控 ＝ 只改 globs 不改现值句 ⇒ 本门 `_scan_note` 分家 rc=1（「glob 总条数：note 说 22 · 机侧实测 24」）。

## 2. 例外表（四档 · `--list-rules` 全列 · 逐档计数可见）

| 档 | 名 | 进不进候选 / 退码 | 口径 |
|---|---|---|---|
| 一 | **硬排除**（`config.exclude`） | **不进候选集** | 结构级：`.git` `vendor` `node_modules` `target` `__pycache__` `.history` `.obsidian` `dist` `bin` `data` `zerg-wt` `.zerg` `venv` `.cargo` `.venv` `htmlcov` + 前缀 `tools/ocr/venv`。★ 它们不是「放过」，是**压根不在候选里**（口径逐字对齐 check-doc-name/meta/freshness 的 EXCL/PRE 名单与台账 §0 第 9 行的 13 个硬排除名） |
| 二 | **白名单**（`config.whitelist`） | 不进退码，**计数可见** | 每条必须 `reason` + `date`；**缺 reason 或缺 date ⇒ rc=2**（不是红 —— 写不清理由的豁免就是洗白） |
| 三 | **基线棘轮**（`config.baseline`） | 不超基线不进退码 | 存量债的**已登记额度**；超一条即红；**只许下调、永不上调** |
| 四 | **通用语法 glob 兜底** | 不进 ①②③ | 只证明「语法过了」（见 §1 的 ★）；单列一条计数 |

**★ 悬空白名单**（写了 reason/date 但盘上已无此件）⇒ **照报，不改退码**。豁免面漂移必须看得见。

**★ 一条硬规矩（写进脚本的输出里）**：
**不许为了让本门变绿而给真漏项填白名单**。处置只有两条路 —— **真修**（补一步 `add_step`）或**白名单写清理由 + 日期**；
白名单条目在报告里进「② 白名单豁免（第二档）」**逐条可见**，不是隐藏。

**★ 白名单各栏（`build_dirs` / `scripts` …）都可携带条目 ——「某栏为空」不是常设口径。**
只有具备「永远不该进步骤表」理由的件才配进来（**本机可用 ≠ 普遍可用**：会写盘的工具、判据绑仓外个人语料的只读检查），
每条必须带 `reason` + `date`。栏内现有哪些件、盘上是否还有该件（**悬空白名单**），一律以本门现跑报告为准 ——
本节与 `scripts/gates/gate-coverage.config.json` 的 `_whitelist_note` 都只写口径与去向，不写时点读数。

## 3. 基线棘轮 · 怎么下调

**为什么有它**：B 档今天命中 **74** 条（见 §5 首跑）。**一次红 74 条 = 把提交闸锁死**，谁都会绕过它 ——
同 `docs: freshness D2` 的「只报告」先例（改**档位**，不动**判据**）：先落地、逐批接线、每批把基线往下拧一格。

**号令字句**（每批下调基线时，父代理/主代理**照抄**）：

> 「批 〈批次名〉：本批把下列 〈N〉 条从「闸文件查无此名」改成「步骤表里点名」：〈逐条脚本名〉。
> 　依据 = `zerg gate check check-gate-coverage --baseline` 的 **③ 实测命中数**（改前/改后各跑一次）；
> 　动作 = 把 `scripts/gates/gate-coverage.config.json` 的 `baseline` 由 〈旧〉 改成 〈新〉（**只改这一个数字**）；
> 　规矩 = **一次只许下调、永不上调**；若实测值比基线**高**（= 又冒出新脚本）⇒ 先接线或补白名单理由，
> 　**不许**把基线抬上去。」

`zerg gate check check-gate-coverage --baseline` 会把这段 + 「③ 实测命中数 / 当前 baseline / 剩余 / 建议值」一起打印，
**照抄即可**，不需要人去数脚本。

## 4. 用法 · 退码

```bash
cd "/Volumes/AHZ/00 项目/模型类/Zerg"

zerg gate check check-gate-coverage               # 自检 + 两条断言扫真目标
zerg gate check check-gate-coverage --json        # 机读（A/B 分桶 + 四档清单（①/②a/②b/③）+ 悬空白名单）
zerg gate check check-gate-coverage --baseline    # 基线视图 + 下调号令字句（只读）
zerg gate check check-gate-coverage --list-rules  # 两条断言 + 例外表四档 + 退码口径
zerg gate check check-gate-coverage --self-test   # 只跑自检（合成夹具，不碰真目标）
zerg gate check check-gate-coverage --no-self-test   # 内部子进程 / 迭代调试用（门禁别用）
zerg gate check check-gate-coverage --max-examples 80  # 每桶最多列几条（默认 40）
```

**`--json` 约定**：**stdout 只有一份纯 JSON**（结论也机读得到：`verdict.code` ∈ `OK` / `RED` /
`EMPTY_SCAN` / `CERTIFY_FAILED`，另有 `rc` 字段）；人读的那一行结论走 **stderr**。
rc=2 且 **stdout 为空** = 缺件/不可判（理由在 stderr），此时**没有** JSON 可解 —— 这是有意的：
「判不了」不该伪装成一份完整报告。

**退码三档**（**优先级 2 > 1 > 0**，与 check-doc-meta / check-doc-name / check-doc-freshness 同口径）：

| rc | 含义 | 触发 |
|---|---|---|
| **0** | 全绿 | A 无未收进目录；B 命中数 ≤ 基线（**仍打印剩余数**，不许悄悄绿） |
| **1** | **有红** | A 有目录没被任何步收进、且不在白名单；**或** B 命中数 > 基线 |
| **2** | **不给结论** | 用法错 / 缺件（config 或闸文件不在）/ config 有本脚本未实现的键 / 白名单条目缺 `reason` 或 `date` / **空转**（候选集为 0 = 假覆盖）/ 计数自证不过 / 自检未过 |

★ **有「判不了」的项时不给结论，即便同时有红** —— 判不了的时候报绿报红都是猜（同 check-doc-meta 的「优先级 2 > 1 > 0」）。
★ **空转 = 假覆盖 = rc=2**：A 扫到 0 个构建清单目录、或 B 扫到 0 个脚本 ⇒ **绝不报绿**
（同 check-doc-name/meta 的「扫描域为空 ⇒ rc=2」口径；`precommit-gates.sh` 的无后缀语法步用的是 rc=1，
本门按仓里三档门的通行口径归 **2**，并在自检第 ⑧/⑨ 条钉死「空转绝不报绿」）。

## 5. 自检（成对负控 · `--self-test` · 条数以该件自检自报为准 · 不在此写死）

沿用仓内三只文档门「**先自证会红，再扫真目标**」的规矩；自检用**合成夹具 + 真命令行 + 真退出码**跑 15 组用例：

| # | 用例 | 断言 |
|---|---|---|
| ① | 好件（目录被收进 + 脚本在表里） | rc=0 |
| ② | **抽掉「收进 core」那一步** | rc=1 **且点名 `core`** 且打印「不许填白名单洗干净」 |
| ③ | **把这一步补回来** | rc=0 —— **与②成对**（漏掉必红 ↔ 补齐必绿） |
| ④ | B 命中 1 ≤ 基线 1 | rc=0 **且打印「剩余 1 条」**（悄悄绿 = 不许） |
| ⑤ | B 命中 1 > 基线 0（**同一夹具**） | rc=1 且点名「超过基线 1 条」—— **与④成对** |
| ⑥ | 白名单条目**缺 reason** | rc=**2**（不是 1） |
| ⑦ | 白名单条目**缺 date** | rc=2 |
| ⑧ | **A 空转**（0 个构建清单目录） | rc=2，**绝不报绿** |
| ⑨ | **B 空转**（0 个脚本） | rc=2，**绝不报绿** |
| ⑩ | config 缺件 | rc=2 且点名「config 不在」 |
| ⑪ | 闸文件缺件 | rc=2 且点名「闸文件不在」 |
| ⑫ | config 有**未实现的键** | rc=2 且点名那个键（schema 加了规则、门照绿 = 假覆盖） |
| ⑬ | **悬空白名单** | rc **不变**（0）但照报 |
| ⑭ | 只在闸文件注释里被「提到」的脚本 | 落 **②b 档**（只被提一下 · **不算接线**）、不并进 ① 档；②a 真接线另判（`GAP-20260927-123`） |
| ⑮ | 报告含计数自证两条恒等式 | ①+②+③ ≡ 候选总数 |

### 5.1 真步骤表上的成对负控（建门当天实测 · 只读、只在 /tmp）

自检用的是合成夹具；为了证明**对着真 `precommit-gates.sh` 也有区分度**，另做了一次**只读**负控
（把仓的 `scripts/` + 六个构建清单目录拷进 `/tmp`，**一个字节都不动真仓**）：

| 步骤 | A 红数 | 结论 |
|---|---|---|
| ① 真步骤表（未改） | **3** | `ui` · `shared` · `scripts/exportnames` —— rc=1 |
| ② 抽掉 6 行 `add_step go … "${REPO_ROOT}/core" …` | **4**，且**点名 `core`** | rc=1 —— **漏掉必红**（真表上也红，不是夹具特有） |
| ③ 把那 6 行放回（= ①） | **3** | 回到起点 —— **补齐必绿**（与②成对） |

## 6. 首跑真数字（2026-09-18 · 建门当天）

```
python3 scripts/gates/check-gate-coverage.py     # 自检 28 条全过 · 真目标 rc=1
```

**A（构建清单目录）** —— 候选 **8** = 收进 **3** + 白名单 **2** + **红 3**（`8 = 3+2+3` ✓）
（★ **2026-09-19 现跑：候选 7 = 收进 6 + 白名单 1 + 红 0** —— 镜像退役使候选少一条、白名单第二条已删，原红 3 条已接线。见本节末 ★）

| 分桶 | 条目 |
|---|---|
| ① 收进 3 | `agent`（工作目录命中）· `core`（工作目录命中）· `wall`（工作目录命中） |
| ② 白名单 2（**首跑时点**） | `docs/调研/子报告-内建调试版-20260917/redaction-probe`（调研复现夹具，非构建面）· ~~`docs/虫族文档/调研/…/redaction-probe`（主树镜像副本）~~—— 两条带 reason + date，逐条可见。★ **2026-09-19：镜像退役 ⇒ 第二条已从 `gate-coverage.config.json` 删除**（死条目 = 悬空白名单漂移），今天 **② 白名单恰剩 1 条** |
| **③ 红 3** | **`ui`** · **`shared`** · **`scripts/exportnames`** —— 与台账 §0 第 1/2 行点名的**完全同三条** |

**B（scripts 脚本）** —— 候选 **87**（sh 32 · py 53 · 无后缀 2）= ① **5** + ② **8** + ③ **74**（`87 = 5+8+74` ✓）

| 分桶 | 数 | 说明 |
|---|---|---|
| ① 命令串里点名 | 5 | `check-build-tags.py` · `check-doc-freshness.py` · `check-doc-meta.py` · `check-doc-name.py` · `check-shell-unicode-vars.py` |
| ② 弱挂载（只被「提到」） | 8 | `precommit-gates.sh`（总控自身）· `publish-preflight.sh` · `check-hardcoded-private-paths.py` · `check-public-tree-hazards.py` · `check-publish-face-sync.py` · `check-zh-en.py`（尾部软门禁调用位）· `edit-assert` · `mutate-scan` |
| ③ 查无此名 | 74 | 其中白名单豁免 **0** ⇒ **棘轮命中数 = 74** |
| 基线 | **74** | ⇒ **B 档自己不超额**（B 档判 rc=0）；整脚本仍是 **rc=1** —— 被 A 档那 3 条红拉着。报告仍打印「剩余 74 条」 |
| 第四档 glob 兜底 | 32 | `scripts/*.sh` 语法步——**语法过 ≠ 接了门** |

**★ 与台账口径的差：**台账 §0/§6 记的是 **71 / 82**（只数 `scripts/*.sh|*.py`）。
本门首跑是 **74 / 85**（`.sh/.py`）+ 2 条无后缀 = **87**。差的 **+3** 是**并发会话在同一个 22:4x 时点新建的脚本**：
`scripts/gates/check-gate-coverage.py`（**本门自身**）、`scripts/gates/check-version-sources.py`（门②）、`scripts/gates/check-wired-scripts.py`（门③ · ★ 现已退役 ⇒ Go 半 `core/cmd/zerg/check_wired_scripts.go`）。
⇒ 三个数字都是真的，只是**时点不同**（台账现跑时点 22:2x–22:4x vs 本门首跑 22:4x）。
★ **本处「台账」数字出自【债务台账】=《债务台账-20260918》（叙事面 · 只作旁证）** —— 与 `scripts/gates/baseline-audit.jsonl` 的【权威台账】**同名不同面 ⇒ 勿互证**（口径已拍 · GAP-20260927-156）。
**第二波**把三只新门挂进步骤表后，这 3 条从 ③ 落到 ①/②，命中数回落 **74 → 69**
（= 74 − 3 只新门 − 2 条只因新增的「外围脚本语法」步**点到了同名兄弟**而进 ② 档的件；
2026-09-18 收尾复测：**③ = 69 = baseline**，`baseline` 已按 §3 号令由 74 下调为 **69**，见 `scripts/gates/gate-coverage.config.json` 的 `_baseline_note`）。

## 7. 与既有门的接口（**已挂 · 2026-09-18 收尾更新**）

> ★ 本节原文写于「本波不挂」时点，**已被事实取代**：本门**已挂进** `scripts/gates/precommit-gates.sh`——
> **`gates` scope · 模式 `tri`（阻断）· 在默认集内**（`DEFAULT_SCOPES` 含 `gates`）。
> 步骤名：`门① 覆盖：构建清单目录 + 脚本接线（阻断）`。自检数字：**`--self-test` rc=0 · 28/28 断言全过**。
> 复测真目标（2026-09-18 收尾时点）：**rc=0** · A 收进 6 + 白名单 2 + 红 0 = 8 ✓ · B ① 8 + ② 10 + ③ 69 = 87 ✓
> · 棘轮命中 **69 = baseline 69**（baseline 已按 §3 号令由 74 下调为 **69**，理由见 `scripts/gates/gate-coverage.config.json` 的 `_baseline_note`）。
> · **2026-09-19 复测（镜像退役后 · 现跑）**：**rc=0** · A 收进 **6** + 白名单 **1** + 红 **0** = **7**（候选 7 ✓；退役删掉的白名单条目是**盘上查无此件**的悬空条目，本就不进 ② 计数）·
> B ① 14 + ② 8 + ③ 65 = 87 ✓ · 棘轮 **65 ≤ 基线 69（剩余 65）** · **悬空白名单 = 0 条**（退役前是 1 条 = 镜像那条 ⇒ 删后归零，豁免面不再虚胖）。
> · **2026-09-24 收数（v2.5.12 · 收口五事⑤）**：**rc=0** · 棘轮命中 **68**（= 今日实测同值）·
> **baseline 已按 §3 号令由 69 下调为 68** —— 走**唯一写入口** `python3 scripts/gates/baseline-ratchet.py --write --only gate-coverage.baseline`
> （台账 `scripts/gates/baseline-audit.jsonl` 第 **6** 条 · 理由逐字在台账里）；依据 = `--baseline` 的 ③ 实测命中数 = 68；规矩照旧：**只许下调、永不上调**。
> · **2026-10-01（M1 收口批接线）**：`gates` scope 步骤表新增 **门79/门80**（门79 判据注册表 = `precommit-gates.sh` 里按名命令位 `zerg gate check check-judge-registry --check` 双向差集 · 门80 判据转发壳体检 = `zerg gate check gate-check-health` · 均 `tri` 阻断档）⇒ 两件由 **② 白名单豁免档**落到 **① 命令串点名档**。
> **`baseline: 68` 不变**：棘轮数的是「闸文件里查无此名」的 **③ 档**，两件本就因白名单不进 ③ ⇒ ①↔② 的迁移不动命中数；
> 且棘轮**非对称**（`> baseline` 才 rc=1，只许下调）⇒ 本笔不动那一个数字。
> 同批把 `gate-coverage.config.json` 的**两条白名单理由**改为「留档」体例（参 `shard-go-test.sh` / `check-wallclock-ratchet.py` / `check-outrepo-dead-refs.py` 三条先例：接线落地后仍留档、不再主张旧自述），
> 并**纠正件2 那条的事实错误**：原理由「裸跑无默认可跑档」**不成立**（`gate-check-health.py` 的 `argparse` 无必填参数 ⇒ 裸跑即真目标读数 · 0/1/2 三档直出）；件1 那条理由**成立**（`check-judge-registry.py` 裸跑 rc=2）。
> 条目**条数**（`whitelist.scripts` 14 条 / `build_dirs` 1 条）· `baseline` · `scan` · `exclude` 一字未动 —— 本笔只改两条 `reason` 文字。
> · **2026-10-01（M1 批1 新件登记面随动 · 门79/门80 治绿同笔）**：`whitelist.scripts` **＋2 条**（`scripts/gates/judge-lock.py` · `scripts/gates/check-judge-ledger.py` · 各带 `reason` + `date` = **16 条**；上一条读数「14 条」是 M1 收口批接线那一笔的时点值，本笔起为 16）—— 两件是 M1-08/M1-09 新落的**只读判据件**，按**第二档白名单**登记（理由逐字在条目里 = **裸跑无默认可跑档**：无参数 ⇒ rc=2；同 `shard-go-test.sh` / `check-wallclock-ratchet.py` 先例）；**未走 `add_step`**（真接线是后续批的事）。
> 现跑读数（同笔收口）：**rc=0** · A 收进 6 + 白名单 0 + 红 0 = 6 ✓ · B ① 114 + ② 12 + ③ 63 = 189（候选 189 ✓）· ③ 档内**白名单豁免 7** 条 ⇒ 棘轮命中 **56 ≤ baseline 68（剩余 56）** · **④ 新件未挂门 0 条** · 悬空白名单 1 条（`build_dirs` 的 redaction-probe · 不影响退码）。
> 机检口径：门① 的 ④ 格按「`unmentioned` **且不在白名单**」判红 ⇒ 两件进白名单后该格归零；`baseline` 不动（棘轮非对称 · 只许下调）。
> · **2026-10-03（GAP-20261003-10 收尾 · 新建签名公共库）**：`whitelist.scripts` **＋1 条**（`scripts/build/lib-sign.sh` · 带 `reason` + `date`）—— 它是 `source` 型**公共库**（只定义两个函数，无独立入口），被 `build-all.sh` 与 `pack-release.sh` 两个已接线的构建档 `source` ⇒ 挂成步 = 跑空壳（假绿）。口径依据 = §2「处置只有两条路：真修（补一步 `add_step`）或白名单写清理由 + 日期」的第二条；**④ 格不看它**（按「`unmentioned` 且不在白名单」判）⇒ ④ 仍 0 条。★ `baseline` 一字不动（棘轮非对称 · 只许下调）：本件进 ③ 档的同时进白名单 ⇒ **棘轮命中数不变**（③ 与豁免同增 1）。
> 下面保留原「挂法」正文（含真实落入步骤表的形态，供核对）：

```bash
add_step gates "门① 覆盖：构建清单目录 + 脚本接线（阻断）" tri "${REPO_ROOT}" \
         "zerg gate check check-gate-coverage"
```

- **不接管道**（不写 `| tee` / `| tail`），rc 由 `_judge` 按**真退出码**判；本门 rc=2 落 **BLOCKED**（不计失败项数、但也不许当绿）。
- **别传 `--no-self-test`**：本门自带成对负控，先自证「会红」再扫真目标（同 docs 面三只门的纪律）。
- **别改判定档位来让它变绿**：白名单/基线都在 `scripts/gates/gate-coverage.config.json` 里，改那里是**明账**；
  改 `_judge`/模式名是**暗账**。
- 与门③ `check-wired-scripts`（Go 半 `core/cmd/zerg/check_wired_scripts.go`）的分工：门③ 管「**门脚本**有没有被某个闸调用」（点），本门 B 管「**`scripts/` 下所有脚本**有没有在步骤表里」（面）；
  两者重叠的部分（`check-*.py|sh`）是有意的**双保险**。

## 8. 与 `check-doc-name.py` 的一条**交叉影响**（本波发现 · 留给父代理拍板）

本波按规格交了 **`scripts/check-gate-coverage.{py,md}` 一对**（脚本 + 说明书）—— 这会命中
`scripts/gates/check-doc-name.py` 的 **N6 [FAIL]「同目录同基名、扩展名不同」**（`scripts/check-gate-coverage →
同基名不同扩展 .md/.py`）。实测（建门当天 · 只读跑一次）：

```
python3 scripts/gates/check-doc-name.py --scope repo     # ⇒ rc=1 · FAIL：3 个不合规命中
  N6 [FAIL] … 命中 15（可改面 3 · 冻结区 0）
      · scripts/check-gate-coverage  → 同基名不同扩展 .md/.py   ← 本门
      · scripts/check-version-sources → 同基名不同扩展 .md/.py   ← 门②（并发会话）
      · scripts/check-wired-scripts   → 同基名不同扩展 .md/.py   ← 门③（并发会话）
```

**这 3 条正是本波三只新门**（`可改面 3 · 冻结区 0` ⇒ 之前可改面为 0）。处置**不在本波**：
`check-doc-name.py` 的例外表 **C 档**已有「脚本 + 说明书」四对先例（`C01–C03` = `check-doc-meta` /
`check-doc-name` / `check-doc-freshness`，`C04` = `precommit-gates`，均已拍），
把这三对登记成 **C05–C07** 即可（**同一先例、同一形态**，不是新豁免类别）。
★ 本波**不越界改** `check-doc-name.py`（父代理明令只新建三件）；此条**上报父代理**，
否则 docs 面的阻断步（默认集里的 `tri`）会因本波变成 rc=1。

## 9. 声明

- 本波**只新建三个文件**：`scripts/gates/check-gate-coverage.py` · `scripts/gates/check-gate-coverage.md` · `scripts/gates/gate-coverage.config.json`；
  **未改任何已有文件**（含 `scripts/gates/precommit-gates.sh`）；**未做任何 git 操作**；未安装任何全局包；只在 `/tmp` 试。
- 本门**只读**：除 `--self-test` 在 `$TMPDIR` 造的夹具（退出即清理）外，**不写盘**。
- 步骤表**只有一份真源**（`precommit-gates.sh` 自己）：本门用 `source + EXIT trap` 在闸脚本自己的 shell 里
  `main --list` 一遍把五个 indexed array 原样取出（命令串含 heredoc / 嵌套 `$()` / 中文，文本正则会漏会错）；
  闸脚本 `--list` 非零退出 ⇒ 本门 rc=2（**不给结论**），绝不猜。
- 本门**不能**证明「步骤表里的命令是对的」（那是各门自己的 `--self-test` 的活）；它只证明
  「**该被收进来的东西，确实有一步在管**」—— 上限写在这里，免得上限被当成全能。

## 10. `_scan_note` ↔ scan 实测 双向对拍（`GAP-20260927-05` · 2026-10-10 补）

**病（缺口逐字）**：`gate-coverage.config.json` 的笔注 `_scan_note` 自述「本笔只加这段字 · 未动 script_globs」，
同一笔的 `git diff` 却真给 `scan.script_globs` 加了条目 ⇒ **note 与 diff 自相矛盾**，而当时**无任何门**校验
「笔注说的」与「机侧实测」是否一致。

**治法（同族先例 = 本门 ㉓ `_baseline_note`↔`baseline`）**：新增自检 `cgcScanNoteDrift`，把 `_scan_note` 的
**现值句**与 `scan` 的**机侧实测读数**做**双向对拍**：

| 侧 | 读数 |
|---|---|
| note 侧 | 句「现读 N 条 glob」= 声明 glob 总条数；句「M 条实测 0 件」= 声明空 glob 条数 |
| 机侧 | `len(scan.script_globs)`；逐条实测「匹配 0 个盘上件」的条数 |

**退码**：一致 ⇒ 不进退码 · **分家**（任一方向）⇒ **rc=1 且逐字点名两侧读数**（「note 说 X · 机侧实测 Y」）·
**取不到任一侧**（note 无现值句 / `script_globs` 为空）⇒ **rc=2（不给结论）**，✗ 不静默取其一。
★ config **无** `_scan_note` ⇒ 无声明可比 ⇒ 本面不适用（rc 不受影响，同 ㉓ 的「无重述句 ⇒ 不判」）。

**成对自检（㉔a/㉔b/㉔c）**：㉔a 现值句与实测一致 ⇒ rc=0；㉔b 造一处分家（note 说 8 · 实测 1）⇒ rc=1 且点名两侧；
㉔c 取不到 note 侧 ⇒ rc=2。`--self-test` 全过（断言数随自检自报）。

**维护**：改动候选集（增删 glob 或增删某域内文件）⇒ **同批更新 `_scan_note` 的现值句**，否则门① 红。
