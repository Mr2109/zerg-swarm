package compress

import (
	"strings"
	"testing"
)

// --- S13 粘性钩子测试 ---

// TestStickyNoOptsSameAsBefore —— 不传 opts ⇒ 与改动前行为一致（同一组段，head/tail 划分与既有测试口径相同）。
func TestStickyNoOptsSameAsBefore(t *testing.T) {
	// 造 12 段（与 T1 同口径：每段约 1000 汉字 ⇒ 12 段 ≈ 12000 token，tail 下限 10000 停在中间）。
	segs := make([]Segment, 0, 12)
	for i := 0; i < 12; i++ {
		if i%3 == 0 {
			segs = append(segs, mkID(strings.Repeat("中文测试"+string(rune('A'+i)), 1000), "id-0001"))
		} else {
			segs = append(segs, mk(strings.Repeat("段落"+string(rune('a'+i)), 1000)))
		}
	}

	// 不传 opts（变参扩展 ⇒ 既有调用形态不变）。
	batches, tail, err := planByTokens(segs, 100_000, 0.025, 8000)
	if err != nil {
		t.Fatalf("不应报错：%v", err)
	}
	if len(batches) == 0 {
		t.Fatal("应产生至少一个批次")
	}
	if len(tail) == 0 {
		t.Fatal("应至少保留一段尾部")
	}

	// 拼回逐字相等 + 顺序一致（与 T1 同口径）。
	var want string
	for _, s := range segs {
		want += s.Text
	}
	got := joinBatchesTail(batches, tail)
	if got != want {
		t.Fatalf("拼回文本逐字不等：长度 got=%d want=%d", len(got), len(want))
	}

	var gotSegs []Segment
	for _, batch := range batches {
		gotSegs = append(gotSegs, batch...)
	}
	gotSegs = append(gotSegs, tail...)
	if len(gotSegs) != len(segs) {
		t.Fatalf("段数不一致：got=%d want=%d", len(gotSegs), len(segs))
	}
	for i := range segs {
		if gotSegs[i].Text != segs[i].Text {
			t.Fatalf("位置 %d 文本不等\n got=%q\n want=%q", i, gotSegs[i].Text, segs[i].Text)
		}
	}
}

// TestStickyWithStickyForcesTail —— 传 WithSticky ⇒ 该段出现在 tail 里，即使按预算它本该进 head。
func TestStickyWithStickyForcesTail(t *testing.T) {
	// 造 12 段（与 T1 同口径）。
	segs := make([]Segment, 0, 12)
	for i := 0; i < 12; i++ {
		if i%3 == 0 {
			segs = append(segs, mkID(strings.Repeat("中文测试"+string(rune('A'+i)), 1000), "id-0001"))
		} else {
			segs = append(segs, mk(strings.Repeat("段落"+string(rune('a'+i)), 1000)))
		}
	}

	// 选第 1 段（按预算 tailStart=8 ⇒ 它本该进 head）标粘性。
	// 段键 = ToolCallID（Segment 无 ID 字段）；本段 ToolCallID=""，与 Pinned 同级必留。
	stickySeg := segs[1]
	stickyIDs := map[string]bool{stickySeg.ToolCallID: true}

	// 传 WithSticky。
	batches, tail, err := planByTokens(segs, 100_000, 0.025, 8000, WithSticky(stickyIDs))
	if err != nil {
		t.Fatalf("不应报错：%v", err)
	}

	// 必须在 tail 中。
	foundInTail := false
	for _, s := range tail {
		if s.Text == stickySeg.Text {
			foundInTail = true
		}
	}
	if !foundInTail {
		t.Fatal("粘性段必须出现在 tail")
	}

	// 不能在任一批次。
	if containsSeg(batches, stickySeg) {
		t.Fatal("粘性段不得出现在任何 batch")
	}
}
