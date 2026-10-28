// chat_truncation_mark_test.go — 落库正文的共同入口必须把「截断」带出去（2026-10-29 本单）。
//
// 实测病：会话 chat_20261029_004117_163ab0 的 assistant 正文只落了 557 字符、断在半个词上，
// 上游那发是 `finish_reason=length` —— 而落库/CLI 两头都看不出被截断。
package api

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

// TestStripReasoningKeepsTruncationMark — 三态：截断必带标 · 未截断不带标 · 已带标不重复。
func TestStripReasoningKeepsTruncationMark(t *testing.T) {
	half := "半截正文断在半个词"
	got, _ := stripReasoningFromContent(&chat.InferResult{Content: half, Finish: "length"})
	if !strings.HasPrefix(got, half) {
		t.Fatalf("截断时正文被改动（一字不许丢）：%q", got)
	}
	if !strings.Contains(got, loopcore.TruncatedMark) {
		t.Fatalf("finish=length 却没带「已截断」标：%q", got)
	}

	plain, _ := stripReasoningFromContent(&chat.InferResult{Content: "完整结论。", Finish: "stop"})
	if strings.Contains(plain, loopcore.TruncatedMark) {
		t.Fatalf("未截断不得加标：%q", plain)
	}

	// 幂等：工具循环那条路已由 loopcore 打过标，这里不许再打一遍。
	once, _ := stripReasoningFromContent(&chat.InferResult{Content: loopcore.AppendTruncationNote(half), Finish: "length"})
	if n := strings.Count(once, "已截断"); n != 1 {
		t.Fatalf("「已截断」标出现 %d 次（应恰 1 次）：%q", n, once)
	}
}
