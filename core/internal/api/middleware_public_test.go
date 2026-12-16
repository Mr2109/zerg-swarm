package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 公开读闭集必须真免令牌；写方法仍要令牌。
func TestPublicReadAllowlist(t *testing.T) {
	reached := false
	h := AuthMiddleware("secret")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		method string
		path   string
		want   int
		note   string
	}{
		{http.MethodGet, "/api/fleet/models", http.StatusOK, "在册 + GET ⇒ 免令牌"},
		{http.MethodHead, "/api/fleet/models", http.StatusOK, "在册 + HEAD ⇒ 免令牌"},
		{http.MethodPost, "/api/fleet/models", http.StatusUnauthorized, "同路径 POST ⇒ 仍要令牌"},
		{http.MethodGet, "/api/fleet/status", http.StatusUnauthorized, "不在册 ⇒ 仍要令牌"},
		{http.MethodGet, "/api/internal-tasks", http.StatusUnauthorized, "不在册 ⇒ 仍要令牌"},
	}
	for _, c := range cases {
		reached = false
		req := httptest.NewRequest(c.method, c.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != c.want {
			t.Errorf("%s %s %s：期望 %d，实得 %d", c.method, c.path, c.note, c.want, w.Code)
		}
		if c.want == http.StatusOK && !reached {
			t.Errorf("%s %s：`放了但没到处理器`", c.method, c.path)
		}
	}
}

// 在册路径带令牌也必须照常放行（免令牌是「不必」，不是「不许」）。
func TestPublicReadWithTokenStillOK(t *testing.T) {
	h := AuthMiddleware("secret")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/fleet/models", nil)
	req.Header.Set("X-Auth-Token", "secret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("带令牌也应 200，实得 %d", w.Code)
	}
}
