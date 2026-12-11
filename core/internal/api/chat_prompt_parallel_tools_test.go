// chat_prompt_parallel_tools_test.go — GAP-20261101-01 的**基础提示**回归牙。
//
// 缺口原文（2026-11-01 · 源句 core/internal/api/chat_handlers.go:76）：
//
//	一处写「批量合并到同一次回复」，另一处要求「每个 <tool_call> 内是一个 JSON 对象」
//	⇒ 模型把多条塞进一个标签，吐出空 <tool_call></tool_call> 然后空转到墙钟。
//
// 判据（只读文本，纯函数）：
//
//	① 并行规则必须把「多条独立命令」与「每条各一个标签、一标签一调用」写在一起
//	   —— 只有前半句（放同一次回复）没有后半句，就是原缺口的成因；
//	② 不许再出现「一标签一 JSON 对象」这种**无条件 JSON** 口径（XML 会话照抄必空转）；
//	③ 写法必须按会话格式分支（XML 会话 / JSON 会话），且与工具段真教的格式一致
//	   —— 工具段（chat.BuildHermesToolPrompt）才是模型真正看到的格式说明；
//	④ 反例：整段提示里「首词逐字 zerg」等既有铁律不许被这条改动挤掉（防止为了自洽删过头）。
package api

import (
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// parallelRuleLine — 取基础提示里讲「多条独立命令」的那一段（没有就判红）。
func parallelRuleLine(t *testing.T, p string) string {
	t.Helper()
	for _, line := range strings.Split(p, "\n") {
		if strings.Contains(line, "多条互相独立的 zerg 命令") {
			return line
		}
	}
	t.Fatalf("基础提示里找不到「多条互相独立的 zerg 命令」这一段 —— 并行口径被删了？")
	return ""
}

func TestChatSystemPromptParallelToolsRule(t *testing.T) {
	p := chatSystemPromptResolved()
	line := parallelRuleLine(t, p)

	// ① 前后半句必须同时在场：能批量发（同一次回复）∧ 每条各一个标签 ∧ 一标签一调用。
	for _, want := range []string{
		"同一次回复",
		"每条命令各自一个 <tool_call>",
		"只放**一个**调用",
		"不要把多条塞进同一个标签",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("并行规则缺半句 %q —— 原缺口就是「只说能批量、不说怎么拆」\n  现文：%s", want, line)
		}
	}

	// ② 无条件 JSON 口径必须消失（XML 会话照抄 ⇒ 空标签空转）。
	if strings.Contains(line, "只放一个 JSON 对象") || strings.Contains(line, "一个标签内只放一个 JSON") {
		t.Errorf("并行规则又写成「一标签一 JSON 对象」（无条件 JSON）——XML 会话会照抄成空 <tool_call></tool_call>\n  现文：%s", line)
	}

	// ③ 写法按会话分支，且与工具段一致：两处都必须点名「多个 <tool_call> 标签」是并行的正解。
	if !strings.Contains(line, "XML 会话") || !strings.Contains(line, "JSON 会话") {
		t.Errorf("并行规则没有按会话格式分支（XML 会话 / JSON 会话）\n  现文：%s", line)
	}
	for name, tool := range map[string]string{
		"xml":  chat.BuildHermesToolPrompt(nil),
		"json": chat.BuildHermesToolPrompt(&chat.ToolRuntime{ToolFormat: "json_in_tag"}),
	} {
		if !strings.Contains(tool, "写多个 <tool_call> 标签") {
			t.Errorf("[%s] 工具段没教「多条独立调用 = 写多个 <tool_call> 标签」——基础提示与工具段口径分家", name)
		}
	}

	// ④ 反例：改动不许把既有铁律挤掉。
	for _, keep := range []string{"首词逐字 zerg", "{{REPO_ROOT}}"} {
		if !strings.Contains(chatSystemPrompt, keep) {
			t.Errorf("基础提示丢了既有铁律 %q", keep)
		}
	}
}
