package api

import "testing"

// machine_breaker_test.go —— F-4 设备熔断的三条不变量（2026-12-13）。

func resetBreaker() {
	breakerMu.Lock()
	breaker = map[string]*breakerState{}
	breakerMu.Unlock()
}

// ① 归因：只有"设备的锅"才算，任务自身失败不算。
func TestDeviceFailureReason(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"engine 503 service unavailable", true},
		{"dial tcp <worker-ip>:8100: connect: connection refused", true},
		{"context deadline exceeded", true},
		{"第 1 步判据 rc=1 ⇒ 停", false}, // 任务没做对，不是设备的问题
		{"报告渲染拒绝：锚点 0<3", false},    // 报告链路问题，不算设备
		{"", false},
	}
	for _, c := range cases {
		if _, got := deviceFailureReason(c.in); got != c.want {
			t.Errorf("deviceFailureReason(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

// ② 连续 N 次设备失败 ⇒ 摘除；摘除期内 allow=false 且原因里点明"熔断中"。
func TestBreakerOpensAfterThreshold(t *testing.T) {
	resetBreaker()
	const m = "pc01"

	if ok, _ := breakerAllow(m); !ok {
		t.Fatalf("初始应允许派单")
	}
	if opened, _ := breakerFail(m, "engine 503"); opened {
		t.Fatalf("第 1 次失败不该当场熔断")
	}
	if ok, _ := breakerAllow(m); !ok {
		t.Fatalf("第 1 次失败后仍应允许（阈值 2）")
	}
	opened, why := breakerFail(m, "engine 503 again")
	if !opened {
		t.Fatalf("第 2 次设备失败应触发熔断")
	}
	if why == "" {
		t.Fatalf("熔断原因不许空")
	}
	ok, reason := breakerAllow(m)
	if ok {
		t.Fatalf("熔断期内应拒绝派单")
	}
	if reason == "" {
		t.Fatalf("拒绝原因不许空（要能点名）")
	}
}

// ③ 成功一次 ⇒ 计数清零（偶发抖动不累积惩罚）。
func TestBreakerOKResets(t *testing.T) {
	resetBreaker()
	const m = "edge-node"
	breakerFail(m, "engine 503")
	breakerOK(m)
	if _, why := breakerFail(m, "engine 503"); why == "" {
		t.Fatalf("失败原因应记录")
	}
	if ok, _ := breakerAllow(m); !ok {
		t.Fatalf("清零后第 2 次失败不应触发熔断（阈值按连续计）")
	}
}

// ④ 任务自身失败不记账 ⇒ 永远不熔断。
func TestBreakerIgnoresTaskFailures(t *testing.T) {
	resetBreaker()
	const m = "Mr2109"
	for i := 0; i < 5; i++ {
		if opened, _ := breakerFail(m, "第 1 步判据 rc=1 ⇒ 停"); opened {
			t.Fatalf("任务自身失败不该熔断设备")
		}
	}
	if ok, _ := breakerAllow(m); !ok {
		t.Fatalf("任务失败不记账 ⇒ 应仍允许派单")
	}
}
