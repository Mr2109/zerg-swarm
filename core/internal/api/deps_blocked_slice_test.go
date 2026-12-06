package api

import (
	"testing"
)

// TestDepsBlockedBySliceID —— GAP-20261205-12 两态判据。
//
// 病：`task submit --depends-on <片>` 的官方口径是**片号**，而 depsBlocked 原先只按任务 id
// 逐字比对 ⇒ 片号永远匹配不到任务 id ⇒ 依赖永远判「未就绪」，件被永久扣下
// （实测 task-1795020760894866000 依赖片 chat-empty-clean-v2，片内任务已 done 仍被扣）。
//
// 本用例钉四格：
//  ① 依赖=**片号**，片内任务已 done      ⇒ 不阻塞（新语义，原实现必红）
//  ② 依赖=**片号**，片内只有 cancelled    ⇒ 阻塞（片未完成）
//  ③ 依赖=**任务 id** 且该任务 done      ⇒ 不阻塞（旧语义零回归）
//  ④ 依赖既非任务 id 也非片号            ⇒ 阻塞（悬空依赖照旧挡住）
func TestDepsBlockedBySliceID(t *testing.T) {
	s := newTestScheduler(t)

	// 片内已完成的任务（history 里，done）
	doneTask := &Task{ID: "task-slice-done", SliceID: "slice-finished", Status: StatusDone}
	s.history[doneTask.ID] = doneTask

	// 片内只有取消件（history 里，cancelled）
	cancelledTask := &Task{ID: "task-slice-cancelled", SliceID: "slice-cancelled", Status: StatusCancelled}
	s.history[cancelledTask.ID] = cancelledTask

	// 按任务 id 依赖且 done（旧口径回归）
	idDone := &Task{ID: "task-id-done", Status: StatusDone}
	s.history[idDone.ID] = idDone

	cases := []struct {
		name string
		dep  string
		want bool // true = 被阻塞
	}{
		{"片号·片内已 done", "slice-finished", false},
		{"片号·片内仅 cancelled", "slice-cancelled", true},
		{"任务 id·已 done（旧口径回归）", "task-id-done", false},
		{"悬空依赖（既非 id 也非片号）", "no-such-slice", true},
	}

	for _, c := range cases {
		task := &Task{ID: "task-under-test", DependsOn: []string{c.dep}}
		if got := s.depsBlocked(task); got != c.want {
			t.Fatalf("%s：depsBlocked=%v，期望 %v（dep=%q）", c.name, got, c.want, c.dep)
		}
	}
}
