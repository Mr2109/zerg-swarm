package engine

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// http 档：状态码对 ⇒ 就绪。
func TestProbeHTTPOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer srv.Close()
	spec := &EngineSpec{ID: "x", Ready: ReadySpec{Kind: ReadyHTTP, URL: srv.URL, ExpectStatus: 200}}
	if err := Probe(spec, PlaceholderCtx{}, 2*time.Second); err != nil {
		t.Fatalf("200 判不就绪：%v", err)
	}
}

// http 档：状态码不对 ⇒ 不就绪，且错误里带真实码（排障要看这个）。
func TestProbeHTTPWrongStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
	}))
	defer srv.Close()
	spec := &EngineSpec{ID: "x", Ready: ReadySpec{Kind: ReadyHTTP, URL: srv.URL, ExpectStatus: 200}}
	err := Probe(spec, PlaceholderCtx{}, 300*time.Millisecond)
	if err == nil {
		t.Fatal("400 被判就绪")
	}
	if !strings.Contains(err.Error(), "400") {
		t.Fatalf("错误里没带真实状态码：%v", err)
	}
}

// expect_status=0 ⇒ 任意 2xx 都算过。
func TestProbeHTTPAny2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(204)
	}))
	defer srv.Close()
	spec := &EngineSpec{ID: "x", Ready: ReadySpec{Kind: ReadyHTTP, URL: srv.URL}}
	if err := Probe(spec, PlaceholderCtx{}, 2*time.Second); err != nil {
		t.Fatalf("204 应算就绪：%v", err)
	}
}

// tcp 档：能建连 ⇒ 就绪（用于没有 HTTP 面的引擎）。
func TestProbeTCPOK(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("起监听失败：%v", err)
	}
	defer ln.Close()
	spec := &EngineSpec{ID: "x", Ready: ReadySpec{Kind: ReadyTCP, URL: ln.Addr().String()}}
	if err := Probe(spec, PlaceholderCtx{}, 2*time.Second); err != nil {
		t.Fatalf("能建连却判不就绪：%v", err)
	}
}

// tcp 档：连不上 ⇒ 不就绪。
func TestProbeTCPFail(t *testing.T) {
	spec := &EngineSpec{ID: "x", Ready: ReadySpec{Kind: ReadyTCP, URL: "127.0.0.1:1"}}
	if err := Probe(spec, PlaceholderCtx{}, 300*time.Millisecond); err == nil {
		t.Fatal("连不上却判就绪")
	}
}

// cmd 档：命令成功 ⇒ 就绪；失败 ⇒ 不就绪。
func TestProbeCmd(t *testing.T) {
	okSpec := &EngineSpec{ID: "x", Ready: ReadySpec{Kind: ReadyCmd, URL: "true"}}
	if err := Probe(okSpec, PlaceholderCtx{}, 2*time.Second); err != nil {
		t.Fatalf("true 应算就绪：%v", err)
	}
	badSpec := &EngineSpec{ID: "x", Ready: ReadySpec{Kind: ReadyCmd, URL: "false"}}
	if err := Probe(badSpec, PlaceholderCtx{}, 300*time.Millisecond); err == nil {
		t.Fatal("false 却判就绪")
	}
}

// 占位符要在 ready.url 里生效（{port} 这类）。
func TestProbeExpandsPlaceholder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	spec := &EngineSpec{ID: "x", Ready: ReadySpec{Kind: ReadyHTTP, URL: "http://127.0.0.1:{port}/health", ExpectStatus: 200}}
	if err := Probe(spec, PlaceholderCtx{Port: port}, 2*time.Second); err != nil {
		t.Fatalf("占位符没展开：%v", err)
	}
}
