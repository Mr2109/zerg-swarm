package main

// task_settle_http_test.go —— settleTaskDoneViaCore 三种 HTTP 情形的判据件。
//
// 真源：settleTaskDoneViaCore 走 newClient()，地址来自
// statepath.CoreBaseURL() = http://127.0.0.1:CorePort()，端口旋钮是
// 环境变量 ZERG_PORT（statepath.CorePort() → 8580）。
// 本件用 httptest 起假主控，t.Setenv("ZERG_PORT", <假端口>) 把请求导过去，
// 零真网、零外部状态。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// settleMaster 假主控：按任务 id 路由到不同状态码/响应体。
func settleMaster(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	// id 末尾带 :STATUS 决定状态码（默认 200），body 在路由里给。
	mux.HandleFunc("/api/tasks/ok/done", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"kind":"TaskDone","id":"ok"}`))
	})
	mux.HandleFunc("/api/tasks/other/done", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/tasks/servererr/done", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	})
	srv := httptest.NewServer(mux)
	t.Setenv("ZERG_PORT", strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
	return srv
}

// ① 200 且 body 含 "kind":"TaskDone" ⇒ ok=true。
func TestSettleTaskDoneViaCoreOK(t *testing.T) {
	settleMaster(t)
	ok, code, _, err := settleTaskDoneViaCore("ok", "evidence-line", "")
	if !ok {
		t.Errorf("期望 ok=true，实得 ok=false（code=%d err=%v)", code, err)
	}
	if code != 200 {
		t.Errorf("期望 code=200，实得 %d", code)
	}
	if err != nil {
		t.Errorf("期望 err=nil，实得 %v", err)
	}
}

// ② 200 但 body 是别的（{"ok":true）⇒ ok=false（防「假监听也回 2xx」）。
func TestSettleTaskDoneViaCoreWrongBody(t *testing.T) {
	settleMaster(t)
	ok, code, _, err := settleTaskDoneViaCore("other", "evidence-line", "")
	if ok {
		t.Errorf("期望 ok=false（body 不含 TaskDone），实得 ok=true")
	}
	if code != 200 {
		t.Errorf("期望 code=200，实得 %d", code)
	}
	if err != nil {
		t.Errorf("期望 err=nil，实得 %v", err)
	}
}

// ③ 500 ⇒ ok=false 且 err!=nil（>=400 即走 httpError 出口，非 nil）。
func TestSettleTaskDoneViaCore500(t *testing.T) {
	settleMaster(t)
	ok, code, _, err := settleTaskDoneViaCore("servererr", "evidence-line", "")
	if ok {
		t.Errorf("期望 ok=false，实得 ok=true")
	}
	if code != 500 {
		t.Errorf("期望 code=500，实得 %d", code)
	}
	if err == nil {
		t.Errorf("期望 err!=nil（>=400 即 httpError），实得 nil")
	}
}

// ④ ★ 弱锚结账：anchor=weak 时 body 须带 "anchor":"weak"，落账保留 weak（✗ 不许静默升级成 strong）。
func TestSettleTaskDoneViaCoreSendsWeakAnchor(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tasks/weak/done", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if anchor, ok := body["anchor"]; !ok || anchor != "weak" {
			t.Errorf("body 缺 anchor=weak（实得 %+v)", body)
		}
		w.WriteHeader(http.StatusOK)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"kind":"TaskDone","id":"weak"}`))
	})
	srv := httptest.NewServer(mux)
	t.Setenv("ZERG_PORT", strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
	ok, code, _, err := settleTaskDoneViaCore("weak", "cmd=zerg task ls · rc=0 · reading=todo", "weak")
	if !ok || code != 200 || err != nil {
		t.Fatalf("弱锚结算应成功：ok=%v code=%d err=%v", ok, code, err)
	}
}
