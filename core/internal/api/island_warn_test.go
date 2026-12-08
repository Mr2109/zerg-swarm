package api

// island_warn_test.go —— 判据16「孤岛上限」的告警面（2026-12-08 Mr2109 拍：600s · 只告警不阻断）。
//
// 病：`OldestWaitByModel` 早就在算（`master_scheduler.go` 的 `SchedState`），但**没有消费方**
// ⇒ 判据16 的「上限」这一半等于没实现（同族病：`d.failed` 算了没人用）。本件钉两格：
//
//	① 超阈值 ⇒ `IslandWarn` 里点名该模型（格式含「最老等待 <N>s」）
//	② 未超阈值 ⇒ `IslandWarn` 为空（不许见谁都告警）
//
// ★ 不钉「阻断」：本判据按拍板**只告警**，派单行为一字不动。

import (
	"strings"
	"testing"
	"time"
)

func schedStateWithWait(t *testing.T, wait time.Duration) SchedState {
	t.Helper()
	isolateTaskRoot(t)
	isolateTasksFile(t)
	s := NewMasterScheduler("echo", 0) // 0 并发 ⇒ 只算状态、不真派活
	s.queue = []*Task{
		{
			ID:        "task-island-1",
			Status:    "queued",
			Model:     "demo-model",
			CreatedAt: time.Now().Add(-wait),
		},
	}
	return s.SchedState()
}

func TestIslandWarnFiresOverThreshold(t *testing.T) {
	st := schedStateWithWait(t, (islandWaitWarnSec+60)*time.Second)
	if len(st.IslandWarn) != 1 {
		t.Fatalf("超阈值必须点名一个模型，实得 %v", st.IslandWarn)
	}
	if !strings.Contains(st.IslandWarn[0], "demo-model") || !strings.Contains(st.IslandWarn[0], "最老等待") {
		t.Fatalf("告警行要点名模型与等待秒数，实得 %q", st.IslandWarn[0])
	}
	if got := st.OldestWaitByModel["demo-model"]; got <= islandWaitWarnSec {
		t.Fatalf("读数格也要照实给出（>%d），实得 %d", islandWaitWarnSec, got)
	}
}

// ★ 对抗复核反例（2026-12-08）：老任务被**重新入队** ⇒ CreatedAt 很老但 UpdatedAt 是刚刚 ⇒
// 不许按 CreatedAt 报「最老等待 N 百秒」（那是假孤岛）。
func TestIslandWarnIgnoresRequeuedOldTask(t *testing.T) {
	isolateTaskRoot(t)
	isolateTasksFile(t)
	s := NewMasterScheduler("echo", 0)
	s.queue = []*Task{
		{
			ID:        "task-requeued",
			Status:    "queued",
			Model:     "demo-model",
			CreatedAt: time.Now().Add(-(islandWaitWarnSec + 300) * time.Second), // 首次创建：很久以前
			UpdatedAt: time.Now().Add(-2 * time.Second),                         // 刚刚重新入队
		},
	}
	st := s.SchedState()
	if len(st.IslandWarn) != 0 {
		t.Fatalf("重新入队的老任务不许报孤岛（应按本次入队算），实得 %v", st.IslandWarn)
	}
}

func TestIslandWarnSilentUnderThreshold(t *testing.T) {
	st := schedStateWithWait(t, 5*time.Second)
	if len(st.IslandWarn) != 0 {
		t.Fatalf("未超阈值不许告警，实得 %v", st.IslandWarn)
	}
}
