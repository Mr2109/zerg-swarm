package api

import (
	"testing"
	"time"
)

func TestPreemptPolicy(t *testing.T) {
	cases := []struct{ run, in, want string }{
		{"P3", "P0", "yield-now"}, {"P3", "P2", "yield-now"}, {"P3", "P3", "queue"},
		{"P2", "P0", "yield-step"}, {"P2", "P1", "yield-step"}, {"P2", "P2", "queue"},
		{"P1", "P0", "queue"}, {"P1", "P1", "queue"}, {"P0", "P0", "queue"},
	}
	for _, c := range cases {
		if got := PreemptPolicy(c.run, c.in); got != c.want {
			t.Errorf("PreemptPolicy(%s,%s)=%s want %s", c.run, c.in, got, c.want)
		}
	}
}

func TestP0Cap(t *testing.T) {
	if p0Cap(4) != 4 {
		t.Fatal("P0 上限应等于可达设备数")
	}
	if p0Cap(0) != 1 {
		t.Fatal("无设备时下限 1")
	}
}

func TestIdleGate(t *testing.T) {
	if !idleGate(0, 0, 61*time.Second) {
		t.Fatal("无高优先排队、设备无 running、空闲≥60s 应放行 P3")
	}
	for _, c := range []struct {
		q, r int
		d    time.Duration
	}{{1, 0, time.Hour}, {0, 1, time.Hour}, {0, 0, 30 * time.Second}} {
		if idleGate(c.q, c.r, c.d) {
			t.Fatalf("idleGate(%d,%d,%s) 应拒", c.q, c.r, c.d)
		}
	}
}

func TestResumeStickyMachine(t *testing.T) {
	tk := &Task{Machine: "edge-node"}
	got := resumeStickyOrder(tk, []string{"Mr2109", "edge-node", "pc01"})
	if len(got) != 3 || got[0] != "edge-node" {
		t.Fatalf("应把上次机 edge-node 前置: %v", got)
	}
}

func TestAgingEffectiveTier(t *testing.T) {
	now := time.Now()
	tk := &Task{Tier: "P3", CreatedAt: now.Add(-25 * time.Minute)}
	if r := effectiveTierRank(tk, now); r != 1 {
		t.Fatalf("P3 等 25 分钟应升到 P1(1)，得到 %d", r)
	}
	tk2 := &Task{Tier: "P2", CreatedAt: now.Add(-5 * time.Minute)}
	if r := effectiveTierRank(tk2, now); r != 2 {
		t.Fatalf("未满 10 分钟不升档，得到 %d", r)
	}
}
