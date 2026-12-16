package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// TaskModelHandler POST /api/tasks/{id}/model?model=<名>
// 改任务派发模型（GAP-20261206-04）。真相在主控内存，必须经控制面改，直接改账会被覆写。
func (h *Handlers) TaskModelHandler(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	model := strings.TrimSpace(r.URL.Query().Get("model"))
	if model == "" {
		writeErrorCode(w, http.StatusBadRequest, "MISSING_MODEL", "缺少 model 参数")
		return
	}
	if h.Scheduler == nil {
		writeErrorCode(w, http.StatusServiceUnavailable, "SCHEDULER_NOT_STARTED", "总调度器未启动")
		return
	}
	if err := h.Scheduler.SetTaskModel(taskID, model); err != nil {
		writeErrorCode(w, http.StatusBadRequest, "TASK_MODEL_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "task_id": taskID, "model": model})
}
