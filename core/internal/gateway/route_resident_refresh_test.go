// route_resident_refresh_test.go —— 「子端已 ready、主控账还没刷新」这条空窗的判据件（2026-11-06）。
//
// 两格（正/负）+ 一格开关：
//
//	① 子端 /eggs 说在服务（心跳账里只有 models 声明、没有 resident[]）⇒ 路由**必须**落到那台（✗ 503）
//	② 子端 /eggs 也没有（引擎真的不在）⇒ 仍 fail-closed（503 route_pin_model_unavailable）
//	③ env ZERG_ROUTE_EVIDENCE_REFRESH=off ⇒ 一个字节都不回源（回旧行为：503）
//
// 全部离线：子端用 httptest 假装（只实现 GET /eggs），心跳用 store.ReceiveHeartbeat 直接灌。
package gateway

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/routepin"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

// staleBeatGateway —— 造出真机那条账：node-a 的心跳里**声明有** m，但 resident[] 空
// （= `models 声明有、但未驻留（冷启才有）`）。node-b 有驻留 ⇒ 决定「本该 fail-closed」的现场形状。
func staleBeatGateway(t *testing.T, eggs []map[string]any) *Gateway {
	t.Helper()
	t.Setenv(routepin.EnvPath, t.TempDir()+"/route_pins.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/eggs" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"eggs": eggs})
	}))
	t.Cleanup(srv.Close)
	_, portStr, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("夹具：httptest URL 解析失败：%v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("夹具：端口解不动：%v", err)
	}

	st := store.NewStore()
	st.ReceiveHeartbeat(store.HeartbeatRequest{
		Machine: "node-a", Healthy: true,
		Models: []string{"m"}, // 声明有
		// Resident 空 —— 正是「主控账还没刷新」
	})
	st.ReceiveHeartbeat(beatResident("node-b", "m", "/models/m.gguf"))

	g := &Gateway{
		config: &config.FleetConfig{
			Models: map[string][]config.ModelCandidate{
				"m": {
					{Host: "node-a", Backend: "llama-server", File: "/models/m.gguf", MemGb: 20},
					{Host: "node-b", Backend: "llama-server", File: "/models/m.gguf", MemGb: 20},
				},
			},
			Fleet: map[string]config.FleetNode{
				"node-a": {Host: "127.0.0.1", Port: port},
				"node-b": {Host: "<worker-ip>", Port: 8100},
			},
		},
		roundRobin: map[string]int{},
		failCounts: map[string]int{},
		failSince:  map[string]time.Time{},
		store:      st,
	}
	return g
}

// ① 正控：子端 ready、主控账空 ⇒ 路由必须拿到该引擎（不得 503）。
func TestRouteResidentRefresh_StaleAccount_LiveEggWins(t *testing.T) {
	g := staleBeatGateway(t, []map[string]any{{"model": "m", "state": "ready", "port": 9400}})
	// 先证「没有回源就是 503」——否则这一格测不出修法（现场形状：别处 node-b 有驻留 ⇒ declared 一律 fail-closed）
	t.Setenv(routeResidentRefreshEnv, "off")
	if _, err := g.pickRouteForRequest("m", "node-a", "", ""); err == nil {
		t.Fatal("关掉回源时本该 fail-closed（declared + 别处有驻留）—— 夹具不成立")
	}
	t.Setenv(routeResidentRefreshEnv, "on")

	r, err := g.pickRouteForRequest("m", "node-a", "", "")
	if err != nil {
		t.Fatalf("子端 /eggs 已 ready，路由仍拒绝（正是要修的那条 503）：%v", err)
	}
	if r.Host != "node-a" {
		t.Fatalf("应落钉住的 node-a，实得 %s", r.Host)
	}
}

// ② 负控：子端也没有这枚引擎（/eggs 空表）⇒ 仍 503，不得无脑放行。
func TestRouteResidentRefresh_EngineTrulyAbsent_Still503(t *testing.T) {
	g := staleBeatGateway(t, []map[string]any{})
	_, err := g.pickRouteForRequest("m", "node-a", "", "")
	if err == nil {
		t.Fatal("引擎真的不在（子端 /eggs 空）却被放行 —— 负控失守")
	}
	var pinErr *PinModelUnavailableError
	if !errors.As(err, &pinErr) {
		t.Fatalf("拒绝的错误类型不对：%T %v", err, err)
	}
	code, status := classifyRouteError(err)
	if code != "route_pin_model_unavailable" || status != http.StatusServiceUnavailable {
		t.Fatalf("退码不对：code=%s status=%d", code, status)
	}
}

// ③ 开关：env=off ⇒ 不回源（旧行为）。
func TestRouteResidentRefresh_EnvOff_NoProbe(t *testing.T) {
	g := staleBeatGateway(t, []map[string]any{{"model": "m", "state": "ready", "port": 9400}})
	t.Setenv(routeResidentRefreshEnv, "off")
	if _, err := g.pickRouteForRequest("m", "node-a", "", ""); err == nil {
		t.Fatal("env=off 时不该回源（应维持旧行为 503）")
	}
	if g.eggProbeCache != nil {
		t.Fatalf("env=off 时不该发生任何 /eggs 探测，缓存却是 %v", g.eggProbeCache)
	}
}
