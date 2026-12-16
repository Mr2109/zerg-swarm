package api

// stall_reclaim_test.go —— GAP-20261212-07 的判据：心跳在跳、工具静默 ⇒ 也要判 stall。
//
// 病（实测）：3 条 running 的 trace 静默 13~25 分钟，心跳照跳（重派/步心跳在刷）
// ⇒ 只判「心跳超 6 分钟」的老判据永远抓不到，任务就那么挂着一晚上。

import (
	"os"
	"testing"
	"time"
)

func TestReclaimByToolSilence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_TASK_STALL_S", "60") // 静默 60s 即判 stall（测试缩短）
	s := newTestScheduler(t)

	id := "task-stall-1"
	task := &Task{ID: id, Description: "僵尸任务"}
	now := time.Now()
	task.applyStatus(StatusRunning, now)
	task.HeartbeatAt = &now // 心跳是**新鲜**的 —— 这正是老判据抓不到的场景
	s.running[id] = task

	// trace 停在 20 分钟前
	p := TaskTracePath(id)
	if err := os.MkdirAll(filepathDir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"event":"tool","tool":"zerg"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-20 * time.Minute)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}

	s.reclaimStaleRunning()

	if _, still := s.running[id]; still {
		// 允许实现把它挪到 waiting 表；但状态必须是 paused（✗ 悄悄重派）
		t.Logf("running 表里还在（实现可能先落态后挪表）")
	}
	got := task
	if tk, ok := s.waiting[id]; ok && tk != nil {
		got = tk
	}
	if got.Status != StatusPaused {
		t.Fatalf("工具静默超阈值应落 paused，实得 %q", got.Status)
	}
}

func TestReclaimSkipsFreshTrace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_TASK_STALL_S", "600")
	s := newTestScheduler(t)

	id := "task-stall-2"
	task := &Task{ID: id, Description: "正常在跑"}
	now := time.Now()
	task.applyStatus(StatusRunning, now)
	task.HeartbeatAt = &now
	s.running[id] = task

	p := TaskTracePath(id)
	if err := os.MkdirAll(filepathDir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"event":"tool_start","tool":"zerg"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// mtime = 现在 ⇒ 刚动过，不该被收

	s.reclaimStaleRunning()

	if task.Status != StatusRunning {
		t.Fatalf("刚动过的任务不许被回收，实得 %q", task.Status)
	}
}

// filepathDir —— 只要目录（避免再引一个 import 别名）。
func filepathDir(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return "."
}
