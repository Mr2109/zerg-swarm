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

// TestEggReadyByProbe_TrustsSubendState —— 2026-11-29（GAP-20261129-08 第二处）重定的契约。
//
// 旧契约（本用例原名 RejectsGhostEngine）：主控**自己拨一次**引擎端口，拨不通就判死。
// 它要求「主控能拨到引擎端口」，而引擎只绑 127.0.0.1（pc01 实测 `rustingstrata LISTEN 127.0.0.1:9000`）
// ⇒ 跨机拨必然失败 ⇒ 健康引擎被判成幽灵 ⇒ route_pin 每次回落装载路径。
//
// 防幽灵的能力没丢，它已经下沉到**唯一能拨通的地方**：
//
//	agent/internal/server/eggs_endpoint.go 的 applyEggPortLiveness
//	  · pid 不活 ⇒ state=stale (pid_dead)
//	  · 本机拨 127.0.0.1:<port> 不通 ⇒ state=stale (port_unreachable)
//
// 所以 `state=ready` 本身就是「pid 活 + 端口通」的双证结论，主控只需信它。
// 本用例改成锁**新契约**，同时把「非 ready 必须判不可用」这条牙保住。
func TestEggReadyByProbe_TrustsSubendState(t *testing.T) {
	// 造一个确定没人听的端口：先 listen 再关掉
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadPort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	mkGateway := func(state string) *Gateway {
		port := deadPort
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/eggs" {
				w.WriteHeader(404)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"eggs": []map[string]any{
					{"model": "m1", "state": state, "port": port},
				},
			})
		}))
		t.Cleanup(srv.Close)
		u := strings.TrimPrefix(srv.URL, "http://")
		i := strings.LastIndex(u, ":")
		return &Gateway{
			config: &config.FleetConfig{Fleet: map[string]config.FleetNode{
				"node-a": {Host: u[:i], Port: atoi(u[i+1:])},
			}},
			authToken: "t",
			client:    &http.Client{Timeout: 5 * time.Second},
		}
	}

	// ① state=ready ⇒ 可用。**即使主控自己拨这个端口拨不通**（正是跨机绑定回环的场景）
	if !mkGateway("ready").eggReadyByProbe("m1", "node-a") {
		t.Fatal("state=ready 已含子端双证（pid + 本机回环探通）⇒ 必须判可用；" +
			"主控再拨远端端口既多余、又必然失败（GAP-20261129-08）")
	}

	// ② 牙：非 ready（stale/loading/空）⇒ 一律不可用
	for _, st := range []string{"stale", "loading", ""} {
		if mkGateway(st).eggReadyByProbe("m1", "node-a") {
			t.Fatalf("state=%q 必须判不可用（不可用要判死这条牙不许丢）", st)
		}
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
