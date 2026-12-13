package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// 起一台假子端：返回给定 backend_state / healthy / model。
func fakeStation(t *testing.T, state string, healthy bool, model string) (host string, port int, stop func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"machine":       "fake",
			"healthy":       healthy,
			"backend_state": state,
			"model":         model,
		})
	}))
	h, p, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		srv.Close()
		t.Fatalf("解析 httptest 地址失败：%v", err)
	}
	port, _ = strconv.Atoi(p)
	return h, port, srv.Close
}

// GAP-20261212-10（2026-12-13）：派单前探活三态。
func TestProbeStationReady(t *testing.T) {
	// ① ready 且模型对得上 ⇒ 通过
	h1, p1, stop1 := fakeStation(t, "ready", true, "qwen38")
	defer stop1()
	if ok, why := probeStationReady("m-ready", h1, p1, "qwen38"); !ok {
		t.Fatalf("ready 机应通过，实际拒绝：%s", why)
	}

	// ② backend_state=loading ⇒ 拒绝，且原因里点名 backend_state
	h2, p2, stop2 := fakeStation(t, "loading", true, "qwen38")
	defer stop2()
	ok2, why2 := probeStationReady("m-loading", h2, p2, "qwen38")
	if ok2 {
		t.Fatalf("loading 机不该放行")
	}
	if !strings.Contains(why2, "backend_state") {
		t.Errorf("拒绝原因应点名 backend_state，实际：%q", why2)
	}

	// ③ 端口关着 ⇒ 拒绝，且原因是"探活失败"
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("拿不到空端口：%v", err)
	}
	deadPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	ok3, why3 := probeStationReady("m-dead", "127.0.0.1", deadPort, "")
	if ok3 {
		t.Fatalf("连不上的机不该放行")
	}
	if !strings.Contains(why3, "探活失败") {
		t.Errorf("拒绝原因应含「探活失败」，实际：%q", why3)
	}

	// ④ 模型对不上 ⇒ 拒绝（现载 ≠ 想要）
	h4, p4, stop4 := fakeStation(t, "ready", true, "other-model")
	defer stop4()
	if ok4, why4 := probeStationReady("m-mismatch", h4, p4, "qwen38"); ok4 {
		t.Fatalf("模型不一致不该放行，实际通过")
	} else if !strings.Contains(why4, "现载") {
		t.Errorf("原因应点名现载模型，实际：%q", why4)
	}
}

// stationServing 白名单：空串与 ready 类算能服务，其它一律不算。
func TestStationServing(t *testing.T) {
	for _, s := range []string{"", "ready", "READY", "loaded", "running", "serving", "idle_armed", "idle"} {
		if !stationServing(s) {
			t.Errorf("stationServing(%q) 应为 true", s)
		}
	}
	for _, s := range []string{"loading", "error", "crashed", "starting"} {
		if stationServing(s) {
			t.Errorf("stationServing(%q) 应为 false", s)
		}
	}
}
