package chat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 端到端正控：compactOnce 发出去的 max_tokens 必须服从引擎真实 n_ctx。
//
// GAP-20261109-03 的病是「max_tokens 拍脑袋常定 8000，从不看 n_ctx」；
// 这里用假引擎同时吐 /props 与 /v1/chat/completions，把**真实发出去的 payload**截下来断言。
func TestCompactOnceClampsMaxTokensByNCtx(t *testing.T) {
	cases := []struct {
		name   string
		nCtx   int // 0 = 不提供 /props（模拟网关）
		chars  int // 输入字符数（promptEst = chars/2）
		wantMT int
	}{
		{
			name: "小窗口：n_ctx 4096，输入 10000 字（估算 5000 token）⇒ 压到下限 512",
			nCtx: 4096, chars: 10000, wantMT: 512,
		},
		{
			name: "大窗口：n_ctx 262144 ⇒ 不触发收窄，仍是 8000",
			nCtx: 262144, chars: 10000, wantMT: 8000,
		},
		{
			name: "取不到 n_ctx ⇒ 沿用 8000（【预算未知】分支）",
			nCtx: 0, chars: 10000, wantMT: 8000,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var gotMT float64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/props":
					if c.nCtx <= 0 {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					_, _ = w.Write([]byte(`{"default_generation_settings":{"n_ctx":` + nctxItoa(c.nCtx) + `}}`))
				case "/v1/chat/completions":
					body, _ := io.ReadAll(r.Body)
					var obj map[string]any
					_ = json.Unmarshal(body, &obj)
					if v, ok := obj["max_tokens"].(float64); ok {
						gotMT = v
					}
					_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"` + strings.Repeat("摘要内容。", 20) + `"}}]}`))
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			msgs := []map[string]any{
				{"role": "system", "content": "你是摘要器"},
				{"role": "user", "content": strings.Repeat("字", c.chars)},
			}
			if _, err := compactOnce(context.Background(), srv.URL, "", "sess", "m", msgs); err != nil {
				t.Fatalf("compactOnce 报错: %v", err)
			}
			if int(gotMT) != c.wantMT {
				t.Fatalf("发出的 max_tokens=%v 期望 %d", gotMT, c.wantMT)
			}
		})
	}
}

func nctxItoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
