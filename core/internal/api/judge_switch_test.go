package api

import (
	"path/filepath"
	"testing"
)

// TestJudgeSwitchMatrix —— 判官闸的四种组合，行为必须可预期。
// off（默认）：不查账本，done 保持 done（存量行为逐字不变）。
// on + 无 pass 判决：不得 done。
// on + 有 pass 判决：落 done。
// on + 账本未装配（nil）：不阻断（避免未装配时全卡）。
func TestJudgeSwitchMatrix(t *testing.T) {
	newTask := func(id string) *Task {
		return &Task{ID: id, Steps: []TaskStep{{N: 1, Do: "x", Done: true}}}
	}

	t.Run("off_保持原行为", func(t *testing.T) {
		t.Setenv("ZERG_JUDGE", "off")
		s := newTestScheduler(t)
		s.JudgeLedger = newJudgeLedger(filepath.Join(t.TempDir(), "l.jsonl"))
		task := newTask("task-sw-off")
		s.running[task.ID] = task
		s.settleChatStatusLocked(task, "done")
		if task.Status != "done" {
			t.Fatalf("off 应保持 done，实得 %s", task.Status)
		}
	})

	t.Run("on_无判决不得done", func(t *testing.T) {
		t.Setenv("ZERG_JUDGE", "on")
		s := newTestScheduler(t)
		s.JudgeLedger = newJudgeLedger(filepath.Join(t.TempDir(), "l.jsonl"))
		task := newTask("task-sw-on-empty")
		s.running[task.ID] = task
		s.settleChatStatusLocked(task, "done")
		if task.Status == "done" {
			t.Fatalf("on 且无 pass 判决不得 done，实得 %s", task.Status)
		}
	})

	t.Run("on_有判决可done", func(t *testing.T) {
		t.Setenv("ZERG_JUDGE", "on")
		s := newTestScheduler(t)
		s.JudgeLedger = newJudgeLedger(filepath.Join(t.TempDir(), "l.jsonl"))
		task := newTask("task-sw-on-pass")
		a := Assertion{Kind: "task", TargetID: task.ID, ID: "a-1"}
		if _, err := s.JudgeLedger.RecordVerdict(Judge{ID: "j1"}, a, Verdict{Verdict: "pass"}); err != nil {
			t.Fatalf("写判决失败：%v", err)
		}
		s.running[task.ID] = task
		s.settleChatStatusLocked(task, "done")
		if task.Status != "done" {
			t.Fatalf("有 pass 判决应落 done，实得 %s", task.Status)
		}
	})

	t.Run("on_账本nil不阻断", func(t *testing.T) {
		t.Setenv("ZERG_JUDGE", "on")
		s := newTestScheduler(t)
		s.JudgeLedger = nil
		task := newTask("task-sw-on-nil")
		s.running[task.ID] = task
		s.settleChatStatusLocked(task, "done")
		if task.Status != "done" {
			t.Fatalf("账本未装配不该阻断，实得 %s", task.Status)
		}
	})
}

