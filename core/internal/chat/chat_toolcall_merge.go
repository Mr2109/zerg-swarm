package chat

import (
	"encoding/json"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

// mergeToolCallDelta —— 把流式 tool_calls 的一片增量并进累积器（**按 index 合并**）。
//
// 为什么必须合并（2026-11-08 实测）：llama-server 的 SSE 流里会夹**空壳占位**
// （id / function.name / function.arguments 三个字段全空），一轮实测 16 条。
// 旧写法每片都 append ⇒ 库里落一串没有名字的「调用」：既执行不了、也不告警，
// 还会污染后续历史装配（模型看到一堆无参数调用，更不敢下笔）。
//
// 合并语义：
//   - 有 index ⇒ 同一 index 只有一条，后到的**非空**字段覆盖（原注释写明新版服务端给完整 JSON、非增量）
//   - 无 index ⇒ 按到达顺序各自成一条（老服务端）
//   - 全空的一片 ⇒ 只是把槽位撑开，不产生内容；收尾由调用方滤掉没有名字的
func mergeToolCallDelta(acc []agent.ToolCall, tc chatToolCall, parse func(string) map[string]any) []agent.ToolCall {
	idx := len(acc)
	if tc.Index != nil && *tc.Index >= 0 {
		idx = *tc.Index
	}
	for len(acc) <= idx {
		acc = append(acc, agent.ToolCall{})
	}
	cur := &acc[idx]
	if tc.ID != "" {
		cur.ID = tc.ID
	}
	if tc.Function.Name != "" {
		cur.Name = tc.Function.Name
	}
	if tc.Function.Arguments != "" {
		frag := tc.Function.Arguments
		// ★ 2026-12-15：两种上游形态 ——
		//   ① 增量分片（OpenAI/DeepSeek 标准流式：arguments 逐片拼，如 "{\"command\":" + "\"zerg code find…\"}"）
		//   ② 完整 JSON 重发（新版 llama-server：每片都是完整 JSON）
		//   ⇒ 已有累积、新片是完整 JSON 时才覆盖；否则拼接（旧实现只覆盖 ⇒ DeepSeek 只剩最后一片 ⇒ args 丢）。
		if cur.RawArgs != "" && strings.HasPrefix(strings.TrimSpace(frag), "{") &&
			json.Valid([]byte(frag)) && json.Valid([]byte(cur.RawArgs)) {
			cur.RawArgs = frag
		} else {
			cur.RawArgs += frag
		}
		cur.Args = parse(cur.RawArgs)
	}
	return acc
}

// finishToolCalls —— 收尾：只保留**有名字**的调用；空 id 补一个稳定值（历史装配需要配对键）。
func finishToolCalls(acc []agent.ToolCall) []agent.ToolCall {
	var out []agent.ToolCall
	for i := range acc {
		if acc[i].Name == "" {
			continue // 空壳占位，不是真调用
		}
		if acc[i].ID == "" {
			acc[i].ID = "call_" + itoa(i+1)
		}
		out = append(out, acc[i])
	}
	return out
}

// itoa 用包内既有实现（chat_tool_docsearch.go:233），不另立一份。
