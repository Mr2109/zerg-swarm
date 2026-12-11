// chat_events_summary_test.go — V2（2026-12-07）：摘要把终局暴露出来。
//
// 正控：含 zerg.terminal 的记录，摘要里必须出现 "zerg.terminal="。
// 负控：把 chatEventSummaryKeys 去掉 zerg.terminal ⇒ 必红。
package main

import (
	"strings"
	"testing"
)

func TestChatEventSummaryShowsTerminal(t *testing.T) {
	o := map[string]any{
		"zerg.terminal": "incomplete",
		"end_reason":    "length",
		"round":         "29",
	}
	s := chatEventSummary(o)
	if !strings.Contains(s, "zerg.terminal=") {
		t.Fatalf("摘要应含 zerg.terminal=，实得：%q", s)
	}
	if !strings.Contains(s, "incomplete") {
		t.Fatalf("摘要应含终局值 incomplete，实得：%q", s)
	}
	// 空记录不应编造：只回键名清单
	if got := chatEventSummary(map[string]any{}); got != "()" {
		t.Fatalf("空记录应回 \"()\"，实得 %q", got)
	}
}
