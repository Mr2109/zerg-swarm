package api

import (
	"context"
	"testing"
	"time"
)

// TestAbortTaskProcessCancelsContext —— P0-12：terminate 必须能通过上下文取消
// 把执行体带走（os/exec 在 ctx 取消时自动 Kill），而不是只 kill 一个 pid。
func TestAbortTaskProcessCancelsContext(t *testing.T) {
	s := &MasterScheduler{}
	const tid = "task-test-p012"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	taskProcCancel.Store(tid, context.CancelFunc(cancel))
	defer taskProcCancel.Delete(tid)

	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(done)
	}()

	if !s.abortTaskProcess(tid) {
		t.Fatal("abortTaskProcess 未命中已登记的取消器")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("上下文未被取消（执行体会继续跑）")
	}
	if ctx.Err() != context.Canceled {
		t.Fatalf("ctx.Err() = %v，期望 context.Canceled", ctx.Err())
	}
}

// TestAbortTaskProcessUnknownTask —— 没登记过的任务不该 panic，返回 false。
func TestAbortTaskProcessUnknownTask(t *testing.T) {
	s := &MasterScheduler{}
	if s.abortTaskProcess("task-not-registered") {
		t.Fatal("未登记任务却报取消成功")
	}
}
