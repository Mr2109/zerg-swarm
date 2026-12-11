// reopen_task_test.go —— GAP-20261118-04 的判据（done 可改判）。
//
// 病：done 是吸收态（IsTerminal），retry/cancel 都不覆盖它；实测要改一条已 done 的任务
// （机器归属判错）没有任何出口 ⇒ 只能新建一条，历史断掉。
//
// 判据：
//  1. 无 why ⇒ 拒执（人签语义：谁推翻、凭什么）；
//  2. done + 有 why ⇒ 回 queued、进 queue、FailReason 记下理由；
//  3. 非 done（如 running）⇒ 拒执（改判只对终态 done 开）；
//  4. 不存在的 id ⇒ 报错（✗ 静默成功）。
package api

import (
	"strings"
	"testing"
)

func newReopenScheduler(status string) (*MasterScheduler, *Task) {
	t := &Task{ID: "task-reopen-1", Status: status, Attempt: 2, RetryCount: 3}
	s := &MasterScheduler{
		history: map[string]*Task{t.ID: t},
		queue:   TaskQueue{},
		running: map[string]*Task{},
		waiting: map[string]*Task{},
	}
	return s, t
}

func TestReopenTask(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())

	// ① 无 why
	s, _ := newReopenScheduler(StatusDone)
	if err := s.ReopenTask("task-reopen-1", "   "); err == nil {
		t.Fatal("① 无 why 必须拒执")
	}

	// ② done + why ⇒ queued 且进队
	s, task := newReopenScheduler(StatusDone)
	if err := s.ReopenTask(task.ID, "机器归属判错"); err != nil {
		t.Fatalf("② done 改判应成功：%v", err)
	}
	if task.Status != StatusQueued {
		t.Fatalf("② 改判后状态应为 queued，实得 %q", task.Status)
	}
	if len(s.queue) != 1 {
		t.Fatalf("② 应回队 1 条，实得 %d", len(s.queue))
	}
	if !strings.Contains(task.FailReason, "机器归属判错") {
		t.Fatalf("② 理由应落 FailReason，实得 %q", task.FailReason)
	}
	if task.Attempt != 0 || task.RetryCount != 0 {
		t.Fatalf("② 改判应重置尝试预算，实得 Attempt=%d RetryCount=%d", task.Attempt, task.RetryCount)
	}

	// ③ 非 done 拒执
	s3, _ := newReopenScheduler("running")
	if err := s3.ReopenTask("task-reopen-1", "随便"); err == nil {
		t.Fatal("③ 非 done 不许改判")
	}

	// ④ 不存在的 id
	s4, _ := newReopenScheduler(StatusDone)
	if err := s4.ReopenTask("task-nope", "理由"); err == nil {
		t.Fatal("④ 不存在的 id 必须报错")
	}
}
