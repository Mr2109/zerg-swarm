package agent

// auth_token_test.go —— 空令牌**不伪造**：无凭据 ⇒ 不发 X-Auth-Token；有凭据 ⇒ 发真值。
// 判据面走真 HTTP 一跳（httptest 子端记录入站头），✗ 不断言内部字段。
// 反证对象：agent.go 旧兜底把 cfg.AuthToken=="" 填成模型名 ornith-1.0-35b。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// captureServer 起一个假网关：收到请求就抄下入站头，回一条合法 chat 响应。
func captureServer(t *testing.T) (*httptest.Server, *http.Header) {
	t.Helper()
	got := &http.Header{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"total_tokens":1}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

// TestAuthHeaderAbsentWhenTokenEmpty —— 无凭据时必须**没有** X-Auth-Token 这个头。
func TestAuthHeaderAbsentWhenTokenEmpty(t *testing.T) {
	srv, got := captureServer(t)
	a := NewAgent(Config{Model: "m", GatewayURL: srv.URL, AuthToken: "", WorkDir: t.TempDir()})

	if _, err := a.callModelHermes(context.Background(), "sys", nil); err != nil {
		t.Fatalf("callModelHermes: %v", err)
	}
	vals, ok := (*got)["X-Auth-Token"]
	t.Logf("观测：网关收到 X-Auth-Token 头存在=%v（值不回显）", ok)
	if ok {
		t.Fatalf("无凭据却发出了 X-Auth-Token（%d 个值）—— 空令牌被伪造，且值不得回显", len(vals))
	}
}

// TestAuthHeaderCarriesRealToken —— 有凭据时发的是**真值**（逐字相同）。
func TestAuthHeaderCarriesRealToken(t *testing.T) {
	srv, got := captureServer(t)
	const tok = "test-only-real-token"
	a := NewAgent(Config{Model: "m", GatewayURL: srv.URL, AuthToken: tok, WorkDir: t.TempDir()})

	if _, err := a.callModelHermes(context.Background(), "sys", nil); err != nil {
		t.Fatalf("callModelHermes: %v", err)
	}
	t.Logf("观测：网关收到 X-Auth-Token 头存在=%v len=%d", got.Get("X-Auth-Token") != "", len(got.Get("X-Auth-Token")))
	if v := got.Get("X-Auth-Token"); v != tok {
		t.Fatalf("X-Auth-Token 不是真值（len=%d，期望 len=%d）", len(v), len(tok))
	}
}
