package gateway

// route_weighted_test.go —— GAP-20261207-06 的牙：同档同分按 TokPerSec 加权随机。
//
// 钉三件事：
//  1) 权重正比于 TokPerSec（四台实测值 43.1 / 37.3 / 71.2 / 32.0 ⇒ 分布偏差 <8%）；
//  2) TokPerSec<=0 的候选按等权参与，**不被排掉**（未标定 ≠ 不可用）；
//  3) tier 更小的候选优先、同 tier 内取最高分 —— 加权只在「同档同分」的池子里生效。

import (
	"math"
	"math/rand"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
)

func TestPickWeightedByScore_Distribution(t *testing.T) {
	toks := map[string]float64{"edge-node": 43.1, "pc02": 37.3, "Mr2109": 71.2, "pc01": 32.0}
	var cs []routeCand
	for host, w := range toks {
		cs = append(cs, routeCand{cand: config.ModelCandidate{Name: host, Host: host, TokPerSec: w}, tier: 0, score: 10, memGB: 32})
	}
	rnd := rand.New(rand.NewSource(42))
	const n = 20000
	hit := map[string]int{}
	for i := 0; i < n; i++ {
		c, ok := pickWeightedByScore(cs, rnd)
		if !ok {
			t.Fatal("非空池必须能选出候选")
		}
		hit[c.cand.Host]++
	}
	total := 0.0
	for _, w := range toks {
		total += w
	}
	for host, w := range toks {
		want := w / total
		got := float64(hit[host]) / float64(n)
		if math.Abs(got-want) > 0.08*want+0.005 {
			t.Fatalf("%s 占比偏离太多：want≈%.3f got=%.3f（hit=%d）", host, want, got, hit[host])
		}
	}
}

func TestPickWeightedByScore_ZeroWeightNotDropped(t *testing.T) {
	cs := []routeCand{
		{cand: config.ModelCandidate{Host: "a", TokPerSec: 100}, tier: 0, score: 5},
		{cand: config.ModelCandidate{Host: "b", TokPerSec: 0}, tier: 0, score: 5},
	}
	rnd := rand.New(rand.NewSource(7))
	seen := map[string]bool{}
	for i := 0; i < 5000; i++ {
		c, _ := pickWeightedByScore(cs, rnd)
		seen[c.cand.Host] = true
	}
	if !seen["b"] {
		t.Fatal("TokPerSec=0 的候选被排掉了（应按等权参与）")
	}
}

func TestPickWeightedByScore_TierAndScoreDominate(t *testing.T) {
	cs := []routeCand{
		{cand: config.ModelCandidate{Host: "low-tok-better", TokPerSec: 1}, tier: 0, score: 1},
		{cand: config.ModelCandidate{Host: "high-tok-worse", TokPerSec: 999}, tier: 1, score: 99},
	}
	for i := 0; i < 200; i++ {
		c, _ := pickWeightedByScore(cs, rand.New(rand.NewSource(int64(i))))
		if c.cand.Host != "low-tok-better" {
			t.Fatalf("tier 小的必须优先：实得 %s", c.cand.Host)
		}
	}
	cs2 := []routeCand{
		{cand: config.ModelCandidate{Host: "hi-score", TokPerSec: 1}, tier: 0, score: 9},
		{cand: config.ModelCandidate{Host: "lo-score", TokPerSec: 999}, tier: 0, score: 1},
	}
	for i := 0; i < 200; i++ {
		c, _ := pickWeightedByScore(cs2, rand.New(rand.NewSource(int64(i))))
		if c.cand.Host != "hi-score" {
			t.Fatalf("同档取最高分：实得 %s", c.cand.Host)
		}
	}
}
