package loopcore

// dedupe_hint_test.go —— 「重复调用提示」的措辞判据（2026-11-05 Mr2109 定）。
//
// 为什么要有这条：提示原来写「不要重复调用」，模型读成「别再动手」⇒ 直接交结论、不落件
// （2026-11-05 edge-node 实证）。现在要求同时表达：换做法 / 不表示收工 / 该落的件与验证仍须完成。
//
// 三格：① 第 1 次调用回包不得出现该提示（负控）；② 第 2 次相同调用必须出现；
//      ③ 提示里三个正向要素逐字齐（换一种做法 / 不表示收工 / 该落的件、该跑的验证仍须完成）。

import (
	"context"
	"strings"
	"testing"
)

func TestDedupeHintAllowsContinuing(t *testing.T) {
	same := Response{ToolCalls: []ToolCall{{ID: "c", Name: "bash", Args: map[string]any{"command": "same"}, RawArgs: `{}`}}}
	infer, _ := mockInfer([]Response{same, same, {Content: "done"}})
	d := Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			return "out", "1ms", nil
		},
	}
	res := Run(context.Background(), Config{MaxRounds: 10}, "m", "sys", nil, d)
	if len(res.Traces) < 2 {
		t.Fatalf("应至少两条工具轨迹，实得 %d", len(res.Traces))
	}
	if strings.Contains(res.Traces[0].Result, "次完全相同的调用") {
		t.Errorf("第 1 次调用不应出现重复提示（负控），实得：%s", res.Traces[0].Result)
	}
	hit := ""
	for _, tr := range res.Traces[1:] {
		if strings.Contains(tr.Result, "次完全相同的调用") {
			hit = tr.Result
			break
		}
	}
	if hit == "" {
		t.Fatalf("第 2 次相同调用必须出现重复提示，实测未出现（traces=%d）", len(res.Traces))
	}
	// 2026-11-26：文案改为「带结果指纹 + 复核可直接采信」（不再只说「请换一种做法」）——
	// 判据随之换成新口径的三要素：指纹、复核可采信、不表示收工。
	for _, want := range []string{"结果指纹 sha256=", "直接采信这个读数", "这不表示收工", "该落的件、该跑的验证仍须完成"} {
		if !strings.Contains(hit, want) {
			t.Errorf("提示缺正向要素 %q，实得：%s", want, hit)
		}
	}
}
