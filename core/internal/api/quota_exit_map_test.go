package api

import (
	"testing"
)

// TestChatExitQuotaMapsToWaitingRetry 钉住撞线终局映射到 waiting_retry。
// 判据来源：chat_task_map.go:18-44 chatExitToTaskStatus 实现。
func TestChatExitQuotaMapsToWaitingRetry(t *testing.T) {
	// 判据1: quota_exceeded ⇒ waiting_retry, nil
	got, err := chatExitToTaskStatus("quota_exceeded", false, false)
	if err != nil {
		t.Fatalf("quota_exceeded: expected nil error, got %v", err)
	}
	if got != "waiting_retry" {
		t.Errorf("quota_exceeded: expected waiting_retry, got %q", got)
	}

	// 判据2: 边界 —— 只有「含 quota_exceeded」才归这一族，别的词必须报错。
	//   ★ 2026-12-09（父代实测改）：实现是 containsKind **子串**匹配（与
	//     wall_clock / stream_broken 等既有 kind 同一口径），所以变体
	//     "quota_exceeded_soft" 也命中 waiting_retry —— 这是**设计如此**，不是漏判。
	//     真正要钉的边界是「不含该串的 kind 必须返回 err」，不能静默成某个状态。
	if got2, err2 := chatExitToTaskStatus("quota_exceeded_soft", false, false); err2 != nil || got2 != "waiting_retry" {
		t.Errorf("子串族变体应同归 waiting_retry：got=%q err=%v", got2, err2)
	}
	if _, err3 := chatExitToTaskStatus("quota", false, false); err3 == nil {
		t.Error("quota（不含完整 kind 串）必须返回 err，不许静默映射")
	}

	// 判据3: wall_clock ⇒ 命中 default 分支，返回 ("", error)
	// 实现确认：wall_clock 不含 timeout/超时/partial/bad_format/quota_exceeded，
	// 且非 natural/no_progress，故走 default ⇒ 返回 error。
	got, err = chatExitToTaskStatus("wall_clock", false, false)
	if err == nil {
		t.Errorf("wall_clock: expected error (default branch), got status=%q", got)
	}
	if got != "" {
		t.Errorf("wall_clock: expected empty status on error, got %q", got)
	}
}
