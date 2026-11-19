package api

import "testing"

// TestStepCheckVacuous —— 恒真判据必须被识别（实测 tempdir 任务 `git diff -- <件>` 空过判 done）。
func TestStepCheckVacuous(t *testing.T) {
	vacuous := []string{
		"git diff -- core/cmd/zerg/family_gate_bench.go",
		"git status",
		"git log --oneline -1",
		"ls core",
		"zerg task steps task-1",
		"zerg gap ls",
	}
	for _, c := range vacuous {
		if !stepCheckVacuous(c) {
			t.Errorf("应判恒真：%q", c)
		}
	}
	assertive := []string{
		"git diff .gitignore | grep -q '^+'",
		"test -n \"$(git status --porcelain)\"",
		"test -s /tmp/r.md",
		"cd core && go build ./cmd/zerg",
		"cmp -s a b",
		"zerg task show task-1 --json status | grep -q done",
	}
	for _, c := range assertive {
		if stepCheckVacuous(c) {
			t.Errorf("不该判恒真：%q", c)
		}
	}
}
