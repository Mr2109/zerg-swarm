package api

// backoff_gate_test.go —— 退避闸门（R2b）回归锁。
//
// 口径（Mr2109 2026-11-16）：attempt 1 ⇒ 1 分钟、2 ⇒ 5 分钟、≥3 ⇒ 15 分钟；
// 未到退避时刻的 retry 件**这轮不选**，且**留在队列、不改状态**（不是丢弃）。

import (
	"container/heap"
	"testing"
	"time"
)

func newRetryTask(id string, attempt int, since time.Duration) *Task {
	t := &Task{ID: id, Description: "失败待续", Attempt: attempt}
	t.applyStatus(StatusRetry, time.Now()) // 注意：applyStatus 会把 WaitingSince 清空
	ws := time.Now().Add(-since)
	t.WaitingSince = &ws
	return t
}

// attempt=1 且只过了 30 秒（< 1 分钟）⇒ 不选、不丢。
func TestRetryBackoffGateSkipsFresh(t *testing.T) {
	s := newTestScheduler(t)
	task := newRetryTask("task-b-fresh", 1, 30*time.Second)
	heap.Push(&s.queue, task)

	got, _ := s.prioPickLocked(time.Now())
	if got != nil {
		t.Fatalf("未到退避时刻的件不该被选中，实得 %q", got.ID)
	}
	if s.queue.Len() != 1 {
		t.Fatalf("被挡的件必须留在队列，实得 %d 条", s.queue.Len())
	}
	if task.Status != StatusRetry {
		t.Fatalf("被挡不该改状态，实得 %q", task.Status)
	}
}

// attempt=1 且已过 2 分钟（> 1 分钟）⇒ 可选。
func TestRetryBackoffGateAllowsExpired(t *testing.T) {
	s := newTestScheduler(t)
	task := newRetryTask("task-b-due", 1, 2*time.Minute)
	heap.Push(&s.queue, task)

	got, _ := s.prioPickLocked(time.Now())
	if got == nil {
		t.Fatalf("退避已到期应当可选中")
	}
	if got.ID != task.ID {
		t.Fatalf("选中的件不对：%q", got.ID)
	}
}

// attempt=2 时门槛是 5 分钟：3 分钟仍被挡。
func TestRetryBackoffGateAttempt2Uses5Min(t *testing.T) {
	s := newTestScheduler(t)
	task := newRetryTask("task-b-a2", 2, 3*time.Minute)
	heap.Push(&s.queue, task)

	got, _ := s.prioPickLocked(time.Now())
	if got != nil {
		t.Fatalf("attempt=2 未满 5 分钟不该被选中，实得 %q", got.ID)
	}
	if s.queue.Len() != 1 {
		t.Fatalf("件必须留在队列")
	}
}
