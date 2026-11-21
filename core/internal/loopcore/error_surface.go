// error_surface.go — ExitKind 的统一错误外观层（surface）
//
// 只写：新增 classifyError(exitKind string) ErrorKind，把 run.go 产出的 15 种
// ExitKind 字面量归并为 {Layer, Code, Retryable} 三字段，供调用方按层处置。
//
// 纪律：
//   - 本文件只写，不 import 任何新的退出方；不动现有 ExitKind 消费方（checkpoint.go
//     的 Resumable、run.go 的 res.ExitKind=… 赋值与判读都不改）。
//   - ★ Retryable（可重试）与 Resumable（可续跑）**不是一回事**，不可互相强制：
//     `bad_format` / `empty_args` 已给终答 ⇒ Resumable=false，但换个参数重试就能好 ⇒ Retryable=true。
//     本函数按「重试一次有没有意义」逐条定，不派生自 Resumable。
//     唯一必须对齐的一处是 `wall_clock`：Resumable=true（墙钟中断留半成品，G21）⇒ Retryable 也为 true。
//   - Layer 取层不取值：上层只关心「去哪个层找原因」，Code 承载具体 ExitKind。
//
// ── 分层 ──
//   - LayerInfer  推理/流转层：上游推理超时、单轮超时、流转中断。
//   - LayerGuard  循环防护层：循环保护 / 空参数 / 坏格式 / 无进展 / 轮数用尽。
//   - LayerPersist 持久化/并发层：检查点写入失败、lease 落败、已被他人完成。
//   - LayerResult 结果判定层：自然给答、未给结论。
//   - LayerUnknown 未知/兜底：空串或认不出的旧值（如 unknown_exit）。

package loopcore

// ErrorLayer 标记 ExitKind 出自哪一层，便于调用方按层决定处置方向。
type ErrorLayer int

const (
	// LayerInfer 推理/流转层：上游推理超时、单轮超时、流转中断。
	LayerInfer ErrorLayer = iota + 1
	// LayerGuard 循环防护层：循环保护 / 空参数 / 坏格式 / 无进展 / 轮数用尽。
	LayerGuard
	// LayerPersist 持久化/并发层：检查点写入失败、lease 落败、已被他人完成。
	LayerPersist
	// LayerResult 结果判定层：自然给答、未给结论。
	LayerResult
	// LayerUnknown 未知/兜底：空串或认不出的旧值。
	LayerUnknown
)

// ErrorKind 是 classifyError 归并后的统一错误外观。
type ErrorKind struct {
	// Layer 该 ExitKind 出自的一层。
	Layer ErrorLayer
	// Code 原始 ExitKind 字面量，原样透传（便于日志与旧消费方对齐）。
	Code string
	// Retryable 是否可重试：可续跑（Resumable==true）者一律 true。
	Retryable bool
}

// classifyError —— 把 run.go 的 ExitKind 字面量映射到 {Layer, Code, Retryable}。
//
// 与 Resumable() 双向一致：Resumable(exitKind) == true ⟺ Retryable。
// 未列出的值（含 ""）落入 default，Layer=LayerUnknown、Retryable=false。
func classifyError(exitKind string) ErrorKind {
	switch exitKind {
	// ── LayerInfer：推理/流转层（超时、中断）—— 环境问题，重来一遍往往就好 ──
	case "upstream_timeout", "round_timeout", "stream_broken", "wall_clock":
		return ErrorKind{LayerInfer, exitKind, true}

	// ── LayerGuard：循环防护层 —— 参数/格式错可再试；无进展/已升级重来也一样 ──
	case "empty_args", "bad_format", "max_rounds":
		return ErrorKind{LayerGuard, exitKind, true}
	case "no_progress", "loopguard_escalate":
		return ErrorKind{LayerGuard, exitKind, false}
	// compression_exhausted（T5）：连压 2 次仍超上下文 ⇒ 循环防护层的终态。
	// 不可续跑：同样的历史再跑一遍只会同样撞线，要解决得新开会话或缩短输入。
	case "compression_exhausted":
		return ErrorKind{LayerGuard, exitKind, false}

	// ── LayerPersist：持久化/并发层 —— 写失败/被抢先可再试；已被完成不重来 ──
	case "persist_failed", "lease_rejected":
		return ErrorKind{LayerPersist, exitKind, true}
	case "already_done":
		return ErrorKind{LayerPersist, exitKind, false}

	// ── LayerResult：结果判定层 —— 自然给答即完成；未给结论可再要一次 ──
	case "natural":
		return ErrorKind{LayerResult, exitKind, false}
	case "no_conclusion":
		return ErrorKind{LayerResult, exitKind, true}
	}
	// 认不出的旧值（unknown / unknown_exit / 空串）⇒ 兜底层、不自动重试（保守）
	return ErrorKind{LayerUnknown, exitKind, false}
}
