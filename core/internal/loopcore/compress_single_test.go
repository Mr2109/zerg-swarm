package loopcore

// compress_single_test.go — 2026-11-17：单条回执过长判据回归。
//
// 背景：前两条判据（条数 / token 用量）都看总量，单条回执很长而总用量不高时永远不到线。
// 今日实测：单次 code show 回执 9500 字，会话跑到 118 轮仍没压。
// 新增第三条判据（compactSingleMsgChars = 6000）：单条工具回执正文到线 ⇒ 触发压缩。
//
// 这两条用例只验 shouldCompact 的开关行为，不动压缩底座。

import (
	"strings"
	"testing"
)

// longToolContent —— 返回长度 ≈ want 个 rune 的工具回执正文。
// 用互不相同的字母序列，避免任何 dedupe / 去重夹具把长文本吃掉。
func longToolContent(want int) string {
	var b strings.Builder
	for i := 0; i < want; i++ {
		c := byte('a' + i%26)
		if i%52 >= 26 {
			c = c - 26 + 'A'
		}
		b.WriteByte(c)
		if i%60 == 59 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// TestCompactSingleLongToolMsgTriggers —— 用例 1：一条 9000 字工具回执 + 几条短消息，
// 期望 shouldCompact 返回 true（条数未到、总用量也不高，仅单条回执到线）。
func TestCompactSingleLongToolMsgTriggers(t *testing.T) {
	if compactPath() == CompactPathLegacy {
		// 旧路径恒 true，测不出这条新判据的开关作用 ⇒ 直接放过。
		t.Skipf("%s 为 legacy 档时 shouldCompact 恒 true，无法测单条判据", CompactPathEnv)
	}

	msgs := []map[string]any{
		{"role": "system", "content": "约束：不许 sudo"},
		{"role": "user", "content": "帮我查一下这个文件"},
		{"role": "assistant", "content": "好的，我来读一下"},
		{"role": "tool", "content": longToolContent(9000)}, // ≈ 9000 字
		{"role": "assistant", "content": "读完了"},
	}

	if len(msgs) > compactMinMsgs {
		t.Fatalf("夹具本身超过条数门槛 %d，设计不当", compactMinMsgs)
	}

	if !shouldCompact(msgs, Config{}) {
		t.Fatalf("单条 9000 字工具回执应触发压缩（单条判据失效）")
	}
}

// TestCompactAllShortLowUsageNoTrigger —— 用例 2：全是短消息且总用量低，
// 期望 shouldCompact 返回 false。
func TestCompactAllShortLowUsageNoTrigger(t *testing.T) {
	if compactPath() == CompactPathLegacy {
		t.Skipf("%s 为 legacy 档时 shouldCompact 恒 true，无法测单条判据", CompactPathEnv)
	}

	msgs := []map[string]any{
		{"role": "system", "content": "约束：不许 sudo"},
		{"role": "user", "content": "查一下"},
		{"role": "assistant", "content": "好的"},
		{"role": "tool", "content": "ok"}, // 短回执
		{"role": "assistant", "content": "读完了"},
	}

	if len(msgs) > compactMinMsgs {
		t.Fatalf("夹具本身超过条数门槛 %d，设计不当", compactMinMsgs)
	}

	if shouldCompact(msgs, Config{}) {
		t.Fatalf("短消息 + 低用量不该触发压缩")
	}
}

