package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// submitterFixture —— 一旧一新两笔：旧件**不带** submitter 两键（真机老账的形状），
// 新件带 human。用来验读面「旧 ⇒ null · 新 ⇒ 值」。
const submitterFixture = `{"tasks":[` +
	`{"id":"legacy-1","status":"done","model":"m1","machine":"Mr2109","priority":"P10","description":"旧账"},` +
	`{"id":"human-1","status":"queued","model":"m1","machine":"Mr2109","priority":"P10","description":"人提交的","submitter":"human"},` +
	`{"id":"chat-1","status":"queued","model":"m1","machine":"Mr2109","priority":"P10","description":"对话提交的","submitter":"chat","submitter_ref":"sess-9"}]}`

// submitterMaster —— 只认 `/api/tasks` 的隔离主控。
func submitterMaster(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_STATE_DIR", home+"/.zerg/state")
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, submitterFixture)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Setenv("ZERG_PORT", strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
}

// TestTaskSubmitBody_CarriesHuman —— 判据①（写面口径）：CLI 直调 `task submit` 的 body
// 必须显式带 submitter=human；✗ 靠服务端按「有没有会话 id」倒猜。
func TestTaskSubmitBody_CarriesHuman(t *testing.T) {
	body, err := taskSubmitBody(&invocation{desc: "命令行派的活"})
	if err != nil {
		t.Fatalf("taskSubmitBody 失败: %v", err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("body 不是合法 JSON: %v · %s", err, body)
	}
	if got, _ := m["submitter"].(string); got != "human" {
		t.Fatalf("CLI 提交的 body 应带 submitter=human，实得 %q · %s", got, body)
	}
	if _, ok := m["submitter_ref"]; ok {
		t.Fatalf("人直调无需 submitter_ref（✗ 编造引用），实得 %v", m["submitter_ref"])
	}
	if got, _ := m["description"].(string); got != "命令行派的活" {
		t.Fatalf("原有字段被动了：description=%q", got)
	}
}

// TestTaskLsJSON_SubmitterNullForLegacy —— 判据③（读面）：`task ls --json submitter`
// 旧件出 **null**、新件出值；`--where submitter=human` 只筛中新件。
func TestTaskLsJSON_SubmitterNullForLegacy(t *testing.T) {
	submitterMaster(t)

	var out, errb strings.Builder
	rc := RunForTest([]string{"task", "ls", "--json", "id,submitter,submitter_ref"}, &out, &errb)
	if rc != 0 {
		t.Fatalf("`task ls --json` 退码 %d（要 0）· stderr=%s", rc, errb.String())
	}
	var env struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("包封不是合法 JSON: %v · %s", err, out.String())
	}
	if len(env.Items) != 3 {
		t.Fatalf("应 3 笔，实得 %d · %s", len(env.Items), out.String())
	}
	byID := map[string]map[string]json.RawMessage{}
	for _, it := range env.Items {
		var id string
		_ = json.Unmarshal(it["id"], &id)
		byID[id] = it
	}
	if got := string(byID["legacy-1"]["submitter"]); got != "null" {
		t.Fatalf("旧件 submitter 应 null（未迁移），实得 %q", got)
	}
	if got := string(byID["legacy-1"]["submitter_ref"]); got != "null" {
		t.Fatalf("旧件 submitter_ref 应 null，实得 %q", got)
	}
	if got := string(byID["human-1"]["submitter"]); got != `"human"` {
		t.Fatalf("新件 submitter 应 human，实得 %q", got)
	}
	if got := string(byID["chat-1"]["submitter_ref"]); got != `"sess-9"` {
		t.Fatalf("chat 件 submitter_ref 应 sess-9，实得 %q", got)
	}

	// `--where` 与新字段同源（不改解析器，只验它在册可用）
	out.Reset()
	errb.Reset()
	rc = RunForTest([]string{"task", "ls", "--json", "id", "--where", "submitter=human"}, &out, &errb)
	if rc != 0 {
		t.Fatalf("`--where submitter=human` 退码 %d（要 0）· stderr=%s", rc, errb.String())
	}
	var env2 struct {
		Items []map[string]string `json:"items"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env2); err != nil {
		t.Fatalf("包封解析失败: %v · %s", err, out.String())
	}
	if len(env2.Items) != 1 || env2.Items[0]["id"] != "human-1" {
		t.Fatalf("按来源筛应只剩 human-1，实得 %+v", env2.Items)
	}
}

// TestTaskShow_SubmitterCell —— 读面表头：旧件那格写「未迁移」（✗ 冒充 unknown），
// 新件写来源；`--json` 仍出 null/值（两种面互不串味）。
func TestTaskShow_SubmitterCell(t *testing.T) {
	submitterMaster(t)

	var out, errb strings.Builder
	rc := RunForTest([]string{"task", "show", "legacy-1"}, &out, &errb)
	if rc != 0 {
		t.Fatalf("`task show legacy-1` 退码 %d（要 0）· stderr=%s", rc, errb.String())
	}
	if !strings.Contains(out.String(), "未迁移") {
		t.Fatalf("旧件表头应注明「未迁移」，实得 %s", out.String())
	}

	out.Reset()
	errb.Reset()
	rc = RunForTest([]string{"task", "show", "legacy-1", "--json", "submitter,submitter_ref"}, &out, &errb)
	if rc != 0 {
		t.Fatalf("`task show --json` 退码 %d（要 0）· stderr=%s", rc, errb.String())
	}
	var env struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("包封解析失败: %v · %s", err, out.String())
	}
	if len(env.Items) != 1 {
		t.Fatalf("应 1 项，实得 %s", out.String())
	}
	if got := string(env.Items[0]["submitter"]); got != "null" {
		t.Fatalf("旧件 --json submitter 应 null，实得 %q", got)
	}

	out.Reset()
	errb.Reset()
	rc = RunForTest([]string{"task", "show", "chat-1", "--json", "submitter,submitter_ref"}, &out, &errb)
	if rc != 0 {
		t.Fatalf("`task show chat-1 --json` 退码 %d（要 0）· stderr=%s", rc, errb.String())
	}
	if !strings.Contains(out.String(), `"chat"`) || !strings.Contains(out.String(), `"sess-9"`) {
		t.Fatalf("新件应透出 chat + sess-9，实得 %s", out.String())
	}
}
