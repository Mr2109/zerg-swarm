package api

// step_assess_align_test.go —— GAP-20261209-13 的判据。
//
// 病：评估把 4 步重写成 6 步后，按**序号**继承 output_kind 会错位 ⇒
// 只读复查步被当改码步、判「仓库无改动 ⇒ 无产物」，任务停在那儿（2026-12-09 实测）。
// 治法：步数不同时按 Do 文本归一对齐；唯一命中才继承，否则留空回落保守判定。

import "testing"

func TestPlanOrigStepForSameLengthUsesIndex(t *testing.T) {
	task := &Task{Steps: []TaskStep{
		{N: 1, Do: "甲", OutputKind: "check"},
		{N: 2, Do: "乙", OutputKind: "code"},
	}}
	plan := &StepPlan{Steps: []PlanStep{{Do: "甲改"}, {Do: "乙改"}}}
	got := planOrigStepFor(task, plan, 1)
	if got == nil || got.OutputKind != "code" {
		t.Fatalf("步数相同时应按序号取到第 2 步（code），实得 %+v", got)
	}
}

func TestPlanOrigStepForRewrittenAlignsByDo(t *testing.T) {
	// 原 2 步 → 评估重写成 3 步（中间的只读复查步被插在中间）
	task := &Task{Steps: []TaskStep{
		{N: 1, Do: "插入第一行注释", Kind: "do"},
		{N: 2, Do: "只读复查第一行", Kind: "check"},
	}}
	plan := &StepPlan{Steps: []PlanStep{
		{Do: "插入第一行注释"},
		{Do: "只读复查第一行"},
		{Do: "追加第二行注释"},
	}}
	got := planOrigStepFor(task, plan, 1)
	if got == nil {
		t.Fatal("重写后应按 Do 文本对齐到「只读复查第一行」")
	}
	if got.Kind != "check" {
		t.Fatalf("应对齐到 Kind=check 的原步，实得 %+v", got)
	}
}

func TestPlanOrigStepForNoMatchReturnsNil(t *testing.T) {
	task := &Task{Steps: []TaskStep{{N: 1, Do: "完全不同的一步", Kind: "check"}}}
	plan := &StepPlan{Steps: []PlanStep{{Do: "甲"}, {Do: "乙"}}}
	if got := planOrigStepFor(task, plan, 0); got != nil {
		t.Fatalf("对不上时应返回 nil（✗ 猜一个），实得 %+v", got)
	}
}

func TestPlanOrigStepForAmbiguousReturnsNil(t *testing.T) {
	task := &Task{Steps: []TaskStep{
		{N: 1, Do: "同一句话", Kind: "check"},
		{N: 2, Do: "同一句话", Kind: "do"},
	}}
	plan := &StepPlan{Steps: []PlanStep{{Do: "同一句话"}, {Do: "别的话"}, {Do: "第三步"}}}
	if got := planOrigStepFor(task, plan, 0); got != nil {
		t.Fatalf("多处命中时应放弃对齐，实得 %+v", got)
	}
}
