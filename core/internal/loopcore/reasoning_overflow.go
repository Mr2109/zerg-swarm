package loopcore

import (
	"strings"
)

// reasoning_overflow.go —— 「思考溢进正文」的**可见化**（2026-11-08，Mr2109 拍板按 B 做）
//
// 病（实测 chat_20261108_112936_3b2706）：一个 1200s 的任务跑到收尾，交付正文 11,363 字，
// 通篇是 "So the machine IS edge-node in the request body… / Wait, let me think… / But I never made…"
// 这类英文思辨自语，真正的结论只有末尾一小段。父代第一眼把这段当交付，据此判它「交空稿 / 交废话」，
// 白白重派了一轮。
//
// 为什么不是「改提示」或「抬思考预算」：代码里思考与正文本来就分两条通道
// （chat_infer.go: res.Reasoning += … / res.Content += …）。这段文字是**引擎当正文发出来的** ——
// 思考预算用尽后模型把接下来的推理写进了 content。抬 `--reasoning-budget` 要重打包蛋、且拖慢每一轮；
// 提示层「只给结论」这类软约束今晚已两次被证压不住。
//
// 该做的是**让它可见**：交付时打一枚标，谁看都知道「这不是成稿」，✗ 不该被当成交付去验收。
//
// 判据刻意保守（宁漏不误伤）：英文自语标记 ≥5 处 **且**（finish=length **或** 正文 ≥4000 字符）。
// 正常的中文回答、短的英文回答、只夹一句 "Let me…" 的，都不会命中。

// ReasoningOverflowMark — 交付正文里的那一枚标（人面 + 机器可切分）。
const ReasoningOverflowMark = "（未成稿 · 推理溢出：正文大段是思辨自语，不是交付"

// reasoningSelfTalkMarkers — 英文思辨自语的句式标记（**整串**匹配，避免 "ok"/"wait" 这类词误伤）。
var reasoningSelfTalkMarkers = []string{
	"Let me ", "Let me think", "Wait,", "Hmm,", "Okay,", "Actually,",
	"So the user", "But the user", "I should ", "I need to ", "Let's ",
	"So I ", "I think ", "Maybe I ", "But I never", "I didn't ",
}

// ReasoningOverflowNote — 那枚标的完整文本（附一句可照抄的下一步）。
func ReasoningOverflowNote() string {
	return ReasoningOverflowMark + "；finish=length ⇒ 额度被思考吃光 —— 要看全文：`zerg chat show <会话>`，" +
		"✗ 不要把它当成稿验收。）"
}

// LooksLikeReasoningOverflow — 这一发正文像不像「思考溢进正文」。
//
// finish 用 IsTruncatedFinish 判（与既有截断标同口径，✗ 另立一套）。
func LooksLikeReasoningOverflow(content, finish string) bool {
	c := strings.TrimSpace(content)
	if c == "" {
		return false
	}
	n := 0
	for _, m := range reasoningSelfTalkMarkers {
		n += strings.Count(c, m)
	}
	if n < 5 {
		return false
	}
	// 长的自语 + 截断，或长到一眼不是结论 ⇒ 命中。
	if IsTruncatedFinish(finish) {
		return true
	}
	return len([]rune(c)) >= 4000
}

// AppendReasoningOverflowNote — 幂等追加（同一枚标不叠两遍）。
func AppendReasoningOverflowNote(content string) string {
	if strings.Contains(content, ReasoningOverflowMark) {
		return content
	}
	return AppendTerminalNote(content, ReasoningOverflowNote())
}

// 说明：不用 fmt（本件只拼字面量）。
