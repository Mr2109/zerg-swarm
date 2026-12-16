package main

import "testing"

// TestFsTargetIsStateTaskDir —— 产物不许写系统任务进度目录（<state>/zerg-tasks/<id>/…）。
//
// 实测事故（2026-12-14 · idea-…-58）：报告被写进 `<state>/zerg-tasks/<id>/reports/…`，
// 而步判据查的是工作树 `reports/…` ⇒ 判据永远 False、任务空转到轮次打光。
func TestFsTargetIsStateTaskDir(t *testing.T) {
	cases := []struct {
		p    string
		want bool
	}{
		{"~/.zerg/state/zerg-tasks/task-1/reports/a.md", true},
		{"/Users/ms01/.zerg/state/zerg-tasks/task-1/report.md", true},
		{"reports/a.md", false},
		{"~/.zerg/state/merge-state.json", false},
		{"core/internal/api/x.go", false},
		{"", false},
	}
	for _, c := range cases {
		if got := fsTargetIsStateTaskDir(c.p); got != c.want {
			t.Fatalf("%q：应得 %v，实得 %v", c.p, c.want, got)
		}
	}
}
