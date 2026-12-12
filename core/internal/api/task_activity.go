// task_activity.go —— 任务活动面（P0 · B4 · 2026-12-12 · GAP-20261212-06）。
//
// 回答一个问题：**这条任务此刻在哪个文件上干活**（以及它之前的几笔）。
//
// 真源：`<状态>/task-trace/<会话 id>.jsonl`（task_trace.go 在任务面事件口落盘）。
// 口径：
//   - 列表面只对 `status=running` 算 activity（其余不显示「正在改」）
//   - `last` 取最后一条**带 path** 的事件；一条都没有 ⇒ 退回最后一条（可能只是 tool_start）
//   - `stale_s` = now − trace 件 mtime（读不到 ⇒ -1，✗ 不编 0）
//   - 零轨迹 ⇒ `trace_events=0`；坏行 ⇒ 附 `trace_error`（「无记录」与「读不了」分开）
package api

import (
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
)

// TaskActivity —— 单条任务的活动摘要。
type TaskActivity struct {
	TaskID      string           `json:"task_id"`
	Status      string           `json:"status"`
	SessionID   string           `json:"session_id,omitempty"`
	Last        *TaskTraceEvent  `json:"last,omitempty"`
	Recent      []TaskTraceEvent `json:"recent"`
	StaleS      int64            `json:"stale_s"`
	TraceEvents int              `json:"trace_events"`
	TraceError  string           `json:"trace_error,omitempty"`
}

// activityForTask —— 现读一条任务的活动（只读；任何读失败落成字段，✗ 让整个列表 500）。
func activityForTask(t *Task) TaskActivity {
	act := TaskActivity{TaskID: t.ID, Status: string(t.Status), SessionID: t.SessionID, Recent: []TaskTraceEvent{}, StaleS: -1}
	// ★ 2026-12-12 实测：轨迹按**任务 id** 落，读也不需要会话 id。
	//   早退在 `session_id` 为空的任务上会直接返回 trace 0（多步任务的会话是每步新建的，
	//   任务记录里 session_id 常为空）⇒ 文件里明明 18 行，接口报 0。删掉这道早退。
	evs, err := ReadTaskTrace(t.ID)
	if err != nil {
		act.TraceError = err.Error()
		return act
	}
	act.TraceEvents = len(evs)
	if len(evs) == 0 {
		return act
	}
	start := len(evs) - 5
	if start < 0 {
		start = 0
	}
	act.Recent = append(act.Recent, evs[start:]...)
	var last *TaskTraceEvent
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Path != "" {
			cp := evs[i]
			last = &cp
			break
		}
	}
	if last == nil {
		cp := evs[len(evs)-1]
		last = &cp
	}
	act.Last = last
	if st, serr := os.Stat(TaskTracePath(t.ID)); serr == nil {
		act.StaleS = int64(time.Since(st.ModTime()).Seconds())
	}
	return act
}

// CollectTaskActivity —— 列表面用：只算 running（其余不算，省 IO）。
func CollectTaskActivity(tasks []*Task) map[string]TaskActivity {
	out := map[string]TaskActivity{}
	for _, t := range tasks {
		if t == nil || string(t.Status) != "running" {
			continue
		}
		out[t.ID] = activityForTask(t)
	}
	return out
}

// TaskActivityHandler —— GET /api/tasks/{id}/activity（只读）。
func (h *Handlers) TaskActivityHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	taskID := chi.URLParam(r, "id")
	if taskID == "" {
		writeErrorCode(w, http.StatusBadRequest, "BAD_ID", "缺任务 id")
		return
	}
	h.Scheduler.mu.Lock()
	var task *Task
	if t, ok := h.Scheduler.running[taskID]; ok {
		task = t
	} else if t, ok := h.Scheduler.history[taskID]; ok {
		task = t
	} else {
		for _, t := range h.Scheduler.queue {
			if t.ID == taskID {
				task = t
				break
			}
		}
	}
	h.Scheduler.mu.Unlock()
	if task == nil {
		writeErrorCode(w, http.StatusNotFound, "TASK_NOT_FOUND", "任务不存在: "+taskID)
		return
	}
	act := activityForTask(task)
	b, err := json.Marshal(act)
	if err != nil {
		writeErrorCode(w, http.StatusInternalServerError, "MARSHAL_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"schema": "zerg/v1", "kind": "TaskActivity", "item": json.RawMessage(b),
	})
}
