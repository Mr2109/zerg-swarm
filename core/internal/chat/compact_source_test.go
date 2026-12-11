package chat

import "testing"

// ★ 2026-11-10（task-1794116303002373000）：本批只测「source 标注」与「token 口径」两件事，
// ✗ 不测整个压缩流程（触发比例 / 中段切分 / 保护段都不在此单）。

// TestPlanCompactSourceIsEstimate — 干跑 PlanCompact 拿不到引擎回报 ⇒ source 恒为 estimate。
func TestPlanCompactSourceIsEstimate(t *testing.T) {
	msgs := make([]*Message, 0, 5)
	for i := 0; i < 5; i++ {
		msgs = append(msgs, &Message{
			Role:      "assistant",
			Content:   "content-body-" + string(rune('a'+i)),
			Reasoning: "thinking-body-" + string(rune('x'+i)), // 带思考流，照算 estimate
		})
	}

	p := PlanCompact(msgs, "gpt-4o-mini", "system prompt", "{}")

	if p.Source != "estimate" {
		t.Fatalf("source = %q，干跑拿不到引擎回报，恒为 estimate；p.Source = %q", "estimate", p.Source)
	}
}

// TestCompactMessageTokensExcludesReasoning — 口径：只数 Content + ToolCalls，Reasoning 不计。
//
// 两条消息 Content 相同、ToolCalls 相同，仅 Reasoning 长短不同：
// compactMessageTokens 须相等（思考不进口径）；compactReasoningTokens(B) 须 > 0（思考仍可观测）。
func TestCompactMessageTokensExcludesReasoning(t *testing.T) {
	const content = "shared content body, repeated shared content body"

	a := &Message{Role: "assistant", Content: content}                 // Reasoning = 空
	b := &Message{Role: "assistant", Content: content, Reasoning: "x"} // Reasoning = 长

	gotA := compactMessageTokens(*a)
	gotB := compactMessageTokens(*b)

	if gotA != gotB {
		t.Fatalf("reasoning 长短改变了口径：compactMessageTokens(A)=%d, compactMessageTokens(B)=%d，应相等", gotA, gotB)
	}

	if gotB == 0 {
		t.Fatalf("compactMessageTokens(B) = 0，非空 Content 应算出 > 0 的估算")
	}

	if gotReasoning := compactReasoningTokens(*b); gotReasoning <= 0 {
		t.Fatalf("compactReasoningTokens(B) = %d，长思考流须 > 0（仍须可观测）", gotReasoning)
	}
}
