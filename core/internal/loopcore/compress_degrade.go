package loopcore

import (
	"fmt"
	"os"
	"strings"
)

// compactDegradeEnabled —— 降级裁剪开关（默认**关**）。
//
// ★ Mr2109 2026-11-24 定：当前主线是**测压缩本身**，压不下去就该报
// `compression_exhausted` 让我们查原因；自动裁剪会把病因盖住。
// 需要救急（会话快报废）时：`ZERG_COMPACT_DEGRADE=on`。
func compactDegradeEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ZERG_COMPACT_DEGRADE"))) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}

// hardPruneToolResults —— 降级裁剪：把**旧**工具回执的正文换成摘要标记，保留最近 keepLast 条。
//
// 为什么需要它（GAP-20261124-04）：
// 摘要式压缩依赖模型再读一遍全文；当会话被大件工具回执（fs_read / code show 整件）撑爆时，
// 摘要轮自己也会超窗 ⇒ 连压 2 次后 `compression_exhausted`，整条会话报废。
// 而这类回执**大部分是可弃的临时读取**（结论已在 assistant 消息里），所以先硬裁，再判死。
//
// 保留面：user 与 assistant 消息**一条不动**（结论、指令、决策都在里面）；
// 只动 role=tool 且不在最近 keepLast 条之内的。
func hardPruneToolResults(msgs []map[string]any, keepLast int) []map[string]any {
	if keepLast < 0 {
		keepLast = 0
	}
	// 先找到「最近 keepLast 条工具回执」的下标下界
	toolIdx := make([]int, 0, len(msgs))
	for i, m := range msgs {
		if bridgeString(m["role"]) == "tool" {
			toolIdx = append(toolIdx, i)
		}
	}
	if len(toolIdx) <= keepLast {
		return msgs
	}
	cut := toolIdx[len(toolIdx)-keepLast]
	for i := 0; i < cut; i++ {
		m := msgs[i]
		if bridgeString(m["role"]) != "tool" {
			continue
		}
		body := bridgeContentText(m["content"])
		if strings.HasPrefix(body, "[已裁剪") {
			continue // 幂等：裁过的不再裁
		}
		n := len([]rune(body))
		m["content"] = fmt.Sprintf("[已裁剪] 旧工具回执 %d 字（降级压缩，原结论保留在 assistant 消息里）", n)
	}
	return msgs
}
