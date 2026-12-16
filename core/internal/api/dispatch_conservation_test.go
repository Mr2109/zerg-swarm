package api

// dispatch_conservation_test.go —— 派发守恒（2026-11-16 实测丢 9 条后的回归锁）。
//
// 事故形态：prioPickLocked 已把件从队列弹出，dispatchDecideLocked 里因「会话槽位满」
// 直接 continue ⇒ 件既不在队列、也不在 running/history，**无痕消失**。
// 这两条用例把「弹出必须落地」钉死：要么派发、要么放回、要么入账。

import (
	"container/heap"
	"testing"
	"time"
)

// pushTaskForTest 按生产口径入队（heap 需要初始化，直接 append 会破堆序）。
func pushTaskForTest(s *MasterScheduler, t *Task) {
	heap.Push(&s.queue, t)
}

// 槽位满时必须放回队列，不许丢件。
func TestDispatchKeepsTaskWhenChatSlotFull(t *testing.T) {
	isolateTasksFile(t) // 真状态文件不许进用例（GAP：队列实得 2 条＝真机残留）

	isolateTaskRoot(t)

	s := NewMasterScheduler("echo", 4)
	// 会话槽位占满（默认上限 2）：两条带 session 的件已在外。
	s.chatInflight = 2
	task := &Task{ID: "task-slot-full", Description: "会话任务", Priority: 50, SessionID: "chat_x"}
	task.applyStatus(StatusQueued, time.Now())
	pushTaskForTest(s, task)

	pending := s.dispatchDecideLocked()

	if len(pending) != 0 {
		t.Fatalf("槽位满不该派发，实得 %d 条", len(pending))
	}
	if s.queue.Len() != 1 {
		t.Fatalf("件必须放回队列（不丢件），队列实得 %d 条", s.queue.Len())
	}
	if _, ok := s.running[task.ID]; ok {
		t.Fatalf("件不该进 running")
	}
	if _, ok := s.history[task.ID]; ok {
		t.Fatalf("件不该被当终态入账")
	}
}

// 队列里混进 cancelled 件时：弹出后必须进 history（入账），不许消失。
func TestDispatchRecordsCancelledTaskToHistory(t *testing.T) {
	isolateTasksFile(t) // 真状态文件不许进用例（GAP：队列实得 2 条＝真机残留）

	isolateTaskRoot(t)

	s := NewMasterScheduler("echo", 4)
	task := &Task{ID: "task-cancelled", Description: "已取消", Priority: 900}
	task.applyStatus(StatusQueued, time.Now())
	pushTaskForTest(s, task)
	task.applyStatus(StatusCancelled, time.Now())

	s.dispatchDecideLocked()

	if _, ok := s.history[task.ID]; !ok {
		t.Fatalf("cancelled 件必须入账到 history（否则无痕消失）")
	}
	if s.queue.Len() != 0 {
		t.Fatalf("cancelled 件不该留在队列，实得 %d", s.queue.Len())
	}
}

// 正常派发：件要么在 running，要么在队列，总数守恒。
func TestDispatchConservationNormal(t *testing.T) {
	isolateTasksFile(t) // 真状态文件不许进用例（GAP：队列实得 2 条＝真机残留）

	isolateTaskRoot(t)

	s := NewMasterScheduler("echo", 2)
	for i := 0; i < 5; i++ {
		tk := &Task{ID: "task-cons-" + string(rune('a'+i)), Description: "普通任务", Priority: TaskPriority(10 - i)}
		tk.applyStatus(StatusQueued, time.Now())
		pushTaskForTest(s, tk)
	}
	before := s.queue.Len()
	pending := s.dispatchDecideLocked()
	after := s.queue.Len()

	if len(pending) != 2 {
		t.Fatalf("并发上限 2 ⇒ 应派 2 条，实得 %d", len(pending))
	}
	if got := after + len(s.running); got != before {
		t.Fatalf("守恒破缺：派发前 %d，派发后 队列 %d + running %d = %d", before, after, len(s.running), got)
	}
}
