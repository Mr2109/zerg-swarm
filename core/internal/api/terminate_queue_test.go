package api

import (
	"container/heap"
	"testing"
	"time"
)

// GAP-20261213-02（2026-12-13 实测 T9）：terminate 必须**同批落终态** ——
// 原来只认 running ⇒ 排队中的件撤不掉；撤掉 running 那份时，队列副本照样被重新派发。
func TestTerminateRemovesFromQueue(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 4)

	q := &Task{ID: "task-queue-1", Status: StatusQueued, CreatedAt: time.Now()}
	s.mu.Lock()
	heap.Push(&s.queue, q)
	s.mu.Unlock()

	if err := s.TerminateTask("task-queue-1"); err != nil {
		t.Fatalf("排队中的任务应可撤下，实得错误：%v", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.queue {
		if x != nil && x.ID == "task-queue-1" {
			t.Fatal("撤下后队列里仍有该任务 ⇒ 会被重新派发（这正是 T9 的现象）")
		}
	}
	h, ok := s.history["task-queue-1"]
	if !ok {
		t.Fatal("撤下的任务应进历史（终态账）")
	}
	if !h.UserTerminated {
		t.Fatal("应标 UserTerminated，否则收口会把它当重启掐断再塞回队列")
	}
}

// 负控：running 与排队**同时**存在两份时，两处都要摘干净。
func TestTerminateRemovesBothCopies(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 4)
	r := &Task{ID: "task-dup-1", Status: StatusRunning}
	q := &Task{ID: "task-dup-1", Status: StatusQueued}

	s.mu.Lock()
	s.running["task-dup-1"] = r
	heap.Push(&s.queue, q)
	s.mu.Unlock()

	if err := s.TerminateTask("task-dup-1"); err != nil {
		t.Fatalf("应能撤下：%v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.running["task-dup-1"]; ok {
		t.Fatal("running 副本没删")
	}
	for _, x := range s.queue {
		if x != nil && x.ID == "task-dup-1" {
			t.Fatal("排队副本没删 ⇒ 会重新派发")
		}
	}
}
