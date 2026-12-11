package api

import (
	"testing"
	"time"
)

// TestTaskAliveAtUsesStepHeartbeat —— P3：取任务级与步级心跳的最大值。
//
// 为什么必须这样：按步驱动时一步能跑十几分钟，而 reclaimStaleRunning 的阈值是 6 分钟。
// 只看任务级心跳 ⇒ 正在跑的长步被判死回收 ⇒ 半截步重跑（产物被覆盖）。
func TestTaskAliveAtUsesStepHeartbeat(t *testing.T) {
	old := time.Now().Add(-30 * time.Minute)
	fresh := time.Now().Add(-1 * time.Minute)

	// 任务级很旧、步级很新 ⇒ 应取步级（不被误杀）
	task := &Task{HeartbeatAt: &old, Steps: []TaskStep{
		{N: 1, HeartbeatAt: &old},
		{N: 2, HeartbeatAt: &fresh},
	}}
	got := taskAliveAt(task)
	if got == nil || !got.Equal(fresh) {
		t.Fatalf("应取最新的步心跳：got=%v", got)
	}

	// 都没有 ⇒ nil（调用方回落 ClaimedAt）
	if got := taskAliveAt(&Task{}); got != nil {
		t.Fatalf("无心跳应返回 nil：%v", got)
	}

	// 只有任务级 ⇒ 用它
	task2 := &Task{HeartbeatAt: &fresh}
	if got := taskAliveAt(task2); got == nil || !got.Equal(fresh) {
		t.Fatalf("只有任务级心跳时应返回它：%v", got)
	}
}
