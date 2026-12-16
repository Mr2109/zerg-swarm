package api

// task_done_history_test.go —— done 准入放宽（2026-12-09 拍板）的判据件：
// history 里的 paused 也可 done；cancelled 拒（不许用 done 洗白）；已 done 幂等。

import (
	"strings"
	"testing"
)

// doneEvidenceFor 造一份能过 ParseDoneEvidence 的三格证据（reading 含任务号 ⇒ 锚在）。
func doneEvidenceFor(t *testing.T, taskID string) *DoneEvidence {
	t.Helper()
	ev, err := ParseDoneEvidence(
		"cmd=zerg task ls --json · rc=0 · reading="+taskID+" 已 done",
		taskID, "", "", "")
	if err != nil {
		t.Fatalf("造证据失败：%v", err)
	}
	return ev
}

// 1) history 里的 paused ⇒ 可 done（2026-12-09 放宽口径），状态落 StatusDone。
func TestMarkTaskDoneAcceptsPausedInHistory(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	id := "task-done-hist-paused"
	s.history[id] = &Task{ID: id, Status: StatusPaused}

	outcome, err := s.MarkTaskDone(id, doneEvidenceFor(t, id))
	if err != nil {
		t.Fatalf("history paused 应可 done，实得 error：%v", err)
	}
	if outcome != "done" {
		t.Fatalf("应返回 done，实得 %q", outcome)
	}
	if s.history[id].Status != StatusDone {
		t.Fatalf("状态应落 StatusDone，实得 %q", s.history[id].Status)
	}
}

// 2) history 里的 cancelled ⇒ 拒，error 文案点名「洗白」，状态不得被改。
func TestMarkTaskDoneRejectsCancelledInHistory(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	id := "task-done-hist-cancelled"
	s.history[id] = &Task{ID: id, Status: StatusCancelled}

	outcome, err := s.MarkTaskDone(id, doneEvidenceFor(t, id))
	if err == nil {
		t.Fatal("history cancelled 应拒，却返回 nil error")
	}
	if outcome != "" {
		t.Fatalf("拒时 outcome 应为空，实得 %q", outcome)
	}
	if !strings.Contains(err.Error(), "洗白") {
		t.Fatalf("error 文案应含「洗白」，实得：%v", err)
	}
	if s.history[id].Status != StatusCancelled {
		t.Fatalf("拒后状态不得被改，实得 %q", s.history[id].Status)
	}
}

// 3) 幂等：paused ⇒ done 后再调一次 ⇒ ("already_done", nil)，不报错。
func TestMarkTaskDoneIdempotentAfterDone(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	id := "task-done-hist-idempotent"
	s.history[id] = &Task{ID: id, Status: StatusPaused}

	first, err := s.MarkTaskDone(id, doneEvidenceFor(t, id))
	if err != nil || first != "done" {
		t.Fatalf("首调应 done/nil，实得 (%q, %v)", first, err)
	}
	second, err := s.MarkTaskDone(id, doneEvidenceFor(t, id))
	if err != nil {
		t.Fatalf("幂等再调不该报错：%v", err)
	}
	if second != "already_done" {
		t.Fatalf("再调应返回 already_done，实得 %q", second)
	}
}
