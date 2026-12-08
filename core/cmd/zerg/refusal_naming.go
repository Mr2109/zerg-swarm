package main

import (
	"fmt"
	"io"
)

// printNomination —— 「拒绝＋提名」里的**提名段**（Mr2109 2026-12-08 拍板）。
//
// 为什么要有它：拒执只说明「不行」时，使用者（含 agent）只能靠猜下一句怎么写 ——
// 实测同一道闸一天内连撞四次（`gap add` 防呆 / `task step done` / `task done` 三道证据闸）。
// 提名段把可粘贴的下一步直接列出来，把「卡住 → 恢复」从 N 轮压到 1 轮。
//
// 口径（与 Hermes 的「拒绝＋提名」对齐）：
//   - 第一位是**推荐**做法，后面依次是备选；
//   - 每条都必须**能直接粘贴**（含占位符就用 `<>` 标出来），✗ 写「请检查参数」这类空话；
//   - 最多 5 条（①②③④⑤）：多到看不动就等于没给。
func printNomination(w io.Writer, items ...string) {
	marks := []rune("①②③④⑤")
	if len(items) > len(marks) {
		items = items[:len(marks)]
	}
	for i, s := range items {
		fmt.Fprintf(w, "  提名%c %s\n", marks[i], s)
	}
}

// evidenceShapeNomination —— 证据三格的**唯一措辞**（多处共用一个常量，避免逐处手抄漂移）。
const evidenceShapeNomination = "证据形态：cmd=<单条 zerg 命令> · rc=<真跑退码> · reading=<真跑输出的逐字子串>"

// refuseNoYes —— 危险档缺 `--yes` 的**统一拒执出口**（「拒绝＋提名」两段式）。
//
// 为什么要有它：改前各 family 各自内联 Fprintf，说法不一、且大多只说不给路（实测 605 处拒执里
// 只有 68 处带「改用」）。统一到这里后，调用方只需：
//
//	if !inv.yes { refuseNoYes(stderr, progName, "agent reload", "…"); return exitUsage }
//
// 口径：第一行说清「拒了什么 + 盘上零改动」，随后跟提名段（可粘贴的下一步）。
func refuseNoYes(w io.Writer, prog, action string, items ...string) {
	fmt.Fprintf(w, "%s: 拒执：`%s` 是**危险档**，缺 `--yes` ⇒ 不执行（盘上零改动 · 退码 2）\n", prog, action)
	printNomination(w, items...)
}
