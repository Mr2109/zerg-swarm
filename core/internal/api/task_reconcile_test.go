package api

// task_reconcile_test.go —— 对账收回不许再造垃圾任务（缺口 2026-11-21）。
//
// 病：收回件把「报告首行」当描述（实测 74 条形如「（对账收回 · 原报告首行）已收口。」），
// 而且直接入队 ⇒ 跑完又建目录 ⇒ 越收越多。
// 本用例钉死两条：① 描述是固定可读文案（含任务 id），不含报告首行；② 状态是 paused，不是 queued。

import (
	"encoding/json"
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

// TestReconcileSkipsResetBackupDirs —— `task reset` 留档目录不许被当成孤儿任务。
//
// 病（2026-11-21 实测）：reset 把旧目录改名成 `<id>.reset-<yyyymmdd-hhmmss>`，
// 对账器只看「task- 前缀 + 盘上有、账上无」⇒ 一次 reset 13 条就造出 3 条 paused 垃圾任务，
// 11-19 的 reset 目录同样被回收过（历史 cancelled 里也能看到）。留档目录不是任务。
func TestReconcileSkipsResetBackupDirs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestScheduler(t)

	root := taskWorkRoot()
	for _, name := range []string{"task-a.reset-20261121-152537", "task-b.reset-20261121-152536", "task-c.orphan"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatalf("建目录失败 %s: %v", name, err)
		}
	}
	if n := s.reconcileTaskDirsLocked(); n != 0 {
		t.Fatalf("留档目录不许回收，实得 %d 条", n)
	}
	for _, tk := range s.queue {
		if strings.Contains(tk.ID, ".reset-") || strings.HasSuffix(tk.ID, ".orphan") {
			t.Fatalf("留档/孤儿目录被造出任务：%s", tk.ID)
		}
	}
}

// TestReconcileAdoptsAccountRecordInsteadOfPlaceholder —— GAP-20261212-09 的判据。
//
// 病：对账器只看**内存**三表判「账上有没有」；重启早期内存未载入完 ⇒ 对盘上目录造占位
// （`slice_id=recovered` 且无 gap_id/步账），把真记录**覆盖**掉。
// 实测 task-1797079763188365000 的 `gap_id=GAP-20261212-06` 就是这样丢的。
// 现在：收回前先查持久化账，账上有就沿用原记录（字段一个不丢），只把状态压成 paused。
func TestReconcileAdoptsAccountRecordInsteadOfPlaceholder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	acct := filepath.Join(home, "zerg-tasks.json")
	old := tasksFile
	tasksFile = acct
	defer func() { tasksFile = old }()

	s := newTestScheduler(t)
	id := "task-recon-gap"
	if err := os.MkdirAll(filepath.Join(taskWorkRoot(), id), 0o755); err != nil {
		t.Fatalf("建任务目录失败: %v", err)
	}

	rec := &Task{
		ID:          id,
		Description: "真任务：改 core/internal/api/x.go",
		SliceID:     "slice-real",
		GapID:       "GAP-20261212-06",
		Steps:       []TaskStep{{Kind: "do", Text: "do"}},
	}
	b, _ := json.Marshal(persistedTasks{Queue: []*Task{rec}})
	if err := os.WriteFile(acct, b, 0o644); err != nil {
		t.Fatalf("写账失败: %v", err)
	}

	if n := s.reconcileTaskDirsLocked(); n != 1 {
		t.Fatalf("应收回 1 条，实得 %d", n)
	}
	var got *Task
	for _, tk := range s.queue {
		if tk.ID == id {
			got = tk
		}
	}
	if got == nil {
		t.Fatal("收回件必须进队列")
	}
	if got.SliceID == "recovered" {
		t.Fatal("账上有原记录时**不许**造占位覆盖它（这就是丢 gap_id 的那条路）")
	}
	if got.GapID != "GAP-20261212-06" {
		t.Fatalf("gap_id 必须原样保留，实得 %q", got.GapID)
	}
	if strings.Contains(got.Description, "对账收回") {
		t.Fatalf("不许把真描述换成收回文案，实得 %q", got.Description)
	}
	if got.Status != StatusPaused {
		t.Fatalf("收回件仍应 paused（不自动派发），实得 %q", got.Status)
	}
}
