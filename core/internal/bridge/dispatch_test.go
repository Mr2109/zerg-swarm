package bridge

// dispatch_test.go —— ② 重连不重跑（幂等证据）+ 「重发 vs 新的」可分辨。

import (
	"errors"
	"testing"
	"time"
)

// TestReconnectNeverRunsSameTaskTwice —— ② 断线 → 重连（子端说它还在 pending）
// ⇒ 该任务**不会被派发第二次**（幂等键 = 任务号）。
//
// 这是本单最贵的一条：重连路径若"顺手再派一次"，同一条任务就会执行两遍。
func TestReconnectNeverRunsSameTaskTwice(t *testing.T) {
	clk := newClock(t)
	b := New(Config{OfflineAfter: 30 * time.Second, Now: clk.Now, Sink: func(string) {}})

	b.Reg.Enqueue("task-777")
	if err := b.Reg.Dispatch("task-777", "edge-node", clk.Now()); err != nil {
		t.Fatalf("首次派发应放行：%v", err)
	}
	first, _ := b.Reg.Get("task-777")

	// 断线 30s（判离线），期间没有任何动作碰任务。
	b.Heartbeat("edge-node")
	clk.Advance(30 * time.Second)
	b.Sweep()

	// 重连：子端自报「我收下了，但还没起跑」。
	if _, err := b.Reconnect(Report{Machine: "edge-node", Pending: []string{"task-777"}}); err != nil {
		t.Fatalf("重连对齐出错：%v", err)
	}

	// 关键判据：重连之后仍不许派第二遍。
	err := b.Reg.Dispatch("task-777", "edge-node", clk.Now())
	if !errors.Is(err, ErrAlreadyDispatched) {
		t.Fatalf("重连后同任务号被再次派发（会执行两遍）：err=%v", err)
	}
	var dup *Duplicate
	if !errors.As(err, &dup) || dup.Attempts != 1 {
		t.Fatalf("重复派发的证据不完整：%+v", err)
	}
	after, _ := b.Reg.Get("task-777")
	if after.Attempts != first.Attempts || after.Generation != first.Generation {
		t.Fatalf("重连改了派发代次（幂等被破）：前 %+v 后 %+v", first, after)
	}
	if after.Status != StatusQueued {
		t.Fatalf("子端说 pending ⇒ 应是 queued，实得 %s", after.Status)
	}
	t.Logf("幂等证据：同一任务号第二次派发被拒 %v（attempts=%d generation=%d）",
		err, after.Attempts, after.Generation)
}

// TestClassifyTellsReplayFromNew —— 「重发」与「新的」可分辨（任务书原文要求）。
func TestClassifyTellsReplayFromNew(t *testing.T) {
	r := NewRegistry()
	if got := r.Classify("t1"); got != KindNew {
		t.Fatalf("没见过的号应是 new，实得 %s", got)
	}
	r.Enqueue("t1")
	r.Enqueue("t2")
	if err := r.Dispatch("t1", "edge-node", time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := r.Classify("t1"); got != KindReplay {
		t.Fatalf("派过的号应是 replay，实得 %s", got)
	}
	if got := r.Classify("t2"); got != KindNew {
		t.Fatalf("只是入了队、没派过的号仍是 new，实得 %s", got)
	}
	r.Finish("t1")
	if got := r.Classify("t1"); got != KindDone {
		t.Fatalf("终态号应是 done，实得 %s", got)
	}
}

// TestReleaseStartsExactlyOneNewGeneration —— 重试只有一条显式通道：
// 裁决方 Release ⇒ generation+1 ⇒ 子端凭代次分辨「新的」；重连路径不会走到这里。
func TestReleaseStartsExactlyOneNewGeneration(t *testing.T) {
	r := NewRegistry()
	r.Enqueue("t1")
	if err := r.Dispatch("t1", "edge-node", time.Now()); err != nil {
		t.Fatal(err)
	}
	gen, err := r.Release("t1")
	if err != nil {
		t.Fatalf("Release 应放行：%v", err)
	}
	if gen != 2 {
		t.Fatalf("放行后应是第 2 代，实得 %d", gen)
	}
	if err := r.Dispatch("t1", "edge-node", time.Now()); err != nil {
		t.Fatalf("放行后应能派一次：%v", err)
	}
	rec, _ := r.Get("t1")
	if rec.Generation != 2 || rec.Attempts != 2 {
		t.Fatalf("新一代的账不对：%+v", rec)
	}
	// 放行只有一次：再派仍被拒（"重跑"永远要过显式门）。
	if err := r.Dispatch("t1", "edge-node", time.Now()); !errors.Is(err, ErrAlreadyDispatched) {
		t.Fatalf("放行后第二次派发应被拒：%v", err)
	}
	if _, err := r.Release("没有这条"); !errors.Is(err, ErrUnknownTask) {
		t.Fatalf("未登记的任务 Release 应点名为 ErrUnknownTask：%v", err)
	}
}

// TestDispatchFailClosed —— 未登记 ⇒ 拒；终态 ⇒ 拒（都不静默建条目）。
func TestDispatchFailClosed(t *testing.T) {
	r := NewRegistry()
	if err := r.Dispatch("ghost", "edge-node", time.Now()); !errors.Is(err, ErrUnknownTask) {
		t.Fatalf("未登记应拒：%v", err)
	}
	if r.Len() != 0 {
		t.Fatalf("拒执不该留下条目：%d", r.Len())
	}

	r.Enqueue("t1")
	_ = r.Dispatch("t1", "edge-node", time.Now())
	r.Finish("t1")
	if err := r.Dispatch("t1", "edge-node", time.Now()); !errors.Is(err, ErrTaskDone) {
		t.Fatalf("终态应拒：%v", err)
	}
	// 已终态就不再是 "replay"（那会让子端把它当成待重发）。
	if got := r.Classify("t1"); got != KindDone {
		t.Fatalf("终态分类应为 done，实得 %s", got)
	}
}
