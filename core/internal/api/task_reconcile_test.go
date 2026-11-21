package api

// task_reconcile_test.go —— 对账收回不许再造垃圾任务（缺口 2026-11-21）。
//
// 病：收回件把「报告首行」当描述（实测 74 条形如「（对账收回 · 原报告首行）已收口。」），
// 而且直接入队 ⇒ 跑完又建目录 ⇒ 越收越多。
// 本用例钉死两条：① 描述是固定可读文案（含任务 id），不含报告首行；② 状态是 paused，不是 queued。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReconcileRecoveredIsPausedNotQueued(t *testing.T) {
	// taskWorkRoot() 走 os.UserHomeDir()（老口径）⇒ 用 HOME 切到临时目录才隔离
	t.Setenv("HOME", t.TempDir())
	s := newTestScheduler(t)

	id := "task-recon-1"
	dir := filepath.Join(taskWorkRoot(), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建任务目录失败: %v", err)
	}
	// 报告首行故意写成「已收口。」——旧实现会把它抄进描述
	if err := os.WriteFile(filepath.Join(dir, chatTaskReportName),
		[]byte("已收口。\n\n正文很长……\n"), 0o644); err != nil {
		t.Fatalf("写报告失败: %v", err)
	}

	n := s.reconcileTaskDirsLocked()
	if n != 1 {
		t.Fatalf("应收回 1 条，实得 %d", n)
	}

	var got *Task
	for _, tk := range s.queue {
		if tk.ID == id {
			got = tk
		}
	}
	if got == nil {
		t.Fatal("收回件必须留在盘上账里（不许静默丢）")
	}
	if got.Status != StatusPaused {
		t.Fatalf("收回件应为 paused（不自动派发），实得 %q", got.Status)
	}
	if !strings.Contains(got.Description, "对账收回") || !strings.Contains(got.Description, id) {
		t.Fatalf("描述应点名「对账收回」+ 任务 id，实得 %q", got.Description)
	}
	if strings.Contains(got.Description, "已收口。") {
		t.Fatalf("描述**不许**再抄报告首行（就是这条造出 74 条垃圾），实得 %q", got.Description)
	}
	_ = time.Now
}
