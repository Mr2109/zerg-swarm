package api

import (
	"testing"
	"time"
)

// TestApplyStatusBlocksTerminated —— 已终止件不许被任何路径改回非终态。
//
// 实测事故（2026-12-13）：terminate 报成功，任务却在两分钟后重新出现在 queued 并被再次派发；
// 摘队、派发兜底、回队拒绝三处都堵上后**仍有第四条路**把状态写回 queued/paused。
// `applyStatus` 是改态唯一出口 ⇒ 在这里拦。
func TestApplyStatusBlocksTerminated(t *testing.T) {
	tk := &Task{ID: "task-test-terminated"}
	tk.UserTerminated = true

	tk.applyStatus(StatusFailed, time.Now())
	if tk.Status != StatusFailed {
		t.Fatalf("终止应落 failed，实得 %q", tk.Status)
	}

	for _, want := range []string{StatusQueued, StatusRunning, StatusPaused, StatusWaitingRetry, StatusRetry} {
		tk.applyStatus(want, time.Now())
		if tk.Status != StatusFailed {
			t.Fatalf("已终止件被改回 %q（应仍为 failed）", tk.Status)
		}
	}
}

// TestApplyStatusAllowsNormalTransition —— 负控：未终止的件照常改态（别把闸做过头）。
func TestApplyStatusAllowsNormalTransition(t *testing.T) {
	tk := &Task{ID: "task-test-normal"}
	tk.applyStatus(StatusQueued, time.Now())
	if tk.Status != StatusQueued {
		t.Fatalf("普通件应可改 queued，实得 %q", tk.Status)
	}
	tk.applyStatus(StatusRunning, time.Now())
	if tk.Status != StatusRunning {
		t.Fatalf("普通件应可改 running，实得 %q", tk.Status)
	}
}
