package loopcore

// compress_bridge.go — 对话轮消息 与 compress.Segment 之间的双向转换（#11 接入 compress 底座的第一步）。
//
// 为什么需要：loopcore 的对话轮历史上用 CompactToolResults(msgs, keepRecent) 做「粗压」——
// 把旧工具结果一刀切压成几行，锚点（文件路径/命令）连同证据一起丢，实测造成「对话失忆」。
// 底座 core/internal/compress 已经有正经的三段式（free 剪枝 / summary / guard 必留闸），
// 但它吃的是 []Segment，对话轮手里是 []map[string]any。
// 本件只做这一个转换，不做接线（接线在 run.go，另一步）。

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// 三类锚点：文件路径 / 行首命令 / 反引号包裹的标识符。
// 注：正则里不写反引号字面量，统一用 \x60 表示（写面 --content 扫描不接受反引号）。
var (
	bridgeFilePathRe = regexp.MustCompile("[A-Za-z0-9_./-]+\\.(?:go|md|py|json|yaml|yml|sh|rs|toml)")
	bridgeCmdRe      = regexp.MustCompile("(?i)\\b(?:zerg|go|git|cargo|ssh|curl)\\s+[A-Za-z0-9_./-]+(?:\\s+[A-Za-z0-9_./-]+){0,3}")
	bridgeBacktickRe = regexp.MustCompile("\x60([^\x60]{1,80})\x60")
)

// msgsToSegments —— 对话轮消息 → compress.Segment。
//
// 映射（与 compress 的 Kind 闭集对齐）：
//
//	role=tool          → KindObservation   （工具输出 / 环境观察）
//	role=system        → KindMemory        （系统提示里的约束段）
//	role=user/assistant→ KindTrajectory    （对话与推理轨迹）
//
// Tokens 一律留 0：由 compress.Apply 用 EstimateTokens 补（避免两处各算一套）。
func msgsToSegments(msgs []map[string]any) []compress.Segment {
	out := make([]compress.Segment, 0, len(msgs))
	for _, m := range msgs {
		role := bridgeString(m["role"])
		text := bridgeContentText(m["content"])
		sg := compress.Segment{
			Kind:    bridgeKindOfRole(role),
			Text:    text,
			Source:  "loopcore",
			Anchors: bridgeExtractAnchors(text),
		}
		sg.ToolCallID = bridgeString(m["tool_call_id"])
		if tc, ok := m["tool_calls"]; ok && tc != nil {
			if bb, err := json.Marshal(tc); err == nil {
				sg.ToolCallsRaw = string(bb)
			}
		}
		out = append(out, sg)
	}
	return out
}

// segmentsToMsgs —— compress.Segment → 对话轮消息（只带 role 与 content，不造别的字段）。
func segmentsToMsgs(segs []compress.Segment) []map[string]any {
	out := make([]map[string]any, 0, len(segs))
	for _, s := range segs {
		role := "assistant"
		switch s.Kind {
		case compress.KindObservation:
			// 带得回 id 就还原成真正的 tool 消息（结构与配对都保住）；
			// 带不回（摘要段丢了 id）就降级成带标记的 user 文本——孤立 role=tool 会被端点整轮 400。
			if s.ToolCallID != "" {
				out = append(out, map[string]any{"role": "tool", "tool_call_id": s.ToolCallID, "content": s.Text})
				continue
			}
			out = append(out, map[string]any{"role": "user", "content": "[工具结果] " + s.Text})
			continue
		case compress.KindMemory:
			role = "system"
		case compress.KindTrajectory:
			// ★ 结构优先于类别：带 tool_calls 的轨迹段其实是 assistant 的调用轮，必须回 assistant。
			// 映射成 user 会让随后的每条 tool 消息都配对不上（配对闸当孤儿丢弃）—— 压缩压过工具轮
			// 之后「工具结果静默消失」的第二个来源就是这里：段带来了 id，但父轮被压成了用户发言。
			role = "user"
			if s.ToolCallsRaw != "" {
				role = "assistant"
			}
		case compress.KindPlan, compress.KindRepresentation:
			role = "assistant"
		}
		m := map[string]any{"role": role, "content": s.Text}
		if role == "assistant" && s.ToolCallsRaw != "" {
			var tcs any
			if err := json.Unmarshal([]byte(s.ToolCallsRaw), &tcs); err == nil {
				m["tool_calls"] = tcs
			}
		}
		out = append(out, m)
	}
	return out
}

// bridgeKindOfRole —— role → Kind（闭集外的 role 一律当轨迹，不丢内容）。
func bridgeKindOfRole(role string) compress.Kind {
	switch role {
	case "tool":
		return compress.KindObservation
	case "system":
		return compress.KindMemory
	default:
		return compress.KindTrajectory
	}
}

// bridgeContentText —— content 取文本：字符串原样；其余（数组/对象）用 JSON 序列化；nil 为空串。
func bridgeContentText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return fmt.Sprint(t)
		}
		return string(b)
	}
}

func bridgeString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// bridgeExtractAnchors —— 抽三类锚点并去重（保序）。
func bridgeExtractAnchors(text string) []string {
	if text == "" {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || len(s) > 200 {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, m := range bridgeFilePathRe.FindAllString(text, -1) {
		add(m)
	}
	for _, m := range bridgeCmdRe.FindAllString(text, -1) {
		add(strings.TrimSpace(m))
	}
	for _, m := range bridgeBacktickRe.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			add(m[1])
		}
	}
	return out
}
