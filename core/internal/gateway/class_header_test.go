package gateway

// class_header_test.go —— queue-class 的**跨机一跳**：档位头（X-Zerg-Class）必须原样到子端。
//
// 为什么这条在网关验：档位的**落点**是子端等待队列（引擎侧做不了请求级优先），而请求必经
// 网关这一跳。网关若把它吃掉，子端实现得再对也永远只看到 cocoon —— 这种「实现了但到不了」
// 最难查（两端各自的单测都是绿的）。
//
// 两条判据：
//  ① 客户端带了 ⇒ 子端收到**同一个值**（网关不归一化、不改写、不校验闭集 —— 闭集判定
//     在子端入站面，那里能回 400 点名）；
//  ② 客户端没带 ⇒ 网关**不补缺省**（补 cocoon 会把「缺省档」变成事实来源：将来改 Q-F
//     得改两处，且从线上请求里再也看不出「调用方到底说了没有」）。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// classProbe —— 记录子端实际收到的档位头（空串 = 没带这个头）。
type classProbe struct {
	mu   sync.Mutex
	seen []string
}

func (p *classProbe) record(v string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seen = append(p.seen, v)
}

func (p *classProbe) values() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.seen...)
}

// classProbeGateway —— 假子端（/infer 记头并回 200）+ 只指向它的网关；返回网关与子端基址。
func classProbeGateway(t *testing.T) (*Gateway, *classProbe, string) {
	t.Helper()
	probe := &classProbe{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/infer" {
			probe.record(r.Header.Get("X-Zerg-Class"))
			io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
			return
		}
		io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(srv.Close)
	return newForwardTestGateway(t, srv), probe, srv.URL
}

var classTestBody = []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`)

func TestForwardToBackend_PassesClassHeaderVerbatim(t *testing.T) {
	g, probe, base := classProbeGateway(t)
	route := &RouteResult{Host: "node-a", URL: base + "/infer"}
	h := http.Header{}
	h.Set("X-Zerg-Class", "interactive")

	resp, err := g.forwardToBackend(context.Background(), route, "/v1/chat/completions", classTestBody, h, nil)
	if err != nil {
		t.Fatalf("转发失败: %v", err)
	}
	defer resp.Body.Close()
	if got := probe.values(); len(got) != 1 || got[0] != "interactive" {
		t.Fatalf("子端收到的档位头 = %v，want [interactive]（网关不许吃掉/改写它）", got)
	}
}

func TestForwardToBackend_DoesNotInventClassHeader(t *testing.T) {
	g, probe, base := classProbeGateway(t)
	route := &RouteResult{Host: "node-a", URL: base + "/infer"}

	resp, err := g.forwardToBackend(context.Background(), route, "/v1/chat/completions", classTestBody, http.Header{}, nil)
	if err != nil {
		t.Fatalf("转发失败: %v", err)
	}
	defer resp.Body.Close()
	if got := probe.values(); len(got) != 1 || got[0] != "" {
		t.Fatalf("客户端没带档位头时网关补了 %v —— 缺省档是子端的权（Q-F），网关不许造事实", got)
	}
}
