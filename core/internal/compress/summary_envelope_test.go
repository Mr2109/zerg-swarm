package compress

import (
	"strings"
	"testing"
)

// TestWrapCompactedSummaryIdempotent —— 套两次 == 套一次（二次压缩不许把前缀叠两份）。
func TestWrapCompactedSummaryIdempotent(t *testing.T) {
	once := wrapCompactedSummary("压缩后的正文")
	twice := wrapCompactedSummary(once)
	if strings.Count(twice, CompactedSummaryHeader) != 1 {
		t.Fatalf("前缀叠了 %d 份（应为 1）\n%s", strings.Count(twice, CompactedSummaryHeader), twice)
	}
	if strings.Count(twice, CompactedSummaryEnd) != 1 {
		t.Fatalf("结束标记叠了 %d 份（应为 1）", strings.Count(twice, CompactedSummaryEnd))
	}
	if once != twice {
		t.Fatalf("幂等被破坏：\n一次=%q\n两次=%q", once, twice)
	}
}

// TestWrapCompactedSummaryCarriesClauses —— 三句必在：参考非指令 / 只答最新一轮 / 工具仍可用。
func TestWrapCompactedSummaryCarriesClauses(t *testing.T) {
	got := wrapCompactedSummary("正文")
	for _, need := range []string{
		"REFERENCE ONLY",
		"NOT as active instructions",
		"Respond ONLY to the latest user message",
		"工具面仍然完全可用",
	} {
		if !strings.Contains(got, need) {
			t.Errorf("信封缺 %q", need)
		}
	}
	if !strings.HasPrefix(got, CompactedSummaryHeader) || !strings.HasSuffix(got, CompactedSummaryEnd) {
		t.Errorf("信封首尾不对：%q", got)
	}
}

// TestStripSummaryEnvelopeHalfWrapped —— 半套（只有头 / 只有尾）也能剥净。
func TestStripSummaryEnvelopeHalfWrapped(t *testing.T) {
	cases := []string{
		CompactedSummaryHeader + "\n\n正文",
		"正文\n\n" + CompactedSummaryEnd,
		CompactedSummaryHeader + "\n\n正文\n\n" + CompactedSummaryEnd,
	}
	for i, c := range cases {
		if got := stripSummaryEnvelope(c); got != "正文" {
			t.Errorf("case%d 剥出 %q（应为 正文）", i, got)
		}
	}
}

// TestWrapEmptyBodyKeepsOriginal —— 空正文不造信封（不许输出"只有前缀没有内容"的怪段）。
func TestWrapEmptyBodyKeepsOriginal(t *testing.T) {
	if got := wrapCompactedSummary("   "); got != "   " {
		t.Errorf("空正文被改造：%q", got)
	}
}
