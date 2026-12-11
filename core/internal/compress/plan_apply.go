package compress

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
)

// PlanBatchTokens —— 摘要请求的单批 token 上限（分批的依据；过大必上游超时）。
const PlanBatchTokens = 8000

// PlanTailPct —— 尾部保留占比（D2：ctx×2.5%，夹 10K–25K，且 ≤ budget/2）。
const PlanTailPct = 0.025

// ApplyPlanned —— 按 token 规划执行压缩：head 分批逐批摘要、tail 原样保留。
//
// 与 Apply 的分工：Apply 是"整史一次摘要"的旧路径；本函数是 D2 规划路径。
// 调用方（loopcore）只在 pol.Engine=="summary" 且开关为开时走这里。
//
// 三条铁律：
//  1. 批内同一 tool_call_id ⇒ 折成一段 Observation（多个 id 不许并进一段）。
//  2. 摘要段必须套信封（D1：参考非指令 + 工具仍可用 + 结束边界）。
//  3. 任何一批失败 ⇒ 整体返回错误，**不返回半残结果**（调用方据此保留原文，lossless）。
func ApplyPlanned(ctx context.Context, segs []Segment, pol Policy) (Result, error) {
	before := TotalTokens(segs)
	if pol.Summarize == nil {
		return Result{}, fmt.Errorf("plan: 未注入摘要器，无法按规划压缩")
	}
	// 粘性由上层按会话传 WithSticky（本调用点不传 opts ⇒ 行为与改动前完全一致）。
	batches, tail, err := planByTokens(segs, pol.Budget, PlanTailPct, PlanBatchTokens)
	if err != nil {
		// 「无可压缩段」不是故障：返回 none 让调用方走空转闸（历史逐字不变），不烧一次 infer。
		return Result{Before: before, After: before, Mechanism: "none", Reason: err.Error()}, nil
	}

	out := make([]Segment, 0, len(batches)+len(tail))
	// 一批里可能同时有「结构段（assistant.tool_calls）」与普通段：
	// 结构段**原地逐字保留**、不进模型（旧 SummaryEngine 同规则）——它承载这一轮发过哪些
	// tool_call_id，压掉它 ⇒ 随后的 tool 结果全成孤儿被配对闸丢弃。
	// 其余段按 tool_call_id 分组后各自摘要（每组最多一个 id，才能「一出一段」把 id 钉回去）。
	for bi, b := range batches {
		var run []Segment
		flushRun := func(seq int) error {
			if len(run) == 0 {
				return nil
			}
			for gi, grp := range splitBatchByIds(run) {
				if err := ctx.Err(); err != nil {
					return fmt.Errorf("摘要超时/取消（批%d/%d）：%w", seq+1, gi+1, err)
				}
				got, err := pol.Summarize(ctx, grp)
				if err != nil {
					return fmt.Errorf("摘要器失败（批%d/%d）：%w", seq+1, gi+1, err)
				}
				if len(got) == 0 {
					return fmt.Errorf("摘要器对批%d/%d 返回空结果", seq+1, gi+1)
				}
				for i := range got {
					if strings.TrimSpace(got[i].Text) == "" {
						return fmt.Errorf("摘要器对批%d/%d 返回空文本", seq+1, gi+1)
					}
				}
				if id := batchToolID(grp); id != "" {
					got = []Segment{foldToolOutput(got, id)}
				} else {
					for i := range got {
						got[i].ToolCallID = ""
						got[i].ToolCallsRaw = ""
					}
				}
				anchors, ptrs := batchAnchors(grp)
				last := &got[len(got)-1]
				if len(anchors) > 0 {
					last.Anchors = append(last.Anchors, anchors...)
				}
				if last.RawPtr == "" && len(ptrs) > 0 {
					last.RawPtr = strings.Join(ptrs, " | ")
				}
				for i := range got {
					if got[i].Kind == "" {
						got[i].Kind = KindRepresentation
					}
					got[i].Text = wrapCompactedSummary(got[i].Text)
					got[i].Tokens = EstimateTokens(got[i].Text)
					got[i].Pinned = false
					if got[i].Source == "" && len(grp) > 0 {
						got[i].Source = grp[0].Source
					}
				}
				out = append(out, got...)
			}
			run = nil
			return nil
		}
		for _, s := range b {
			if s.ToolCallsRaw != "" {
				if err := flushRun(bi); err != nil {
					return Result{}, err
				}
				out = append(out, s) // 结构段逐字保留
				continue
			}
			run = append(run, s)
		}
		if err := flushRun(bi); err != nil {
			return Result{}, err
		}
	}
	out = append(out, tail...)
	if os.Getenv("ZERG_COMPACT_PLAN_DEBUG") == "1" {
		log.Printf("[plan] segs=%d batches=%d tail=%d out=%d before=%d after=%d", len(segs), len(batches), len(tail), len(out), before, TotalTokens(out))
	}

	// ④ 必留闸：对原始输入逐条比对（Pinned/锚点/最近原文一条不许动）。
	g := NewGuard()
	if err := g.Check(segs, out); err != nil {
		return Result{}, fmt.Errorf("%w：%v", ErrGuard, err)
	}
	after := TotalTokens(out)
	if after >= before {
		return Result{}, fmt.Errorf("规划压缩未减小（%d → %d token）", before, after)
	}
	return Result{
		Segments: out,
		Before:   before,
		After:    after,
		Ratio:    float64(after) / float64(before),
		// ★ 机制闭集只有 prune|mask|summarize|hybrid|none（policy.go 注释与消费方都按它判）：
		//   规划是「调度方式」，产物仍是摘要 ⇒ 报 summarize，规划与否由开关与日志体现。
		Mechanism: "summarize",
	}, nil
}

// batchToolID —— 批内**唯一**的 tool_call_id；无 id 或 id 不唯一 ⇒ ""（不折、也不许并）。
func batchToolID(b []Segment) string {
	id := ""
	for _, s := range b {
		sid := segmentToolID(s)
		if sid == "" {
			continue
		}
		if id == "" {
			id = sid
			continue
		}
		if sid != id {
			return "" // 多个 id：不折（折了必丢一个）
		}
	}
	return id
}

// batchAnchors —— 收集批内锚点与原文指针（随摘要搬运，guard 逐条查）。
func batchAnchors(b []Segment) (anchors, ptrs []string) {
	for _, s := range b {
		anchors = append(anchors, s.Anchors...)
		if s.RawPtr != "" {
			ptrs = append(ptrs, s.RawPtr)
		}
	}
	return anchors, ptrs
}

// splitBatchByIds —— 把一批再按 tool_call_id 分组：连续无 id 段归一组，每条新 id 另起一组。
// 保证每组最多一个 id ⇒ ApplyPlanned 的「一出一段 + id 钉回」才可能成立。
func splitBatchByIds(b []Segment) [][]Segment {
	var groups [][]Segment
	var cur []Segment
	curID := ""
	flush := func() {
		if len(cur) > 0 {
			groups = append(groups, cur)
			cur = nil
			curID = ""
		}
	}
	for _, s := range b {
		id := segmentToolID(s)
		if id == "" {
			cur = append(cur, s)
			continue
		}
		if curID == "" {
			curID = id
			cur = append(cur, s)
			continue
		}
		if id == curID {
			cur = append(cur, s)
			continue
		}
		flush()
		curID = id
		cur = append(cur, s)
	}
	flush()
	return groups
}
