package loopcore

import (
	"context"
	"testing"
)

// TestRunDedupeSameToolCallID —— 同一发响应里重复出现的 tool_call_id 只许执行一次。
//
// 为什么这条判据必须有：2026-10-31 实测到「一条 fs write 被真写 4 遍」
// （/Users/ms01/.zerg/state/edit_audit.jsonl 里四条同路径、同 before/after sha 的记录），
// 根因就是执行循环对每一项都无条件 d.Exec，而 seenCalls 只在执行**之后**追加提示。
// 修法：按 tool_call_id 在执行前守卫（run.go 的 executedIDs）。
//
// 这条用例是**反例探针**：修复前 execCount == 2（写两遍），修复后 == 1。
func TestRunDedupeSameToolCallID(t *testing.T) {
	infer, _ := mockInfer([]Response{
		// 同一发响应里，同一条工具调用**原样出现两次**（同一个 ID）。
		{ToolCalls: []ToolCall{
			{ID: "call-dup", Name: "bash", Args: map[string]any{"command": "echo hi"}, RawArgs: `{"command":"echo hi"}`},
			{ID: "call-dup", Name: "bash", Args: map[string]any{"command": "echo hi"}, RawArgs: `{"command":"echo hi"}`},
		}},
		{Content: "完成"},
	})
	execCount := 0
	d := Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			execCount++
			return "hi", "1ms", nil
		},
	}
	res := Run(context.Background(), Config{MaxRounds: 5}, "m", "sys", nil, d)
	if execCount != 1 {
		t.Fatalf("同一个 tool_call_id 被执行了 %d 次，期望 1 次（重复执行会把一次写入变成多次真写）", execCount)
	}
	if res.ExitKind != "natural" {
		t.Fatalf("ExitKind=%s，期望 natural", res.ExitKind)
	}
}

// TestRunKeepsDistinctToolCallIDs —— 不同 ID 的两条调用必须**都**执行（去重不能去过头）。
func TestRunKeepsDistinctToolCallIDs(t *testing.T) {
	infer, _ := mockInfer([]Response{
		{ToolCalls: []ToolCall{
			{ID: "c1", Name: "bash", Args: map[string]any{"command": "echo a"}, RawArgs: `{"command":"echo a"}`},
			{ID: "c2", Name: "bash", Args: map[string]any{"command": "echo b"}, RawArgs: `{"command":"echo b"}`},
		}},
		{Content: "完成"},
	})
	execCount := 0
	d := Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			execCount++
			return "ok", "1ms", nil
		},
	}
	Run(context.Background(), Config{MaxRounds: 5}, "m", "sys", nil, d)
	if execCount != 2 {
		t.Fatalf("两条不同 ID 的调用被合并成 %d 次，期望 2 次", execCount)
	}
}
