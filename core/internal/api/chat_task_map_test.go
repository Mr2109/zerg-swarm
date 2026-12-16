package api

import "testing"

// ============ chatExitToTaskStatus 用例（T5a）============
// 每条契约一条用例，共 6 条（含未知 kind 报错）。

func TestChatExitToTaskStatus(t *testing.T) {
	cases := []struct {
		name        string
		exitKind    string
		delivered   bool
		interrupted bool
		wantStatus  string
		wantErr     bool
	}{
		{"natural_delivered", "natural", true, false, "done", false},
		// ★ 2026-12-09 补：自然收口但**没交付**不许当 done（只回了话没落盘 ⇒ 续跑再来）。
		{"natural_undelivered", "natural", false, false, "waiting_retry", false},
		// partial run（子集全绿、步没走完）⇒ 待续，也不是失败。
		{"partial", "partial", false, false, "waiting_retry", false},
		{"timeout", "timeout", false, false, "waiting_retry", false},
		{"no_progress", "no_progress", false, false, "waiting_retry", false},
		// R1（Mr2109 2026-11-16）：格式坏不再判终态 failed，改为 retry（可续跑）。
		{"bad_format", "bad_format", false, false, "retry", false},
		{"interrupted", "natural", true, true, "paused", false},
		{"unknown_kind_errors", "weird_kind", false, false, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := chatExitToTaskStatus(c.exitKind, c.delivered, c.interrupted)
			if c.wantErr {
				if err == nil {
					t.Fatalf("%s: 期望报错，实无报错(status=%q)", c.name, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("%s: 期望成功，实报错: %v", c.name, err)
			}
			if got != c.wantStatus {
				t.Fatalf("%s: 期望 status=%q，实得 %q", c.name, c.wantStatus, got)
			}
		})
	}
}

// 补充：deliver=true 但 kind 非 natural 且未中断 ⇒ 落未知 kind 报错（绝不默认 done）。
func TestChatExitToTaskStatus_NonNaturalNoInterruptErrors(t *testing.T) {
	// 注：partial 已明确映射为 waiting_retry（2026-11-16），故这里用真未知 kind。
	if _, err := chatExitToTaskStatus("mystery_kind", true, false); err == nil {
		t.Fatal("非自然交付且未中断：期望报错（不默认 done），实无报错")
	}
}

// 补充：badformat 无下划线变体亦命中。
func TestChatExitToTaskStatus_BadFormatNoUnderscore(t *testing.T) {
	if _, err := chatExitToTaskStatus("badformat", false, false); err != nil {
		t.Fatalf("badformat 应命中 failed: %v", err)
	}
}

// 补充：超时中文变体命中。
func TestChatExitToTaskTimeoutChinese(t *testing.T) {
	if _, err := chatExitToTaskStatus("运行超时", false, false); err != nil {
		t.Fatalf("超时中文变体应命中 waiting_retry: %v", err)
	}
}
