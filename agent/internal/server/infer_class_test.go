// infer_class_test.go —— /infer 档位入站面的判据（queue-class 的接线面）。
//
// 覆盖：缺头 ⇒ cocoon；三档字面量原样进队；闭集外的值 ⇒ 400（✗ 静默降档）；
// 以及「三种 class 各一条 ⇒ 队列的服务序是 interactive → cocoon → batch」
// （端到端走 handleInfer，队列里那三件就是真请求，不是手搓的 qReq）。

package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/shared/prio"
)

func TestInferClass_MissingHeaderIsCocoon(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/infer", strings.NewReader(`{}`))
	if c, code := inferClassOf(req); c != prio.Cocoon || code != "" {
		t.Fatalf("缺头应落 cocoon，实得 (%v,%q)", c, code)
	}
	for _, want := range []prio.Class{prio.Interactive, prio.Cocoon, prio.Batch} {
		req := httptest.NewRequest(http.MethodPost, "/infer", strings.NewReader(`{}`))
		req.Header.Set(inferClassHeader, string(want))
		if c, code := inferClassOf(req); c != want || code != "" {
			t.Fatalf("头 %s 解析成 (%v,%q)，want %v", want, c, code, want)
		}
	}
	// 闭集外 ⇒ 错因（handler 据此回 400），✗ 不落档。
	req = httptest.NewRequest(http.MethodPost, "/infer", strings.NewReader(`{}`))
	req.Header.Set(inferClassHeader, "urgent")
	if _, code := inferClassOf(req); code != inferClassUnknown {
		t.Fatalf("未知档应回 %q，实得 %q", inferClassUnknown, code)
	}
	s := inferServer()
	req = httptest.NewRequest(http.MethodPost, "/infer", strings.NewReader(`{"model":"qwen","messages":[]}`))
	req.Header.Set("X-Auth-Token", "tok")
	req.Header.Set(inferClassHeader, "urgent")
	rec := httptest.NewRecorder()
	s.handleInfer(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("未知档应 400，实得 %d (%s)", rec.Code, rec.Body.String())
	}
	if s.agent.backends.WaitQLen() != 0 {
		t.Fatalf("被拒的请求不得入队，实得长度 %d", s.agent.backends.WaitQLen())
	}
}

// 端到端：三档各一条（batch 先发、interactive 最后发）⇒ 队列服务序必须是
// interactive → cocoon → batch。不起 worker，靠排队超时清场。
func TestInfer_ClassOrderReachesQueue(t *testing.T) {
	t.Setenv("ZERG_INFER_WAIT_TIMEOUT_S", "1")
	s := inferServer()
	order := []string{"batch", "cocoon", "interactive"}
	var wg sync.WaitGroup
	for _, cls := range order {
		wg.Add(1)
		go func(cls string) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/infer", strings.NewReader(`{"model":"qwen","messages":[]}`))
			req.Header.Set("X-Auth-Token", "tok")
			req.Header.Set(inferClassHeader, cls)
			s.handleInfer(httptest.NewRecorder(), req)
		}(cls)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.agent.backends.WaitQLen() != 3 {
		if time.Now().After(deadline) {
			t.Fatalf("三条请求未能全部入队（当前 %d）", s.agent.backends.WaitQLen())
		}
		time.Sleep(5 * time.Millisecond)
	}
	items := s.agent.backends.WaitQPeek()
	want := []string{prio.Interactive.String(), prio.Cocoon.String(), prio.Batch.String()}
	for i, w := range want {
		if items[i].Class != w {
			t.Fatalf("服务序第 %d 项 = %s，want %s（full=%+v）", i, items[i].Class, w, items)
		}
	}
	wg.Wait() // 排队超时（1s）后三条各自 503 返回，不留 goroutine
}
