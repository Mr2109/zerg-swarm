package loopcore

import (
	"context"
	"strings"
	"testing"
)

// gap19_tool_evidence_test.go — GAP-20261210-19：正文空但有工具成果 ⇒ 判 draft_not_final。

// ① 零正文 + 工具成果 ⇒ draft_not_final（不判 no_conclusion）
func TestGap19_EmptyContentWithToolTraces_DraftNotFinal(t *testing.T) {
	infer, _ := mockInfer([]Response{
		{ToolCalls: []ToolCall{{ID: "c1", Name: "zerg", Args: map[string]any{"command": "zerg version"}, RawArgs: `{"command":"zerg version"}`}}},
		{Content: ""}, // 触发 forcedOnce
		{Content: ""}, // 进入 forcedOnce 块 → 判 traces > 0
	})
	d := Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			return "zerg v1", "5ms", nil
		},
	}
	res := Run(context.Background(), Config{MaxRounds: 5}, "m", "sys", nil, d)
	if res.ExitKind != "draft_not_final" {
		t.Fatalf("应判 draft_not_final，实际 %q", res.ExitKind)
	}
	if !strings.Contains(res.Content, "工具成果摘要") {
		t.Fatalf("正文应含工具摘要，实际 %q", res.Content)
	}
	if len(res.Traces) == 0 {
		t.Fatal("应有工具轨迹")
	}
}

// ② 零正文 + 零工具 ⇒ 仍 no_conclusion
func TestGap19_EmptyContentNoTraces_StillNoConclusion(t *testing.T) {
	infer, _ := mockInfer([]Response{
		{Content: ""}, // 触发 forcedOnce
		{Content: ""}, // 进入 forcedOnce 块 → traces == 0 → no_conclusion
	})
	d := Deps{Infer: infer}
	res := Run(context.Background(), Config{MaxRounds: 5}, "m", "sys", nil, d)
	if res.ExitKind != "no_conclusion" {
		t.Fatalf("应判 no_conclusion，实际 %q", res.ExitKind)
	}
}

// ③ 正常有正文 ⇒ natural（不变）
func TestGap19_NormalContent_StaysNatural(t *testing.T) {
	infer, _ := mockInfer([]Response{{Content: "结论：完成。"}})
	d := Deps{Infer: infer}
	res := Run(context.Background(), Config{MaxRounds: 5}, "m", "sys", nil, d)
	if res.ExitKind != "natural" {
		t.Fatalf("应判 natural，实际 %q", res.ExitKind)
	}
}
