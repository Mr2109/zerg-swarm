// ai_unix_test.go —— P2 · bridge-offline 判据件：断网茧（`net=none`）仍能走模型面。
//
// 本机可验的部分（macOS）：真实的 unix socket ＋ 真实的 HTTP 语义 ＋ 真实的对端复核。
// 不可验的部分（Linux netns / nsjail 的 bind 挂载）在 README 里标 `[X]`，**不在这里假装**。
//
// 六格：
//
//	① socket 面服务 `/health` 与 `/v1/chat/completions`（200 + 内容），文件权限 0600。
//	② **socket 优先**：把 Base 指到一个必然不通的端口，chat 仍成功 ⇒ 证明没走 TCP。
//	③ TCP 面回归：只给 Base（无 socket）⇒ 照旧可用。
//	④ 负控格：错令牌 ⇒ 401（✗ 不因为"来自 socket"就免检）。
//	⑤ 对端复核：unix 对端放行、非回环 TCP 拒（`aiPeerAllowed` 的闭集）。
//	⑥ 两面共存：同一个 broker 上 socket 与 TCP 同时 200。
package cocoon

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// aiTestUpstream — 假上游：`/v1/models` 一个模型 ＋ `/v1/chat/completions` 回固定内容。
func aiTestUpstream(t *testing.T, model, content string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc(aiModelsPath, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"object":"list","data":[{"id":%q}]}`, model)
	})
	mux.HandleFunc(aiChatPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"model":%q,"choices":[{"message":{"content":%q},"finish_reason":"stop"}]}`, model, content)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// aiTestShortDir — 短路径临时目录（unix socket 的 sun_path 只有 ~104 字节，
// `t.TempDir()` 在 macOS 上会轻松超长 ⇒ 用 `/tmp/zc*`）。
func aiTestShortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "zc")
	if err != nil {
		t.Fatalf("建短临时目录: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

// aiUnixFixture — 起一个真 broker（TCP + socket 两面）＋ 一个真上游，返回客户端与 socket 路径。
func aiUnixFixture(t *testing.T) (*AIClient, *Broker, string, string) {
	t.Helper()
	srv := aiTestUpstream(t, "fake-up-model", "pong")
	b := NewBroker(nil)
	b.Ops = nil
	b.AIWarn = io.Discard
	addr, err := b.ListenHTTP(BrokerHTTPOptions{Addr: "127.0.0.1:0", Upstream: srv.URL, Model: "fake-up-model"})
	if err != nil {
		t.Fatalf("ListenHTTP: %v", err)
	}
	sock := filepath.Join(aiTestShortDir(t), AISocketHostFileName)
	if _, err := b.ListenAIUnix(sock); err != nil {
		t.Fatalf("ListenAIUnix: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = b.ServeAIFaces(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Log("ServeAIFaces 没在 3 s 内收工")
		}
		_ = b.Close()
	})
	c := &AIClient{Socket: sock, Base: "http://" + addr, Token: AITokenPlaceholder, Model: "fake-up-model"}
	return c, b, sock, addr
}

// ① socket 面真在服务：/health 与 chat 都要通，且 socket 文件 0600。
func TestAIUnixFaceServesAPI(t *testing.T) {
	c, _, sock, _ := aiUnixFixture(t)
	if c.EndpointKind() != "unix" {
		t.Fatalf("EndpointKind()=%q，want unix（socket 有值必须优先）", c.EndpointKind())
	}
	fi, err := os.Lstat(sock)
	if err != nil {
		t.Fatalf("socket 件不存在: %v", err)
	}
	if fi.Mode()&os.ModeSocket == 0 {
		t.Fatalf("不是 socket 件：%s", fi.Mode())
	}
	if fi.Mode().Perm() != socketPerm {
		t.Fatalf("socket 权限 %04o，want %04o", fi.Mode().Perm(), socketPerm)
	}
	h, herr := c.Health(context.Background())
	if herr != nil {
		t.Fatalf("socket 面 /health 失败（对端复核可能把 unix 当非回环拒了）：%v", herr)
	}
	if !h.OK || h.Model != "fake-up-model" {
		t.Fatalf("/health=%+v，want ok=true model=fake-up-model", h)
	}
	res, cerr := c.Chat(context.Background(), ChatRequest{
		Model:    c.Model,
		Messages: []ChatMessage{{Role: "user", Content: "ping"}},
	})
	if cerr != nil {
		t.Fatalf("socket 面 chat 失败：%v", cerr)
	}
	if res.Content != "pong" || res.Status != 200 {
		t.Fatalf("chat 回了 %+v，want pong/200", res)
	}
	if res.Timing.TotalMs <= 0 {
		t.Fatalf("逐跳耗时没记上：%+v", res.Timing)
	}
}

// ② socket 优先（本判据就是"断网可用"的**本机等价物**）：TCP 那一端根本拨不通，chat 仍成功。
//
// 为什么这条能代替 netns：`net=none` 的效果就是"茧内拨不到宿主的回环 TCP"。
// 这里把 Base 指到一个必然不通的端口，制造同一类"TCP 不可达"环境；socket 若被优先使用，
// 请求就不会受它影响。
func TestAIUnixPreferredWhenTCPUnreachable(t *testing.T) {
	c, _, _, _ := aiUnixFixture(t)
	c.Base = "http://127.0.0.1:1" // 必然 ECONNREFUSED
	res, err := c.Chat(context.Background(), ChatRequest{
		Model:    c.Model,
		Messages: []ChatMessage{{Role: "user", Content: "ping"}},
	})
	if err != nil {
		t.Fatalf("socket 优先 ⇒ 即使 TCP 不通也必须成功，实得 %v", err)
	}
	if res.Content != "pong" {
		t.Fatalf("content=%q，want pong", res.Content)
	}
}

// ③ TCP 面回归：没有 socket 时，老的 base 档照旧（老调用方零改动）。
func TestAITCPFaceStillWorks(t *testing.T) {
	_, _, _, addr := aiUnixFixture(t)
	c := &AIClient{Base: "http://" + addr, Token: AITokenPlaceholder, Model: "fake-up-model"}
	if c.EndpointKind() != "tcp" {
		t.Fatalf("无 socket ⇒ EndpointKind 应为 tcp，实得 %q", c.EndpointKind())
	}
	res, err := c.Chat(context.Background(), ChatRequest{
		Model:    c.Model,
		Messages: []ChatMessage{{Role: "user", Content: "ping"}},
	})
	if err != nil || res.Content != "pong" {
		t.Fatalf("TCP 档回归失败：res=%+v err=%v", res, err)
	}
}

// ④ 负控格：令牌不对 ⇒ 401，且**不得**返回内容（socket 面不是免检通道）。
func TestAIUnixStillRequiresPlaceholder(t *testing.T) {
	c, _, _, _ := aiUnixFixture(t)
	c.Token = "not-the-placeholder"
	res, err := c.Chat(context.Background(), ChatRequest{
		Model:    c.Model,
		Messages: []ChatMessage{{Role: "user", Content: "ping"}},
	})
	if err == nil {
		t.Fatalf("错令牌必须失败，实得 res=%+v", res)
	}
	if res.Status != http.StatusUnauthorized {
		t.Fatalf("状态码 %d，want 401", res.Status)
	}
	if res.Content != "" {
		t.Fatalf("401 不该带回内容：%q", res.Content)
	}
}

// ⑤ 对端复核闭集（单元级，不依赖真监听）。
func TestAIPeerAllowed(t *testing.T) {
	cases := []struct {
		remote string
		want   bool
	}{
		{"@", true}, // unix 对端（Go 的 unix listener 给 "@"）
		{"", true},  // unix 对端（无名字时给空串）
		{"127.0.0.1:5555", true},
		{"[::1]:5555", true},
		{"10.1.2.3:5555", false}, // 非回环 TCP ⇒ 拒
		{"localhost:5555", true},
		{"garbage", false},
	}
	for _, tc := range cases {
		r := &http.Request{RemoteAddr: tc.remote}
		if got := aiPeerAllowed(r); got != tc.want {
			t.Fatalf("aiPeerAllowed(RemoteAddr=%q)=%v，want %v", tc.remote, got, tc.want)
		}
	}
	if aiPeerAllowed(nil) {
		t.Fatal("nil 请求必须拒")
	}
}

// ⑥ 两面共存：同一个 broker 上 socket 与 TCP 同时 200（一条面坏掉不许把另一条带走）。
func TestAIFacesCoexist(t *testing.T) {
	_, _, sock, addr := aiUnixFixture(t)
	for name, c := range map[string]*AIClient{
		"unix": {Socket: sock, Token: AITokenPlaceholder, Model: "fake-up-model"},
		"tcp":  {Base: "http://" + addr, Token: AITokenPlaceholder, Model: "fake-up-model"},
	} {
		h, err := c.Health(context.Background())
		if err != nil || !h.OK {
			t.Fatalf("%s 面 /health 失败：h=%+v err=%v", name, h, err)
		}
	}
}

// ⑦ 没有端点 ⇒ 明确报错（✗ 编一个回环地址）。
func TestAIClientNoEndpoint(t *testing.T) {
	c := &AIClient{Token: AITokenPlaceholder}
	if _, err := c.Chat(context.Background(), ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "x"}}}); err == nil {
		t.Fatal("没有端点必须报错")
	} else if !strings.Contains(err.Error(), "没有可用端点") {
		t.Fatalf("错误串要点名端点缺失，实得 %v", err)
	}
	// 拨一个真地址（不走网络）只为确认 urlFor 的分支：base 有值即成立。
	if u, err := (&AIClient{Base: "http://127.0.0.1:9"}).urlFor(aiChatPathClient); err != nil || u != "http://127.0.0.1:9"+aiChatPathClient {
		t.Fatalf("urlFor(base)=%q err=%v", u, err)
	}
	if u, err := (&AIClient{Socket: "/tmp/x.sock"}).urlFor(aiChatPathClient); err != nil || !strings.HasPrefix(u, "http://"+aiUnixURLHost) {
		t.Fatalf("urlFor(socket)=%q err=%v", u, err)
	}
}
