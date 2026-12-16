package loopcore

import "testing"

// TestOrphanToolCloseHintIsTransient —— 残片格式反馈必须**可剥净**（只服务注入它的那一发）。
//
// 依据（S117X 2026-12-09 复核）：`withoutTransientHints` 是「只服务一发请求」的统一剥口，
// 新增的任何一次性注入提示都要在这里有剥法，否则 checkpoint 落盘后**续跑会带毒**。
func TestOrphanToolCloseHintIsTransient(t *testing.T) {
	msgs := []map[string]any{
		{"role": "system", "content": "sys"},
		{"role": "user", "content": "题目"},
		orphanToolCloseMsg(),
	}
	if !IsOrphanToolCloseHint(msgs[2]) {
		t.Fatalf("构造出来的消息应被认作残片反馈：%v", msgs[2])
	}
	got := withoutTransientHints(msgs)
	if len(got) != 2 {
		t.Fatalf("withoutTransientHints 应剥掉 1 条，实得 %d 条：%v", len(got), got)
	}
	for _, m := range got {
		if IsOrphanToolCloseHint(m) {
			t.Fatalf("剥后仍有残片反馈：%v", m)
		}
	}
}
