// error_surface.go — ExitKind 的统一错误外观层（surface）
//
// 只写：新增 classifyError(exitKind string) ErrorKind，把 run.go 产出的 14 种
// ExitKind 字面量归并为 {Layer, Code, Retryable} 三字段，供调用方按层处置。
//
// 纪律：
//   - 本文件只写，不 import 任何新的退出方；不动现有 ExitKind 消费方（checkpoint.go
//     的 Resumable、run.go 的 res.ExitKind=… 赋值与判读都不改）。
//   - 语义口径直接复用 Resumable() 已选定的可续/不可续二分（checkpoint.go:638）：
//     凡 Resumable==false 者，Retryable 一律 false（已完成/已给答/不可续）；
//     凡可续者，Retryable 一律 true（有活要干）。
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
	// ── LayerInfer：推理/流转层，多半可重试 ──
	case "upstream_timeout":
		return ErrorKind{LayerInfer, "upstream_timeout", true}
	case "round_timeout":
		return ErrorKind{LayerInfer, "round_timeout", true}
	case "stream_broken":
		return ErrorKind{LayerInfer, "stream_broken", true}

	// ── LayerGuard：循环防护层 ──
	case "empty_args":
		return ErrorKind{LayerGuard, "empty_args", true}
	case "bad_format":
		return ErrorKind{LayerGuard, "bad_format", true}
	case "no_progress":
		return ErrorKind{LayerGuard, "no_progress", false}
	case "loopguard_escalate":
		return ErrorKind{LayerGuard, "loopguard_escalate", false}
	case "max_rounds":
		return ErrorKind{LayerGuard, "max_rounds", true}

	// ── LayerPersist：持久化/并发层 ──
	case "persist_failed":
		return ErrorKind{LayerPersist, "persist_failed", true}
	case "lease_rejected":
		return ErrorKind{LayerPersist, "lease_rejected", true}
	case "already_done":
		return ErrorKind{LayerPersist, "already_done", false}

	// ── LayerResult：结果判定层 ──
	case "natural":
		return ErrorKind{LayerResult, "natural", false}
	case "no_conclusion":
		return ErrorKind{LayerResult, "no_conclusion", true}

	// ── LayerUnknown：兜底 ──
	default:
		return ErrorKind{LayerUnknown, exitKind, false}
	}
}
