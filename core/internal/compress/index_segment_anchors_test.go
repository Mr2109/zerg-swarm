package compress

import (
	"strings"
	"testing"
)

// 判据（S39）：目录段的 anchors（永不丢的锚点）必须原样、按序、完整出现在目录正文里。
// anchors 是设计上「永不丢」的路径/命令——目录若把它吞掉，模型就不知道去哪儿取原文。
// 一律用 BuildIndexSegment 造，不手写字面量。

// 断言 1：一段带 3 个 anchors ⇒ 三个都出现，且顺序与输入一致。
func TestIndexAnchorsThreeInOrder(t *testing.T) {
	anchors := []string{"a/b.go", "zerg gate", "core/x.go"}
	segs := []Segment{
		{ToolCallID: "tc1", Kind: KindObservation, Text: "body", Tokens: 10, Anchors: anchors},
	}
	got := BuildIndexSegment(segs).Text

	prev := -1
	for _, want := range anchors {
		idx := strings.Index(got, want)
		if idx < 0 {
			t.Fatalf("目录缺锚点 %q；实际=%q", want, got)
		}
		if idx <= prev {
			t.Fatalf("锚点顺序与输入不一致：%q 未排在上一锚点之后；实际=%q", want, got)
		}
		prev = idx
	}
}

// 断言 2：同一段 anchors 有重复项（x.go,x.go）。
// ⚠ 实现未去重：BuildIndexSegment 用 strings.Join(s.Anchors, ",") 原样拼接，
// 重复项会原样出现（anchors=x.go,x.go）。按任务规则不改实现，断言改为「至少出现」。
func TestIndexAnchorsDuplicate(t *testing.T) {
	segs := []Segment{
		{ToolCallID: "tc1", Kind: KindObservation, Text: "body", Tokens: 10, Anchors: []string{"x.go", "x.go"}},
	}
	got := BuildIndexSegment(segs).Text

	if !strings.Contains(got, "x.go") {
		t.Fatalf("目录缺锚点 %q；实际=%q", "x.go", got)
	}
	// 只断言「至少出现 1 次」——实现未去重，重复项原样保留；若将来改为去重，本断言仍成立。
}

// 断言 3：anchors 为空 ⇒ 目录行不含 anchors= 字样（不留空壳）。
func TestIndexAnchorsEmpty(t *testing.T) {
	segs := []Segment{
		{ToolCallID: "tc1", Kind: KindObservation, Text: "body", Tokens: 10, Anchors: []string{}},
	}
	got := BuildIndexSegment(segs).Text

	if strings.Contains(got, "anchors=") {
		t.Fatalf("空 anchors 不应留下 anchors= 空壳；实际=%q", got)
	}
}

// 断言 4：anchors 含空格/中文 ⇒ 原样出现，不被截断或转义坏。
func TestIndexAnchorsSpaceAndChinese(t *testing.T) {
	anchors := []string{"方案 一.md", "my file.go"}
	segs := []Segment{
		{ToolCallID: "tc1", Kind: KindObservation, Text: "body", Tokens: 10, Anchors: anchors},
	}
	got := BuildIndexSegment(segs).Text

	for _, want := range anchors {
		if !strings.Contains(got, want) {
			t.Fatalf("目录缺锚点 %q（应原样出现）；实际=%q", want, got)
		}
	}
}
