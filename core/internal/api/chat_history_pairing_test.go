// chat_history_pairing_test.go — 历史装配的**配对面**实测（GAP-20261107-12）。
//
// 存储面补了 tool_calls / tool_call_id 之后，发送面必须把它们带进请求：
//
//	· assistant 行带标准 tool_calls ⇒ 调用可被端点认出；
//	· tool 行带 tool_call_id ⇒ 结果不再成孤儿；
//	· 收尾行存的 `chat.ToolTrace` 轨迹形态**不是**调用，必须过滤掉（否则严格端点报
//	  「tool_calls 后面没跟 tool 消息」）。
package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

func TestHistoryMsgKeepsToolPairing(t *testing.T) {
	const calls = `[{"id":"call_1_1","type":"function","function":{"name":"zerg","arguments":"{\"command\":\"zerg gate check --fast\"}"}}]`
	asst := historyMsg(&chat.Message{Role: "assistant", Content: `{"command":"zerg gate check --fast"}`, ToolCalls: calls})
	arr, ok := asst["tool_calls"].([]any)
	if !ok || len(arr) != 1 {
		t.Fatalf("★ assistant 历史必须带 tool_calls，实际 %+v", asst["tool_calls"])
	}
	obj := arr[0].(map[string]any)
	if obj["id"] != "call_1_1" {
		t.Fatalf("tool_calls[0].id 变了：%+v", obj)
	}

	tool := historyMsg(&chat.Message{Role: "tool", Content: "rc=0", ToolCallID: "call_1_1", ToolName: "zerg"})
	if got, _ := tool["tool_call_id"].(string); got != "call_1_1" {
		t.Fatalf("★ tool 历史必须带同值 tool_call_id（否则成孤儿），实际 %+v", tool)
	}
	if tool["content"] != "rc=0" {
		t.Fatalf("tool 正文被动了：%+v", tool)
	}

	// 老库（没有 id）⇒ 逐字节与改动前一致：不添字段。
	old := historyMsg(&chat.Message{Role: "tool", Content: "rc=0"})
	if _, has := old["tool_call_id"]; has {
		t.Fatalf("老库 tool 行不得凭空造 id：%+v", old)
	}
}

func TestMessageFromPersistKeepsMeta(t *testing.T) {
	// 内核 PersistRecord.Meta 的真实形态（run.go:749-757）
	rec := loopcore.PersistRecord{
		Step: 3, Round: 1, Role: "tool", Content: "rc=0",
		Meta: map[string]any{"round": 1, "tool_call_id": "call_1_1", "tool_name": "zerg"},
	}
	m := messageFromPersist("s1", rec, "ornith-1.5-35b")
	if m.ToolCallID != "call_1_1" || m.ToolName != "zerg" || m.StepIndex != 3 {
		t.Fatalf("★ 落库适配层又丢了记账字段：%+v", m)
	}

	asst := loopcore.PersistRecord{
		Step: 2, Round: 1, Role: "assistant", Content: `{"command":"zerg x"}`,
		Meta: map[string]any{"round": 1, "tool_calls": []any{map[string]any{
			"id": "call_1_1", "type": "function",
			"function": map[string]any{"name": "zerg", "arguments": `{"command":"zerg x"}`},
		}}},
	}
	ma := messageFromPersist("s1", asst, "ornith-1.5-35b")
	if !strings.Contains(ma.ToolCalls, `"call_1_1"`) {
		t.Fatalf("★ assistant.tool_calls 未落库：%q", ma.ToolCalls)
	}
	if !strings.Contains(ma.ToolCalls, `"function"`) {
		t.Fatalf("tool_calls 形态应原样搬运：%q", ma.ToolCalls)
	}
}

func TestHistoryMsgDropsTraceShape(t *testing.T) {
	// 收尾那条 assistant 的 tool_calls 列存的是 ToolTrace（call_id/name/args/result），
	// 形态不是 OpenAI 调用 ⇒ 一个都不许当 tool_calls 发。
	tr, err := json.Marshal([]chat.ToolTrace{{CallID: "call_1_1", Name: "zerg", Result: "rc=0"}})
	if err != nil {
		t.Fatal(err)
	}
	got := historyMsg(&chat.Message{Role: "assistant", Content: "完成", ToolCalls: string(tr)})
	if _, has := got["tool_calls"]; has {
		t.Fatalf("★ 轨迹形态不得当调用发出去（会造出无配对的 tool_calls）：%+v", got["tool_calls"])
	}
}
