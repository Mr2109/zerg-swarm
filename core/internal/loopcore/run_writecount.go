package loopcore

import "strings"

// run_writecount.go —— 「写成功次数」的子命令判据（2026-11-07）
//
// 为什么要有：对话只有**一个** `zerg` 工具，`fs write` / `dev edit` 是它的**子命令**，
// 不在 behaviorobs.IsWriteTool 的工具名白名单里 ⇒ 旧判据恒为假，
// 实测写成功 10 次仍报「写成功 0 次」。而那行统计会回给模型自己看，
// 读到 0 更不敢下笔——今天多轮空转的直接诱因之一。
//
// 判据取「保守的下界」：只认 fs write 与 dev edit 两种（真正落件的命令），
// 不认 fs run / fs read / task 之类；参数里命令拆分照旧（command 串或 argv 数组都认）。

// isWriteSubcommandCall —— 这次 zerg 调用是不是「落件」子命令。
func isWriteSubcommandCall(name string, args map[string]any) bool {
	if name != "zerg" || args == nil {
		return false
	}
	var b strings.Builder
	if s, ok := args["command"].(string); ok {
		b.WriteString(s)
		b.WriteByte(' ')
	}
	switch argv := args["argv"].(type) {
	case []any:
		for _, v := range argv {
			if s, ok := v.(string); ok {
				b.WriteString(s)
				b.WriteByte(' ')
			}
		}
	case []string:
		for _, s := range argv {
			b.WriteString(s)
			b.WriteByte(' ')
		}
	}
	if s, ok := args["argv"].(string); ok {
		for _, tk := range strings.Fields(s) {
			tk = strings.Trim(tk, "[]\",'")
			if tk != "" {
				b.WriteString(tk)
				b.WriteByte(' ')
			}
		}
	}
	c := " " + b.String()
	// ★ 2026-12-10（实测根因）：扫描路的动作是 **处置意见**（`gap idea discard/promote`），
	//   它们真改池状态、真落盘（实测 4 条 cid 从 pending 变 expired），但不在白名单 ⇒
	//   计 `tool写=0` ⇒ 判 `partial(no_write)` ⇒ rc=9（四路扫描 56s 全空手，其实活干了）。
	//   这里补三类**状态写**：处置意见、立缺口。仍不认 fs read / fs run / task 之类。
	return strings.Contains(c, " fs write ") ||
		strings.Contains(c, " dev edit ") ||
		strings.Contains(c, " dev rollback ") ||
		strings.Contains(c, " gap idea discard ") ||
		strings.Contains(c, " gap idea promote ") ||
		strings.Contains(c, " gap add ") ||
		// ★ 2026-12-10：优化项走任务队列 ⇒ `task submit` 也是真落盘（任务库新增一条）
		strings.Contains(c, " task submit ")
}
