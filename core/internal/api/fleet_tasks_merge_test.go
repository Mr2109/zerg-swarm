package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

// ★ /api/fleet/tasks 并集（2026-11-22 · task-1795100955278893000）：
//
//	Store 只收「经 API 提交」的件；调度器从盘恢复并认领的件必须也出现在 UI 列表里
//	（实测：running 里两条，列表只有一条 ⇒ UI 只显示一路在跑）。
func TestTasksHandler_MergesSchedulerRestoredTasks(t *testing.T) {
	st := store.NewStore()
	created := st.CreateTask("m-api", "本机") // 经 API 提交的件（Store 里唯一来源）

	sched := &MasterScheduler{
		queue:   []*Task{{ID: "restored-q", Status: StatusQueued}},
		running: map[string]*Task{"restored-r": {ID: "restored-r", Status: StatusRunning}},
		history: map[string]*Task{"restored-h": {ID: "restored-h", Status: StatusDone}},
	}
	h := &Handlers{Store: st, Scheduler: sched}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/fleet/tasks", nil)
	h.TasksHandler(rec, req)

	var body struct {
		Tasks []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"tasks"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON: %v · %s", err, rec.Body.String())
	}
	ids := map[string]bool{}
	for _, tk := range body.Tasks {
		ids[tk.ID] = true
	}
	for _, want := range []string{created.ID, "restored-q", "restored-r", "restored-h"} {
		if !ids[want] {
			t.Fatalf("任务 %q 未出现在 UI 列表里（实得 %v）—— 「从盘恢复/认领的件」又被漏了", want, ids)
		}
	}
	if body.Count != len(body.Tasks) {
		t.Fatalf("count=%d 与 tasks 长度 %d 不一致", body.Count, len(body.Tasks))
	}
}
