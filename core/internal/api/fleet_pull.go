package api

// fleet_pull.go —— 「推 + 拉」：名册里有、但没上报心跳的机，由主控**主动拉一次** /status（2026-12-07 · Q9）。
//
// 为什么要它（现场）：mini-node-1 的 agentd 活着（`/status` 200 · backend=ready · 8 模型在册），
// 但它 POST 心跳恒失败（`dial tcp <worker-ip>:8580: connect: no route to host`，45,121 次），
// 而**主控 → mini-node-1:8101 是通的**（同一台机上 launchd 上下文与 ssh 会话的 curl 都回 404）。
// ⇒ 与其等它推上来，不如主控拉一次：设备列表立刻有真实读数，也不必动那台机的权限/重启。
//
// 纪律：
//   - 只在「名册有、心跳没有」时拉（✗ 对已上报的机重复打）；
//   - 令牌只从 `config.ResolveAuthToken()` 取（✗ 写进 argv / 日志）；
//   - 短超时 + TTL 缓存（默认 15s），读面不能被远端拖慢；
//   - 拉到的读数**如实**填（含 backend/models/healthy），拉不到就退回 `never_reported`（✗ 编 0）。

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
)

const (
	fleetPullTTL     = 15 * time.Second
	fleetPullTimeout = 700 * time.Millisecond
)

type pullEntry struct {
	at   time.Time
	snap *store.FleetSnapshot // nil = 上次拉失败（TTL 内不重试，避免每帧都等超时）
}

var (
	fleetPullMu    sync.Mutex
	fleetPullCache = map[string]pullEntry{}
)

// stationStatusPayload —— 子端 `/status` 的最小可读子集（其余字段不解析，✗ 猜）。
type stationStatusPayload struct {
	Machine        string   `json:"machine"`
	Backend        string   `json:"backend"`
	BackendState   string   `json:"backend_state"`
	Model          string   `json:"model"`
	Models         []string `json:"models"`
	Healthy        bool     `json:"healthy"`
	ActiveRequests int      `json:"active_requests"`
	MemAvailableGb float64  `json:"mem_available_gb"`
	GpuPct         float64  `json:"gpu_pct"`
}

// pullStationStatus —— 拉一台机（带 TTL 缓存）。拉不到 ⇒ nil。
func (h *Handlers) pullStationStatus(name string, node config.FleetNode) *store.FleetSnapshot {
	host := strings.TrimSpace(node.Host)
	if host == "" || host == "127.0.0.1" || host == "::1" || host == "localhost" {
		return nil // 本机走心跳，不必自拉
	}
	port := node.Port
	if port == 0 {
		port = 8100
	}
	key := name + "@" + host + ":" + strconv.Itoa(port)

	fleetPullMu.Lock()
	if e, ok := fleetPullCache[key]; ok && time.Since(e.at) < fleetPullTTL {
		fleetPullMu.Unlock()
		return e.snap
	}
	fleetPullMu.Unlock()

	snap := fetchStationStatus(host, port, name)

	fleetPullMu.Lock()
	fleetPullCache[key] = pullEntry{at: time.Now(), snap: snap}
	fleetPullMu.Unlock()
	return snap
}

// fetchStationStatus —— 真拉一次 `/status`（短超时）。
func fetchStationStatus(host string, port int, name string) *store.FleetSnapshot {
	url := "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/status"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	if tok := config.ResolveAuthToken(); tok != "" {
		req.Header.Set("X-Auth-Token", tok)
	}
	client := &http.Client{Timeout: fleetPullTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var p stationStatusPayload
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return nil
	}
	machine := p.Machine
	if machine == "" {
		machine = name
	}
	snap := &store.FleetSnapshot{
		Machine:        machine,
		Models:         p.Models,
		Healthy:        p.Healthy,
		BackendState:   p.BackendState, // ★ 2026-12-13（GAP-10）：不搬它 ⇒ 上层只看到 healthy，看不到"在加载/崩了"
		ActiveRequests: p.ActiveRequests,
		MemAvailableGb: p.MemAvailableGb,
	}
	if p.Backend != "" {
		b := p.Backend
		snap.Backend = &b
	}
	if p.Model != "" {
		m := p.Model
		snap.Model = &m
	}
	return snap
}
