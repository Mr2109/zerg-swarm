// task_submit_steps_required_test.go —— 「一律复合任务体」：提交无 steps ⇒ 400 + MISSING_STEPS。

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestTaskSubmitStepsRequired —— 无 steps 的提交必须 400 且 code=MISSING_STEPS（单步也要求 do/check/done 三步）。
func TestTaskSubmitStepsRequired(t *testing.T) {
	h := newTestHandlers()
	// 并发 0 ⇒ 只入队不派发（本件验的是「入口收不收 steps」，不验执行）。
	h.Scheduler = newQueueTestScheduler(t, 0)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.SubmitTaskHandler(w, req)
		return w
	}

	w := post(`{"description":"无步骤任务"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("缺 steps 应回 400，实际 %d（body=%s）", w.Code, w.Body.String())
	}
	code, msg := apiErr(t, w)
	if code != "MISSING_STEPS" {
		t.Fatalf("code 须为 MISSING_STEPS，实际 %q（body=%s）", code, w.Body.String())
	}
	if !strings.Contains(msg, "复合任务体必填") {
		t.Fatalf("message 须点名「复合任务体必填」，实际 %q", msg)
	}
	t.Logf("缺 steps ⇒ http_400 code=MISSING_STEPS: %s", w.Body.String())
}
