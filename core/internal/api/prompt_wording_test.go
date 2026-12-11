// prompt_wording_test.go 钉住两段提示词的关键措辞，防回归。
// 事故①：assessmentPrompt 反引号原始字符串被插入反引号示例 ⇒ 整包语法错。
// 事故②：stepPrompt「产物写 <路径>（…）」被改写 ⇒ 包内正则 产物写 (\S+?)（ 匹配不到。
package api

import (
	"strings"
	"testing"
)

func TestStepPromptWording(t *testing.T) {
	task := &Task{ID: "t", Steps: []TaskStep{{N: 1, Do: "改一件", Check: "test 1 -eq 1"}}}
	out := stepPrompt(task, 0)
	if !strings.Contains(out, "产物写 ") {
		t.Errorf("stepPrompt 输出缺 '产物写 '，正则形状可能已破: %q", out)
	}
	if !strings.Contains(out, "（") {
		t.Errorf("stepPrompt 输出缺全角括号 '（'，正则形状可能已破: %q", out)
	}
	if !strings.Contains(out, "真的动手") {
		t.Errorf("stepPrompt 输出缺 '真的动手'，写盘口径可能已丢: %q", out)
	}
}

func TestAssessmentPromptWording(t *testing.T) {
	task := &Task{ID: "t", Description: "改一件"}
	out := assessmentPrompt(task)
	if !strings.Contains(out, "整件覆写") {
		t.Errorf("assessmentPrompt 输出缺 '整件覆写'，禁整件重写规则可能已丢: %q", out)
	}
}
