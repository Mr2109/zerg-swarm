package api

// persist_path_snapshot_test.go —— 05-05（随机红）的决定性两态用例（2026-12-07）。
//
// 背景：`DeleteTask` 原用包级 `saveTasksLocked()` ⇒ 每次现读包级 `tasksFile`。
// 测试夹具一翻全局（别的用例 `tasksFile = ...`），删除任务的落盘就写到**夹具件**上 ——
// 与 25-06 同一根因（见 tasks_persist.go:146-151 注释），在 `-shuffle` 下表现为随机红。
//
// 本用例钉一件事：**实例构造期快照的路径才是唯一落盘口**。
// 构造时把包级指到 A，构造后改成 B（模拟其它用例翻全局），再删一条终结态任务：
//   · 修好后 ⇒ 写 A，B 不存在；
//   · 退回 `saveTasksLocked()` ⇒ 写 B，A 不变 ⇒ 本用例红（负控已实测）。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteTaskWritesSnapshotPathNotGlobal(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)

	aDir := t.TempDir()
	bDir := t.TempDir()
	aPath := filepath.Join(aDir, "zerg-tasks.json")
	bPath := filepath.Join(bDir, "zerg-tasks.json")

	old := tasksFile
	t.Cleanup(func() { tasksFile = old })

	// ① 构造期：包级指 A ⇒ 实例快照 persistPath = A
	tasksFile = aPath
	s := NewMasterScheduler("/bin/echo", 1)
	if s.persistPath != aPath {
		t.Fatalf("构造期快照应取 A（%s），实得 %q", aPath, s.persistPath)
	}

	// ② 构造后其它用例翻全局到 B（真实测试里的常态）
	tasksFile = bPath

	s.mu.Lock()
	s.history["p1"] = &Task{ID: "p1", Status: StatusDone}
	s.mu.Unlock()

	if err := s.DeleteTask("p1"); err != nil {
		t.Fatalf("终结态删除应成功：%v", err)
	}

	if _, err := os.Stat(aPath); err != nil {
		t.Fatalf("落盘应写进构造期快照路径 A（%s）：%v", aPath, err)
	}
	if _, err := os.Stat(bPath); err == nil {
		t.Fatalf("落盘写进了**构造后被改掉的**全局路径 B（%s）⇒ 测试间会互相写对方的夹具件（05-05 同类）", bPath)
	}
}
