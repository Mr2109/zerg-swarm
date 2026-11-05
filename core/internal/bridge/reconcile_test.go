package bridge

// reconcile_test.go —— ③ 子端上报 running=2 ⇒ 主控纠偏后不再重派；
// 以及「主控说在跑、子端两处都没有」那条**不许自动回队/标失败**的边界。

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// TestReconnectAdoptsRunningAndBlocksRedispatch —— ③ 子端上报 running=2：
// 主控认领这两条（纠偏=2），此后**不会再派发**它们。
func TestReconnectAdoptsRunningAndBlocksRedispatch(t *testing.T) {
	clk := newClock(t)
	sink := &logSink{}
	b := New(Config{OfflineAfter: 30 * time.Second, Now: clk.Now, Sink: sink.Add})

	// 主控侧：两条都还停在队列里（断线前一刻的旧视图）。
	b.Reg.Enqueue("slice-a")
	b.Reg.Enqueue("slice-b")

	b.Heartbeat("edge-node")
	clk.Advance(30 * time.Second)
	b.Sweep()

	al, err := b.Reconnect(Report{Machine: "edge-node", Running: []string{"slice-a", "slice-b"}})
	if err != nil {
		t.Fatalf("重连对齐出错：%v", err)
	}
	if al.Running != 2 || al.Corrected != 2 || len(al.Adopted) != 2 {
		t.Fatalf("纠偏结果不对：%+v", al)
	}
	if !sink.has("♻️ bridge 重连 edge-node 对齐：running=2 pending=0 纠偏=2") {
		t.Fatalf("重连日志行不对（格式是验收项）：%q", sink.All())
	}

	// 纠偏之后：两条都不是"可派"的了。
	for _, id := range []string{"slice-a", "slice-b"} {
		if err := b.Reg.Dispatch(id, "edge-node", clk.Now()); !errors.Is(err, ErrAlreadyDispatched) {
			t.Fatalf("%s 在纠偏后仍可被派发（会与在跑的那份并行执行）：%v", id, err)
		}
		if r, _ := b.Reg.Get(id); r.Status != StatusRunning {
			t.Fatalf("%s 应向 running 对齐，实得 %s", id, r.Status)
		}
	}
	if got := b.Mon.State("edge-node", clk.Now()); got != LinkOnline {
		t.Fatalf("上报即活着 ⇒ 应在线，实得 %s", got)
	}
}

// TestOrphanStaysRunningNotFailedNotRequeued —— 主控记 running、子端两处都没有：
// 只记 orphaned（待裁），**状态一字不动** —— 可能已经跑完，回队就是重复执行。
func TestOrphanStaysRunningNotFailedNotRequeued(t *testing.T) {
	clk := newClock(t)
	sink := &logSink{}
	b := New(Config{OfflineAfter: 30 * time.Second, Now: clk.Now, Sink: sink.Add})

	b.Reg.Enqueue("slice-x")
	if err := b.Reg.Dispatch("slice-x", "edge-node", clk.Now()); err != nil {
		t.Fatal(err)
	}
	b.Heartbeat("edge-node")
	clk.Advance(31 * time.Second)
	b.Sweep()

	al, err := b.Reconnect(Report{Machine: "edge-node"}) // 子端：running 空、pending 空
	if err != nil {
		t.Fatal(err)
	}
	if len(al.Orphaned) != 1 || al.Orphaned[0] != "slice-x" {
		t.Fatalf("应记一条 orphaned：%+v", al)
	}
	if al.Corrected != 0 {
		t.Fatalf("orphaned 不是纠偏（状态没动），corrected 应 0：%+v", al)
	}
	rec, _ := b.Reg.Get("slice-x")
	if rec.Status != StatusRunning {
		t.Fatalf("orphaned 的任务状态被擅自改了：%s（✗ 回队 = 重复执行；✗ failed = 离线当失败）", rec.Status)
	}
	if err := b.Reg.Dispatch("slice-x", "edge-node", clk.Now()); !errors.Is(err, ErrAlreadyDispatched) {
		t.Fatalf("orphaned 的任务仍可被派发（重跑风险）：%v", err)
	}
}

// TestPendingFromMasterSideIsDemotedNotFailed —— 主控记 running、子端说 pending ⇒
// 降回 queued（**不 failed**），且 corrected 计数如实。
func TestPendingFromMasterSideIsDemotedNotFailed(t *testing.T) {
	clk := newClock(t)
	b := New(Config{OfflineAfter: 30 * time.Second, Now: clk.Now, Sink: func(string) {}})

	b.Reg.Enqueue("slice-c")
	if err := b.Reg.Dispatch("slice-c", "edge-node", clk.Now()); err != nil {
		t.Fatal(err)
	}
	b.Heartbeat("edge-node")
	clk.Advance(30 * time.Second)
	b.Sweep()

	al, _ := b.Reconnect(Report{Machine: "edge-node", Pending: []string{"slice-c"}})
	if al.Corrected != 1 || len(al.Demoted) != 1 {
		t.Fatalf("应降级一条：%+v", al)
	}
	rec, _ := b.Reg.Get("slice-c")
	if rec.Status != StatusQueued {
		t.Fatalf("子端说没起跑 ⇒ 主控应降回 queued，实得 %s", rec.Status)
	}
	// 降级之后仍不许"自动"再派：幂等键还在。
	if err := b.Reg.Dispatch("slice-c", "edge-node", clk.Now()); !errors.Is(err, ErrAlreadyDispatched) {
		t.Fatalf("降级后自动再派应被拒（重连不重跑）：%v", err)
	}
	// 裁决方显式 Release 才是唯一的重试通道。
	if _, err := b.Reg.Release("slice-c"); err != nil {
		t.Fatalf("显式放行应可用：%v", err)
	}
	if err := b.Reg.Dispatch("slice-c", "edge-node", clk.Now()); err != nil {
		t.Fatalf("显式放行后应能再派一代：%v", err)
	}
}

// TestReconnectRequiresMachine —— 上报缺机器名 ⇒ 拒（✗ 猜机器）。
func TestReconnectRequiresMachine(t *testing.T) {
	b := New(Config{OfflineAfter: time.Second, Sink: func(string) {}})
	if _, err := b.Reconnect(Report{}); !errors.Is(err, ErrNoMachine) {
		t.Fatalf("缺 machine 应拒：%v", err)
	}
}

// TestRoutineReportIsNotLoggedAsReconnect —— 链路一直好着的例行上报不冒充"重连"。
func TestRoutineReportIsNotLoggedAsReconnect(t *testing.T) {
	clk := newClock(t)
	sink := &logSink{}
	b := New(Config{OfflineAfter: 30 * time.Second, Now: clk.Now, Sink: sink.Add})

	b.Heartbeat("edge-node")
	clk.Advance(5 * time.Second)
	if _, err := b.Reconnect(Report{Machine: "edge-node", Running: []string{"t1"}}); err != nil {
		t.Fatal(err)
	}
	for _, l := range sink.All() {
		if strings.HasPrefix(l, "♻️ bridge 重连") {
			t.Fatalf("没断线就写了重连行（运维日志会被假重连灌满）：%q", l)
		}
	}
}
