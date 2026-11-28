package backend

// state_semantics_test.go —— State() 主状态口径的回归判据（GAP-20261127-06）。
//
// 背景：IsHealthy() 在 2026-09-15 已按 Mr2109 拍板「空着也算健康」修正，
// 把 idle_armed（空窗计时中）算作可服务；但同一个口径没同步到 State()，
// 它继续把 idle_armed 塌成 "idle"，导致三台机器静置一个空窗周期后
// 心跳 backend_state 全部从 ready 掉成 idle，而 engines[].state 仍是 idle_armed
// —— 同一份快照里两个字段自相矛盾，主控路由据此判定该机不可用。
//
// 判据：
//  ① 空窗计时中 ⇒ State() 必须返回 "idle_armed"（不是 "idle"）；
//  ② 优先级不变：ready > loading > idle_armed > idle；
//  ③ 完全没有驻留 ⇒ "idle"。
import (
	"testing"
	"time"
)

// ① 核心回归：idle_armed 必须被显式上报，不能再塌成 idle。
func TestStateSemantics_IdleArmedReported(t *testing.T) {
	m := newEvictTestManager(1, map[string]*subproc{
		"idle": {model: "idle", state: StateIdleArmed, port: 9411, lastUsed: time.Now(), entry: inflightEntry()},
	})
	if got := m.State(); got != StateIdleArmed {
		t.Fatalf("空窗计时中必须上报 %q（GAP-20261127-06：曾塌成 idle，与 IsHealthy 口径相反），实际得到 %q",
			StateIdleArmed, got)
	}
}

// ② 优先级：ready 压过 idle_armed（工程上 ready 意味着「此刻就在算」）。
func TestStateSemantics_ReadyBeatsIdleArmed(t *testing.T) {
	m := newEvictTestManager(1, map[string]*subproc{
		"armed": {model: "armed", state: StateIdleArmed, port: 9411, lastUsed: time.Now(), entry: inflightEntry()},
		"live":  {model: "live", state: StateReady, port: 9411, lastUsed: time.Now(), entry: inflightEntry()},
	})
	if got := m.State(); got != StateReady {
		t.Fatalf("有 ready 驻留时 State() 必须是 %q（不管 map 遍历顺序），实际得到 %q", StateReady, got)
	}
}

// ③ loading 压过 idle_armed。
func TestStateSemantics_LoadingBeatsIdleArmed(t *testing.T) {
	m := newEvictTestManager(1, map[string]*subproc{
		"armed":   {model: "armed", state: StateIdleArmed, port: 9411, lastUsed: time.Now(), entry: inflightEntry()},
		"loading": {model: "loading", state: StateLoading, lastUsed: time.Now(), entry: inflightEntry()},
	})
	if got := m.State(); got != StateLoading {
		t.Fatalf("有 loading 驻留时 State() 必须是 %q，实际得到 %q", StateLoading, got)
	}
}

// ④ 完全没有驻留 ⇒ idle（空着是正常态，§1.1）。
func TestStateSemantics_EmptyIsIdle(t *testing.T) {
	m := newEvictTestManager(1, map[string]*subproc{})
	if got := m.State(); got != StateIdle {
		t.Fatalf("无驻留必须返回 %q，实际得到 %q", StateIdle, got)
	}
}

// ⑤ crashed 不算任何可服务态 ⇒ 落到 idle（crashed 的单枚不改变主状态投影）。
func TestStateSemantics_CrashedFallsToIdle(t *testing.T) {
	m := newEvictTestManager(1, map[string]*subproc{
		"dead": {model: "dead", state: StateCrashed, port: 9411, lastUsed: time.Now(), entry: inflightEntry()},
	})
	if got := m.State(); got != StateIdle {
		t.Fatalf("只有 crashed 驻留时 State() 必须落到 %q，实际得到 %q", StateIdle, got)
	}
}
