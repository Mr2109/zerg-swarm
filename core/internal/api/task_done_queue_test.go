package api

// task_done_queue_test.go —— MarkTaskDone 队列分支判据件（补 V1Z 盲区）：
// 队列里非 queued/paused 状态 ⇒ 拒，error 文案含 "only queued/paused"。

import (
	"strings"
	"testing"
)

// 1) 队列里的 cancelled（不在 history）⇒ 拒，error 文案含 "only queued/paused"。
func TestMarkTaskDoneRejectsCancelledInQueue(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	id := "task-done-queue-cancelled"
	s.queue = append(s.queue, &Task{ID: id, Status: StatusCancelled}) // queue 是切片，不能按 id 索引

	outcome, err := s.MarkTaskDone(id, doneEvidenceFor(t, id))
	if err == nil {
		t.Fatal("queue cancelled 应拒，却返回 nil error")
	}
	if outcome != "" {
		t.Fatalf("拒时 outcome 应为空，实得 %q", outcome)
	}
	if !strings.Contains(err.Error(), "only queued/paused") {
		t.Fatalf("error 文案应含 only queued/paused，实得：%v", err)
	}
}

// 2) 队列里的 running ⇒ 拒，error 文案含 "only queued/paused"。
func TestMarkTaskDoneRejectsRunningInQueue(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	id := "task-done-queue-running"
	s.queue = append(s.queue, &Task{ID: id, Status: StatusRunning})

	outcome, err := s.MarkTaskDone(id, doneEvidenceFor(t, id))
	if err == nil {
		t.Fatal("queue running 应拒，却返回 nil error")
	}
	if outcome != "" {
		t.Fatalf("拒时 outcome 应为空，实得 %q", outcome)
	}
	if !strings.Contains(err.Error(), "only queued/paused") {
		t.Fatalf("error 文案应含 only queued/paused，实得：%v", err)
	}
}
