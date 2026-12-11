package compress

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestIndexSegmentKind(t *testing.T) {
	segs := []Segment{
		{ToolCallID: "tc1", Text: "hello world", Tokens: 10},
		{RawPtr: "ptr2", Text: "second line", Tokens: 20},
		{Text: "third segment", Tokens: 30},
	}
	result := BuildIndexSegment(segs)
	if result.Kind != KindIndex {
		t.Fatalf("Kind = %q, want %q", result.Kind, KindIndex)
	}
}

// 判据（2026-12-09 父代改口径）：目录只留指针，**不留正文**。
//
// 原判据断言「含每段首行」——实测证明那是错的：被压掉的早期任务书开头会随首行原样
// 回到窗口，`TestCompact10StepTaskSurvivesCompaction` 断言②判「没有真压」。
// 现在改为：每段的身份/kind/tokens 必须在，正文一个字都不许在。
func TestIndexSegmentListsPointersNotBody(t *testing.T) {
	segs := []Segment{
		{ToolCallID: "tc1", Kind: KindObservation, Text: "hello world", Tokens: 10},
		{RawPtr: "ptr2", Kind: KindTrajectory, Text: "second line", Tokens: 20},
		{Kind: KindObservation, Text: "third segment", Tokens: 30, Anchors: []string{"a/b.go", "zerg gate"}},
	}
	got := BuildIndexSegment(segs).Text

	for _, want := range []string{"tc1", "ptr2", "seq-2", "10 tok", "20 tok", "30 tok", "a/b.go", "zerg gate"} {
		if !strings.Contains(got, want) {
			t.Fatalf("目录缺 %q；实际=%q", want, got)
		}
	}
	for _, body := range []string{"hello world", "second line", "third segment"} {
		if strings.Contains(got, body) {
			t.Fatalf("目录里出现了段正文 %q（只许留指针）：%q", body, got)
		}
	}
}

func TestIndexSegmentLineLimit(t *testing.T) {
	segs := make([]Segment, 45)
	for i := range segs {
		segs[i] = Segment{Text: "x", Tokens: 1}
	}
	result := BuildIndexSegment(segs)
	lines := strings.Split(result.Text, "\n")
	// ★ 2026-12-10：多了 1 行抬头（【段目录】）⇒ 上限从 41 改 42（正文 40 + 溢出行 1 + 抬头 1）。
	if len(lines) > 42 {
		t.Fatalf("lines = %d, want <= 42", len(lines))
	}
	if !strings.Contains(result.Text, "另") {
		t.Fatalf("output missing overflow marker")
	}
}

func TestIndexSegmentEmpty(t *testing.T) {
	result := BuildIndexSegment(nil)
	if result.Kind != "" {
		t.Fatalf("empty input should return zero-value Segment, got Kind=%q", result.Kind)
	}
}

// 判据 5（父代补 · 2026-12-09 改口径）：中文正文**一个字都不许**出现在目录里。
// （原判据是「含前 60 个汉字」，与「不留正文」冲突，已按新口径替换。）
func TestIndexSegmentNoChineseBodyLeak(t *testing.T) {
	long := strings.Repeat("汉", 200)
	seg := BuildIndexSegment([]Segment{{Kind: KindObservation, Text: long, Tokens: 200}})
	if !utf8.ValidString(seg.Text) {
		t.Fatalf("目录不是合法 UTF-8：%q", seg.Text)
	}
	if strings.Contains(seg.Text, "汉") {
		t.Fatalf("目录里出现了正文汉字（不许留正文）：%q", seg.Text)
	}
}
