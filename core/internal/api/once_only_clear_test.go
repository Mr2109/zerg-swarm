package api

import (
	"container/heap"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
)

// TestOnceOnlyAutoClearsWhenAllGone —— D19 判据①：
// 名单成员一条都不在队列 ⇒ 自动清空并告警，本轮照常派发（✗ 不许空转到死）。
//
// 实测病灶：once_only 名单持久化在 zerg-sched.json，名单里那条任务早不在队列，
// prioPickLocked 返回 (nil, "score") ⇒ dispatchDecideLocked 直接 break，
// 队列 165 条从 13:17 静默停摆到 19:00（日志零输出）。
func TestOnceOnlyAutoClearsWhenAllGone(t *testing.T) {
	s := newTestScheduler(t)
	task := &Task{ID: "task-alive-1", Description: "在队列里的任务", Priority: 50}
	task.applyStatus(StatusQueued, time.Now())
	heap.Push(&s.queue, task)

	// 名单里只有一条早就不在队列的 id
	s.onceOnly = map[string]bool{"task-already-gone": true}

	got, reason := s.prioPickLocked(time.Now())
	if got == nil {
		t.Fatalf("名单全部失效时应自动清空并照常派发，实得 nil（原因=%q）——就是那次停摆 6 小时", reason)
	}
	if got.ID != task.ID {
		t.Fatalf("应挑到队列里那条任务，实得 %q", got.ID)
	}
	if len(s.onceOnly) != 0 {
		t.Fatalf("失效名单应被清空，实得 %d 条", len(s.onceOnly))
	}
}

// TestOnceOnlyEmptyReasonIsHonest —— D19 判据②：
// 名单还在、成员也在队列，但一个都不满足候选条件 ⇒ 原因必须是 once_only_empty，✗ 不许写 score。
func TestOnceOnlyEmptyReasonIsHonest(t *testing.T) {
	s := newTestScheduler(t)
	task := &Task{ID: "task-blocked-1", Description: "被切片上限挡住", Priority: 50, SliceID: "被挡的片"}
	task.applyStatus(StatusQueued, time.Now())
	heap.Push(&s.queue, task)

	s.onceOnly = map[string]bool{"task-blocked-1": true}
	// 同片已有一件在跑 + 片上限定 1 ⇒ 候选集合为空，但名单成员**仍在队列**
	busyOne := &Task{ID: "task-busy-1", SliceID: "被挡的片"}
	busyOne.applyStatus(StatusRunning, time.Now())
	s.running[busyOne.ID] = busyOne
	s.sliceCapN = 1

	got, reason := s.prioPickLocked(time.Now())
	if got != nil {
		t.Fatalf("应当挑不出人，实得 %q", got.ID)
	}
	if reason == prioqueue.ReasonScore {
		t.Fatal("名单失效/候选为空时原因不许再写 score（这就是那次停摆查不出原因的根因）")
	}
	if reason != prioqueue.ReasonOnceOnlyEmpty {
		t.Fatalf("原因应为 %q，实得 %q", prioqueue.ReasonOnceOnlyEmpty, reason)
	}
	if len(s.onceOnly) != 1 {
		t.Fatal("名单成员还在队列 ⇒ 不许清空名单")
	}
}
