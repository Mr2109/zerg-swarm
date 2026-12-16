package loopcore

// badformat_cleanup_test.go — 坏格式轮痕迹清理的回归牙（Mr2109 2026-11-01 拍）
//
// 口径：模型吐坏格式（判「工具调用格式无效」、无工具调用）那一轮，
//   - 注入的「格式无效」提示在**下一轮成功**后必须从上下文整段消失；
//   - 该轮 token 必须退还（不计入 usage）；
//   - 该轮不占轮次预算（MaxRounds 不被坏格式轮吃掉）。
//
// 负控：不打补丁直接跑本件 ⇒ 至少 ①③ 必红。

import (
	"context"
	"strings"
	"testing"
)

func hasBadFormatNote(msgs []map[string]any) bool {
	for _, m := range msgs {
		if s, ok := m["content"].(string); ok && strings.Contains(s, "工具调用格式无效") {
			return true
		}
	}
	return false
}

func TestBadFormat_NoteDroppedTokenRefundedBudgetKept(t *testing.T) {
	infer, calls, seen := scriptInfer([]Response{
		{Content: `<tool_call>{"name":"zerg"}`, TotalTokens: 999}, // 坏格式轮：带标签但零工具调用
		zergToolCall("c1"),  // 成功轮：真发工具调用
		{Content: "结论：完成。"}, // 收尾
	})
	d := Deps{
		Infer: infer,
		Exec:  okExec,
		Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "zerg"}}},
	}
	res := Run(context.Background(), Config{MaxRounds: 2}, "m", "sys",
		[]map[string]any{{"role": "user", "content": "查一下"}}, d)

	if len(*seen) < 3 {
		t.Fatalf("应至少 3 轮推理，实得 %d", len(*seen))
	}
	// ① 坏格式提示在第 2 轮入参里（模型确实看到了），第 3 轮必须消失
	if !hasBadFormatNote((*seen)[1]) {
		t.Fatal("第 2 轮入参应含「工具调用格式无效」注入（清理过早）")
	}
	if hasBadFormatNote((*seen)[2]) {
		t.Fatal("成功一轮后，坏格式报错应整段从上下文消失，实际仍在")
	}
	// ② 该轮 token 退还
	if res.Usage.TotalTokens != 0 {
		t.Fatalf("坏格式轮 token 应退还为 0，实得 %d", res.Usage.TotalTokens)
	}
	// ③ 坏格式轮不吃轮次预算：MaxRounds=2 仍应 natural（原版会撞 max_rounds）
	if res.ExitKind != "natural" {
		t.Fatalf("应 natural 收尾，实得 ExitKind=%q", res.ExitKind)
	}
	if len(*calls) < 3 {
		t.Fatalf("应跑满 3 轮，实得 %d", len(*calls))
	}
}
