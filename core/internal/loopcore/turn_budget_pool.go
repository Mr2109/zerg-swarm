package loopcore

import "github.com/Mr2109/zerg-swarm/core/internal/behaviorobs"

// 预算分池（2026-11-29 · 设计稿 v0.3 §4.9）的判据件。
//
// 病（2026-11-28 夜四路 0 写盘实录）：所有工具回执共用一个 40000 池 ⇒
// 模型「先看骨架、再取片段」两步就把预算吃光，还没动手就被迫收口 ⇒ 零交付。
// 更狠的是 clipByTurnBudget 会连单次层造出来的「全文路径」指针一起截掉
//（单次 >8000 字符已落盘并给路径，累计层又剪成前 1500 字符）⇒ 模型不知道全文在哪。
// 这是 Cline issue #13263 的同源坑：硬截断 ⇒ 读了等于没读。
//
// 治：只读工具幂等无副作用，记进预算只饿死「采集」，不防任何真·空转 ⇒ 不记账。
// 写类工具与有副作用的子命令照旧记账（真空转的形态是「反复写不进去」，该刹）。
// 打转另由 seenCalls 兜（带 sha256 指纹，比字数准）。

// shouldChargeTurnBudget —— 本次工具调用要不要记进整轮预算（纯函数，可测）。
//
// 判据方向：**只有「创造 / 有副作用」的调用才记账**。
//
//	· 写类工具（behaviorobs 白名单）⇒ 记
//	· `zerg` 的子命令是写面（fs write / dev edit …）⇒ 记
//	· 其余（read / code show / code find / grep …）⇒ **不记**
func shouldChargeTurnBudget(name string, args map[string]any) bool {
	return isWriteClassCall(name, args)
}

// isWriteClassCall —— 「写类」的单一真源。
//
// ★ 2026-11-29：这个判断原先散在 run.go 两处内联（:932 数写成功数 · :995 记预算），
// 同一条口径写两遍，改一处漏一处是必然。收在一处，谁都调它。
func isWriteClassCall(name string, args map[string]any) bool {
	return behaviorobs.IsWriteTool(name) || isWriteSubcommandCall(name, args)
}
