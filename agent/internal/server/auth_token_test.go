// auth_token_test.go —— 子端鉴权 fail-closed 验收：四格矩阵 + SSE 同口径 + 启动告警。
//
// 背景（2026-11-05）：两处鉴权此前都是 `"" == ""` 直判 ⇒ 子端令牌未配置时无头请求放行。
// 现口径：本端 token 未配置 ⇒ 一律 401；已配置 ⇒ 只有等值 `X-Auth-Token` 头放行。
package server

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/agent/internal/backend"
)

func authServer(token string) *Server {
	return NewServer(NewAgent("node-a", token, nil, backend.NewManager(nil, "node-a"), ""))
}

// callAuthGet 直接调 handler（不经过 mux，与 eggs_endpoint_test.go 同风格），原样返回 body 供判词断言。
func callAuthGet(cfg, target, header string, handler func(*Server) http.HandlerFunc) (int, string) {
	s := authServer(cfg)
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if header != "" {
		req.Header.Set("X-Auth-Token", header)
	}
	rec := httptest.NewRecorder()
	handler(s)(rec, req)
	return rec.Code, rec.Body.String()
}

func eggsHandler(s *Server) http.HandlerFunc   { return s.handleEggs }
func eventsHandler(s *Server) http.HandlerFunc { return s.handleEvents }

// TestAuthToken_FailClosedMatrix 四格：未配置一律 401（有没有头都一样）；已配置只有等值头 200。
func TestAuthToken_FailClosedMatrix(t *testing.T) {
	cases := []struct {
		name       string
		cfg        string
		header     string
		want       int
		wantDenied bool
	}{
		{"①未配置+无头", "", "", http.StatusUnauthorized, true},
		{"②未配置+有头", "", "whatever", http.StatusUnauthorized, true},
		{"③已配置+无头", "tok", "", http.StatusUnauthorized, false},
		{"④已配置+等值头", "tok", "tok", http.StatusOK, false},
		{"⑤空白令牌按未配置", "   ", "whatever", http.StatusUnauthorized, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := callAuthGet(tc.cfg, "/eggs", tc.header, eggsHandler)
			t.Logf("cfg=%q header=%q → HTTP %d body=%s", tc.cfg, tc.header, code, body)
			if code != tc.want {
				t.Fatalf("cfg=%q header=%q 应 %d，实得 %d（body=%q）", tc.cfg, tc.header, tc.want, code, body)
			}
			if tc.wantDenied {
				// 判词必须说清「未配置 ⇒ 拒绝所有请求」且指向配置位置，且不回显任何值。
				for _, want := range []string{authTokenMissingMessage, "token_unconfigured", "TOKEN-CHAIN"} {
					if !strings.Contains(body, want) {
						t.Fatalf("未配置令牌的拒绝判词缺 %q，实得 %q", want, body)
					}
				}
				if strings.Contains(body, "whatever") {
					t.Fatalf("拒绝判词回显了请求头值：%q", body)
				}
			} else if strings.Contains(body, "token_unconfigured") {
				t.Fatalf("已配置令牌的 401 不应用「未配置」判词，实得 %q", body)
			}
			if tc.want == http.StatusOK {
				var out map[string]interface{}
				if err := json.Unmarshal([]byte(body), &out); err != nil {
					t.Fatalf("200 响应应为 JSON：%q", body)
				}
				if _, ok := out["eggs"].([]interface{}); !ok {
					t.Fatalf("200 响应应含 eggs 数组，实得 %v", out)
				}
			}
		})
	}
}

// TestEvents_AuthTokenFailClosed SSE 与普通端点同口径：未配置 ⇒ 401（有头也一样），
// 且 `?token=` 在被禁止的用法之上也不许绕过「未配置」这一条。
func TestEvents_AuthTokenFailClosed(t *testing.T) {
	cases := []struct{ name, header, target string }{
		{"未配置+无头", "", "/events"},
		{"未配置+有头", "whatever", "/events"},
		{"未配置+查询参数", "", "/events?token=whatever"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := callAuthGet("", tc.target, tc.header, eventsHandler)
			if code != http.StatusUnauthorized {
				t.Fatalf("应 401，实得 %d（body=%q）", code, body)
			}
			if !strings.Contains(body, authTokenMissingMessage) {
				t.Fatalf("SSE 拒绝判词应与普通端点同口径，实得 %q", body)
			}
		})
	}
	// 已配置但无头仍 401（回归：不能因为改了未配置分支而放松原判据）
	if code, _ := callAuthGet("tok", "/events", "", eventsHandler); code != http.StatusUnauthorized {
		t.Fatalf("已配置+无头应 401，实得 %d", code)
	}
}

// TestServer_StartupWarnsWhenTokenUnconfigured 启动告警：未配置 ⇒ 喊一次（含判词）；
// 已配置 ⇒ 不喊；任何情况下日志都不得出现令牌值。
func TestServer_StartupWarnsWhenTokenUnconfigured(t *testing.T) {
	prev := log.Writer()
	defer log.SetOutput(prev)
	var buf bytes.Buffer
	log.SetOutput(&buf)

	_ = authServer("")
	out := buf.String()
	if !strings.Contains(out, "启动告警") || !strings.Contains(out, authTokenMissingMessage) {
		t.Fatalf("未配置令牌时启动应告警，实得日志 %q", out)
	}

	buf.Reset()
	_ = authServer("s3cret-value")
	if strings.Contains(buf.String(), authTokenMissingMessage) {
		t.Fatalf("已配置令牌不应告警，实得日志 %q", buf.String())
	}
	if strings.Contains(buf.String(), "s3cret-value") {
		t.Fatalf("日志回显了令牌值：%q", buf.String())
	}
}
