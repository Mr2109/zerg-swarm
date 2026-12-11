package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// 端到端判据（2026-11-24 实测缺陷）：
// 池端点对 `/api/gap-pools/gaps` 与 `/api/gap-pools/gaps/` 必须**都给 200**。
//
// 缺陷现场：UI 分页请求带尾斜杠 ⇒ 池名成了 `gaps/` ⇒ 404 POOL_UNKNOWN ⇒ 界面"显示内容 无"。
// 只测解析函数不够 —— 必须真调 handler，才能证明路由到响应这一整段没再掉链子。
func TestGapPoolHandlerToleratesTrailingSlash(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	pool := filepath.Join(dir, "zerg-cli-gaps.jsonl")
	if err := os.WriteFile(pool, []byte(`{"cid":"g1","status":"pending","body":"测试一条"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := &Handlers{}
	for _, path := range []string{
		"/api/gap-pools/gaps",
		"/api/gap-pools/gaps/",
		"/api/gap-pools/gaps/?offset=0&limit=10",
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		h.gapPoolHandler(w, req)
		if w.Code != 200 {
			t.Fatalf("%s 应 200，实得 %d：%s", path, w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !containsStr(body, "g1") {
			t.Fatalf("%s 回执里应有池内那条记录，实得：%s", path, body)
		}
	}

	// 负控：不存在的池仍要 404（归一化不能把错名字也放过来）
	w := httptest.NewRecorder()
	h.gapPoolHandler(w, httptest.NewRequest("GET", "/api/gap-pools/nope/", nil))
	if w.Code != 404 {
		t.Fatalf("未知池应 404，实得 %d", w.Code)
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
