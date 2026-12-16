package api

// dangling_deps_test.go —— GAP-20261205-12 回归锁（2026-12-08）。
//
// 事故形态：`depsBlocked` 遇到「既不是任务 id、也不是片号」的依赖直接 `return true`，
// 队列就此永久卡死且无告警；提交侧也不拦。本件钉两件事：
//   ① danglingDepsLocked 能点名悬空项，且对「能解到的」不回假阳性
//   ② SubmitSlice 见到悬空依赖直接拒收（error 里点名）

import (
	"strings"
	"testing"
	"time"
)

func TestDanglingDepsNamesGhost(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	tk := &Task{ID: "task-dangling", DependsOn: []string{"ghost-slice"}}
	got := s.danglingDepsLocked(tk)
	if len(got) != 1 || got[0] != "ghost-slice" {
		t.Fatalf("应点名 ghost-slice，实得 %v", got)
	}
}

func TestDanglingDepsEmptyWhenResolvable(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	dep := &Task{ID: "dep-ok", SliceID: "S-OK"}
	dep.applyStatus(StatusQueued, time.Now())
	pushTaskForTest(s, dep)

	// 依赖写任务 id
	if got := s.danglingDepsLocked(&Task{ID: "t1", DependsOn: []string{"dep-ok"}}); len(got) != 0 {
		t.Fatalf("任务 id 可解 ⇒ 不应判悬空，实得 %v", got)
	}
	// 依赖写片号
	if got := s.danglingDepsLocked(&Task{ID: "t2", DependsOn: []string{"S-OK"}}); len(got) != 0 {
		t.Fatalf("片号可解 ⇒ 不应判悬空，实得 %v", got)
	}
}

func TestSubmitSliceRejectsDanglingDep(t *testing.T) {
	s := NewMasterScheduler("echo", 2)
	// 挂板闸在前：声明 depends_on 必须先给 slice_id（否则先撞「缺 slice_id」那条，测不到本闸）。
	tk := &Task{ID: "task-reject", SliceID: "S-REJECT", DependsOn: []string{"ghost-dep"},
		Acceptance: &[]string{"go build ./..."}}
	err := s.SubmitSlice(tk)
	if err == nil {
		t.Fatalf("带悬空依赖的提交应被拒收")
	}
	if !strings.Contains(err.Error(), "悬空依赖") || !strings.Contains(err.Error(), "ghost-dep") {
		t.Fatalf("拒收理由要点名悬空项，实得：%v", err)
	}
}
