package api

// island_cap_test.go —— 判据16「孤岛上限」的**硬线**（2026-12-09 Mr2109 拍：N=3）。
//
// 告警面由 island_warn_test.go 钉着（只报告）；本件钉**阻断面**：
// 排队超 600s 的件（孤岛）累计到 3 ⇒ 本轮一件都不派；只有 2 件 ⇒ 照常派。
// ★ 语义边界：只**停派**，不清理 —— 清孤岛可能是长任务，必须人判。

import (
	"testing"
	"time"
)

func islandSched(t *testing.T, n int, wait time.Duration) *MasterScheduler {
	t.Helper()
	isolateTaskRoot(t)
	isolateTasksFile(t)
	s := NewMasterScheduler("echo", 4)
	for i := 0; i < n; i++ {
		s.queue = append(s.queue, &Task{
			ID:        "task-island-" + string(rune('a'+i)),
			Status:    "queued",
			Model:     "demo-model",
			CreatedAt: time.Now().Add(-wait),
		})
	}
	return s
}

func TestDispatchBlockedWhenIslandsReachLimit(t *testing.T) {
	// ★ 2026-12-13：孤岛上限制改为**只告警 + 限流**（原 return nil 把任何积压变成死锁）
	//   ⇒ 达上限仍要派单（不再一件都不派）。
	s := islandSched(t, IslandLimit, (islandWaitWarnSec+60)*time.Second)
	if got := s.dispatchDecideLocked(); len(got) == 0 {
		t.Fatalf("孤岛达上限 %d 时改为只告警限流，仍应派单，实得 0 件", IslandLimit)
	}
}

func TestDispatchAllowedBelowLimit(t *testing.T) {
	s := islandSched(t, IslandLimit-1, (islandWaitWarnSec+60)*time.Second)
	if got := s.dispatchDecideLocked(); len(got) == 0 {
		t.Fatalf("孤岛 %d 件（未达上限 %d）时应照常派单，实得 0 件", IslandLimit-1, IslandLimit)
	}
}

// 未超阈值的排队**不算孤岛**（阈值是真阈值，不是「有排队就停」）。
func TestDispatchAllowedWhenJustQueued(t *testing.T) {
	s := islandSched(t, IslandLimit+2, 5*time.Second)
	if got := s.dispatchDecideLocked(); len(got) == 0 {
		t.Fatal("刚入队的件不是孤岛，不得因此停派")
	}
}
