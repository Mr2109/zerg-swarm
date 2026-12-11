package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

// 三条判据（task-1795100955278893000 · UI 缺口：从盘恢复/认领的任务必须出现在列表里）
//
// 病：`Store.GetTasks()` 只收「经 API 提交」的件；调度器从 `~/.zerg/state/zerg-tasks.json`
// 恢复并认领的件没有镜像进 Store ⇒ UI 只显示一半（实测 running 两条、列表一条）。

// TestTaskListCoversRunningFromDisk —— /api/tasks（UI 主用）必须带上「只存在于调度器里」的运行中任务。
func TestTaskListCoversRunningFromDisk(t *testing.T) {
	sched := &MasterScheduler{
		running: map[string]*Task{"disk-r": {ID: "disk-r", Status: StatusRunning, Model: "m-x"}},
	}
	h := &Handlers{Scheduler: sched}

	rec := httptest.NewRecorder()
	h.ListTasksHandler(rec, httptest.NewRequest("GET", "/api/tasks", nil))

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
	found := false
	for _, tk := range body.Tasks {
		if tk.ID == "disk-r" && tk.Status == StatusRunning {
			found = true
		}
	}
	if !found {
		t.Fatalf("/api/tasks 漏掉从盘恢复的运行中任务（实得 %+v）", body.Tasks)
	}
	if body.Count != len(body.Tasks) {
		t.Fatalf("count=%d 与 tasks 长度 %d 不一致", body.Count, len(body.Tasks))
	}
}

// TestTaskStoreMirrorOnRecover —— /api/fleet/tasks 把调度器三维并进 Store 视图（镜像面）。
func TestTaskStoreMirrorOnRecover(t *testing.T) {
	st := store.NewStore()
	created := st.CreateTask("m-api", "本机") // 只有它真的在 Store 里

	sched := &MasterScheduler{
		queue:   []*Task{{ID: "rec-q", Status: StatusQueued}},
		running: map[string]*Task{"rec-r": {ID: "rec-r", Status: StatusRunning}},
		history: map[string]*Task{"rec-h": {ID: "rec-h", Status: StatusDone}},
	}
	h := &Handlers{Store: st, Scheduler: sched}

	rec := httptest.NewRecorder()
	h.TasksHandler(rec, httptest.NewRequest("GET", "/api/fleet/tasks", nil))

	var body struct {
		Tasks []struct {
			ID string `json:"id"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	ids := map[string]bool{}
	for _, tk := range body.Tasks {
		ids[tk.ID] = true
	}
	for _, want := range []string{created.ID, "rec-q", "rec-r", "rec-h"} {
		if !ids[want] {
			t.Fatalf("任务 %q 未出现（实得 %v）—— 从盘恢复的件又漏了", want, ids)
		}
	}
}

// TestTaskListReconcilesAllBuckets —— 三桶（queue/running/history）全量并入且**同 ID 只出现一次**。
func TestTaskListReconcilesAllBuckets(t *testing.T) {
	sched := &MasterScheduler{
		queue:   []*Task{{ID: "dup", Status: StatusQueued}, {ID: "q2", Status: StatusQueued}},
		running: map[string]*Task{"dup": {ID: "dup", Status: StatusRunning}},
		history: map[string]*Task{"h1": {ID: "h1", Status: StatusDone}},
	}
	h := &Handlers{Scheduler: sched}

	rec := httptest.NewRecorder()
	h.ListTasksHandler(rec, httptest.NewRequest("GET", "/api/tasks", nil))

	var body struct {
		Tasks []struct {
			ID string `json:"id"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	seen := map[string]int{}
	for _, tk := range body.Tasks {
		seen[tk.ID]++
	}
	for _, want := range []string{"dup", "q2", "h1"} {
		if seen[want] == 0 {
			t.Fatalf("三桶并集漏了 %q（实得 %v）", want, seen)
		}
	}
	if seen["dup"] != 1 {
		t.Fatalf("同 ID 应只出现一次，dup 出现 %d 次", seen["dup"])
	}
}
