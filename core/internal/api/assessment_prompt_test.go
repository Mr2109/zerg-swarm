package api

import (
	"strings"
	"testing"
)

// TestAssessmentPromptExpandsStepLimit —— 提示词里的步数上限必须**展开成数字**。
// 回归背景（2026-12-08）：那段是 `b.WriteString` 裸字符串，`%d` 原样进了提示词
// ⇒ 模型看到的是字面「%d 步以内」，等于没给上限。
func TestAssessmentPromptExpandsStepLimit(t *testing.T) {
	task := &Task{ID: "t-prompt", Description: "改一处并跑测试", Status: StatusQueued}
	got := assessmentPrompt(task)
	if strings.Contains(got, "%d") {
		t.Fatalf("提示词里不该残留 %%d（未被格式化）：\n%s", got)
	}
	if !strings.Contains(got, "12 步以内") {
		t.Fatalf("提示词里应出现展开后的上限「12 步以内」：\n%.200s", got)
	}
}

// TestAssessmentPromptForceCompositeAtLeastTwo —— ForceComposite 时仍要求至少 2 步（口径不变）。
func TestAssessmentPromptForceCompositeAtLeastTwo(t *testing.T) {
	task := &Task{ID: "t-prompt2", Description: "x", Status: StatusQueued, ForceComposite: true}
	got := assessmentPrompt(task)
	if !strings.Contains(got, "至少 2 步") {
		t.Fatalf("ForceComposite 提示丢了：\n%.200s", got)
	}
}

// TestAssessmentPromptSplitsCodeChangeIntoTriplet —— 改码类应明确给出「改码 → 编译 → 跑测」三连步模板。
// 背景：任务面那条「建议3」要求把 composite 一步拆成三个连续交付步，落点就在这段提示词。
func TestAssessmentPromptSplitsCodeChangeIntoTriplet(t *testing.T) {
	task := &Task{ID: "t-prompt3", Description: "改一处并跑测试", Status: StatusQueued}
	got := assessmentPrompt(task)
	for _, want := range []string{"改码 → 编译 → 跑测", "go build ./...", "go test ./"} {
		if !strings.Contains(got, want) {
			t.Fatalf("提示词缺 %q：\n%.400s", want, got)
		}
	}
}
