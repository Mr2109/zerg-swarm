package gateway

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
)

// TestEnginePortAlive —— 端口探活本身：有人在听 ⇒ true；没人听 ⇒ false。
func TestEnginePortAlive(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	defer ln.Close()

	if !enginePortAlive("127.0.0.1", addr.Port) {
		t.Fatalf("端口 %d 正在 listen，探活应 true", addr.Port)
	}
	// 关掉后再探：必须 false
	ln.Close()
	time.Sleep(50 * time.Millisecond)
	if enginePortAlive("127.0.0.1", addr.Port) {
		t.Fatalf("端口 %d 已关闭，探活仍 true —— 那就会继续复用幽灵引擎", addr.Port)
	}
}

// TestEggReadyByProbe_RejectsGhostEngine —— 账本说 ready、端口却拒连 ⇒ 必须判「不可用」。
//
// 事故（2026-11-21 edge-node 实测）：引擎 pid 还在、`/eggs` 回 state=ready，但引擎端口连接被拒。
// 网关原先只信 state ⇒ 一路把它当 ready 复用：`agent load` 幂等空转、`egg run` 复用幽灵 pid、
// `egg doctor` 拿账本自校还判「一致」，只有人肉 stop+run 才能恢复。
func TestEggReadyByProbe_RejectsGhostEngine(t *testing.T) {
	// 拿一个确定没人听的端口：先 listen 再关掉
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadPort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/eggs" {
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"eggs": []map[string]any{
				{"model": "ghost-model", "state": "ready", "port": deadPort},
			},
		})
	}))
	defer srv.Close()

	u := strings.TrimPrefix(srv.URL, "http://")
	i := strings.LastIndex(u, ":")
	g := &Gateway{
		config: &config.FleetConfig{Fleet: map[string]config.FleetNode{
			"node-a": {Host: u[:i], Port: atoi(u[i+1:])},
		}},
		authToken: "t",
		client:    &http.Client{Timeout: 5 * time.Second},
	}

	if g.eggReadyByProbe("ghost-model", "node-a") {
		t.Fatal("账本 ready 但引擎端口拒连 ⇒ 必须判不可用（否则继续复用幽灵引擎）")
	}

	// 对照：端口真在听时应当 true
	live, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	go func() {
		for {
			c, err := live.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	livePort := live.Addr().(*net.TCPAddr).Port
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"eggs": []map[string]any{{"model": "live-model", "state": "ready", "port": livePort}},
		})
	}))
	defer srv2.Close()
	u2 := strings.TrimPrefix(srv2.URL, "http://")
	i2 := strings.LastIndex(u2, ":")
	g2 := &Gateway{
		config: &config.FleetConfig{Fleet: map[string]config.FleetNode{
			"node-a": {Host: u2[:i2], Port: atoi(u2[i2+1:])},
		}},
		authToken: "t",
		client:    &http.Client{Timeout: 5 * time.Second},
	}
	if !g2.eggReadyByProbe("live-model", "node-a") {
		t.Fatal("端口真在听时应当判可用")
	}
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}
