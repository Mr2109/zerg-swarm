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

// posArityVariadic —— 声明「收任意个位置参数」的哨兵值（只在本表内部用）。
const posArityVariadic = -1

// posArityDecl —— 逐条命令吸收的位置参数**上限**（数出来的，不是从散文反推）。
// 0 = 不收位置参数；n>0 = 至多 n 个；负值 = 变长（本表一条也没有，变长一律走 exempt）。
var posArityDecl = map[string]int{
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
	"apply": 1,
	// —— approve ——
	"approve show": 1,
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
	"chat":               1,
	"chat abort":         1,
	"chat alias rm":      1,
	"chat alias set":     1,
	"chat archive":       1,
	"chat compact":       1,
	"chat compact-log":   1,
	"chat compact-reset": 1,
	"chat edit":          1,
	"chat model":         1,
	"chat pin":           1,
	"chat regenerate":    1,
	"chat rename":        1,
	"chat show":          1,
	"chat verify":        1,
	// —— cocoon ——
	"cocoon bind":    2,
	"cocoon broker":  1,
	"cocoon close":   1,
	"cocoon inspect": 1,
	"cocoon logs":    1,
	"cocoon open":    1,
	// 2 = `status <id>` 与 `status verify <id>`（替身完整性复核 · 位置词，不是新旗标）。
	"cocoon status": 2,
	// —— code ——
	"code blame":         1,
	"code callers":       1,
	"code denom-recount": 2,
	"code diff":          1,
	"code find":          1,
	"code show":          1,
	// —— context ——
	"context show": 1,
	// —— core ——
	"core daemon": 1,
	// —— egg ——
	"egg doctor": 0,
	"egg info":   1,
	"egg logs":   1,
	"egg show":   1,
	"egg sign":   3,
	"egg verify": 1,
	// —— eval ——
	"eval run-all": 2,
	"eval show":    1,
	// —— find ——
	"find": 1,
	// —— fs ——
	"fs read": 1,
	// —— gap ——
	"gap diff":          2,
	"gap idea show":     1,
	"gap plan":          1,
	"gap receipt check": 1,
	"gap show":          1,
	// —— gate ——
	"gate baseline show": 1,
	"gate explain":       1,
	"gate find":          1,
	"gate seal verify":   1,
	// —— model ——
	"model record probe":  1,
	"model record verify": 1,
	"model show":          1,
	"model verify":        1,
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
	// —— skill ——
	"skill show": 1,
	// —— task ——
	"task diff": 1,
	"task git":  1,
	"task logs": 1,
	"task show": 1,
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
//	· 危险档（`danger != nil`）：目标语义在 `guard.go` 一处（`inv.args[0]` 可当目标），
//	  且确认档缺失时本就 fail-closed 退 2 ⇒ 既有边界，本闸不判（`Q-154` 成对负控在案）；
//	· 透传型（`passthrough`）：位置参数逐字交给被包的脚本（§6.3 S3）⇒ 既有边界，本闸不判。
//
// 桶外的条目 = 存量欠账（本版没数清），必须写明为什么；棘轮只许把它挪进 decl。
var posArityExempt = map[string]string{
	// —— ai ——
	"ai chat": "提示词按 `strings.Join(inv.args, \" \")` 拼接 —— 未加引号的多词提示是合法输入（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— archive ——
	"archive hash": "目标可多枚（`archiveExpandTargets(inv.args)` 逐枚展开）（变长：按既有 `arity:\"any\"` 机制放行）",
	// —— ask ——
	"ask": "提示词按 `strings.Join(inv.args, \" \")` 拼接 —— 同上（变长：按既有 `arity:\"any\"` 机制放行）",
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
// 本函数只读 `inv.args` / `inv.orig` / 命令树声明，不碰盘、不发请求 ⇒ 拒掉时零副作用。
func positionalArityGate(cmd *command, inv *invocation, stdout, stderr io.Writer) (int, bool) {
	if cmd == nil || inv == nil || len(inv.args) == 0 {
		return exitOK, false
	}
	if hasDashDash(inv.orig) {
		return exitOK, false
	}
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
	// 判词分两形（`Q-154` 那批既有负控逐字钉着「不收位置参数」—— 别为了统一去改它们：
	// 0 上限就说「不收」，n 上限才说「只收 n 个」；两种都把多给的**逐项点名**）。
	if limit == 0 {
		fmt.Fprintf(stderr, "%s: 多余位置参数 %s（`%s %s` 不收位置参数）\n",
			progName, strings.Join(quoted, " "), progName, strings.Join(cmd.path, " "))
	} else {
		fmt.Fprintf(stderr, "%s: 多余位置参数 %s（`%s %s` 只收 %d 个位置参数）\n",
			progName, strings.Join(quoted, " "), progName, strings.Join(cmd.path, " "), limit)
	}
	fmt.Fprintf(stderr, "See '%s %s --help'。\n", progName, strings.Join(cmd.path, " "))
	return exitUsage, true
}
