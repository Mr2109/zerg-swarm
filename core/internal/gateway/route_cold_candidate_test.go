package gateway

import (
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/resources"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

// 判据（GAP-20261123-06）：冷候选不许被前置过滤丢掉。
//
// 实测病态：两台同模型、一台驻留一台声明未驻留 ⇒ `route_filter` 直接把冷机 drop，
// 于是「热机忙 → 冷机冷启」这一档在网关侧从未存在（两路对话全落一台）。
func TestRouteKeepsColdCandidate(t *testing.T) {
	g := evTestGateway(t,
		store.HeartbeatRequest{Machine: "node-a", Resident: []resources.ResidentEntry{resident("m", 20, 0, true, 0)}, Healthy: true},
		store.HeartbeatRequest{Machine: "node-b", Healthy: true, Models: []string{"m"}}, // 只声明、未驻留
	)
	evOn, keep, ev, _ := g.routeEvidenceFilter("m", g.config.Models["m"])
	if !evOn {
		t.Fatal("有 resident 时应启用证据过滤")
	}
	if !keep["node-a"] {
		t.Fatal("驻留机必须保留")
	}
	if !keep["node-b"] {
		t.Fatalf("冷候选被丢掉了（ev=%v）⇒ 冷启档不存在", ev["node-b"])
	}
}

// 判据：热机「忙」时，空闲的冷机必须能赢（tier 序：热闲 0 < 冷闲 5 < 热忙 10）。
func TestRoutePrefersIdleColdOverBusyResident(t *testing.T) {
	g := evTestGateway(t,
		store.HeartbeatRequest{Machine: "node-a", Resident: []resources.ResidentEntry{resident("m", 20, 0, true, 0)}, Healthy: true, ActiveRequests: 1},
		store.HeartbeatRequest{Machine: "node-b", Healthy: true, ActiveRequests: 0, Models: []string{"m"}},
	)
	t.Setenv("ZERG_ROUTE_PIN_UNAVAILABLE", "")
	// 单槽机器（parallelSlots 默认 1）⇒ node-a active=1 即忙
	coldStartFn = func(_ *Gateway, _, host string) bool {
		if host != "node-b" {
			t.Fatalf("应选冷机 node-b，实际去冷启 %s", host)
		}
		return true
	}
	defer func() { coldStartFn = nil }()

	res, err := g.pickRoute("m", "", "")
	if err != nil {
		t.Fatalf("热机忙、冷机闲时应能选冷机，实际报错: %v", err)
	}
	if res.Host != "node-b" {
		t.Fatalf("应选空闲冷机 node-b，实际 %s", res.Host)
	}
}

// 判据：派发后同刻第二路不许再压同一台（心跳滞后期间靠本机派发记录挡住）。
func TestDispatchLeaseBlocksSecondPick(t *testing.T) {
	g := evTestGateway(t,
		store.HeartbeatRequest{Machine: "node-a", Resident: []resources.ResidentEntry{resident("m", 20, 0, true, 0)}, Healthy: true},
		store.HeartbeatRequest{Machine: "node-b", Resident: []resources.ResidentEntry{resident("m", 20, 0, true, 0)}, Healthy: true},
	)
	g.markDispatched("node-a")
	if !g.dispatchBusy("node-a") {
		t.Fatal("刚派发的机器应判忙")
	}
	if g.dispatchBusy("node-b") {
		t.Fatal("未派发的机器不该判忙")
	}
	// 窗口过期后可再选
	old := routeDispatchLease
	routeDispatchLease = time.Millisecond
	defer func() { routeDispatchLease = old }()
	time.Sleep(5 * time.Millisecond)
	if g.dispatchBusy("node-a") {
		t.Fatal("窗口过期后不该再判忙")
	}
}

// 负控：本机派发记录不能凭空把「有写权限的机器」放行——它只影响路由排序，不影响能力硬门。
func TestDispatchLeaseDoesNotBypassCapabilityGate(t *testing.T) {
	g := evTestGateway(t,
		store.HeartbeatRequest{Machine: "node-a", Resident: []resources.ResidentEntry{resident("m", 20, 0, true, 0)}, Healthy: true},
	)
	g.markDispatched("node-a")
	// 能力硬门：要求一个没人证过的能力 ⇒ 仍然必须拒绝
	if _, err := g.pickRoute("m", "", "", "vision-no-evidence"); err == nil {
		t.Fatal("派发记录不得绕过能力硬门")
	}
}
