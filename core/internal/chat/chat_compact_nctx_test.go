package chat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// probeEngineNCtx 的三种真实形态：llama-server /props 的两种字段位置 + 取不到。
//
// 判据来源：GAP-20261109-03 —— 压缩的 max_tokens 原先是拍脑袋常数，从不看引擎真实窗口；
// 改为按 n_ctx 收窄后，「取不到」这条分支必须明确返回 false（调用方据此标【预算未知】），
// ✗ 不许拿一个默认值冒充真值。
func TestProbeEngineNCtx(t *testing.T) {
	cases := []struct {
		name string
		body string
		code int
		want int
		ok   bool
	}{
		{
			name: "real-shape: default_generation_settings.n_ctx",
			body: `{"default_generation_settings":{"n_ctx":262144},"total_slots":1}`,
			code: 200, want: 262144, ok: true,
		},
		{
			name: "flat-shape: top-level n_ctx",
			body: `{"n_ctx":8192}`,
			code: 200, want: 8192, ok: true,
		},
		{
			name: "404 网关没有 /props（压缩走网关而非引擎时）",
			body: `not found`,
			code: 404, want: 0, ok: false,
		},
		{
			name: "200 但结构里没有 n_ctx ⇒ 未知（✗ 冒充 0 或默认值）",
			body: `{"model_path":"/x.gguf"}`,
			code: 200, want: 0, ok: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/props" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.WriteHeader(c.code)
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()

			got, ok := probeEngineNCtx(context.Background(), srv.URL, "")
			if ok != c.ok {
				t.Fatalf("ok=%v 期望 %v（读数 %d）", ok, c.ok, got)
			}
			if c.ok && got != c.want {
				t.Fatalf("n_ctx=%d 期望 %d", got, c.want)
			}
		})
	}
}

// 空 URL 必须直接判「未知」，不许发请求（压缩路径在网关缺省时也走到这里）。
func TestProbeEngineNCtxEmptyURL(t *testing.T) {
	if _, ok := probeEngineNCtx(context.Background(), "  ", ""); ok {
		t.Fatal("空 URL 必须返回 false")
	}
}
