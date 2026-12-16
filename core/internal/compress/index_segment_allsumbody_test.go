package compress_test

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// index_segment_allsumbody_test.go —— 保留侧全是摘要（正文与原文完全不同）时，
// 目录段仍能生成且包含全部输入段身份。
//
// 被测真源：compress.AppendIndexSegmentDropped（index_segment.go:87-125）。
// 纯函数测：不接模型/网关。

func TestIndexAllSum_AllInputInIndex(t *testing.T) {
	kept := []compress.Segment{
		{
			Kind: compress.KindRepresentation,
			Text: "【上下文摘要】前文已压缩为一段概述，不含任何原文片段。",
		},
	}

	input := []compress.Segment{
		{Kind: compress.KindObservation, ToolCallID: "tc-aaa", Text: "这是第一段原始输出内容，包含一些独特的关键词如 alpha。"},
		{Kind: compress.KindObservation, ToolCallID: "tc-bbb", Text: "这是第二段原始输出内容，包含一些独特的关键词如 beta。"},
		{Kind: compress.KindObservation, ToolCallID: "tc-ccc", Text: "这是第三段原始输出内容，包含一些独特的关键词如 gamma。"},
	}

	result := compress.AppendIndexSegmentDropped(kept, input)

	// 断言 1：返回长度 = 2（kept 1 + 目录 1）。
	if len(result) != 2 {
		t.Fatalf("期望长度 2，实际 %d", len(result))
	}

	// 断言 1（续）：目录里 3 段的身份（ToolCallID）都在。
	idx := result[1]
	if idx.Kind != compress.KindIndex {
		t.Fatalf("第 2 段应为 KindIndex，实际 %s", idx.Kind)
	}
	for _, id := range []string{"tc-aaa", "tc-bbb", "tc-ccc"} {
		if !strings.Contains(idx.Text, id) {
			t.Fatalf("目录正文缺少输入段身份 %q", id)
		}
	}
}

func TestIndexAllSum_PinnedExcluded(t *testing.T) {
	kept := []compress.Segment{
		{
			Kind: compress.KindRepresentation,
			Text: "【上下文摘要】前文已压缩为一段概述，不含任何原文片段。",
		},
	}

	input := []compress.Segment{
		{Kind: compress.KindObservation, ToolCallID: "tc-aaa", Text: "第一段原始输出，独特关键词 alpha。"},
		{Kind: compress.KindObservation, ToolCallID: "tc-pinned", Text: "第二段是 Pinned 段，独特关键词 beta。", Pinned: true},
		{Kind: compress.KindObservation, ToolCallID: "tc-ccc", Text: "第三段原始输出，独特关键词 gamma。"},
	}

	result := compress.AppendIndexSegmentDropped(kept, input)

	// 断言 2：长度仍是 2（kept 1 + 目录 1），但目录不含 Pinned 段。
	if len(result) != 2 {
		t.Fatalf("期望长度 2，实际 %d", len(result))
	}
	idx := result[1]
	if idx.Kind != compress.KindIndex {
		t.Fatalf("第 2 段应为 KindIndex，实际 %s", idx.Kind)
	}
	if strings.Contains(idx.Text, "tc-pinned") {
		t.Fatalf("目录不应包含 Pinned 段 tc-pinned")
	}
	if !strings.Contains(idx.Text, "tc-aaa") {
		t.Fatalf("目录缺少 tc-aaa")
	}
	if !strings.Contains(idx.Text, "tc-ccc") {
		t.Fatalf("目录缺少 tc-ccc")
	}
	// 目录行数：抬头 1 行 + 2 段 = 3 行（比断言 1 少一行）。
	lines := strings.Split(idx.Text, "\n")
	if len(lines) != 3 {
		t.Fatalf("目录行数期望 3（抬头+2段），实际 %d", len(lines))
	}
}

func TestIndexAllSum_NoInputTextInIndex(t *testing.T) {
	kept := []compress.Segment{
		{
			Kind: compress.KindRepresentation,
			Text: "【上下文摘要】前文已压缩为一段概述，不含任何原文片段。",
		},
	}

	input := []compress.Segment{
		{Kind: compress.KindObservation, ToolCallID: "tc-aaa", Text: "第一段原始输出，独特关键词 alpha。"},
		{Kind: compress.KindObservation, ToolCallID: "tc-bbb", Text: "第二段原始输出，独特关键词 beta。"},
		{Kind: compress.KindObservation, ToolCallID: "tc-ccc", Text: "第三段原始输出，独特关键词 gamma。"},
	}

	result := compress.AppendIndexSegmentDropped(kept, input)
	idx := result[1]

	// 断言 3：目录正文不含任何输入段的正文片段（只留指针）。
	for _, s := range input {
		frag := s.Text
		if len([]rune(frag)) > 10 {
			frag = string([]rune(frag)[:10])
		}
		if strings.Contains(idx.Text, frag) {
			t.Fatalf("目录正文不应包含输入段正文片段 %q（段 %s）", frag, s.ToolCallID)
		}
	}
}
