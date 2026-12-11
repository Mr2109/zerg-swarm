package loopcore

import "github.com/Mr2109/zerg-swarm/core/internal/behaviorobs"

// read_only.go —— 「只读工具调用」判定（2026-11-18 · 雏形）
//
// 为什么要有：loop 里要给只读工具调用设并发上限（MaxReadOnlyConcurrent），
// 得先能判定「这次调用是不是只读」。判据直接复用 run.go 里已用过的一对：
//   - behaviorobs.IsWriteTool —— 写类工具白名单
//   - isWriteSubcommandCall   —— zerg 落件子命令（fs write / dev edit / dev rollback）
//
// 口径：不是写、也不是落件子命令 ⇒ 只读（true）。
// ★ 本片只加判定函数 + Config 字段，不接线（loop 里尚未读 MaxReadOnlyConcurrent）。

// isReadOnlyToolCall —— 这次工具调用是不是「只读」调用。
// 判据：!IsWriteTool(name) 且 !isWriteSubcommandCall(name, args) ⇒ true。
// 空参 / 中文 / 未知工具名都不 panic（两条子判据都做了 nil 与类型断言防护）。
// IsReadOnlyToolCall —— 导出给 api 包用（评估回合的只读执行口）。
func IsReadOnlyToolCall(name string, args map[string]any) bool { return isReadOnlyToolCall(name, args) }

func isReadOnlyToolCall(name string, args map[string]any) bool {
	return !behaviorobs.IsWriteTool(name) && !isWriteSubcommandCall(name, args)
}
