// ai_hops_test.go —— P2 · bridge-latency 判据件：逐跳耗时必须**真的分开量**且能带回来。
//
// 四格：
//
//	① broker 把三段耗时写进 `X-Zerg-Hop-*`（上游拨号 / 读回包 / 总计），且都 > 0；
//	② 客户端把这些头解析进 `Timing`（不是只报一个总数）；
//	③ 三段满足序关系（upstream ≤ total、read ≤ total）—— 防止"随手填个数"；
//	④ 上游慢 ⇒ 上游那一跳跟着涨（**可归因**：慢在哪一跳能读出来，而不是"整体有点慢"）。
package cocoon

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// aiSlowUpstream — 假上游：`/v1/models` 恒一模型；chat 先睡 `delay` 再回（模拟解码耗时）。
func aiSlowUpstream(t *testing.T, model string, delay time.Duration) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc(aiModelsPath, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[{"id":%q}]}`, model)
	})
	mux.HandleFunc(aiChatPath, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"model":%q,"choices":[{"message":{"content":"ok"}}]}`, model)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func aiHopsFixture(t *testing.T, delay time.Duration) *AIClient {
	t.Helper()
	srv := aiSlowUpstream(t, "hop-model", delay)
	b := NewBroker(nil)
	b.Ops = nil
	b.AIWarn = discardWriter{}
	if _, err := b.ListenHTTP(BrokerHTTPOptions{Addr: "127.0.0.1:0", Upstream: srv.URL, Model: "hop-model"}); err != nil {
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
		<-done
		_ = b.Close()
	})
	return &AIClient{Socket: sock, Token: AITokenPlaceholder, Model: "hop-model"}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

func TestAIHopHeadersRoundTrip(t *testing.T) {
	c := aiHopsFixture(t, 30*time.Millisecond)
	res, err := c.Chat(context.Background(), ChatRequest{
		Model:    "hop-model",
		Messages: []ChatMessage{{Role: "user", Content: "ping"}},
	})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	tm := res.Timing
	// ① broker 三段都写了（>0）
	if tm.BrokerUpstreamMs <= 0 || tm.BrokerReadMs <= 0 || tm.BrokerTotalMs <= 0 {
		t.Fatalf("broker 逐跳头缺失或为 0：%+v", tm)
	}
	// ② 客户端侧也有三个数（本端建连/首字节/总）
	if tm.DialMs <= 0 || tm.FirstByteMs <= 0 || tm.TotalMs <= 0 {
		t.Fatalf("本端逐跳没记上：%+v", tm)
	}
	// ③ 序关系：子集不许超过全集（防"随手填个数"）
	if tm.BrokerUpstreamMs > tm.BrokerTotalMs+1 {
		t.Fatalf("broker upstream(%.1f) > total(%.1f)", tm.BrokerUpstreamMs, tm.BrokerTotalMs)
	}
	if tm.BrokerReadMs > tm.BrokerTotalMs+1 {
		t.Fatalf("broker read(%.1f) > total(%.1f)", tm.BrokerReadMs, tm.BrokerTotalMs)
	}
	if tm.FirstByteMs > tm.TotalMs+1 {
		t.Fatalf("本端 ttfb(%.1f) > total(%.1f)", tm.FirstByteMs, tm.TotalMs)
	}
	// ④ 上游那一跳 ≥ 注入的 sleep（可归因：慢在上游就该在上游那格看见）
	if tm.BrokerUpstreamMs < float64(30*time.Millisecond)/float64(time.Millisecond) {
		t.Fatalf("上游注入 30 ms，但 broker 报的 upstream=%.1f ms ⇒ 这一跳没量到上游",
			tm.BrokerUpstreamMs)
	}
}

// 慢上游 vs 快上游：上游那一跳必须跟着涨（同一个 broker，只改上游延迟）。
func TestAIHopAttributionTracksUpstream(t *testing.T) {
	fast := aiHopsFixture(t, time.Millisecond)
	slow := aiHopsFixture(t, 60*time.Millisecond)
	get := func(c *AIClient) float64 {
		res, err := c.Chat(context.Background(), ChatRequest{
			Model:    "hop-model",
			Messages: []ChatMessage{{Role: "user", Content: "ping"}},
		})
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		return res.Timing.BrokerUpstreamMs
	}
	f, s := get(fast), get(slow)
	if s <= f {
		t.Fatalf("慢上游的 broker·upstream（%.1f ms）应当大于快上游（%.1f ms）", s, f)
	}
	if s-f < 40 {
		t.Fatalf("差 %.1f ms < 注入的 59 ms 差（量法可能有偏差，但不该差这么多）", s-f)
	}
}
