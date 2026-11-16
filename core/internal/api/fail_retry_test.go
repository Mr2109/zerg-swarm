package api

// fail_retry_test.go —— 失败回队 / 三次转人工审（R2a + R3 的回归锁）。
//
// 纪律：本用例会触发 saveTasksLocked，必须把状态目录切到 t.TempDir()，
// 否则跑测试会把生产的 zerg-tasks.json 覆盖掉（真实事故风险，不是理论风险）。

import (
	"testing"
	"time"
)

func newTestScheduler(t *testing.T) *MasterScheduler {
	t.Helper()
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	s := NewMasterScheduler("echo", 2)
	// ★ 并发上限置 0：settleChatStatusLocked 末尾有 defer dispatchLocked()，
	// 否则刚回队的件会被立刻重新领走（status 变 running），断言就测不到 retry 本身。
	s.maxConcurrent = 0
	return s
}

// 第一次、第二次失败 ⇒ retry 且回队；第三次 ⇒ manual_review 且**必须入账**（能查到）。
func TestSettleFailedRetryThenManualReview(t *testing.T) {
	s := newTestScheduler(t)

	task := &Task{ID: "task-fail-1", Description: "必失败"}
	task.applyStatus(StatusRunning, time.Now())
	s.running[task.ID] = task

	s.settleChatStatusLocked(task, "failed")
	if task.Status != StatusRetry {
		t.Fatalf("第 1 次失败应置 retry，实得 %q", task.Status)
	}
	if s.queue.Len() != 1 {
		t.Fatalf("失败件必须回队，队列实得 %d", s.queue.Len())
	}
	if _, ok := s.running[task.ID]; ok {
		t.Fatalf("失败件必须离开 running")
	}

	// 第 2 次
	s.running[task.ID] = task
	s.settleChatStatusLocked(task, "failed")
	if task.Attempt != 2 || task.Status != StatusRetry {
		t.Fatalf("第 2 次失败应 attempt=2 且 retry，实得 attempt=%d status=%q", task.Attempt, task.Status)
	}

	// 第 3 次 ⇒ 人工审
	s.running[task.ID] = task
	s.settleChatStatusLocked(task, "failed")
	if task.Status != StatusManualReview {
		t.Fatalf("连续 3 次失败应转人工审，实得 %q", task.Status)
	}
	if _, ok := s.history[task.ID]; !ok {
		t.Fatalf("人工审件必须入账到 history —— 否则列表查不到 = 又丢一件")
	}
}
