package main

import (
	"testing"
	"time"
)

// TestTaskStuckFilter —— `--stuck` 的单一真源：只留 stall 非空的件。
//
// 口径来自 `stall` 派生列（由 heartbeat_at 现算），✗ 不另立阈值：
// 两个阈值 = 两真源，CLI 与界面迟早各说各话。
func TestTaskStuckFilter(t *testing.T) {
	now := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	rows := []map[string]string{
		{"id": "a", "status": "running", "_updated": now.Add(-40 * time.Minute).Format(time.RFC3339)},
		{"id": "b", "status": "paused", "_updated": now.Add(-42 * time.Minute).Format(time.RFC3339)},
		{"id": "c", "status": "queued", "_updated": now.Add(-16 * time.Minute).Format(time.RFC3339)},
		{"id": "d", "status": "done", "_updated": now.Add(-90 * time.Minute).Format(time.RFC3339)},
		{"id": "e", "status": "queued", "_updated": now.Add(-2 * time.Minute).Format(time.RFC3339)},
	}
	got := taskStuckFilter(rows, now)
	if len(got) != 2 {
		t.Fatalf("应留 2 条卡住件（paused 42m / queued 16m），实得 %d：%v", len(got), got)
	}
	if got[0]["id"] != "b" || got[1]["id"] != "c" {
		t.Fatalf("卡住件识别错：%v", got)
	}
}

// TestTaskStuckFilterEmpty —— 负控：没有卡住件 ⇒ 空集（不是 nil 假值、不 panic）。
func TestTaskStuckFilterEmpty(t *testing.T) {
	now := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	got := taskStuckFilter([]map[string]string{{"id": "x", "status": "queued", "_updated": now.Format(time.RFC3339)}}, now)
	if len(got) != 0 {
		t.Fatalf("无卡住件应得空集，实得 %v", got)
	}
}
