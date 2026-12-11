package chat

// unclosed_toolcall_test.go —— 形态 E：`<tool_call>` 只开不闭（2026-12-07）。
//
// 现场（ME 路真跑）：模型吐出
//
//	<tool_call>
//	<function=zerg>
//	<parameter=argv>["zerg","fs","write",…]</parameter>
//	</function>
//
// —— 什么都不缺，**只差一个 `</tool_call>`** ⇒ 旧判定落到 broken 档，连撞 5 次整轮
// `tool_call_parse_failed`（`error.kind=failed · detail=turn_error`），它已经写好的正文一起丢。
//
// 纪律：只补**收尾标签**；函数名或闭合参数缺一 ⇒ 仍判坏格式（不猜不补）。

import "testing"

const unclosedArgv = "<tool_call>\n<function=zerg>\n<parameter=argv>[\"zerg\",\"version\"]</parameter>\n</function>"

func TestUnclosedToolCallIsRepaired(t *testing.T) {
	calls, rest, broken := parseTextToolCalls(unclosedArgv, nil)
	if len(calls) != 1 {
		t.Fatalf("缺 </tool_call> 但函数名与参数都完整 ⇒ 应认领 1 条，实得 %d（broken=%v）", len(calls), broken)
	}
	if calls[0].Name != "zerg" {
		t.Fatalf("工具名错：%q", calls[0].Name)
	}
	if broken {
		t.Fatalf("已认领的块不该再标 broken")
	}
	if rest != "" {
		t.Fatalf("整段都是调用 ⇒ 正文应为空，实得 %q", rest)
	}
}

// 负控①：有函数名、但参数没闭合 ⇒ 不许补（不猜参数内容）。
func TestUnclosedToolCallNeedsClosedParameter(t *testing.T) {
	content := "<tool_call>\n<function=zerg>\n<parameter=argv>[\"zerg\",\"version\"]\n</function>"
	if calls, _, _ := parseTextToolCalls(content, nil); len(calls) != 0 {
		t.Fatalf("参数没闭合不该认领，实得 %d 条", len(calls))
	}
}

// 负控②：有闭合参数、但没有函数名 ⇒ 不许猜工具名。
func TestUnclosedToolCallNeedsFunctionName(t *testing.T) {
	content := "<tool_call>\n<parameter=argv>[\"zerg\",\"version\"]</parameter>\n</tool_call>"
	if calls, _, _ := parseTextToolCalls(content, nil); len(calls) != 0 {
		t.Fatalf("没有 <function=> 不该猜工具名，实得 %d 条", len(calls))
	}
}
