package compress

import (
	"strings"
	"testing"
)

// --- 辅助构造 ---

// mk 造一段普通观察段。
func mk(text string) Segment {
	return Segment{Kind: KindObservation, Text: text, ToolCallID: ""}
}

// mkID 造一段带 tool_call_id 的观察段。
func mkID(text, id string) Segment {
	return Segment{Kind: KindObservation, Text: text, ToolCallID: id}
}

// mkTraj 造一段轨迹段（segmentToolID 对非观察段返回 ""，故不带 id）。
func mkTraj(text string) Segment {
	return Segment{Kind: KindTrajectory, Text: text}
}

// joinBatchesTail 把 batches（按序）+ tail 的 Text 拼成一段，逐字等于原 segs 顺序拼接。
func joinBatchesTail(batches [][]Segment, tail []Segment) string {
	var b strings.Builder
	for _, batch := range batches {
		for _, s := range batch {
			b.WriteString(s.Text)
		}
	}
	for _, s := range tail {
		b.WriteString(s.Text)
	}
	return b.String()
}

// containsSeg 断言 seg 出现在某个 batch 内（逐段匹配）。
func containsSeg(batches [][]Segment, seg Segment) bool {
	for _, batch := range batches {
		for _, s := range batch {
			if s.Text == seg.Text && s.ToolCallID == seg.ToolCallID && s.Pinned == seg.Pinned {
				return true
			}
		}
	}
	return false
}

// --- T1 ---

// 造 12 段（含中文与 tool_call_id）：batches+tail 拼回的 Text 序列与原 segs 逐字相等、顺序一致。
func TestPlanKeepsTextAndOrder(t *testing.T) {
	segs := make([]Segment, 0, 12)
	// 每段约 1000 汉字 ⇒ 12 段 ≈ 12000 token，使 tail（下限 10000）停在中间、head 非空。
	for i := 0; i < 12; i++ {
		if i%3 == 0 {
			segs = append(segs, mkID(strings.Repeat("中文测试"+string(rune('A'+i)), 1000), "id-0001"))
		} else {
			segs = append(segs, mk(strings.Repeat("段落"+string(rune('a'+i)), 1000)))
		}
	}

	var want string
	for _, s := range segs {
		want += s.Text
	}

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

	got := joinBatchesTail(batches, tail)
	if got != want {
		t.Fatalf("拼回文本逐字不等：长度 got=%d want=%d", len(got), len(want))
	}

	// 顺序一致：逐段比对。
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

// --- T2 ---

// 把中段标 Pinned：断言它出现在 tail 且不在任何 batch。
func TestPlanPinnedAlwaysInTail(t *testing.T) {
	segs := make([]Segment, 0, 12)
	for i := 0; i < 12; i++ {
		segs = append(segs, mk(strings.Repeat("段"+string(rune('a'+i)), 1000)))
	}
	// 中段标 Pinned
	segs[5].Pinned = true
	pinnedSeg := segs[5]

	batches, tail, err := planByTokens(segs, 100_000, 0.025, 8000)
	if err != nil {
		t.Fatalf("不应报错：%v", err)
	}

	// 必须在 tail 中。
	foundInTail := false
	for _, s := range tail {
		if s.Text == pinnedSeg.Text {
			foundInTail = true
		}
	}
	if !foundInTail {
		t.Fatal("Pinned 段必须出现在 tail")
	}

	// 不能在任一批次。
	if containsSeg(batches, pinnedSeg) {
		t.Fatal("Pinned 段不得出现在任何 batch")
	}
}

// --- T3 ---

// 全部 Pinned ⇒ err 非 nil 且 batches 为空。
func TestPlanAllPinnedShortCircuits(t *testing.T) {
	segs := make([]Segment, 0, 12)
	for i := 0; i < 12; i++ {
		s := mk(strings.Repeat("段"+string(rune('a'+i)), 1000))
		s.Pinned = true
		segs = append(segs, s)
	}

	batches, tail, err := planByTokens(segs, 100_000, 0.025, 8000)
	if err == nil {
		t.Fatal("全部 Pinned 应返回非 nil err")
	}
	if batches != nil && len(batches) > 0 {
		t.Fatalf("全部 Pinned 不应产生任何批次，实得 %d 批", len(batches))
	}
	// 短路：不调用任何 Infer（本函数本就不调 Infer）——断言 batches 为空即可。
	if len(tail) == 0 {
		t.Fatal("tail 应含全部 Pinned 段")
	}
}

// --- T4 ---

// 同一 id 的 3 段被 batchTok 卡在中间：断言 3 段在同一批。
func TestPlanToolCallIDNeverSplitAcrossBatches(t *testing.T) {
	segs := make([]Segment, 0, 12)
	// 先放若干不带 id 的普通段占位（制造“中间”位置）。
	for i := 0; i < 2; i++ {
		segs = append(segs, mk(strings.Repeat("普通"+string(rune('a'+i)), 1000)))
	}
	// 3 段带同一 id，每段约 4000 token，合计约 12000 > batchTok(8000)，单段 < 8000。
	for i := 0; i < 3; i++ {
		segs = append(segs, mkID(strings.Repeat("同id"+string(rune('b'+i)), 4000), "same-id"))
	}
	// 尾部若干段（进 tail）。
	for i := 0; i < 2; i++ {
		segs = append(segs, mk(strings.Repeat("尾段"+string(rune('c'+i)), 1000)))
	}

	batches, _, err := planByTokens(segs, 100_000, 0.025, 8000)
	if err != nil {
		t.Fatalf("不应报错：%v", err)
	}

	// 找到包含第一条 same-id 段的批次。
	targetID := "same-id"
	targetIdx := -1
	for bi, batch := range batches {
		for _, s := range batch {
			if s.Text == segs[2].Text && s.ToolCallID == targetID {
				targetIdx = bi
			}
		}
	}
	if targetIdx < 0 {
		t.Fatal("未找到含 same-id 段的批次")
	}

	targetBatch := batches[targetIdx]
	// 3 段 must 全部在同一批内。
	count := 0
	for _, s := range targetBatch {
		if s.ToolCallID == targetID {
			count++
		}
	}
	if count != 3 {
		t.Fatalf("同一 id 的 3 段必须全部在同一批内，批内计数=%d（应为3）", count)
	}
}

// --- T5 ---

// 一段超长 → 切分后拼回逐字相等、每段 Tokens==0（已清零）。
func TestPlanOversizedSegmentSplitKeepsBytes(t *testing.T) {
	big := strings.Repeat("超长段"+string(rune('x')), 3000) // 约 12000 token > batchTok(8000)

	// big 在 head 区（尾部另留短段进 tail）。
	segs := []Segment{
		mk(big),
		mk(strings.Repeat("尾"+string(rune('z')), 500)),
	}

	batches, tail, err := planByTokens(segs, 100_000, 0.025, 8000)
	_ = tail
	if err != nil {
		t.Fatalf("不应报错：%v", err)
	}

	// 找出被切分出的分段（Text 是 big 的子串且长度 < big）。
	var parts []Segment
	for _, batch := range batches {
		for _, s := range batch {
			// 用子串判定：切分的第 2 片不是 big 的前缀（HasPrefix 会把多片数成 1 片）。
			if len(s.Text) < len(big) && len(s.Text) > 0 && strings.Contains(big, s.Text) {
				parts = append(parts, s)
			}
		}
	}
	if len(parts) < 2 {
		t.Fatalf("超长段应被切分成多段，实得 %d 段", len(parts))
	}

	// 断言口径：拼回逐字相等 + 每段 Tokens==0（已清零，防翻倍）。
	var rebuilt strings.Builder
	for _, p := range parts {
		rebuilt.WriteString(p.Text)
		if p.Tokens != 0 {
			t.Fatalf("切出的分段 Tokens 必须置 0（防翻倍），实得 %d", p.Tokens)
		}
	}
	if rebuilt.String() != big {
		t.Fatalf("切分后拼回的文本必须逐字等于原段：got=%d want=%d", len(rebuilt.String()), len(big))
	}

	// 原始大段不得作为整段出现在任何批次（否则未切）。
	for _, batch := range batches {
		for _, s := range batch {
			if s.Text == big {
				t.Fatal("原始超长段必须被切分，不得以整段出现在批次中")
			}
		}
	}
}
