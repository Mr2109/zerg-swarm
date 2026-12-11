// task_submit_steps_default_test.go —— 「一律复合任务体」（Mr2109 2026-11-16 定）：
// 提交不带 steps ⇒ 服务端**补默认三步**（do/check/done），任务仍是复合体；
// **强制**落在 CLI 侧（`task submit` 不给 --step ⇒ 退 2，见 family_task.go）。
package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestTaskSubmitStepsDefaulted —— 无 steps 的提交被补成三步复合任务体。
func TestTaskSubmitStepsDefaulted(t *testing.T) {
	h := newTestHandlers()
	// 并发 0 ⇒ 只入队不派发（本件验「入口补不补 steps」，不验执行）。
	h.Scheduler = newQueueTestScheduler(t, 0)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.SubmitTaskHandler(w, req)
		return w
	}

	w := post(`{"description":"无步骤任务"}`)
	if w.Code != http.StatusOK && w.Code != http.StatusCreated && w.Code != http.StatusAccepted {
		t.Fatalf("缺 steps 应被补默认三步后入队（2xx），实际 %d（body=%s）", w.Code, w.Body.String())
	}

	// 入队的那件必须已经是复合任务体：三步、kind 依次 do/check/done。
	h.Scheduler.mu.Lock()
	defer h.Scheduler.mu.Unlock()
	var got []TaskStep
	for _, tk := range h.Scheduler.queue {
		if tk.Description == "无步骤任务" {
			got = tk.Steps
			break
		}
	}
	if len(got) != 3 {
		t.Fatalf("补的默认步骤应为 3 条，实际 %d 条（%+v）", len(got), got)
	}
	for i, want := range []string{"do", "check", "done"} {
		if got[i].Kind != want {
			t.Fatalf("第 %d 步 kind 应为 %q，实际 %q", i+1, want, got[i].Kind)
		}
	}
	t.Logf("缺 steps ⇒ 自动补三步：%+v", got)
}
