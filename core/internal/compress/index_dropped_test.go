package compress_test

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// index_dropped_test.go —— 「目录条只留指针、只折被压掉的段」的判据（四条断言）。
//
// 被测真源：compress.AppendIndexSegmentDropped（index_segment.go:83-114）。
// 纯函数测：不接模型/网关。

func TestIndexDropped_EmptyKeptTwoInput(t *testing.T) {
	input := []compress.Segment{
		{Kind: compress.KindObservation, Text: "alpha body text", ToolCallID: "tc-1", Anchors: []string{"a.go"}},
		{Kind: compress.KindObservation, Text: "beta body text", ToolCallID: "tc-2", Anchors: []string{"b.go"}},
	}
	kept := []compress.Segment{}

	result := compress.AppendIndexSegmentDropped(kept, input)

	// 断言①：结果含 1 条目录段（kept 空 ⇒ dropped=input 两段 ⇒ append(kept,idx)=1 条）；
	// 目录段文本含两行指针（每段一行），不含任何段正文。
	if len(result) != 1 {
		t.Fatalf("expected 1 segment (index), got %d", len(result))
	}
	idx := result[0]
	if idx.Kind != compress.KindIndex {
		t.Fatalf("expected KindIndex, got %v", idx.Kind)
	}
	if !strings.Contains(idx.Text, "tc-1") || !strings.Contains(idx.Text, "tc-2") {
		t.Fatalf("index should contain both segment identities, got: %s", idx.Text)
	}
	if strings.Contains(idx.Text, "alpha body text") || strings.Contains(idx.Text, "beta body text") {
		t.Fatalf("index must NOT contain segment body text, got: %s", idx.Text)
	}
}

func TestIndexDropped_KeptContainsOneSegment(t *testing.T) {
	segA := compress.Segment{Kind: compress.KindObservation, Text: "alpha body text", ToolCallID: "tc-1", Anchors: []string{"a.go"}}
	segB := compress.Segment{Kind: compress.KindObservation, Text: "beta body text", ToolCallID: "tc-2", Anchors: []string{"b.go"}}

	kept := []compress.Segment{segA}
	input := []compress.Segment{segA, segB}

	result := compress.AppendIndexSegmentDropped(kept, input)

	// 断言②：只有 segB（没被保留的）进目录；segA 的身份和正文都不许出现。
	if len(result) != 2 {
		t.Fatalf("expected 2 segments (kept + index), got %d", len(result))
	}
	idx := result[1]
	if idx.Kind != compress.KindIndex {
		t.Fatalf("expected KindIndex, got %v", idx.Kind)
	}
	if !strings.Contains(idx.Text, "tc-2") {
		t.Fatalf("index should contain tc-2, got: %s", idx.Text)
	}
	if strings.Contains(idx.Text, "tc-1") {
		t.Fatalf("index must NOT contain kept segment identity tc-1, got: %s", idx.Text)
	}
	if strings.Contains(idx.Text, "alpha body text") {
		t.Fatalf("index must NOT contain kept segment text, got: %s", idx.Text)
	}
}

func TestIndexDropped_PinnedSegmentNotInIndex(t *testing.T) {
	pinned := compress.Segment{Kind: compress.KindObservation, Text: "pinned body", ToolCallID: "tc-pin", Pinned: true}
	droppable := compress.Segment{Kind: compress.KindObservation, Text: "droppable body", ToolCallID: "tc-drop", Anchors: []string{"c.go"}}

	kept := []compress.Segment{}
	input := []compress.Segment{pinned, droppable}

	result := compress.AppendIndexSegmentDropped(kept, input)

	// 断言③：Pinned 段不进目录——目录里只有 tc-drop，不含 tc-pin。
	if len(result) != 1 {
		t.Fatalf("expected 1 segment (index), got %d", len(result))
	}
	idx := result[0]
	if idx.Kind != compress.KindIndex {
		t.Fatalf("expected KindIndex, got %v", idx.Kind)
	}
	if !strings.Contains(idx.Text, "tc-drop") {
		t.Fatalf("index should contain tc-drop, got: %s", idx.Text)
	}
	if strings.Contains(idx.Text, "tc-pin") {
		t.Fatalf("index must NOT contain Pinned segment identity, got: %s", idx.Text)
	}
}

func TestIndexDropped_IdempotentWhenKeptHasIndex(t *testing.T) {
	existingIdx := compress.Segment{Kind: compress.KindIndex, Text: "#0 · old · observation · 10 tok · anchors=x.go"}
	seg := compress.Segment{Kind: compress.KindObservation, Text: "new body", ToolCallID: "tc-new", Anchors: []string{"y.go"}}

	kept := []compress.Segment{existingIdx}
	input := []compress.Segment{seg}

	result := compress.AppendIndexSegmentDropped(kept, input)

	// 断言④：kept 里已有 KindIndex ⇒ 直接返回原 kept（幂等，不叠加第二条目录）。
	if len(result) != 1 {
		t.Fatalf("expected 1 segment (original kept), got %d", len(result))
	}
	// ★ 2026-12-09 父代修：Segment 含 []string（Anchors）⇒ 结构体不可比较（vet/build 直接红）。
	//   按身份字段比，别整struct比。
	if result[0].Kind != existingIdx.Kind || result[0].Text != existingIdx.Text ||
		result[0].ToolCallID != existingIdx.ToolCallID {
		t.Fatalf("expected original kept returned as-is, got %+v", result[0])
	}
}
