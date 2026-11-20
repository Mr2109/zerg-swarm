package api

// deps_blocked_test.go —— depsBlocked（前置未 done ⇒ 不认领）回归锁。
//
// 事故形态：master_scheduler.go:904 调了 s.depsBlocked(task)，但该函数此前不存在 ⇒
// 编译不过。补上后回归语义：看 queue/running/waiting/history 四处；done 才放行。

import (
	"testing"
	"time"
)

func TestDepsBlockedNoDepsReturnsFalse(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	tk := &Task{ID: "task-no-dep", DependsOn: nil}
	if s.depsBlocked(tk) {
		t.Fatalf("无前置不应阻塞")
	}
}

func TestDepsBlockedMissingDepReturnsTrue(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	tk := &Task{ID: "task-missing", DependsOn: []string{"task-ghost"}}
	if !s.depsBlocked(tk) {
		t.Fatalf("前置不存在（=未 done）应阻塞")
	}
}

func TestDepsBlockedQueuedDepReturnsTrue(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	dep := &Task{ID: "dep-queued"}
	dep.applyStatus(StatusQueued, time.Now())
	pushTaskForTest(s, dep)

	tk := &Task{ID: "task-waits", DependsOn: []string{"dep-queued"}}
	if !s.depsBlocked(tk) {
		t.Fatalf("前置在 queue（未 done）应阻塞")
	}
}

func TestDepsBlockedRunningDepReturnsTrue(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	dep := &Task{ID: "dep-running"}
	dep.applyStatus(StatusRunning, time.Now())
	s.running[dep.ID] = dep

	tk := &Task{ID: "task-waits", DependsOn: []string{"dep-running"}}
	if !s.depsBlocked(tk) {
		t.Fatalf("前置在 running（未 done）应阻塞")
	}
}

func TestDepsBlockedWaitingDepReturnsTrue(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	dep := &Task{ID: "dep-waiting"}
	dep.applyStatus(StatusWaitingRetry, time.Now())
	s.waiting[dep.ID] = dep

	tk := &Task{ID: "task-waits", DependsOn: []string{"dep-waiting"}}
	if !s.depsBlocked(tk) {
		t.Fatalf("前置在 waiting（未 done）应阻塞")
	}
}

func TestDepsBlockedHistoryDoneDepReturnsFalse(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	dep := &Task{ID: "dep-done-in-hist"}
	dep.applyStatus(StatusDone, time.Now())
	s.history[dep.ID] = dep

	tk := &Task{ID: "task-ready", DependsOn: []string{"dep-done-in-hist"}}
	if s.depsBlocked(tk) {
		t.Fatalf("前置在 history 且 done 不该阻塞")
	}
}

func TestDepsBlockedAllDoneReturnsFalse(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	dep := &Task{ID: "dep-done"}
	dep.applyStatus(StatusDone, time.Now())
	s.history[dep.ID] = dep

	tk := &Task{ID: "task-ready2", DependsOn: []string{"dep-done"}}
	if s.depsBlocked(tk) {
		t.Fatalf("前置已 done 不该阻塞")
	}
}

// 派发时：前置已 done 的件正常派发（不阻塞、不进 queue）。
func TestDispatchAllowsWhenDepsDone(t *testing.T) {
	s := NewMasterScheduler("echo", 4)
	done := &Task{ID: "dep-done-dispatch"}
	done.applyStatus(StatusDone, time.Now())
	s.history[done.ID] = done

	ready := &Task{ID: "task-ready-dispatch", Description: "前置已就绪", Priority: 900, DependsOn: []string{"dep-done-dispatch"}}
	ready.applyStatus(StatusQueued, time.Now())
	pushTaskForTest(s, ready)

	pending := s.dispatchDecideLocked()
	if len(pending) == 0 {
		t.Fatalf("前置已 done 应正常派发")
	}
	if s.queue.Len() != 0 {
		t.Fatalf("已派发件不该留在队列，实得 %d", s.queue.Len())
	}
}
