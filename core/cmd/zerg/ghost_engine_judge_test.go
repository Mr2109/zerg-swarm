package main

// ghost_engine_judge_test.go —— GAP-20261129-08 的牙。
//
// 病（pc01 11:01 实测）：CLI 从**主控侧**拨「远端机器 IP + 引擎端口」判活，而引擎只绑
// `127.0.0.1`（`rustingstrata LISTEN 127.0.0.1:9000`：本机回环通、`192.168.1.14:9000` 不通）
// ⇒ 健康引擎被判「幽灵引擎」，还建议用户 `pkill -9`（照做就误杀）。
//
// 正路：信子端 `/eggs` 的 `state` —— 子端 `applyEggPortLiveness`
// （`agent/internal/server/eggs_endpoint.go:230`）已用**正确视角**做过 pid + 本机回环双证。
//
// 这条测试锁死两件事：
//  1. `state == "ready"` ⇒ 判活（**不许**再去拨远端地址推翻它）
//  2. 其它任何值 ⇒ 判死（子端说了不活就是不活）

import "testing"

func TestEggEnginePortAliveFollowsSubState(t *testing.T) {
	cases := []struct {
		state string
		port  int
		want  bool
		why   string
	}{
		{"ready", 9000, true, "子端双证通过 ⇒ 必须判活（旧实现会因远端拨不通而判死）"},
		{"stale", 9000, false, "子端判 stale（StaleReason=pid_dead|port_unreachable）⇒ 判死"},
		{"dead", 9000, false, "子端判 dead ⇒ 判死"},
		{"vanished", 9000, false, "子端判 vanished ⇒ 判死"},
		{"loading", 9000, false, "还在起 ⇒ 不算可复用"},
		{"", 9000, false, "state 缺席 ⇒ 不给「活着」的结论（缺席不编）"},
		{"ready", 0, true, "state=ready 就是子端的结论，端口号缺失不改变结论"},
	}
	for _, c := range cases {
		f := agentEngineFact{Model: "ornith-1.5-35b", State: c.state, Port: c.port, PID: 85172}
		if got := eggEnginePortAlive("pc01", f); got != c.want {
			t.Errorf("state=%q port=%d ⇒ 判活=%v，要 %v（%s）", c.state, c.port, got, c.want, c.why)
		}
	}
}

// 反面：旧实现「远端拨不通就判死」必须在 state=ready 时被压住。
// 这条不连网 —— 它证明的是「判据里没有 net 拨号的否定路径」：
// 若有人把远端拨号加回来，这条会因为「拨不到 192.0.2.1（TEST-NET）」而变红。
func TestEggEnginePortAliveHasNoRemoteDial(t *testing.T) {
	f := agentEngineFact{Model: "m", State: "ready", Port: 65000, PID: 1}
	if !eggEnginePortAlive("no-such-machine-in-fleet", f) {
		t.Fatal("state=ready 时必须判活，✗ 不许因为「这台机不在名册/拨不通」而推翻子端结论")
	}
}
