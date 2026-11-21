package api

import (
	"container/heap"
	"testing"
	"time"
)

// TestDispatchDepsBlockedNoBusyLoop —— 前置未就绪的件不许把调度循环卡死。
//
// 事故（2026-11-21 实测）：一条等 240h 的 cocoon 件 `task-1794382507794548000`
// 依赖片 `egg-v3-entry-keys`（未 done），评分因老化排第一。
// 旧实现在 depsBlocked 分支里 `heap.Push + continue` ⇒ 下一轮 prioPickLocked
// 又把同一件挑出来 ⇒ 死循环，日志刷出 **109,683 行**「前置未就绪」，
// 调度循环不放锁、8580 端口起不来，整个主控不可用。
//
// 本用例钉两件事：① 调用能在 2s 内返回（不循环）；② 被扣下的件**一字节不丢**，仍回到队列。
func TestDispatchDepsBlockedNoBusyLoop(t *testing.T) {
	s := newTestScheduler(t)

	blocked := &Task{
		ID:        "task-dep-blocked",
		Status:    StatusQueued,
		Priority:  1,
		DependsOn: []string{"never-done-slice"},
	}
	heap.Push(&s.queue, blocked)

	done := make(chan struct{})
	go func() {
		s.dispatchDecideLocked()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("dispatchDecideLocked 2s 未返回 —— 前置未就绪的死循环又回来了（旧实现会无限重选同一件）")
	}

	// 守恒：被扣下的件必须还在（不是被丢弃）
	found := false
	for _, x := range s.queue {
		if x.ID == blocked.ID {
			found = true
		}
	}
	if _, ok := s.history[blocked.ID]; ok {
		t.Fatalf("前置未就绪的件不许进 history（那是「已处理」的意思）")
	}
	if !found {
		t.Fatalf("前置未就绪的件从队列消失了 —— 扣下后必须原样还回（不丢件）")
	}
}
