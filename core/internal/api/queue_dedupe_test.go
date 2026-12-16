package api

import (
	"container/heap"
	"testing"
)

// TestDedupeQueueLockedKeepsFurthestStatus —— 加载期去重：同 id 只留状态最靠后的一份。
//
// 事故（2026-11-21 实测）：历史文件里同一任务攒了 2–4 份副本（`queue` 160 行 / 56 个 id）。
// 入队侧改成 pushQueueLocked 只能防「新增」，存量必须加载期清一次，否则槽位与 queued 计数
// 会一直失真（表现为「报 2/2 实际只跑 1 条」）。
func TestDedupeQueueLockedKeepsFurthestStatus(t *testing.T) {
	s := newTestScheduler(t)
	s.queue = s.queue[:0]

	// 同一 id 三份：queued / paused / done —— 应留 done
	s.queue = append(s.queue,
		&Task{ID: "task-a", Status: StatusQueued, Notes: []string{"第一次"}},
		&Task{ID: "task-a", Status: StatusPaused, Notes: []string{"第二次"}},
		&Task{ID: "task-a", Status: StatusDone, Notes: []string{"第三次"}},
		&Task{ID: "task-b", Status: StatusQueued},
		&Task{ID: "task-b", Status: StatusQueued},
	)
	heap.Init(&s.queue)

	s.dedupeQueueLocked()

	if len(s.queue) != 2 {
		t.Fatalf("去重后应剩 2 条（task-a/task-b），实得 %d", len(s.queue))
	}
	byID := map[string]*Task{}
	for _, x := range s.queue {
		byID[x.ID] = x
	}
	if byID["task-a"] == nil || byID["task-a"].Status != StatusDone {
		t.Fatalf("task-a 应保留 done（状态最靠后），实得 %+v", byID["task-a"])
	}
	// notes 合并：三份的说明都不许丢
	joined := ""
	for _, n := range byID["task-a"].Notes {
		joined += n + "|"
	}
	for _, want := range []string{"第一次", "第二次", "第三次"} {
		found := false
		for _, n := range byID["task-a"].Notes {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("notes 丢了 %q（合并后：%s）", want, joined)
		}
	}
}
