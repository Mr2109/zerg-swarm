package main

import (
	"strings"
	"testing"
)

// TestChatProgressLineTimeBudget —— GAP-20261128-02（六字段落了没人显示）。
//
// 背景：loop_hint 的 kind 里有三个时间预算闸事件，payload 带 remaining_s / est_s /
// floor_s / samples / rounds_done。旧的 `case "loop_hint"` 只打 `⚠ 环提示 <kind名>`
// ⇒ 三个数看不到、运维无法复算判定。本测钉住「三个数必须出现在行里」。
func TestChatProgressLineTimeBudget(t *testing.T) {
	cases := []struct {
		name string
		kind string
		obj  jsonObj
		want []string // 必须同时出现的片段
	}{
		{
			name: "warn 带剩余与预估",
			kind: "time_budget_warn",
			obj: jsonObj{
				"kind":        "time_budget_warn",
				"remaining_s": float64(420),
				"est_s":       float64(200),
				"rounds_done": float64(7),
			},
			want: []string{"时间将尽", "420", "200", "7"},
		},
		{
			name: "exhausted 带剩余/预估/底/轮数/样本",
			kind: "time_budget_exhausted",
			obj: jsonObj{
				"kind":        "time_budget_exhausted",
				"remaining_s": float64(90),
				"est_s":       float64(180),
				"floor_s":     float64(120),
				"rounds_done": float64(12),
				"samples":     float64(11),
			},
			want: []string{"时间耗尽", "90", "180", "120", "12", "11"},
		},
		{
			name: "skipped 带原因",
			kind: "time_budget_skipped",
			obj: jsonObj{
				"kind": "time_budget_skipped",
				"why":  "wall_clock_zero",
			},
			want: []string{"预算闸未启用", "wall_clock_zero"},
		},
		{
			// 未知 kind 仍走兜底（不被新分支吃掉）
			name: "未知 kind 走兜底",
			kind: "some_future_kind",
			obj:  jsonObj{"kind": "some_future_kind"},
			want: []string{"环提示", "some_future_kind"},
		},
		{
			// 缺字段不许 panic、不许出现 %!s 这类格式化噪声
			name: "缺字段不崩",
			kind: "time_budget_exhausted",
			obj:  jsonObj{"kind": "time_budget_exhausted"},
			want: []string{"时间耗尽"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := chatProgressLine("loop_hint", c.obj)
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("应含 %q，实际得到 %q", w, got)
				}
			}
			if strings.Contains(got, "%!") {
				t.Errorf("格式化噪声不该出现，实际 %q", got)
			}
		})
	}
}
