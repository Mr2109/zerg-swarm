package chat

// 丙（看门狗判卡）—— 纯函数，好测：区分"慢"与"卡"。
//
// 背景（2026-09-17 实测 + 业界调研）：
//
//	· 本地推理不该写死时限；正确形态是"看门狗"：**首 token 闸**（等到第一个字）+ **中途空档**（出字过程中停住）。
//	· 我们的引擎是**突发式送达**（实测 total 4089ms vs first_byte 4081ms ⇒ 273 块只用 8ms），
//	  所以"中途空档"(stall_ms) 常为 0 ⇒ 判"卡"必须同时看**首字节时长**，不能只看 stall。
//	· 判据只用于**解释与留痕**（为什么这轮被掐），不改变任何安全语义。
type StallVerdict string

const (
	VerdictOK      StallVerdict = "正常" // 首字节在闸内，且出字过程中没有卡住
	VerdictSlow    StallVerdict = "慢"  // 一直在出字，只是慢（不该杀）
	VerdictStalled StallVerdict = "卡"  // 首字节超闸，或中途长时间没有新块
	// VerdictEmpty —— ★ 2026-12-10（Mr2109 开工 · 设计稿 v0.4 D1）：**一个块都没收到**。
	//   原来这里没有这一态：`chunks=0 / first_byte_ms=0 / 90s / end=finish` 会一路走到
	//   最后一个分支被判"正常"，模型零正文却无人告警（GAP-20261210-22 实测两轮）。
	//   空流 ≠ 慢、≠ 卡：卡是"等不到"、慢是"来晚了"，空流是"一个字节都没来就结束了"。
	VerdictEmpty StallVerdict = "空流"
)

// StallVerdictOf —— chunks 收到的块数（0 = 一个字节都没来）；firstByteMS 首字节耗时；
// stallMS 首字节之后的最大空档；gateSec 首 token 闸（秒）。
// stalledAfterMS 判"中途卡住"的阈值（毫秒）——调用方给（如 60000）。gateSec<=0 表示没有闸。
//
// ★ 2026-12-10（设计稿 v0.4 · D1）：加 chunks 一维。判定顺序有讲究 ——
//
//	**先判闸**（真被闸掐死的仍记"卡"，那是可归责的），再判空流（没被闸掐、却零块 ⇒ 上游静默）。
func StallVerdictOf(chunks int, firstByteMS, stallMS int64, gateSec int, stalledAfterMS int64) StallVerdict {
	if gateSec > 0 && firstByteMS > int64(gateSec)*1000 {
		return VerdictStalled // 首字节就没等到 ⇒ 卡（这才是我们今晚的病象）
	}
	if chunks == 0 {
		return VerdictEmpty // 闸没掐、却一个块都没来 ⇒ 空流（上游静默）
	}
	if stalledAfterMS > 0 && stallMS > stalledAfterMS {
		return VerdictStalled // 出字中途停住 ⇒ 卡
	}
	if stallMS > 0 {
		return VerdictSlow // 有过空档但没超阈 ⇒ 慢
	}
	return VerdictOK
}
