package api

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

// TestParseStepPlan —— 评估输出解析：容忍围栏/噪声，但该拒的要拒。
func TestParseStepPlan(t *testing.T) {
	ok := []string{
		`{"kind":"simple","why":"一次能交付","steps":[]}`,
		"```json\n{\"kind\":\"composite\",\"why\":\"两段\",\"steps\":[{\"do\":\"改A\",\"check\":\"go build ./...\"},{\"do\":\"写报告\",\"check\":\"test -s /tmp/r.md\"}]}\n```",
		`前缀噪声 {"kind":"simple"} 后缀`,
	}
	for _, s := range ok {
		p, err := parseStepPlan(s)
		if err != nil {
			t.Errorf("应解析成功：%v（输入 %q）", err, s[:40])
			continue
		}
		if p.Kind != "simple" && p.Kind != "composite" {
			t.Errorf("kind 非法：%q", p.Kind)
		}
	}

	bad := []string{
		``,
		`{"kind":"maybe"}`,
		`{"kind":"composite","steps":[]}`,
		`{"kind":"composite","steps":[{"do":"x"}]}`,
		`not json at all`,
	}
	for _, s := range bad {
		if _, err := parseStepPlan(s); err == nil {
			t.Errorf("应拒绝：%q", s)
		}
	}
}

// TestApplyPlan —— simple 清步走单回合；composite 重拆；inherit 沿用。
func TestApplyPlan(t *testing.T) {
	// simple ⇒ 清步、不走步循环
	task := &Task{Steps: []TaskStep{{N: 1, Do: "旧", Check: "go build ./..."}}}
	if useSteps := applyPlan(task, &StepPlan{Kind: "simple"}); useSteps {
		t.Fatal("simple 不该走步循环")
	}
	if len(task.Steps) != 0 || task.Structure != "simple" {
		t.Fatalf("simple 应清步并记结构：%+v", task)
	}

	// composite ⇒ 按计划重建，步号 1..N
	task2 := &Task{}
	plan := &StepPlan{Kind: "composite", Steps: []PlanStep{
		{Do: "一", Check: "go build ./..."}, {Do: "二", Check: "test -s /tmp/x"}, {Do: "三", Check: "git status"},
	}}
	if !applyPlan(task2, plan) {
		t.Fatal("composite 应走步循环")
	}
	// 步数/步号照建；但「指向 /tmp」与「裸列举」两类判据按策略置空（G13/G14），
	// 不是被丢步 —— 步还在，判据降级为「无判据」。
	if len(task2.Steps) != 3 || task2.Steps[2].N != 3 {
		t.Fatalf("重建不对：%+v", task2.Steps)
	}
	if task2.Steps[0].Check == "" {
		t.Fatalf("go build 判据不该被置空：%+v", task2.Steps[0])
	}
	if task2.Steps[1].Check != "" {
		t.Fatalf("/tmp 目标判据应置空（不可用），实得 %q", task2.Steps[1].Check)
	}
	if task2.Steps[2].Check != "" {
		t.Fatalf("裸 git status 判据应置空（恒真），实得 %q", task2.Steps[2].Check)
	}

	// inherit ⇒ 沿用现有步，不被覆盖
	task3 := &Task{Steps: []TaskStep{{N: 1, Do: "保留我", Check: "go build ./..."}}}
	if !applyPlan(task3, &StepPlan{Kind: "composite", Inherit: true, Steps: []PlanStep{{Do: "新", Check: "go build ./..."}}}) {
		t.Fatal("inherit 应走步循环")
	}
	if task3.Steps[0].Do != "保留我" {
		t.Fatalf("inherit 不该覆盖现有步：%+v", task3.Steps[0])
	}
}

// TestAssessmentExecRejectsWrites —— 评估回合的执行口必须拒写（只读的硬保证）。
func TestAssessmentExecRejectsWrites(t *testing.T) {
	// 复用 runTaskSteps 的只读判定口径：写类调用必须被识别
	if isRO := isReadOnlyForAssess("write_file", map[string]any{"path": "a.go"}); isRO {
		t.Fatal("write_file 不该被判只读")
	}
	if isRO := isReadOnlyForAssess("fs_write", map[string]any{}); isRO {
		t.Fatal("fs_write 不该被判只读")
	}
	if isRO := isReadOnlyForAssess("zerg", map[string]any{"command": "zerg fs write a.go --content x"}); isRO {
		t.Fatal("zerg fs write 不该被判只读")
	}
	if isRO := isReadOnlyForAssess("zerg", map[string]any{"command": "zerg code show a.go"}); !isRO {
		t.Fatal("code show 应判只读")
	}
}

// isReadOnlyForAssess —— 与生产同源（评估回合执行口用的就是它）。
func isReadOnlyForAssess(name string, args map[string]any) bool {
	return loopcore.IsReadOnlyToolCall(name, args)
}
