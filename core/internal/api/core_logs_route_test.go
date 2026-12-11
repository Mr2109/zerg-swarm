package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// core_logs_route_test.go —— GET /api/core/logs 三条断言（只读面）：
//   - 有日志 ⇒ 200 且 body 非空（临时文件）
//   - 日志文件不存在 ⇒ 非 200 且 body 带错误码（不是空数组，§九 M20 O2 fail-closed）
//   - 未授权 ⇒ 401（同一套 AuthMiddleware）

// newCoreLogsTestHandlers 造一个 token 为 "test-token" 的 ControlHandlers（handler 直测）。
func newCoreLogsTestHandlers() *ControlHandlers {
	return NewControlHandlers("test-token", nil)
}

// setCoreLogsDir 把 ZERG_LOG_DIR 指向一个空临时目录并返回该路径；
// 调用方在此目录内造/不造 zerg-core.log 即可控制 handler 读到什么。
func setCoreLogsDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_LOG_DIR", dir)
	return dir
}

// TestCoreLogs_WithLogs ⇒ 有日志时 200 且 body 非空。
func TestCoreLogs_WithLogs(t *testing.T) {
	dir := setCoreLogsDir(t)
	logFile := filepath.Join(dir, "zerg-core.log")
	if err := os.WriteFile(logFile, []byte("line-1\nline-2\nline-3\n"), 0o644); err != nil {
		t.Fatalf("写日志夹具失败：%v", err)
	}

	h := newCoreLogsTestHandlers()
	req := httptest.NewRequest(http.MethodGet, "/api/core/logs", nil)
	w := httptest.NewRecorder()
	h.CoreLogsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("有日志该 200，得到 %d · body=%s", w.Code, w.Body.String())
	}
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("响应不是合法 JSON：%v · body=%s", err, w.Body.String())
	}
	logs, _ := m["logs"].([]any)
	if len(logs) == 0 {
		t.Fatalf("有日志却返回空 logs 数组：body=%s", w.Body.String())
	}
	if _, ok := m["path"]; !ok {
		t.Errorf("body 缺 `path` 键：body=%s", w.Body.String())
	}
}

// TestCoreLogs_LogsAbsent ⇒ 日志文件不存在时**非 200** 且 body 带错误码（不是空数组）。
// 这是 §九 M20 O2 的 fail-closed 硬要求：「拿不到」不能伪装成「没有」。
func TestCoreLogs_LogsAbsent(t *testing.T) {
	// 给一个空目录：zerg-core.log 不存在。
	setCoreLogsDir(t)

	h := newCoreLogsTestHandlers()
	req := httptest.NewRequest(http.MethodGet, "/api/core/logs", nil)
	w := httptest.NewRecorder()
	h.CoreLogsHandler(w, req)

	if w.Code == http.StatusOK {
		t.Fatalf("日志文件不存在却回 200：body=%s（绝不允许冒充「没有日志」）", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "\"logs\": []") || strings.Contains(w.Body.String(), "\"logs\":[]") {
		t.Fatalf("日志文件不存在却返回空 logs 数组（冒充没有日志）：body=%s", w.Body.String())
	}
	code, _ := apiErr(t, w)
	if code == "" {
		t.Fatalf("非 2xx 响应却拿不到错误码：body=%s", w.Body.String())
	}
}

// newCoreLogsRouter 建一个与 main.go 注册方式一致的测试路由（同一套 AuthMiddleware）。
func newCoreLogsRouter() *chi.Mux {
	ctrl := NewControlHandlers("test-token", nil)
	r := chi.NewRouter()
	r.Use(AuthMiddleware("test-token"))
	r.Get("/api/core/logs", ctrl.CoreLogsHandler)
	return r
}

// TestCoreLogs_NoAuthBypass ⇒ 未授权 ⇒ 401（新接口不是免鉴权旁路，与同族接口一致）。
func TestCoreLogs_NoAuthBypass(t *testing.T) {
	setCoreLogsDir(t)
	router := newCoreLogsRouter()

	// 不带令牌。
	req := httptest.NewRequest(http.MethodGet, "/api/core/logs", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("未授权该 401，得到 %d · body=%s", w.Code, w.Body.String())
	}
	if code, _ := apiErr(t, w); code != "AUTH_TOKEN_MISSING" {
		t.Errorf("未授权码应为 AUTH_TOKEN_MISSING，实得 %q", code)
	}
}
