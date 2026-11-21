package api

import "testing"

// ★ 无步拒派判据（2026-11-22 · Mr2109 定）：
//
//	兜底前就没有步 + 兜底后仍是空壳 ⇒ true（拒派）；
//	原生有步（哪怕很粗）⇒ false（尊重它，照跑）。
func TestNoUsableSteps(t *testing.T) {
	shell := []TaskStep{{N: 1}, {N: 2}, {N: 3}}
	real := []TaskStep{{N: 1, Do: "改件", Check: "go test ./…"}}

	cases := []struct {
		name     string
		hadSteps bool
		steps    []TaskStep
		want     bool
	}{
		{"无步且兜底为空壳 ⇒ 拒派", false, shell, true},
		{"无步且兜底成空切片 ⇒ 拒派", false, nil, true},
		{"无步但兜底里有真内容 ⇒ 放行", false, real, false},
		{"原生有步（空壳样）⇒ 放行", true, shell, false},
		{"原生有真步 ⇒ 放行", true, real, false},
	}
	for _, c := range cases {
		if got := noUsableSteps(c.hadSteps, c.steps); got != c.want {
			t.Fatalf("%s：noUsableSteps(%v,%v)=%v 期望 %v", c.name, c.hadSteps, c.steps, got, c.want)
		}
	}
}
