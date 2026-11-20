package api

import (
	"container/heap"
	"testing"
	"time"
)

// move_to_top_test.go —— `task move --to top` 修复回归锁（GAP-20261118-01）。
//
// 根因：派发按 Priority 打分（prioqueue.Pick），`--to top` 原来只交换数组位置，
// 对实际认领顺序毫无作用。修复后：`--to top` 打 MoveToTopOnce 内存标记，
// prioPickLocked 本轮把该件高于一切优先级/时间排序先取，且只生效一次
// （认领离队即消失，回归常规排序）。标记 json:"-" 不落盘，不动四张表。

func TestTaskMoveToTop(t *testing.T) {
	s := NewMasterScheduler("", 0)

	now := time.Now()
	mk := func(id string, prio int) *Task {
		tk := &Task{ID: id, Priority: TaskPriority(prio)}
		tk.applyStatus(StatusQueued, now)
		return tk
	}
	a := mk("a", 10) // 最低优先级
	b := mk("b", 20)
	c := mk("c", 30) // 最高优先级

	s.mu.Lock()
	for _, x := range []*Task{a, b, c} {
		heap.Push(&s.queue, x)
	}
	s.mu.Unlock()

	// 把最低的那条 `--to top`。
	if err := s.MoveTask("a", "top"); err != nil {
		t.Fatalf("MoveTask top: %v", err)
	}

	// 第一次认领：必须真先取到被挪动的 a（显式挪动 > 优先级排序）。
	first, _ := s.prioPickLocked(time.Now())
	if first == nil || first.ID != "a" {
		t.Fatalf("第一次认领期望 a（--to top 优先），got %+v", first)
	}

	// 只生效一次：a 认领后离队。把它重新入队，下一次应恢复正常排序（c=30 先出）。
	s.mu.Lock()
	heap.Push(&s.queue, a)
	s.mu.Unlock()

	second, _ := s.prioPickLocked(time.Now())
	if second == nil || second.ID != "c" {
		t.Fatalf("只生效一次：第二次认领期望 c（优先级 30 常规排序），got %+v", second)
	}
}

