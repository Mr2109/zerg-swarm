package api

import "fmt"

// ============ chatExitToTaskStatus（T5a 纯函数片）============
//
// 契约：把 chat 子任务的一次结束的 exitKind / delivered / interrupted
// 三态，映射成 Task.Status（台账终态投影，见 master_scheduler.go:113 的 10 值）。
//
// 判定顺序（刻意 conservative，✗ 不默认 done）：
//  1. interrupted=true ⇒ "paused"（被墙钟/人工掐断，可恢复）
//  2. delivered=true 且 exitKind=="natural" ⇒ "done"（自然交付）
//  3. exitKind 含 timeout/超时 ⇒ "waiting_retry"（超时待重试）
//  4. exitKind=="no_progress" ⇒ "waiting_retry"
//  5. exitKind 含 bad_format/badformat ⇒ "retry"（格式坏——待续，可续跑）
//  6. 其它未知 kind ⇒ 返回 error（绝不静默落成 done）

func chatExitToTaskStatus(exitKind string, delivered bool, interrupted bool) (string, error) {
	switch {
	case interrupted:
		return "paused", nil
	case delivered && exitKind == "natural":
		return "done", nil
	case containsKind(exitKind, "timeout", "超时"):
		return "waiting_retry", nil
	case exitKind == "natural" && !delivered:
		// 自然收口但没交付（如只回了话没落盘）⇒ 续跑再来一次，✗ 不当失败
		return "waiting_retry", nil
	case containsKind(exitKind, "partial"):
		// partial run（只跑了子集且子集全绿）⇒ 步还没走完，待续，✗ 不当失败。
		return "waiting_retry", nil
	case exitKind == "no_progress":
		return "waiting_retry", nil
	case containsKind(exitKind, "bad_format", "badformat"):
		return "retry", nil
	case containsKind(exitKind, "quota_exceeded"):
		// ★ 2026-12-09（设计 v0.2 §5 · 评审 C3）：额度撞线**不当终态失败**——
		//   窗口会重置（日/周/月），批处理该等下一窗再跑 ⇒ waiting_retry。
		//   交互式任务的「立刻告诉人」由 CLI 打印撞线日志承担，不靠把任务打死。
		return "waiting_retry", nil
	default:
		return "", fmt.Errorf("chatExitToTaskStatus: 未知 exitKind %q（不允许默认 done）", exitKind)
	}
}

// containsKind 报告 s 是否含子串 sub 之一（大小写敏感，匹配子串）。
func containsKind(s string, subs ...string) bool {
	for _, sub := range subs {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
	}
	return false
}
