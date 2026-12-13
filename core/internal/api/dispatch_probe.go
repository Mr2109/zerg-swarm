package api

// dispatch_probe.go —— 派单前的「这台设备现在能真服务吗」探活（GAP-20261212-10）。
//
// 病（实测 2026-12-12）：任务 B2 派到 pc01 后立刻被引擎 503 打掉；而快照 `healthy=true`
// 只证明**心跳在**，不证明**引擎能接活**（模型在加载 / 刚崩 / 还在换载）。
// machineWarm 只看「快照里的 Model 与我想要的一致」，同样读的是可能陈旧的心跳快照。
//
// 治：派单前对候选机做一次**新鲜** `/status` 探活（超时 2s，结果缓存 15s）：
//   healthy ∧ backend_state ∈ {空, ready, loaded, running} ∧ （要模型时）model 对得上
// 任何一条不满足 ⇒ 跳过这台并写明原因（✗ 不静默回落）。
//
// 为什么缓存 15s：一台机可能连派多单，逐单探活会把派发延迟抬起来；15s 足够挡住
// 「刚崩/在换载」这种分钟级状态，又不会让刚恢复的机器饿太久。

import (
	"os"
	"strings"
	"sync"
	"time"
)

// probeEntry —— 一次探活结果（带时间戳，用于 TTL）。
type probeEntry struct {
	ok   bool
	why  string
	at   time.Time
	seen string // 探到的模型名（用于日志）
}

var (
	probeMu    sync.Mutex
	probeCache = map[string]probeEntry{}
)

const (
	probeTTL     = 15 * time.Second
	probeTimeout = 2 * time.Second
)

// stationServing —— backend_state 里视为「能接活」的取值（都小写比较）。
// 空串也算通过：老版本子端不报这个字段，不能因为「没这个字段」就把机器全判死。
func stationServing(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "", "ready", "loaded", "running", "serving",
		// ★ 2026-12-13 实测：edge-node/pc02 在"预热待命"时报 `idle_armed` —— 能接活，
		//   原来不在白名单 ⇒ 好机被误挡（派发日志：`edge-node 跳过 —— backend_state=idle_armed`）。
		"idle_armed", "idle":
		return true
	}
	return false
}

// probeStationReady —— 这台机**此刻**能不能真服务（新鲜探活 + 15s 缓存）。
// 返回 (ok, 一行原因)；原因只在 !ok 时有意义，用于派发日志点名。
func probeStationReady(machine string, host string, port int, wantModel string) (bool, string) {
	if machine == "" || strings.TrimSpace(host) == "" {
		return true, "" // 无地址可探 ⇒ 不阻碍派发（旧行为），但也不假装探过
	}
	key := machine + "|" + strings.TrimSpace(host) + "|" + strings.TrimSpace(wantModel)
	probeMu.Lock()
	if e, ok := probeCache[key]; ok && time.Since(e.at) < probeTTLFromEnv() {
		probeMu.Unlock()
		return e.ok, e.why
	}
	probeMu.Unlock()

	if port == 0 {
		port = 8100
	}
	snap := fetchStationStatus(strings.TrimSpace(host), port, machine)

	ok, why, seen := false, "", ""
	switch {
	case snap == nil:
		why = "探活失败（/status 拉不到）"
	default:
		seen = strings.TrimSpace(derefStr(snap.Model))
		switch {
		case !snap.Healthy:
			why = "探活：heartbeat 报不健康"
		case !stationServing(snap.BackendState):
			why = "探活：backend_state=" + strings.TrimSpace(snap.BackendState) + "（不在 ready 集）"
		case wantModel != "" && seen != "" && !strings.EqualFold(seen, strings.TrimSpace(wantModel)):
			why = "探活：现载 " + seen + " ≠ 想要 " + strings.TrimSpace(wantModel)
		default:
			ok = true
		}
	}

	probeMu.Lock()
	probeCache[key] = probeEntry{ok: ok, why: why, at: time.Now(), seen: seen}
	probeMu.Unlock()
	return ok, why
}

// probeForget —— 把某台机的探活结果作废（派单真失败时立即作废，下一单重新探）。
func probeForget(machine string) {
	probeMu.Lock()
	defer probeMu.Unlock()
	for k := range probeCache {
		if strings.HasPrefix(k, machine+"|") || k == machine {
			delete(probeCache, k)
		}
	}
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// probeTTLFromEnv —— 从环境变量 ZERG_PROBE_TTL_S 读取探活缓存 TTL（秒），
// 读不到或非法则回退 15s。
func probeTTLFromEnv() time.Duration {
	v := os.Getenv("ZERG_PROBE_TTL_S")
	if v == "" {
		return probeTTL
	}
	var secs int64
	for _, c := range v {
		if c < '0' || c > '9' {
			return probeTTL
		}
		secs = secs*10 + int64(c-'0')
	}
	if secs <= 0 {
		return probeTTL
	}
	return time.Duration(secs) * time.Second
}
