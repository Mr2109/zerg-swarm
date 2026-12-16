package api

import (
	"container/heap"
	"testing"
)

// 用例 ①：waiting_retry 任务经 task retry 后应回到 queue，且 status=queued
func TestTaskRetry_WaitingRetry_ReturnsQueue(t *testing.T) {
	s := newTaskExitTestScheduler(t, 0)

	s.mu.Lock()
	s.history["task-wr"] = &Task{ID: "task-wr", Description: "run", Priority: PriorityExternal, Status: StatusWaitingRetry}
	s.mu.Unlock()

	if err := s.RetryTask("task-wr"); err != nil {
		t.Fatalf("waiting_retry 任务应能回队，实际 err=%v", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, inQueue := taskExitQueueIndex(s.queue, "task-wr"); !inQueue {
		t.Fatalf("task-wr 应已在 queue 中")
	}
	if s.history["task-wr"] != nil {
		t.Fatalf("task-wr 应从 history 摘除")
	}

	// 找到 queue 里的任务，确认状态
	for _, tsk := range s.queue {
		if tsk.ID == "task-wr" {
			if tsk.Status != StatusQueued {
				t.Fatalf("task-wr 应 status=queued，实际 %q", tsk.Status)
			}
			if tsk.RetryCount != 0 {
				t.Fatalf("task-wr 应 RetryCount=0，实际 %d", tsk.RetryCount)
			}
			if tsk.FailReason != "" {
				t.Fatalf("task-wr 应 FailReason 清空，实际 %q", tsk.FailReason)
			}
			return
		}
	}
	t.Fatalf("task-wr 未在 queue 中找到")
}

// 用例 ②：done 任务经 task retry 应被拒（退 2），状态不变
func TestTaskRetry_Done_Rejected(t *testing.T) {
	s := newTaskExitTestScheduler(t, 0)

	s.mu.Lock()
	s.history["task-done"] = &Task{ID: "task-done", Description: "run", Priority: PriorityExternal, Status: StatusDone}
	s.mu.Unlock()

	if err := s.RetryTask("task-done"); err == nil {
		t.Fatalf("done 任务应被拒（非终态可回队，done 是终态）")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.history["task-done"].Status != StatusDone {
		t.Fatalf("done 任务状态应保持 done，实际 %q", s.history["task-done"].Status)
	}
	if _, inQueue := taskExitQueueIndex(s.queue, "task-done"); inQueue {
		t.Fatalf("done 任务不应进入 queue")
	}
}

var _ = heap.Init
