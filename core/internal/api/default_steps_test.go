package api

import (
	"strings"
	"testing"
)

// TestDefaultStepsFor —— 兜底三步必须是**真步**（★ 2026-11-18）。
//
// 钉住四件事，任何一条回退都会红：
//  1. 恰好三步，步号 1..3 连续（CLI 侧按 N 定位，断号即「步号不存在」）；
//  2. do 非空，且第 1 步带任务描述（模型要知道做什么）；
//  3. check 非空且能照抄（含任务 id）；
//  4. kind 依次 do/check/done（顺序不变）。
func TestDefaultStepsFor(t *testing.T) {
	const id = "task-1790349128689104000"
	const desc = "[Q-193] 技能瘦身：references 155 件 → 收口"
	steps := defaultStepsFor(&Task{ID: id, Description: desc})

	if len(steps) != 3 {
		t.Fatalf("兜底步数 = %d，要 3", len(steps))
	}
	wantKinds := []string{"do", "check", "done"}
	for i, s := range steps {
		if s.N != i+1 {
			t.Errorf("第 %d 步的步号 = %d，要 %d（断号会让 task step done --n 报「不存在」）", i+1, s.N, i+1)
		}
		if strings.TrimSpace(s.Do) == "" {
			t.Errorf("第 %d 步 do 为空（空壳步 ⇒ task steps 显示 do= 空白）", i+1)
		}
		// ★ 政策变更（2026-11-20）：兜底步**不许**再自带「zerg task diff/steps/show」这类
		// 列举命令（恒真：无改动也 rc=0）。没有 acceptance 时判据就该留空，由产物判定兜住。
		if strings.TrimSpace(s.Check) != "" && stepCheckVacuous(s.Check) {
			t.Errorf("第 %d 步 check 是恒真判据：%q", i+1, s.Check)
		}
		if s.Kind != wantKinds[i] {
			t.Errorf("第 %d 步 kind = %q，要 %q", i+1, s.Kind, wantKinds[i])
		}
		if s.Label() == "" {
			t.Errorf("第 %d 步 Label() 为空", i+1)
		}
	}
	if !strings.Contains(steps[0].Do, "Q-193") {
		t.Errorf("第 1 步 do 没带任务描述：%q", steps[0].Do)
	}
}

// TestNormalizeTaskSteps —— 老件（只有 kind/text、无 n/do）读入后必须能补齐。
func TestNormalizeTaskSteps(t *testing.T) {
	task := &Task{Steps: []TaskStep{
		{Kind: "do", Text: "老件的第一步"},
		{Text: "老件的第二步（连 kind 都没有）"},
	}}
	normalizeTaskSteps(task)

	if task.Steps[0].N != 1 || task.Steps[1].N != 2 {
		t.Fatalf("步号没补齐：%d / %d", task.Steps[0].N, task.Steps[1].N)
	}
	if task.Steps[0].Do != "老件的第一步" {
		t.Errorf("do 没从 text 回落：%q", task.Steps[0].Do)
	}
	if task.Steps[1].Kind == "" {
		t.Error("kind 没按位补")
	}
	// 幂等：再跑一遍不变
	before := task.Steps[1]
	normalizeTaskSteps(task)
	if task.Steps[1] != before {
		t.Error("normalize 不幂等")
	}
}
