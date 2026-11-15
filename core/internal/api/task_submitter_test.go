package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// submitForTest —— 走真 handler 提一笔任务，返回 (退码, 任务 id)。
func submitForTest(t *testing.T, h *Handlers, body string) (int, string, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/tasks", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.SubmitTaskHandler(w, req)
	var resp struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w.Code, resp.ID, w.Body.String()
}

// findQueuedTask —— 在队列里按 id 找任务（只读快照，不持锁离开）。
func findQueuedTask(h *Handlers, id string) *Task {
	h.Scheduler.mu.Lock()
	defer h.Scheduler.mu.Unlock()
	for _, tk := range h.Scheduler.queue {
		if tk.ID == id {
			return tk
		}
	}
	for _, tk := range h.Scheduler.running {
		if tk.ID == id {
			return tk
		}
	}
	return nil
}

// TestSubmitTaskHandler_SubmitterBySource —— 判据①②：三档来源各按调用面落对。
//
//   - CLI 直调（`task submit` 的 body 恒带 submitter=human）；
//   - 对话内工具（只带 parent_session_id）⇒ chat ＋ 会话 id；
//   - 子代理自报 ⇒ agent ＋ 代理 id；
//   - 裸 HTTP 什么都不带 ⇒ unknown（✗ 猜）。
func TestSubmitTaskHandler_SubmitterBySource(t *testing.T) {
	h := newTestHandlers()
	h.Scheduler = newQueueTestScheduler(t, 0) // 并发 0 ⇒ 只入队不派发（不执行、不建目录）

	cases := []struct {
		name    string
		body    string
		sub     string
		ref     string
		refNull bool
	}{
		{
			name: "CLI 直调",
			body: `{"description":"命令行提交","submitter":"human"}`,
			sub:  "human", refNull: true,
		},
		{
			name: "对话内提交",
			body: `{"description":"对话里派活","parent_session_id":"sess-20261104-abc"}`,
			sub:  "chat", ref: "sess-20261104-abc",
		},
		{
			name: "对话内显式 chat 但没给 ref",
			body: `{"description":"对话里派活","submitter":"chat","parent_session_id":"sess-xyz"}`,
			sub:  "chat", ref: "sess-xyz",
		},
		{
			name: "子代理自报",
			body: `{"description":"子代理干的","submitter":"agent","submitter_ref":"egg-7f3a"}`,
			sub:  "agent", ref: "egg-7f3a",
		},
		{
			name: "裸 HTTP 判不出来",
			body: `{"description":"谁也不知道是谁"}`,
			sub:  "unknown", refNull: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, id, raw := submitForTest(t, h, c.body)
			if code != http.StatusAccepted {
				t.Fatalf("提交应 202，实得 %d · %s", code, raw)
			}
			tk := findQueuedTask(h, id)
			if tk == nil {
				t.Fatalf("提交后队列里找不到任务 %s", id)
			}
			if tk.Submitter == nil || *tk.Submitter != c.sub {
				t.Fatalf("submitter 应为 %q，实得 %v（任务 %s）", c.sub, tk.Submitter, id)
			}
			if c.refNull {
				if tk.SubmitterRef != nil {
					t.Fatalf("submitter_ref 应为 nil，实得 %q", *tk.SubmitterRef)
				}
				return
			}
			if tk.SubmitterRef == nil || *tk.SubmitterRef != c.ref {
				t.Fatalf("submitter_ref 应为 %q，实得 %v", c.ref, tk.SubmitterRef)
			}
		})
	}
}

// TestSubmitTaskHandler_InvalidSubmitterRejected —— 闭集外的值 ⇒ 400 点名，✗ 静默收下。
func TestSubmitTaskHandler_InvalidSubmitterRejected(t *testing.T) {
	h := newTestHandlers()
	h.Scheduler = newQueueTestScheduler(t, 0)

	code, _, raw := submitForTest(t, h, `{"description":"来源写错","submitter":"user"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("submitter=user 应 400，实得 %d · %s", code, raw)
	}
	if !strings.Contains(raw, "INVALID_SUBMITTER") {
		t.Fatalf("错因码应为 INVALID_SUBMITTER，实得 %s", raw)
	}

	h.Scheduler.mu.Lock()
	n := len(h.Scheduler.queue)
	h.Scheduler.mu.Unlock()
	if n != 0 {
		t.Fatalf("非法来源不许入队，实得队列 %d 笔", n)
	}
}

// TestListTasks_SubmitterNullForLegacy —— 判据③的 HTTP 面：旧件（字段落地前落盘）
// 两格是 nil ⇒ JSON 出 **null**（不是 ""、不是 "unknown"），且列表不报错。
func TestListTasks_SubmitterNullForLegacy(t *testing.T) {
	h := newTestHandlers()
	h.Scheduler = newQueueTestScheduler(t, 0)

	legacy := &Task{ID: "legacy-1", Description: "旧任务", Status: "done", Type: "internal"}
	h.Scheduler.mu.Lock()
	h.Scheduler.history["legacy-1"] = legacy
	h.Scheduler.mu.Unlock()

	req := httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
	w := httptest.NewRecorder()
	h.ListTasksHandler(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("列表应 200，实得 %d · %s", w.Code, w.Body.String())
	}
	var resp struct {
		Tasks []map[string]json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("列表 JSON 解析失败: %v", err)
	}
	if len(resp.Tasks) != 1 {
		t.Fatalf("应只有 1 笔，实得 %d", len(resp.Tasks))
	}
	if got := string(resp.Tasks[0]["submitter"]); got != "null" {
		t.Fatalf("旧件 submitter 应为 null（未迁移），实得 %q", got)
	}
	if got := string(resp.Tasks[0]["submitter_ref"]); got != "null" {
		t.Fatalf("旧件 submitter_ref 应为 null，实得 %q", got)
	}
}

// TestSubmitTaskHandler_UnknownFieldRejected —— 未知键静默丢弃 ⇒ 严格解码后必须 400 点名（缺口钉死）。
func TestSubmitTaskHandler_UnknownFieldRejected(t *testing.T) {
	h := newTestHandlers()
	h.Scheduler = newQueueTestScheduler(t, 0)

	code, _, raw := submitForTest(t, h, `{"description":"带未知键","bogus_field":1}`)
	if code != http.StatusBadRequest {
		t.Fatalf("未知键应 400，实得 %d · %s", code, raw)
	}
	if !strings.Contains(raw, "INVALID_BODY") {
		t.Fatalf("错因码应为 INVALID_BODY，实得 %s", raw)
	}

	h.Scheduler.mu.Lock()
	n := len(h.Scheduler.queue)
	h.Scheduler.mu.Unlock()
	if n != 0 {
		t.Fatalf("未知键不许入队，实得队列 %d 笔", n)
	}
}
