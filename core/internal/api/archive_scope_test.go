package api

// archive_scope_test.go —— 归档口径（Mr2109 2026-11-17）：① 空归档返回 [] 不是 null；
// ② 只归档 done（失败/取消/人工审一律不归档）。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ① 空归档：entries 序列化必须是 []（前端按数组判，null 会报「响应缺少 entries 字段」）。
func TestArchiveEntriesEmptySliceNotNull(t *testing.T) {
	entries := []ArchiveEntry{}
	entries = append(entries, loadArchiveIndex()...)
	b, err := json.Marshal(entries)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	if string(b) != "[]" {
		t.Fatalf("空归档必须序列化成 []（实得 %s）—— null 会让 UI 报红字", b)
	}
}

// ② 状态读取：账里有 done / failed / 没有的 id，三种都要读对。
func TestTaskStatusFromState(t *testing.T) {
	dir := t.TempDir()
	old := tasksFile
	tasksFile = filepath.Join(dir, "zerg-tasks.json")
	t.Cleanup(func() { tasksFile = old })

	data := persistedTasks{
		SavedAt: time.Now(),
		History: map[string]*Task{
			"task-done":   {ID: "task-done", Status: StatusDone},
			"task-failed": {ID: "task-failed", Status: StatusFailed},
		},
		Queue:   []*Task{{ID: "task-queued", Status: StatusQueued}},
		Running: map[string]*Task{},
		Waiting: map[string]*Task{},
	}
	raw, _ := json.Marshal(data)
	if err := os.WriteFile(tasksFile, raw, 0o644); err != nil {
		t.Fatalf("写临时账失败: %v", err)
	}

	cases := map[string]string{
		"task-done":   StatusDone,
		"task-failed": StatusFailed,
		"task-queued": StatusQueued,
		"task-absent": "",
	}
	for id, want := range cases {
		if got := taskStatusFromState(id); got != want {
			t.Fatalf("%s: 期望 %q，实得 %q", id, want, got)
		}
	}
}
