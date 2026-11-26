// check_flag_registry_parity.go —— 门禁件 `scripts/gates/check-flag-registry-parity.py` 的 **Go 真搬**（v2.5.14 · M2-0 · 路B第三批 · 候选区间首字母 f–p）。
//
// 为什么有这件（不是「顺手 Go 化」）：
//
//	v2.5.14 定案（`设计-判据 CLI 化-v1.0-20260930.md` 第四节）把判据实现面分两段走 ——
//	**M1 = 先把 `scripts/` 下的独立件都收成 CLI 打得着的统一面（转发壳）**；
//	**M2 = 按价值**真搬 Go**（逐批判据搬 Go · 落点 `core/cmd/zerg/`）**。
//	本件 = M2-0 批（无输入物料、纯静态检查的判据）的第 N 枚：
//	验收判据 = 对同一件跑两态（原件 ↔ 新入口），**stdout / stderr / 退码三面逐字相同**（4.2）。
//
// 选它 / 不选它的理由（4.1 M2-0 = 「无输入物料、纯静态检查的判据（读仓内件即可）」）：
//
//	✓ 选：只读仓内 `core/cmd/zerg/` 整包 `.go`（**无外部树依赖**：不碰文档仓 / 公开树 / 生成物 / 在线面）·
//	  输出**定序**（`pkg_sources` 走 `sorted(listdir)` / Go `os.ReadDir` 同为按名升序，其余面全走 `sorted(...)`）·
//	  退码 `0/1/2` 三档齐（0 对齐 / 1 新分家项 / 2 取数面拿不到）· **纯静态无写面**（不写仓、不起进程、不联网）·
//	  492 行（**行数适中**）· **无人正在改**（`git status` 现读不含它）· 不属已列重件（重件 = 801/690 行那两件）。
//	✗ 不选 `check-fields-face-parity.py`（213 行）：真身面要**现跑 `bin/zerg`**（外部制品 + 子进程）⇒ 非
//	  「纯静态」「无外部物料」。
//	✗ 不选 `check-help-snapshot.py`（281 行）：要 `bin/zerg` + **仓外文档仓**快照两样输入 ⇒ 外部树依赖。
//	✗ 不选 `check-lineref-limit.py`（337 行）/ `check-gap-ledger-face.py`（447 行）/ `check-idspace-map.py`
//	  （328 行）：都读**仓外 `Zerg-内部文档/`**（或全树 `os.walk` 裸名解算）⇒ 外部树依赖 / 遍历序非确定。
//	✗ 不选 `check-manifest-freshness*.py`：起 `git` 子进程（外部命令面）⇒ 非纯静态。
//	✗ 不选 `check-parser-discipline.py`（441 行）：扫描面走目录遍历（遍历序对拍会假差）。
//
// ⚠ 本单边界（照实）：本件**已接线（inproc 表分派）** ——
//
//	· **不**在 `core/cmd/zerg/main.go` 里注册任何命令（✗ 不进命令树 · `add_step` **已挂** `precommit-gates.sh:3598`（门73 · tri 档））；
//	· **不**删 `scripts/gates/check-flag-registry-parity.py` 原件（退场规则 4.3：**对拍通过后才**退场，且逐件显式点名）；
//	· **已接线**：入口 `flagRegistryParityGateMain` 由 `gateCheckGoEntry["check-flag-registry-parity"]` 分派（`zerg gate check check-flag-registry-parity`）· 原文此处断言与现读相反（只改文案 · 未改行为）。
//
// ★ v1.1.0 增补（**非** py 真搬面 · py 原件已退役 ⇒ 无从对拍 · 照实声明）：
//
//	**面⑦「声明面 ⇔ 用法串 双向零差集」**（按命令 · **进退码** · **零豁免**）—— 治
//	「`zerg build all --only cli` 必带 `--node` 而用法串未列」这一类：把命令树当**单一真源**，
//	取该命令**声明面**（`machine:` / `fields:` / `danger:`）里由实现**证明了的**消费旗标，
//	断言「声明面推得的必列旗标 ⇔ 该命令用法串的旗标」。三条取证在本件 `frpDeclFace` 件头逐条写。
//	★ 它是**零豁免**的（✗ 不借豁免表转绿）⇒ 真树上有漂就是 rc=1（照任务单「如实报 · 不放宽」）。
//	自检成对负控在 `frpSelfTest` 末尾六格（机器面 / 字段面 / 危险档面各一负控一正控）。
//
// ★ v1.3.0 增补（**非** py 真搬面 · 照实声明）：**面⑧ 裸形态登记面**（甲 的镜像）
//
//	盲区（本单实测）：甲 只判**取值形态**（`--k v` / `--k=v`）的旗标是否上户口 ⇒ 布尔旗标
//	（`--flag` 无值位、`main.go` 里 `inv.kvSet(a,"true")` 那一档）usage 里写着、解析面没登记，
//	门**看不见**（rc=0）。实测三态（v1.2.0）：
//	  布尔旗标漏登记 ⇒ rc=0（盲区）· 错登记成取值档 ⇒ rc=1「形态」· usage 取值形态无登记 ⇒ rc=1「缺一处」。
//	面⑧ 判据：usage 里**只以裸形态**出现的每一枚 `--flag`（frpValueForm 为假）必须在解析面
//	（名字表 valueFlagName ∪ parseInvocation 专用 case）里；否则真给就退 2「未知旗标」= usage 撒谎。
//	★ 与甲互补（不重叠、不改甲）：甲=取值形态、⑧=裸形态 ⇒ 两面合起来 = 「usage 里出现的
//	  **每一个** `--flag` 都必须在登记真源里」。✗ 不做前缀/正则宽松匹配 · ✗ 不设布尔白名单
//	  （宁可多报）· 透传型命令不计（与甲同口径：旗标逐字交被包脚本，本树本就不登记）。
//
// ★ v1.4.0 增补（**非** py 真搬面 · 照实声明）：**面⑨ 取值收值面**（甲/⑧ 之外的第三处盲区）
//
//	盲区（本单实测 · 已入缺口账）：甲 只判「旗标**是否登记**」（面③ D 集合 = 见没见这枚名字），
//	**不判那枚 `case` 收不收值** ⇒ `--direct` 在用法串里是取值形态（`<host:port>`），而 `main.go`
//	的 case 只 `kvSet("true")`、值落进位置槽 ⇒ 用户给的值被当成机器名、`--direct=X` 整枚被拒，
//	而门73 **rc=0 照绿**。取数面为什么读不到：面③ 的实现是
//
//	  · 解析面取数 = `frpParseFaces`（本件 `frpParseFaces` 的 D 集合那段）—— 正则只捞**旗标名**
//	    （`frpCaseRE` / `frpCaseLitRE` / `frpPrefixRE` / `frpEqLitRE`，本件 var 块），产出的是
//	    `map[string]bool`（名字 → 出现过没有）⇒ **分支体一个字都不进 D**；
//	  · case 面在 `main.go` 侧 = `parseInvocation` 的 `switch` 分支体（`main.go:1425` 起；
//	    取值型共用臂在 `main.go:1475`；`--direct` 的专用 case 在 `main.go:1521`）—— 「收不收值」
//	    只写在**分支体**里（`inv.setValueFlag(a, args[i])` / `inv.<field> = args[i]` vs
//	    `inv.kvSet(a,"true")`），D 只看 case 行 ⇒ 结构上读不到。
//	面⑨ 判据（两向 · **进退码** · **零豁免** · 不复用面③ 的 `map[string]bool`）：
//	  甲 取值未收 = usage 里**带值位**的旗标 ⇒ 解析面那枚 case **必须真收值**（把值写进
//	     `inv.kv` / 该旗标的字段；只置布尔 = 静默吞值 ⇒ 判红点名）。「值位」判定用
//	     `frpValueSlot`（`<…>` / `=` / `:` / 占位 token），**单独一份**，✗ 不改 `frpValueForm`
//	     （那个面还供给 甲/⑧/丙，改它 = 改既有判据强度）。
//	  乙 裸形收值 = usage 里**只按裸形**出现的旗标 ⇒ 解析面**只能**置布尔（收值 = 把后面的
//	     位置参数当值吞掉 ⇒ 判红）。裸形判定用 `frpValueForm`（宽的一侧：散文句不误判成裸形）。
//	  ★ 旗标名**逐字精确**（✗ 子串/前缀匹配：`--direct` / `--directx` 必分 —— 取数走
//	    `frpFlagRE` 的整枚 token，落表按**全等**查）。
//	  ★ 名字表 `valueFlagName` 的成员由 `parseInvocation` 的**共用收值臂**统一收值 ⇒ 本面只核
//	    「共用臂在、且它真收值」（臂体不碰 `inv.` 的合成桩不判 —— 否则自检夹具被误伤）。
//	  ★ 未登记的取值旗标**归面甲**（同一条 `case` 缺失），本面 ✗ 不重复点名。
//	★★ 顺带修「已知假阳源」：`frpBareSep` 原来不认 `[` / `（` / 反引号 当裸形分界 ⇒
//	  `--all [--json …]`、``（`--last` …）``、`--stale [--dry-run …]` 被读成取值形态 ⇒
//	  六枚已知假阳（`--all --gate --last --stale --syntax --uncertain`，面⑨ 甲 会多报）。
//	  本版**只**补这三个分界字符（`frpBareSep` 一处），✗ 不动其它口径。
//
// ★ 面⑤ 扩散坑（护栏 · 本版只写进说明、不改判据）：
//
//	派发层（`main.go` `run()` 或族共用助手）里写 `inv.flagVal("--x")` 会被面⑤ 的**可达闭包**
//	（`frpRevReach`：从某命令 `run:` 出发的包内调用闭包）摊给**整族**命令 ⇒ 每条都要求 usage
//	列 `--x` ⇒ 一片假红（判据是「实现读 ⇒ 用法必列」，而派发层读的旗标不是该命令的用法面）。
//	正确写法：**值由调用方给** —— 命令处理函数自己 `kv` 直读（`inv.kv["--x"]` / `inv.flagVal`
//	落在该命令自己的实现件里）再当参数传给共用助手；助手只收 `string`，✗ 不自己 `flagVal`。
//	核验口径：`zerg gate check check-flag-registry-parity` 的「反读面」逐条看「读者函数」是不是
//	派发层助手；或 `go doc`/`grep -n 'inv.flagVal' main.go` 复查派发层零 `flagVal`。
//
// ★ v1.2.0 增补（**非** py 真搬面 · 照实声明）：
//
//	**面④/⑤ 存量棘轮**（人拍 R2「一次到位」· 抬基线 0→66）—— 面④/⑤ 原为**报告档**（不进退码），
//	本版把**现读存量**（面④ 36 项 ＋ 面⑤ 30 项）逐条带 reason 冻进 `frpEXEMPT`，并把两面提进
//	**退码面**：
//
//	· 现读项**全在冻结表里** ⇒ rc=0（并逐条打印 reason）；冻结表里已不再分家的行 ⇒ 提示可删；
//	· 现读**多出**一条（冻结表未收）⇒ rc=1 且**逐条点名**（✗ 不得静默通过）；
//	· 适用判据：**本树命令面不小于冻结表锚定的命令数** ⇒ 才启用棘轮；否则（两三条命令的合成
//	  夹具 / 别的根）整表不适用，照面④/⑤ 原「报告档」行为。
//	★★ 面④ 的 36 条是**判据口径造成的误报**（✗ 不得读成「真缺陷已接受」）：面④ 取数只认
//	  「定义该命令 `run:` 处理函数的那个包内 .go 件」、**不跟调用图 / 不认派发层** ⇒ 如 `--node`
//	  实由派发层 `remote.go:137 enforceNodeRules` 代消费（逐条 reason 给出真消费点）。判据口径
//	  **本版未改**（口径修法另立缺口：「门73 面④ 判据口径不跟调用图」）。
//	★ 面⑤ 的 30 条是**真 usage 缺列**（✗ 不是误报）：修点在 `main.go` / 族件用法串（本版禁区）。
//
// 入口签名（与 py 的 `main()` 逐字对齐）：
//
//	func flagRegistryParityGateMain(stdout, stderr io.Writer, argv []string) int
//	  · argv   —— 与 py `sys.argv[1:]` 同形（不含程序名）
//	  · 退码   —— 0 对齐 / 1 有新的分家项 / 2 取数面拿不到（与 py 三码逐字对齐）
//	  · 输出   —— stdout/stderr 与 py 逐字节对齐（见下「已对拍面 / 未覆盖面」）
//
// ★ 标准声明（一）· **默认根定位**（py `__file__` 上溯 ⟷ Go cwd）：
//
//	本门 py 侧**不用** `__file__` 上溯 —— `main()` 里 `ap.add_argument("root", nargs="?", default=".")`，
//	即**缺省根 = 字面 `"."`（从 cwd 取）**；Go 入口同样把缺省根取 `"."`（`filepath.Abs` 由 cwd 解）。
//	⇒ **两面同形，无差异**（依据：对拍 C2「cwd=仓根 · 不给根参数」rc/stdout/stderr 三面逐字节同）。
//	这与前几枚样板（py 从 `__file__` 上溯 ≤6 层）**不同** —— 照实声明，不套模板。
//
// ★ 标准声明（二）· **自指检查**：**是** —— 本门扫 `core/cmd/zerg/*.go` 整包（`pkg_sources` 按
//
//	`os.listdir` 取包内全部 `.go`、只排除 `_test.go`），本搬件 `check_flag_registry_parity.go`
//	**正落在被扫面内**（同时 `consts` 汇总面也吃本件的顶层 `const` 字面）。
//	依据（真判，不是照抄）：本件**落仓前后** py 侧在真仓上的 `取数：` 行逐字相同
//	（`命令树条数=166 · 名字表项数=110 · 解析面项数=45 · 用法串旗标数=158` 与透传命令列表不变 —— 见
//	`git-status-*.txt` 与 `real_before/after.txt`）。
//	按「**是则标记字面禁用反引号原串**」：本件四个**取数标记字面**（树签名 / 名字表签名 / 解析面签名 /
//	名字表终止串）一律写成**解释型字符串**（双引号 + `\"` 转义），**不用**反引号原串；且本件只贡献
//	`frp*` 前缀常量名 —— 与任何 `usage:` 键**无碰撞**，故自指面**不扰判**。
//
// 已对拍面（仓外夹具两态逐字）：全绿（指定根 / 缺省 cwd）· 三类分家项各造 violation（缺一处 / 多一处 /
// 形态）· 空转（命令树零条 ⇒ 2）· 取不到输入（根不存在 / 包目录零 `.go` ⇒ 2）· 未知旗标（argparse ⇒ 2）·
// 多余位置参数（argparse ⇒ 2）· `--json`（真仓机器面一行）· `--self-test` 十格 · `--list-rules` ·
// `-h`（argparse 帮助正文逐字）· 真仓现读。
//
// 未覆盖面（✗ 不声称逐字对齐）：
//
//	① argparse 的**其余**用法错正文（如 `--root` 缺值 ⇒ `argument --root: expected one argument`、
//	   `--json=x` ⇒ `ignored explicit argument`）—— 本件只逐字对齐 `unrecognized arguments` 这一档。
//	② **异常路径**：`main.go` 有命令树签名但其后找不到 `"\n\t}\n"` ⇒ py `.index()` 抛 `ValueError`
//	   未捕获（进程退 1 traceback）；本件回落 `len(main)` ⇒ 退码面不同。`VF_END` 找不到同上。
//	③ py `splitlines()` 认全部 Unicode 行界（`\v`/`\f`/U+2028…），本件按 `"\n"` 切 ⇒ 含异体行界的件
//	   注释剥离粒度不同。
//	④ 非 UTF-8 件：py `open(...,encoding="utf-8")` 抛 `UnicodeDecodeError`（未捕获 ⇒ 退 1）；本件 `os.ReadFile`
//	   原样取字节 ⇒ 不退，正文另论。
//	⑤ `--root=` 空串：py `a.root_opt or a.root`（空串为假 ⇒ 落回位置参数 / `"."`）；本件同判（已对齐）。
//
//	—— ①②③④ 四面均**不在** M2-0 的样板对拍输入集内；接线前须逐面补齐或显式剔除。
package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ── 常量（与 py 逐条对齐 · 名字前缀 `frp` 防包内同名）──────────────────────────────
const (
	frpVersion = "1.8.0"
	frpPKGRel  = pathCmdZergDir
	frpMainRel = pathCmdMainGo
)

// frpRCS —— py `RCS`（逐字；含 3 个 `=`，供自检档⑨核）。
const frpRCS = "0=对齐 · 1=有新的分家项（逐条点名）· 2=取数面拿不到（不给结论）· 8=布尔登记表读不到（不给结论）"

// frpRules —— py `RULES`（三处字面拼接后的逐字正文）。
const frpRules = "面① 用法串 = 命令树 usage:（非字面量按包内常量名现读）；面② 名字表 = valueFlagName 体；" +
	"面③ 解析面 = valueFlagName ∪ parseInvocation 专用 case。" +
	"甲 缺一处 = 用法串取值形态的旗标 ∉ 面③（透传型命令不计）；" +
	"乙 多一处 = 面② 的名字在全部用法串里零提及；" +
	"丙 形态 = 面② 的名字在用法串里只写裸形。" +
	" 存量豁免表逐条带原因（棘轮 · 只许下调）；新增分家项 ⇒ rc=1（面④/⑤ 同规：现读存量逐条带 reason 冻表 · 新增即红且点名 · 删即绿）。" +
	"面④ 读者面（按命令 · 棘轮 · 进退码）= 某命令 usage 串里的旗标 ⇒ 该命令的实现件" +
	"（定义其 run: 处理函数的包内 .go 件 · 先剥注释）必读它（字面 \"--F\" 或类型化字段 " +
	"inv.<field>）—— 缺口账 `GAP-20260927-325`（全局「零读者」是错的判据）。" +
	"面⑤ 反读面（按命令 · 棘轮 · 进退码）= 某命令实现按**取值**读了（`inv.flagVal`）某旗标 ⇒ " +
	"该命令的 usage 串必列它（面④ 的另一向 —— 「实现读 ⇒ 用法必列」，缺口 `GAP-20261005-15`）；" +
	"拒执守卫（同一函数里 `inv.flagVals`/`inv.hasFlag` 存在性检查）与别处已列 不计。" +
	"★ v1.7.0 归属收窄（GAP-20261029-02）：闭包按**命令**算 —— 共享 run: 派发函数只算该命令走的那一支" +
	"（switch 字面臂 · 前导 ∪ 本臂 ∪ default ∪ 收尾）；切不出分支 ⇒ 整段体即**派发层公共读点**" +
	"（每条命令都执行它 · 归属不可精确）⇒ **不摊给单条命令**：族内任一条 usage 列出即算已列，否则按" +
	"（run: 函数, 旗标）聚合一次落「只报告档」（计覆盖命令数 · 基线 frpReportOnlyEXEMPT · ✗ 静默）；" +
	"★ v1.8.1：该档**不再因不在基线而转红**（治 12 条无关族命令假红 · GAP-20261029-02）。" +
	"面⑥ 运行期用法行面（按命令 · 报告档 · 不进退码）= 件内运行期 stderr 用法行的旗标集 ⟷ " +
	"面① 命令树同命令用法串旗标集（双向对拍 · 全局选项不计 · 命令需精确同名）—— 差集非空逐条列" +
	"（缺口 `GAP-20260928-183`）。" +
	"面⑦ 声明面 ⇔ 用法串（按命令 · **进退码** · **零豁免** · 双向）= 把命令树当**单一真源**，" +
	"取该命令**声明面**（`machine:` / `fields:` / `danger:`）里由实现**证明了的**消费旗标 ⇒ " +
	"断言「声明面推得的必列旗标 ⇔ 该命令用法串的旗标」双向零差集：" +
	"甲 **声明未列** = `machine:` 声明对象是某台机、用法串又没给位置参数机器名 ⇒ 必列 `--node <机>`" +
	"（`remote.go` 的 `enforceNodeRules` 真跑无目标 ⇒ rc=2 · 治「`build all --only cli` 必带 `--node` " +
	"而用法串未列」这一类）；`fields:` 非空 ⇒ 必列 `--json`（`main.go` 收 `--json` 的真条件）；" +
	"`danger:` 非空 ⇒ 必列 `--dry-run` 或 `--yes`（危险档三态：`--dry-run` 出计划件 / 真跑要 " +
	"`--yes`＋`--confirm`）；乙 **用法未注册** = 面甲的同一向（用法串取值形态的旗标 ∉ 解析面）。" +
	"★ 零豁免表（✗ 不放宽）：真漂就逐条报红、**不许**借豁免转绿 ⇒ rc=1。" +
	"面⑧ 裸形态登记面（进退码 · 甲 的镜像 · 布尔旗标）= 用法串里**只以裸形态**出现（`--flag` 无值位 ⇒ " +
	"frpValueForm 为假）的旗标 ⇒ 必在解析面（名字表 ∪ 专用 case）：否则 `--flag` 真给就退 2「未知旗标」" +
	"= usage 撒谎（甲 只判取值形态 ⇒ 布尔漏登记曾是盲区：rc=0）；透传型命令不计（同甲）· " +
	"✗ 不做前缀/宽松匹配 · ✗ 不设布尔白名单（宁可多报）。" +
	"★ 读者侧（v1.8.0 · GAP-20261029-01）：实现按**存在性**读（`inv.hasFlag` / `inv.flagVals`）的旗标同样必在解析面 —— " +
	"usage 没列它的布尔档删掉登记时，⑧ 的用法串侧从取数面就看不见、面⑪ 的布尔登记表又与解析面**同源** ⇒ 两面一起失明（rc=0）；" +
	"读者面是唯一还看得到那枚旗标的取数面 ⇒ 本条补上。与面⑩ J4 分工：J4 只报告档且含按 kv 取值读，本条只收存在性读、进退码。" +
	"面⑨ 取值收值面（进退码 · **零豁免** · v1.4.0 · 甲/⑧ 之外的第三处盲区）= 甲/⑧ 只判「旗标**是否登记**」、" +
	"✗ 不判「那枚 `case` 收不收值」。甲 取值未收 = usage 里**带值位**（`<x>` / `host:port` / `=` / `:` 形态）的旗标 ⇒ " +
	"解析面那枚 `case` **必须真收值**（值写进 `inv.kv` / 该旗标字段；只 `kvSet(a,\"true\")`、只置布尔 = **静默吞值**" +
	" ⇒ 判红点名）；乙 裸形收值 = usage 里**只按裸形**出现的旗标 ⇒ 解析面**只能**置布尔（收值 = 把后面位置参数" +
	"当值吞掉 ⇒ 判红）。名字表 valueFlagName 成员走共用收值臂（核「共用臂在且真收值」）· 未登记的归面甲（不重复点名）· " +
	"★ 旗标名逐字精确（`--direct` / `--directx` 必分 · ✗ 子串/前缀）· ✗ 白名单。" +
	"面⑩ 收值/读取面（AST · **只报告档 tri-report** · v1.5.0 · ✗ 不进/退码）= 面①–③ 只问「登记没登记」，" +
	"本面问「值落在哪一格、有没有人按那一格读」：J1 值落错格 = 解析面写 `inv.<field>` 而读者按 `inv.kv[F]` 取；" +
	"J1′ 有兜底 = 同函数另有一处 `<field>` 读（只报告 · 存量待定）；J3 布尔死登记 = 裸布尔只置 `\"true\"` 且全包零读者" +
	"（J3? = 包内有变量形态读法 ⇒ 不断言真死）；J4 读不到的旗标 = 读者按字面读了 valueFlagName ∪ parseInvocation 不认的名字。" +
	"★ 本面命中只列清单与计数，**不改退码**（存量 10 条 · 含 J3 待定）；负控四组见 `--self-test` ⑫–⑯。" +
	"面⑪ 布尔反读面（按命令 · 棘轮 · **进退码** · v1.6.0 · 面⑤ 的布尔镜像）= 面⑤ 只判 `inv.flagVal`（**取值**读），" +
	"`inv.hasFlag`/`inv.flagVals`（**布尔/存在性**读）从来只用来**抑制**面⑤ 报红 ⇒ 「解析面登记成布尔 + 实现真按布尔读 ⇒ " +
	"该命令 usage 必列它」这一向无判力（实测 v1.5.0：登记 `case a == \"--zz-bool-y\"` + 实现 `inv.hasFlag(\"--zz-bool-y\")` + " +
	"usage 不提 ⇒ rc=0）。取数：布尔登记表 = 解析面 case 点名 ∉ 名字表（名字表走共用收值臂 ⇒ 取值档）且分支体不收值；" +
	"读法 = `inv.hasFlag`/`inv.flagVals`；已列 = 该命令 usage ∪ 同可达闭包别的命令 usage；全局选项不计；✗ 前缀/子串。" +
	"★ 棘轮：本面**首跑只报不红**（`frpBoolEXEMPT` 空 ⇒ 只列清单、不进退码）；存量摸清后逐条带 reason 冻表 ⇒ 新出现即红点名 · 删即 stale。" +
	"★ 布尔登记表读不到（解析面 0 项 / 无一枚布尔档）⇒ rc=8 不给结论。"

// ★ 取数标记字面 —— 按「自指检查 = 是 ⇒ 禁用反引号原串」，一律写成**解释型字符串**（双引号 + 转义）。
const (
	frpVFSig     = "func valueFlagName(a string) string {" // py `VF_SIG`
	frpVFEnd     = "return \"\""                           // py `VF_END`
	frpParseSign = "func parseInvocation"                  // py `PARSE_SIG`
	frpTreeSign  = "commands = []*command{"                // py `TREE_SIG`
)

// frpBareSep —— py `BARE_SEP`（裸形分隔符）。
//
// ★ v1.4.0：补 `[` / `（` / 反引号三个**分界字符**（本单已实测的假阳源）——
// 这三枚后面跟的从来不是值位：`… | --all [--json <字段>]`（下一个分组开始）、
// “（`--last` **按最新写入挑**）“（散文里的反引号）、`--stale [--dry-run | --yes]`。
// 原来不认 ⇒ 六枚（`--all --gate --last --stale --syntax --uncertain`）被读成取值形态。
// ✗ 只补这三枚，其它分界口径（`|`/`]`/`,`/`、`/`｜`）一字不动。
const frpBareSep = "|｜],、[`（"

var (
	// FLAG_RE = (--[A-Za-z0-9-]+)
	frpFlagRE = regexp.MustCompile(`(--[A-Za-z0-9-]+)`)
	// CASE_RE = case a == "(--[A-Za-z0-9-]+)"
	frpCaseRE = regexp.MustCompile(`case a == "(--[A-Za-z0-9-]+)"`)
	// CASE_LIT_RE = case "(--[A-Za-z0-9-]+)"
	frpCaseLitRE = regexp.MustCompile(`case "(--[A-Za-z0-9-]+)"`)
	// PREFIX_RE = strings\.HasPrefix\(a, "(--[A-Za-z0-9-]+)=
	frpPrefixRE = regexp.MustCompile(`strings\.HasPrefix\(a, "(--[A-Za-z0-9-]+)=`)
	// EQ_LIT_RE —— 面③ 补漏（v1.3.0）：`case` 行内**并列**写法 `a == "--x" || a == "--y"` 的
	// 每一枚字面。仍逐字精确（`a == "…"` 全等比较），✗ 不做前缀/模糊。
	frpEqLitRE = regexp.MustCompile(`a == "(--[A-Za-z0-9-]+)"`)
	// PATH_RE = path:\s*\[\]string\{([^}]*)\}
	frpPathRE = regexp.MustCompile(`path:\s*\[\]string\{([^}]*)\}`)
	// RUN_RE = run:\s*([A-Za-z0-9_]+)（面④ 读者面：命令 → 处理函数）
	frpRunRE = regexp.MustCompile(`run:\s*([A-Za-z0-9_]+)`)
	// FUNC_DEF_RE = ^func (\w+)\(（面④：函数名 → 件名 · 多行锚）
	frpFuncDefRE = regexp.MustCompile(`(?m)^func ([A-Za-z0-9_]+)\(`)
	// USAGE_RE = usage:\s*(.*)
	frpUsageRE = regexp.MustCompile(`usage:\s*(.*)`)
	// USAGE_LIT_RE = "((?:[^"\\]|\\.)*)"  （py 用 .match ⇒ 本件锚 `^`）
	frpUsageLitRE = regexp.MustCompile("^\"((?:[^\"\\\\]|\\\\.)*)\"")
	// CONST_RE = const (\w+) = "((?:[^"\\]|\\.)*)"
	frpConstRE = regexp.MustCompile("const (\\w+) = \"((?:[^\"\\\\]|\\\\.)*)\"")
	// py `re.split(r"\n\t\t\{", tree)`
	frpTreeSplitRE = regexp.MustCompile("\n\t\t\\{")
	// py `re.findall(r'"([^"]+)"', ...)`
	frpQuotedRE = regexp.MustCompile(`"([^"]+)"`)
	// ── 面⑦ 声明面（命令树三键 · 块内锚三枚制表符 —— 块由 `frpTreeSplitRE` 切开，键在块内）──
	// MACHINE_RE = (?m)^	{3}machine:\s*(.*)
	frpMachineRE = regexp.MustCompile(`(?m)^	{3}machine:\s*(.*)`)
	// FIELDS_DECL_RE = (?m)^	{3}fields:\s*(.*)
	frpFieldsDeclRE = regexp.MustCompile(`(?m)^	{3}fields:\s*(.*)`)
	// DANGER_DECL_RE = (?m)^	{3}danger:\s*&dangerSpec\{
	frpDangerDeclRE = regexp.MustCompile(`(?m)^	{3}danger:\s*&dangerSpec\{`)
	// POS_MACHINE_RE —— 用法串里的**位置参数**机器名（`<机器名>` / `<主机名>` / `<网关主机名>`）。
	frpPosMachineRE = regexp.MustCompile(`<(?:机器名|主机名|网关主机名)>`)
	// CONFIRM_VAL_RE —— `--confirm=<…>`（其 `<>` 里的名字**不算**位置参数口，先剥掉再找）。
	frpConfirmValRE = regexp.MustCompile(`--confirm=<[^>]*>`)
)

// frpKey —— 存量豁免表键（py 里是 `(面, 旗标)` 元组）。
type frpKey struct {
	Face  string // 面名（`缺一处`/`多一处`/`形态` · 面④`④读者面` · 面⑤`⑤反读面`）
	Flag  string // 旗标（如 `--node`）
	Where string // 命令路径（面④/⑤ 的逐命令项用；面①②③ 的键留空）
}

// frpEXEMPT —— py `EXEMPT`（存量豁免表 · 棘轮 · **只许下调**）。
//
// ★ v1.2.0 增补（人拍 R2「一次到位」· 抬基线 0→66）：把面④/⑤ 的**现读存量**逐条带 reason
//
//	冻进来。键 = (面, 旗标, 命令路径) —— 面①②③ 的键第三格留空。
//	★★ 面④ 的 36 条 = **判据口径造成的误报**（✗ 不得读成「真缺陷已接受」）：面④ 取数只认
//	「定义该命令 `run:` 处理函数的那个包内 .go 件」、**不跟调用图 / 不认派发层** ⇒ 逐条 reason
//	给出真消费点（件:行 · 函数）。按令冻结，判据口径本身**本版未改**（口径修法另立缺口）。
//	★ 面⑤ 的 30 条 = **真 usage 缺列**（✗ 不是误报）：实现按取值真读了、用法串真没列；清点
//	在本版禁区（`main.go` / 族件用法串）。
//
// ★ 棘轮：新出现一条（本树现读 ∖ 本表）⇒ rc=1 且**逐条点名**；删一条 ⇒ 绿（只许下调 ·
//
//	✗ 不得静默通过）。
var frpEXEMPT = map[frpKey]string{
	// ── 2026-11-26：worktree 三动作与 repo log 的读面收编 ──
	{Face: frpFaceReader, Flag: "--root", Where: "worktree/diff"}:            "2026-11-26 收编：worktree diff 用 --root 指定仓根（worktreeRootDir 真读）⇒ 冻结表收编",
	{Face: frpFaceReader, Flag: "--root", Where: "worktree/ls"}:              "2026-11-26 收编：worktree ls 用 --root 指定仓根（worktreeRootDir 真读）⇒ 冻结表收编",
	{Face: frpFaceNoUsage, Flag: "--after-cmd", Where: "gap/bulk/set-state"}: "2026-11-26 冻结收编（面⑤）：gap bulk set-state 读 --after-cmd 作条件，用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceBare, Flag: "--oneline"}:                                   "2026-11-26 收编：repo log 的 --oneline 由 foreignFlag 允许表真认（family_repo_log.go:50）并交 repoLogGitArgs（:116 按存在性读）；判据面③不计 foreignFlag ⇒ 属口径盲区，另有缺口登记",
	// ── 2026-11-26：gap 族三命令的 usage 缺列（同一族 · 逐条带原因）──
	{Face: frpFaceNoUsage, Flag: "--after-read", Where: "gap/bulk/set-state"}:                        "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap bulk set-state 读 --after-read 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--before-cmd", Where: "gap/bulk/set-state"}:                        "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap bulk set-state 读 --before-cmd 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--before-read", Where: "gap/bulk/set-state"}:                       "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap bulk set-state 读 --before-read 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--evidence", Where: "gap/bulk/set-state"}:                          "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap bulk set-state 读 --evidence 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--solved-kind", Where: "gap/bulk/set-state"}:                       "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap bulk set-state 读 --solved-kind 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--after-cmd", Where: "gap/receipt/apply"}:                          "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap receipt apply 读 --after-cmd 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--after-read", Where: "gap/receipt/apply"}:                         "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap receipt apply 读 --after-read 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--before-cmd", Where: "gap/receipt/apply"}:                         "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap receipt apply 读 --before-cmd 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--before-read", Where: "gap/receipt/apply"}:                        "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap receipt apply 读 --before-read 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--solved-kind", Where: "gap/receipt/apply"}:                        "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap receipt apply 读 --solved-kind 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--after-cmd", Where: "gap/verify"}:                                 "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap verify 读 --after-cmd 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--after-read", Where: "gap/verify"}:                                "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap verify 读 --after-read 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--before-cmd", Where: "gap/verify"}:                                "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap verify 读 --before-cmd 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--before-read", Where: "gap/verify"}:                               "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap verify 读 --before-read 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--evidence", Where: "gap/verify"}:                                  "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap verify 读 --evidence 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceNoUsage, Flag: "--solved-kind", Where: "gap/verify"}:                               "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：gap verify 读 --solved-kind 作条件、用法串未列；修点=族件用法串，本版不改",
	{Face: frpFaceBare, Flag: "--oneline", Where: "（读者面 · family_repo_log.go:116 · repoLogGitArgs）"}: "2026-11-26 冻结收编（面⑧）：--oneline 由 foreignFlag 允许表真认（family_repo_log.go:50）并交 repoLogGitArgs 按存在性读；判据面③不计 foreignFlag ⇒ 口径盲区",
	// ── 2026-11-26：面⑤「真 usage 缺列」新增 11 条按令冻结（修点=usage 串 · 本版不改）──
	{Face: frpFaceNoUsage, Flag: "--path", Where: "model/set"}:         "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "config/reload"}:     "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "core/daemon"}:       "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "core/reload"}:       "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "core/restart"}:      "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "doctor"}:            "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "fleet/render"}:      "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "model/add"}:         "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "model/rm"}:          "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "model/set"}:         "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceNoUsage, Flag: "--state", Where: "dev/proposal"}:     "2026-11-26 冻结收编（面⑤ 真 usage 缺列）：实现按取值真读、用法串未列；修点在族件用法串，本版不改（与已冻结的 30 条同族）",
	{Face: frpFaceReader, Flag: "--session", Where: "task/submit"}:     "2026-11-21 收编（新命令随动）：`task submit --session` 由派发层真读（把任务钉到指定会话）⇒ usage 已列、实现真读，属真存量非误报",
	{Face: frpFaceReader, Flag: "--step", Where: "task/submit"}:        "2026-11-21 收编（新命令随动）：`task submit --step` 由派发层真读（追加 do/check/done 步）⇒ usage 已列、实现真读",
	{Face: frpFaceReader, Flag: "--last", Where: "chat/verify"}:        "本树新增（2026-11-05 chat verify · 会话回放）：usage 已列 --last，实现件真读 ⇒ 冻结表收编",
	{Face: frpFaceReader, Flag: "--last-in-cwd", Where: "chat/verify"}: "本树新增（2026-11-05 chat verify）：usage 已列 --last-in-cwd，实现件真读 ⇒ 冻结表收编",
	{Face: frpFaceReader, Flag: "--session", Where: "chat/verify"}:     "本树新增（2026-11-05 chat verify）：usage 已列 --session，实现件真读 ⇒ 冻结表收编",
	{Face: frpFaceNoUsage, Flag: "--by", Where: "gap/backfill-qid"}:    "本树新增（2026-11-05 backfill-qid）：--by 记审计归属，usage 未列 ⇒ 补登记（后续补 usage）",
	{Face: frpFaceReader, Flag: "--plan", Where: "dev/edit"}:           "本树新增（L1-T5/T8 · 2026-11-06）：dev edit 经 writeActorGuard → planTraceGuard 同一读者读 --plan；usage 已列 ⇒ 冻结表收编",
	{Face: frpFaceReader, Flag: "--plan", Where: "dev/rollback"}:       "本树新增（L1-T5/T8 · 2026-11-06）：dev rollback 同经 writeActorGuard → planTraceGuard 读 --plan；usage 已列 ⇒ 冻结表收编",
	// ── 面④ 读者面 36 条 —— ★ **判据口径误报**（✗ 不是真缺陷）：面④ 取数只认「定义该命令
	//   `run:` 处理函数的那个包内 .go 件」、**不跟调用图 / 不认派发层** ⇒ 逐条实读的真消费点见
	//   各 reason（36/36 都在本包别处被读 · 本单现读复核）——按令冻基线，✗ 不改口径
	//   （口径修法另立缺口：「门73 面④ 判据口径不跟调用图」）。──
	{Face: frpFaceReader, Flag: "--node", Where: "agent/reap"}:           "口径误报：--node 的真消费点 = remote.go:137 enforceNodeRules（派发层 · 全命令对象级校验）（面④ 只认 run: 实现件 family_reap.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--node", Where: "build/all"}:            "口径误报：--node 的真消费点 = remote.go:137 enforceNodeRules（派发层 · 全命令对象级校验）（面④ 只认 run: 实现件 family_build.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--node", Where: "build/release"}:        "口径误报：--node 的真消费点 = remote.go:137 enforceNodeRules（派发层 · 全命令对象级校验）（面④ 只认 run: 实现件 family_build.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--node", Where: "core/restart"}:         "口径误报：--node 的真消费点 = remote.go:137 enforceNodeRules（派发层 · 全命令对象级校验）（面④ 只认 run: 实现件 family_core_restart.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--node", Where: "core/start"}:           "口径误报：--node 的真消费点 = remote.go:137 enforceNodeRules（派发层 · 全命令对象级校验）（面④ 只认 run: 实现件 guard.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--node", Where: "core/stop"}:            "口径误报：--node 的真消费点 = remote.go:137 enforceNodeRules（派发层 · 全命令对象级校验）（面④ 只认 run: 实现件 guard.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--node", Where: "core/update"}:          "口径误报：--node 的真消费点 = remote.go:137 enforceNodeRules（派发层 · 全命令对象级校验）（面④ 只认 run: 实现件 guard.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--dist", Where: "dev/build"}:            "口径误报：--dist 的真消费点 = 派发层 main.go:408 run()（hasFlag 分支）＋ main.go:4909 parseInvocation（面④ 只认 run: 实现件 family_dev_candidate.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--scope", Where: "dev/build"}:           "口径误报：--scope 的真消费点 = 派发层 main.go:5185 valueFlagName（取值表）＋ family_gate_run_step.go:545 gateRunValueFlags（面④ 只认 run: 实现件 family_dev_candidate.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--tool", Where: "dev/edit"}:             "口径误报：--tool 的真消费点 = family_approve.go:463 cmdApproveNew ＋ main.go:5054 valueFlagName（面④ 只认 run: 实现件 family_dev_edit.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--candidate", Where: "dev/release"}:     "口径误报：--candidate 的真消费点 = family_dev_candidate.go:109 cmdDevVerify / :301 cmdDevTest（候选族共用）（面④ 只认 run: 实现件 guard.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--outdir", Where: "dev/test"}:           "口径误报：--outdir 的真消费点 = family_gate_run_step.go:109 ＋ family_repo_commit.go:592 runFastGate（gate 运行族）（面④ 只认 run: 实现件 family_dev_candidate.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--outdir", Where: "dev/build"}:          "口径误报：--outdir 的真消费点 = cmdDevBuild（family_dev_candidate.go:291）无 --candidate 时委派 cmdDevBuildLocal（family_dev_selftest.go:219 flagVal）＋ gate 运行族收值臂 family_gate_run_step.go:111（面④ 只认 run: 实现件 family_dev_candidate.go · 不跟调用图）（2026-11-05 门73 现读新出现 ⇒ 棘轮显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--scope", Where: "dev/test"}:            "口径误报：--scope 的真消费点 = 派发层 main.go:5185 valueFlagName（取值表）＋ family_gate_run_step.go:545 gateRunValueFlags（面④ 只认 run: 实现件 family_dev_candidate.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--human-approval", Where: "dev/verify"}: "口径误报：--human-approval 的真消费点 = stage_gate.go:200 cmdDevVerifyGate（面④ 只认 run: 实现件 family_dev_candidate.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--context", Where: "fleet/render"}:      "口径误报：--context 的真消费点 = family_config.go:1445 contextYAMLPath（面④ 只认 run: 实现件 family_fleet.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--path", Where: "fleet/render"}:         "口径误报：--path 的真消费点 = family_config.go:53 fleetYAMLPath ＋ family_proc.go:60 svcDeclPath（族共用助手）（面④ 只认 run: 实现件 family_fleet.go · 不跟调用图）",
	// ★ 2026-10-23（`GAP-20260926-92`）：`fleet topology` 与 `fleet render` 共用读者（family_config.go）——
	//   同一「口径误报」：真消费点不在 run 指到的件里。
	{Face: frpFaceReader, Flag: "--context", Where: "fleet/topology"}:        "口径误报：--context 的真消费点 = family_config.go:53（与 fleet/render 同一读者）",
	{Face: frpFaceReader, Flag: "--path", Where: "fleet/topology"}:           "口径误报：--path 的真消费点 = family_config.go:53（与 fleet/render 同一读者）",
	{Face: frpFaceReader, Flag: "--roster", Where: "fleet/topology"}:         "口径误报：--roster 的真消费点 = cnrLoadRoster（family_nodes_roster.go）",
	{Face: frpFaceReader, Flag: "--by", Where: "gap/set-want"}:               "口径误报：--by 的真消费点 = gapByOf（family_gap.go）",
	{Face: frpFaceReader, Flag: "--root", Where: "fleet/topology"}:           "口径误报：--root 的真消费点 = repoRootOf（root.go）",
	{Face: frpFaceReader, Flag: "--by", Where: "gap/assign"}:                 "口径误报：--by 的真消费点 = family_gap.go:379 gapByOf（族共用取值助手）（面④ 只认 run: 实现件 family_gap_state.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--by", Where: "gap/bulk/set-state"}:         "口径误报：--by 的真消费点 = family_gap.go:379 gapByOf（族共用取值助手）（面④ 只认 run: 实现件 family_gap_state.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--by", Where: "gap/note"}:                   "口径误报：--by 的真消费点 = family_gap.go:379 gapByOf（族共用取值助手）（面④ 只认 run: 实现件 family_gap_state.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--by", Where: "gap/project"}:                "口径误报：--by 的真消费点 = family_gap.go:379 gapByOf（族共用取值助手）（面④ 只认 run: 实现件 family_gap_state.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--by", Where: "gap/set-state"}:              "口径误报：--by 的真消费点 = family_gap.go:379 gapByOf（族共用取值助手）（面④ 只认 run: 实现件 family_gap_state.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--by", Where: "gap/set-unit"}:               "口径误报：--by 的真消费点 = family_gap.go:379 gapByOf（族共用取值助手）（面④ 只认 run: 实现件 family_gap_state.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--by", Where: "gap/unproject"}:              "口径误报：--by 的真消费点 = family_gap.go:379 gapByOf（族共用取值助手）（面④ 只认 run: 实现件 family_gap_state.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--by", Where: "gap/verify-one"}:             "口径误报：--by 的真消费点 = family_gap.go:379 gapByOf（族共用取值助手）（面④ 只认 run: 实现件 family_gap_state.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--dir", Where: "gate/results"}:              "口径误报：--dir 的真消费点 = family_gate_results.go:132 gateResults（面④ 只认 run: 实现件 gate.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--last", Where: "gate/results"}:             "口径误报：--last 的真消费点 = family_gate_results.go:133 gateResults ＋ main.go:4670 parseInvocation（面④ 只认 run: 实现件 gate.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--set", Where: "model/opts"}:                "口径误报：--set 的真消费点 = 派发层 main.go:5361（收成 inv.setPairs）（面④ 只认 run: 实现件 family_model_core.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--set", Where: "model/set"}:                 "口径误报：--set 的真消费点 = 派发层 main.go:5361（收成 inv.setPairs）（面④ 只认 run: 实现件 family_config.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--node", Where: "publish/run"}:              "口径误报：--node 的真消费点 = remote.go:137 enforceNodeRules（派发层 · 全命令对象级校验）（面④ 只认 run: 实现件 family_publish_run.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--allow-stale-gates", Where: "repo/commit"}: "口径误报：--allow-stale-gates 的真消费点 = gate_freshness.go:419 gateFreshnessGate（陈旧门豁免）（面④ 只认 run: 实现件 family_repo_commit.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--no-fast", Where: "repo/commit"}:           "口径误报：--no-fast 的真消费点 = 派发层 main.go:4660 parseInvocation（面④ 只认 run: 实现件 family_repo_commit.go · 不跟调用图）",
	{Face: frpFaceReader, Flag: "--ttl", Where: "route/pin"}:                 "口径误报：--ttl 的真消费点 = 派发层 main.go:4705 parseInvocation（--ttl 取值面）＋ family_approve.go:1304 approveTTLOf（面④ 只认 run: 实现件 family_route.go · 不跟调用图）",
	// ── 面⑤ 反读面 30 条 —— **真 usage 缺列**（✗ 不是误报）：实现按取值真读了、该命令用法串
	//   真没列。清它要动 `main.go` 的用法串 / 族件用法串（本版禁区）⇒ 冻结待另单（缺口
	//   `GAP-20261005-15`）。──
	{Face: frpFaceNoUsage, Flag: "--by", Where: "agent/restart"}:                  "真 usage 缺列（✗ 非误报）：cmdAgentRestart（family_agent_ops.go）按取值读了 --by、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--path", Where: "config/reload"}:                "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --path、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "config/reload"}:                "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--path", Where: "core/daemon"}:                  "真 usage 缺列（✗ 非误报）：svcDeclPath（family_proc.go）按取值读了 --path、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "core/daemon"}:                  "真 usage 缺列（✗ 非误报）：svcDeclPath（family_proc.go）按取值读了 --root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--path", Where: "core/reload"}:                  "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --path、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "core/reload"}:                  "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--by", Where: "core/restart"}:                   "真 usage 缺列（✗ 非误报）：cmdCoreRestart（family_core_restart.go）按取值读了 --by、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--path", Where: "core/restart"}:                 "真 usage 缺列（✗ 非误报）：svcDeclPath（family_proc.go）按取值读了 --path、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "core/restart"}:                 "真 usage 缺列（✗ 非误报）：svcDeclPath（family_proc.go）按取值读了 --root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--approval", Where: "dev/edit"}:                 "真 usage 缺列（✗ 非误报）：devEditLoadApproval（family_dev_edit.go）按取值读了 --approval、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--approval-tool", Where: "dev/edit"}:            "真 usage 缺列（✗ 非误报）：devEditLoadApproval（family_dev_edit.go）按取值读了 --approval-tool、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--state", Where: "dev/proposal"}:                "真 usage 缺列（✗ 非误报）：proposalList（family_dev.go）按取值读了 --state、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--path", Where: "doctor"}:                       "真 usage 缺列（✗ 非误报）：svcDeclPath（family_proc.go）按取值读了 --path、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "doctor"}:                       "真 usage 缺列（✗ 非误报）：svcDeclPath（family_proc.go）按取值读了 --root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "fleet/render"}:                 "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--by", Where: "gap/backfill-unit"}:              "真 usage 缺列（✗ 非误报）：gapByOf（family_gap.go）按取值读了 --by、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--by", Where: "gap/idea/promote"}:               "真 usage 缺列（✗ 非误报）：gapByOf（family_gap.go）按取值读了 --by、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--path", Where: "model/add"}:                    "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --path、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "model/add"}:                    "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--path", Where: "model/rm"}:                     "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --path、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "model/rm"}:                     "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--path", Where: "model/set"}:                    "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --path、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--root", Where: "model/set"}:                    "真 usage 缺列（✗ 非误报）：fleetYAMLPath（family_config.go）按取值读了 --root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--limit", Where: "repo/status"}:                 "真 usage 缺列（✗ 非误报）：repoStatusOne（family_repo.go）按取值读了 --limit、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--docs-root", Where: "script/inventory/verify"}: "真 usage 缺列（✗ 非误报）：scriptInvDocsRoot（family_script_inventory.go）按取值读了 --docs-root、该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 本单禁区）",
	{Face: frpFaceNoUsage, Flag: "--host", Where: "chat"}:                         "真 usage 缺列（✗ 非误报）：family_chat.go:712-713 cmdChatSend 按取值读 --host（GAP-20261026-01 本轮钉机）＋ :3140 chatNewSessionCall（--new 建会话即写机器），该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 2026-11-05 门73 现读新出现 ⇒ 棘轮显式收编）",
	{Face: frpFaceNoUsage, Flag: "--host", Where: "chat/ask"}:                     "真 usage 缺列（✗ 非误报）：family_chat.go:3021 cmdChatAsk 经 chatNewSessionCall（:3140）按取值读 --host，该命令用法串未列 ⇒ 本版冻结不修（修点 = 用法串 · 2026-11-05 门73 现读新出现 ⇒ 棘轮显式收编）",

	// ── 面④ 读者面 · 2026-11-05 门73 现读新出现 ⇒ 显式收编 4 条（✗ 静默跳过 · 判据未放宽）──
	// 共同口径：面④ 只读 `run:` 那一支**实现件**的正文（字面 "--旗标" / 字段映射表），
	// 不跟调用图、不跟派发 switch 臂；下面六条的真读者都在「同包另一件」里 ⇒ 口径误报。
	// 登记 ≠ 没实现：每条 behind 都指到真读点；并件/补映射后即可删（删即 stale ⇒ 会点名）。
	{Face: frpFaceReader, Flag: "--ttl", Where: "approve/waiver"}:      "口径误报：--ttl 真读点 = family_approve.go approveTTLOf（读 inv.ttl · 族共用取值助手），run: 实现件 family_approve_signoff.go:258 cmdApproveWaiver 只是调用它；面④ 不跟调用（2026-11-05 门73 新出现 ⇒ 棘轮显式收编）",
	{Face: frpFaceReader, Flag: "--with-evidence", Where: "chat/show"}: "口径误报：--with-evidence 真读点 = family_chat.go cmdChatShow 读 inv.withEvidence（布尔档 · 门73 改名消歧：原 --evidence 与值旗标 --evidence <证据> 同名两义）；面④ 的 --旗标→字段 映射表 frpFlagField 未列此名 ⇒ 不认字段别名（显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--dir", Where: "gate/red"}:            "口径误报：--dir 真读点 = family_gate_red.go:92 gateRed 按取值读 inv.flagVal(\"--dir\")（family_gate_results.go:131 同读），run: cmdGate 的实现件是派发件 gate.go:386 ⇒ 面④ 不跟 switch 臂（显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--last", Where: "gate/red"}:           "口径误报：--last 真读点 = family_gate_red.go:94 gateRed 读 inv.last（--last→last 已在 frpFlagField），但 run: cmdGate 的实现件是派发件 gate.go:386 ⇒ 面④ 不跟 switch 臂（显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--dir", Where: "gate/stats"}:          "口径误报：--dir 真读点 = family_gate_stats.go:172 gateStats 按取值读 inv.flagVal(\"--dir\")（2026-11-06 门73 本树新出现），run: cmdGate 的实现件是派发件 gate.go:390 ⇒ 面④ 不跟 switch 臂（显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--last", Where: "gate/stats"}:         "口径误报：--last 真读点 = family_gate_stats.go:173 gateStats 读 inv.last（--last→last 已在 frpFlagField；与 --dir 二选一 · 同给 rc=2），run: cmdGate 的实现件是派发件 gate.go:390 ⇒ 面④ 不跟 switch 臂（显式收编 · 判据未放宽）",
	// ── 面④ 读者面 · 2026-11-07 门73 现读新出现 ⇒ 显式收编 10 条（✗ 静默跳过 · 判据未放宽）──
	// 同一个真因：五条 `ls` 的收窄旗标 --grep/--limit 都在**共用收窄口** readonly.go:180
	// `listNarrow`（:184 读 --grep、:517 读 --limit）里按取值读，各命令的 run: 实现件
	// 只把那两个旗标交给它（调用点见每条 reason）⇒ 面④ 只扫 run: 件正文、不跟调用图 ⇒ 口径误报。
	// 不是「没实现」：`--grep <词> --limit <N>` 在五条命令上都真过滤（2026-11-07 现跑逐条验过）。
	// 还债点（另单）：面④ 跟一层调用，或把收窄口并回各件 ⇒ 这 10 条可整批删（删即 stale ⇒ 会点名）。
	{Face: frpFaceReader, Flag: "--grep", Where: "approve/ls"}:  "口径误报：--grep 真读点 = readonly.go:184 listNarrow（共用收窄口），run: 实现件 family_approve.go:282 cmdApproveLs 只是把 inv 交给它；面④ 不跟调用图（2026-11-07 门73 新出现 ⇒ 棘轮显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--limit", Where: "approve/ls"}: "口径误报：--limit 真读点 = readonly.go:517 listNarrow（共用收窄口），run: 实现件 family_approve.go:282 cmdApproveLs 只是把 inv 交给它；面④ 不跟调用图（同上 · 显式收编）",
	{Face: frpFaceReader, Flag: "--grep", Where: "memory/ls"}:   "口径误报：--grep 真读点 = readonly.go:184 listNarrow（共用收窄口），run: 实现件 family_memory.go:214 cmdMemoryLs 只是把 inv 交给它；面④ 不跟调用图（2026-11-07 门73 新出现 ⇒ 棘轮显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--limit", Where: "memory/ls"}:  "口径误报：--limit 真读点 = readonly.go:517 listNarrow（共用收窄口），run: 实现件 family_memory.go:214 cmdMemoryLs 只是把 inv 交给它；面④ 不跟调用图（同上 · 显式收编）",
	{Face: frpFaceReader, Flag: "--grep", Where: "propose/ls"}:  "口径误报：--grep 真读点 = readonly.go:184 listNarrow（共用收窄口），run: 实现件 family_dev.go:1094 proposalList（propose ls 与 dev proposal list 同一处理函数）只是把 inv 交给它；面④ 不跟调用图（2026-11-07 门73 新出现 ⇒ 棘轮显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--limit", Where: "propose/ls"}: "口径误报：--limit 真读点 = readonly.go:517 listNarrow（共用收窄口），run: 实现件 family_dev.go:1094 proposalList（propose ls 与 dev proposal list 同一处理函数）只是把 inv 交给它；面④ 不跟调用图（同上 · 显式收编）",
	{Face: frpFaceReader, Flag: "--grep", Where: "script/ls"}:   "口径误报：--grep 真读点 = readonly.go:184 listNarrow（共用收窄口），run: 实现件 family_h.go:278 cmdScriptLs 只是把 inv 交给它；面④ 不跟调用图（2026-11-07 门73 新出现 ⇒ 棘轮显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--limit", Where: "script/ls"}:  "口径误报：--limit 真读点 = readonly.go:517 listNarrow（共用收窄口），run: 实现件 family_h.go:278 cmdScriptLs 只是把 inv 交给它；面④ 不跟调用图（同上 · 显式收编）",
	{Face: frpFaceReader, Flag: "--grep", Where: "skill/ls"}:    "口径误报：--grep 真读点 = readonly.go:184 listNarrow（共用收窄口），run: 实现件 family_skill.go:315 cmdSkillLs 只是把 inv 交给它；面④ 不跟调用图（2026-11-07 门73 新出现 ⇒ 棘轮显式收编 · 判据未放宽）",
	{Face: frpFaceReader, Flag: "--limit", Where: "skill/ls"}:   "口径误报：--limit 真读点 = readonly.go:517 listNarrow（共用收窄口），run: 实现件 family_skill.go:315 cmdSkillLs 只是把 inv 交给它；面④ 不跟调用图（同上 · 显式收编）",
	// ── 面⑤ 反读面 · 2026-11-07 显式收编 2 条（与 --state 同因 · ✗ 非误报、冻结不修）──
	// `dev proposal` 族只有一个 usage（只描述 new 支）；list 支的 --state/--grep/--limit 在同一
	// 处理函数 proposalList（family_dev.go:1094）里按取值读、经 readonly.listNarrow 真过滤，
	// 但族用法串没有 list 支形状 ⇒ 面⑤ 判「实现读了、usage 没列」成立。修点 = 给 list 支单立
	// 用法行（族 usage 重构 · 另单），本版按存量冻结，✗ 删行/静默。
	{Face: frpFaceNoUsage, Flag: "--grep", Where: "dev/proposal"}:  "真 usage 缺列（✗ 非误报）：proposalList list 支按取值读 --grep（readonly.go:184 listNarrow 真过滤），dev proposal 的族用法串只描述 new 支、没有 list 支旗标形状；与 --state 同因 ⇒ 本版冻结不修（修点 = 族 usage 补 list 支行 · 另单）",
	{Face: frpFaceNoUsage, Flag: "--limit", Where: "dev/proposal"}: "真 usage 缺列（✗ 非误报）：proposalList list 支按取值读 --limit（readonly.go:517 listNarrow 真过滤），dev proposal 的族用法串只描述 new 支、没有 list 支旗标形状；与 --state 同因 ⇒ 本版冻结不修（修点 = 族 usage 补 list 支行 · 另单）",
}

// ── 面⑤/⑪ 「只报告档」基线（v1.7.0 · GAP-20261029-02）────────────────────────────
//
// 共享派发族（一个 `run:` 处理函数服务多条命令）里，静态切不出分支的命中 **不进 viol**，
// 只在报告里逐条点名 —— 但它们**不是**静默放过：
//
//	· 这张表 = 本轮收窄时的存量基线（键同 frpEXEMPT：面/旗标/命令路径）；
//	· 本树命中 ∉ 本表 ⇒ **仍判红**（新出现的不许借「只报告档」溜走）；
//	· 本表里已不再命中 ⇒ stale 提示（只许下调）。
//
// ★ 与 frpEXEMPT 分开：EXEMPT 是「判据口径误报/冻结存量」（64 条冻结不许涨），这张表是
// 「归属不可精确 ⇒ 降档」的临时档 —— 第二轮把派发切分做深或修 usage 后，应当逐条清空。
var frpReportOnlyEXEMPT = map[frpKey]string{
	{Face: frpFaceNoUsage, Flag: "--only", Where: "build/release"}:             "v1.7.0 收窄派发层归属后新浮出的存量真缺列：cmdBuildPassthrough 同时服务 build/all / build/release，`--only` 只在 all 支有意义而 release 的 usage 未列 ⇒ 第一轮只报告（人拍：新报出的存量先入棘轮 · 第二轮转红）",
	{Face: frpFaceBoolRead, Flag: "--sync-build-info", Where: "build/release"}: "v1.7.0 收窄派发层归属后新浮出的存量真缺列：buildSyncBILevelGuard 读 `--sync-build-info`，release 的 usage 只由 all 支顶账 ⇒ 第一轮只报告（第二轮转红）",
}

// ── 面④/⑤ 存量棘轮（v1.2.0 · 人拍 R2）────────────────────────────────────────
//
// 面④/⑤ 是**逐命令**分家项（键带命令路径）⇒ 与面①②③ 的 (面, 旗标) 键分开处理：
//
//	· 本树现读项**全在冻结表里** ⇒ 绿（并计入「存量豁免」逐条打印 reason）；
//	· 本树现读**多出**一条（冻结表未收）⇒ rc=1 且**逐条点名**；
//	· 冻结表里的行本树**已不再分家** ⇒ 绿（打印「可删该行」提示 · 只许下调）。
//
// ★ 适用判据（✗ 不误报合成夹具 / 别的根）：**本树命令面不小于冻结表锚定的命令数** ⇒ 才启用
//
//	棘轮；否则整表不适用，照面④/⑤ 原「报告档」行为（不判红、不打印存量块）。合成夹具
//	只有两三条命令 ⇒ 恒不适用；真仓（245 条 ≥ 基线锚定的 ~45 条）⇒ 启用；真仓被整批改名
//	（命令数不减）⇒ 仍启用 ⇒ 基线锚点全「已不再分家」＋本树项全「新出现」⇒ 照旧判红点名。
//	★ 已实测的一坑：✗ 别用「命令路径有交集」当适用判据 —— 夹具里的合成命令名（`task/submit`）
//	会与真仓同名 ⇒ 误判适用、夹具当场判红（本单 overlay 亲测撞过，改用命令面规模判据）。
const (
	frpFaceReader  = "④读者面"
	frpFaceNoUsage = "⑤反读面"
	// frpFaceBare —— 面⑧ 裸形态登记面（甲 的镜像 · 布尔旗标漏登记 · v1.3.0）。
	frpFaceBare = "⑧裸形态"
	// frpFaceValue —— 面⑨ 甲（usage 带值位 ⇒ 那枚 case 必须真收值 · v1.4.0）。
	frpFaceValue = "⑨取值未收"
	// frpFaceBareVal —— 面⑨ 乙（usage 只写裸形 ⇒ 那枚 case 不许收值 · v1.4.0）。
	frpFaceBareVal  = "⑨裸形收值"
	frpFaceBoolRead = "⑪布尔反读"
)

// frpIsRatchetFace —— 该面是否棘轮面（面④/⑤ 逐命令项 ＋ 面⑧ 布尔面全局项）。
//
//	★ 面⑧ 也走棘轮：它的冻结行（`--stat`）同样是「存量带 reason 冻表 · 只许下调」，
//	  且**合成夹具 / 别的根**里那枚旗标根本不存在 ⇒ 不该打成「可删该行」（噪声）。
func frpIsRatchetFace(face string) bool {
	return face == frpFaceReader || face == frpFaceNoUsage || face == frpFaceBare
}

// frpRatchetFrozen —— 冻结表里面④/⑤ 的键（按 面·旗标·命令 排序）。
func frpRatchetFrozen() []frpKey {
	keys := make([]frpKey, 0, 66)
	for k := range frpEXEMPT {
		if frpIsRatchetFace(k.Face) {
			keys = append(keys, k)
		}
	}
	frpSortKeys(keys)
	return keys
}

// frpBoolEXEMPT —— 面⑪ 布尔反读面的存量冻结表（棘轮 · 逐条带 reason）。
//
// ★ 首跑为空 = **只报不红**（摸存量）；存量逐条核过后填进来 ⇒ 棘轮生效（新出现即红点名）。
//
//	键与面④/⑤ 同形（Face/Flag/Where），Where = 命令路径（`a/b`）。只许下调。
var frpBoolEXEMPT = map[frpKey]string{
	{Face: frpFaceBoolRead, Flag: "--last-in-cwd", Where: "chat/compact"}:       "本树新增（2026-11-05 chat compact）：布尔读取面，usage 未列 ⇒ 补登记（后续补 usage）",
	{Face: frpFaceBoolRead, Flag: "--last-in-cwd", Where: "chat/compact-log"}:   "本树新增（2026-11-05 chat compact-log）：布尔读取面，usage 未列 ⇒ 补登记（后续补 usage）",
	{Face: frpFaceBoolRead, Flag: "--last-in-cwd", Where: "chat/archive"}:       "存量（v1.6.0 首跑 · main.go case + family_chat.go chatSessionFromInv 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--last-in-cwd", Where: "chat/ask"}:           "存量（v1.6.0 首跑 · family_chat.go cmdChatAsk 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--new", Where: "chat/ask"}:                   "存量（v1.6.0 首跑 · family_chat.go cmdChatAsk 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--last-in-cwd", Where: "chat/compact-reset"}: "存量（v1.6.0 首跑 · family_chat.go chatSessionFromInv 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--last-in-cwd", Where: "chat/model"}:         "存量（v1.6.0 首跑 · family_chat.go chatSessionFromInv 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--last-in-cwd", Where: "chat/pin"}:           "存量（v1.6.0 首跑 · family_chat.go chatSessionFromInv 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--last-in-cwd", Where: "chat/regenerate"}:    "存量（v1.6.0 首跑 · family_chat.go chatSessionFromInv 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--last-in-cwd", Where: "chat/rename"}:        "存量（v1.6.0 首跑 · family_chat.go chatSessionFromInv 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--count", Where: "code/show"}:                "存量（v1.6.0 首跑 · main.go:1749 `--count|--exit-status` + family_code.go cmdCodeShow 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--files-only", Where: "code/show"}:           "存量（v1.6.0 首跑 · family_code.go cmdCodeShow 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--pick", Where: "gate/progress"}:             "存量（v1.6.0 首跑 · main.go:1701 case + family_gate_progress.go:616 `inv.hasFlag(\"--pick\") && !inv.tty` 真读）· 该命令 usage 未列，待补 usage（本单只修判据）",
	{Face: frpFaceBoolRead, Flag: "--progress", Where: "chat"}:                  "真 usage 缺列（✗ 非误报）：main.go:1855 登记成布尔（只置 true、不收值）＋ family_chat.go:883 `inv.hasFlag(\"--progress\")` 真读（GAP-20261026-02 实时进度行）；该命令用法串未列 ⇒ 冻结待补 usage（2026-11-05 门73 面⑪ 现读新出现 ⇒ 棘轮显式收编）",
}

// frpRatchetApplies —— 棘轮适用判据（见上）。
func frpRatchetApplies(nRows int) bool {
	frozen := frpRatchetFrozen()
	n := 0
	seen := map[string]bool{}
	for _, k := range frozen {
		if !seen[k.Where] {
			seen[k.Where] = true
			n++
		}
	}
	return nRows >= n
}

// frpRatchetStat —— 面④/⑤ 棘轮现读（报告面）。
type frpRatchetStat struct {
	On                      bool
	Frozen, Hit, New, Stale int
}

// frpRatchetStatOf —— 由现读三表推出棘轮现读（On= 本次真启用了棘轮）。
func frpRatchetStatOf(viol []frpViol, exemptUsed, stale []frpKey) frpRatchetStat {
	st := frpRatchetStat{}
	for k := range frpEXEMPT {
		if frpIsRatchetFace(k.Face) {
			st.Frozen++
		}
	}
	for _, k := range exemptUsed {
		if frpIsRatchetFace(k.Face) {
			st.Hit++
		}
	}
	for _, v := range viol {
		if frpIsRatchetFace(v.Face) {
			st.New++
		}
	}
	for _, k := range stale {
		if frpIsRatchetFace(k.Face) {
			st.Stale++
		}
	}
	st.On = st.Hit > 0 || st.Stale > 0
	return st
}

// frpKeyLabel —— 报告/机器面里的键标签（面①②③ 无命令格；面④/⑤ 带命令路径）。
func frpKeyLabel(k frpKey) string {
	s := "[" + k.Face + "] " + k.Flag
	if k.Where != "" {
		s += " · zerg " + strings.ReplaceAll(k.Where, "/", " ")
	}
	return s
}

// frpViol —— 一条分家项（py 里是四元组）。
type frpViol struct{ Face, Flag, Where, Why string }

// frpRow —— 命令树一条（py dict 三键 + 面④ `run` + 面⑦ 声明面三键）。
//
// ★ 面⑦（本版新增）要读命令树的**声明面** ⇒ 多带三格：`Machine`（`machine:` 的机器目标名 ·
// 空串 ⇒ 对象不是机器）· `Fields`（有无 `fields:` 声明）· `Danger`（有无 `danger:` 声明）。
// 加这三格**不改** 面①②③④⑤⑥ 的任何读数（它们只用 Path/Usage/Passthrough/Run）。
type frpRow struct {
	Path        string
	Usage       string
	Passthrough bool
	Run         string
	Machine     string
	Fields      bool
	Danger      bool
}

// frpSrc —— 包内一件（名 + 已剥注释正文 + 原件）。
// Body 给「要看字面量」的比对面用（面④ 的整件读取、面⑥ 的命令树/运行期对照）；
// Raw 是盘的逐字原文，只喂给「真函数声明」那把尺子（AST 只吃原件、不吃残件）。
type frpSrc struct{ Name, Body, Raw string }

// frpFuncDecl —— 一件里的一条**真函数声明**（只收顶层函数，方法不收）。
type frpFuncDecl struct {
	Name  string
	Start int // 在 Raw 里的字节偏移（AST 位置，✗ 不是行号）
}

// frpFuncDecls —— 取「真函数声明」表，**用 go/parser 而不是拿正则扫正文**。
// 为什么必须 AST：本包里供自检用的夹具常量（`frpSinkCmd*` 这类 raw string）逐字写着
// `func cmdModelAdd(` 这样的行；正则扫正文会把**字符串字面量里的字**当代码 ⇒ 撞名时
// 「同名取首见（按件名升序）」选中夹具所在的 check_flag_registry_parity.go，把真实现件
// （family_config.go / family_dev_edit.go）挡掉：面④ 对 `zerg model add` 误报 10 条、
// 面⑤ 把 dev/edit 的读者指到夹具上。AST 里字符串就是字面量 ⇒ 夹具不再是函数。
// 只收顶层函数（fd.Recv == nil）—— 与旧 `^func Name(` 正则同集（方法形如 `func (r *T) Name(` 本就不匹配）。
// 解析不了 ⇒ 报错（fail-closed：连声明都取不出就给不出结论，✗ 回落正则把误报放回来）。
func frpFuncDecls(src frpSrc) ([]frpFuncDecl, error) {
	raw := src.Raw
	if raw == "" { // 兼容只填 Body 的旧夹具（自检树里没有 Raw 时按 Body 解）
		raw = src.Body
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, src.Name, raw, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("件 %s 解析失败 ⇒ 判不了（真函数声明面取不到）：%v", src.Name, err)
	}
	var out []frpFuncDecl
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil {
			continue
		}
		out = append(out, frpFuncDecl{Name: fd.Name.Name, Start: fset.Position(fd.Pos()).Offset})
	}
	return out, nil
}

// frpCounts —— `取数：` 行与 json 的 `counts`。
type frpCounts struct {
	Commands    int
	FlagNames   int
	ParseItems  int
	UsageFlags  int
	Passthrough []string
	// 面⑩ 收值/读取面（只报告档 · tri-report）：命中与取数失败都不进退码。
	Sink    []frpSinkHit
	SinkErr string
	// 面⑪ 布尔反读面（棘轮 · 进退码 · v1.6.0）
	Bool        []frpBoolMiss
	BoolErr     string
	BoolRatchet bool
	BoolFrozen  int
	BoolHit     int
	BoolNew     int
	BoolStale   int
	// 面⑤/⑪ 「只报告档」（v1.7.0 · GAP-20261029-02）：逐条点名 · 不进/退码
	ReportOnly          []frpReportLine
	ReportOnlyFrozen    int
	ReportOnlyHit       int
	ReportOnlyStale     int
	ReportOnlyStaleList []frpKey
}

// ── 帮助 / 用法错正文（argparse 逐字）─────────────────────────────────────────────
const frpProgName = "check-flag-registry-parity.py"

const frpUsageBlock = "usage: " + frpProgName + " [-h] [--root ROOT_OPT] [--json]\n" +
	"                                     [--list-rules] [--self-test]\n" +
	"                                     [root]"

const frpHelpText = frpUsageBlock + "\n\n" +
	"门73 旗标两处登记面对拍（只读）\n\n" +
	"positional arguments:\n" +
	"  root             仓根（默认当前目录）\n\n" +
	"optional arguments:\n" +
	"  -h, --help       show this help message and exit\n" +
	"  --root ROOT_OPT  同位置参数（显式档）\n" +
	"  --json           末尾追加机器面一行\n" +
	"  --list-rules     打判据 / 取数口径 / 退码\n" +
	"  --self-test      只跑自检（合成夹具 · 不碰真目标）\n"

// frpUsageErr —— argparse 用法错（stderr）+ rc=2（`unrecognized arguments` 那一档逐字）。
func frpUsageErr(stderr io.Writer, msg string) {
	fmt.Fprintln(stderr, frpUsageBlock)
	fmt.Fprintf(stderr, "%s: error: %s\n", frpProgName, msg)
}

// ── 取数面（与 py 逐函数对齐）────────────────────────────────────────────────────
func frpStripComments(src string) string {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		if k := strings.Index(l, "//"); k >= 0 {
			lines[i] = l[:k]
		}
	}
	return strings.Join(lines, "\n")
}

func frpRead(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// frpPkgSources —— py `pkg_sources()`（按名升序取整包 `.go`、排除 `_test.go`）。
func frpPkgSources(root string) ([]frpSrc, error) {
	d := filepath.Join(root, frpPKGRel)
	fi, err := os.Stat(d)
	if err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("包目录不在盘：%s", frpPKGRel)
	}
	ents, err := os.ReadDir(d)
	if err != nil {
		return nil, fmt.Errorf("包目录不在盘：%s", frpPKGRel)
	}
	var out []frpSrc
	for _, e := range ents {
		n := e.Name()
		if strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			raw := frpRead(filepath.Join(d, n))
			out = append(out, frpSrc{Name: n, Body: frpStripComments(raw), Raw: raw})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("包目录下零个 .go 源件：%s", frpPKGRel)
	}
	return out, nil
}

// frpUniq —— py `list(dict.fromkeys(...))`（保持首见序去重）。
func frpUniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// frpParseFaces —— py `parse_faces()`（→ V / D / rows / consts）。
func frpParseFaces(root string) ([]string, map[string]bool, []frpRow, map[string]string, error) {
	srcs, err := frpPkgSources(root)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	mainSrc, ok := "", false
	for _, s := range srcs {
		if s.Name == "main.go" {
			mainSrc, ok = s.Body, true
		}
	}
	if !ok {
		return nil, nil, nil, nil, fmt.Errorf("命令树真源不在盘：%s", frpMainRel)
	}

	// 面② 名字表
	i := strings.Index(mainSrc, frpVFSig)
	if i < 0 {
		return nil, nil, nil, nil, fmt.Errorf("`%s` 找不到（名字表取数面变了 ⇒ 不给结论）", frpVFSig)
	}
	jr := strings.Index(mainSrc[i:], frpVFEnd)
	if jr < 0 {
		return nil, nil, nil, nil, fmt.Errorf("`%s` 找不到（名字表取数面变了 ⇒ 不给结论）", frpVFSig)
	}
	j := i + jr
	V := frpUniq(frpFlagRE.FindAllString(mainSrc[i:j], -1))

	// 面③ 解析面
	if !strings.Contains(mainSrc, frpParseSign) {
		return nil, nil, nil, nil, fmt.Errorf("`%s` 找不到（解析面取数面变了 ⇒ 不给结论）", frpParseSign)
	}
	p := strings.Index(mainSrc, frpParseSign)
	segEnd := len(mainSrc)
	if i > p {
		segEnd = i
	}
	seg := mainSrc[p:segEnd]
	D := map[string]bool{}
	for _, m := range frpCaseRE.FindAllStringSubmatch(seg, -1) {
		D[m[1]] = true
	}
	for _, m := range frpCaseLitRE.FindAllStringSubmatch(seg, -1) {
		D[m[1]] = true
	}
	for _, m := range frpPrefixRE.FindAllStringSubmatch(seg, -1) {
		D[m[1]] = true
	}
	// ★ v1.3.0：`case a == "--x" || a == "--y":` 这类**并列 case** 上面三枚正则都读不到
	//   （第一条要求 case 子句只有一枚、且锚 `case a == "…"`；后两条不认 `||`）⇒ 解析面少记
	//   `--tracked`/`--others`/`--staged`/`--diff`/`--utf8`/`--pick`/`--exit-status`/
	//   `--count`/`--files-only`/`--ignore-case`（main.go:1607/1612/1633/1794 实读）——
	//   这些旗标派发层**真收**（实跑 rc=0），门却说没上户口 ⇒ 面⑧ 会假红。按 case 行补全。
	//   ★ 口径不变：仍只认 `case` 子句里的 `a == "…"` 全等比较（✗ 不扫 if / ✗ 前缀匹配）。
	for _, line := range strings.Split(seg, "\n") {
		t := strings.TrimLeft(line, " 	")
		if !strings.HasPrefix(t, "case ") {
			continue
		}
		for _, m := range frpEqLitRE.FindAllStringSubmatch(t, -1) {
			D[m[1]] = true
		}
	}

	// 面① 用法串（命令树逐条）★ 拆件后读合成真源（表在 cmdtable_*.go）
	// ★ 取数面**自证**（共用件 `cmdtree_sources.go` · 2026-10-27 统一）：读面为空 / 装配面残缺 /
	//   自树时静态条数 ≠ 运行时 `len(commands)` ⇒ 不给结论（rc=2 且点名理由）。✗ 本门不自己判取数面。
	if why := ctwVerifyReadFace(root); why != "" {
		return nil, nil, nil, nil, fmt.Errorf("命令树取数面自证不过：%s", why)
	}
	treeSrc, treeErr := readCmdTreeSynth(root)
	if treeErr != nil {
		return nil, nil, nil, nil, fmt.Errorf("命令树合成真源拿不到（表在 cmdtable_*.go）：%v", treeErr)
	}
	if !strings.Contains(treeSrc, frpTreeSign) {
		return nil, nil, nil, nil, fmt.Errorf("命令树 `%s` 找不到（用法串取数面变了 ⇒ 不给结论）", frpTreeSign)
	}
	t0 := strings.Index(treeSrc, frpTreeSign)
	t1 := len(treeSrc)
	tree := treeSrc[t0:t1]

	consts := map[string]string{}
	for _, s := range srcs {
		for _, m := range frpConstRE.FindAllStringSubmatch(s.Body, -1) {
			if _, dup := consts[m[1]]; !dup {
				consts[m[1]] = m[2]
			}
		}
	}

	var rows []frpRow
	for _, block := range frpTreeSplitRE.Split(tree, -1) {
		mp := frpPathRE.FindStringSubmatch(block)
		if mp == nil {
			continue
		}
		var parts []string
		for _, q := range frpQuotedRE.FindAllStringSubmatch(mp[1], -1) {
			parts = append(parts, q[1])
		}
		path := strings.Join(parts, "/")
		mu := frpUsageRE.FindStringSubmatch(block)
		if mu == nil {
			continue
		}
		raw := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(mu[1]), ","))
		usage := ""
		if strings.HasPrefix(raw, "\"") {
			if lit := frpUsageLitRE.FindStringSubmatch(raw); lit != nil {
				usage = lit[1]
			}
		} else {
			key := ""
			if f := strings.Fields(raw); len(f) > 0 {
				key = strings.Trim(f[0], ",")
			}
			usage = consts[key]
		}
		run := ""
		if mr := frpRunRE.FindStringSubmatch(block); mr != nil {
			run = mr[1]
		}
		rows = append(rows, frpRow{Path: path, Usage: usage,
			Passthrough: strings.Contains(block, "passthrough: true"), Run: run,
			Machine: frpMachineOf(block), Fields: frpHasFieldsDecl(block), Danger: frpHasDangerDecl(block)})
	}
	if len(rows) == 0 {
		return nil, nil, nil, nil, fmt.Errorf("命令树解析出 0 条命令（解析不出 = 判不了，不给结论）")
	}
	if len(V) == 0 {
		return nil, nil, nil, nil, fmt.Errorf("面② 名字表解析出 0 项（空转 = 假绿，不给结论）")
	}
	return V, D, rows, consts, nil
}

// ── 面⑦ 声明面取数（命令树三键 · 只读块内文本）─────────────────────────────────────

// frpMachineOf —— 命令树一条的 `machine:` 机器目标名（空串 ⇒ 对象**不是**机器）。
//
//	`machine:` 两形态：标识符（`machineNodeName` / `machineHostName` / `machineGatewayHost`）
//	或字符串字面量（空串 ⇒ 未声明）。取不到 / 空串 ⇒ 回空串（= 不判本命令的机器面）。
func frpMachineOf(block string) string {
	m := frpMachineRE.FindStringSubmatch(block)
	if m == nil {
		return ""
	}
	v := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(m[1]), ","))
	if v == "" || v == "nil" {
		return ""
	}
	if strings.HasPrefix(v, "\"") {
		if lit := frpUsageLitRE.FindStringSubmatch(v); lit != nil {
			return lit[1]
		}
		return ""
	}
	return v
}

// frpHasFieldsDecl —— 命令树一条有没有 `fields:` 声明（**有字段表** ⇒ `main.go` 收 `--json`）。
func frpHasFieldsDecl(block string) bool {
	m := frpFieldsDeclRE.FindStringSubmatch(block)
	if m == nil {
		return false
	}
	v := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(m[1]), ","))
	return v != "" && v != "nil"
}

// frpHasDangerDecl —— 命令树一条有没有 `danger:` 声明（危险档 ⇒ 认 `--dry-run` / `--yes` / `--confirm`）。
func frpHasDangerDecl(block string) bool {
	return frpDangerDeclRE.MatchString(block)
}

// frpValueForm —— py `value_form()`。
func frpValueForm(usage string, pos int) bool {
	if pos >= len(usage) {
		return false
	}
	c := usage[pos]
	if c == '=' || c == ':' {
		return true
	}
	t := strings.TrimLeft(usage[pos:], " \t\n\v\f\r\u00a0")
	if t == "" {
		return false
	}
	r := []rune(t)[0]
	if strings.ContainsRune(frpBareSep, r) {
		return false
	}
	if strings.HasPrefix(t, "--") {
		return false
	}
	return true
}

// ── 面⑨ 取值收值面（usage 带值位 ⇒ 解析面必须真收值 · v1.4.0）──────────────────────────
//
// 见件头 v1.4.0 段。取数面与面③ **不同**：面③ 只捞旗标名（`map[string]bool`），
// 本面还要捞**那枚 case 的分支体**（「收不收值」只写在体里）。
var (
	// KEY_WRITE_RE —— 分支体里**按字面键**写值：`kvSet("--x", …)` / `setValueFlag("--x", …)`。
	// 这是「键 ≠ 旗标名」的取值臂（`-A`/`-B`/`-C` 写 `--after`/`--before`）的落表路径。
	frpKeyWriteRE = regexp.MustCompile(`(?:kvSet|setValueFlag)\(\s*"(--[A-Za-z0-9-]+)"`)
	// INV_WRITE_RE —— 分支体里往 `inv` 槽位写（赋值 / append）。
	frpInvWriteRE = regexp.MustCompile(`inv\.[A-Za-z][A-Za-z0-9_]*\s*[-+*/]?=|append\(inv\.`)
	// TAKE_VAL_RE —— 分支体里「真从 argv 掏值」的证据：下一个 token（`args[i]`）· `--k=v` 取尾
	// （`strings.TrimPrefix` / `strings.Cut(a, "=")`）· 字段切分（`splitFields`）。
	frpTakeValRE = regexp.MustCompile(`args\[i\]|strings\.Cut\(a, "="\)|strings\.TrimPrefix\(|splitFields\(`)
)

// frpValueSlot —— 面⑨ 的「值位」判定（★ 与 `frpValueForm` **分开**：那个面还供给 甲/⑧/丙，
// 动它 = 动既有判据强度）。
//
// 只认「后面真跟一个值位」的形态：
//
//	`=` / `:` 紧贴        —— `--k=v`
//	`<…>`                 —— `--direct <host:port>` / `--node <机>`（本单主病的形态）
//	占位 token            —— ASCII 起头（`N` / `host:port` / `go|rust`）
//	单枚 CJK 占位         —— `[--model 名]`
//
// **✗ 不认**：`[` / `（` / 反引号 / `|` / `]` 等分界之后的内容，以及**连写 CJK**（usage 里的
// 散文句，如 `--dry-run 那一态不需要它`）——后者不是值位，是本判定要挡的假阳。
func frpValueSlot(usage string, pos int) bool {
	if pos >= len(usage) {
		return false
	}
	if c := usage[pos]; c == '=' || c == ':' {
		return true
	}
	t := strings.TrimLeft(usage[pos:], " 	\n\v\f\r\u00a0")
	if t == "" || strings.HasPrefix(t, "--") {
		return false
	}
	if strings.HasPrefix(t, "<") {
		return true
	}
	r := []rune(t)
	if frpIsCJK(r[0]) {
		// 单枚 CJK 占位（`名`）才算值位；连写 CJK（≥2）= 散文句 ⇒ 不是值位。
		return len(r) > 1 && !frpIsCJK(r[1])
	}
	c := r[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
}

// frpIsCJK —— CJK 统一表意字（面⑨ 用来分「占位」与「散文」）。
func frpIsCJK(r rune) bool {
	return (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0xF900 && r <= 0xFAFF)
}

// frpCaseLineFlags —— 一枚 `case` 行登记的旗标（逐字精确：`a == "--x"` 全等 / `case "--x", "…"` /
// `strings.HasPrefix(a, "--x="`）。★ 与面③ 同一批正则（口径一致），但**只喂 case 行**。
func frpCaseLineFlags(t string) []string {
	var out []string
	for _, m := range frpEqLitRE.FindAllStringSubmatch(t, -1) {
		out = append(out, m[1])
	}
	for _, m := range frpCaseLitRE.FindAllStringSubmatch(t, -1) {
		out = append(out, m[1])
	}
	for _, m := range frpPrefixRE.FindAllStringSubmatch(t, -1) {
		out = append(out, m[1])
	}
	return frpUniq(out)
}

// frpParseArms —— 解析面「case 分支面」：旗标 → 该 case 的**分支体**（可多枚：裸形臂 ＋ `=` 臂）。
//
//	byFlag —— case 行**点名**的旗标 ⇒ 分支体（`case a == "--x"` / `case "--x", …` /
//	          `strings.HasPrefix(a, "--x=")`）；
//	byKey  —— 分支体里**按字面键写值**的旗标 ⇒ 分支体（`-A/-B/-C` 写 `--after`/`--before` 那一类，
//	          case 行上没有它们的名字）；
//	shared —— `case valueFlagName(a) != "":` 共用收值臂的体（名字表成员统一走它）。
//
// ★ 分支体的切法：外层 `case` / `default:` 在本件里一律**两枚制表符**缩进（内层 `switch` 的
// case 是三枚 ⇒ 不会被当成分支起点）；分支体 = 其后所有空行 / 三枚以上缩进的行。
func frpParseArms(seg string) (byFlag map[string][]string, byKey map[string][]string, shared string) {
	byFlag = map[string][]string{}
	byKey = map[string][]string{}
	var cur []string
	var body []string
	inArm, sharedArm := false, false
	flush := func() {
		if inArm {
			t := strings.Join(body, "\n")
			if sharedArm && shared == "" {
				shared = t
			}
			for _, f := range cur {
				byFlag[f] = append(byFlag[f], t)
			}
			for _, m := range frpKeyWriteRE.FindAllStringSubmatch(t, -1) {
				byKey[m[1]] = append(byKey[m[1]], t)
			}
		}
		cur, body, inArm, sharedArm = nil, nil, false, false
	}
	for _, ln := range strings.Split(seg, "\n") {
		t := strings.TrimLeft(ln, " 	")
		ind := ln[:len(ln)-len(t)]
		if ind == "		" && (strings.HasPrefix(t, "case ") || strings.HasPrefix(t, "default:")) {
			flush()
			if strings.HasPrefix(t, "case ") {
				inArm = true
				cur = frpCaseLineFlags(t)
				sharedArm = strings.Contains(t, `valueFlagName(a) != ""`)
			}
			continue
		}
		if inArm {
			if strings.TrimSpace(ln) == "" || strings.HasPrefix(ind, "			") {
				body = append(body, ln)
				continue
			}
			flush()
		}
	}
	flush()
	return byFlag, byKey, shared
}

// frpArmTakesValue —— 这枚分支体**真收值**吗（两件同时成立才算）：
//
//	① 从 argv 真掏值（`args[i]` / `--k=v` 取尾 / `splitFields`）；
//	② 把值落进某个槽（`kvSet` / `setValueFlag` / `inv.<field> =` / `append(inv.…)`）。
//
// ★ 只置布尔的两档（`inv.kvSet(a, "true")` / `inv.direct = true`）⇒ ① 不成立 ⇒ **不算收值**
// —— 这正是本面要抓的「静默吞值」。★ 反向（只有 ① 没有 ②）也不算：读了不用等于没收。
func frpArmTakesValue(body string) bool {
	if !frpTakeValRE.MatchString(body) {
		return false
	}
	return strings.Contains(body, "kvSet(") || strings.Contains(body, "setValueFlag(") || frpInvWriteRE.MatchString(body)
}

// frpFlagConsumes —— 该旗标的解析面**收值**吗（按 case 行点名 ∪ 按字面键写值，**全等**查表）。
// ★ ✗ 子串/前缀匹配：`--direct` 与 `--directx` 是两个键。
func frpFlagConsumes(byFlag, byKey map[string][]string, f string) bool {
	for _, b := range byFlag[f] {
		if frpArmTakesValue(b) {
			return true
		}
	}
	for _, b := range byKey[f] {
		if frpArmTakesValue(b) {
			return true
		}
	}
	return false
}

// frpValueFace —— 面⑨ 取值收值面（进退码 · 零豁免）。
//
// 甲：usage 带值位（`frpValueSlot`）的旗标 ⇒ 解析面必须真收值，否则判红点名
//
//	（「给的值没人读」＝ 静默吞值：`--direct <host:port>` 就是这一档）。
//
// 乙：usage 只按裸形出现的旗标 ⇒ 解析面只能置布尔，否则判红（「收值」会把后面的位置参数吞掉）。
func frpValueFace(root string) ([]frpViol, error) {
	V, D, rows, _, err := frpParseFaces(root)
	if err != nil {
		return nil, err
	}
	srcs, err := frpPkgSources(root)
	if err != nil {
		return nil, err
	}
	mainSrc := ""
	for _, s := range srcs {
		if s.Name == "main.go" {
			mainSrc = s.Body
		}
	}
	if mainSrc == "" {
		return nil, fmt.Errorf("命令树真源不在盘：%s", frpMainRel)
	}
	p := strings.Index(mainSrc, frpParseSign)
	if p < 0 {
		return nil, fmt.Errorf("`%s` 找不到（解析面取数面变了 ⇒ 不给结论）", frpParseSign)
	}
	end := len(mainSrc)
	if j := strings.Index(mainSrc, frpVFSig); j > p {
		end = j
	}
	byFlag, byKey, sharedBody := frpParseArms(mainSrc[p:end])
	// ★ 取数面自证（✗ 不许回 0 项假绿）：一枚 case 分支体都没解析出来 ⇒ 判不了（rc=2）。
	if len(byFlag) == 0 {
		return nil, fmt.Errorf("解析面 `case` 分支体取数面为空（%s 里一枚分支体都没解析出来 —— 缩进/形状变了？）⇒ 判不了、不给结论", frpParseSign)
	}

	knownV := map[string]bool{}
	for _, f := range V {
		knownV[f] = true
	}
	anyUse := map[string]map[string]bool{}
	valUse := map[string]map[string]bool{}
	slotUse := map[string]map[string]bool{}
	for _, r := range rows {
		if r.Passthrough {
			continue // 与甲/⑧ 同口径：旗标逐字交被包脚本
		}
		for _, loc := range frpFlagRE.FindAllStringSubmatchIndex(r.Usage, -1) {
			f := r.Usage[loc[2]:loc[3]]
			if anyUse[f] == nil {
				anyUse[f] = map[string]bool{}
			}
			anyUse[f][r.Path] = true
			if frpValueForm(r.Usage, loc[3]) {
				if valUse[f] == nil {
					valUse[f] = map[string]bool{}
				}
				valUse[f][r.Path] = true
			}
			if frpValueSlot(r.Usage, loc[3]) {
				if slotUse[f] == nil {
					slotUse[f] = map[string]bool{}
				}
				slotUse[f][r.Path] = true
			}
		}
	}

	flags := make([]string, 0, len(anyUse))
	for f := range anyUse {
		flags = append(flags, f)
	}
	sort.Strings(flags)

	var out []frpViol
	for _, f := range flags {
		paths := make([]string, 0, len(anyUse[f]))
		for p := range anyUse[f] {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		where := "zerg " + strings.ReplaceAll(paths[0], "/", " ")

		if len(slotUse[f]) > 0 {
			// 甲 取值未收
			if knownV[f] {
				// 名字表成员：由共用收值臂统一收值 ⇒ 核「臂在」＋「臂若真写 inv 槽则必须真收值」。
				// （合成桩夹具的共用臂体不碰 `inv.` ⇒ 不判，免得自检夹具被这一面误伤。）
				if sharedBody == "" {
					out = append(out, frpViol{frpFaceValue, "（valueFlagName 共用收值臂）", "（全表）",
						"名字表成员恒按取值收，而解析面**没有** `case valueFlagName(a) != \"\"` 共用收值臂 ⇒ 全部名字表旗标都给不出值"})
				} else if strings.Contains(sharedBody, "inv.") && !frpArmTakesValue(sharedBody) {
					out = append(out, frpViol{frpFaceValue, "（valueFlagName 共用收值臂）", "（全表）",
						"共用收值臂在、但体里**没从 argv 取真值**（只置布尔 / 只写常量）⇒ 名字表旗标全部静默收空"})
				}
				continue
			}
			if !D[f] {
				continue // 连 case 都没有 ⇒ 归面甲「缺一处」点名（本面不重复）
			}
			if frpFlagConsumes(byFlag, byKey, f) {
				continue
			}
			out = append(out, frpViol{frpFaceValue, f, where,
				"用法串写着**取值形态**（值位 `<…>` / `=` / `:` / 占位），而解析面的那枚 case **不收值**（只置布尔 / 只写 \"true\"）⇒ 用户给的值没人读（落进位置槽或被整枚拒收）＝ **静默吞值**（甲 只判登记不判收值 ⇒ 这是第三处盲区）"})
			continue
		}
		if len(valUse[f]) > 0 {
			continue // 有取值形态但值位判定不认（散文句 / 括号分组）⇒ 本面不判（宁缺不误报，见 frpValueSlot）
		}
		if knownV[f] {
			continue // 名字表成员恒按取值收 ⇒ 裸形那一档归面⑧/丙
		}
		if !D[f] {
			continue // 未登记 ⇒ 面⑧ 点名
		}
		if frpFlagConsumes(byFlag, byKey, f) {
			out = append(out, frpViol{frpFaceBareVal, f, where,
				"用法串**只按裸形**写着它（布尔档），而解析面的那枚 case **按取值收** ⇒ 真给 `--x <值>` 时后面的 token 会被当成它的值吞掉（位置参数静默丢失）"})
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Face != out[b].Face {
			return out[a].Face < out[b].Face
		}
		if out[a].Flag != out[b].Flag {
			return out[a].Flag < out[b].Flag
		}
		return out[a].Where < out[b].Where
	})
	return out, nil
}

// ── 面⑩ 收值/读取面（AST · 只报告档 tri-report · v1.5.0）──────────────────────────────
// 面①–③ 只问「旗标有没有登记」；本面问「登记之后值落在哪一格、有没有人按那一格读」。
//
//	J1  值落错格   = 解析面把值写进 inv.<field>，读者却按 inv.kv["--x"] 取（静默空串）。
//	J1′ 有兜底     = 同一函数里另有一处 inv.<field> 读 ⇒ 只报告、不进阻断（存量待定）。
//	J3  布尔死登记 = 裸布尔旗标只置 "true"、全树零读者 ⇒ 收了也白收（J3? = 包内有变量形态读法）。
//	J4  读不到的旗标 = 读者按字面读了一枚解析面（valueFlagName ∪ parseInvocation case）不认的名字。
//
// ★ 只报告档（tri-report）：命中只进报告面 / json（frpCounts.Sink），✗ 不进 viol、✗ 不改退码。
// ★ 零新依赖：go/ast + go/parser + go/token + strconv（标准库）。
const (
	frpSinkJ1  = "面⑩J1-值落错格"
	frpSinkJ1F = "面⑩J1′-有兜底（只报告）"
	frpSinkJ3  = "面⑩J3-布尔死登记"
	frpSinkJ3U = "面⑩J3?-布尔待定"
	frpSinkJ4  = "面⑩J4-读不到的旗标"
)

// frpSinkHit —— 一条命中（Rule 决定四档；File:Line + Fn 给出落点）。
type frpSinkHit struct {
	Rule string
	Flag string
	File string
	Line int
	Fn   string
	Why  string
}

type frpSinkProd struct {
	Field string
	KV    bool
	Bare  bool
	File  string
	Line  int
}

type frpSinkRead struct {
	Kind string // kv / presence / field
	Flag string
	File string
	Line int
	Fn   string
}

// frpSinkFace —— 面⑩ 取数 + 判据（只读；不碰盘上任何件）。
func frpSinkFace(root string) ([]frpSinkHit, error) {
	dir := filepath.Join(root, frpPKGRel)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("面⑩ 包目录不在盘：%s", frpPKGRel)
	}
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
		return strings.HasSuffix(fi.Name(), ".go") && !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		return nil, fmt.Errorf("面⑩ AST 解析失败：%v", err)
	}
	pkg := pkgs["main"]
	if pkg == nil {
		if len(pkgs) != 1 {
			return nil, fmt.Errorf("面⑩ 包名不唯一（%d 个）⇒ 判不了", len(pkgs))
		}
		for _, p := range pkgs {
			pkg = p
		}
	}
	if pkg == nil {
		return nil, fmt.Errorf("面⑩ 包里零个可解析 .go 件：%s", frpPKGRel)
	}
	pos := func(n ast.Node) (string, int) {
		p := fset.Position(n.Pos())
		return filepath.Base(p.Filename), p.Line
	}

	// ── 0. 全包函数（按文件名升序，结果可复现）──
	type frpSinkFn struct {
		name string
		file string
		body *ast.BlockStmt
	}
	var funcs []frpSinkFn
	var fnames []string
	for n := range pkg.Files {
		fnames = append(fnames, n)
	}
	sort.Strings(fnames)
	for _, n := range fnames {
		f := pkg.Files[n]
		base := filepath.Base(fset.Position(f.Pos()).Filename)
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				funcs = append(funcs, frpSinkFn{fd.Name.Name, base, fd.Body})
			}
		}
	}
	findFn := func(name string) *frpSinkFn {
		for i := range funcs {
			if funcs[i].name == name {
				return &funcs[i]
			}
		}
		return nil
	}

	// ── 1. 解析面：valueFlagName ∪ parseInvocation case → 生产者（kv / 字段 / 裸）──
	prods := map[string]*frpSinkProd{}
	parseFace := map[string]bool{}
	fieldOfFlag := map[string]string{}
	if vf := findFn("valueFlagName"); vf != nil {
		ast.Inspect(vf.body, func(n ast.Node) bool {
			if bl, ok := n.(*ast.BasicLit); ok && bl.Kind == token.STRING {
				if s, err := strconv.Unquote(bl.Value); err == nil && strings.HasPrefix(s, "--") {
					parseFace[s] = true
				}
			}
			return true
		})
	}
	if sv := findFn("setValueFlag"); sv != nil {
		var cur []string
		ast.Inspect(sv.body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CaseClause:
				cur = nil
				for _, e := range x.List {
					if bl, ok := e.(*ast.BasicLit); ok && bl.Kind == token.STRING {
						if s, err := strconv.Unquote(bl.Value); err == nil {
							cur = append(cur, s)
						}
					}
				}
			case *ast.AssignStmt:
				if len(x.Lhs) == 1 {
					if se, ok := x.Lhs[0].(*ast.SelectorExpr); ok {
						if id, ok := se.X.(*ast.Ident); ok && id.Name == "inv" {
							for _, f := range cur {
								fieldOfFlag[f] = se.Sel.Name
							}
						}
					}
				}
			}
			return true
		})
	}
	if pf := findFn("parseInvocation"); pf != nil {
		ast.Inspect(pf.body, func(n ast.Node) bool {
			cc, ok := n.(*ast.CaseClause)
			if !ok {
				return true
			}
			callsVal, kv, setValVar := false, false, false
			setValLit := map[string]bool{}
			field := ""
			for _, st := range cc.Body {
				ast.Inspect(st, func(m ast.Node) bool {
					switch y := m.(type) {
					case *ast.CallExpr:
						if se, ok := y.Fun.(*ast.SelectorExpr); ok {
							if se.Sel.Name == "kvSet" {
								kv = true
							}
							if se.Sel.Name == "setValueFlag" && len(y.Args) > 0 {
								switch a0 := y.Args[0].(type) {
								case *ast.Ident:
									if a0.Name == "a" {
										setValVar = true
									}
								case *ast.BasicLit:
									if v, e := strconv.Unquote(a0.Value); e == nil {
										setValLit[v] = true
									}
								}
							}
						}
						if id, ok := y.Fun.(*ast.Ident); ok {
							switch id.Name {
							case "kvSet":
								kv = true
							case "setValueFlag":
								if len(y.Args) > 0 {
									if a0, ok := y.Args[0].(*ast.BasicLit); ok {
										if v, e := strconv.Unquote(a0.Value); e == nil {
											setValLit[v] = true
										}
									}
								}
							}
						}
					case *ast.IndexExpr:
						if se, ok := y.X.(*ast.Ident); ok && se.Name == "args" {
							callsVal = true
						}
					case *ast.AssignStmt:
						if len(y.Lhs) == 1 {
							if se, ok := y.Lhs[0].(*ast.SelectorExpr); ok {
								if id, ok := se.X.(*ast.Ident); ok && id.Name == "inv" {
									field = se.Sel.Name
									for _, r := range y.Rhs {
										ast.Inspect(r, func(q ast.Node) bool {
											if ix, ok := q.(*ast.IndexExpr); ok {
												if id2, ok := ix.X.(*ast.Ident); ok && id2.Name == "args" {
													callsVal = true
												}
											}
											return true
										})
									}
								}
							}
						}
					}
					return true
				})
			}
			var flags []string
			for _, e := range cc.List {
				ast.Inspect(e, func(m ast.Node) bool {
					if bl, ok := m.(*ast.BasicLit); ok && bl.Kind == token.STRING {
						if s, err := strconv.Unquote(bl.Value); err == nil && strings.HasPrefix(s, "--") && !strings.HasSuffix(s, "=") {
							flags = append(flags, strings.TrimSuffix(s, "="))
						}
					}
					return true
				})
			}
			if len(flags) == 0 {
				return true
			}
			fl, ln := pos(cc)
			for _, f := range flags {
				parseFace[f] = true
				p := prods[f]
				if p == nil {
					p = &frpSinkProd{}
				}
				if kv {
					p.KV = true
				}
				if field != "" {
					p.Field = field
					p.KV = false // 专用字段赋值优先（--direct 这类「bool 位 + 真值」两写，下面 setValueFlag 再补 kv）
				}
				if setValVar || setValLit[f] {
					if fd, ok := fieldOfFlag[f]; ok {
						p.Field = fd
					} else {
						p.KV = true
					}
				}
				if !callsVal && kv {
					p.Bare = true
				}
				p.File, p.Line = fl, ln
				prods[f] = p
			}
			return true
		})
	}
	// 名字表成员走共用收值臂（case valueFlagName(a) != ""）：有专用字段 ⇒ 落 inv.<field>，否则落 kv。
	for f := range parseFace {
		if _, ok := prods[f]; ok {
			continue
		}
		if fd, ok := fieldOfFlag[f]; ok {
			prods[f] = &frpSinkProd{Field: fd, File: "main.go:setValueFlag"}
		} else {
			prods[f] = &frpSinkProd{KV: true, File: "main.go:parseInvocation(共用臂)"}
		}
	}

	// ── 2. 读者面（解析器与读法助手自身不算）──
	var readers []frpSinkRead
	varForm := false
	fieldToFlags := map[string][]string{}
	for f, fd := range fieldOfFlag {
		fieldToFlags[fd] = append(fieldToFlags[fd], f)
	}
	for _, fr := range funcs {
		switch fr.name {
		case "parseInvocation", "valueFlagName", "flagVal", "flagVals", "hasFlag", "flagGiven", "kvSet", "setValueFlag":
			continue
		}
		fname, fbody := fr.name, fr.body
		ast.Inspect(fbody, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if se, ok := x.Fun.(*ast.SelectorExpr); ok {
					kind := ""
					switch se.Sel.Name {
					case "flagVal", "flagVals":
						kind = "kv"
					case "hasFlag", "flagGiven":
						kind = "presence"
					}
					if kind != "" && len(x.Args) > 0 {
						if bl, ok := x.Args[0].(*ast.BasicLit); ok && bl.Kind == token.STRING {
							if s, err := strconv.Unquote(bl.Value); err == nil && strings.HasPrefix(s, "--") {
								fl, ln := pos(x)
								readers = append(readers, frpSinkRead{kind, s, fl, ln, fname})
							}
						} else {
							varForm = true
						}
					}
				}
			case *ast.IndexExpr:
				// inv.kv["--x"] / inv.kv[name]
				if se, ok := x.X.(*ast.SelectorExpr); ok && se.Sel.Name == "kv" {
					if bl, ok := x.Index.(*ast.BasicLit); ok && bl.Kind == token.STRING {
						if s, err := strconv.Unquote(bl.Value); err == nil && strings.HasPrefix(s, "--") {
							fl, ln := pos(x)
							readers = append(readers, frpSinkRead{"kv", s, fl, ln, fname})
						}
					} else {
						varForm = true
					}
				}
			case *ast.SelectorExpr:
				// inv.<field>（与原型同口径：不排除赋值左侧）
				if id, ok := x.X.(*ast.Ident); ok && id.Name == "inv" {
					if flags, ok := fieldToFlags[x.Sel.Name]; ok {
						fl, ln := pos(x)
						for _, fl2 := range flags {
							readers = append(readers, frpSinkRead{"field", fl2, fl, ln, fname})
						}
					}
				}
			}
			return true
		})
	}
	seen := map[string]bool{}
	var uniq []frpSinkRead
	for _, r := range readers {
		k := fmt.Sprintf("%s|%s|%s|%d", r.Kind, r.Flag, r.File, r.Line)
		if seen[k] {
			continue
		}
		seen[k] = true
		uniq = append(uniq, r)
	}
	readers = uniq

	// ── 3. 三判据 ──
	var hits []frpSinkHit
	// J1：生产者只落字段，读者却走 kv，且同函数无字段兜底。
	for f, p := range prods {
		if p.Field == "" || p.KV {
			continue
		}
		for _, r := range readers {
			if r.Flag != f || r.Kind != "kv" {
				continue
			}
			fallback := false
			for _, r2 := range readers {
				if r2.Fn == r.Fn && r2.Kind == "field" && r2.Flag == f {
					fallback = true
				}
			}
			rule := frpSinkJ1
			if fallback {
				rule = frpSinkJ1F
			}
			where := p.File
			if p.Line > 0 {
				where = fmt.Sprintf("%s:%d", p.File, p.Line)
			}
			hits = append(hits, frpSinkHit{rule, f, r.File, r.Line, r.Fn,
				fmt.Sprintf("解析面把它写进 inv.%s（%s），这里却按 inv.kv[%q] 取", p.Field, where, f)})
		}
	}
	// J3：只置布尔且全包零读者。
	for f, p := range prods {
		if !p.Bare || p.Field != "" {
			continue
		}
		n := 0
		for _, r := range readers {
			if r.Flag == f {
				n++
			}
		}
		if n == 0 {
			rule := frpSinkJ3
			why := "只 kvSet(F,\"true\")，全包无字面读者"
			if varForm {
				rule = frpSinkJ3U
				why += "；但包内存在「旗标名走变量」的读法（inv.kv[f] / hasFlag(name)）⇒ 不能断言真死"
			}
			hits = append(hits, frpSinkHit{rule, f, p.File, p.Line, "parseInvocation", why})
		}
	}
	// J4：读者读了一枚不在解析面的旗标。
	for _, r := range readers {
		if !parseFace[r.Flag] {
			hits = append(hits, frpSinkHit{frpSinkJ4, r.Flag, r.File, r.Line, r.Fn,
				"实现按 " + r.Kind + " 读它，但 valueFlagName ∪ parseInvocation 里没有这枚名字"})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Rule != hits[j].Rule {
			return hits[i].Rule < hits[j].Rule
		}
		if hits[i].Flag != hits[j].Flag {
			return hits[i].Flag < hits[j].Flag
		}
		if hits[i].File != hits[j].File {
			return hits[i].File < hits[j].File
		}
		return hits[i].Line < hits[j].Line
	})
	return hits, nil
}

// ── 面④ 读者面（按命令 · 缺口账 `GAP-20260927-325`）──────────────────────────────────
// 「某命令 usage 串里的旗标 ⇒ 该命令的实现件必读」—— 按命令判（全局「零读者」是错的判据）。
// 「实现件」= 定义该命令 `run:` 处理函数的包内 `.go` 件（先剥注释）。
// 「读了」= 字面 `"--F"` 出现在实现件正文里，或 `--F → inv.<field>` 且实现件出现 `inv.<field>`。
// ★ 首版 = 报告档（逐条列出 · 不进退码）。
type frpNoReader struct{ Path, Flag, Impl string }

// frpGlobalOpts —— 由解析器/派发层代表**所有**命令消费的全局选项（面④ 不计 · 与 py 同名同集）。
var frpGlobalOpts = map[string]bool{"--json": true, "--dry-run": true, "--yes": true, "--confirm": true, "--help": true, "--timeout": true}

// frpGlobalOpts 的上表之外，`--timeout` 也是**全局派发层**消费的（`main.go` run() 里
// `inv.hasFlag(wallclockFlag)` ⇒ parseWallclock ⇒ wallclockGuard），任何声明它的命令都由
// 那一层上钟，处理函数**不需要**也不应该再读一遍。2026-10-19 起 `chat ask` / `chat send`
// 的 usage 正式列出它（缺口：能力早就有、帮助面没写 ⇒ 调用方不知道有这个口子，只能干等着被
// 服务端墙钟砍）。⇒ 准入表，否则面④ 会把「派发层统一消费」误判成「本命令缺读者」。

// frpFlagField —— 旗标 → 结构体字段（读面经 `inv.<field>` 而不写字面时的替代口径 · 与 py 同表）。
var frpFlagField = map[string]string{
	"--resume": "resume", "--declared": "declared", "--verified": "verified",
	"--last": "last", "--list": "list", "--all": "all", "--fast": "fast", "--full": "full",
	"--to": "to", "--reset": "reset", "--gate": "stageGate",
	"--model": "modelWant", "--slice-id": "sliceID", "--depends-on": "dependsOn",
	"--acceptance": "acceptanceDeclared", "--desc": "desc", "--priority": "priority",
	"--accept": "acceptWant", "--node": "nodes", "--context": "contextWant",
	"--schema": "schemaWant", "--wait": "wait", "--no-wait": "noWait", "--follow": "follow",
	"--quick": "quick", "--self-test": "selfTest", "--direct": "direct", "--ttl": "ttl",
	"--reload": "reload", "--force": "force", "--idempotency-key": "idemKey",
	"--manifest-only": "manifestOnly", "--plain": "plain",
	"--deep": "deep", "--for-human": "forHuman", "--for-model": "forModel",
	"--strict": "strict", "--wide": "wide",
}

func frpReaderFace(root string) ([]frpNoReader, error) {
	srcs, err := frpPkgSources(root)
	if err != nil {
		return nil, err
	}
	funcFile := map[string]string{}
	for _, s := range srcs {
		decls, derr := frpFuncDecls(s)
		if derr != nil {
			return nil, derr
		}
		for _, d := range decls {
			if _, dup := funcFile[d.Name]; !dup {
				funcFile[d.Name] = s.Name
			}
		}
	}
	_, _, rows, _, err := frpParseFaces(root)
	if err != nil {
		return nil, err
	}
	out := []frpNoReader{}
	for _, r := range rows {
		if r.Passthrough {
			continue
		}
		impl := funcFile[r.Run]
		body := ""
		if impl != "" {
			for _, s := range srcs {
				if s.Name == impl {
					body = s.Body
				}
			}
		}
		flags := frpUniq(frpFlagRE.FindAllString(r.Usage, -1))
		sort.Strings(flags)
		for _, f := range flags {
			if frpGlobalOpts[f] {
				continue
			}
			if strings.Contains(body, "\""+f+"\"") {
				continue
			}
			if fld, ok := frpFlagField[f]; ok && regexp.MustCompile(`inv\.`+regexp.QuoteMeta(fld)+`\b`).MatchString(body) {
				continue
			}
			tag := impl
			if tag == "" {
				tag = "（取不到实现件）"
			}
			out = append(out, frpNoReader{Path: r.Path, Flag: f, Impl: tag})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Flag != out[j].Flag {
			return out[i].Flag < out[j].Flag
		}
		return out[i].Impl < out[j].Impl
	})
	return out, nil
}

// ── 面⑤ 反读面（按命令 · 缺口账 `GAP-20261005-15`）────────────────────────────────
// 与面④ 同一条判据的另一向：「某命令实现按**取值**读了（`inv.flagVal`）某旗标 ⇒ 该命令的 usage
// 串必列它」（面④ = 「usage 有 ⇒ 实现必读」）。三处收窄（与 py `no_usage_face` 逐行同源）：
// 可达函数闭包 / 取值读 / 拒执守卫（同函数里 `flagVals`/`hasFlag` 存在性检查）与别处已列 不计。
// ★ 首版 = 报告档（不进退码）。缺口 `GAP-20261005-15`：`gap add` 读 `--state` 而用法串不列它。
//
// ★ v1.7.0（GAP-20261029-02）：按**命令**算闭包（frpRevScope）。共享 run: 派发函数切得出分支 ⇒
// 精确归属；切不出 ⇒ Soft=true（只报告档 · 逐条点名 · 基线 frpReportOnlyEXEMPT 棘轮）。
type frpNoUsage struct {
	Path, Flag, Fn, Impl string
	Soft                 bool   // 共享派发族且分支切不出 ⇒ 只报告档（✗ 不进/退码）
	Arm                  string // 切到的派发臂（诊断用）
	Cover                int    // 派发层公共读点覆盖的同族命令数（聚合后 · GAP-20261029-02）
}

// frpReportLine —— 只报告档的一条点名（面 / 命令 / 旗标 / 读者函数 / 降档理由）。
type frpReportLine struct {
	Face, Path, Flag, Fn, Impl, Note string
}

var (
	// py `GREV_RDV_RE`
	frpRevValRE = regexp.MustCompile(`inv\.flagVal\(\s*"(--[A-Za-z0-9-]+)"`)
	// py `GREV_RDP_RE`
	frpRevPresRE = regexp.MustCompile(`inv\.(?:flagVals|hasFlag)\(\s*"(--[A-Za-z0-9-]+)"`)
	// py `GREV_CALL_RE`
	frpRevCallRE = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
)

// frpRevFuncBodies —— py `rev_func_bodies()`（函数名 → (件名, 函数体)；同名取首见 · 按件名升序）。
// 边界从 AST 的**真函数声明**取（夹具常量里的 `func cmdX(` 不算），正文仍取原件切片再剥注释
// ⇒ 函数体里的字符串字面量（`inv.flagVal("--x")`）一字不动，面⑤ 的读数口径不变。
func frpRevFuncBodies(srcs []frpSrc) (map[string][2]string, error) {
	out := map[string][2]string{}
	for _, s := range srcs {
		decls, err := frpFuncDecls(s)
		if err != nil {
			return nil, err
		}
		for i, d := range decls {
			a := d.Start
			b := len(s.Raw)
			if i+1 < len(decls) {
				b = decls[i+1].Start
			}
			if _, dup := out[d.Name]; !dup {
				out[d.Name] = [2]string{s.Name, frpStripComments(s.Raw[a:b])}
			}
		}
	}
	return out, nil
}

// frpUnregPresenceReads —— 面⑧ 的**读者侧**取数（GAP-20261029-01）：实现按存在性读
// （`inv.hasFlag` / `inv.flagVals`）的旗标字面，但解析面（名字表 ∪ 专用 case）不认的
// ⇒ 登记真源漏了一枚布尔档（真给就退 2「未知旗标」）。逐旗标按首见（件名/函数名升序）去重。
//
// 为什么 usage 侧不够：面⑧ 的旗标集来自**用法串**。布尔档若在 usage 里没列（如 `--pick`），
// 把它从登记真源删掉后 ⑧ 一无所见；而面⑪ 的布尔登记表又与解析面**同源**（登记没了 ⇒ 表里
// 也没了）⇒ 两面一起失明 ⇒ rc=0。读者面是唯一还看得到那枚旗标的取数面。
// ★ 与面⑩ J4 的分工：J4 是**只报告档**且把按 kv 取值读也收进来；本条只收存在性读、**进退码**。
func frpUnregPresenceReads(root string, known map[string]bool) ([]frpViol, error) {
	hits, err := frpSinkFace(root)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []frpViol
	for _, h := range hits {
		// 只收**存在性**读的 J4（`Why` 由面⑩ 同一处生成：`实现按 <Kind> 读它，…`）。
		// 按 kv 取值读的 J4 是另一档（如 --approval）：留在只报告档，不在本条进退码。
		if h.Rule != frpSinkJ4 || !strings.HasPrefix(h.Why, "实现按 presence 读它") {
			continue
		}
		if known[h.Flag] || seen[h.Flag] {
			continue
		}
		seen[h.Flag] = true
		out = append(out, frpViol{frpFaceBare, h.Flag,
			fmt.Sprintf("（读者面 · %s:%d · %s）", h.File, h.Line, h.Fn),
			"实现按**存在性**读（`inv.hasFlag` / `inv.flagVals`），解析面（名字表 ∪ 专用 case）不认 ⇒ " +
				"登记真源漏了一枚布尔旗标：真给就退 2「未知旗标」（usage 未列它时面⑧ 的用法串侧看不见 · " +
				"面⑪ 的布尔登记表与解析面同源 ⇒ 一起失明）"})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Flag < out[b].Flag })
	return out, nil
}

// frpRevReach —— py `rev_reach()`（从 run 出发、在本包内的可达函数闭包 · 含 run 自己）。
func frpRevReach(bodies map[string][2]string, run string) map[string]bool {
	seen := map[string]bool{}
	stack := []string{run}
	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[f] {
			continue
		}
		ent, ok := bodies[f]
		if !ok {
			continue
		}
		seen[f] = true
		for _, c := range frpRevCallRE.FindAllStringSubmatch(ent[1], -1) {
			if _, ok2 := bodies[c[1]]; ok2 && !seen[c[1]] {
				stack = append(stack, c[1])
			}
		}
	}
	return seen
}

// ── 派发层切分（v1.7.0 · GAP-20261029-02）────────────────────────────────────────
//
// 病灶：`run:` 处理函数**共用**时（一个 Run 服务多条命令 —— 实测 `cmdGate` 8 条 ·
// `cmdGuarded` 8 条 · `cmdCocoonEgg` 6 条），`frpRevReach(bodies, r.Run)` 从 Run 出发
// 把**整族**的分支体都算进每条命令的可达闭包：
//
//	· 甲支读的旗标 ⇒ 记到乙/丙/丁头上（usage 没列 ⇒ 全族重复点名 = 误报）；
//	· 反过来 `documented` 又把同族每条的 usage 并进来 ⇒ **乙支真缺列被甲支的 usage 咽掉**
//	  （应报未报 —— 反例：`--zz-b` 只在 find 支读、只有 results 的 usage 列它 ⇒ rc=0）。
//
// 收窄：派发函数体里第一个 `switch` 的**字面 case 臂**就是分支边界；命令 path 的某一段与
// 臂名逐字相等 ⇒ 该命令只走那一臂。闭包 = 「switch 前的公共前导 ∪ 本臂 ∪ default 臂 ∪
// switch 之后的收尾」再传递展开。切不出来（无 switch / 无字面臂 / 命中 0 臂或多臂）
// ⇒ 退回全族闭包，但**打 unprecise 标**：面⑤/⑪ 的命中降「只报告档」并逐条点名（frpReportOnlyEXEMPT
// 棘轮：新出现的仍判红），✗ 不许静默。

// frpScope —— 按**命令**（不是按 run）算出的可达闭包。
type frpScope struct {
	Fn      map[string]string // 函数名 → 该命令视角下的函数体（Run 体已按臂裁过）
	Precise bool              // false = 共享派发切不出（只有全族闭包 ⇒ 命中降只报告档）
	Arm     string            // 切到的臂名（"" = 未切）
}

// frpSharedRuns —— 一个 run: 处理函数服务于几条命令（>1 ⇒ 共享派发族）。
func frpSharedRuns(rows []frpRow) map[string]int {
	m := map[string]int{}
	for _, r := range rows {
		if r.Run != "" {
			m[r.Run]++
		}
	}
	return m
}

// frpSwitchBlock —— 函数体里第一个 `switch` 的块边界（`{` 与配对的 `}` 下标）。
func frpSwitchBlock(body string) (open, close int, ok bool) {
	i := strings.Index(body, "switch ")
	if i < 0 {
		return 0, 0, false
	}
	j := strings.IndexByte(body[i:], '{')
	if j < 0 {
		return 0, 0, false
	}
	j += i
	depth := 0
	for k := j; k < len(body); k++ {
		switch body[k] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return j, k, true
			}
		}
	}
	return 0, 0, false
}

// frpDispatchArms —— 把一个 switch 块切成「臂名 → 臂体」。只认**块顶层**（缩进 = switch
// 缩进 + 1 个 tab）的 `case "lit":` / `case "a", "b":` / `default:`；嵌套 switch 的 case
// 缩进更深 ⇒ 不误切。✗ 前缀/宽松匹配（臂名逐字比）。
func frpDispatchArms(body string) (arms map[string]string, def, pro, post string, ok bool) {
	open, close, ok2 := frpSwitchBlock(body)
	if !ok2 {
		return nil, "", "", "", false
	}
	block := body[open+1 : close]
	// 臂缩进 = **第一个** case/default 标签的缩进（函数体可能被整体去缩进，不能按 switch 的缩进硬推）。
	// 嵌套 switch 的 case 缩进更深 ⇒ 不会被误收。
	armPrefix := ""
	for _, ln := range strings.Split(block, "\n") {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "case ") || strings.HasPrefix(t, "default:") {
			n := 0
			for n < len(ln) && ln[n] == '\t' {
				n++
			}
			armPrefix = ln[:n]
			break
		}
	}
	if armPrefix == "" {
		return nil, "", "", "", false
	}
	type lab struct {
		at, end int
		keys    []string
		isDef   bool
	}
	var labs []lab
	off := 0
	for _, ln := range strings.Split(block, "\n") {
		start := off
		off += len(ln) + 1
		if !strings.HasPrefix(ln, armPrefix) || strings.HasPrefix(ln, armPrefix+"	") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(ln, armPrefix))
		isDef := rest == "default:"
		if !isDef && !strings.HasPrefix(rest, "case ") {
			continue
		}
		ci := strings.Index(ln, ":")
		if ci < 0 {
			continue
		}
		l := lab{at: start, end: start + ci + 1, isDef: isDef}
		if !isDef {
			for _, m := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(rest, -1) {
				l.keys = append(l.keys, m[1])
			}
		}
		labs = append(labs, l)
	}
	if len(labs) == 0 {
		return nil, "", "", "", false
	}
	arms = map[string]string{}
	for i, l := range labs {
		end := len(block)
		if i+1 < len(labs) {
			end = labs[i+1].at
		}
		text := block[l.end:end]
		if l.isDef {
			def = text
			continue
		}
		for _, k := range l.keys {
			arms[k] = text
		}
	}
	return arms, def, body[:open], body[close+1:], len(arms) > 0
}

// frpSplitDispatch —— 按命令 path 逐层切派发：每层只认**恰好一段**与字面臂逐字相等，
// 切完从该段之后再往下切（`gate/baseline/show` = 外层 baseline 臂 + 内层 show 臂）。
// 返回「切出来的 arm 路径」与「按臂裁过的函数体」。
func frpSplitDispatch(body, path string) (armPath, trimmed string, ok bool) {
	segs := strings.Split(path, "/")
	text := body
	var keys []string
	lo := 0
	for lo < len(segs) {
		arms, def, pro, post, okd := frpDispatchArms(text)
		if !okd {
			break
		}
		// 同一层命中多段 ⇒ 取**最左**（path 自左向右逐级下发：`gate/baseline/show` 的外层是
		// baseline、内层才是 show；`gate/show` 的外层直接是 show）。
		idx := -1
		for i := lo; i < len(segs); i++ {
			if _, hit := arms[segs[i]]; hit {
				idx = i
				break
			}
		}
		if idx < 0 {
			break
		}
		keys = append(keys, segs[idx])
		text = pro + arms[segs[idx]] + def + post
		lo = idx + 1
	}
	if len(keys) == 0 {
		return "", "", false
	}
	return strings.Join(keys, "/"), text, true
}

// frpRevScope —— 按命令取可达闭包：共享 Run 走派发切分；单命令 Run 与旧口径**逐字一致**。
func frpRevScope(bodies map[string][2]string, run, path string, shared bool) frpScope {
	out := frpScope{Fn: map[string]string{}, Precise: true}
	for f := range frpRevReach(bodies, run) {
		out.Fn[f] = bodies[f][1]
	}
	if !shared {
		return out
	}
	ent, ok := bodies[run]
	if !ok {
		out.Precise = false
		return out
	}
	armKey, trimmed, ok2 := frpSplitDispatch(ent[1], path)
	if !ok2 {
		out.Precise = false // 切不出 ⇒ 全族闭包 + 只报告档（✗ 静默）
		return out
	}
	nb := make(map[string][2]string, len(bodies))
	for k, v := range bodies {
		nb[k] = v
	}
	nb[run] = [2]string{ent[0], trimmed}
	res := frpScope{Fn: map[string]string{}, Precise: true, Arm: armKey}
	for f := range frpRevReach(nb, run) {
		res.Fn[f] = bodies[f][1]
	}
	res.Fn[run] = trimmed
	return res
}

// frpNoUsageFace —— py `no_usage_face()`（面⑤ 反读面 · 报告档 · 不进退码）。
func frpNoUsageFace(root string) ([]frpNoUsage, error) {
	srcs, err := frpPkgSources(root)
	if err != nil {
		return nil, err
	}
	bodies, err := frpRevFuncBodies(srcs)
	if err != nil {
		return nil, err
	}
	_, _, rows, _, err := frpParseFaces(root)
	if err != nil {
		return nil, err
	}
	shared := frpSharedRuns(rows)
	// ★ v1.8.1（GAP-20261029-02）：族内已列集合 —— 共享 run: 的**派发层公共读点**归属不可精确，
	//   族内任一条命令的 usage 列出即算已列（✗ 再摊给其余命令）。
	familyDoc := map[string]map[string]bool{}
	for _, r := range rows {
		if r.Run == "" || r.Passthrough {
			continue
		}
		if familyDoc[r.Run] == nil {
			familyDoc[r.Run] = map[string]bool{}
		}
		for _, f := range frpFlagRE.FindAllString(r.Usage, -1) {
			familyDoc[r.Run][f] = true
		}
	}
	// ★ v1.8.1（GAP-20261029-02）：派发层**公共区**/臂区的按函数分账 —— 共享 run: 处理函数在
	//   switch 臂之外（前导 ∪ default ∪ 收尾）的读点，每条走这函数的命令都会执行 ⇒ 归属不可精确。
	flagsOf := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, x := range frpRevValRE.FindAllStringSubmatch(s, -1) {
			m[x[1]] = true
		}
		return m
	}
	fnCommon, fnArm := map[string]map[string]bool{}, map[string]map[string]bool{}
	for fn, b := range bodies {
		if shared[fn] < 2 {
			continue
		}
		arms, def, pro, post, okd := frpDispatchArms(b[1])
		if !okd {
			fnCommon[fn], fnArm[fn] = flagsOf(b[1]), map[string]bool{}
			continue
		}
		var sb strings.Builder
		for _, t := range arms {
			sb.WriteString(t)
		}
		fnCommon[fn], fnArm[fn] = flagsOf(pro+def+post), flagsOf(sb.String())
	}
	agg := map[string]*frpNoUsage{}
	aggPaths := map[string]map[string]bool{}
	out := []frpNoUsage{}
	for _, r := range rows {
		if r.Passthrough || r.Run == "" {
			continue
		}
		isShared := shared[r.Run] > 1
		sc := frpRevScope(bodies, r.Run, r.Path, isShared)
		documented := map[string]bool{}
		for _, f := range frpFlagRE.FindAllString(r.Usage, -1) {
			documented[f] = true
		}
		// ★ 收窄（v1.7.0）：同族**同一条 run:** 的命令不再互相顶账（那正是「派发层摊给全族」）；
		//   只有 r 的实现真调到**别人**的 run: 处理函数（委派）时，才认别人的 usage。
		for _, o := range rows {
			if o.Run == "" || o.Run == r.Run || o.Usage == "" {
				continue
			}
			if _, ok := sc.Fn[o.Run]; !ok {
				continue
			}
			for _, f := range frpFlagRE.FindAllString(o.Usage, -1) {
				documented[f] = true
			}
		}
		names := make([]string, 0, len(sc.Fn))
		for f := range sc.Fn {
			names = append(names, f)
		}
		sort.Strings(names)
		for _, f := range names {
			body := sc.Fn[f]
			present := map[string]bool{}
			for _, m := range frpRevPresRE.FindAllStringSubmatch(body, -1) {
				present[m[1]] = true
			}
			gs := map[string]bool{}
			for _, m := range frpRevValRE.FindAllStringSubmatch(body, -1) {
				gs[m[1]] = true
			}
			glist := make([]string, 0, len(gs))
			for g := range gs {
				glist = append(glist, g)
			}
			sort.Strings(glist)
			for _, g := range glist {
				if frpGlobalOpts[g] || present[g] || documented[g] {
					continue
				}
				// ★ v1.8.1（GAP-20261029-02）：**派发层公共读点**（该函数在 switch 臂之外、又是
				//   共享 run: 处理函数 ⇒ 每条命令都执行它）⇒ 归属不可精确，✗ 摊给单条命令。
				soft := fnCommon[f][g] && !fnArm[f][g]
				if soft {
					// ★ v1.8.1（GAP-20261029-02）：共享 run: 且切不出分支 ⇒ 整段体是**派发层公共读点**
					//   （每条命令都执行它）⇒ 归属不可精确：族内任一条已列即算已列；否则按
					//   （run: 函数, 旗标）聚合**一次**只报告档 ⇒ 治「12 条无关族命令被连带判红」。
					if familyDoc[r.Run][g] {
						continue
					}
					k := f + "\x00" + g
					if agg[k] == nil {
						agg[k] = &frpNoUsage{Path: r.Path, Flag: g, Fn: f,
							Impl: bodies[f][0], Soft: true, Arm: sc.Arm, Cover: shared[f]}
						aggPaths[k] = map[string]bool{}
					}
					aggPaths[k][r.Path] = true
					continue
				}
				out = append(out, frpNoUsage{Path: r.Path, Flag: g, Fn: f,
					Impl: bodies[f][0], Arm: sc.Arm})
			}
		}
	}
	// 聚合件按（run: 函数, 旗标）落一条 · 代表路径取字典序最小（确定性点名）
	aggKeys := make([]string, 0, len(agg))
	for k := range agg {
		aggKeys = append(aggKeys, k)
	}
	sort.Strings(aggKeys)
	for _, k := range aggKeys {
		e := agg[k]
		for p := range aggPaths[k] {
			if p < e.Path {
				e.Path = p
			}
		}
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Flag != out[j].Flag {
			return out[i].Flag < out[j].Flag
		}
		if out[i].Fn != out[j].Fn {
			return out[i].Fn < out[j].Fn
		}
		return out[i].Impl < out[j].Impl
	})
	return out, nil
}

// ── 面⑪ 布尔反读面（按命令 · 棘轮 · 进退码 · v1.6.0）──────────────────────────────
//
// 面⑤（frpNoUsageFace）只收 `inv.flagVal("--x")`（**取值**读）。实现里 `inv.hasFlag("--x")` /
// `inv.flagVals("--x")`（**布尔/存在性**读）在同一循环里被算成 `present`，却只用于**抑制**面⑤
// 报红（「拒执守卫不计」）—— 从没有一个面把它翻过来判：
//
//	「解析面登记成布尔 + 该命令实现真按布尔读了 ⇒ 该命令 usage 必列它」
//
// ⇒ v1.5.0 实测盲区：解析面加 `case a == "--zz-bool-y": inv.kvSet("--zz-bool-y", "true")`、
// 实现件 `inv.hasFlag("--zz-bool-y")`、usage 一字不提 ⇒ 门 rc=0（反例读数见交付）。
//
// 取数口径（逐字精确 · ✗ 前缀/子串/白名单）：
//
//	· 布尔登记表 = 解析面 case 点名的旗标 ∉ valueFlagName（名字表成员走共用收值臂 ⇒ 取值档）
//	  **且**该旗标的分支体 `frpArmTakesValue` 为假（只置布尔）；
//	· 读法 = `inv.hasFlag("--x")` / `inv.flagVals("--x")`（与面⑤ `present` 同源）；
//	· 已列 = 该命令 usage ∪ 同一可达闭包里别的命令 usage（与面⑤ 同规）；全局选项不计。
//
// ★ 棘轮：**首跑只报不红**（frpBoolEXEMPT 为空 ⇒ 只列清单 · ✗ 不进 viol）；存量摸清后逐条带
//
//	reason 冻进 frpBoolEXEMPT ⇒ 棘轮生效（新出现即红且点名 · 删即 stale 提示 · 只许下调）。
//
// ★ 读不到布尔登记表（解析面 0 项 / 无一枚布尔档 / 取数面拿不到）⇒ 不给结论（rc=8）。
type frpBoolMiss struct {
	Path, Flag, Fn, Impl string
}

var frpErrBoolRegistry = errors.New("布尔登记表读不到")

// frpBoolRegistry —— 解析面里的「布尔档」旗标集（登记面真源 · ✗ 硬编码清单）。
func frpBoolRegistry(root string) (map[string]bool, error) {
	srcs, err := frpPkgSources(root)
	if err != nil {
		return nil, fmt.Errorf("%w：%v", frpErrBoolRegistry, err)
	}
	V, D, rows, _, err := frpParseFaces(root)
	if err != nil {
		return nil, fmt.Errorf("%w：%v", frpErrBoolRegistry, err)
	}
	_ = rows
	if len(D) == 0 {
		return nil, fmt.Errorf("%w：解析面（parseInvocation 专用 case）解析出 0 项", frpErrBoolRegistry)
	}
	mainSrc := ""
	for _, s := range srcs {
		if s.Name == "main.go" {
			mainSrc = s.Body
		}
	}
	i := strings.Index(mainSrc, frpParseSign)
	if i < 0 {
		return nil, fmt.Errorf("%w：`%s` 找不到", frpErrBoolRegistry, frpParseSign)
	}
	segEnd := len(mainSrc)
	if k := strings.Index(mainSrc, frpVFSig); k > i {
		segEnd = k
	}
	byFlag, byKey, _ := frpParseArms(mainSrc[i:segEnd])
	inNameTable := map[string]bool{}
	for _, f := range V {
		inNameTable[f] = true
	}
	isBool := map[string]bool{}
	for f := range D {
		if inNameTable[f] || frpFlagConsumes(byFlag, byKey, f) {
			continue
		}
		isBool[f] = true
	}
	if len(isBool) == 0 {
		return nil, fmt.Errorf("%w：解析面无一枚布尔档旗标（空转 = 假绿 · 不给结论）", frpErrBoolRegistry)
	}
	return isBool, nil
}

func frpBoolUsageFace(root string) ([]frpBoolMiss, error) {
	srcs, err := frpPkgSources(root)
	if err != nil {
		return nil, fmt.Errorf("%w：%v", frpErrBoolRegistry, err)
	}
	bodies, err := frpRevFuncBodies(srcs)
	if err != nil {
		return nil, fmt.Errorf("%w：%v", frpErrBoolRegistry, err)
	}
	isBool, err := frpBoolRegistry(root)
	if err != nil {
		return nil, err
	}
	_, _, rows, _, err := frpParseFaces(root)
	if err != nil {
		return nil, fmt.Errorf("%w：%v", frpErrBoolRegistry, err)
	}
	out := []frpBoolMiss{}
	seenKey := map[string]bool{}
	shared := frpSharedRuns(rows)
	for _, r := range rows {
		if r.Passthrough || r.Run == "" {
			continue
		}
		isShared := shared[r.Run] > 1
		sc := frpRevScope(bodies, r.Run, r.Path, isShared)
		// ★ 归属收敛（✗ 让通用助手函数把读者面摊到所有命令上）：只认与 run: 处理函数
		//   同在**一件**里的可达函数（`run` / `guard` 这类跨件通用名会污染归属，实测 177→11）。
		// ★ v1.7.0：按命令的派发臂裁过再收件（同族兄弟支不再互相顶账）。
		if own, ok := bodies[r.Run]; ok {
			for fn := range sc.Fn {
				if b, ok2 := bodies[fn]; ok2 && b[0] != own[0] {
					delete(sc.Fn, fn)
				}
			}
		}
		documented := map[string]bool{}
		for _, f := range frpFlagRE.FindAllString(r.Usage, -1) {
			documented[f] = true
		}
		for _, o := range rows {
			if o.Run == "" || o.Run == r.Run || o.Usage == "" {
				continue
			}
			if _, ok := sc.Fn[o.Run]; !ok {
				continue
			}
			for _, f := range frpFlagRE.FindAllString(o.Usage, -1) {
				documented[f] = true
			}
		}
		names := make([]string, 0, len(sc.Fn))
		for f := range sc.Fn {
			names = append(names, f)
		}
		sort.Strings(names)
		for _, f := range names {
			body := sc.Fn[f]
			for _, m := range frpRevPresRE.FindAllStringSubmatch(body, -1) {
				g := m[1]
				if frpGlobalOpts[g] || documented[g] || !isBool[g] {
					continue
				}
				k := r.Path + "\x00" + g
				if seenKey[k] {
					continue
				}
				seenKey[k] = true
				out = append(out, frpBoolMiss{r.Path, g, f, bodies[f][0]})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Flag != out[j].Flag {
			return out[i].Flag < out[j].Flag
		}
		if out[i].Fn != out[j].Fn {
			return out[i].Fn < out[j].Fn
		}
		return out[i].Impl < out[j].Impl
	})
	return out, nil
}

// ── 面⑥ 运行期用法行面（按命令 · 缺口账 `GAP-20260928-183`）────────────────────────
// 面① 只扫命令树 usage（`main.go` 的 `usage:`）；命令族件里打到 stderr 的**运行期用法行**
// （`用法：zerg <命令> …`）不在任何面内 ⇒ 「同一枚旗标命令树列了、运行期用法行漏列（或反之）」
// 这类**文案漂移**判不了红（motivating：`gap plan` 命令树列 `--unit`/`--allow-drifted`、
// 运行期用法行两枚都漏，当时靠人手补第二处才发现）。本面把那条对拍补上（与 py `rt_usage_lines`
// / `runtime_usage_face` 逐行同源）：
//
//	· 取数 = 包内全部 `.go`（剥注释）里 `用法：` + `zerg` 起的字面（**相邻字符串先并**）；
//	· 对拍 = 按 `zerg` 之后的小写命令词解出命令路径，去面① 命令树找**同名命令**（精确），
//	  与该命令用法串旗标集**双向**比（全局选项不计）；差集非空 ⇒ 逐条列；
//	· 命令词在命令树里没有同名命令 ⇒ 本面**不判**，单列「未对上」一栏。
//
// ★ 首版 = **报告档**（逐条列出 · **不进退码**）—— 与面④/⑤ 同档。
// ★★ 自指：本件落在被扫面内（`core/cmd/zerg/*.go`）⇒ 本正则的**源码用 `\u` 转义写**，
//
//	免得本面把自己这枚 `用法：` + `zerg` 字面当成一条运行期用法行（自指污染）。
type frpRtDrift struct {
	Command     string
	TreeOnly    []string
	RuntimeOnly []string
}

var (
	// py `RT_USAGE_RE` = 用法：zerg((?:[^"\\]|\\.)*)  —— 源码用 `\u` 转义（见上「自指」）。
	frpRTUsageRE = regexp.MustCompile("\u7528\u6cd5\uff1azerg((?:[^\"\\\\]|\\\\.)*)")
	// py `RT_JOIN_RE` = "\s*\+\s*"（并相邻字符串字面）
	frpRTJoinRE = regexp.MustCompile(`"\s*\+\s*"`)
	// py `RT_TOK_RE` = ^\s*([a-z][a-z0-9-]*(?:\s+[a-z][a-z0-9-]*)*)
	frpRTTokRE = regexp.MustCompile(`^\s*([a-z][a-z0-9-]*(?:\s+[a-z][a-z0-9-]*)*)`)
)

// frpRuntimeUsageFace —— py `runtime_usage_face()`（→ drift / unmatched · 报告档 · 不进退码）。
func frpRuntimeUsageFace(root string) ([]frpRtDrift, []string, error) {
	srcs, err := frpPkgSources(root)
	if err != nil {
		return nil, nil, err
	}
	_, _, rows, _, err := frpParseFaces(root)
	if err != nil {
		return nil, nil, err
	}
	agg := map[string]map[string]bool{}
	for _, s := range srcs {
		body := frpRTJoinRE.ReplaceAllString(s.Body, "")
		for _, m := range frpRTUsageRE.FindAllStringSubmatch(body, -1) {
			mt := frpRTTokRE.FindStringSubmatch(m[1])
			if mt == nil {
				continue
			}
			tok := strings.Join(strings.Fields(mt[1]), "/")
			if agg[tok] == nil {
				agg[tok] = map[string]bool{}
			}
			for _, f := range frpFlagRE.FindAllString(m[1], -1) {
				if !frpGlobalOpts[f] {
					agg[tok][f] = true
				}
			}
		}
	}
	toks := make([]string, 0, len(agg))
	for t := range agg {
		toks = append(toks, t)
	}
	sort.Strings(toks)
	drift := []frpRtDrift{}
	unmatched := []string{}
	for _, tok := range toks {
		var rowsHere []frpRow
		for _, r := range rows {
			if r.Path == tok {
				rowsHere = append(rowsHere, r)
			}
		}
		if len(rowsHere) == 0 {
			unmatched = append(unmatched, tok)
			continue
		}
		tf := map[string]bool{}
		for _, r := range rowsHere {
			for _, f := range frpFlagRE.FindAllString(r.Usage, -1) {
				if !frpGlobalOpts[f] {
					tf[f] = true
				}
			}
		}
		rt := agg[tok]
		var to, ro []string
		for f := range tf {
			if !rt[f] {
				to = append(to, f)
			}
		}
		for f := range rt {
			if !tf[f] {
				ro = append(ro, f)
			}
		}
		sort.Strings(to)
		sort.Strings(ro)
		if len(to) > 0 || len(ro) > 0 {
			drift = append(drift, frpRtDrift{tok, to, ro})
		}
	}
	return drift, unmatched, nil
}

// ── 面⑦ 声明面 ⇔ 用法串（按命令 · **进退码** · **零豁免**）────────────────────────────
//
// 口径（任务单-一条链三段 · 波1 片2 · 本单**不入账**）：把命令树当**单一真源**，断言「该命令
// **声明面**（`machine:` / `fields:` / `danger:`）里由实现**证明了的**消费旗标 ⇔ 该命令用法串
// 的旗标」。只认能拿实现取证的三条（✗ 不凭猜）：
//
//	甲1 `machine:` 非空 ⇒ `remote.go:enforceNodeRules` 在**执行之前**判对象级作用域：
//	    真跑（非 `--dry-run`）无目标（既无位置参数机器名、又无 `--node`）⇒ rc=2
//	    ⇒ **该命令用法串必列 `--node`**。免判档：用法串已给位置参数机器名
//	    （`<机器名>` / `<主机名>`；`--confirm=<…>` 括号里的名字**不算**位置参数口）。
//	    ★ 这就是「`zerg build all --only cli` 必带 `--node` 而用法串未列」那一类。
//	甲2 `fields:` 非空 ⇒ `main.go` 的 `--json` 收口判词（有字段表就收 / 没有就拒 2）
//	    ⇒ **用法串必列 `--json`**。
//	甲3 `danger:` 非空 ⇒ 危险档三态（`--dry-run` 出计划件 / 真跑要 `--yes`＋`--confirm`）
//	    ⇒ **用法串必列 `--dry-run` 或 `--yes`**（二选一即达）。
//
// 乙（反向）＝ 面甲同一条判据（用法串取值形态的旗标 ∉ 解析面）⇒ 不在本面重复点名。
// ★ 零豁免表（✗ 不放宽）：真漂逐条报红 ⇒ rc=1（照任务单「若真有漂就如实报」）。
func frpDeclFace(root string) ([]frpViol, error) {
	_, _, rows, _, err := frpParseFaces(root)
	if err != nil {
		return nil, err
	}
	var out []frpViol
	for _, r := range rows {
		if r.Passthrough {
			continue
		}
		where := "zerg " + strings.ReplaceAll(r.Path, "/", " ")
		if r.Machine != "" {
			noConfirm := frpConfirmValRE.ReplaceAllString(r.Usage, "")
			if !frpPosMachineRE.MatchString(noConfirm) && !strings.Contains(r.Usage, "--node") {
				out = append(out, frpViol{"声明未列", "--node", where,
					"命令树 `machine:` 声明本命令的对象是某台**机**（`remote.go` 的 `enforceNodeRules` 真跑无目标 ⇒ rc=2）⇒ 用法串必列 `--node <机>`（或给出位置参数机器名）"})
			}
		}
		if r.Fields && !strings.Contains(r.Usage, "--json") {
			out = append(out, frpViol{"声明未列", "--json", where,
				"命令树 `fields:` 非空（`--json` 取得到字段表）⇒ 用法串必列 `--json <字段>`"})
		}
		if r.Danger && !strings.Contains(r.Usage, "--dry-run") && !strings.Contains(r.Usage, "--yes") {
			out = append(out, frpViol{"声明未列", "--dry-run|--yes", where,
				"命令树 `danger:` 非空（危险档三态：`--dry-run` 出计划件 / 真跑要 `--yes`＋`--confirm`）⇒ 用法串必列 `--dry-run` 或 `--yes`"})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Where != out[j].Where {
			return out[i].Where < out[j].Where
		}
		return out[i].Flag < out[j].Flag
	})
	return out, nil
}

// frpCompute —— py `compute()`。
func frpCompute(root string) ([]frpViol, []frpKey, []frpKey, []frpKey, frpCounts, []frpNoReader, []frpNoUsage, []frpRtDrift, []string, error) {
	V, D, rows, _, err := frpParseFaces(root)
	if err != nil {
		return nil, nil, nil, nil, frpCounts{}, nil, nil, nil, nil, err
	}
	known := map[string]bool{}
	for _, f := range V {
		known[f] = true
	}
	for f := range D {
		known[f] = true
	}

	anyUse := map[string]map[string]bool{}
	valUse := map[string]map[string]bool{}
	for _, r := range rows {
		for _, loc := range frpFlagRE.FindAllStringSubmatchIndex(r.Usage, -1) {
			f := r.Usage[loc[2]:loc[3]]
			if anyUse[f] == nil {
				anyUse[f] = map[string]bool{}
			}
			anyUse[f][r.Path] = true
			if frpValueForm(r.Usage, loc[3]) {
				if valUse[f] == nil {
					valUse[f] = map[string]bool{}
				}
				valUse[f][r.Path] = true
			}
		}
	}

	var viol []frpViol
	var exemptUsed []frpKey
	reportOnlyUsed := map[frpKey]bool{}

	valKeys := make([]string, 0, len(valUse))
	for f := range valUse {
		valKeys = append(valKeys, f)
	}
	sort.Strings(valKeys)
	for _, f := range valKeys {
		if known[f] {
			continue
		}
		var live []string
		for p := range valUse[f] {
			pass := false
			for _, r := range rows {
				if r.Path == p && r.Passthrough {
					pass = true
					break
				}
			}
			if !pass {
				live = append(live, p)
			}
		}
		if len(live) == 0 {
			continue // 只在透传型命令的用法串里 ⇒ 设计如此
		}
		sort.Strings(live)
		key := frpKey{Face: "缺一处", Flag: f}
		if _, ok := frpEXEMPT[key]; ok {
			exemptUsed = append(exemptUsed, key)
			continue
		}
		viol = append(viol, frpViol{"缺一处", f, "zerg " + strings.ReplaceAll(live[0], "/", " "),
			"用法串写着取值形态，解析面（名字表 ∪ 专用 case）不认 ⇒ 真给就退 2「未知旗标」"})
	}

	// ── 面⑧ 裸形态登记面（甲 的镜像 · 布尔旗标漏登记 · v1.3.0）──
	//   甲 只判**取值形态**（`--k v` / `--k=v`）⇒ 布尔旗标（裸 `--flag` · `inv.kvSet(a,"true")` 那一档）
	//   漏登记时门看不见（实测 v1.2.0：rc=0 盲区）。本条把镜像补齐：
	//   usage 里**只以裸形态**出现、且不在解析面（名字表 ∪ 专用 case）的旗标 ⇒ 判红点名。
	//   ★ 与甲互补、不重叠（有任一处取值形态 ⇒ 归甲判）· 透传型命令不计（与甲同口径）·
	//     ✗ 不设布尔白名单、✗ 不做前缀/宽松匹配（宁可多报，不许漏报）。
	bareKeys := make([]string, 0, len(anyUse))
	for f := range anyUse {
		if known[f] || len(valUse[f]) > 0 {
			continue
		}
		bareKeys = append(bareKeys, f)
	}
	sort.Strings(bareKeys)
	bareFlagged := map[string]bool{}
	for _, f := range bareKeys {
		var live []string
		for p := range anyUse[f] {
			pass := false
			for _, r := range rows {
				if r.Path == p && r.Passthrough {
					pass = true
					break
				}
			}
			if !pass {
				live = append(live, p)
			}
		}
		if len(live) == 0 {
			continue // 只在透传型命令的用法串里 ⇒ 与甲同口径：设计如此（逐字交被包脚本）
		}
		sort.Strings(live)
		key := frpKey{Face: frpFaceBare, Flag: f}
		if _, ok := frpEXEMPT[key]; ok {
			exemptUsed = append(exemptUsed, key)
			continue
		}
		viol = append(viol, frpViol{frpFaceBare, f, "zerg " + strings.ReplaceAll(live[0], "/", " "),
			"用法串只按**裸形态**（布尔：`--flag` 无值位）写着它，解析面（名字表 ∪ 专用 case）不认 ⇒ 真给就退 2「未知旗标」= usage 撒谎（甲 只判取值形态 ⇒ 这是甲 的镜像面）"})
		bareFlagged[f] = true
	}

	// ── 面⑧ 读者侧（v1.8.0 · GAP-20261029-01）──
	//   usage 侧只看得见「用法串里写过」的旗标。布尔档若 usage 没列（如 `--pick`），删掉登记后
	//   ⑧ 一无所见、面⑪ 的布尔登记表又与解析面同源 ⇒ 两面一起失明 ⇒ rc=0（登记真源漏一枚布尔
	//   旗标，用户真给就退 2）。本条把取数面换成**读者**：`inv.hasFlag` / `inv.flagVals` 的
	//   字面旗标也必在解析面。★ 现仓读者全在解析面（面⑩ J4 的两条都是按 kv 取值读）⇒ 零命中。
	unregRead, err := frpUnregPresenceReads(root, known)
	if err != nil {
		return nil, nil, nil, nil, frpCounts{}, nil, nil, nil, nil,
			fmt.Errorf("面⑧ 读者侧取数面拿不到（%s）", err.Error())
	}
	for _, v := range unregRead {
		if bareFlagged[v.Flag] {
			continue // 用法串侧已点名 ⇒ 同一面不重复点名（两处根因不同，但报一行足够）
		}
		viol = append(viol, v)
	}

	vKeys := append([]string(nil), V...)
	sort.Strings(vKeys)
	for _, f := range vKeys {
		if len(anyUse[f]) == 0 {
			key := frpKey{Face: "幽灵", Flag: f}
			if _, ok := frpEXEMPT[key]; ok {
				exemptUsed = append(exemptUsed, key)
				continue
			}
			viol = append(viol, frpViol{"多一处", f, "（全表）",
				"名字表有它、全部用法串零提及 ⇒ 上了户口却无人可见"})
			continue
		}
		var bare []string
		for p := range anyUse[f] {
			if !valUse[f][p] {
				bare = append(bare, p)
			}
		}
		if len(bare) > 0 {
			sort.Strings(bare)
			key := frpKey{Face: "形态", Flag: f}
			if _, ok := frpEXEMPT[key]; ok {
				exemptUsed = append(exemptUsed, key)
				continue
			}
			viol = append(viol, frpViol{"形态", f, "zerg " + strings.ReplaceAll(bare[0], "/", " "),
				fmt.Sprintf("名字表按**取值**收（%d 条用法串里 %d 处写成裸形）⇒ 值/无值两态不一致",
					len(anyUse[f]), len(bare))})
		}
	}

	// ── 面⑦ 声明面 ⇔ 用法串（按命令 · **进退码** · 零豁免）──
	//   ★ 本面**不读**存量豁免表（照任务单「✗ 不放宽」）⇒ 它的每一条都直接进 `viol` ⇒ rc=1。
	declViols, err := frpDeclFace(root)
	if err != nil {
		return nil, nil, nil, nil, frpCounts{}, nil, nil, nil, nil,
			fmt.Errorf("面⑦ 声明面取数面拿不到（%s）", err.Error())
	}
	viol = append(viol, declViols...)

	// ── 面⑨ 取值收值面（usage 带值位 ⇒ 解析面必须真收值 · **进退码** · 零豁免 · v1.4.0）──
	//   ★ 与面⑦ 同档：**不读**存量豁免表 ⇒ 每一条都直接进 `viol` ⇒ rc=1。
	valViols, err := frpValueFace(root)
	if err != nil {
		return nil, nil, nil, nil, frpCounts{}, nil, nil, nil, nil,
			fmt.Errorf("面⑨ 取值收值面取数面拿不到（%s）", err.Error())
	}
	viol = append(viol, valViols...)

	var pass []string
	for _, r := range rows {
		if r.Passthrough {
			pass = append(pass, r.Path)
		}
	}
	sort.Strings(pass)
	counts := frpCounts{Commands: len(rows), FlagNames: len(V), ParseItems: len(D),
		UsageFlags: len(anyUse), Passthrough: pass}
	noReader, err := frpReaderFace(root)
	if err != nil {
		return nil, nil, nil, nil, frpCounts{}, nil, nil, nil, nil, err
	}
	noUsage, err := frpNoUsageFace(root)
	if err != nil {
		return nil, nil, nil, nil, frpCounts{}, nil, nil, nil, nil, err
	}
	counts.ReportOnlyFrozen = len(frpReportOnlyEXEMPT)

	// ── 面④/⑤ 存量棘轮（只许下调 · 新出现即红且点名）──
	ratchetOn := frpRatchetApplies(len(rows))
	if ratchetOn {
		for _, nr := range noReader {
			k := frpKey{Face: frpFaceReader, Flag: nr.Flag, Where: nr.Path}
			if _, ok := frpEXEMPT[k]; ok {
				exemptUsed = append(exemptUsed, k)
				continue
			}
			viol = append(viol, frpViol{Face: frpFaceReader, Flag: nr.Flag,
				Where: "zerg " + strings.ReplaceAll(nr.Path, "/", " "),
				Why:   "面④ 读者面本树新出现、冻结表未收 ⇒ 棘轮只许下调（✗ 不得静默通过）⇒ 判红点名"})
		}
		for _, nu := range noUsage {
			k := frpKey{Face: frpFaceNoUsage, Flag: nu.Flag, Where: nu.Path}
			if _, ok := frpEXEMPT[k]; ok {
				exemptUsed = append(exemptUsed, k)
				continue
			}
			// ★ v1.7.0：只报告档 = ① 归属不可精确（共享派发族切不出分支）② 本轮收窄才浮出的存量
			//   （人拍：先只报告，第二轮转红）。两档都**必须**在基线里点名；∉ 基线 ⇒ 照旧判红。
			if reason, ok := frpReportOnlyEXEMPT[k]; ok {
				reportOnlyUsed[k] = true
				counts.ReportOnlyHit++
				counts.ReportOnly = append(counts.ReportOnly, frpReportLine{Face: "⑤", Path: nu.Path,
					Flag: nu.Flag, Fn: nu.Fn, Impl: nu.Impl, Note: reason})
				continue
			}
			if nu.Soft {
				// ★ v1.8.1（GAP-20261029-02）：派发层公共读点 —— 归属不可精确 ⇒ 只报告档；
				//   ✗ 摊给单条命令判红（那正是「12 条无关族命令被连带判红」的来源）。
				counts.ReportOnlyHit++
				counts.ReportOnly = append(counts.ReportOnly, frpReportLine{Face: "⑤", Path: nu.Path,
					Flag: nu.Flag, Fn: nu.Fn, Impl: nu.Impl,
					Note: fmt.Sprintf("派发层公共读点（共享 run: 静态切不出分支 · 归属不可精确 ⇒ 不摊给单条命令；覆盖 %d 条命令 · 族内任一条 usage 列出即算已列）", nu.Cover)})
				continue
			}
			viol = append(viol, frpViol{Face: frpFaceNoUsage, Flag: nu.Flag,
				Where: "zerg " + strings.ReplaceAll(nu.Path, "/", " "),
				Why:   "面⑤ 反读面本树新出现、冻结表未收 ⇒ 棘轮只许下调（✗ 不得静默通过）⇒ 判红点名"})
		}
	}

	used := map[frpKey]bool{}
	for _, k := range exemptUsed {
		used[k] = true
	}
	var stale, noReason []frpKey
	for k := range frpEXEMPT {
		if frpIsRatchetFace(k.Face) && !ratchetOn {
			continue // 棘轮不适用（合成夹具 / 别的根）⇒ 冻结表不参与 stale
		}
		if !used[k] {
			stale = append(stale, k)
		}
	}
	for k, v := range frpEXEMPT {
		if strings.TrimSpace(v) == "" {
			noReason = append(noReason, k)
		}
	}
	frpSortKeys(stale)
	frpSortKeys(noReason)
	rtDrift, rtUnmatched, err := frpRuntimeUsageFace(root)
	if err != nil {
		return nil, nil, nil, nil, frpCounts{}, nil, nil, nil, nil, err
	}
	// ── 面⑩ 收值/读取面（AST · 只报告档 tri-report · v1.5.0）──
	// ★ 只报告：命中 / 取数失败都只进 counts（报告面 + json），✗ 不进 viol、✗ 不改退码。
	//   取数失败（合成夹具无 main 包 etc.）同样不 bail —— 否则一上新面就把存量树判成 rc=2。
	sink, sinkErr := frpSinkFace(root)
	counts.Sink = sink
	if sinkErr != nil {
		counts.SinkErr = sinkErr.Error()
	}
	// ── 面⑪ 布尔反读面（按命令 · 棘轮 · 进退码 · v1.6.0）──
	//   ★ 首跑只报不红：frpBoolEXEMPT 为空 ⇒ 命中只进 counts（报告面），✗ 不进 viol。
	//   ★ 读不到布尔登记表 ⇒ 哨兵错（frpRun 认它退 8 · 不认成 rc=2 的「取数面拿不到」）。
	boolMiss, boolErr := frpBoolUsageFace(root)
	if boolErr != nil {
		return nil, nil, nil, nil, frpCounts{}, nil, nil, nil, nil, boolErr
	}
	counts.Bool = boolMiss
	counts.BoolFrozen = len(frpBoolEXEMPT)
	boolRatchet := frpRatchetApplies(len(rows)) && len(frpBoolEXEMPT) > 0
	counts.BoolRatchet = boolRatchet
	if boolRatchet {
		usedB := map[frpKey]bool{}
		for _, bm := range boolMiss {
			k := frpKey{Face: frpFaceBoolRead, Flag: bm.Flag, Where: bm.Path}
			// ★ v1.7.0：与面⑤ 同一档「只报告档」（共享派发族不可精确 / 本轮收窄浮出的存量）
			if reason, ok := frpReportOnlyEXEMPT[k]; ok {
				reportOnlyUsed[k] = true
				counts.ReportOnlyHit++
				counts.ReportOnly = append(counts.ReportOnly, frpReportLine{Face: "⑪", Path: bm.Path,
					Flag: bm.Flag, Fn: bm.Fn, Impl: bm.Impl, Note: reason})
				continue
			}
			if _, ok := frpBoolEXEMPT[k]; ok {
				usedB[k] = true
				counts.BoolHit++
				continue
			}
			counts.BoolNew++
			viol = append(viol, frpViol{Face: frpFaceBoolRead, Flag: bm.Flag,
				Where: "zerg " + strings.ReplaceAll(bm.Path, "/", " "),
				Why: "面⑪ 布尔反读面本树新出现（解析面登记成布尔 + 实现按 hasFlag/flagVals 读 · usage 未列）、" +
					"冻结表未收 ⇒ 棘轮只许下调（✗ 不得静默通过）⇒ 判红点名"})
		}
		var bstale []frpKey
		for k := range frpBoolEXEMPT {
			if !usedB[k] {
				bstale = append(bstale, k)
			}
		}
		frpSortKeys(bstale)
		counts.BoolStale = len(bstale)
	}
	// 只报告档 stale —— 面⑤/⑪ 都判完再算（否则面⑪ 的命中还没登记）
	var sstale []frpKey
	for k := range frpReportOnlyEXEMPT {
		if !reportOnlyUsed[k] {
			sstale = append(sstale, k)
		}
	}
	frpSortKeys(sstale)
	counts.ReportOnlyFrozen = len(frpReportOnlyEXEMPT)
	counts.ReportOnlyStale = len(sstale)
	counts.ReportOnlyStaleList = sstale
	return viol, exemptUsed, stale, noReason, counts, noReader, noUsage, rtDrift, rtUnmatched, nil
}

func frpSortKeys(ks []frpKey) {
	sort.Slice(ks, func(a, b int) bool {
		if ks[a].Face != ks[b].Face {
			return ks[a].Face < ks[b].Face
		}
		if ks[a].Flag != ks[b].Flag {
			return ks[a].Flag < ks[b].Flag
		}
		return ks[a].Where < ks[b].Where
	})
}

// frpPyListRepr —— py 列表 repr（`['a', 'b']`；空 ⇒ `[]`）。
func frpPyListRepr(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = "'" + s + "'"
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// frpJSONStr —— Python `json.dumps(..., ensure_ascii=False)` 的字符串转义子集。
func frpJSONStr(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		case '\b':
			b.WriteString("\\b")
		case '\f':
			b.WriteString("\\f")
		default:
			if r < 0x20 {
				b.WriteString(fmt.Sprintf("\\u%04x", r))
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// frpReport —— py `report()`（末尾按需追加 json 一行）。
func frpReport(viol []frpViol, exemptUsed []frpKey, stale []frpKey, noReason []frpKey,
	counts frpCounts, root string, asJSON bool, noReader []frpNoReader, noUsage []frpNoUsage,
	rtDrift []frpRtDrift, rtUnmatched []string) string {
	var lines []string
	lines = append(lines, fmt.Sprintf("门73 旗标两处登记面对拍（用法串 ⟷ valueFlagName 名字表 + 实现件读者面）· v%s", frpVersion))
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	lines = append(lines, "仓根："+abs)
	lines = append(lines, "取数："+fmt.Sprintf("命令树条数=%d · 名字表项数=%d · 解析面项数=%d · 用法串旗标数=%d · 透传命令=%s",
		counts.Commands, counts.FlagNames, counts.ParseItems, counts.UsageFlags, frpPyListRepr(counts.Passthrough)))
	lines = append(lines, "判据："+frpRules)
	if len(viol) > 0 {
		lines = append(lines, fmt.Sprintf("判红 %d 项（逐条点名 · 面/旗标/哪条命令）：", len(viol)))
		for _, v := range viol {
			lines = append(lines, fmt.Sprintf("  \u2717 [%s] %s · %s · %s", v.Face, v.Flag, v.Where, v.Why))
		}
	} else {
		lines = append(lines, "新分家项 0 项：两面（除存量豁免）对齐。")
	}
	// ── 面⑧ 裸形态登记面（进退码 · 甲 的镜像 · v1.3.0）—— 判红已在上表逐条点名，此行给读数 ──
	nBare := 0
	for _, v := range viol {
		if v.Face == frpFaceBare {
			nBare++
		}
	}
	lines = append(lines, fmt.Sprintf("面⑧ 裸形态登记面（进退码 · 甲 的镜像 · 布尔旗标）：usage 只以裸形态写着**或实现按存在性读**（`inv.hasFlag` / `inv.flagVals`）、解析面不认的 %d 项（零 = 布尔旗标全部上了户口；透传命令不计）", nBare))
	// ── 面⑨ 取值收值面（进退码 · 零豁免 · v1.4.0）—— 判红已在上表逐条点名，此行给读数 ──
	nValMiss, nBareVal := 0, 0
	for _, v := range viol {
		switch v.Face {
		case frpFaceValue:
			nValMiss++
		case frpFaceBareVal:
			nBareVal++
		}
	}
	lines = append(lines, fmt.Sprintf("面⑨ 取值收值面（进退码 · 零豁免 · 甲/⑧ 的第三处盲区）：usage 带值位而解析面**不收值**的 %d 项 · usage 只写裸形而解析面**收值**的 %d 项（零 = 「值位 ⇔ 真收值」两面一致；透传命令不计 · 未登记归面甲）", nValMiss, nBareVal))
	// ── 面⑩ 收值/读取面（AST · 只报告档 tri-report · v1.5.0）—— ✗ 不进 viol、✗ 不改退码 ──
	if counts.SinkErr != "" {
		lines = append(lines, "面⑩ 收值/读取面（只报告档 tri-report · **不进退码** · v1.5.0）：取数失败 ⇒ 本面本次不给结论（"+counts.SinkErr+"）")
	} else {
		nJ1, nJ1F, nJ3, nJ3U, nJ4 := 0, 0, 0, 0, 0
		for _, h := range counts.Sink {
			switch h.Rule {
			case frpSinkJ1:
				nJ1++
			case frpSinkJ1F:
				nJ1F++
			case frpSinkJ3:
				nJ3++
			case frpSinkJ3U:
				nJ3U++
			case frpSinkJ4:
				nJ4++
			}
		}
		lines = append(lines, fmt.Sprintf("面⑩ 收值/读取面（只报告档 tri-report · **不进退码** · v1.5.0）：命中 %d 条 = J1 值落错格 %d · J1′ 有兜底 %d · J3 布尔死登记 %d · J3? 布尔待定 %d · J4 读不到的旗标 %d", len(counts.Sink), nJ1, nJ1F, nJ3, nJ3U, nJ4))
		for _, h := range counts.Sink {
			lines = append(lines, fmt.Sprintf("  · [%s] %s · %s:%d · %s · %s", h.Rule, h.Flag, h.File, h.Line, h.Fn, h.Why))
		}
	}
	// ── 面⑪ 布尔反读面（按命令 · 棘轮 · 进退码 · v1.6.0）──
	{
		mode := ""
		if !counts.BoolRatchet {
			mode = " · 棘轮未上（首跑只报不红 · 冻结表空）"
		} else {
			mode = fmt.Sprintf(" · 冻结 %d 条 · 命中 %d 条 · 新出现（已判红）%d 条 · stale %d 条",
				counts.BoolFrozen, counts.BoolHit, counts.BoolNew, counts.BoolStale)
		}
		lines = append(lines, fmt.Sprintf("面⑪ 布尔反读面（按命令 · 棘轮 · 进退码 · v1.6.0）：「解析面登记成布尔 + 实现按布尔读（`inv.hasFlag`/`inv.flagVals`）⇒ 该命令 usage 必列它」——本命令实现读了而 usage 没列的 %d 项%s：", len(counts.Bool), mode))
		for _, bm := range counts.Bool {
			lines = append(lines, fmt.Sprintf("  · zerg %s · %s · 读者函数 %s（%s）", strings.ReplaceAll(bm.Path, "/", " "), bm.Flag, bm.Fn, bm.Impl))
		}
	}
	// ── 面④ 读者面（按命令 · 报告档 · 缺口账 `GAP-20260927-325`）──
	lines = append(lines, fmt.Sprintf("读者面（按命令 · 棘轮 · 进退码 · 缺口账 `GAP-20260927-325`）：「某命令 usage 串里的旗标 ⇒ 该命令的实现件必读」——本命令实现件不读的 %d 项：", len(noReader)))
	for _, nr := range noReader {
		lines = append(lines, fmt.Sprintf("  · zerg %s · %s · 实现件 %s", strings.ReplaceAll(nr.Path, "/", " "), nr.Flag, nr.Impl))
	}
	// ── 面⑤ 反读面（按命令 · 报告档 · 缺口账 `GAP-20261005-15`）──
	lines = append(lines, fmt.Sprintf("反读面（按命令 · 棘轮 · 进退码 · 缺口账 `GAP-20261005-15`）：「某命令实现按取值读（`inv.flagVal`）了某旗标 ⇒ 该命令的 usage 串必列它」（面④ 的另一向；拒执守卫 / 别处已列 不计）——本命令实现读了而 usage 没列的 %d 项：", len(noUsage)))
	for _, nu := range noUsage {
		lines = append(lines, fmt.Sprintf("  · zerg %s · %s · 读者函数 %s（%s）", strings.ReplaceAll(nu.Path, "/", " "), nu.Flag, nu.Fn, nu.Impl))
	}
	// ── 面⑤/⑪ 「只报告档」（v1.7.0 · GAP-20261029-02）—— ✗ 静默：逐条点名 ──
	lines = append(lines, fmt.Sprintf("面⑤/⑪ 只报告档（共享派发族静态切不出分支 / 本轮收窄才浮出的存量 ⇒ 不进·不退码，但逐条点名 · 基线 frpReportOnlyEXEMPT）：基线 %d 条 · 命中 %d 条 · stale %d 条",
		counts.ReportOnlyFrozen, counts.ReportOnlyHit, counts.ReportOnlyStale))
	for _, rl := range counts.ReportOnly {
		lines = append(lines, fmt.Sprintf("  ~ 面%s · zerg %s · %s · 读者函数 %s（%s）· %s",
			rl.Face, strings.ReplaceAll(rl.Path, "/", " "), rl.Flag, rl.Fn, rl.Impl, rl.Note))
	}
	for _, k := range counts.ReportOnlyStaleList {
		lines = append(lines, "  ~ 只报告档基线已不再命中（可删该行 · 只许下调）："+frpKeyLabel(k))
	}
	// ── 面⑥ 运行期用法行面（按命令 · 报告档 · 缺口账 `GAP-20260928-183`）──
	lines = append(lines, fmt.Sprintf("运行期用法行面（按命令 · 报告档 · 不进退码 · 缺口 `GAP-20260928-183`）：「件内运行期 stderr 用法行的旗标集 ⟷ 面① 命令树同命令用法串旗标集（双向对拍 · 全局选项不计 · 命令精确同名）」—— 差集非空的 %d 项：", len(rtDrift)))
	for _, rd := range rtDrift {
		var parts []string
		if len(rd.TreeOnly) > 0 {
			parts = append(parts, "树有·运行期无 "+frpPyListRepr(rd.TreeOnly))
		}
		if len(rd.RuntimeOnly) > 0 {
			parts = append(parts, "运行期有·树无 "+frpPyListRepr(rd.RuntimeOnly))
		}
		lines = append(lines, fmt.Sprintf("  · zerg %s · %s", strings.ReplaceAll(rd.Command, "/", " "), strings.Join(parts, " · ")))
	}
	if len(rtUnmatched) > 0 {
		us := make([]string, len(rtUnmatched))
		for i, u := range rtUnmatched {
			us[i] = "zerg " + strings.ReplaceAll(u, "/", " ")
		}
		lines = append(lines, fmt.Sprintf("  （另有 %d 条运行期用法行的命令在命令树里没有同名命令 ⇒ 本面不判：%s）", len(rtUnmatched), strings.Join(us, " · ")))
	}
	if st := frpRatchetStatOf(viol, exemptUsed, stale); st.On {
		lines = append(lines, fmt.Sprintf("面④/⑤ 存量棘轮（只许下调 · 现读存量逐条带 reason 冻表）：冻结 %d 条 · 命中 %d 条 · 本树新出现（未冻 ⇒ 已判红点名）%d 条 · 已不再分家（可删该行 · 只许下调）%d 条",
			st.Frozen, st.Hit, st.New, st.Stale))
	}
	lines = append(lines, fmt.Sprintf("存量豁免 %d 项（棘轮 · 逐条打印 · 不进退码）：", len(exemptUsed)))
	frpSortKeys(exemptUsed)
	for _, k := range exemptUsed {
		lines = append(lines, "  ~ "+frpKeyLabel(k)+" · "+frpEXEMPT[k])
	}
	if len(stale) > 0 {
		lines = append(lines, "★ 以下豁免行**已不再分家**（修好了）⇒ 请删掉本件 EXEMPT 里这一行（棘轮只许下调）：")
		for _, k := range stale {
			lines = append(lines, "  ~ "+frpKeyLabel(k))
		}
	}
	if len(noReason) > 0 {
		lines = append(lines, "判红：以下豁免行**没写原因**（不许无理由豁免）：")
		for _, k := range noReason {
			lines = append(lines, "  ~ "+frpKeyLabel(k))
		}
	}
	out := strings.Join(lines, "\n")
	if asJSON {
		out += "\n" + frpJSONDoc(viol, exemptUsed, stale, noReason, counts, noReader, noUsage, rtDrift, rtUnmatched)
	}
	return out
}

func frpJSONDoc(viol []frpViol, exemptUsed []frpKey, stale []frpKey, noReason []frpKey, counts frpCounts, noReader []frpNoReader, noUsage []frpNoUsage, rtDrift []frpRtDrift, rtUnmatched []string) string {
	var b strings.Builder
	b.WriteString("{\"gate\": \"flag-registry-parity\", \"version\": " + frpJSONStr(frpVersion) + ", \"violations\": [")
	for i, v := range viol {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{\"face\": " + frpJSONStr(v.Face) + ", \"flag\": " + frpJSONStr(v.Flag) +
			", \"where\": " + frpJSONStr(v.Where) + ", \"why\": " + frpJSONStr(v.Why) + "}")
	}
	b.WriteString("], \"exempt\": [")
	for i, k := range exemptUsed {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{\"face\": " + frpJSONStr(k.Face) + ", \"flag\": " + frpJSONStr(k.Flag) +
			", \"reason\": " + frpJSONStr(frpEXEMPT[k]) + "}")
	}
	b.WriteString("], \"stale_exempt\": [")
	for i, k := range stale {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{\"face\": " + frpJSONStr(k.Face) + ", \"flag\": " + frpJSONStr(k.Flag) + "}")
	}
	b.WriteString("], \"exempt_without_reason\": [")
	for i, k := range noReason {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{\"face\": " + frpJSONStr(k.Face) + ", \"flag\": " + frpJSONStr(k.Flag) + "}")
	}
	exemptClosed := false
	if st := frpRatchetStatOf(viol, exemptUsed, stale); st.On {
		// ★ 此处原先写 `"], \"ratchet\": {...}"`：开支了豁免数组却未收口 ⇒ 棘轮生效时
		//   `--json` 整份输出非法（存量 bug，面⑩ 的 `value_sink` 也随之不可解析）。收口后再写对象。
		b.WriteString("], \"ratchet\": {\"frozen\": " + fmt.Sprintf("%d", st.Frozen) +
			", \"hit\": " + fmt.Sprintf("%d", st.Hit) +
			", \"new\": " + fmt.Sprintf("%d", st.New) +
			", \"stale\": " + fmt.Sprintf("%d", st.Stale) + "}")
		exemptClosed = true
	}
	if !exemptClosed {
		b.WriteString("]")
	}
	b.WriteString(", \"counts\": {\"命令树条数\": " + fmt.Sprintf("%d", counts.Commands) +
		", \"名字表项数\": " + fmt.Sprintf("%d", counts.FlagNames) +
		", \"解析面项数\": " + fmt.Sprintf("%d", counts.ParseItems) +
		", \"用法串旗标数\": " + fmt.Sprintf("%d", counts.UsageFlags) +
		", \"透传命令\": [")
	for i, p := range counts.Passthrough {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(frpJSONStr(p))
	}
	b.WriteString("]}")
	b.WriteString(", \"value_sink\": [")
	for i, h := range counts.Sink {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{\"rule\": " + frpJSONStr(h.Rule) + ", \"flag\": " + frpJSONStr(h.Flag) +
			", \"file\": " + frpJSONStr(h.File) + ", \"line\": " + fmt.Sprintf("%d", h.Line) +
			", \"fn\": " + frpJSONStr(h.Fn) + ", \"why\": " + frpJSONStr(h.Why) + "}")
	}
	b.WriteString("], \"value_sink_error\": " + frpJSONStr(counts.SinkErr))
	b.WriteString(", \"value_sink_mode\": \"tri-report\"")
	b.WriteString(", \"no_reader\": [")
	for i, nr := range noReader {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{\"command\": " + frpJSONStr(nr.Path) + ", \"flag\": " + frpJSONStr(nr.Flag) +
			", \"impl\": " + frpJSONStr(nr.Impl) + "}")
	}
	b.WriteString("], \"no_usage\": [")
	for i, nu := range noUsage {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{\"command\": " + frpJSONStr(nu.Path) + ", \"flag\": " + frpJSONStr(nu.Flag) +
			", \"func\": " + frpJSONStr(nu.Fn) + ", \"impl\": " + frpJSONStr(nu.Impl) + "}")
	}
	b.WriteString("], \"bool_no_usage\": [")
	for i, bm := range counts.Bool {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{\"command\": " + frpJSONStr(bm.Path) + ", \"flag\": " + frpJSONStr(bm.Flag) +
			", \"func\": " + frpJSONStr(bm.Fn) + ", \"impl\": " + frpJSONStr(bm.Impl) + "}")
	}
	b.WriteString("], \"bool_no_usage_error\": " + frpJSONStr(counts.BoolErr))
	b.WriteString(", \"bool_ratchet\": {\"on\": " + fmt.Sprintf("%v", counts.BoolRatchet) +
		", \"frozen\": " + fmt.Sprintf("%d", counts.BoolFrozen) +
		", \"hit\": " + fmt.Sprintf("%d", counts.BoolHit) +
		", \"new\": " + fmt.Sprintf("%d", counts.BoolNew) +
		", \"stale\": " + fmt.Sprintf("%d", counts.BoolStale) + "}")
	b.WriteString(", \"runtime_drift\": [")
	for i, rd := range rtDrift {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("{\"command\": " + frpJSONStr(rd.Command) + ", \"tree_only\": " + frpJSONStrArr(rd.TreeOnly) +
			", \"runtime_only\": " + frpJSONStrArr(rd.RuntimeOnly) + "}")
	}
	b.WriteString("], \"runtime_unmatched\": " + frpJSONStrArr(rtUnmatched) + "}")
	return b.String()
}

// frpJSONStrArr —— Python `json.dumps(list_of_str)` 的子集（`["a", "b"]`；空 ⇒ `[]`）。
func frpJSONStrArr(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = frpJSONStr(s)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// frpRun —— py `run()`（Bail ⇒ 两行 + rc=2；否则 report + 退码行）。
func frpRun(stdout io.Writer, root string, asJSON bool) int {
	viol, exemptUsed, stale, noReason, counts, noReader, noUsage, rtDrift, rtUnmatched, err := frpCompute(root)
	if err != nil {
		if errors.Is(err, frpErrBoolRegistry) {
			fmt.Fprintf(stdout, "门73 旗标两处登记面对拍：**判不了**（%s）⇒ rc=8 布尔登记表读不到 不给结论\n", err.Error())
			fmt.Fprintf(stdout, "退码：%s\n", frpRCS)
			return 8
		}
		fmt.Fprintf(stdout, "门73 旗标两处登记面对拍：**判不了**（%s）⇒ rc=2 不给结论\n", err.Error())
		fmt.Fprintf(stdout, "退码：%s\n", frpRCS)
		return 2
	}
	fmt.Fprintln(stdout, frpReport(viol, exemptUsed, stale, noReason, counts, root, asJSON, noReader, noUsage, rtDrift, rtUnmatched))
	fmt.Fprintf(stdout, "退码：%s\n", frpRCS)
	if len(viol) > 0 || len(noReason) > 0 {
		return 1
	}
	return 0
}

// ── 自检夹具（与 py `FIXTURE_MAIN` / `FIXTURE_EXTRA` 逐字；本件里用解释型字符串）────────
const frpFixtureMain = "package zerg\n" +
	"\n" +
	"type command struct {\n" +
	"\tpath        []string\n" +
	"\tusage       string\n" +
	"\tpassthrough bool\n" +
	"}\n" +
	"\n" +
	"var commands []*command\n" +
	"\n" +
	"func init() {\n" +
	"\tcommands = []*command{\n" +
	"\t\t{\n" +
	"\t\t\tpath:  []string{\"task\", \"submit\"},\n" +
	"\t\t\tusage: \"zerg task submit --desc <描述> [--slice-id <片>] [--all]\",\n" +
	"\t\t},\n" +
	"\t\t{\n" +
	"\t\t\tpath:  []string{\"gate\", \"run\"},\n" +
	"\t\t\tusage: \"zerg gate run [--scope <s> | --fast] [--outdir <目录>]\",\n" +
	"\t\t\tpassthrough: true,\n" +
	"\t\t},\n" +
	"\t}\n" +
	"}\n" +
	"\n" +
	"func parseInvocation(args []string) {\n" +
	"\tfor _, a := range args {\n" +
	"\t\tswitch {\n" +
	"\t\tcase a == \"--all\":\n" +
	"\t\tcase a == \"--json\":\n" +
	"\t\t\t_ = a\n" +
	"\t\tcase valueFlagName(a) != \"\":\n" +
	"\t\t\t_ = a\n" +
	"\t\t}\n" +
	"\t}\n" +
	"}\n" +
	"\n" +
	"// valueFlagName —— 唯一真源。注释里写 `--zzz-注释` 不许被读成登记。\n" +
	"func valueFlagName(a string) string {\n" +
	"\tswitch a {\n" +
	"\tcase \"--desc\", \"--slice-id\":\n" +
	"\t\treturn a\n" +
	"\t}\n" +
	"\treturn \"\"\n" +
	"}\n"

const frpFixtureExtra = "package zerg\n" +
	"\n" +
	"const extraUsage = \"zerg probe [--root <仓根>]\"\n"

const frpEmptyMain = "package zerg\n\nfunc valueFlagName(a string) string {\n	return \"\"\n}\n\n" +
	"func parseInvocation(a []string) {}\n\nvar commands []*command\n"

// frpRTMarker —— 面⑥ 自检夹具里要写进**夹具件**的运行期用法行头（`用法：` + `zerg`）。
// ★ 本件自身在被扫面内（`core/cmd/zerg/*.go`）⇒ 源码用 `\u` 转义写，免得本面把自己
// 这枚字面当成一条运行期用法行（自指污染）。
const frpRTMarker = "\u7528\u6cd5\uff1azerg"

func frpMkFixture(base string) string {
	d := filepath.Join(base, frpPKGRel)
	_ = os.MkdirAll(d, 0o755)
	_ = os.WriteFile(filepath.Join(d, "main.go"), []byte(frpFixtureMain), 0o644)
	_ = os.WriteFile(filepath.Join(d, "family_probe.go"), []byte(frpFixtureExtra), 0o644)
	return base
}

// ── 面⑩ 负控夹具（逐字取自仓外 `proto73/fix/` 四组：green_all / red_wrong_sink / red_bool_dead / red_unreachable）──
// ★ 自证口径：green_all 必须 0 命中；三组 red_* 各必须恰好 1 命中（J1 / J3 / J4）。
//
//	若把面⑩ 判据改回「恒 0」（旧逻辑），这三条断言立刻转红 ⇒ 判据不是恒真/恒假。
const frpSinkFixtureMain = `package main

import "strings"

type invocation struct {
	kv    map[string]string
	desc  string
	model string
}

func (inv *invocation) kvSet(name, val string) {
	if inv.kv == nil {
		inv.kv = map[string]string{}
	}
	inv.kv[name] = val
}
func (inv *invocation) setValueFlag(name, val string) {
	switch name {
	case "--desc":
		inv.desc = val
	case "--model":
		inv.model = val
	default:
		inv.kvSet(name, val)
	}
}
func (inv *invocation) flagVal(name string) string { return strings.TrimSpace(inv.kv[name]) }
func (inv *invocation) hasFlag(name string) bool  { _, ok := inv.kv[name]; return ok }

func valueFlagName(a string) string {
	switch a {
	case "--desc", "--model", "--zz-bool":
		return a
	}
	return ""
}

func parseInvocation(args []string, inv *invocation) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case valueFlagName(a) != "":
			if i+1 < len(args) {
				i++
				inv.setValueFlag(a, args[i])
			} else {
				inv.setValueFlag(a, "")
			}
		case a == "--zz-bool":
			inv.kvSet(a, "true")
		}
	}
}
`

const frpSinkCmdGreen = `package main

func cmdModelAdd(inv *invocation) {
	_ = inv.desc
}
func cmdFeature(inv *invocation) {
	if inv.hasFlag("--zz-bool") {
		_ = 1
	}
}
`

const frpSinkCmdWrongSink = `package main

func cmdModelAdd(inv *invocation) {
	name := inv.flagVal("--desc")
	_ = name
}
func cmdFeature(inv *invocation) { _ = inv.hasFlag("--zz-bool") }
`

const frpSinkCmdBoolDead = `package main

func cmdModelAdd(inv *invocation) { _ = inv.desc }
`

const frpSinkCmdUnreachable = `package main

func cmdModelAdd(inv *invocation) { _ = inv.desc }
func cmdFeature(inv *invocation) { _ = inv.hasFlag("--zz-bool") }
func devEditLoadApproval(inv *invocation) { _ = inv.flagVal("--approval") }
`

// frpSinkInjectJ1 —— ⑯ 用：把「值落错格」注进标准夹具（面①–⑨ 全绿的那棵树）里，
// 证明面⑩ 有命中时 viol 仍不动（只报告档 tri-report）。
const frpSinkInjectJ1 = `
type sinkProbeInv struct {
	kv   map[string]string
	desc string
}

func (inv *sinkProbeInv) flagVal(name string) string { return inv.kv[name] }
func (inv *sinkProbeInv) kvSet(name, val string) {
	if inv.kv == nil {
		inv.kv = map[string]string{}
	}
	inv.kv[name] = val
}
func (inv *sinkProbeInv) setValueFlag(name, val string) {
	switch name {
	case "--desc":
		inv.desc = val
	default:
		inv.kvSet(name, val)
	}
}
func cmdProbeDesc(inv *sinkProbeInv) { _ = inv.flagVal("--desc") }
`

func frpMkSinkFixture(base, cmd string) string {
	d := filepath.Join(base, frpPKGRel)
	_ = os.MkdirAll(d, 0o755)
	_ = os.WriteFile(filepath.Join(d, "main.go"), []byte(frpSinkFixtureMain), 0o644)
	_ = os.WriteFile(filepath.Join(d, "cmd.go"), []byte(cmd), 0o644)
	return base
}

// frpMkDispatchCommonFixture —— ⑳–㉒ 用：共享 run: 派发族的**公共区 / 臂内 / 族内已列**三态夹具。
//
//	mode=common：`--zz-disp` 读在 switch **之外**（派发层公共读点 ⇒ 每条命令都执行 · 归属不可精确）
//	mode=arm   ：`--zz-disp` 只在 `case "a"` 臂内（⇒ 只有 probe/a 该认 · 仍按命令判红）
//	mode=doc   ：同 common，但 probe/a 的 usage 已列 `--zz-disp`（⇒ 族内任一条列出即算已列）
func frpMkDispatchCommonFixture(base, mode string) string {
	mainSrc := `package zerg

type invocation struct{ kv map[string]string }

func (inv *invocation) kvSet(n, v string) {
	if inv.kv == nil {
		inv.kv = map[string]string{}
	}
	inv.kv[n] = v
}
func (inv *invocation) flagVal(n string) string { return inv.kv[n] }

type command struct {
	path  []string
	usage string
	run   func(*invocation) int
}

var commands []*command

func init() {
	commands = []*command{
		{path: []string{"probe", "a"}, usage: "USAGE_A", run: cmdShared},
		{path: []string{"probe", "b"}, usage: "zerg probe b", run: cmdShared},
		{path: []string{"probe", "c"}, usage: "zerg probe c", run: cmdSolo},
	}
}

func valueFlagName(a string) string {
	switch a {
	case "--zz-disp", "--zz-own":
		return a
	}
	return ""
}

func parseInvocation(args []string) {
	for i := 0; i < len(args); i++ {
		if valueFlagName(args[i]) != "" {
			i++
		}
	}
}
`
	var impl string
	switch mode {
	case "arm":
		impl = `package zerg

func cmdShared(inv *invocation) int {
	switch inv.kv["act"] {
	case "a":
		_ = inv.flagVal("--zz-disp")
	case "b":
		_ = 1
	}
	return 0
}
func cmdSolo(inv *invocation) int { return 0 }
`
	default:
		impl = `package zerg

func cmdShared(inv *invocation) int {
	_ = inv.flagVal("--zz-disp")
	return 0
}
func cmdSolo(inv *invocation) int { return 0 }
`
	}
	ua := "zerg probe a"
	if mode == "doc" {
		ua = "zerg probe a --zz-disp"
	}
	mainSrc = strings.Replace(mainSrc, "USAGE_A", ua, 1)
	d := filepath.Join(base, frpPKGRel)
	_ = os.MkdirAll(d, 0o755)
	_ = os.WriteFile(filepath.Join(d, "main.go"), []byte(mainSrc), 0o644)
	_ = os.WriteFile(filepath.Join(d, "impl.go"), []byte(impl), 0o644)
	return base
}

// frpSelfTest —— py `self_test()`（十格 · 打印逐字）。
func frpSelfTest(stdout io.Writer) int {
	type check struct {
		name string
		ok   bool
		det  string
	}
	var checks []check
	add := func(name string, ok bool, det string) {
		checks = append(checks, check{name, ok, det})
	}

	base, err := os.MkdirTemp("", "flagparity-selftest-")
	if err != nil {
		base = os.TempDir()
	}
	defer os.RemoveAll(base)

	runOn := func(root string) (string, []frpViol, string) {
		v, _, _, _, _, _, _, _, _, err := frpCompute(root)
		if err != nil {
			return "bail", nil, err.Error()
		}
		return "ok", v, ""
	}
	hasViol := func(v []frpViol, face, flag string) bool {
		for _, x := range v {
			if x.Face == face && x.Flag == flag {
				return true
			}
		}
		return false
	}

	d := frpMkFixture(filepath.Join(base, "aligned"))
	st, v, det := runOn(d)
	add("①对齐 ⇒ 无分家项", st == "ok" && len(v) == 0, st+" | "+det)
	add("①' 透传命令的旗标不进判红（--scope 不在解析面）",
		st == "ok" && !hasViol(v, "缺一处", "--scope"), st+" | "+det)

	d = frpMkFixture(filepath.Join(base, "missing"))
	pm := filepath.Join(d, frpPKGRel, "main.go")
	s := frpRead(pm)
	_ = os.WriteFile(pm, []byte(strings.Replace(s, "case \"--desc\", \"--slice-id\":", "case \"--slice-id\":", 1)), 0o644)
	st, v, det = runOn(d)
	add("②缺一处（表里删 --desc）⇒ 判红且**点名 --desc**",
		st == "ok" && hasViol(v, "缺一处", "--desc"), st+" | "+det)

	d = frpMkFixture(filepath.Join(base, "extra"))
	pm = filepath.Join(d, frpPKGRel, "main.go")
	s = frpRead(pm)
	_ = os.WriteFile(pm, []byte(strings.Replace(s,
		"case \"--desc\", \"--slice-id\":", "case \"--desc\", \"--slice-id\", \"--zz-new\":", 1)), 0o644)
	st, v, det = runOn(d)
	add("③多一处（表里加一枚没人写的名）⇒ 判红且**点名 --zz-new**",
		st == "ok" && hasViol(v, "多一处", "--zz-new"), st+" | "+det)

	d = frpMkFixture(filepath.Join(base, "form"))
	pm = filepath.Join(d, frpPKGRel, "main.go")
	s = frpRead(pm)
	_ = os.WriteFile(pm, []byte(strings.Replace(s, "--slice-id <片>", "--slice-id", 1)), 0o644)
	st, v, det = runOn(d)
	add("④形态（用法串取值改裸形）⇒ 判红且**点名 --slice-id**",
		st == "ok" && hasViol(v, "形态", "--slice-id"), st+" | "+det)

	d = frpMkFixture(filepath.Join(base, "nofile"))
	_ = os.Remove(filepath.Join(d, frpPKGRel, "main.go"))
	st, v, det = runOn(d)
	add("⑤命令树真源不在盘 ⇒ 判不了（Bail ⇒ rc=2）", st == "bail", st+" | "+det)

	d = filepath.Join(base, "empty")
	_ = os.MkdirAll(filepath.Join(d, frpPKGRel), 0o755)
	_ = os.WriteFile(filepath.Join(d, frpPKGRel, "main.go"), []byte(frpEmptyMain), 0o644)
	st, v, det = runOn(d)
	add("⑥命令树零条 ⇒ 判不了（不给结论）", st == "bail", st+" | "+det)

	d = frpMkFixture(filepath.Join(base, "nocomment"))
	st, v, det = runOn(d)
	add("⑦注释里的旗标名不被读成登记（面② 不含 --zzz-注释）",
		st == "ok" && !hasViol(v, "多一处", "--zzz-注释"), st+" | "+det)

	exOk := true
	for _, r := range frpEXEMPT {
		if strings.TrimSpace(r) == "" {
			exOk = false
		}
	}
	add("⑧豁免行必须带原因（EXEMPT 逐行有值）", exOk, "")

	add("⑨判据只有一处定义（本件内 RULES 与三档退码常量在位）",
		strings.Contains(frpRules, "缺一处") && strings.Contains(frpRules, "多一处") &&
			strings.Contains(frpRules, "形态") && strings.Count(frpRCS, "=") == 4, frpRCS)

	// 面④ 读者面（按命令）· 成对负控：impl 不读 ⇒ 列缺读者；补上读者 ⇒ 不再列。
	d = frpMkFixture(filepath.Join(base, "reader_missing"))
	nr, _ := frpReaderFace(d)
	hasAll := false
	for _, x := range nr {
		if x.Flag == "--all" {
			hasAll = true
		}
	}
	add("④读者面（负控）：run 指不到实现件 ⇒ 非全局 usage 旗标列缺读者", hasAll, "")
	d = frpMkFixture(filepath.Join(base, "reader_ok"))
	pm = filepath.Join(d, frpPKGRel, "main.go")
	tt := frpRead(pm)
	tt = strings.Replace(tt,
		"\t\t\tusage: \"zerg task submit --desc <描述> [--slice-id <片>] [--all]\",\n\t\t},",
		"\t\t\tusage: \"zerg task submit --desc <描述> [--slice-id <片>] [--all]\",\n\t\t\trun:   cmdTaskSubmit,\n\t\t},", 1)
	tt += "\nfunc cmdTaskSubmit() { _ = \"--desc\"; _ = \"--slice-id\"; _ = \"--all\" }\n"
	_ = os.WriteFile(pm, []byte(tt), 0o644)
	nr2, _ := frpReaderFace(d)
	stillThere := false
	for _, x := range nr2 {
		if x.Path == "task/submit" {
			stillThere = true
		}
	}
	add("④读者面（正控）：实现件读全 ⇒ 该命令不再列缺读者", !stillThere, "")

	// 面⑤ 反读面（按命令）· 成对负控：impl 按取值读但 usage 没列 ⇒ 列；usage 列了 ⇒ 不再列。
	d = frpMkFixture(filepath.Join(base, "nousage_missing"))
	pm = filepath.Join(d, frpPKGRel, "main.go")
	t5 := strings.Replace(frpRead(pm),
		"\t\t\tpassthrough: true,\n\t\t},\n\t}\n}",
		"\t\t\tpassthrough: true,\n\t\t},\n"+
			"\t\t{\n\t\t\tpath:  []string{\"probe\", \"x\"},\n"+
			"\t\t\tusage: \"zerg probe x\",\n\t\t\trun:   cmdProbeNoUsage,\n\t\t},\n\t}\n}", 1)
	t5 += "\nfunc cmdProbeNoUsage() { _ = inv.flagVal(\"--zz-read\") }\n"
	_ = os.WriteFile(pm, []byte(t5), 0o644)
	nu, _ := frpNoUsageFace(d)
	hitNU := false
	for _, x := range nu {
		if x.Path == "probe/x" && x.Flag == "--zz-read" {
			hitNU = true
		}
	}
	add("⑤反读面（负控）：实现按取值读但 usage 没列 ⇒ 列出该命令", hitNU, "")

	d = frpMkFixture(filepath.Join(base, "nousage_ok"))
	pm = filepath.Join(d, frpPKGRel, "main.go")
	t6 := strings.Replace(frpRead(pm),
		"\t\t\tpassthrough: true,\n\t\t},\n\t}\n}",
		"\t\t\tpassthrough: true,\n\t\t},\n"+
			"\t\t{\n\t\t\tpath:  []string{\"probe\", \"x\"},\n"+
			"\t\t\tusage: \"zerg probe x [--zz-read <值>]\",\n\t\t\trun:   cmdProbeNoUsage,\n\t\t},\n\t}\n}", 1)
	t6 += "\nfunc cmdProbeNoUsage() { _ = inv.flagVal(\"--zz-read\") }\n"
	_ = os.WriteFile(pm, []byte(t6), 0o644)
	nu2, _ := frpNoUsageFace(d)
	stillNU := false
	for _, x := range nu2 {
		if x.Path == "probe/x" {
			stillNU = true
		}
	}
	add("⑤反读面（正控）：usage 列了该旗标 ⇒ 该命令不再列", !stillNU, "")

	// 面⑥ 运行期用法行面（按命令）· 成对负控：运行期用法行漏列命令树旗标 ⇒ 列；列全 ⇒ 不再列。
	rtFrom := "			passthrough: true,\n		},\n	}\n}"
	rtTo := "			passthrough: true,\n		},\n" +
		"		{\n			path:  []string{\"probe\", \"x\"},\n" +
		"			usage: \"zerg probe x [--zz-a <v>] [--zz-b <v>]\",\n			run:   cmdProbeRT,\n		},\n	}\n}"
	rtFixture := func(sub, rtLine string) string {
		d := frpMkFixture(filepath.Join(base, sub))
		pm := filepath.Join(d, frpPKGRel, "main.go")
		s := strings.Replace(frpRead(pm), rtFrom, rtTo, 1)
		s = strings.Replace(s, "case \"--desc\", \"--slice-id\":",
			"case \"--desc\", \"--slice-id\", \"--zz-a\", \"--zz-b\":", 1)
		_ = os.WriteFile(pm, []byte(s), 0o644)
		pp := filepath.Join(d, frpPKGRel, "family_probe.go")
		_ = os.WriteFile(pp, []byte(frpRead(pp)+
			"\nfunc cmdProbeRT(inv *invocation, stdout, stderr io.Writer) int {\n"+
			"	fmt.Fprintln(stderr, \""+rtLine+"\")\n	return 0\n}\n"), 0o644)
		return d
	}

	d = rtFixture("rt_missing", frpRTMarker+" probe x [--zz-a <v>]")
	_, _, _, _, _, _, _, rdRT, _, _ := frpCompute(d)
	hitRT := false
	for _, x := range rdRT {
		if x.Command == "probe/x" {
			for _, f := range x.TreeOnly {
				if f == "--zz-b" {
					hitRT = true
				}
			}
		}
	}
	add("⑥运行期用法行面（负控）：运行期用法行漏列命令树旗标（--zz-b）⇒ 点名该命令", hitRT, "")

	d = rtFixture("rt_ok", frpRTMarker+" probe x [--zz-a <v>] [--zz-b <v>]")
	_, _, _, _, _, _, _, rdRT2, _, _ := frpCompute(d)
	stillRT := false
	for _, x := range rdRT2 {
		if x.Command == "probe/x" {
			stillRT = true
		}
	}
	add("⑥运行期用法行面（正控）：运行期用法行把命令树旗标列全 ⇒ 该命令不再列", !stillRT, "")

	// ── 面⑦ 声明面 ⇔ 用法串（按命令 · **进退码** · 零豁免）· 成对负控（合成夹具 · 仓外 tmpdir）──
	//   ★ 这是任务单「仓外夹具里造一个『旗标注册了但用法串未列』的态 ⇒ 必报红并点名旗标」那一格。
	declRoot := func(sub, usage, extra string) string {
		d := frpMkFixture(filepath.Join(base, sub))
		pm := filepath.Join(d, frpPKGRel, "main.go")
		s := strings.Replace(frpRead(pm),
			"			passthrough: true,\n		},\n	}\n}",
			"			passthrough: true,\n		},\n"+
				"		{\n			path:  []string{\"probe\", \"decl\"},\n"+
				"			usage: \""+usage+"\",\n"+
				extra+
				"			run:   cmdProbeDecl,\n		},\n	}\n}", 1)
		_ = os.WriteFile(pm, []byte(s), 0o644)
		return d
	}
	declViols := func(sub, usage, extra string) []frpViol {
		v7, _, _, _, _, _, _, _, _, _ := frpCompute(declRoot(sub, usage, extra))
		return v7
	}
	// 甲1 机器面：声明 `machine:` 而用法串不写 `--node` ⇒ 必红且**点名 --node**（本单主病那一类）。
	v7 := declViols("decl_machine_neg", "zerg probe decl", "			machine: machineNodeName,\n")
	add("⑦声明面（负控 · 机器面）：`machine:` 声明了而用法串没写 `--node` ⇒ 判红且**点名 --node**",
		hasViol(v7, "声明未列", "--node"), "")
	// 甲1 正控：用法串写了 `--node <机>` ⇒ 不再列（且机器面一条都不出）。
	v7 = declViols("decl_machine_ok", "zerg probe decl [--node <机>]", "			machine: machineNodeName,\n")
	machRed := false
	for _, x := range v7 {
		if x.Face == "声明未列" && x.Flag == "--node" {
			machRed = true
		}
	}
	add("⑦声明面（正控 · 机器面）：用法串写了 `--node` ⇒ 不再列", !machRed, "")
	// 甲2 字段面：`fields:` 非空而用法串不写 `--json` ⇒ 必红且点名 --json。
	v7 = declViols("decl_fields_neg", "zerg probe decl", "			fields: []string{\"a\"},\n")
	add("⑦声明面（负控 · 字段面）：`fields:` 非空而用法串没写 `--json` ⇒ 判红且**点名 --json**",
		hasViol(v7, "声明未列", "--json"), "")
	v7 = declViols("decl_fields_ok", "zerg probe decl [--json <字段>]", "			fields: []string{\"a\"},\n")
	jsonRed := false
	for _, x := range v7 {
		if x.Face == "声明未列" && x.Flag == "--json" {
			jsonRed = true
		}
	}
	add("⑦声明面（正控 · 字段面）：用法串写了 `--json` ⇒ 不再列", !jsonRed, "")
	// 甲3 危险档面：`danger:` 非空而用法串既无 `--dry-run` 也无 `--yes` ⇒ 必红且点名。
	v7 = declViols("decl_danger_neg", "zerg probe decl", "			danger: &dangerSpec{dangerD2, \"x\", \"y\", \"z\", true, dangerScopeRepo},\n")
	add("⑦声明面（负控 · 危险档面）：`danger:` 非空而用法串两枚都没有 ⇒ 判红且**点名 --dry-run|--yes**",
		hasViol(v7, "声明未列", "--dry-run|--yes"), "")
	v7 = declViols("decl_danger_ok", "zerg probe decl [--dry-run]", "			danger: &dangerSpec{dangerD2, \"x\", \"y\", \"z\", true, dangerScopeRepo},\n")
	dangRed := false
	for _, x := range v7 {
		if x.Face == "声明未列" && x.Flag == "--dry-run|--yes" {
			dangRed = true
		}
	}
	add("⑦声明面（正控 · 危险档面）：用法串写了 `--dry-run` ⇒ 不再列", !dangRed, "")

	// ── 面⑧ 裸形态登记面（甲 的镜像 · 布尔旗标漏登记 · v1.3.0）· 成对负控 ──
	//   负控：用法串加一枚**裸形态**旗标、解析面不上户口 ⇒ 必红且点名（v1.2.0 此态 rc=0 = 盲区）。
	//   正控：同一枚在 `case a == "…"` 上户口 ⇒ 不再列（证「不是一律红」）。
	bareFixture := func(sub string, register bool) []frpViol {
		d := frpMkFixture(filepath.Join(base, sub))
		pm := filepath.Join(d, frpPKGRel, "main.go")
		s := strings.Replace(frpRead(pm), "[--all]", "[--all] [--zz-bool]", 1)
		if register {
			s = strings.Replace(s, "case a == \"--all\":",
				"case a == \"--all\":\n		case a == \"--zz-bool\":", 1)
		}
		_ = os.WriteFile(pm, []byte(s), 0o644)
		v8, _, _, _, _, _, _, _, _, _ := frpCompute(d)
		return v8
	}
	add("⑧裸形态（负控 · 布尔旗标漏登记）：usage 写着 `--zz-bool`、解析面没上户口 ⇒ 判红且**点名 --zz-bool**",
		hasViol(bareFixture("bare_unreg", false), frpFaceBare, "--zz-bool"), "")
	add("⑧裸形态（正控 · 同一枚上户口）：`case a == \"--zz-bool\"` 在位 ⇒ 不再列（✗ 不是一律红）",
		!hasViol(bareFixture("bare_reg", true), frpFaceBare, "--zz-bool"), "")

	// ── 面⑧ 读者侧（v1.8.0 · GAP-20261029-01）· 成对负控 ──
	//   负控：实现按存在性读一枚**解析面不认、usage 也没列**的旗标（`--pick` 同形：usage 不提它，
	//        所以⑧ 的用法串侧从取数面就看不见）⇒ 必红点名。这正是删掉登记后 rc=0 的那条路。
	//   正控：同一枚补回 `case a == "…"` ⇒ 不再列（证「不是一律红」）。
	readBareFixture := func(sub string, register bool) []frpViol {
		d := frpMkFixture(filepath.Join(base, sub))
		pm := filepath.Join(d, frpPKGRel, "main.go")
		s := frpRead(pm)
		if register {
			s = strings.Replace(s, "case a == \"--all\":",
				"case a == \"--all\":\n		case a == \"--zz-pick\":", 1)
		}
		_ = os.WriteFile(pm, []byte(s), 0o644)
		pp := filepath.Join(d, frpPKGRel, "family_probe.go")
		_ = os.WriteFile(pp, []byte(frpRead(pp)+
			"\nfunc cmdProbePick(inv *invocation) int {\n	if inv.hasFlag(\"--zz-pick\") {\n	}\n	return 0\n}\n"), 0o644)
		v8b, _, _, _, _, _, _, _, _, _ := frpCompute(d)
		return v8b
	}
	add("⑧读者侧（负控 · 布尔登记被删而实现仍读 · usage 不列）：`--zz-pick` 解析面不认 ⇒ 判红且**点名 --zz-pick**",
		hasViol(readBareFixture("bare_read_unreg", false), frpFaceBare, "--zz-pick"), "")
	add("⑧读者侧（正控 · 同一枚补回登记）：`case a == \"--zz-pick\"` 在位 ⇒ 不再列（✗ 不是一律红）",
		!hasViol(readBareFixture("bare_read_reg", true), frpFaceBare, "--zz-pick"), "")

	// ── 面⑨ 取值收值面（usage 带值位 ⇒ 解析面必须真收值 · v1.4.0）· 成对负控 ──
	//   负控甲：usage 写取值形态（`<值>`）、case 只置布尔（= `--direct` 旧形态）⇒ 必红且点名。
	//   正控甲：同一枚改成真收值 ⇒ 不再列（证「不是一律红」）。
	//   负控乙：usage 写裸形、case 却按取值收（会吞后面的位置参数）⇒ 必红且点名。
	//   正控乙：同一枚只置布尔 ⇒ 不再列。
	valFixture := func(sub, flag, usageTail, armBody string) []frpViol {
		d := frpMkFixture(filepath.Join(base, sub))
		pm := filepath.Join(d, frpPKGRel, "main.go")
		s := strings.Replace(frpRead(pm), "[--all]", "[--all] ["+flag+usageTail+"]", 1)
		s = strings.Replace(s, "case valueFlagName(a) != \"\":",
			"case a == \""+flag+"\":\n"+armBody+"\n		case valueFlagName(a) != \"\":", 1)
		_ = os.WriteFile(pm, []byte(s), 0o644)
		v9, _, _, _, _, _, _, _, _, _ := frpCompute(d)
		return v9
	}
	// 负控①：取值形态 × 只置布尔（静默吞值）⇒ 必红点名 --zz-val
	add("⑨取值收值面（负控 · 取值形态只置布尔）：usage 写 `--zz-val <值>`、case 只 `kvSet(…,\"true\")` ⇒ 判红且**点名 --zz-val**",
		hasViol(valFixture("val_bool", "--zz-val", " <值>", "			inv.kvSet(\"--zz-val\", \"true\")"), frpFaceValue, "--zz-val"), "")
	// 正控①：同一枚真收值（写进 kv）⇒ 不再列
	add("⑨取值收值面（正控 · 同一枚真收值）：case 改成 `setValueFlag(\"--zz-val\", args[i])` ⇒ 不再列（✗ 不是一律红）",
		!hasViol(valFixture("val_real", "--zz-val", " <值>", "			inv.setValueFlag(\"--zz-val\", args[i])"), frpFaceValue, "--zz-val"), "")
	// 负控②：裸形态 × 按取值收（吞位置参数）⇒ 必红点名 --zz-raw
	add("⑨取值收值面（负控 · 裸形态却收值）：usage 只写 `--zz-raw`、case 却 `kvSet(\"--zz-raw\", args[i])` ⇒ 判红且**点名 --zz-raw**",
		hasViol(valFixture("bare_takes", "--zz-raw", "", "			inv.kvSet(\"--zz-raw\", args[i])"), frpFaceBareVal, "--zz-raw"), "")
	// 正控②：同一枚只置布尔 ⇒ 不再列
	add("⑨取值收值面（正控 · 裸形态只置布尔）：case 是 `kvSet(\"--zz-raw\", \"true\")` ⇒ 不再列",
		!hasViol(valFixture("bare_bool", "--zz-raw", "", "			inv.kvSet(\"--zz-raw\", \"true\")"), frpFaceBareVal, "--zz-raw"), "")
	// ⑨ 分隔符面：`[` / `（` / 反引号 必须算裸形分界（六枚**已知假阳**不再被判成取值形态）；
	//   反面：真值位（`<…>` / `=`）仍必须判成取值形态（证「不是把判据整面掰断」）。
	type sepCase struct {
		usage, flag string
		wantForm    bool // 该串里**每一处**该旗标都应得的 frpValueForm 结论
	}
	sepCases := []sepCase{
		{`zerg build show <件> | --all [--json <字段>]`, "--all", false},
		{`zerg dev check --syntax [--file <仓内相对 .go 件>]… | [--pkg <包>]…`, "--syntax", false},
		{`zerg gate reap --stale [--dry-run | --yes] [--json <字段>]`, "--stale", false},
		{`zerg gate find <片段> [--json <字段>] | zerg gate find --uncertain [--json <字段>]`, "--uncertain", false},
		{"zerg gate progress [--dir <目录> | --last] [--list]（`--last` **按最新写入挑**）", "--last", false},
		{`zerg dev verify [--gate [--human-approval <名>]] [--dry-run | --yes]`, "--gate", false},
		{`zerg agent ping <机器名> [--direct <host:port>]`, "--direct", true},
		{`zerg gate results --dir=<目录>`, "--dir", true},
	}
	sepOK, sepMiss := true, ""
	for _, sc := range sepCases {
		seen := false
		for _, loc := range frpFlagRE.FindAllStringSubmatchIndex(sc.usage, -1) {
			if sc.usage[loc[2]:loc[3]] != sc.flag {
				continue
			}
			seen = true
			if frpValueForm(sc.usage, loc[3]) != sc.wantForm {
				sepOK = false
				sepMiss += sc.flag + " "
			}
		}
		if !seen {
			sepOK = false
			sepMiss += sc.flag + "(未命中) "
		}
	}
	add("⑨分隔符面（`[` / `（` / 反引号 算裸形分界）：六枚已知假阳（--all --gate --last --stale --syntax --uncertain）不再判成取值形态 · 真值位（--direct <host:port> / --dir=…）仍判成取值",
		sepOK, "失配："+sepMiss)
	// ⑨ 判法精确（✗ 子串匹配）：臂是 `--zz-px` 的收值臂 ⇒ `--zz-p` 不得借它过判。
	byF := map[string][]string{"--zz-px": {`inv.setValueFlag("--zz-px", args[i])`}}
	byK := map[string][]string{"--zz-px": {`inv.kvSet("--zz-px", args[i])`}}
	add("⑨取值收值面（判法精确 · ✗ 子串）：`--zz-px` 的收值臂 ⇒ `--zz-p` 判不收值、`--zz-px` 判收值（`--direct` / `--directx` 必分）",
		!frpFlagConsumes(byF, byK, "--zz-p") && frpFlagConsumes(byF, byK, "--zz-px"), "")

	// ── 面④/⑤ 存量棘轮（只许下调）· 成对负控（合成夹具 + 临时冻结表 · 跑完**还原**）──
	//   正控：该命令的读者面项**全在冻结表里** ⇒ 不判红（且计入存量豁免）。
	//   负控：冻结表**漏收一项** ⇒ 判红并**点名**该旗标（棘轮：新出现即红）。
	rstSaved := frpEXEMPT
	defer func() { frpEXEMPT = rstSaved }()
	d = frpMkFixture(filepath.Join(base, "ratchet_ok"))
	frpEXEMPT = map[frpKey]string{
		{Face: frpFaceReader, Flag: "--all", Where: "task/submit"}:      "自检夹具 · 正控",
		{Face: frpFaceReader, Flag: "--desc", Where: "task/submit"}:     "自检夹具 · 正控",
		{Face: frpFaceReader, Flag: "--slice-id", Where: "task/submit"}: "自检夹具 · 正控",
	}
	vRT, exRT, _, _, _, _, _, _, _, _ := frpCompute(d)
	exHits := 0
	for _, k := range exRT {
		if frpIsRatchetFace(k.Face) {
			exHits++
		}
	}
	add("⑩棘轮（正控 · 面④读者面）：读者面项全在冻结表里 ⇒ 不判红、计入存量豁免",
		!hasViol(vRT, frpFaceReader, "--slice-id") && exHits == 3, "")
	frpEXEMPT = map[frpKey]string{
		{Face: frpFaceReader, Flag: "--all", Where: "task/submit"}:  "自检夹具 · 负控",
		{Face: frpFaceReader, Flag: "--desc", Where: "task/submit"}: "自检夹具 · 负控",
	}
	vRT2, _, _, _, _, _, _, _, _, _ := frpCompute(d)
	add("⑪棘轮（负控 · 面④读者面）：冻结表漏收一项（--slice-id）⇒ 判红且**点名**",
		hasViol(vRT2, frpFaceReader, "--slice-id"), "")

	// ── ⑫–⑯ 面⑩ 收值/读取面（负控自证 · 夹具逐字取自仓外 `proto73/fix/`）──
	// 口径：green_all 0 命中；三组 red_* 各恰好 1 命中。判据一旦回退成「恒 0」，⑬⑭⑮ 立刻红。
	errStr := func(e error) string {
		if e != nil {
			return e.Error()
		}
		return ""
	}
	sinkN := func(h []frpSinkHit, rule string) int {
		n := 0
		for _, x := range h {
			if x.Rule == rule {
				n++
			}
		}
		return n
	}
	hGreen, eGreen := frpSinkFace(frpMkSinkFixture(filepath.Join(base, "sink_green"), frpSinkCmdGreen))
	add("⑫面⑩ 负控（green_all）：干净树 ⇒ **0 命中**（判据不是恒红）",
		eGreen == nil && len(hGreen) == 0, errStr(eGreen))
	hJ1, eJ1 := frpSinkFace(frpMkSinkFixture(filepath.Join(base, "sink_j1"), frpSinkCmdWrongSink))
	add("⑬面⑩ 负控 J1（red_wrong_sink · E1 `--desc` 真例）：解析面落 inv.desc、读者按 inv.kv[\"--desc\"] 取 ⇒ **恰好 1 命中**",
		eJ1 == nil && len(hJ1) == 1 && sinkN(hJ1, frpSinkJ1) == 1 && hJ1[0].Flag == "--desc", errStr(eJ1))
	hJ3, eJ3 := frpSinkFace(frpMkSinkFixture(filepath.Join(base, "sink_j3"), frpSinkCmdBoolDead))
	add("⑭面⑩ 负控 J3（red_bool_dead）：裸布尔 `--zz-bool` 只置 \"true\"、全包零读者 ⇒ **恰好 1 命中**",
		eJ3 == nil && len(hJ3) == 1 && sinkN(hJ3, frpSinkJ3) == 1 && hJ3[0].Flag == "--zz-bool", errStr(eJ3))
	hJ4, eJ4 := frpSinkFace(frpMkSinkFixture(filepath.Join(base, "sink_j4"), frpSinkCmdUnreachable))
	add("⑮面⑩ 负控 J4（red_unreachable）：读者按字面读了 `--approval`、解析面不认 ⇒ **恰好 1 命中**",
		eJ4 == nil && len(hJ4) == 1 && sinkN(hJ4, frpSinkJ4) == 1 && hJ4[0].Flag == "--approval", errStr(eJ4))
	rootROBase := frpMkFixture(filepath.Join(base, "sink_report_only_base"))
	vBase, _, _, _, _, _, _, _, _, eBase := frpCompute(rootROBase)
	rcBase := frpRun(io.Discard, rootROBase, false)
	rootRO := filepath.Join(base, "sink_report_only")
	dRO := filepath.Join(rootRO, frpPKGRel)
	_ = os.MkdirAll(dRO, 0o755)
	_ = os.WriteFile(filepath.Join(dRO, "main.go"), []byte(frpFixtureMain+frpSinkInjectJ1), 0o644)
	_ = os.WriteFile(filepath.Join(dRO, "family_probe.go"), []byte(frpFixtureExtra), 0o644)
	vRO, _, _, _, cRO, _, _, _, _, eRO := frpCompute(rootRO)
	rcRO := frpRun(io.Discard, rootRO, false)
	add("⑯面⑩ 只报告档（tri-report）：注进一枚 J1 真例 ⇒ 命中 ≥1、**viol 与基线逐条相同、rc 不变**",
		eRO == nil && eBase == nil && cRO.SinkErr == "" && sinkN(cRO.Sink, frpSinkJ1) == 1 && len(vRO) == len(vBase) && rcRO == rcBase,
		fmt.Sprintf("命中=%d viol=%d(基线 %d) rc=%d(基线 %d)", len(cRO.Sink), len(vRO), len(vBase), rcRO, rcBase))

	// ── ⑰–⑲ 共享派发 Run 的分支归属（v1.7.0 · GAP-20261029-02）──
	//   ⑰ 病灶反例：共享 run: 里 a 支读 --zz-a、b 支读 --zz-b ⇒ a 支那枚**不许**摊给 b 支。
	//   ⑱ 零回归：单命令 run: 的闭包必须与旧口径 frpRevReach 逐函数逐字相同。
	//   ⑲ 不许靠扩豁免转绿：EXEMPT 冻结表条数 ≤ 64。
	shBodies := map[string][2]string{
		"zzShared": {"zz_shared.go", "\tswitch act {\n\tcase \"a\":\n\t\t_ = inv.flagVal(\"--zz-a\")\n\tcase \"b\":\n\t\t_ = inv.flagVal(\"--zz-b\")\n\t}\n"},
	}
	scB := frpRevScope(shBodies, "zzShared", "zz/b", true)
	scA := frpRevScope(shBodies, "zzShared", "zz/a", true)
	bodyB, bodyA := scB.Fn["zzShared"], scA.Fn["zzShared"]
	add("⑰共享派发族（分支归属）：b 支闭包只留本支的 `--zz-b`、**不含** a 支的 `--zz-a`（旧口径整族摊派 ⇒ 两枚都算）",
		scB.Precise && scA.Precise && strings.Contains(bodyB, "--zz-b") && !strings.Contains(bodyB, "--zz-a") &&
			strings.Contains(bodyA, "--zz-a") && !strings.Contains(bodyA, "--zz-b"), "")
	soloBodies := map[string][2]string{
		"zzSolo":       {"zz_solo.go", "\t_ = inv.flagVal(\"--zz-solo\")\n\tzzSoloHelper(inv)\n"},
		"zzSoloHelper": {"zz_solo.go", "\t_ = inv.flagVal(\"--zz-help\")\n"},
	}
	scSolo := frpRevScope(soloBodies, "zzSolo", "zz/solo", false)
	reachSolo := frpRevReach(soloBodies, "zzSolo")
	sameSolo := scSolo.Precise && len(scSolo.Fn) == len(reachSolo)
	for f := range reachSolo {
		if scSolo.Fn[f] != soloBodies[f][1] {
			sameSolo = false
		}
	}
	add("⑱单命令 run: 零回归：shared=false 的闭包与旧口径 frpRevReach 逐函数逐字相同", sameSolo, "")
	add("⑲冻结表不因收窄暴涨（✗ 靠扩豁免转绿）：EXEMPT ≤ 64 条", len(frpEXEMPT) <= 64,
		fmt.Sprintf("现 %d 条", len(frpEXEMPT)))

	// ── ⑳–㉒ 派发层公共读点 vs 族内读点（v1.8.1 · GAP-20261029-02）──
	nuCommon, eCommon := frpNoUsageFace(frpMkDispatchCommonFixture(filepath.Join(base, "disp_common"), "common"))
	add("⑳派发层公共读点：共享 run: 的 switch 外读点**聚合成 1 条**（Soft · 覆盖全族），✗ 逐命令摊出假红",
		eCommon == nil && len(nuCommon) == 1 && nuCommon[0].Flag == "--zz-disp" && nuCommon[0].Soft &&
			nuCommon[0].Cover == 2,
		fmt.Sprintf("err=%v 命中=%+v", eCommon, nuCommon))
	nuArm, eArm := frpNoUsageFace(frpMkDispatchCommonFixture(filepath.Join(base, "disp_arm"), "arm"))
	add("㉑对照（臂内读点不降档）：`--zz-disp` 只在 `case 臂` 内 ⇒ 仍按命令判红（1 条 · ✗ Soft）",
		eArm == nil && len(nuArm) == 1 && nuArm[0].Path == "probe/a" && nuArm[0].Arm == "a" && !nuArm[0].Soft,
		fmt.Sprintf("err=%v 命中=%+v", eArm, nuArm))
	nuDoc, eDoc := frpNoUsageFace(frpMkDispatchCommonFixture(filepath.Join(base, "disp_doc"), "doc"))
	add("㉒对照（族内任一条列出即算已列）：probe/a 的 usage 列出公共读点 ⇒ 不再点名（0 条）",
		eDoc == nil && len(nuDoc) == 0, fmt.Sprintf("err=%v 命中=%+v", eDoc, nuDoc))

	bad := 0
	for _, c := range checks {
		if !c.ok {
			bad++
		}
	}
	fmt.Fprintf(stdout, "门73 自检（成对负控 · 合成夹具）：断言 %d 条 · 失败 %d 条\n", len(checks), bad)
	for _, c := range checks {
		tag := "PASS"
		tail := ""
		if !c.ok {
			tag = "FAIL"
			det := c.det
			if len([]rune(det)) > 400 {
				det = string([]rune(det)[:400])
			}
			tail = "  ⇐ " + det
		}
		fmt.Fprintf(stdout, "  %s %s%s\n", tag, c.name, tail)
	}
	if bad > 0 {
		return 1
	}
	return 0
}

// frpSortedExemptJoined —— `--list-rules` 尾行（`面/旗标` · sorted）。
func frpSortedExemptJoined() string {
	keys := make([]frpKey, 0, len(frpEXEMPT))
	for k := range frpEXEMPT {
		keys = append(keys, k)
	}
	frpSortKeys(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		label := k.Face + "/" + k.Flag
		if k.Where != "" {
			label += "@" + k.Where
		}
		parts[i] = label
	}
	return strings.Join(parts, " · ")
}

// flagRegistryParityGateMain —— 入口（= py `main()`）。
func flagRegistryParityGateMain(stdout, stderr io.Writer, argv []string) int {
	rootOpt := ""
	jsonFlag, selfTest, listRules, help := false, false, false, false
	var positionals []string
	for k := 0; k < len(argv); k++ {
		a := argv[k]
		switch {
		case a == "-h" || a == "--help":
			help = true
		case a == "--self-test":
			selfTest = true
		case a == "--list-rules":
			listRules = true
		case a == "--json":
			jsonFlag = true
		case a == "--root":
			if k+1 >= len(argv) {
				frpUsageErr(stderr, "argument --root: expected one argument")
				return 2
			}
			k++
			rootOpt = argv[k]
		case strings.HasPrefix(a, "--root="):
			rootOpt = a[len("--root="):]
		case strings.HasPrefix(a, "-") && a != "-":
			frpUsageErr(stderr, "unrecognized arguments: "+a)
			return 2
		default:
			positionals = append(positionals, a)
		}
	}
	if help {
		io.WriteString(stdout, frpHelpText)
		return 0
	}
	if len(positionals) > 1 {
		frpUsageErr(stderr, "unrecognized arguments: "+strings.Join(positionals[1:], " "))
		return 2
	}
	if selfTest {
		return frpSelfTest(stdout)
	}
	if listRules {
		fmt.Fprintln(stdout, frpRules)
		fmt.Fprintf(stdout, "退码：%s\n", frpRCS)
		fmt.Fprintf(stdout, "存量豁免 %d 项：%s\n", len(frpEXEMPT), frpSortedExemptJoined())
		fmt.Fprintln(stdout, "面④ 读者面（按命令 · 棘轮 · 进退码）：RULES 末句 —— "+
			"「某命令 usage 串里的旗标 ⇒ 该命令的实现件必读」（缺口账 `GAP-20260927-325`）")
		fmt.Fprintln(stdout, "面⑤ 反读面（按命令 · 棘轮 · 进退码 · 缺口账 `GAP-20261005-15`）：RULES 末句 —— "+
			"「某命令实现按取值读了某旗标 ⇒ 该命令的 usage 串必列它」（面④ 的另一向）")
		fmt.Fprintln(stdout, "面⑥ 运行期用法行面（按命令 · 报告档 · 不进退码 · 缺口账 `GAP-20260928-183`）："+
			"件内运行期 stderr 用法行的旗标集 ⟷ 面① 命令树同命令用法串旗标集（双向对拍）")
		fmt.Fprintln(stdout, "面⑧ 裸形态登记面（进退码 · 甲 的镜像 · 布尔旗标 · v1.3.0）："+
			"usage 里只以裸形态出现的 `--flag` 必在解析面（名字表 ∪ 专用 case）—— 治「布尔旗标 usage 写着、"+
			"解析面没上户口 ⇒ 真给就退 2『未知旗标』」（透传命令不计 · ✗ 白名单 · ✗ 宽松匹配）")
		fmt.Fprintln(stdout, "面⑨ 取值收值面（进退码 · 零豁免 · v1.4.0 · 甲/⑧ 的第三处盲区）："+
			"usage 带值位（`<x>` / `host:port` / `=`）的旗标 ⇒ 解析面那枚 case **必须真收值**（只置布尔 = 静默吞值）；"+
			"usage 只写裸形的旗标 ⇒ 解析面**只能**置布尔（收值 = 吞位置参数）。"+
			"治「`--direct <host:port>` 只 `kvSet(\"true\")` 而门 rc=0 照绿」那一类（名字表成员走共用收值臂 · ✗ 白名单 · ✗ 子串匹配）")
		return 0
	}
	root := "."
	if rootOpt != "" {
		root = rootOpt
	} else if len(positionals) == 1 {
		root = positionals[0]
	}
	return frpRun(stdout, root, jsonFlag)
}
