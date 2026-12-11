package api

import (
	"container/heap"
	"testing"
)

// TestPushQueueLockedDedupes —— 入队唯一入口不许留同 id 重复副本。
//
// 事故（2026-11-21 实测）：全仓 41 处 `heap.Push(&s.queue, …)` 直接压、不查重。
// 任务被重派/放回/暂停恢复几次后，队列里同一 id 出现 2–4 份：
// `queue` 167 行只对应 58 个 id ⇒ 并发槽位、queued 计数、派发次数全部失真，
// 还出现「报 2/2 实际只跑 1 条」与同一任务被重复派发。
func TestPushQueueLockedDedupes(t *testing.T) {
	s := newTestScheduler(t)

	task := &Task{ID: "task-dup", Status: StatusQueued, Priority: 10}
	s.pushQueueLocked(task)
	s.pushQueueLocked(task)                                                      // 同指针再压
	s.pushQueueLocked(&Task{ID: "task-dup", Status: StatusQueued, Priority: 10}) // 同 id 不同副本

	if len(s.queue) != 1 {
		t.Fatalf("同一 id 只该留 1 行，实得 %d 行（重复副本会让槽位/计数全乱）", len(s.queue))
	}

	// 不同 id 照常共存
	s.pushQueueLocked(&Task{ID: "task-other", Status: StatusQueued, Priority: 20})
	if len(s.queue) != 2 {
		t.Fatalf("不同 id 应共存，实得 %d 行", len(s.queue))
	}

	// 去重后堆仍是合法堆（能正常弹出、两件都在）—— 这里不断言谁先，
	// 排序归 prioPickLocked 管，本用例只钉「不重复、不丢件」。
	got := map[string]bool{}
	got[heap.Pop(&s.queue).(*Task).ID] = true
	got[heap.Pop(&s.queue).(*Task).ID] = true
	if !got["task-dup"] || !got["task-other"] {
		t.Fatalf("两件都应能弹出，实得 %v", got)
	}
}
