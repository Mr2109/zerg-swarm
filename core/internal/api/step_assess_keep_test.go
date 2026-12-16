package api

import "testing"

// 2026-12-13 事故回归：提交面给的步与判据不许被评估静默覆盖。
// 实测：我给的 `grep -n 'probeTTL' core/internal/api/dispatch_probe.go` 被换成模型自拟的
// `zerg code find probeTTLFromEnv` + 4 步重规划，整条判据凭空消失。
func TestApplyPlanKeepsSubmittedSteps(t *testing.T) {
	task := &Task{
		ID: "task-1797140767837076000",
		Steps: []TaskStep{
			{N: 1, Kind: "do", Do: "读现有 TTL 常量", Check: "grep -n 'probeTTL' core/internal/api/dispatch_probe.go", OutputKind: "code", Explicit: true},
			{N: 2, Kind: "do", Do: "加 env 覆盖", Check: "grep -q 'ZERG_PROBE_TTL_S' core/internal/api/dispatch_probe.go", OutputKind: "code", Explicit: true},
		},
	}
	plan := &StepPlan{
		Kind: "composite",
		Why:  "改码涉及两处独立产出",
		Steps: []PlanStep{
			{Do: "在 dispatch_probe.go 末尾加函数", Check: "zerg code find probeTTLFromEnv"},
			{Do: "新建测试件", Check: "test -f core/internal/api/dispatch_probe_ttl_test.go"},
			{Do: "编译整个模块", Check: "cd core && go build ./..."},
			{Do: "跑用例", Check: ""},
		},
	}

	useSteps := applyPlan(task, plan)
	if !useSteps {
		t.Fatal("人给了步却走单回合（simple）")
	}
	if len(task.Steps) != 2 {
		t.Fatalf("步数被改写：%d（应保留 2）", len(task.Steps))
	}
	if task.Steps[0].Check != "grep -n 'probeTTL' core/internal/api/dispatch_probe.go" {
		t.Fatalf("判据被覆盖：%q", task.Steps[0].Check)
	}

	// 负控：壳步（默认占位）允许被评估重写
	shell := &Task{ID: "task-shell"}
	shell.Steps = defaultStepsFor(shell)
	_ = applyPlan(shell, plan)
	if len(shell.Steps) != len(plan.Steps) {
		t.Fatalf("壳步应被重写为 %d 步，实得 %d", len(plan.Steps), len(shell.Steps))
	}
}
