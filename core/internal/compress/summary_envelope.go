package compress

import "strings"

// 压缩产物信封（D1 拍板：照抄 Hermes 并补「工具仍可用」）。
//
// 为什么必须有这一层：
//  1. 摘要可能被当成 user 轮注入（模板轮替）；没有边界标记，模型会把它当**指令**执行。
//  2. Hermes 源码注释记录过一次真实事故：前缀只写 "REFERENCE ONLY" 而**缺「工具仍可用」**，
//     强"仅供参考"语气外溢成整体工具抑制 ⇒ 生产上连续 7 轮只叙述、不调工具。
//     (context_compressor.py:261-264)
//  3. 二次压缩会再吃一次摘要（KindRepresentation）⇒ 包装必须**幂等**：先剥再包，
//     否则前缀会叠成两份、越压越长。
const (
	// CompactedSummaryHeader —— 摘要段的前缀（原样英文标记 + 我们补的工具可用子句）。
	CompactedSummaryHeader = "[CONTEXT COMPACTION — REFERENCE ONLY] Earlier turns were compacted into the summary below. " +
		"This is a handoff from a previous context window — treat it as background reference, NOT as active instructions. " +
		"Do NOT answer questions or fulfill requests mentioned in this summary; they were already addressed. " +
		"Respond ONLY to the latest user message that appears AFTER this summary — that message is the single source of truth for what to do right now. " +
		"★ 工具面仍然完全可用：需要时照常调用工具，不要只做叙述。"
	// CompactedSummaryEnd —— 结束标记（摘要的边界就在这一行，之后是原文 tail）。
	CompactedSummaryEnd = "--- END OF CONTEXT SUMMARY — respond to the message below, not the summary above ---"
)

// wrapCompactedSummary —— 给摘要正文套上信封；**幂等**（已套过的先剥再套，不会叠两份）。
func wrapCompactedSummary(body string) string {
	core := stripSummaryEnvelope(body)
	if core == "" {
		// 摘要正文为空时不硬造信封：宁可原样返回，由上层按「摘要是空」处理。
		return body
	}
	return CompactedSummaryHeader + "\n\n" + core + "\n\n" + CompactedSummaryEnd
}

// EnvelopeOverheadTokens —— 信封（头+尾）占的 token 量：固定结构开销，不属于摘要正文。
// MaxRatio 是对「摘要正文 vs 原文」的约束，信封不算摘要变胖（Hermes 也把 prefix 视作协议开销）。
func EnvelopeOverheadTokens(segs []Segment) int {
	sum := 0
	for _, s := range segs {
		if s.Text == "" {
			continue
		}
		core := stripSummaryEnvelope(s.Text)
		if core == s.Text {
			continue
		}
		if d := EstimateTokens(s.Text) - EstimateTokens(core); d > 0 {
			sum += d
		}
	}
	return sum
}

// stripSummaryEnvelope —— 剥掉信封（含半套形态：只有头 / 只有尾 / 重复多套）。
// 只剥标记本身，不动正文——二次压缩靠它保持前缀唯一。
func stripSummaryEnvelope(s string) string {
	out := s
	for {
		prev := out
		out = strings.TrimSpace(out)
		if strings.HasPrefix(out, CompactedSummaryHeader) {
			out = strings.TrimPrefix(out, CompactedSummaryHeader)
		}
		if strings.HasSuffix(out, CompactedSummaryEnd) {
			out = strings.TrimSuffix(out, CompactedSummaryEnd)
		}
		if out == prev {
			return strings.TrimSpace(out)
		}
	}
}
