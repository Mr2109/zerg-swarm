// chat_refine_model_test.go — HTTP ModelCall 的四条判据（httptest，不联网、不碰真端点）：
//
//  1. 正常返还 content（且请求形态对：路径 / 两个令牌头 / model / max_tokens / 非流式）；
//  2. 非 2xx 报错，带状态码，且响应体截到 ≤200 字（不回灌整段）；
//  3. 超时生效（errors.Is(err, context.DeadlineExceeded) 可用）；
//  4. 令牌不进错误串（上游回显 / 传输层错误 / 令牌文件缺失三条路径各验一次，
//     并连带验令牌文件**路径**也不进错误串）。
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// refineModelTestToken — 假令牌：形状足够独特，任何错误串里出现都能被 grep 到。
const refineModelTestToken = "sk-test-REFINEMODEL-7f3c9a-DO-NOT-LEAK"

// refineModelTokenFile — 在 t.TempDir() 落一个令牌文件，返回其路径。
func refineModelTokenFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "refine-token")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("写令牌文件：%v", err)
	}
	return p
}

// TestHTTPModelCallReturnsContent — 正常路径：content 原样带回，请求形态对齐仓内口径。
func TestHTTPModelCallReturnsContent(t *testing.T) {
	const want = "MEMORY: 回顾走 HTTP 时令牌只从文件读"
	var gotReq refineModelRequest
	var gotAuth, gotXAuth, gotPath, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotXAuth = r.Header.Get("Authorization"), r.Header.Get("X-Auth-Token")
		gotPath, gotMethod = r.URL.Path, r.Method
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotReq)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"m","choices":[{"message":{"content":"`+want+`"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()

	// 令牌文件带 `Bearer ` 前缀与行尾换行：手抄的令牌文件长这样，须被容忍。
	call := NewHTTPModelCall(ModelCallOptions{
		BaseURL:   srv.URL,
		Model:     "test-model",
		TokenFile: refineModelTokenFile(t, "  Bearer "+refineModelTestToken+"\n"),
		MaxTokens: 777,
		Timeout:   5 * time.Second,
	})

	out, err := call(context.Background(), "请回顾这段对话")
	if err != nil {
		t.Fatalf("正常响应不该报错：%v", err)
	}
	if out != want {
		t.Fatalf("content 应原样带回，实得 %q", out)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/chat/completions" {
		t.Fatalf("请求形态应为 POST /v1/chat/completions，实得 %s %s", gotMethod, gotPath)
	}
	if gotAuth != "Bearer "+refineModelTestToken || gotXAuth != refineModelTestToken {
		t.Fatalf("令牌头不对：Authorization=%q X-Auth-Token=%q", gotAuth, gotXAuth)
	}
	if gotReq.Model != "test-model" || gotReq.MaxTokens != 777 {
		t.Fatalf("请求体不对：model=%q max_tokens=%d", gotReq.Model, gotReq.MaxTokens)
	}
	if gotReq.Stream {
		t.Fatalf("回顾要整段产出，不该请求流式")
	}
	if len(gotReq.Messages) != 1 || gotReq.Messages[0].Role != "user" || gotReq.Messages[0].Content != "请回顾这段对话" {
		t.Fatalf("messages 不对：%+v", gotReq.Messages)
	}
}

// TestHTTPModelCallNon2xx — 非 2xx：错误带状态码，响应体截到 ≤200 字（不回灌整段）。
func TestHTTPModelCallNon2xx(t *testing.T) {
	long := strings.Repeat("上游把请求体整段回显出来了", 60) // 600 字
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "boom: "+long)
	}))
	defer srv.Close()

	call := NewHTTPModelCall(ModelCallOptions{
		BaseURL:   srv.URL,
		Model:     "test-model",
		TokenFile: refineModelTokenFile(t, refineModelTestToken),
	})
	_, err := call(context.Background(), "p")
	if err == nil {
		t.Fatal("非 2xx 应报错")
	}
	msg := err.Error()
	if !strings.Contains(msg, "500") {
		t.Fatalf("错误串应带状态码，实得 %q", msg)
	}
	if !strings.Contains(msg, "boom") {
		t.Fatalf("错误串应带响应体摘要，实得 %q", msg)
	}
	// 截断到 ≤200 字：冒号之后的那一段单独量。
	i := strings.LastIndex(msg, "：")
	if i < 0 {
		t.Fatalf("错误串形态不对：%q", msg)
	}
	snippet := msg[i+len("："):]
	if n := utf8.RuneCountInString(snippet); n > refineModelErrSnippetRunes {
		t.Fatalf("响应片段 %d 字，超上限 %d：%q", n, refineModelErrSnippetRunes, snippet)
	}
	if strings.Contains(msg, strings.Repeat("回显出来了", 60)) {
		t.Fatalf("整段响应体被回灌进错误串了：%q", msg)
	}
	if strings.ContainsAny(msg, "\n\r\t") {
		t.Fatalf("错误串应是单行：%q", msg)
	}
}

// TestHTTPModelCallTimeout — 超时生效：ctx deadline 先到，尽快返回，且哨兵错误可判。
func TestHTTPModelCallTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"迟到"}}]}`)
	}))
	defer srv.Close()

	call := NewHTTPModelCall(ModelCallOptions{
		BaseURL:   srv.URL,
		Model:     "test-model",
		TokenFile: refineModelTokenFile(t, refineModelTestToken),
		Timeout:   60 * time.Millisecond,
	})
	start := time.Now()
	_, err := call(context.Background(), "p")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("上游超时应报错")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("超时错误应可 errors.Is(context.DeadlineExceeded) 判定，实得 %v", err)
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("超时应在 %s 附近生效，实际耗时 %s", 60*time.Millisecond, elapsed)
	}
}

// TestHTTPModelCallTokenNeverInError — 令牌与令牌文件路径都不许出现在错误串里。
//
// 三条失败路径各打一次：上游回显请求（含令牌）、传输层断开、令牌文件缺失。
func TestHTTPModelCallTokenNeverInError(t *testing.T) {
	// ① 上游把 Authorization 原样回显进错误体（真实世界 5xx 的常见形态）。
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "bad token: "+r.Header.Get("Authorization")+
			" / X-Auth-Token="+r.Header.Get("X-Auth-Token"))
	}))
	defer echo.Close()

	// ② 传输层断开：请求 URL 在 *url.Error 里，端口关掉后再打。
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	// ③ 令牌文件缺失：*os.PathError 自带完整路径，绝不能被 %w 出去。
	missingPath := filepath.Join(t.TempDir(), "no-such-token-file")

	tokenFile := refineModelTokenFile(t, refineModelTestToken)
	cases := []struct {
		name string
		opts ModelCallOptions
	}{
		{"上游回显令牌", ModelCallOptions{BaseURL: echo.URL, Model: "m", TokenFile: tokenFile}},
		{"传输层错误", ModelCallOptions{BaseURL: deadURL, Model: "m", TokenFile: tokenFile, Timeout: 2 * time.Second}},
		{"令牌文件缺失", ModelCallOptions{BaseURL: echo.URL, Model: "m", TokenFile: missingPath}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewHTTPModelCall(tc.opts)(context.Background(), "p")
			if err == nil {
				t.Fatal("该条路径应报错")
			}
			msg := err.Error()
			if strings.Contains(msg, refineModelTestToken) {
				t.Fatalf("令牌进了错误串：%q", msg)
			}
			if strings.Contains(msg, "Bearer sk-") || strings.Contains(msg, "Bearer "+refineModelTestToken) {
				t.Fatalf("Bearer 形态的令牌进了错误串：%q", msg)
			}
			if strings.Contains(msg, missingPath) || strings.Contains(msg, "/no-such-token-file") {
				t.Fatalf("令牌文件路径进了错误串：%q", msg)
			}
			if !strings.Contains(msg, "回顾模型") {
				t.Fatalf("错误串应可辨识来源，实得 %q", msg)
			}
		})
	}
}

// TestHTTPModelCallEmptyContent — 空 content 按失败处理（绝不拿 prompt 顶上）。
func TestHTTPModelCallEmptyContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"   "},"finish_reason":"length"}]}`)
	}))
	defer srv.Close()

	_, err := NewHTTPModelCall(ModelCallOptions{
		BaseURL:   srv.URL,
		Model:     "m",
		TokenFile: refineModelTokenFile(t, refineModelTestToken),
	})(context.Background(), "原始提示词")
	if err == nil {
		t.Fatal("空内容应报错")
	}
	if !strings.Contains(err.Error(), "空内容") || !strings.Contains(err.Error(), "length") {
		t.Fatalf("错误串应说明空内容与 finish_reason，实得 %q", err.Error())
	}
	if strings.Contains(err.Error(), "原始提示词") {
		t.Fatalf("错误串不该回灌 prompt：%q", err.Error())
	}
}

// TestHTTPModelCallConfigGuards — 装配错在第一次调用时以 error 返回（签名不允许构造期报错）。
func TestHTTPModelCallConfigGuards(t *testing.T) {
	tok := refineModelTokenFile(t, refineModelTestToken)
	cases := []struct {
		name string
		opts ModelCallOptions
		want string
	}{
		{"缺 model", ModelCallOptions{BaseURL: "http://127.0.0.1:1", TokenFile: tok}, "model"},
		{"缺令牌文件", ModelCallOptions{BaseURL: "http://127.0.0.1:1", Model: "m"}, "令牌文件"},
		{"缺 BaseURL", ModelCallOptions{Model: "m", TokenFile: tok}, "BaseURL"},
		{"非 http 协议", ModelCallOptions{BaseURL: "file:///tmp/x", Model: "m", TokenFile: tok}, "http"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewHTTPModelCall(tc.opts)(context.Background(), "p")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("应报含 %q 的错，实得 %v", tc.want, err)
			}
		})
	}
}
