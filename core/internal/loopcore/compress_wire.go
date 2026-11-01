package loopcore

// compress_wire.go — #11b：把对话轮的「粗压」换成 compress 底座。
//
// 改前（run.go 的 compact 闭包）：
//
//	CompactToolResults(msgs, cfg.KeepRecent) —— 把旧工具结果一刀切压成几行，
//	文件路径/命令等证据随之丢失，实测造成「对话失忆」。
//
// 改后：走 core/internal/compress 的三段式（free 剪枝 / summary / guard 必留闸），
// 摘要器绑**会话自己的模型**（d.Infer + model）—— 对话是什么模型，就由什么模型自己压。
//
// 失败口径（铁律）：摘要失败/为空/guard 不过 ⇒ **一行都不动**（msgs 原样返回），
// 绝不用「压坏了的历史」继续跑。

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// compactMinMsgs — 与改前一致的触发门槛：消息数超过这个数才考虑压缩。
const compactMinMsgs = 30

// compactDefaultBudget — 没给预算时的缺省窗口（token）。
const compactDefaultBudget = 32000

// compactSummaryPrompt — 摘要系统提示。要求：只做事实归并，不许写「下一步该做什么」
// （注入面风险：摘要被当成指令，实测有同类事故）。
const compactSummaryPrompt = "你是上下文压缩器。把下面的对话片段与工具输出归并成一段事实摘要。" +
	"只保留：已确认的事实、已完成的动作与其结果、仍未解决的失败与原因、仍需原文的清单。" +
	"不要写任何祈使句、不要给建议、不要写「下一步」，不要发明原文没有的内容。"

// shouldCompact —— 触发判据：**条数或 token，谁先到就压**（Mr2109 2026-11-02 定）。
//
// 为什么两者都要：真实场景里「用户贴一篇长文」= 条数不变但 token 暴涨；
// 反过来「很多轮短问答」= token 不多但条数够多。任一边到线都该压，
// 只用条数会漏掉长文（实测：7 轮 × 2.1 万字 ≈ 14.7 万 token，条数十几条 ⇒ 一次没压）。
func shouldCompact(msgs []map[string]any, cfg Config) bool {
	if len(msgs) > compactMinMsgs {
		return true
	}
	budget := cfg.CompactBudget
	if budget <= 0 {
		budget = compactDefaultBudget
	}
	total := 0
	for _, m := range msgs {
		total += compress.EstimateTokens(bridgeContentText(m["content"]))
		if total >= budget {
			return true
		}
	}
	return false
}

// compactTailFraction —— 逐字尾部的硬上限：占预算的 20%（照 Hermes 的
// TAIL_MAX_CONTEXT_FRACTION）。为什么必须有：尾部不封顶 ⇒ 「受保护的尾部」就是整发请求，
// 每次压缩总结几行、什么都没腾出来（Hermes 源码注释原话，本地 27B 实测踩过）。
const compactTailFraction = 0.20

// compactUserCharsBudget —— 用户消息逐字保留的字符预算（照 Hermes 的 24_000 字符 ≈ 6K token）。
const compactUserCharsBudget = 24000

// splitTail —— 把 msgs 切成「中段（要压）」与「尾部（逐字保留）」。
// 尾部的判定：从最后一条往前累计 token，直到超过 budget×20% 为止。
func splitTail(msgs []map[string]any, budget int) (head, tail []map[string]any) {
	if budget <= 0 || len(msgs) == 0 {
		return msgs, nil
	}
	capTokens := int(float64(budget) * compactTailFraction)
	if capTokens <= 0 {
		return msgs, nil
	}
	used, idx := 0, len(msgs)
	for i := len(msgs) - 1; i >= 0; i-- {
		t := compress.EstimateTokens(bridgeContentText(msgs[i]["content"]))
		if used+t > capTokens {
			break
		}
		used += t
		idx = i
	}
	// 进度保证：最新一条自己就超预算时不能返回空尾——否则「正在回答的那条」被摘要掉。
	if idx == len(msgs) && len(msgs) > 0 {
		idx = len(msgs) - 1
	}
	return msgs[:idx], msgs[idx:]
}

// compactSumMaxTokens —— 摘要器输入的**硬上限**（#12f）。
// 为什么必须有：只做尾部保护时 head 仍有 117K（143K − 26K），摘要器照样超时并回落 free。
// 上限定 32K 的依据：本机 example-35b-v2 实测 prefill ≈1,180 tok/s ⇒ 32K 约 27 秒，
// 加上 1.5K 输出约 15 秒，单轮 120s 超时内有余量。
const compactSumMaxTokens = 32000

// splitHeadByCap —— 把 head 切成「最老的一段（≤capTokens，去摘要）」与「其余（逐字留着）」。
// 只啃最老的一段 ⇒ 每轮工作量有界；多轮下来历史逐轮收敛，而不是一轮硬啃全部。
func splitHeadByCap(head []map[string]any, capTokens int) (toSum, rest []map[string]any) {
	if capTokens <= 0 {
		return head, nil
	}
	used, idx := 0, len(head)
	for i := len(head) - 1; i >= 0; i-- {
		t := compress.EstimateTokens(bridgeContentText(head[i]["content"]))
		if used+t > capTokens {
			break
		}
		used += t
		idx = i
	}
	// 进度保证：单条就超上限时不能返回空——否则上层判定「没东西可压」直接跳过，
	// 用户贴一大段长文（单条 3 万 token 的小说正文）时压缩会被永久卡死。
	if idx == len(head) && len(head) > 0 {
		idx = len(head) - 1
	}
	return head[idx:], head[:idx]
}

// sanitizeToolPairing —— 照 Hermes 的两趟配对修复（agent_runtime_helpers.py 的
// _drop_orphan_tool_results / _prune_unanswered_tool_calls）。
//
// Pass 1：role=tool 的 tool_call_id 匹配不到前面任何 assistant.tool_calls ⇒ 整条丢。
// Pass 2：assistant 的 tool_calls 里没被「紧跟着的 tool 段」回答的 ⇒ 逐个剔除；
//
//	剔完既无 tool_calls 也无正文 ⇒ 整轮丢（空 assistant 同样会被端点拒）。
//
// 为什么常驻：压缩可能只压掉配对的一侧（摘要段丢 id、剪枝段保内容）。只修一次不够，
// 这里是「发出去之前」的最后一道闸，任何来源的残缺历史都在此被修平。
func sanitizeToolPairing(msgs []map[string]any) []map[string]any {
	known := map[string]bool{}
	kept := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		switch bridgeString(m["role"]) {
		case "assistant":
			known = map[string]bool{}
			for _, tc := range bridgeToolCalls(m["tool_calls"]) {
				if id := bridgeString(tc["id"]); id != "" {
					known[id] = true
				}
			}
			kept = append(kept, m)
		case "tool":
			id := bridgeString(m["tool_call_id"])
			if id == "" || !known[id] {
				continue
			}
			delete(known, id)
			kept = append(kept, m)
		default:
			known = map[string]bool{}
			kept = append(kept, m)
		}
	}
	out := make([]map[string]any, 0, len(kept))
	for i, m := range kept {
		if bridgeString(m["role"]) != "assistant" {
			out = append(out, m)
			continue
		}
		tcs := bridgeToolCalls(m["tool_calls"])
		if len(tcs) == 0 {
			out = append(out, m)
			continue
		}
		answered := map[string]bool{}
		for _, f := range kept[i+1:] {
			if bridgeString(f["role"]) != "tool" {
				break
			}
			answered[bridgeString(f["tool_call_id"])] = true
		}
		var keep []any
		for _, tc := range tcs {
			if answered[bridgeString(tc["id"])] {
				keep = append(keep, tc)
			}
		}
		if len(keep) == len(tcs) {
			out = append(out, m)
			continue
		}
		if len(keep) == 0 && bridgeContentText(m["content"]) == "" {
			continue
		}
		n := map[string]any{}
		for k, v := range m {
			if k != "tool_calls" {
				n[k] = v
			}
		}
		if len(keep) > 0 {
			n["tool_calls"] = keep
		}
		out = append(out, n)
	}
	return out
}

// bridgeToolCalls —— tool_calls 字段的容错读法（[]any 里挑 map）。
func bridgeToolCalls(v any) []map[string]any {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(list))
	for _, it := range list {
		if mm, ok := it.(map[string]any); ok {
			out = append(out, mm)
		}
	}
	return out
}

// compactMessagesViaCompress —— 一次压缩；返回新消息与「是否真的压了」。
// 第二个返回值为 false ⇒ 调用方保持原样（不静默替换）。
func compactMessagesViaCompress(ctx context.Context, cfg Config, model string, d Deps, msgs []map[string]any) ([]map[string]any, bool) {
	budget := cfg.CompactBudget
	if budget <= 0 {
		budget = compactDefaultBudget
	}
	pol := compress.DefaultPolicy(budget)
	if cfg.KeepRecent > 0 {
		pol.KeepRecent = cfg.KeepRecent
	}
	// #12d：摘要引擎要**按用量启用**。DefaultPolicy 里 Engine 恒为 "free"（零算力剪枝），
	// 而 free 只处理工具输出/旧思考块 —— 对「用户贴进来的长正文」(KindTrajectory) 什么都不做。
	// 实测：143,162 token 的小说会话触发了压缩、result="prune"、但 tokens_out == tokens_in。
	// 口径：用量过 CompactPct 线且摘要器可用 ⇒ 切 "summary"；否则仍走 free（零算力优先）。
	// #12e（照 Hermes 形态）：**只压中段**，尾部逐字保留。
	// 之前把整段历史（143K token）全塞进摘要器 ⇒ 超时 + 保留率塌到 3%。
	head, tail := splitTail(msgs, budget)
	if len(head) == 0 {
		return msgs, false
	}
	// #12f：再给摘要器一个硬上限 —— 只摘要最老的一段，其余逐字留着（多轮收敛）。
	toSum, rest := splitHeadByCap(head, compactSumMaxTokens)
	if len(toSum) == 0 {
		return msgs, false
	}
	segs := msgsToSegments(toSum)
	if d.Infer != nil {
		total := 0
		for _, sg := range segs {
			total += compress.EstimateTokens(sg.Text)
		}
		if pol.CompactPct > 0 && float64(total) >= float64(budget)*pol.CompactPct {
			pol.Engine = "summary"
		}
	}
	if d.Infer != nil {
		infer := d.Infer
		pol.Summarize = func(sctx context.Context, segs []compress.Segment) ([]compress.Segment, error) {
			var b strings.Builder
			for _, s := range segs {
				b.WriteString(s.Text)
				b.WriteString("\n---\n")
			}
			resp, err := infer(sctx, model, compactSummaryPrompt,
				[]map[string]any{{"role": "user", "content": b.String()}}, nil, nil)
			if err != nil {
				return nil, err
			}
			if resp == nil || strings.TrimSpace(resp.Content) == "" {
				return nil, fmt.Errorf("摘要为空")
			}
			return []compress.Segment{{
				Kind:   compress.KindRepresentation,
				Text:   resp.Content,
				Source: "loopcore-summary",
			}}, nil
		}
	}

	// 失败也要落观测面：此前 err != nil 与「空结果」两条路都 return 得干干净净，
	// 用户侧看到的是「历史没被压，也不知道为什么压不动」——与「判据件带 fail_reason」的口径不一致。
	emitFail := func(reason string) {
		if d.Events == nil {
			return
		}
		if payload, err := json.Marshal(map[string]any{
			"result":      "fail",
			"fail_reason": reason,
		}); err == nil {
			d.Events("compact_result", string(payload))
		}
	}
	res, err := compress.Apply(ctx, segs, pol)
	if err != nil {
		emitFail("apply_error: " + err.Error())
		return msgs, false
	}
	if len(res.Segments) == 0 {
		emitFail("empty_segments")
		return msgs, false
	}
	out := append(segmentsToMsgs(res.Segments), rest...)
	out = sanitizeToolPairing(out) // 发出去之前修平工具配对（常驻闸，照 Hermes 两趟）
	out = append(out, tail...)
	if len(out) == 0 {
		return msgs, false
	}
	// #12：压缩结果逐条落观测面（会话侧据此判「这次压了多少、是摘要还是纯剪枝、有没有回落」）。
	// 只报真实读数，不猜：res 的五个字段全部来自 compress.Apply 的返回。
	if d.Events != nil {
		if payload, err := json.Marshal(map[string]any{
			"before":    res.Before,
			"after":     res.After,
			"ratio":     res.Ratio,
			"fallback":  res.Fallback,
			"mechanism": res.Mechanism,
		}); err == nil {
			d.Events("compact_result", string(payload))
		}
	}
	return out, true
}
