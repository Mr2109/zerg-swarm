// chat_tool_accounting_test.go — 记账字段的**存储面**实测（GAP-20261107-12）。
//
// 病状（实测 chat_20261107_174744_a1340f）：27 条 assistant 逐步行 tool_calls 全空、
// 27 条 tool 行 tool_name 全空 —— 内核 Meta 里有，落库适配层整袋丢了。这里钉住存储面：
// tool_calls / tool_call_id / tool_name 写进去、读回来一字不差，且老库能平滑加列。
package chat

import "testing"

func TestMessageToolCallAccountingRoundTrip(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "记账面")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}

	const calls = `[{"id":"call_1_1","type":"function","function":{"name":"zerg","arguments":"{\"command\":\"zerg gate check --fast\"}"}}]`
	if _, err := st.AddMessage(&Message{
		SessionID: se.ID, Role: "assistant", Content: `{"command":"zerg gate check --fast"}`,
		ToolCalls: calls, Active: true, StepIndex: 1, Timestamp: now(),
	}); err != nil {
		t.Fatalf("写 assistant 失败: %v", err)
	}
	if _, err := st.AddMessage(&Message{
		SessionID: se.ID, Role: "tool", Content: "rc=0",
		ToolCallID: "call_1_1", ToolName: "zerg", Active: true, StepIndex: 2, Timestamp: now(),
	}); err != nil {
		t.Fatalf("写 tool 失败: %v", err)
	}

	msgs, err := st.ListMessages(se.ID)
	if err != nil {
		t.Fatalf("读消息失败: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("应读回 2 行，实际 %d", len(msgs))
	}
	if msgs[0].ToolCalls != calls {
		t.Fatalf("assistant.tool_calls 读回不一致：%q", msgs[0].ToolCalls)
	}
	if msgs[1].ToolCallID != "call_1_1" {
		t.Fatalf("★ tool.tool_call_id 丢失（历史重装即孤儿）：%q", msgs[1].ToolCallID)
	}
	if msgs[1].ToolName != "zerg" {
		t.Fatalf("tool.tool_name 丢失：%q", msgs[1].ToolName)
	}

	// 发送面读的是 GetActiveMessages —— 同字段必须也在（附带 suspect 列的选择列表）。
	act, err := st.GetActiveMessages(se.ID)
	if err != nil {
		t.Fatalf("读活动消息失败: %v", err)
	}
	if len(act) != 2 || act[1].ToolCallID != "call_1_1" || act[0].ToolCalls != calls {
		t.Fatalf("GetActiveMessages 记账字段不一致：%+v", act)
	}
}
