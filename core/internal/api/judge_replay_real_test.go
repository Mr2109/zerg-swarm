package api

import (
	"path/filepath"
	"testing"
)

// TestJudgeReplayRealCases —— 今晚四个真实反例，必须被判红/拒收。
//
// 1) `git diff -- <件>`：没改动也 rc=0（tempdir 任务第 1 步就是这么空过的）
// 2) `test -s /tmp/x`：断言指向临时目录
// 3) `go test ./...`：全仓测试，不定位、不计绿
// 4) natural+delivered 但盘上零改动：改码步不得不 done（由 G16 两态快照兜住）
func TestJudgeReplayRealCases(t *testing.T) {
	cases := []struct{ cmd, want string }{
		{"git diff -- core/cmd/zerg/family_gate_bench.go", "vacuous-list"},
		{"test -s /tmp/compact-refactor-report.json", "bad-target-tmp"},
		{"cd core && go test ./...", "broad-suite"},
	}
	for _, c := range cases {
		got, hit := JudgePatternViolation(c.cmd)
		if !hit {
			t.Fatalf("反例没被判红：%q", c.cmd)
		}
		if got != c.want {
			t.Fatalf("归类不对：%q got=%s want=%s", c.cmd, got, c.want)
		}
	}

	// 4) 空账本 ⇒ settle 不得落 done（判官闸）
	t.Setenv("ZERG_JUDGE", "on")
	s := newTestScheduler(t)
	s.JudgeLedger = newJudgeLedger(filepath.Join(t.TempDir(), "l.jsonl"))
	task := &Task{ID: "task-replay-4", Steps: []TaskStep{{N: 1, Do: "改一处代码", Done: true}}}
	s.running[task.ID] = task
	s.settleChatStatusLocked(task, "done")
	if task.Status == "done" {
		t.Fatalf("反例 4：无判决不得 done")
	}
}

