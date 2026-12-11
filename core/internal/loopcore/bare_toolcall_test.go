package loopcore

import "testing"

func tool(name string, props ...string) map[string]any {
	pr := map[string]any{}
	for _, p := range props {
		pr[p] = map[string]any{"type": "string"}
	}
	return map[string]any{"function": map[string]any{
		"name":       name,
		"parameters": map[string]any{"type": "object", "properties": pr},
	}}
}

// TestRepairBareToolCall_SoleMatch —— 参数名唯一落在某工具声明内 ⇒ 认领。
func TestRepairBareToolCall_SoleMatch(t *testing.T) {
	tools := []map[string]any{
		tool("code_show", "path"),
		tool("fs_write", "path", "content"),
	}
	// path 单独出现时两个工具都吃 ⇒ 多义；带上 content 才能唯一落到 fs_write。
	content := "<tool_call>\n<parameter=path>core/x.go</parameter>\n<parameter=content>hello</parameter>\n</tool_call>"
	calls := repairBareXMLToolCalls(content, tools)
	if len(calls) != 1 || calls[0].Name != "fs_write" {
		t.Fatalf("应唯一认领 fs_write，实得 %+v", calls)
	}
	if got := calls[0].Args["path"]; got != "core/x.go" {
		t.Fatalf("参数取错: %v", got)
	}
	if rest := stripBareXMLToolCalls(content); rest != "" {
		t.Fatalf("剥离后应为空，实得 %q", rest)
	}
}

// TestRepairBareToolCall_Ambiguous —— 两工具都能吃这套参数 ⇒ 不认（不猜）。
func TestRepairBareToolCall_Ambiguous(t *testing.T) {
	tools := []map[string]any{
		tool("a", "path"),
		tool("b", "path"),
	}
	content := "<tool_call><parameter=path>x</parameter></tool_call>"
	if calls := repairBareXMLToolCalls(content, tools); calls != nil {
		t.Fatalf("多义不该认领，实得 %+v", calls)
	}
}

// TestRepairBareToolCall_NoMatch —— 参数名不在任何工具声明内 ⇒ 不认。
func TestRepairBareToolCall_NoMatch(t *testing.T) {
	tools := []map[string]any{tool("code_show", "path")}
	content := "<tool_call><parameter=unknown_key>v</parameter></tool_call>"
	if calls := repairBareXMLToolCalls(content, tools); calls != nil {
		t.Fatalf("零候选不该认领，实得 %+v", calls)
	}
}

// TestRepairBareToolCall_HasFunctionName —— 已带 <function=> 的块不归本函数管。
func TestRepairBareToolCall_HasFunctionName(t *testing.T) {
	tools := []map[string]any{tool("code_show", "path")}
	content := "<tool_call><function=code_show><parameter=path>x</parameter></function></tool_call>"
	if calls := repairBareXMLToolCalls(content, tools); calls != nil {
		t.Fatalf("带函数名的块该交给既有解析，实得 %+v", calls)
	}
}

// TestHasBareParameterTag —— 多义裸块也要被识别（用于「先教一次」而不判死）。
func TestHasBareParameterTag(t *testing.T) {
	if !hasBareParameterTag("<tool_call><parameter=command>x</parameter></tool_call>") {
		t.Fatal("裸 parameter 块应命中")
	}
	if hasBareParameterTag("<tool_call><function=code_show><parameter=path>x</parameter></function></tool_call>") {
		t.Fatal("带 function 的块不该命中")
	}
	if hasBareParameterTag("普通正文") {
		t.Fatal("正文不该命中")
	}
}
