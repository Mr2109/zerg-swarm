package compress_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// index_segment_survives_test.go —— 「索引段不被压缩吃掉」的判据件（四条断言）。
//
// 被测真源：
//   - compress.PrunerFree.Compress（pruner_free.go）—— 剪枝函数，KindIndex 在三处闸里都被跳过；
//   - compress.Guard.Check（guard.go）—— 必留闸，KindIndex 与 Pinned 同等待遇（逐字节必留）。
//
// ★ 本件是**防回归**判据：S9W 已把 L1 语义接上（pruner_free.go:62/85/111 三处 `Kind == KindIndex`
// 跳过），本件锁死该语义 —— 谁把这三处条件删了，本件必红。
//
// 纯函数测：不接模型/网关；Policy 用最小实例（Budget=1000，其余零值）。

// longObsText —— 造一段「超每段上限」的 observation 长文本（>1000 token，远超 Budget×PerOutputPct）。
func longObsText(seed string) string {
	return seed + strings.Repeat("观察数据行，记录工具输出与环境状态。", 200)
}

// longIdxText —— 造一段索引段长文本（同样超上限，证明不是「短到不用剪」才幸存）。
func longIdxText() string {
	return "索引目录：\n" + strings.Repeat("条目 0001 · 路径 core/internal/compress/policy.go · 行 42\n", 100)
}

// ① 剪枝不动索引段：5 个 KindObservation（长文本）+ 1 个 KindIndex（长文本）⇒
//
//	过 PrunerFree.Compress 后，那个 KindIndex 段逐字节原样还在（Text 完全相等）。
func TestIndexSegmentSurvivesPruning(t *testing.T) {
	segs := make([]compress.Segment, 0, 6)
	for i := 0; i < 5; i++ {
		segs = append(segs, compress.Segment{
			Kind:   compress.KindObservation,
			Text:   longObsText("观察段"),
			Tokens: 2000, // 显式给值，避免 EstimateTokens 补全干扰
			Source: "test-obs",
		})
	}
	idxText := longIdxText()
	segs = append(segs, compress.Segment{
		Kind:   compress.KindIndex,
		Text:   idxText,
		Tokens: 2000,
		Source: "test-index",
	})

	pol := compress.Policy{Budget: 1000} // 最小实例：只给 Budget，其余零值
	p := &compress.PrunerFree{}
	out, _, err := p.Compress(context.Background(), segs, pol)
	if err != nil {
		t.Fatalf("Compress 报错：%v", err)
	}

	// 找输出里的 KindIndex 段，逐字节比对 Text。
	var found *compress.Segment
	for i := range out {
		if out[i].Kind == compress.KindIndex {
			found = &out[i]
			break
		}
	}
	if found == nil {
		t.Fatal("剪枝后 KindIndex 段消失了 —— L1 语义被破坏")
	}
	if found.Text != idxText {
		t.Errorf("KindIndex 段被改写了：\nwant=%q\ngot =%q", idxText, found.Text)
	}
}

// ② guard 不动索引段：同样造段后过 Guard.Check ⇒ 索引段不被判为「该丢」。
func TestIndexSegmentPassesGuard(t *testing.T) {
	segs := []compress.Segment{
		{Kind: compress.KindObservation, Text: longObsText("观察"), Tokens: 2000, Source: "obs"},
		{Kind: compress.KindIndex, Text: longIdxText(), Tokens: 2000, Source: "idx"},
	}

	g := compress.NewGuard()
	// before == after（索引段没被丢）⇒ Check 必须返回 nil。
	if err := g.Check(segs, segs); err != nil {
		t.Errorf("Guard.Check 误判索引段为「该丢」：%v", err)
	}

	// 反面对照：把索引段从 after 里删掉 ⇒ Check 必须报错（证明闸真的在守 KindIndex）。
	after := []compress.Segment{segs[0]}
	if err := g.Check(segs, after); err == nil {
		t.Error("Guard.Check 没守住 KindIndex —— 索引段被丢了却没报错")
	}
}

// ③ 反面对照：把同一段改成 KindObservation（Pinned=false）⇒ 该段会被剪枝/丢弃。
//
//	证明是 KindIndex 这个条件在起作用，不是别的原因。
func TestObservationSegmentIsPruned(t *testing.T) {
	segs := []compress.Segment{
		{Kind: compress.KindObservation, Text: longObsText("对照"), Tokens: 2000, Source: "ctrl"},
	}

	pol := compress.Policy{Budget: 1000}
	p := &compress.PrunerFree{}
	out, _, err := p.Compress(context.Background(), segs, pol)
	if err != nil {
		t.Fatalf("Compress 报错：%v", err)
	}

	// 单条 observation 超 Budget×PerOutputPct ⇒ 必被卸载（Text 变短或变占位符）。
	if len(out) == 0 {
		t.Fatal("剪枝后窗口空了 —— 反面对照失效")
	}
	if out[0].Text == segs[0].Text {
		t.Error("KindObservation 段没被剪枝 —— 反面对照失效（可能是别的原因在起作用）")
	}
}

// ④ 若 KindIndex 段在窗口里是唯一的非 observation 段，剪枝后结果非空（不许把窗口清空）。
func TestIndexSegmentKeepsWindowNonEmpty(t *testing.T) {
	segs := []compress.Segment{
		{Kind: compress.KindObservation, Text: longObsText("观察 A"), Tokens: 2000, Source: "obs-a"},
		{Kind: compress.KindObservation, Text: longObsText("观察 B"), Tokens: 2000, Source: "obs-b"},
		{Kind: compress.KindIndex, Text: longIdxText(), Tokens: 2000, Source: "idx"},
	}

	pol := compress.Policy{Budget: 1000}
	p := &compress.PrunerFree{}
	out, _, err := p.Compress(context.Background(), segs, pol)
	if err != nil {
		t.Fatalf("Compress 报错：%v", err)
	}

	if len(out) == 0 {
		t.Fatal("剪枝后窗口空了 —— KindIndex 段没保住窗口非空")
	}
	// 进一步：输出里必须还有 KindIndex 段。
	var hasIndex bool
	for _, s := range out {
		if s.Kind == compress.KindIndex {
			hasIndex = true
			break
		}
	}
	if !hasIndex {
		t.Error("剪枝后 KindIndex 段不在输出里 —— 窗口非空但索引段丢了")
	}
}
