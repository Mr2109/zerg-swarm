package gateway

// route_evidence_test.go —— 跨机同名模型：候选集前置过滤 + pin fail-closed 的判据件。
//
// 四条必测（用户单要求）+ 两条开关/负控：
//  ① 两台同模型、一台无模型 ⇒ 只选有模型那台（且排掉理由可见）
//  ② pin 到无模型机 ⇒ 默认拒绝，code/HTTP 退码正确（503 route_pin_model_unavailable）
//  ③ 心跳里模型字段为空 ⇒ 不把它当有模型
//  ④ 旧行为零回归（有能力/无证据时照常选）
//  ⑤ 显式开关 ZERG_ROUTE_PIN_UNAVAILABLE=fallback 才回落
//  ⑥ crashed 的驻留不算"有模型"（进程在册但已死）
//
// 全部离线：不碰真机群、不读 ~/.zerg（ZERG_ROUTE_PINS 指到 t.TempDir()）。

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/resources"
	"github.com/Mr2109/zerg-swarm/core/internal/routepin"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

// evTestConfig —— 两台同模型候选（同一权重文件），用来复现「两台同模型、一台无模型」。
func evTestConfig() *config.FleetConfig {
	return &config.FleetConfig{
		Models: map[string][]config.ModelCandidate{
			"m": {
				{Host: "node-a", Backend: "llama-server", File: "/models/m.gguf", MemGb: 20},
				{Host: "node-b", Backend: "llama-server", File: "/models/m.gguf", MemGb: 20},
			},
		},
		Fleet: map[string]config.FleetNode{
			"node-a": {Host: "<controller-ip>", Port: 8100},
			"node-b": {Host: "<worker-ip>", Port: 8100},
		},
	}
}

// evTestGateway —— 只带路由面的 Gateway（与 pinTestGateway 同一种构造法）。
func evTestGateway(t *testing.T, beats ...store.HeartbeatRequest) *Gateway {
	t.Helper()
	t.Setenv(routepin.EnvPath, filepath.Join(t.TempDir(), "route_pins.json"))
	st := store.NewStore()
	for _, b := range beats {
		st.ReceiveHeartbeat(b)
	}
	g := &Gateway{
		config:     evTestConfig(),
		roundRobin: map[string]int{},
		failCounts: map[string]int{},
		failSince:  map[string]time.Time{},
		store:      st,
	}
	return g
}

// beatNoModel —— 有心跳、但**既没驻留也没声明**（Mr2109 那条实读形状：声明仍在、驻留全 vanished
// 的更狠版本：连声明都没有 ⇒ 可证伪地「无此模型」）。
func beatNoModel(machine string) store.HeartbeatRequest {
	return store.HeartbeatRequest{Machine: machine, Healthy: true}
}

// beatResident —— 真值：resident[] 里有该模型且 ready。
func beatResident(machine, alias, file string) store.HeartbeatRequest {
	return store.HeartbeatRequest{
		Machine: machine,
		Healthy: true,
		Resident: []resources.ResidentEntry{{
			Alias: alias, File: file, State: "ready", Managed: true, Source: "managed",
		}},
	}
}

// beatDeclaredOnly —— 弱证据：只在声明清单（models）里，未驻留（冷启才有）。
func beatDeclaredOnly(machine string, models ...string) store.HeartbeatRequest {
	return store.HeartbeatRequest{Machine: machine, Healthy: true, Models: models}
}

// captureLog —— 抓本段日志（证明「排掉/选中理由」真的打出来了，而不是只存在于注释里）。
func captureLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	oldOut, oldFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	defer func() { log.SetOutput(oldOut); log.SetFlags(oldFlags) }()
	fn()
	return buf.String()
}

// ── ① 两台同模型、一台无模型 ⇒ 只选有模型那台 ────────────────────────────────

func TestRouteEvidence_TwoCandidates_OneWithoutModel(t *testing.T) {
	g := evTestGateway(t,
		beatNoModel("node-a"),                         // 无模型
		beatResident("node-b", "m", "/models/m.gguf"), // 实测驻留
	)
	var r *RouteResult
	var err error
	out := captureLog(t, func() { r, err = g.pickRoute("m", "", "") })
	if err != nil {
		t.Fatalf("本该选中有模型那台：%v", err)
	}
	if r.Host != "node-b" {
		t.Fatalf("选错了：期望 node-b（有驻留），实得 %s", r.Host)
	}
	if !strings.Contains(out, "route_filter: drop host=node-a") {
		t.Fatalf("排掉理由没有打出来（要求：日志一行「排掉 <host> 因为无模型 Y」）：\n%s", out)
	}
	if !strings.Contains(out, "route_pick: model=m → host=node-b evidence=resident") {
		t.Fatalf("选中理由没有打出来（要求：日志一行「选中 <host> 因为 X」）：\n%s", out)
	}
	t.Logf("排掉/选中理由（真日志）：\n%s", strings.TrimSpace(out))
}

// ── ② pin 到无模型机 ⇒ 默认拒绝，退码正确 ────────────────────────────────────

func TestRoutePin_ModelUnavailable_FailClosed(t *testing.T) {
	g := evTestGateway(t,
		beatNoModel("node-a"),                         // pin 目标：心跳里没有这个模型
		beatResident("node-b", "m", "/models/m.gguf"), // 别处有驻留
	)
	_, err := g.pickRouteForRequest("m", "node-a", "", "")
	if err == nil {
		t.Fatal("pin 到无模型机本该 fail-closed，却给出了路由")
	}
	var pinErr *PinModelUnavailableError
	if !errors.As(err, &pinErr) {
		t.Fatalf("错误类型不对（调用方分不清是不是 pin 目标没模型）：%T %v", err, err)
	}
	if pinErr.Machine != "node-a" || pinErr.Model != "m" {
		t.Fatalf("错误没点名机器/模型：%+v", pinErr)
	}
	if pinErr.WarmHost != "node-b" {
		t.Fatalf("错误没给出可执行的替代（node-b 有驻留）：%+v", pinErr)
	}
	code, status := classifyRouteError(err)
	if code != "route_pin_model_unavailable" {
		t.Fatalf("错误码不对：%q（期望 route_pin_model_unavailable）", code)
	}
	if status != http.StatusServiceUnavailable {
		t.Fatalf("HTTP 退码不对：%d（期望 503）", status)
	}
	if err.Error() == "" || !strings.Contains(err.Error(), "node-a") {
		t.Fatalf("错误文案没点名：%v", err)
	}
	t.Logf("✅ fail-closed：code=%s status=%d err=%v", code, status, err)
}

// ── ③ 心跳里模型字段为空 ⇒ 不把它当有模型 ────────────────────────────────────

func TestRouteEvidence_EmptyModelFields_NotTreatedAsLoaded(t *testing.T) {
	g := evTestGateway(t,
		store.HeartbeatRequest{Machine: "node-a", Healthy: true, Models: []string{}}, // 空清单
		beatDeclaredOnly("node-b", "m"),                                              // 至少声明了
	)
	if ev, why := modelEvidenceOf(g.snapshotFor("node-a"), "m", "/models/m.gguf"); ev != evAbsent {
		t.Fatalf("心跳模型字段为空却被当成有模型：evidence=%s why=%s", ev, why)
	}
	var r *RouteResult
	var err error
	out := captureLog(t, func() { r, err = g.pickRoute("m", "", "") })
	if err != nil {
		t.Fatalf("本该选中有声明的 node-b：%v", err)
	}
	if r.Host != "node-b" {
		t.Fatalf("空模型清单的机器被选中了：%s", r.Host)
	}
	if !strings.Contains(out, "心跳里读不出该模型的：node-a") {
		t.Fatalf("空清单机器没有被点名（理由不可见）：\n%s", out)
	}
	if !strings.Contains(out, "host=node-b evidence=declared") {
		t.Fatalf("声明候选没拿到正确的证据标记：\n%s", out)
	}
}

// ── ④ 旧行为零回归：没有任何证据（无快照）时照常选 ────────────────────────────

func TestRouteEvidence_NoSnapshots_LegacyBehaviour(t *testing.T) {
	g := evTestGateway(t) // 一台心跳都没有
	r, err := g.pickRoute("m", "", "")
	if err != nil {
		t.Fatalf("无证据时不该拒绝（旧行为：候选首位当选）：%v", err)
	}
	if r.Host != "node-a" {
		t.Fatalf("无证据时行为变了：期望 node-a（配置首位），实得 %s", r.Host)
	}
}

// ④b「有能力时机照常选」：两台都驻留 ⇒ 不因过滤丢候选。
func TestRouteEvidence_BothResident_StillRoutes(t *testing.T) {
	g := evTestGateway(t,
		beatResident("node-a", "m", "/models/m.gguf"),
		beatResident("node-b", "m", "/models/m.gguf"),
	)
	r, err := g.pickRoute("m", "", "")
	if err != nil {
		t.Fatalf("两台都有模型却不给路由：%v", err)
	}
	if r.Host != "node-a" && r.Host != "node-b" {
		t.Fatalf("选中了不在候选里的机器：%s", r.Host)
	}
}

// ⑤b 冷启不被误杀：pin 目标声明有、未驻留，且机群里**没有**更热的候选 ⇒ 照旧放行。
func TestRoutePin_DeclaredOnly_NoWarm_ColdStartAllowed(t *testing.T) {
	g := evTestGateway(t, beatDeclaredOnly("node-a", "m"), beatNoModel("node-b"))
	r, err := g.pickRouteForRequest("m", "node-a", "", "")
	if err != nil {
		t.Fatalf("冷启（声明有、无机群内更热候选）被误杀：%v", err)
	}
	if r.Host != "node-a" {
		t.Fatalf("冷启落点不对：期望 node-a，实得 %s", r.Host)
	}
}

// ── ⑤ 开关：默认 fail；ZERG_ROUTE_PIN_UNAVAILABLE=fallback 才回落 ─────────────

func TestRoutePin_ModelUnavailable_FallbackSwitch(t *testing.T) {
	g := evTestGateway(t,
		beatDeclaredOnly("node-a", "m"),               // pin 目标：声明有、未驻留
		beatResident("node-b", "m", "/models/m.gguf"), // 别处有驻留
	)
	// 默认（开关未设）：声明有但别处更热 ⇒ fail-closed
	if _, err := g.pickRouteForRequest("m", "node-a", "", ""); err == nil {
		t.Fatal("默认本该 fail-closed（声明有 ≠ 现在能服务，且别处有驻留）")
	} else {
		var pinErr *PinModelUnavailableError
		if !errors.As(err, &pinErr) {
			t.Fatalf("默认拒绝时错误类型不对：%T %v", err, err)
		}
	}
	// 开关打开：回落到确有驻留的 node-b（并打日志）
	t.Setenv(pinUnavailableEnv, "fallback")
	r, err := g.pickRouteForRequest("m", "node-a", "", "")
	if err != nil {
		t.Fatalf("开关打开后本该回落：%v", err)
	}
	if r.Host != "node-b" {
		t.Fatalf("回落目标不对：期望 node-b，实得 %s", r.Host)
	}
}

// ── ⑥ crashed 的驻留不算「有模型」 ────────────────────────────────────────────

func TestRouteEvidence_CrashedResident_IsAbsent(t *testing.T) {
	beat := store.HeartbeatRequest{
		Machine: "node-a",
		Healthy: true,
		Resident: []resources.ResidentEntry{{
			Alias: "m", File: "/models/m.gguf", State: "crashed", Managed: true,
		}},
	}
	g := evTestGateway(t, beat, beatResident("node-b", "m", "/models/m.gguf"))
	if ev, why := modelEvidenceOf(g.snapshotFor("node-a"), "m", "/models/m.gguf"); ev != evAbsent {
		t.Fatalf("crashed 驻留被当成有模型：evidence=%s why=%s", ev, why)
	}
	r, err := g.pickRoute("m", "", "")
	if err != nil {
		t.Fatalf("本该选 node-b：%v", err)
	}
	if r.Host != "node-b" {
		t.Fatalf("crashed 机器被选中：%s", r.Host)
	}
}
