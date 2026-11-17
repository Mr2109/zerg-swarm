package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestAppendTaskRun_Append2Runs 最小用例: appendTaskRun 两次后，文件应有 2 行，每行可 json 解析，task_id 对得上。
func TestAppendTaskRun_Append2Runs(t *testing.T) {
	// 隔离 tasksFile：appendTaskRun 写「任务账同目录下的 zerg-runs.jsonl」。
	isolateTasksFile(t)

	task := &Task{ID: "run-a", SliceID: "slice-1", Attempt: 2}
	appendTaskRun(task, "done", "delivered", true, true, 12)
	appendTaskRun(task, "retry", "round_timeout", false, false, -1)

	p := filepath.Join(filepath.Dir(tasksWritePath()), "zerg-runs.jsonl")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读 zerg-runs.jsonl: %v", err)
	}
	lines := 0
	for _, l := range splitLines(raw) {
		if len(l) == 0 {
			continue
		}
		var rec struct {
			TaskID string `json:"task_id"`
		}
		if err := json.Unmarshal(l, &rec); err != nil {
			t.Fatalf("第 %d 行不可 json 解析: %v\n行内容: %s", lines+1, err, l)
		}
		lines++
		if rec.TaskID != task.ID {
			t.Fatalf("task_id 对不上——期望 %s，实得 %s", task.ID, rec.TaskID)
		}
	}
	if lines != 2 {
		t.Fatalf("应有 2 行，实得 %d", lines)
	}
	t.Logf("✅ appendTaskRun 追加两次 ⇒ 文件 2 行，每行可 json 解析，task_id 对得上")
}
