package chat

// chat_toolcall_merge_test.go —— 流式 tool_calls 的「空壳占位」修复（2026-11-08 实测）
//
// 病象：一轮 SSE 流里夹了 16 条 id/name/arguments 全空的占位片，旧写法每片都 append
// ⇒ 库里落 16 条没有名字的「调用」，既不执行也不告警，还污染历史装配。
// 判据：① 全空片一律不得成条 ② 同 index 的多片须并成一条 ③ 无 index 服务端按到达顺序 ④ 空 id 补稳定值

import (
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

func mkDelta(index *int, id, name, args string) chatToolCall {
	var tc chatToolCall
	tc.Index = index
	tc.ID = id
	tc.Function.Name = name
	tc.Function.Arguments = args
	return tc
}

func ip(n int) *int { return &n }

func TestToolCallMergeDropsEmptyShells(t *testing.T) {
	var acc []agent.ToolCall
	for i := 0; i < 16; i++ {
		acc = mergeToolCallDelta(acc, mkDelta(nil, "", "", ""), parseToolArgs)
	}
	if got := finishToolCalls(acc); len(got) != 0 {
		t.Fatalf("16 条空壳应全部滤掉，实得 %d 条：%+v", len(got), got)
	}
}

func TestToolCallMergeSameIndexIsOneCall(t *testing.T) {
	var acc []agent.ToolCall
	acc = mergeToolCallDelta(acc, mkDelta(ip(0), "call_x", "zerg", ""), parseToolArgs)
	acc = mergeToolCallDelta(acc, mkDelta(ip(0), "", "", `{"command":"zerg version"}`), parseToolArgs)
	got := finishToolCalls(acc)
	if len(got) != 1 {
		t.Fatalf("同 index 两片应并成 1 条，实得 %d", len(got))
	}
	if got[0].Name != "zerg" || got[0].ID != "call_x" {
		t.Fatalf("名字/id 丢了：%+v", got[0])
	}
	if got[0].RawArgs != `{"command":"zerg version"}` {
		t.Fatalf("参数没并入：%q", got[0].RawArgs)
	}
	if got[0].Args["command"] != "zerg version" {
		t.Fatalf("参数没解析：%+v", got[0].Args)
	}
}

func TestToolCallMergeWithoutIndexKeepsOrder(t *testing.T) {
	var acc []agent.ToolCall
	acc = mergeToolCallDelta(acc, mkDelta(nil, "", "zerg", `{"command":"a"}`), parseToolArgs)
	acc = mergeToolCallDelta(acc, mkDelta(nil, "", "zerg", `{"command":"b"}`), parseToolArgs)
	got := finishToolCalls(acc)
	if len(got) != 2 {
		t.Fatalf("无 index 的两片应各自成条，实得 %d", len(got))
	}
	if got[0].Args["command"] != "a" || got[1].Args["command"] != "b" {
		t.Fatalf("顺序被改：%+v", got)
	}
}

func TestToolCallMergeSynthesizesMissingID(t *testing.T) {
	var acc []agent.ToolCall
	acc = mergeToolCallDelta(acc, mkDelta(ip(0), "", "zerg", `{"command":"x"}`), parseToolArgs)
	got := finishToolCalls(acc)
	if len(got) != 1 || got[0].ID == "" {
		t.Fatalf("缺 id 应补稳定值，实得 %+v", got)
	}
}
