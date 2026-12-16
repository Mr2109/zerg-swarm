package main

// family_entry.go —— 单字 / 无动作输入（`zerg task`、`zerg model`）⇒ **族路由**。
//
// 为什么要有它：族名不是「未知命令」。此前单字输入落到 main.go 那条「族名/中间节点」判词、**rc=2**，
// 读面（尤其模型）会把「我只想说族名」读成「我打错了/出错了」⇒ 重试或改写输入。这里把这一格
// 接成**入口**：打出族内动作列表（与 `zerg help <族>` **同一渲染**，逐字复用，不另起一套文案）
// 再指一句 `help --find`，**rc=0**。
//
// 边界（一个字节都不动）：
//   - `zerg <族> --help` 走两态契约的**节点帮助**那一档：rc=0 + 动作清单（T69 2026-11-06 统一 · 改前 rc=2）；
//   - `zerg <族> --json …` 仍是机器面（不在族入口吐人面文本）；
//   - 多段输入（`zerg gate baseline`）与真未知命令（`zerg frobnicate`）照旧。
//
// 落点是 dispatch 的「命令树里没有这条」那一格（`tryPlugin` 之后、报未知之前）—— 不新增命令、
// 不改命令树 ⇒ `help` / `--all` / 族动作计数 / 门禁面全部零变化。

import (
	"fmt"
	"io"
)

// familyEntryRoute 判「这一格该不该走族路由」，该走就渲染并返回 (rc, true)。
func familyEntryRoute(inv *invocation, stdout io.Writer) (int, bool) {
	if inv == nil || len(inv.path) != 1 || len(inv.args) != 0 {
		return 0, false
	}
	if inv.wantHelp || inv.jsonGiven || len(inv.unknown) > 0 {
		return 0, false
	}
	word := inv.path[0]
	if !isFamilyNode(word) {
		return 0, false
	}
	rc, done := renderFamilyHelp(word, stdout)
	if !done {
		return 0, false
	}
	fmt.Fprintf(stdout, "按词找动作：%s help --find <词>（族内动作 + 跨族命中）\n", progName)
	return rc, true
}
