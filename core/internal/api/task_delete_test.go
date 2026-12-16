package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDeleteTaskTerminalArchived —— 终结态可删，且删前落到 task-archive-*.jsonl（D3 开档 · 2026-12-07）。
func TestDeleteTaskTerminalArchived(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	s := &MasterScheduler{
		running: map[string]*Task{},
		history: map[string]*Task{"t1": {ID: "t1", Status: StatusDone}},
		waiting: map[string]*Task{},
	}
	if err := s.DeleteTask("t1"); err != nil {
		t.Fatalf("终结态删除应成功：%v", err)
	}
	if _, ok := s.history["t1"]; ok {
		t.Fatal("历史里仍留着 t1")
	}
	m, _ := filepath.Glob(filepath.Join(dir, "task-archive-*.jsonl"))
	if len(m) == 0 {
		t.Fatal("没写归档件")
	}
	b, _ := os.ReadFile(m[0])
	if !strings.Contains(string(b), `"id":"t1"`) {
		t.Fatalf("归档内容里没有 t1：%s", string(b))
	}
}

// TestDeleteTaskRejectsNonTerminal —— 运行中/排队外的非终结态不许删（防误删在跑的活）。
func TestDeleteTaskRejectsNonTerminal(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	s := &MasterScheduler{
		running: map[string]*Task{},
		history: map[string]*Task{"t2": {ID: "t2", Status: StatusRunning}},
		waiting: map[string]*Task{},
	}
	if err := s.DeleteTask("t2"); err == nil {
		t.Fatal("非终结态不该删成功")
	}
	if _, ok := s.history["t2"]; !ok {
		t.Fatal("被拒后历史不该变")
	}
}
