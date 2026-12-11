package compress_test

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// index_segment_idem_test.go —— 「多次压缩不叠加目录段」（幂等）判据（三条断言）。
//
// 被测真源：compress.AppendIndexSegmentDropped（index_segment.go:87-125）。
// 背景：单次压缩的端到端判据已有（chat/compact_index_e2e_test.go），但**连续两次
// 压缩**（第二轮时窗口里已有目录段）从未验过 —— 一旦幂等判断被改坏，目录段会
// 越压越多，反噬预算。本件钉住这条不变量。
//
// ★ 造目录段一律走 compress.BuildIndexSegment（与实现同一格式源），
//   ✗ 不手写字面量 —— 避免与实现格式漂移。

// 断言①：kept 里已有 1 条 KindIndex、input 给 3 段（都不在 kept 里）
// ⇒ 返回切片长度不变（不追加第二条目录段），且 KindIndex 仍只有 1 条。
func TestIndexIdem_ExistingIndexNotAppended(t *testing.T) {
	idx := compress.BuildIndexSegment([]compress.Segment{{Text: "x", Tokens: 1}})
	kept := []compress.Segment{
		{Kind: compress.KindObservation, Text: "kept body", ToolCallID: "tc-keep"},
		idx,
	}
	input := []compress.Segment{
		{Kind: compress.KindObservation, Text: "alpha body text", ToolCallID: "tc-1"},
		{Kind: compress.KindObservation, Text: "beta body text", ToolCallID: "tc-2"},
		{Kind: compress.KindObservation, Text: "gamma body text", ToolCallID: "tc-3"},
	}

	result := compress.AppendIndexSegmentDropped(kept, input)

	if len(result) != len(kept) {
		t.Fatalf("kept 已有目录段时长度变了：len=%d, want %d（目录段被叠加）", len(result), len(kept))
	}
	n := 0
	for _, s := range result {
		if s.Kind == compress.KindIndex {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("KindIndex 段数 = %d, want 1（幂等判断失效，目录段在叠加）", n)
	}
}

// 断言②：连续调 AppendIndexSegmentDropped 三次（每次把上次结果当 kept）
// ⇒ 目录段数量恒为 1（不叠加）。
func TestIndexIdem_ThreeRoundsStayOne(t *testing.T) {
	idx := compress.BuildIndexSegment([]compress.Segment{{Text: "x", Tokens: 1}})
	kept := []compress.Segment{idx}
	input := []compress.Segment{
		{Kind: compress.KindObservation, Text: "alpha body text", ToolCallID: "tc-1"},
		{Kind: compress.KindObservation, Text: "beta body text", ToolCallID: "tc-2"},
		{Kind: compress.KindObservation, Text: "gamma body text", ToolCallID: "tc-3"},
	}

	for round := 1; round <= 3; round++ {
		kept = compress.AppendIndexSegmentDropped(kept, input)
		n := 0
		for _, s := range kept {
			if s.Kind == compress.KindIndex {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("第 %d 轮后 KindIndex 段数 = %d, want 1（多轮压缩叠加了目录段）", round, n)
		}
	}
}

// 断言③：目录段文案在第二次调用后逐字节不变（不许被重写成新内容）。
func TestIndexIdem_IndexTextByteStable(t *testing.T) {
	idx := compress.BuildIndexSegment([]compress.Segment{{Text: "x", Tokens: 1}})
	kept := []compress.Segment{idx}
	input := []compress.Segment{
		{Kind: compress.KindObservation, Text: "alpha body text", ToolCallID: "tc-1"},
		{Kind: compress.KindObservation, Text: "beta body text", ToolCallID: "tc-2"},
		{Kind: compress.KindObservation, Text: "gamma body text", ToolCallID: "tc-3"},
	}

	kept = compress.AppendIndexSegmentDropped(kept, input)
	kept = compress.AppendIndexSegmentDropped(kept, input)

	var found string
	for _, s := range kept {
		if s.Kind == compress.KindIndex {
			found = s.Text
			break
		}
	}
	if found != idx.Text {
		t.Errorf("目录段文案被改写了：want=%q got=%q", idx.Text, found)
	}
}
