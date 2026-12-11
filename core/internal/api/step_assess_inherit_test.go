package api

import "testing"

// step_assess_inherit_test.go —— 钉住「评估回合重写步清单后，原 kind=check/doc 的只读步
// 仍被判为文档步」（F1X 反馈 2026-12-09：step_assess.go applyPlan 第 205–216 行的 Kind 兜底）。
//
// 前置（读 applyPlan 第 184–196 行确认）：plan.Kind 必须为 "composite"
//（"simple" 会清空步清单并返回 false），plan.Inherit 必须为 false
//（否则沿用原步提前返回）。下面三条测试均设 Kind="composite"、
// Inherit=false（零值）。

// TestApplyPlanInheritsCheckKindAsDocStep —— a) 原步 Kind=check、OutputKind 空，
// plan 步 OutputKind 空 ⇒ 重写后仍判文档步。
func TestApplyPlanInheritsCheckKindAsDocStep(t *testing.T) {
	task := &Task{
		ID: "test-inherit-check",
		Steps: []TaskStep{
			{N: 1, Kind: "check", Do: "只读核对", Check: "true"},
		},
	}
	plan := &StepPlan{
		Kind:  "composite",
		Steps: []PlanStep{{Do: "只读核对", Check: "true"}},
	}

	applyPlan(task, plan)

	if len(task.Steps) != 1 {
		t.Fatalf("重写后步数 = %d，want 1", len(task.Steps))
	}
	if got := task.Steps[0].OutputKind; got != "check" {
		t.Errorf("原步 kind=check 应继承 OutputKind=check；got %q", got)
	}
	if !stepIsDocStepFor(task.Steps[0]) {
		t.Errorf("原步 kind=check、plan 未声明 output_kind ⇒ 应判文档步；got OutputKind=%q Doc=%v",
			task.Steps[0].OutputKind, task.Steps[0].Doc)
	}
}

// TestApplyPlanInheritsDocKindAsDocStep —— b) 原步 Kind=doc、OutputKind 空 ⇒ 同样判文档步。
func TestApplyPlanInheritsDocKindAsDocStep(t *testing.T) {
	task := &Task{
		ID: "test-inherit-doc",
		Steps: []TaskStep{
			{N: 1, Kind: "doc", Do: "只读核对", Check: "true"},
		},
	}
	plan := &StepPlan{
		Kind:  "composite",
		Steps: []PlanStep{{Do: "只读核对", Check: "true"}},
	}

	applyPlan(task, plan)

	if len(task.Steps) != 1 {
		t.Fatalf("重写后步数 = %d，want 1", len(task.Steps))
	}
	if got := task.Steps[0].OutputKind; got != "doc" {
		t.Errorf("原步 kind=doc 应继承 OutputKind=doc；got %q", got)
	}
	if !stepIsDocStepFor(task.Steps[0]) {
		t.Errorf("原步 kind=doc、plan 未声明 output_kind ⇒ 应判文档步；got OutputKind=%q Doc=%v",
			task.Steps[0].OutputKind, task.Steps[0].Doc)
	}
}

// TestApplyPlanDoesNotMisjudgePlainDoStep —— c) 原步 Kind=do、do 文本不含文档关键词、
// plan OutputKind 空 ⇒ 不得被误判成文档步（兜底只认 check/doc，do 不进闭集）。
func TestApplyPlanDoesNotMisjudgePlainDoStep(t *testing.T) {
	task := &Task{
		ID: "test-inherit-plain-do",
		Steps: []TaskStep{
			{N: 1, Kind: "do", Do: "实现功能", Check: "true"},
		},
	}
	plan := &StepPlan{
		Kind:  "composite",
		Steps: []PlanStep{{Do: "实现功能", Check: "true"}},
	}

	applyPlan(task, plan)

	if len(task.Steps) != 1 {
		t.Fatalf("重写后步数 = %d，want 1", len(task.Steps))
	}
	if got := task.Steps[0].OutputKind; got != "" {
		t.Errorf("原步 kind=do 不应继承 OutputKind；got %q", got)
	}
	if stepIsDocStepFor(task.Steps[0]) {
		t.Errorf("原步 kind=do、do 文本无文档关键词 ⇒ 不得判文档步；got OutputKind=%q Doc=%v",
			task.Steps[0].OutputKind, task.Steps[0].Doc)
	}
}
