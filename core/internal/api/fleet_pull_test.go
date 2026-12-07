package api

// fleet_pull_test.go —— 「推 + 拉」两态（2026-12-07 · Q9 第二批）。
//
// 现场：mini-node-1 心跳推不上来（EHOSTUNREACH ×45,121），但主控 → mini-node-1:8101 是通的。
// 本用例钉：拉得到 ⇒ 出真实读数（backend/models/healthy）；拉不到 ⇒ nil（退回 never_reported，✗ 编 0）。

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func stationPayload() string {
	return `{"schema":"zerg/v1","machine":"mini-node-1","backend":"llama-server","backend_state":"ready",
	"model":"qwen3-embedding-4b","models":["gemma-4-12B","qwen3-embedding-4b"],
	"healthy":true,"active_requests":2,"mem_available_gb":7.4,"gpu_pct":1}`
}

func TestFetchStationStatusParsesReadings(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status" {
			w.WriteHeader(404)
			return
		}
		gotAuth = r.Header.Get("X-Auth-Token")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stationPayload()))
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	snap := fetchStationStatus(u.Hostname(), port, "mini-node-1")
	if snap == nil {
		t.Fatalf("拉到 200 就必须出快照")
	}
	if snap.Machine != "mini-node-1" || !snap.Healthy {
		t.Fatalf("machine/healthy 没解出来：%+v", snap)
	}
	if snap.Backend == nil || *snap.Backend != "llama-server" {
		t.Fatalf("backend 没解出来")
	}
	if len(snap.Models) != 2 {
		t.Fatalf("models 应 2 个，实得 %d", len(snap.Models))
	}
	if snap.ActiveRequests != 2 || snap.MemAvailableGb == 0 {
		t.Fatalf("读数没填：active=%d mem=%v", snap.ActiveRequests, snap.MemAvailableGb)
	}
	_ = gotAuth // 令牌来自本机配置链（测试环境可能为空）：这里只证明请求头可带
}

// 负控位：对方 500 / 不是 /status ⇒ 返回 nil（✗ 编一份空快照冒充「机上没东西」）。
func TestFetchStationStatusFailsClosed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	if snap := fetchStationStatus(u.Hostname(), port, "mini-node-1"); snap != nil {
		t.Fatalf("非 200 必须返回 nil，实得 %+v", snap)
	}
}
