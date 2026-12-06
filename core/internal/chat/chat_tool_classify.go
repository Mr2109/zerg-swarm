package chat

// chat_tool_classify.go — 工具结果「部分失败」分类器（对标 Hermes has_failure_marker · 2026-12-06）。
// 设计: 工具结果并入对话前过一遍 classifyToolResult——partial/failed 时在结果尾部
// 追加一行分类标注，让模型（与观测面）能区分「整批失败」与「部分成功」。
// 判据（对标 Hermes tool_result_classification.py:52 的 has_failure_marker，按任务口径简化）:
//   - 含失败标记（失败/error/failed/超时/timeout）且同时含成功片段 ⇒ partial；
//   - 只有失败标记 ⇒ failed；其余 ⇒ ok。

import (
	"strings"
)

// toolFailureMarkers — 失败标记词（小写比对；中文词不受大小写影响）。
var toolFailureMarkers = []string{"失败", "error", "failed", "超时", "timeout"}

// toolSuccessMarkers — 成功片段词（小写比对）。
var toolSuccessMarkers = []string{"成功", "ok", "rc=0", "pass", "succeed"}

// classifyToolResult — 工具结果分类：ok | partial | failed。
// partial = 失败标记与成功片段并存；failed = 只有失败标记；其余 ok。
func classifyToolResult(content string) string {
	lower := strings.ToLower(content)
	hasFail := false
	for _, m := range toolFailureMarkers {
		if strings.Contains(lower, m) {
			hasFail = true
			break
		}
	}
	if !hasFail {
		return "ok"
	}
	for _, m := range toolSuccessMarkers {
		if strings.Contains(lower, m) {
			return "partial"
		}
	}
	return "failed"
}

// classifyToolResultReason — 分类 + 命中的失败词（供标注行「原因：<命中词>」）。
// ok 时 reason 为空串。
func classifyToolResultReason(content string) (string, string) {
	lower := strings.ToLower(content)
	for _, m := range toolFailureMarkers {
		if strings.Contains(lower, m) {
			cls := classifyToolResult(content)
			return cls, m
		}
	}
	return "ok", ""
}

// annotateToolResult — 工具结果并入对话前调用一次：
// partial/failed 时在结果尾部追加一行 `[分类：<cls> · 原因：<命中词>]`；ok 原样返回。
func annotateToolResult(content string) string {
	cls, reason := classifyToolResultReason(content)
	if cls == "ok" {
		return content
	}
	return content + "\n[分类：" + cls + " · 原因：" + reason + "]"
}
