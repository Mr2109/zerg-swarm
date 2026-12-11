package compress

import "errors"

// PlanOpt —— planByTokens 的可选参数（变参扩展，不改既有签名形态）。
type PlanOpt func(*planOpts)

type planOpts struct {
	// sticky —— 上一次已进 tail 的段 id 集合；非 nil 时这些段**视为必留**
	// （与 Pinned 同级，但不写回 Segment.Pinned —— 那是适配器的地盘）。
	// 段键 = Segment.ToolCallID（Segment 无 ID 字段；ToolCallID 是段内唯一标识）。
	sticky map[string]bool
}

// WithSticky 注入粘性段 id 集合（上层按会话传；键 = Segment.ToolCallID）。
func WithSticky(ids map[string]bool) PlanOpt { return func(o *planOpts) { o.sticky = ids } }

// isSticky 判断段是否粘性必留（nil 安全）。
func isSticky(sticky map[string]bool, id string) bool {
	if sticky == nil {
		return false
	}
	return sticky[id]
}

// planByTokens 按 token 规划压缩：head 分批交给摘要器，tail 原样保留。
//
// 参数：
//   - segs   输入片段（保持原顺序，不得重排/丢弃）。
//   - budget 有效窗口 token（调用方已按有效窗口算好）；<=0 ⇒ 返回 err。
//   - tailPct 尾部占比（调用方传 0.025）。
//   - batchTok head 每批 token 上限（调用方传 8000）。
//   - opts   可选参数（变参扩展，不破坏既有调用；粘性由上层按会话传 WithSticky）。
//
// 返回值：
//   - batches 分批的 head 片段（交给摘要器）。
//   - tail    原样保留的尾部片段。
//   - err     无可压缩段时非 nil，调用方据此短路、不进 Infer。
//
// 规则（与现有 engine_summary.go 的保尾逻辑同构）：
//  1. tailBudget = clamp(int(float64(budget)*tailPct), 10_000, 25_000)，且 ≤ budget/2。
//  2. 从尾部累计 EstimateTokens 直到达 tailBudget；Pinned 段必须进 tail（即使超预算）。
//  3. head 为空（所有段都进 tail 或 segs 空）⇒ 返回 err，不产生任何批次（调用方短路，不进 Infer）。
//  4. head 按 batchTok 分批：累加 Tokens 超过 batchTok 就另起一批；同一 tool_call_id 的段绝不跨批。
//  5. 单段 Tokens > batchTok 时用 splitSegmentByTokens 切；切出的分段 Tokens 置 0（防翻倍）。
//  6. 保持 segs 原顺序；不得丢段、不得重排。
func planByTokens(segs []Segment, budget int, tailPct float64, batchTok int, opts ...PlanOpt) (batches [][]Segment, tail []Segment, err error) {
	if budget <= 0 {
		return nil, nil, errors.New("plan: budget<=0")
	}

	// 解析可选参数（不传 opts ⇒ o.sticky==nil ⇒ 行为与改动前完全一致）。
	var o planOpts
	for _, opt := range opts {
		opt(&o)
	}

	// ① 算 tailBudget：先 clamp 到 [10k, 25k]，再受 budget/2 上限约束。
	tb := int(float64(budget) * tailPct)
	if tb < 10_000 {
		tb = 10_000
	}
	if tb > 25_000 {
		tb = 25_000
	}
	if tb > budget/2 {
		tb = budget / 2
	}

	// ② 从尾部累计，连续地切出尾部（与 engine_summary.go 同构）。
	//    Pinned 段无论是否超预算都进 tail（continue 不 break）。
	//    非 Pinned 段累计超过 tb 时，该段归 head（tailStart = i+1）。
	//    ★ 带 tool_calls 的结构段**不在这里处理**：它们散落在全史中，硬塞进连续 tail 会把 head 压空；
	//      由 ApplyPlanned 原地逐字保留（与旧 SummaryEngine 同构）。
	acc := 0
	tailStart := len(segs)
	for i := len(segs) - 1; i >= 0; i-- {
		s := segs[i]
		if s.Pinned || isSticky(o.sticky, s.ToolCallID) {
			acc += EstimateTokens(s.Text)
			tailStart = i
			continue
		}
		acc += EstimateTokens(s.Text)
		if acc > tb {
			tailStart = i + 1
			break
		}
		tailStart = i
	}
	// ②-b 保证所有必留段（Pinned / 带 tool_calls 的结构段）都进 tail：
	//      把 tailStart 拉到最低必留段索引（保持尾部连续）。
	if tailStart > 0 {
		for i := tailStart - 1; i >= 0; i-- {
			if segs[i].Pinned || isSticky(o.sticky, segs[i].ToolCallID) {
				tailStart = i
			}
		}
	}
	// ②-c tail 至少留最后一段：尾部是「最近原文」，不许为空（空 tail 只会把最近一轮也摘要掉）。
	if tailStart >= len(segs) && len(segs) > 0 {
		tailStart = len(segs) - 1
	}

	// ③ head 为空 ⇒ 无可压缩段，短路（不产生任何批次）：
	//    覆盖「所有段都进 tail」（tailStart==0）与「segs 空」两种情形。
	tail = segs[tailStart:]
	head := segs[:tailStart]
	if len(head) == 0 {
		// 仍把 tail 交回（调用方要能看见"全部都被保护"这件事，而不是拿个 nil 猜）。
		return nil, tail, errors.New("plan: 无可压缩段")
	}

	// ④ head 按 batchTok 分批，同一 tool_call_id 不跨批。
	var batchesBuf [][]Segment
	var cur []Segment
	curTok := 0
	curID := ""
	hasID := false

	flush := func() {
		if len(cur) > 0 {
			batchesBuf = append(batchesBuf, cur)
		}
		cur = nil
		curTok = 0
		curID = ""
		hasID = false
	}

	// addOne 把单段（已切分）并入当前批：先按 id 变化结束当前批，再按 batchTok 结束（不切同一 id）。
	addOne := func(s Segment) {
		id := segmentToolID(s)
		if hasID && id != "" && id != curID {
			flush()
		}
		tok := s.Tokens
		if tok <= 0 {
			tok = EstimateTokens(s.Text)
		}
		if len(cur) > 0 && curTok+tok > batchTok && id != curID {
			flush()
		}
		cur = append(cur, s)
		curTok += tok
		if id != "" {
			curID = id
			hasID = true
		}
	}

	for _, s := range head {
		tok := s.Tokens
		if tok <= 0 {
			tok = EstimateTokens(s.Text)
		}
		if tok > batchTok {
			parts, _ := splitSegmentByTokens(s, batchTok)
			for _, p := range parts {
				addOne(p)
			}
			continue
		}
		addOne(s)
	}
	flush()

	return batchesBuf, tail, nil
}

// splitSegmentByTokens 把单段按 token 预算切成多段（不改字、不丢字）。
//
// 返回切出的分段与是否真的切分（第二段 bool）；切出的分段 Tokens 一律置 0，
// 避免 TotalTokens 按原段全长重复计费（历史教训：100000 → 300028）。
// 文本逐字相等：所有分段 Text 拼接后与原段完全一致。
func splitSegmentByTokens(sg Segment, maxTok int) ([]Segment, bool) {
	if maxTok <= 0 {
		return []Segment{sg}, false
	}
	tok := EstimateTokens(sg.Text)
	if tok <= maxTok {
		return []Segment{sg}, false
	}
	text := []rune(sg.Text)
	per := int(float64(len(text)) * float64(maxTok) / float64(tok))
	if per < 200 {
		per = 200
	}
	out := make([]Segment, 0, (len(text)+per-1)/per)
	for i := 0; i < len(text); i += per {
		j := i + per
		if j > len(text) {
			j = len(text)
		}
		part := sg // 拷一份（Anchors / ToolCallID 等字段保留）
		part.Text = string(text[i:j])
		part.Tokens = 0 // ★ 清零：TotalTokens 只在 Tokens<=0 时重算
		out = append(out, part)
	}
	return out, true
}
