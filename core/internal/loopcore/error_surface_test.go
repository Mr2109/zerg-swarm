package loopcore

import "testing"

// TestClassifyError 覆盖 classifyError 对全部 ExitKind 字面量的分层映射：
// 逐条断言 {Layer, Code, Retryable}（Code 原样透传）。
//
// 口径说明（2026-11-21 父代收尾时厘清）：Retryable 是「重试一次有没有意义」，
// 与 Resumable（检查点能否续跑）**不是一回事** —— bad_format/empty_args 已给终答、
// 检查点不可续，但换个参数重试就能好，故 Retryable=true。两者不得互相强制相等。
func TestClassifyError(t *testing.T) {
	cases := []struct {
		exitKind string
		layer    ErrorLayer
		code     string
		retry    bool
	}{
		// LayerInfer：推理/流转层（超时、中断）
		{"upstream_timeout", LayerInfer, "upstream_timeout", true},
		{"round_timeout", LayerInfer, "round_timeout", true},
		{"stream_broken", LayerInfer, "stream_broken", true},
		{"wall_clock", LayerInfer, "wall_clock", true}, // 墙钟中断：留半成品，可续且重试有意义
		// LayerGuard：循环防护层
		{"empty_args", LayerGuard, "empty_args", true},
		{"bad_format", LayerGuard, "bad_format", true},
		{"max_rounds", LayerGuard, "max_rounds", true},
		{"no_progress", LayerGuard, "no_progress", false},
		{"loopguard_escalate", LayerGuard, "loopguard_escalate", false},
		// LayerPersist：持久化/并发层
		{"persist_failed", LayerPersist, "persist_failed", true},
		{"lease_rejected", LayerPersist, "lease_rejected", true},
		{"already_done", LayerPersist, "already_done", false},
		// LayerResult：结果判定层
		{"natural", LayerResult, "natural", false},
		{"no_conclusion", LayerResult, "no_conclusion", true},
		// LayerUnknown：兜底（空串 / 认不出的旧值）—— 保守，不自动重试
		{"", LayerUnknown, "", false},
		{"unknown", LayerUnknown, "unknown", false},
		{"unknown_exit", LayerUnknown, "unknown_exit", false},
	}
	for _, c := range cases {
		got := classifyError(c.exitKind)
		if got.Layer != c.layer {
			t.Errorf("classifyError(%q).Layer = %v, want %v", c.exitKind, got.Layer, c.layer)
		}
		if got.Code != c.code {
			t.Errorf("classifyError(%q).Code = %q, want %q", c.exitKind, got.Code, c.code)
		}
		if got.Retryable != c.retry {
			t.Errorf("classifyError(%q).Retryable = %v, want %v", c.exitKind, got.Retryable, c.retry)
		}
	}
}

// TestClassifyErrorNoExitKindFallsThrough —— 结构性断言：run.go 产出的每一个真实
// ExitKind 都必须被显式分支命中，不许悄悄落进 Unknown 兜底。
//
// 病（2026-11-21 实测）：原实现 14 种里只写了 13 种，漏掉 `wall_clock`，
// 于是墙钟中断被当成「认不出的旧值」—— 层错、可重试也错。
// 只数分支数看不出来，必须按「run.go 里真实出现过的字面量」逐个核。
func TestClassifyErrorNoExitKindFallsThrough(t *testing.T) {
	real := []string{
		"upstream_timeout", "round_timeout", "stream_broken", "wall_clock",
		"empty_args", "bad_format", "no_progress", "loopguard_escalate", "max_rounds",
		"persist_failed", "lease_rejected", "already_done",
		"natural", "no_conclusion",
	}
	for _, k := range real {
		if got := classifyError(k); got.Layer == LayerUnknown {
			t.Errorf("%q 落进了 Unknown 兜底 —— classifyError 漏了这个 ExitKind", k)
		}
	}
	// 兜底层只应接旧值与空串
	for _, k := range []string{"", "unknown", "unknown_exit"} {
		if got := classifyError(k); got.Layer != LayerUnknown {
			t.Errorf("%q 应落 Unknown 兜底，实得 %v", k, got.Layer)
		}
	}
}

// TestClassifyError_LayersCovered 校验 5 个 ErrorLayer 都被命中（分层覆盖完整）。
func TestClassifyError_LayersCovered(t *testing.T) {
	seen := map[ErrorLayer]bool{}
	for _, k := range []string{"upstream_timeout", "empty_args", "persist_failed", "natural", "unknown"} {
		seen[classifyError(k).Layer] = true
	}
	for _, l := range []ErrorLayer{LayerInfer, LayerGuard, LayerPersist, LayerResult, LayerUnknown} {
		if !seen[l] {
			t.Errorf("Layer %v 未被 classifyError 命中（分层覆盖不完整）", l)
		}
	}
}
