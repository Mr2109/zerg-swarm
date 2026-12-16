package api

import (
	"net/http"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
	"github.com/go-chi/chi/v5"
)

// taskLogsRouter 构造一条带 `/api/logs/task/{id}` 路由的 chi 路由器（与
// bridge_wiring_test.go 的 newWiringFixture 同口径：真 Handlers + 真 chi）。
func taskLogsRouter(t *testing.T) chi.Router {
	t.Helper()
	isolateTasksFile(t)
	isolateTaskRoot(t)
	h := &Handlers{
		Config: &config.FleetConfig{Fleet: map[string]config.FleetNode{}},
		Store:  store.NewStore(),
	}
	r := chi.NewRouter()
	r.Get("/api/logs/task/{id}", h.LogsHandler2)
	return r
}

// TestTaskLogsRouteRegistered：GET /api/logs/task/xxx 不应是「路由不存在」。
// chi 未注册路径会回 404 且 body 为空/纯文本；已注册路径即便缺文件也会回 200 带 JSON 体。
func TestTaskLogsRouteRegistered(t *testing.T) {
	r := taskLogsRouter(t)
	w, _ := doWiring(t, r, http.MethodGet, "/api/logs/task/abc123", "")
	if w == http.StatusNotFound {
		t.Fatalf("GET /api/logs/task/abc123 回 404 —— 路由没接上（缺口原形）")
	}
	if w == 0 {
		t.Fatalf("请求未发出 / 返回码为空")
	}
}

// TestTaskLogsUnknownTask：不存在的 id 应回结构化错误（含 error.kind），不 panic。
func TestTaskLogsUnknownTask(t *testing.T) {
	r := taskLogsRouter(t)
	code, body := doWiring(t, r, http.MethodGet, "/api/logs/task/does-not-exist", "")
	if code == http.StatusNotFound {
		t.Fatalf("GET /api/logs/task/does-not-exist 回 404 —— 路由没接上（缺口原形）")
	}
	if body == nil {
		t.Fatalf("返回体为空 —— 未回结构化响应")
	}
	// 已知 handler 对不存在 id 回 200 + {"lines":[], "note": ...}，不 panic、不 404。
	if _, ok := body["lines"]; !ok {
		t.Errorf("返回体缺 lines 字段 —— 结构化响应丢失（原文 %+v）", body)
	}
}
