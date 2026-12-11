package api

import (
	"path/filepath"
	"testing"
)

// TestJudgeGateIntegration —— 空账本 ⇒ settle 后不得落 done。
func TestJudgeGateIntegration(t *testing.T) {
	t.Setenv("ZERG_JUDGE", "on")
	s := newTestScheduler(t)
	s.JudgeLedger = newJudgeLedger(filepath.Join(t.TempDir(), "judge-ledger.jsonl"))
	task := &Task{ID: "task-judge-gate-1", Steps: []TaskStep{{N: 1, Do: "x", Done: true}}}
	s.running[task.ID] = task
	s.settleChatStatusLocked(task, "done")
	if task.Status == "done" {
		t.Fatalf("空账本不得落 done，实得 %s", task.Status)
	}
}

// TestJudgeGateNilLedgerPassthrough —— nil 账本 ⇒ 保持原行为。
func TestJudgeGateNilLedgerPassthrough(t *testing.T) {
	t.Setenv("ZERG_JUDGE", "on")
	s := newTestScheduler(t)
	s.JudgeLedger = nil
	task := &Task{ID: "task-judge-gate-2", Steps: []TaskStep{{N: 1, Do: "x", Done: true}}}
	s.running[task.ID] = task
	s.settleChatStatusLocked(task, "done")
	if task.Status != "done" {
		t.Fatalf("nil 账本应保持原行为，实得 %s", task.Status)
	}
}
