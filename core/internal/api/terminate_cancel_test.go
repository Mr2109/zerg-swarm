package api

import (
	"context"
	"strings"
	"testing"
)

// TestTerminateCancelsChatTurn —— 90 号判据：终止任务必须**真的断执行体**。
//
// 实测病灶：19:50 起执行体，19:52 terminate，19:57 该会话还在出第 70 条消息
// ⇒ 只改账不断体，引擎与写盘继续跑，纯损失。
func TestTerminateCancelsChatTurn(t *testing.T) {
	s := newTestScheduler(t)
	task := &Task{ID: "task-cancel-1", Status: "running"}
	s.running[task.ID] = task

	// 模拟执行体：登记一个会关信号的 cancel
	fired := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	taskChatCancel.Store(task.ID, context.CancelFunc(func() {
		close(fired)
		cancel()
	}))
	defer taskChatCancel.Delete(task.ID)

	if err := s.TerminateTask(task.ID); err != nil {
		t.Fatalf("终止失败：%v", err)
	}

	select {
	case <-fired:
		// 好：cancel 真被调用
	default:
		t.Fatal("终止任务后执行体的 cancel **没被调用** ⇒ 就是「账上停了、机器还在跑」")
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatal("执行体 context 未取消")
	}

	if task.Status != "failed" {
		t.Fatalf("终止后状态应为 failed，实得 %q", task.Status)
	}
	if !task.UserTerminated {
		t.Fatal("终止必须标 UserTerminated —— 否则收口会把它当「重启掐断」再塞回队列")
	}
	if _, ok := s.running[task.ID]; ok {
		t.Fatal("终止后必须移出 running（否则槽位被永久占住）")
	}
}

// TestUserTerminatedNotRequeued —— 90 号第二半：用户终止的任务**不许**被收口逻辑归队。
//
// 归队判据原本只看 InterruptedByShutdown；ctx cancel 一发生，执行体就会把这个标志置真，
// 于是一条被人掐掉的任务自己爬回队列重跑（今晚 terminate 过的任务反复复活就是这个形状）。
func TestUserTerminatedNotRequeued(t *testing.T) {
	s := newTestScheduler(t)
	task := &Task{ID: "task-cancel-2", Status: "running"}
	task.InterruptedByShutdown = true
	task.UserTerminated = true
	s.running[task.ID] = task

	s.settleChatStatusLocked(task, "failed")

	if task.Status == "queued" {
		t.Fatal("用户终止的任务被归队了 —— 人不让跑，它就别跑")
	}
	if !strings.Contains(strings.Join(task.Notes, " "), "") && task.Status == "" {
		t.Fatal("状态空")
	}
}
