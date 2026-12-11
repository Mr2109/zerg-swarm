package api

import (
	"strings"
	"testing"
)

// TestStepPromptLastStepReportRule 钉住步提示词口径：
// 末步要 report、非末步不许写 report。
func TestStepPromptLastStepReportRule(t *testing.T) {
	task := &Task{
		ID:          "TASK-20261126-01",
		Description: "钉住步提示词末步 report 口径",
		Steps: []TaskStep{
			{N: 1, Do: "勘察", Check: "有证据"},
			{N: 2, Do: "收口", Check: "报告落盘"},
		},
	}

	// 断言1：两步任务取第 0 个（非末步）⇒ 输出含「不要写 report.md」
	p0 := stepPrompt(task, 0)
	if !strings.Contains(p0, "不要写 report.md") {
		t.Errorf("非末步提示词应含「不要写 report.md」，实际: %s", p0)
	}

	// 断言2：同任务取第 1 个（末步）⇒ 含「report.md」但不含「不要写 report.md」
	p1 := stepPrompt(task, 1)
	if !strings.Contains(p1, "report.md") {
		t.Errorf("末步提示词应含「report.md」，实际: %s", p1)
	}
	if strings.Contains(p1, "不要写 report.md") {
		t.Errorf("末步提示词不应含「不要写 report.md」，实际: %s", p1)
	}

	// 断言3：两步任务的第 1 个（末步）⇒ 输出含任务 ID（归属点名）
	if !strings.Contains(p1, task.ID) {
		t.Errorf("末步提示词应含任务 ID %q，实际: %s", task.ID, p1)
	}
}
