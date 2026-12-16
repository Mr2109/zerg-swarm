// chat_multi_tool_round_test.go — GAP-20261101-01 真判据的解析面牙。
//
// 缺口原文：模型把多条命令塞进一个标签、吐出空 <tool_call></tool_call> 后空转到墙钟。
// 真判据（原文口径注）：同一轮里两条独立命令应各自成 <tool_call> 标签并都被执行
// （观测面 tool 事件 >= 2）。
//
// 这里守两件纯函数能证的事：
//
//	① 一份 assistant 正文里并列两个 `<tool_call>` 块（手搓原句的 zerg agent ls / zerg route ls）
//	   ⇒ 解析出 **2 条**调用、顺序与命令逐字、各自 RawCall 独立（执行面按 ToolCalls 逐条跑 ⇒ 2 个 tool 事件）；
//	② 空信封 `<tool_call></tool_call>`（原缺口吐出的形态）⇒ 0 条调用 ∧ 判为坏格式轮
//	   —— 它是「坏轮」不是「答完了」，压缩/回灌面才不会把它当交付物原样回灌。
package chat

import (
	"strings"
	"testing"
)

// TestParseTwoIndependentCommandsInOneTurn — 一轮两条独立命令 ⇒ 两条调用，不并成一条。
func TestParseTwoIndependentCommandsInOneTurn(t *testing.T) {
	content := "先并行跑两条。\n" +
		"<tool_call>\n<function=zerg>\n<parameter=command>zerg agent ls</parameter>\n</function>\n</tool_call>\n" +
		"<tool_call>\n<function=zerg>\n<parameter=command>zerg route ls</parameter>\n</function>\n</tool_call>"

	calls := parseXMLToolCalls(content)
	if len(calls) != 2 {
		t.Fatalf("期望 2 条调用（一条命令一条），实得 %d：%+v", len(calls), calls)
	}
	for i, want := range []string{"zerg agent ls", "zerg route ls"} {
		if calls[i].Name != "zerg" {
			t.Errorf("第 %d 条工具名应为 zerg，实得 %q", i+1, calls[i].Name)
		}
		got, _ := calls[i].Args["command"].(string)
		if got != want {
			t.Errorf("第 %d 条命令应逐字 %q，实得 %q", i+1, want, got)
		}
		if !strings.Contains(calls[i].RawCall, want) {
			t.Errorf("第 %d 条 RawCall 没包住原标签：%q", i+1, calls[i].RawCall)
		}
	}
	if calls[0].RawCall == calls[1].RawCall {
		t.Errorf("两条调用指向同一个 <tool_call> 块（执行面会只跑一条）")
	}

	// 剥壳后正文只剩那句自述 —— 两条标签都剥干净（否则回灌会把信封再喂一遍）。
	rest := stripXMLToolCalls(content)
	if strings.Contains(rest, "<tool_call>") {
		t.Errorf("剥壳后仍残留信封：%q", rest)
	}
	if !strings.Contains(rest, "先并行跑两条") {
		t.Errorf("剥壳把正文吃掉了：%q", rest)
	}
}

// TestEmptyEnvelopeIsBadRoundNotAnswer — 空信封 ⇒ 0 调用 ∧ 坏格式轮（原缺口的空转形态）。
func TestEmptyEnvelopeIsBadRoundNotAnswer(t *testing.T) {
	for _, content := range []string{
		"<tool_call></tool_call>",
		"先跑两条。\n<tool_call></tool_call>",
	} {
		if calls := parseXMLToolCalls(content); len(calls) != 0 {
			t.Errorf("空信封不该解出调用（%q）：%+v", content, calls)
		}
		bad, why := IsBadToolRound(content, "")
		if !bad {
			t.Errorf("空信封必须判坏轮（否则被当交付物、下一轮照样空转）：%q", content)
		} else if why == "" {
			t.Errorf("坏轮必须给原因串（进 🧹 日志/取证面）：%q", content)
		}
	}
}
