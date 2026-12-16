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

// TestStepCheckVacuousGoTestNoRun —— G14：go test -run 而不断言用例真跑过 ⇒ 恒真。
//
// 实测事故：判官层 J1 的判据写成 `go test -run TestJudgeLedger -count=1`，
// 而 judge_ledger.go 根本不存在 ⇒ go test 输出 ok [no tests to run] 且 rc=0 ⇒ 三条任务全判 done。
func TestStepCheckVacuousGoTestNoRun(t *testing.T) {
	// ★ 2026-12-13（bfdfe5cfc）：go test -run 不再做静态恒真误判 ——
	//   零用例假绿由运行时 noTestsRan() 单点兜住（输出 "no tests to run" ⇒ rc=1）。
	notVacuous := []string{
		"cd core && go test ./internal/api -run TestJudgeLedger -count=1",
		"cd core && go test ./internal/api -run TestJudgeLedger -count=1 -v",
		"go test ./pkg -run 'TestFoo'",
	}
	for _, c := range notVacuous {
		if stepCheckVacuous(c) {
			t.Errorf("go test -run 已改运行时 noTestsRan 判，不该静态判恒真：%q", c)
		}
	}
	strict := []string{
		"cd core && go test ./internal/api -run '^TestJudgeLedger$' -count=1 -v 2>&1 | grep -q -- '--- PASS'",
		"cd core && go test ./internal/api -count=1",
	}
	for _, c := range strict {
		if stepCheckVacuous(c) {
			t.Errorf("真断言不该判恒真：%q", c)
		}
	}
}
