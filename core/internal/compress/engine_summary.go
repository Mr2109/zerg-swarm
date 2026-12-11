package compress

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
)

// SummarizerFunc —— summary 引擎的**唯一注入面**（★ 本体不依赖任何具模型 / 端点 / SDK）。
//
// 契约：收「一段连续、已剪枝、非必留、非最近 N 条」的片段，交回「等价的更短片段」。
// 真正调模型由实现方负责（适配器 / 上层装配时注入）；本包只管编排、预算、必留闸与降级。
// nil ⇒ 整轮降级为 free 行为（零算力、可逆），并在 Fallback() 里报出原因。
type SummarizerFunc func(ctx context.Context, segs []Segment) ([]Segment, error)

// SummaryEngine —— P3 结构化摘要引擎；与 PrunerFree **同签名**（落 Engine seam，消费者零改动）。
//
// 四条纪律：
//  1. **不接具模型**：模型只可能从 SummarizerFunc 进来；字段与 Policy 都为 nil ⇒ 降级 free；
//  2. **预算照 Policy**：Budget ≤ 0 不压；剪枝后仍在 CompactPct×Budget 以下就不动用摘要器；
//  3. **必留照 Policy**：Pinned 永不过模型、最近 KeepRecent 条原文不动、Anchor 与 RawPtr 随摘要搬运
//     （否则必留闸会整次作废）；
//  4. **出错绝不静默**：超时 / 摘要器报错 / 返回空 / 超 MaxRatio / 未减小 / 动了必留 ⇒ 返回错误，
//     调用方（Apply）据此退回 free 结果并把 Fallback 标进 Result。
type SummaryEngine struct {
	Summarize SummarizerFunc // nil ⇒ 降级 free
	Guard     Guard          // 必留闸；零值按 NewGuard()（严格查锚点）处理

	mu       sync.Mutex
	fellBack bool
	reason   string
}

func (e *SummaryEngine) Name() string { return "summary" }

// Fallback —— 本轮是否降级、为什么（可选接口 FallbackReporter：Apply 用它填 Result.Fallback/Reason）。
func (e *SummaryEngine) Fallback() (bool, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.fellBack, e.reason
}

func (e *SummaryEngine) reset() {
	e.mu.Lock()
	e.fellBack, e.reason = false, ""
	e.mu.Unlock()
}

func (e *SummaryEngine) markFallback(why string) {
	e.mu.Lock()
	e.fellBack, e.reason = true, why
	e.mu.Unlock()
}

// Compress —— 先无损剪枝、后结构化摘要；任何一步不满足 Policy 就交回错误（不硬压）。
func (e *SummaryEngine) Compress(ctx context.Context, segs []Segment, pol Policy) ([]Segment, string, error) {
	e.reset()
	// ★ 2026-11-24 诊断：摘要引擎到底有没有被调度（注入面 nil ⇒ 直接退化成 free）。
	log.Printf("🧩 SummaryEngine.Compress: segs=%d summarize_injected=%v", len(segs), e.Summarize != nil)
	if len(segs) == 0 {
		return segs, "none", nil
	}
	before := TotalTokens(segs)
	if pol.Budget <= 0 {
		return segs, "none", nil
	}

	// ① 先做无损剪枝（free 的活先干完，模型只处理还在线外的部分）
	prune := &PrunerFree{PerOutputPct: pol.PerOutputPct, HeadroomPct: pol.HeadroomPct, KeepRecent: pol.KeepRecent}
	pruned, mech, err := prune.Compress(ctx, segs, pol)
	if err != nil {
		return nil, "", err
	}

	// ② 注入面：引擎字段优先，其次 Policy（适配器可只经 Policy 传递）
	sum := e.Summarize
	if sum == nil {
		sum = pol.Summarize
	}
	if sum == nil {
		e.markFallback("summary 引擎未注入 Summarizer ⇒ 降级 free（零算力可逆删减，语义不改写）")
		return pruned, mech, nil
	}

	// ★ 2026-11-24（GAP-20261124-04 第三层）：**先切超大分段**。
	//   实测病理：guard 会把相邻同角色消息合并，历史退化成一两条超大 segment ⇒
	//   KeepRecent 把唯一那一段判成"必留" ⇒ 一段都进不了摘要器 ⇒ After==Before ⇒
	//   mechanism=prune + reason="摘要结果超 MaxRatio(0.25)：109867 → 109867"（空转到底）。
	//   切分粒度取预算的 1/8（且有下限/上限），保证既能让摘要器吃到东西，又不把尾部切碎。
	// 只切**异常大段**（超过预算一半）：正常分段不受影响（有 sha 金标准判据守着）。
	// ★ 只治**病态情形**：段数 ≤ KeepRecent（整本历史会被全部保护、一条都压不动）。
	//   正常历史（段数多）走原路，一字不动 —— 有金标准 sha 判据守着，乱切会把产物改掉。
	splitDone := false
	if keepPre := pol.KeepRecent; keepPre >= 0 && len(pruned) <= keepPre {
		// 块粒度 = 预算 1/16：太粗会让「尾部 20%」装不下一整块（要么吃掉 50%、要么尾部丢光）。
		if chunk := pol.Budget / 16; chunk > 512 {
			pruned, splitDone = splitOversizedSegments(pruned, chunk)
		}
	}

	// ③ 剪枝已回到摘要线内 ⇒ 不必动用模型（Policy 说了算）
	if float64(TotalTokens(pruned))/float64(pol.Budget) < pol.CompactPct {
		return pruned, mech, nil
	}

	if pol.Deadline > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, pol.Deadline)
		defer cancel()
	}

	keep := pol.KeepRecent
	if keep < 0 {
		keep = 0
	}
	// ★ 切过块 ⇒ 「最近 K 段」失去意义（K 段可能就是整本历史，实测 3 段 = 75k token
	//   全被保护、只剩 1 段可压）⇒ 只按 token 保尾。
	if splitDone {
		keep = 0
	}
	protectedFrom := len(pruned) - keep
	if protectedFrom < 0 {
		protectedFrom = 0
	}
	// ★ 2026-11-24（GAP-20261124-04 第五层，照 Hermes TAIL_MAX_CONTEXT_FRACTION=0.20）：
	//   保护单位从「最近 K 段」改成**尾部 token 预算**（同时不小于 KeepRecent 段）。
	if splitDone && pol.Budget > 0 {
		tailBudget := int(float64(pol.Budget) * 0.20)
		acc, tailStart := 0, len(pruned)
		for i := len(pruned) - 1; i >= 0; i-- {
			acc += EstimateTokens(pruned[i].Text)
			tailStart = i
			if acc > tailBudget {
				tailStart = i + 1
				break
			}
		}
		if tailStart < protectedFrom {
			protectedFrom = tailStart
		}
		if debugTail() {
			log.Printf("🧪 保尾: segs=%d budget=%d tailBudget=%d protectedFrom=%d keep=%d", len(pruned), pol.Budget, tailBudget, protectedFrom, keep)
		}
	}

	out := make([]Segment, 0, len(pruned))
	var run []Segment
	var runAnchors, runPtrs []string
	var runToolID string // 本批封顶的 tool_call_id（"" = 本批没有带 id 的工具产出）

	// flush —— 把一段连续可压片段交给摘要器，原地换成它交回的片段。
	flush := func() error {
		if len(run) == 0 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("摘要超时/取消：%w", err)
		}
		got, err := sum(ctx, run)
		if err != nil {
			return fmt.Errorf("摘要器失败：%w", err)
		}
		if len(got) == 0 {
			return fmt.Errorf("摘要器对 %d 条片段返回空结果", len(run))
		}
		for i := range got {
			if strings.TrimSpace(got[i].Text) == "" {
				return fmt.Errorf("摘要器返回空文本")
			}
			if got[i].Kind == "" {
				got[i].Kind = KindRepresentation
			}
			got[i].Tokens = EstimateTokens(got[i].Text)
			got[i].Pinned = false // 必留项只由适配器打标；摘要不制造必留
			if got[i].Source == "" && len(run) > 0 {
				got[i].Source = run[0].Source
			}
		}
		// ★ 一出一段（本缺陷的落点）：一批只覆盖一条工具产出 ⇒ 交回**恰好一段**，并把原段的
		// ToolCallID 挂回、类别钉回 KindObservation。
		//
		// 此前这里只写 `out = append(out, got...)` —— 摘要器交回几段就收几段、且不问这些段属于谁：
		// 一批 3 条工具产出被并成 1 段后，3 个 tool_call_id 一个都不剩，两条工具结果在发送面上
		// 直接消失（配对闸把它们对应的 tool_calls 当「无人回答」剔掉），全程不报错。
		// 两条纪律：
		//   ① 多段必须折成一段：同一 id 挂两条 tool 消息时，后一条会被配对闸当孤儿丢掉（照样静默丢）；
		//   ② Kind 必须钉回 KindObservation：segmentsToMsgs 只对 (KindObservation, ToolCallID≠"")
		//      还原真 tool 消息，沿用摘要器自报的 representation ⇒ id 在重建消息那一刻蒸发。
		if runToolID != "" {
			got = []Segment{foldToolOutput(got, runToolID)}
		} else {
			// 批内一条带 id 的工具产出都没有 ⇒ 摘要器不得凭空造 id（造出的 id 配不上任何
			// assistant.tool_calls，那一条 tool 消息必被配对闸当孤儿丢弃）。
			for i := range got {
				got[i].ToolCallID = ""
				got[i].ToolCallsRaw = ""
			}
		}
		// ★ 锚点与原文指针随摘要搬运：路径/命令/标识符永不丢（guard 逐条查），原文仍可回查（可逆）
		if len(runAnchors) > 0 {
			last := &got[len(got)-1]
			last.Anchors = append(last.Anchors, runAnchors...)
		}
		if len(runPtrs) > 0 {
			last := &got[len(got)-1]
			if last.RawPtr == "" {
				last.RawPtr = strings.Join(runPtrs, " | ")
			}
		}
		// ★ D1：摘要段必须自我说明（参考而非指令 + 工具仍可用 + 结束边界）。
		// 本层统一套信封，且 wrapCompactedSummary 幂等 ⇒ 二次压缩先剥再包，前缀不会叠两份。
		for i := range got {
			got[i].Text = wrapCompactedSummary(got[i].Text)
			got[i].Tokens = EstimateTokens(got[i].Text)
		}
		out = append(out, got...)
		run, runAnchors, runPtrs, runToolID = nil, nil, nil, ""
		return nil
	}

	for i := range pruned {
		s := pruned[i]
		// ★ 必留恒不过模型（设计稿 §5.1 硬规则）：即使 Policy.KeepPinned=false 也不放行，
		// 否则必留闸必然整次作废，等于白白烧一次调用。
		if s.Pinned || s.Kind == KindIndex || i >= protectedFrom || s.Text == "" {
			if err := flush(); err != nil {
				return nil, "", err
			}
			out = append(out, s)
			continue
		}
		// ★ 结构段（assistant 的 tool_calls）不过模型、逐字留：它承载「这一轮发出去过哪些
		// tool_call_id」，压掉它只剩摘要正文 ⇒ 随后每条 tool 结果都成了孤儿（配对闸丢弃）。
		// 正文就是调用参数，本来就压不得（压了 id 与参数对不上，端点直接判非法）。
		if s.ToolCallsRaw != "" {
			if err := flush(); err != nil {
				return nil, "", err
			}
			out = append(out, s)
			continue
		}
		// ★ 一出一段的第二道闸（切批）：带 tool_call_id 的观察段各自成批 —— 摘要器一次只看见
		// 一条工具产出，「把两条不同 id 的结果并成一段」就无从发生（并了必丢一个 id）。
		if id := segmentToolID(s); id != runToolID {
			if err := flush(); err != nil {
				return nil, "", err
			}
			runToolID = id
		}
		run = append(run, s)
		runAnchors = append(runAnchors, s.Anchors...)
		if s.RawPtr != "" {
			runPtrs = append(runPtrs, s.RawPtr)
		}
	}
	if err := flush(); err != nil {
		return nil, "", err
	}

	// ④ 必留闸：对**原始输入**逐条比对（剪枝/摘要都不许动必留项与锚点）
	g := e.Guard
	if g == (Guard{}) {
		g = NewGuard()
	}
	if err := g.Check(segs, out); err != nil {
		return nil, "", fmt.Errorf("%w：%v", ErrGuard, err)
	}

	// ⑤ 预算硬闸：MaxRatio（输出/输入上限）与「必须真的变小」
	after := TotalTokens(out)
	// ★ 信封（D1 的参考/工具可用标记）是固定协议开销，不参与「摘要正文 vs 原文」的比例闸：
	// 否则一段很短的会话加两行标记就假超 MaxRatio（923→300 被误判成摘要没瘦身）。
	afterContent := after - EnvelopeOverheadTokens(out)
	if afterContent < 1 {
		afterContent = after
	}
	if pol.MaxRatio > 0 {
		cap := int(float64(before) * pol.MaxRatio)
		if cap < 1 {
			cap = 1
		}
		if afterContent > cap {
			return nil, "", fmt.Errorf("摘要结果超 MaxRatio(%.2f)：%d → %d token（信封 %d 不计）", pol.MaxRatio, before, afterContent, after-afterContent)
		}
	}
	if afterContent >= before {
		return nil, "", fmt.Errorf("摘要未减小（%d → %d token，信封 %d 不计）", before, afterContent, after-afterContent)
	}

	return out, "summarize", nil
}

// segmentToolID —— 这一段「挂着的工具调用 id」：只有观察段才认（别的类别没有配对责任）。
// 判据必须与 segmentsToMsgs 的还原条件同形，否则会出现「引擎认为带了 id、重建时却用不上」。
func segmentToolID(s Segment) string {
	if s.Kind != KindObservation {
		return ""
	}
	return s.ToolCallID
}

// foldToolOutput —— 把摘要器对「一条工具产出」交回的一到多段折成一段，并挂回原段的 tool_call_id。
//
// 为什么必须钉成 KindObservation：重建消息那一步只认 (KindObservation, ToolCallID≠"")，
// 沿用摘要器自报的 Kind（representation）会把 id 在重建时丢掉 —— 那正是本条缺陷的形态。
// 为什么多段要折：同一个 id 挂两段 ⇒ 第二条 tool 消息被配对闸当孤儿丢弃，静默再丢一次。
func foldToolOutput(got []Segment, id string) Segment {
	out := got[0]
	out.Kind = KindObservation
	out.ToolCallID = id
	out.ToolCallsRaw = ""
	out.Anchors = append([]string(nil), got[0].Anchors...)
	if len(got) > 1 {
		texts := make([]string, 0, len(got))
		for i := range got {
			texts = append(texts, got[i].Text)
			if i > 0 {
				out.Anchors = append(out.Anchors, got[i].Anchors...)
			}
			if out.RawPtr == "" && got[i].RawPtr != "" {
				out.RawPtr = got[i].RawPtr
			}
		}
		out.Text = strings.Join(texts, "\n")
	}
	out.Tokens = EstimateTokens(out.Text)
	return out
}

// splitOversizedSegments —— 把超过 maxTok 的分段按**原文切块**（不改字、不丢字），
// 让摘要器有可分批的输入；尾部块仍可被 KeepRecent 保护。
//
// 为什么必须做：历史被 guard 合并成一条超大消息时，整段会被当成"必留"而一条都压不动
// （实测 109867 token 全在一段里 ⇒ 空转）。
func splitOversizedSegments(segs []Segment, maxTok int) ([]Segment, bool) {
	if maxTok <= 0 {
		return segs, false
	}
	didSplit := false
	out := make([]Segment, 0, len(segs))
	for _, sg := range segs {
		tok := EstimateTokens(sg.Text)
		if tok <= maxTok {
			out = append(out, sg)
			continue
		}
		if maxTok < 512 {
			maxTok = 512 // 地板：切太碎没意义
		}
		text := []rune(sg.Text)
		per := int(float64(len(text)) * float64(maxTok) / float64(tok))
		if per < 200 {
			per = 200
		}
		didSplit = true
		for i := 0; i < len(text); i += per {
			j := i + per
			if j > len(text) {
				j = len(text)
			}
			part := sg // 拷一份（Anchors/ToolCallID 等字段保留）
			part.Text = string(text[i:j])
			// ★ 必须清零 Tokens：TotalTokens 只在 Tokens<=0 时才重算；继承原段的计数
			//   会让每个切片都按原段全长计费 ⇒ 总量凭空翻数倍（实测 100000 → 300028）。
			part.Tokens = 0
			out = append(out, part)
		}
	}
	return out, didSplit
}

// debugTail —— 诊断开关（ZERG_TAIL_DEBUG=on 时打印保尾切点）。
func debugTail() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZERG_TAIL_DEBUG"))) {
	case "on", "1", "true":
		return true
	}
	return false
}
