package main

import (
	"fmt"
	"io"
	"strings"
)

// posarity.go —— 位置参数元数的**唯一登记表**（`R-7` 收口 · `GAP-20261029-11`）。
//
// 病根（修前现读实据）：`command.arity` 只有 `none` / `any` 两档，`any` 是「本版不数基数，
// 照旧放行」的同义词 ⇒ `zerg model show X EXTRA`、`zerg chat model <会话> <模型名>` 这类
// 「多给了一枚」的调用被**静默吞**：rc=0、照常执行、用户以为参数生效。
//
// 治法（**一处**收口，不逐条命令各写一遍）：dispatch 在起命令之前，拿本表声明的上限对比
// `inv.args` 的真实条数 —— 多出来的逐项点名 + `rc=2` + **不执行原命令**（零副作用）。
//
// 三态（硬约束）：
//
//	① 正常（`len(inv.args) <= 上限`）        ⇒ 原样交给命令，本闸不改变任何行为、不写一个字节；
//	② 多余（`len(inv.args) >  上限`）        ⇒ `rc=2` + stderr 首行逐项点名 `多余位置参数 "…" "…"`；
//	③ 声明读不到（闭集外 / `any` 未落账）    ⇒ `rc=8`（fail-closed —— 「读不到」不许当绿）。
//
// 变长命令（`work run <包>…` / `gap regress <件>…` 一类）**按既有机制放行**：
// `arity: "any"` 是命令树里既有的「收位置参数、不数基数」声明 —— 本表 `posArityExempt` 给它
// 逐条记一笔理由，闸见 `any` + 在案 ⇒ 不数基数、原样放行（与修前逐字相同）。
//
// 存量棘轮：`any` 但**没有**数出基数的命令，逐条进 `posArityExempt`（理由写死）。
// `TestPosArityRatchet` 保证新增命令不许绕过：只要 `arity: "any"`，就必须在两张表之一里落账。
// 白名单只减不增 —— 每数清一条，就从 exempt 挪进 decl（判据不放宽）。
//
// ★ 第四格（`posAritySlotTaken`）：**数量够**也可能没人读 —— 选择器旗标（`chat model --session
// <id>`）一给就把第 1 个位置槽占掉，此时再给位置参数在命令侧被静默丢掉（修前 rc=0、changed=false）。
// 这一档按「槽已没了」处理：上限按 0 算 ⇒ 多余的逐项点名 + rc=2，判词里点名那枚占槽旗标。

// posArityVariadic —— 声明「收任意个位置参数」的哨兵值（只在本表内部用）。
const posArityVariadic = -1

// posArityDecl —— 逐条命令吸收的位置参数**上限**（数出来的，不是从散文反推）。
// 0 = 不收位置参数；n>0 = 至多 n 个；负值 = 变长（本表一条也没有，变长一律走 exempt）。
var posArityDecl = map[string]int{
	"chat recall":       1, // S16/父代 2026-12-09：一个会话 id（--grep 是旗标，不占位置槽）
	"task steps":        1, // E6b：一个任务 id
	"task step add":     1, // E6d：一个任务 id
	"task step done":    1, // E6d：一个任务 id
	"egg engine-swap":   2, // E4：两枚位置参数（卵包 · 新引擎源目录）
	"flow review-input": 1,
	"flow review":       1,
	"flow run":          1,
	// —— agent ——
	"agent bench":   1,
	"agent engines": 1,
	"agent logs":    1,
	"agent models":  1,
	"agent ping":    2,
	"agent probe":   1,
	"agent show":    1,
	"agent slots":   1,
	// —— apply ——
	// ★ 危险档（D3）：这一格同时是「本闸判它」的登记（见 `posArityGateApplies`）——
	//   handler 只读 `inv.args[0]`，多给一枚在修前被静默忽略（先读意图件再四层校验，读写都白做）。
	"apply": 1,
	// —— approve ——
	"approve show":        1,
	"approve verify-plan": 1,
	// —— archive ——
	"archive mount":  1,
	"archive verify": 1,
	// —— atlas ——
	"atlas show": 1,
	// —— build ——
	"build show": 1,
	// —— calib ——
	"calib show": 1,
	// —— chat ——
	// ★ `chat compact` / `chat model` 都是危险档：decl 那格 = 「本闸判它」（`posArityGateApplies`）。
	//   修前 dispatch 把危险档一把跳过 ⇒ 这两格是死代码：`chat model --session <id> <模型名>`
	//   实测 rc=0、模型没切（位置槽那一枚被静默丢掉）；`chat compact --session <id> <多余>`
	//   同为静默吞。现在都退 2 并逐项点名（零副作用，判在确认之前）。
	"chat":               1,
	"chat abort":         1,
	"chat alias rm":      1,
	"chat alias set":     1,
	"chat archive":       1,
	"chat compact":       1,
	"chat compact-log":   1,
	"chat compact-reset": 1,
	"chat edit":          1,
	"chat export":        1,
	"chat model":         1,
	"chat pin":           1,
	"chat regenerate":    1,
	"chat rename":        1,
	"chat show":          1,
	"chat verify":        1,
	// —— cocoon ——
	// `cocoon close` 危险档（D3）：handler 自己判 `len(inv.args) != 1`，但那是「给了几个」的
	// 自拒文案；decl 这一格让**闸先判**（同一句「多余位置参数」+ 逐项点名，与全库同形）。
	"cocoon bind":    2,
	"cocoon broker":  1,
	"cocoon close":   1,
	"cocoon inspect": 1,
	"cocoon logs":    1,
	"cocoon open":    1,
	// 2 = `status <id>` 与 `status verify <id>`（替身完整性复核 · 位置词，不是新旗标）。
	"cocoon status": 2,
	"cocoon tree":   1, // 2026-12-12：`[<茧 id>]` 可选（0 或 1）· 只读视图
	"cocoon graph":  1, // 同上
	// —— code ——
	"code blame":         1,
	"code callers":       1,
	"code denom-recount": 2,
	"code diff":          1,
	"code find":          1,
	"code json":          2,
	"code show":          1,
	// —— context ——
	"context show": 1,
	// —— core ——
	"core daemon": 1,
	// —— egg ——
	"egg doctor":      0,
	"egg info":        1,
	"egg describe":    1,
	"egg repo-export": 1,
	"egg repo-import": 1,
	"egg logs":        1,
	"egg show":        1,
	"egg sign":        3,
	"egg verify":      1,
	// —— eval ——
	"eval run-all": 2,
	"eval show":    1,
	// —— find ——
	"find": 1,
	// —— fs ——
	// `fs inspect` 收 **2** 枚位置参数（子命令 + 路径）：闭集 size/file/volume 由 handler 判，
	// 这里只钉「必须有且只有两枚」—— 多给/少给都在闸上退 2，✗ 让 handler 先撞。
	"fs inspect": 2,
	"fs read":    1,
	// —— gap ——
	// `gap diff` 危险档（D2 · `--out` 写报告件）：handler 判 `len(inv.args) != 2`，
	// decl 这一格让闸先判（多给第三枚 ⇒ 2 + 逐项点名，而不是让 handler 只说「要 2 枚」）。
	"gap diff":          2,
	"gap idea show":     1,
	"gap plan":          1,
	"gap receipt check": 1,
	"gap show":          1,
	// —— ledger ——
	// 两命令全走 flag、不收位置参数（arity=none）；decl 这一格让 posarity 闸先认「本闸管它」。
	// —— gate ——
	"gate baseline show": 1,
	"gate explain":       1,
	"gate find":          1,
	"gate seal verify":   1,
	// —— memory ——
	// `show <序号>` 只收一枚（另一路定位走 `--json`/`--target`，不收位置参数）。
	// 多给一枚 ⇒ 本闸退 2 并逐项点名（`zerg memory show 1 2` 不许静默吞）。
	// `memory rm` **不登记**：它是危险档（`danger != nil`）⇒ dispatch 本就不叫本闸
	// （见 `posarity_test.go` 的闸外棘轮）；它的多余位置参数由 handler 自己点名退 2。
	"memory show": 1,
	// —— model ——
	"model record probe":  1,
	"model record verify": 1,
	"model show":          1,
	"model verify":        1,
	// —— plan ——
	"plan check": 1,
	// —— port ——
	"port ls": 1,
	// —— publish ——
	"publish pending":   1,
	"publish preflight": 1,
	"publish tree has":  1,
	// —— resource ——
	"resource ls": 1,
	// —— review ——
	"review": 3,
	// —— signer ——
	"signer sign": 1,
	// —— skill ——
	"skill pin":     1, // L19=T10：只吸收一件技能名（`inv.args[0]`）；`--off` 是旗标不是位置参数
	"skill restore": 1, // L19=T10：只吸收一件已归档技能名（`inv.args[0]`）
	"skill show":    1,
	// —— task ——
	"task diff":      1,
	"task git":       1,
	"task logs":      1,
	"task show":      1,
	"task audit":     1,
	"task workspace": 1,
	// —— repo ——
	"repo objects": 1,
	// "repo log" 已改判透传型（passthrough: true · 旗标逐字交 git）⇒ 位置参数不按本表判。
	// —— search（2026-11-26 新族 · 2026-11-27 修正）——
	// ★ 曾把 arity 写成 exact(1) 塞进命令表：本版命令表闭集只有 none/any，exact(n) 必须由本表登记
	//   （main.go:998）。两处都写 ⇒ main 判「读不到」并退 8，实测 `zerg search files …` 直接拒执。
	//   现在：命令表不声明，基数只在本表落账一处。
	"search files":   1,
	"search content": 1,
	// worktree merge 是 exact(1)：位置参数 = 会话 id 或树名（2026-11-26 与 arity 同步登记）
	"worktree merge": 1,
	// —— worktree（只读面）——
	// `ls` 不收位置参数；`diff` 只收一枚（会话 id 或树名）。
	// —— trace ——
	"trace": 1,
	// —— watch ——
	"watch": 1,
	// —— web ——
	"web fetch":  1,
	"web search": 1,
}

// posArityExempt —— 存量白名单：`arity:"any"` 且**本闸不数基数**的命令 → 理由（逐条）。
//
// 三个桶（理由逐条可核，不许写「历史原因」四个字了事）：
//
//	· 变长：命令真收任意个位置参数（Join / range / `--` 后转发）⇒ 按既有 `any` 机制放行；
//	· 危险档（`danger != nil`）且**没在 decl 数出上限**：目标语义在 `guard.go` 一处
//	  （`inv.args[0]` 可当目标），且确认档缺失时本就 fail-closed 退 2 ⇒ 既有边界，本闸不判
//	  （`Q-154` 成对负控在案）。★ 危险档里**已登记上限**的由本闸真判 ——
//	  判据在 `posArityGateApplies`（登记即接管，`exempt` 对危险档仍是禁区）；
//	· 透传型（`passthrough`）：位置参数逐字交给被包的脚本（§6.3 S3）⇒ 既有边界，本闸不判。
//
// 桶外的条目 = 存量欠账（本版没数清），必须写明为什么；棘轮只许把它挪进 decl。
var posArityExempt = map[string]string{
	// —— chat（2026-11-26）：轮次/接续/恢复三面是只读快照，位置参数原样转给内部查询（变长）
	"chat events":   "只读快照：可选会话 id 作过滤，不给即全量（变长：按既有 arity:\"any\" 机制放行）",
	"chat handoffs": "只读快照：接续文档清单，可选会话 id 过滤（变长：同上）",
	"worktree diff": "只读面：位置参数是会话 id 或树名，arity 声明为 any（命令树那一格就是 any）⇒ 按既有 any 机制放行",
	"repo log":      "只读历史面：`-- <路径…>` 之后是变长路径（逐字交 git log）⇒ 位置参数上限无法数，按 any 机制放行（2026-11-26）",
	// —— ai ——
	"ai chat": "提示词按 `strings.Join(inv.args, \" \")` 拼接 —— 未加引号的多词提示是合法输入（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— archive ——
	"archive hash": "目标可多枚（`archiveExpandTargets(inv.args)` 逐枚展开）（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— ask ——
	"ask": "提示词按 `strings.Join(inv.args, \" \")` 拼接 —— 同上（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— egg mount 族（v3 直挂面 · 2026-11-22）——
	// `mount` 收「蛋件 + 挂载点」两枚、`unmount` 收一枚、`mounts` 不收；
	// 命令自己会点名校验（缺参/多参都 rc=2），本闸不数基数。
	"egg mount":   "两枚位置参数（蛋件/挂载点），命令侧自己点名缺参或多参（变长：按既有 `arity:\"any\"` 机制放行）",
	"egg unmount": "一枚位置参数（挂载点），命令侧自己点名（变长：按既有 `arity:\"any\"` 机制放行）",
	"egg mounts":  "无位置参数，命令侧不读 inv.args（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— chat ——
	"chat ask":    "提示词走 `chatPromptFromInv`（Join 全文）—— 同上（变长：按既有 `arity:\"any\"` 机制放行）",
	"chat search": "查询词按 `strings.Join(inv.args, \" \")` 拼接（变长：按既有 `arity:\"any\"` 机制放行）",
	"chat send":   "提示词走 `chatPromptFromInv`（Join 全文）（变长：按既有 `arity:\"any\"` 机制放行）",
	"chat steer":  "`<id>` 之后整段都是文字（`strings.Join(inv.args[1:], \" \")`）（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— code ——
	"code git-two-way": "`--` 之后的 git 参数逐字转发（`inv.args[1:]`）（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— gap ——
	"gap regress": "件路径可多枚（`for _, a := range inv.args`）（变长：按既有 `arity:\"any\"` 机制放行）",
	"gap reread":  "GAP id 可多枚（`gapIDsOf(inv)`）（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— help ——
	"help": "帮助主题可写 `族 动作` 两词（现读取首词出族级帮助；不拦）（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— job ——
	"job start": "`--` 之后的命令逐字转发（`args := inv.args`）（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— publish ——
	"publish set": "仓内路径可多枚（`for _, a := range inv.args`）（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— code（2026-11-29）：位置参数与 `--symbol` 两收，至多一枚
	"code context": "符号名可省（`--symbol` 两收）⇒ 位置参数至多 1 枚（变长：按既有 `arity:\"any\"` 机制放行）",
}

// posAritySlotRule —— 「给了这枚旗标，第 1 个位置槽就作废」的逐条规则（`GAP-20261029-11` 残留那一路）。
type posAritySlotRule struct {
	Flags  []string // 一给就占掉位置槽的旗标（按 `inv.kv` 判「给过没有」）
	Reason string   // 判词尾巴：为什么这里的位置参数没人读 + 应该改用哪枚旗标
}

// posAritySlotTaken —— 选择器旗标占槽登记表（`GAP-20261029-11` 的第二条路 · 2026-11-05 现读实据）。
//
// 病根（本闸修好后**仍在**的那一格）：`zerg chat model --session <id> <模型名>` 只给了一枚
// 位置参数 ⇒ 按 `posArityDecl` 的上限 1 是本闸眼里的「正好给满」，放行；可命令侧
// `chatSessionFromInv` 见 `--session` 就**先返回**、`inv.args[0]` 再没人读 ⇒ rc=0、
// `changed=false`、只印当前值、模型没切 —— 与缺口正文（`chat model <id> <模型名>` 吞第二枚）
// **同一条病**：位置槽里的值被静默丢掉。数量上限管不住它，因为**槽本身已经被旗标占了**。
//
// 治法：给了选择器旗标 ⇒ 该命令的位置上限按 **0** 算，再有位置参数一律走「多余位置参数」
// + rc=2 + 逐项点名（与其它多余位置参数同一条判词路、同样零副作用）。
// 只登记**数清过**的命令（`TestPosAritySlotTakenIsKnown` 钉住键必须存在于命令树）。
var posAritySlotTaken = map[string]posAritySlotRule{
	// 会话 id（`chatSessionFromInv`）先认 `--session` ⇒ 位置槽里的那一枚谁也读不到。
	// `--last` / `--last-in-cwd` 不走这条：位置参数在它们之前就被当 id 读（形状不合法 ⇒ 已有 rc=2），
	// 不属「静默吞」，本表不给它们改判词。
	"chat model": {
		Flags:  []string{"--session"},
		Reason: "会话已由 `--session` 指名，位置槽不再收参数；要改模型用 `--model <模型名>`",
	},
}

// posAritySlotFlagOf —— 本命令是否给了「占掉位置槽」的旗标；给了就返回那枚旗标名与理由。
func posAritySlotFlagOf(cmd *command, inv *invocation) (string, string) {
	if cmd == nil || inv == nil {
		return "", ""
	}
	rule, ok := posAritySlotTaken[strings.Join(cmd.path, " ")]
	if !ok {
		return "", ""
	}
	for _, f := range rule.Flags {
		if inv.hasFlag(f) {
			return f, rule.Reason
		}
	}
	return "", ""
}

// posArityGateApplies —— dispatch 是否对该命令跑本闸（**唯一**判据 · 2026-11-07 修）。
//
// 两条边界照旧：
//
//	· `passthrough`（`gate` 族透传型）⇒ 永不判：位置参数逐字交给被包的脚本（§6.3 S3）；
//	· `danger != nil` 但**没在 decl 里数出上限** ⇒ 不判：目标语义在 `guard.go` 一处
//	  （`inv.args[0]` 可当目标），且确认档缺失时本就 fail-closed 退 2 ⇒ 既有边界（`Q-154` 负控在案）。
//
// ★ 危险档里**已数清上限**的（本版 5 条：`apply` / `chat compact` / `chat model` /
// `cocoon close` / `gap diff`）现在**判** —— `posArityDecl` 那一格就是「本闸管这条」的登记。
// 修前 dispatch 用 `cmd.danger == nil` 一把挡掉**所有**危险档 ⇒ 这 5 条登记是**死代码**，
// 实测 `zerg chat model --session <id> <模型名>` rc=0、模型没切（位置槽里那一枚被静默丢掉）
// —— 正是本闸要堵的洞。本闸只读 `inv.args` / `inv.kv` ⇒ 判在危险档的「确认」之前、零副作用，
// 危险档的确认语义一字不动。
func posArityGateApplies(cmd *command) bool {
	if cmd == nil || cmd.passthrough {
		return false
	}
	if cmd.danger == nil {
		return true
	}
	_, declared := posArityDecl[strings.Join(cmd.path, " ")]
	return declared
}

// posArityCap 取某条命令的位置参数上限：(上限, 是否变长, 声明是否读得到)。
//
// 读法（顺序写死，只有这三格）：
//
//	① 本表 decl 有登记 ⇒ 以它为准（-1 = 变长）；
//	② `arity` 是 `none` / 空串 ⇒ 0（既有语义：不收位置参数）；
//	③ `arity` 是 `any` 且在本表 exempt 落了账 ⇒ 变长（既有机制放行）；
//	    `arity` 是 `any` 但**没落账** ⇒ 读不到（ok=false ⇒ 调用方退 8，不许猜）。
//
// 闭集外的 `arity`（`min(2)` / `max(3)` / 拼错的 `exact(x)`）一律按「读不到」处理：
// 本版只实现了 none/exact(n)/any，猜一个数就是拿用户输入赌 —— 宁可退 8。
func posArityCap(cmd *command) (int, bool, bool) {
	if cmd == nil {
		return 0, false, false
	}
	key := strings.Join(cmd.path, " ")
	if n, ok := posArityDecl[key]; ok {
		if n < 0 {
			return 0, true, true
		}
		return n, false, true
	}
	switch cmd.arity {
	case "", arityNone:
		return 0, false, true
	case arityAny:
		if reason, ok := posArityExempt[key]; ok && strings.TrimSpace(reason) != "" {
			return 0, true, true
		}
		return 0, false, false
	}
	return 0, false, false
}

// hasDashDash 判 argv 里有没有裸 `--`。
//
// `--` 之后是调用方**显式**声明的原样尾巴（`code git-two-way … -- <git 参数…>` /
// `job start -- <命令…>` 那一档）⇒ 本闸不数基数、逐字交给命令（既有语义不动）。
// 保守起见：只要 argv 里出现过 `--` 就不判（含「`--` 恰好是某枚旗标的值」这种罕见写法）——
// 少判一次只会退回修前的静默，误判一次会拒掉合法调用，两边的代价不对称。
func hasDashDash(argv []string) bool {
	for _, a := range argv {
		if a == "--" {
			return true
		}
	}
	return false
}

// positionalArityGate —— 多余位置参数的**唯一**拦截点（dispatch 起命令之前）。
//
// 返回 (退码, 是否已收口)。done=true 时调用方必须**立刻返回**、不许再执行原命令。
// 本函数只读 `inv.args` / `inv.orig` / `inv.kv`（占槽旗标「给过没有」）/ 命令树声明，
// 不碰盘、不发请求 ⇒ 拒掉时零副作用。
func positionalArityGate(cmd *command, inv *invocation, stdout, stderr io.Writer) (int, bool) {
	if cmd == nil || inv == nil || len(inv.args) == 0 {
		return exitOK, false
	}
	if hasDashDash(inv.orig) {
		return exitOK, false
	}
	var flagName, flagReason string // 槽被选择器旗标占掉时点名（空 = 走数量判词）
	limit, variadic, ok := posArityCap(cmd)
	if !ok {
		key := strings.Join(cmd.path, " ")
		msg := fmt.Sprintf("位置参数声明读不到：`%s %s` 的 arity=%q 既不在闭集（none|exact(n)|any），也没在 posarity 登记表里落账 ⇒ 不给结论（退码 8）",
			progName, key, cmd.arity)
		inv.setErr("blocked", "positional_arity_undeclared", msg)
		fmt.Fprintf(stderr, "%s: %s\n", progName, msg)
		fmt.Fprintf(stderr, "见 `%s %s --help`。要修的是命令树那一格 arity / posarity 表，**不是**调用方。\n",
			progName, key)
		emitErrIfJSON(inv, stdout, cmd, exitBlocked)
		return exitBlocked, true
	}
	// ★ `GAP-20261029-11` 的第二条路：选择器旗标（`--session`）已把第 1 个位置槽占掉 ⇒
	//   这里的位置上限按 **0** 算。多给的**不是**「超出 n 枚」，而是「槽已经没了」——
	//   修前这一枚照样 rc=0、被命令侧静默丢掉（用户以为切了模型，其实还在原模型上跑）。
	if !variadic {
		if f, reason := posAritySlotFlagOf(cmd, inv); f != "" {
			flagName, flagReason = f, reason
			limit = 0
		}
	}
	if variadic || len(inv.args) <= limit {
		return exitOK, false
	}
	extra := inv.args[limit:]
	quoted := make([]string, 0, len(extra))
	for _, a := range extra {
		quoted = append(quoted, fmt.Sprintf("%q", a))
	}
	// 首行逐字以「多余位置参数」开头（`Q-154` 判据口 + 本单的逐项点名）：
	// 修前的判词只点第一枚，多给三枚时另外两枚没有名字 ⇒ 用户得自己数。
	// 判词分三形（`Q-154` 那批既有负控逐字钉着「不收位置参数」—— 别为了统一去改它们：
	// 0 上限就说「不收」，n 上限才说「只收 n 个」；两种都把多给的**逐项点名**；
	// 第三形 = 槽被选择器旗标占了 —— 必须点名那枚旗标，并说清该改用哪枚写入口）。
	switch {
	case flagName != "":
		fmt.Fprintf(stderr, "%s: 多余位置参数 %s（`%s %s` 已给 %s —— %s）\n",
			progName, strings.Join(quoted, " "), progName, strings.Join(cmd.path, " "), flagName, flagReason)
	case limit == 0:
		fmt.Fprintf(stderr, "%s: 多余位置参数 %s（`%s %s` 不收位置参数）\n",
			progName, strings.Join(quoted, " "), progName, strings.Join(cmd.path, " "))
	default:
		fmt.Fprintf(stderr, "%s: 多余位置参数 %s（`%s %s` 只收 %d 个位置参数）\n",
			progName, strings.Join(quoted, " "), progName, strings.Join(cmd.path, " "), limit)
	}
	fmt.Fprintf(stderr, "See '%s %s --help'。\n", progName, strings.Join(cmd.path, " "))
	// ★ 判词改造（本枚 · B②）：多余位置参数最常见的真因是**路径含空格被外壳切成两枚**
	//   （实测 `/Volumes/AHZ/00 项目/…` ⇒ `/Volumes/AHZ/00` + `项目/…`，同一轮对话连撞 4 次）。
	//   只报「只收 n 个」= 调用方原地重试同一形状 ⇒ 这里给**可照抄的 argv 数组**。
	fmt.Fprintf(stderr, "下一步：若某一枚本是**一个含空格的路径**（例 `/path/有 空格的项目/README.md`）⇒ 它被外壳按空格切开了；改用 **argv 数组**（一枚路径 = 一个元素，✗ 不交给 shell 再分词）：\n")
	fmt.Fprintf(stderr, "  照抄：[\"%s\", \"%s\", \"/path/有 空格的项目/README.md\"]\n",
		progName, strings.Join(cmd.path, "\", \""))
	return exitUsage, true
}
