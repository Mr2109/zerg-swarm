// chat_stall_threshold_test.go — V6（2026-12-07）：stall 分档阈值。
//
// 正控：tool=1200s / round=450s / 未知 phase 走 450s。
// 负控：变异成恒返回 90_000 ⇒ 必红。
package api

import "testing"

func TestChatStallMSFor(t *testing.T) {
	cases := map[string]int64{
		"tool":    1_200_000,
		"round":   450_000,
		"model":   450_000,
		"between": 450_000,
		"":        450_000,
	}
	for phase, want := range cases {
		if got := chatStallMSFor(phase); got != want {
			t.Fatalf("phase=%q 阈值应为 %d ms，实得 %d", phase, want, got)
		}
	}
}
