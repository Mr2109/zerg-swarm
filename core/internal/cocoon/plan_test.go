package cocoon

import (
	"testing"
)

// TestBuildUpgradePlanOrder 验证 A→B 依赖（B 依赖 A）时输出顺序 A 在 B 前
func TestBuildUpgradePlanOrder(t *testing.T) {
	apps := []PlanApp{
		{Name: "B", Version: "2.0", Dependencies: []string{"A"}},
		{Name: "A", Version: "1.0", Dependencies: []string{}},
	}

	plan, err := BuildUpgradePlan(apps)
	if err != nil {
		t.Fatalf("BuildUpgradePlan 失败：%v", err)
	}

	if len(plan.Steps) != 2 {
		t.Fatalf("期望 2 步，实际 %d 步", len(plan.Steps))
	}

	// A 必须在 B 前
	if plan.Steps[0].App.Name != "A" {
		t.Errorf("期望第一步是 A，实际是 %s", plan.Steps[0].App.Name)
	}
	if plan.Steps[1].App.Name != "B" {
		t.Errorf("期望第二步是 B，实际是 %s", plan.Steps[1].App.Name)
	}
}

// TestBuildUpgradePlanCheckpoints 验证每步都带健康检查点
func TestBuildUpgradePlanCheckpoints(t *testing.T) {
	apps := []PlanApp{
		{Name: "A", Version: "1.0"},
		{Name: "B", Version: "2.0", Dependencies: []string{"A"}},
		{Name: "C", Version: "3.0", Dependencies: []string{"B"}},
	}

	plan, err := BuildUpgradePlan(apps)
	if err != nil {
		t.Fatalf("BuildUpgradePlan 失败：%v", err)
	}

	for i, step := range plan.Steps {
		if len(step.Checkpoints) == 0 {
			t.Errorf("步骤 %d (%s) 缺少健康检查点", i+1, step.App.Name)
		}
	}
}

// TestBuildUpgradePlanCycle 验证有环依赖时报错
func TestBuildUpgradePlanCycle(t *testing.T) {
	apps := []PlanApp{
		{Name: "A", Version: "1.0", Dependencies: []string{"B"}},
		{Name: "B", Version: "2.0", Dependencies: []string{"A"}},
	}

	_, err := BuildUpgradePlan(apps)
	if err == nil {
		t.Fatal("期望环依赖报错，实际无错误")
	}
}

// TestValidatePlan 验证计划完整性检查
func TestValidatePlan(t *testing.T) {
	// 空计划应报错
	if err := ValidatePlan(nil); err == nil {
		t.Error("期望空计划报错")
	}

	// 无步骤应报错
	if err := ValidatePlan(&UpgradePlan{}); err == nil {
		t.Error("期望无步骤计划报错")
	}

	// 正常计划应通过
	plan := &UpgradePlan{
		Steps: []UpgradeStep{
			{App: PlanApp{Name: "A"}, Checkpoints: []string{"check"}},
		},
	}
	if err := ValidatePlan(plan); err != nil {
		t.Errorf("期望正常计划通过，实际报错：%v", err)
	}
}
