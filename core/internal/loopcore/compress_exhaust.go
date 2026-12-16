package loopcore

// compress_exhaust.go —— 压缩终态（T5）。
//
// 病：压缩是「摘要一段 → 再试一发」。若压完仍超（超长系统提示 / 单条巨型工具输出 /
// must_survive 约束太多），下一轮又撞线又压一次 —— 每次压缩本身就是一次完整推理，
// 白烧额度，而且症状表现为「对话卡住不动」。
//
// 口径（Mr2109 定）：**连压 2 次仍超 ⇒ 终态 `compression_exhausted`**，
//   - 不再尝试压缩（省掉后续白烧）
//   - **transcript 原样保留**：不截断、不删消息（旧行为里「压不动就砍历史」会把证据砍掉，
//     事后无法复盘，也无法交给新会话接手）

// compactMaxTries —— 同一轮内允许的「压完仍超」尝试次数（含第一次）。
const compactMaxTries = 2

// compactTryVerdict —— 一次压缩尝试后的判定（纯函数，单测直接喂数）。
//
//	tries   已累计的「压完仍超」次数
//	stillOver 本次压完是否仍超
//
// 返回：新的累计次数 + 是否已到终态。
func compactTryVerdict(tries int, stillOver bool) (int, bool) {
	if !stillOver {
		return 0, false // 压下来了 ⇒ 计数清零（下轮撞线重新从 1 数）
	}
	tries++
	return tries, tries >= compactMaxTries
}
