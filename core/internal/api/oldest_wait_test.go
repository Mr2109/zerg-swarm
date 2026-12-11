package api

// oldest_wait_test.go —— 判据16「孤岛有界」的牙：SchedState 必须给出**按模型**的最老等待秒数。
//
// 钉三件事：
//  1) 同模型多条 ⇒ 取最早 CreatedAt（不是最新，也不求和）；
//  2) paused 不参与（与 QueueByModel 同口径 —— 暂停的排队不该触发孤岛告警）；
//  3) CreatedAt 零值的老件不参与（不拿 0 冒充「等了很久」）。

import (
	"testing"
	"time"
)

func TestSchedState_OldestWaitByModel(t *testing.T) {
	now := time.Now()
	s := &MasterScheduler{queue: TaskQueue{
		{ID: "a", Model: "m1", Status: StatusQueued, CreatedAt: now.Add(-200 * time.Second)},
		{ID: "b", Model: "m1", Status: StatusQueued, CreatedAt: now.Add(-50 * time.Second)},
		{ID: "c", Model: "m2", Status: StatusQueued, CreatedAt: now.Add(-30 * time.Second)},
		{ID: "d", Model: "m2", Status: "paused", CreatedAt: now.Add(-900 * time.Second)},
		{ID: "e", Model: "m3", Status: StatusQueued}, // 零值时间戳
	}}
	st := s.SchedState()

	if got := st.QueueByModel["m1"]; got != 2 {
		t.Fatalf("QueueByModel[m1] 应为 2，实得 %d", got)
	}
	w1, ok := st.OldestWaitByModel["m1"]
	if !ok || w1 < 195 || w1 > 260 {
		t.Fatalf("m1 最老等待应≈200s（195..260），实得 %d（存在=%v）", w1, ok)
	}
	w2, ok := st.OldestWaitByModel["m2"]
	if !ok || w2 < 25 || w2 > 90 {
		t.Fatalf("m2 最老等待应≈30s（paused 那条 900s 不许算进来），实得 %d（存在=%v）", w2, ok)
	}
	if w3, ok := st.OldestWaitByModel["m3"]; ok {
		t.Fatalf("零值 CreatedAt 不许产出最老等待，实得 %d", w3)
	}
}
