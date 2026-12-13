package api

import (
	"strings"
	"testing"
	"time"
)

// 提交标题 → 任务 id（S4 地图的关联键；✗ 按标题相似度硬连）。
func TestTaskIDsInSubject(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"zerg(task-1797140767837076000) 第2步", []string{"task-1797140767837076000"}},
		{"feat(task): 报告由系统渲染", nil},
		{"fix: a; zerg(task-1) 第1步; zerg(task-22) 第2步", []string{"task-1", "task-22"}},
		{"task-", nil},
	}
	for _, c := range cases {
		got := taskIDsInSubject(c.in)
		if len(got) != len(c.want) {
			t.Fatalf("taskIDsInSubject(%q) = %v, want %v", c.in, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("taskIDsInSubject(%q) = %v, want %v", c.in, got, c.want)
			}
		}
	}
}

// 卡住判据：终态/running 不报；非终态停超时或有结账步却零提交才报。
func TestMapTaskStuck(t *testing.T) {
	now := time.Date(2026, 12, 13, 15, 0, 0, 0, time.Local)
	cases := []struct {
		name string
		t    MapTask
		want string // 期望原因里包含的子串（"" = 不卡）
	}{
		{"终态不报", MapTask{Status: "done", UpdatedAt: now.Add(-9 * time.Hour)}, ""},
		{"running 交给步滞留", MapTask{Status: "running", UpdatedAt: now.Add(-9 * time.Hour)}, ""},
		{"queued 停 20 分钟", MapTask{Status: "queued", UpdatedAt: now.Add(-20 * time.Minute)}, "停在 queued 20m"},
		{"queued 停 3 分钟不报", MapTask{Status: "queued", UpdatedAt: now.Add(-3 * time.Minute)}, ""},
		{"有结账步却零提交", MapTask{Status: "paused", UpdatedAt: now.Add(-1 * time.Minute), Steps: 4, Done: 2}, "零提交"},
	}
	for _, c := range cases {
		got := mapTaskStuck(&c.t, now)
		if c.want == "" {
			if got != "" {
				t.Errorf("%s：不该报卡住，却报了 %q", c.name, got)
			}
			continue
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%s：期望包含 %q，实得 %q", c.name, c.want, got)
		}
	}
}
