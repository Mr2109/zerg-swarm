package compress

import (
	"context"
	"strings"
	"testing"
)

// 判据（GAP-20261124-04 第三层）：历史被合并成**一条超大分段**时，必须能切开并真压下去。
// 现场：segs=1 + KeepRecent=3 ⇒ 唯一分段被判"必留" ⇒ 摘要器一次都没被调用
//
//	⇒ mechanism=prune / reason="摘要结果超 MaxRatio(0.25)：109867 → 109867"。
func TestSummaryEngineSplitsMonolithicSegment(t *testing.T) {
	big := strings.Repeat("这是很久以前读进来的工具回执内容，占地方但不重要。", 4000) // 约 6 万 token 级
	segs := []Segment{{Kind: "tool", Text: big, Source: "test"}}

	called := 0
	eng := &SummaryEngine{Summarize: func(ctx context.Context, in []Segment) ([]Segment, error) {
		called++
		return []Segment{{Kind: "summary", Text: "【上下文摘要】早期工具回执已归并（结论见后续 assistant 消息）。", Source: "test"}}, nil
	}}

	pol := Policy{
		Budget:     EstimateTokens(big) / 2, // 必须压到一半以下才算过
		CompactPct: 0,
		KeepRecent: 3,
	}
	out, mech, err := eng.Compress(context.Background(), segs, pol)
	if err != nil {
		t.Fatalf("压不动: %v（这正是本次要治的病）", err)
	}
	if called == 0 {
		t.Fatal("摘要器一次都没被调用（超大分段没被切开 ⇒ 全段被判必留）")
	}
	if mech != "summarize" && mech != "summary" {
		t.Fatalf("机制应为 summarize，实得 %q", mech)
	}
	if after := TotalTokens(out); after >= TotalTokens(segs) {
		t.Fatalf("压完没有变小：%d → %d", TotalTokens(segs), after)
	}
}

// 判据：切分不丢字（只切不改）。
func TestSplitOversizedKeepsAllText(t *testing.T) {
	text := strings.Repeat("甲", 5000)
	segs := []Segment{{Kind: "tool", Text: text}}
	out, split := splitOversizedSegments(segs, 200)
	if !split {
		t.Fatal("应报告已切分")
	}
	if len(out) < 2 {
		t.Fatalf("应切成多段，实得 %d", len(out))
	}
	var b strings.Builder
	for _, s := range out {
		b.WriteString(s.Text)
	}
	if b.String() != text {
		t.Fatal("切分后拼回来的文本必须逐字等于原文")
	}
}
