package api

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestDefaultStepsPersisted —— D20 判据：兜底默认三步必须**落盘**，不能只在内存。
//
// 实测病灶：日志写「系统补默认三步」，而 `task steps <id>` 回答「没有步清单」——
// 因为补出来的步只活在内存里；重启后步进度同样对不上。
func TestDefaultStepsPersisted(t *testing.T) {
	s := newTestScheduler(t)
	task := &Task{ID: "task-default-steps-1", Description: "验证兜底步落盘", Priority: 50}
	task.applyStatus(StatusRunning, time.Now())
	s.running[task.ID] = task

	hadSteps := s.ensureDefaultStepsLocked(task)
	if hadSteps {
		t.Fatal("任务本来没有步，返回值应为 false")
	}
	if len(task.Steps) != 3 {
		t.Fatalf("应补出三步，实得 %d", len(task.Steps))
	}

	// 从盘上重读（这就是 CLI `task steps` 读的那份）
	b, rerr := os.ReadFile(tasksReadPath())
	if rerr != nil {
		t.Fatalf("读任务账失败：%v", rerr)
	}
	var saved persistedTasks
	if uerr := json.Unmarshal(b, &saved); uerr != nil {
		t.Fatalf("任务账不是合法 JSON：%v", uerr)
	}
	var found *Task
	if x := saved.Running[task.ID]; x != nil {
		found = x
	}
	for _, x := range saved.History {
		if x.ID == task.ID {
			found = x
		}
	}
	for _, x := range saved.Queue {
		if x.ID == task.ID {
			found = x
		}
	}
	if found == nil {
		t.Fatal("盘上没有这条任务")
	}
	if len(found.Steps) != 3 {
		t.Fatalf("盘上步数应为 3（否则 task steps 仍会说“没有步清单”），实得 %d", len(found.Steps))
	}
	// 三步形状：N 连续、do 非空
	for i, st := range found.Steps {
		if st.N != i+1 {
			t.Fatalf("第 %d 步 N 应为 %d，实得 %d", i+1, i+1, st.N)
		}
		if st.Do == "" {
			t.Fatalf("第 %d 步 do 为空（CLI 会显示空步）", i+1)
		}
	}
}
