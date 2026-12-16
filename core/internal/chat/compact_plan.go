// compact_plan.go — 【压缩·15】`zerg chat compact` 的**只读计划面**（2026-11-05）
//
// 边界（与 task-1793478621515815000 逐条对齐）：
//   - 本件只**读数**：不写库、不改内存消息、不调模型、不改阈值也不改分段；
//   - 用的是压缩主路**同一批**常量与估算器（`CompactProtectFirstN/LastN`、
//     `compactMiddleSegment`、`compactMessageTokens`、`ShouldCompactPtrWithOverhead`）——
//     计划面与真写面看的是同一份账，✗ 不许各算一套；
//   - 真压仍然只有 `MaybeCompact` 一个入口（本件不接库、不落任何字节）。
package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// CompactPlan — 一次手动压缩的「先算」结果（人面/机器面共用）。
//
//	MessagesBefore 原条数（只算 active 面，软归档的不算）
//	MessagesAfter  预计压到的条数（中段 k 条折成 1 条摘要行 ⇒ N-k+1）
//	TokensBefore   原发送面估算 tokens（与压缩主路同一个估算器）
//	TokensAfter    预计压后的发送面估算 tokens（= Before - Freed，摘要行开销未计 ⇒ 「≈」）
//	TokensFreed    中段原文的估算 tokens（预计释放量）
//	Compressible   现在跑 `--yes` 会不会真压（false 时 Reason 说明为什么不用压）
//	FirstMiddleID  中段第一条的消息 id（真压后拿它回读原文做逐字节抽检）
//	FirstMiddleSHA 中段第一条**原文**的 sha256（压后比值，证明存储面没被动过）
type CompactPlan struct {
	MessagesBefore int    `json:"messages_before"`
	MessagesAfter  int    `json:"messages_after"`
	TokensBefore   int    `json:"tokens_before"`
	TokensAfter    int    `json:"tokens_after"`
	TokensFreed    int    `json:"tokens_freed"`
	Compressible   bool   `json:"compressible"`
	Reason         string `json:"reason"`
	FirstMiddleID  int64  `json:"first_middle_id,omitempty"`
	FirstMiddleSHA string `json:"first_middle_sha256,omitempty"`
	// Source 标 tokens_before 的来源口径：engine=引擎回报的 prompt_tokens，estimate=本地估算
	Source string `json:"source,omitempty"` // engine|estimate
	// ★ 2026-11-25 诊断三格：尾预算到底取了多大、实际保了几条、压了几条。
	// 为什么要有：尾段改 token 口径后，实测释放量只有预期的 1/4，光看 before/after 定位不了
	// 是「预算取错」还是「切点算错」。
	TailTokens int `json:"tail_tokens"`
	// LayoutTail —— 压缩后消息列表**最后 6 个角色**（user/assistant/tool …）。
	// 为什么要有：真压被上游 400 拒过（"Cannot have 2 or more assistant messages at the end"），
	// 而主控日志面读不到 ⇒ 把关键的那一段角色序列直接放进试运行输出。
	LayoutTail string `json:"layout_tail"`
	SrcCount   int    `json:"src_count"`
	KeptCount  int    `json:"kept_count"`
}

// PlanCompact — 只读先算。sysPrompt/toolsJSON 参与阈值里的固定开销（与真压缩口径一致）。
//
// source 口径：干跑无法取得引擎回报（纯读数、无会话上下文）⇒ p.Source 恒为 "estimate"，
// 这是如实标注 tokens_before 为本地估算值，✗ 不冒充引擎回报的准数。
func PlanCompact(msgs []*Message, model, sysPrompt, toolsJSON string) CompactPlan {
	p := CompactPlan{MessagesBefore: len(msgs), MessagesAfter: len(msgs), Source: "estimate"}
	for _, m := range msgs {
		if m == nil {
			continue
		}
		p.TokensBefore += compactMessageTokens(*m)
	}
	p.TokensAfter = p.TokensBefore

	if !ShouldCompactPtrWithOverhead(msgs, model, sysPrompt, toolsJSON) {
		p.Reason = "未达压缩阈值（条数/token 都还没到线）"
		return p
	}
	tailTok := CompactTailTokens(model)
	src, ids := compactMiddleSegment(msgs, tailTok)
	if len(src) == 0 || len(ids) == 0 {
		p.Reason = "保护段（首 " + strconv.Itoa(CompactProtectFirstN) + " 条 + 尾 " +
			strconv.Itoa(CompactProtectLastN) + " 条）占满，没有可压的中段"
		return p
	}
	freed := 0
	for i := range src {
		freed += compactMessageTokens(src[i])
	}
	if freed <= 0 {
		p.Reason = "可压中段没有可省的内容（原文已是空/极短）"
		return p
	}
	p.TailTokens = tailTok
	{
		roles := make([]string, 0, 8)
		for i := 0; i < len(msgs) && i < 3; i++ {
			roles = append(roles, msgs[i].Role)
		}
		roles = append(roles, "assistant(摘要)")
		for i := len(msgs) - 6; i < len(msgs); i++ {
			if i >= 0 {
				roles = append(roles, msgs[i].Role)
			}
		}
		p.LayoutTail = strings.Join(roles, ",")
	}
	p.SrcCount = len(src)
	p.KeptCount = len(msgs) - len(src)
	p.Compressible = true
	p.MessagesAfter = len(msgs) - len(src) + 1 // 中段 k 条 → 1 条摘要行
	p.TokensFreed = freed
	p.TokensAfter = p.TokensBefore - freed // ✗ 不编摘要开销的数：人面按「≈」报
	p.Reason = "可压"
	p.FirstMiddleID = ids[0]
	p.FirstMiddleSHA = compactSHA256(src[0].Content)
	return p
}

// compactSHA256 — 原文指纹（只给抽检用；十六进制小写，与 `shasum -a 256` 同形）。
func compactSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
