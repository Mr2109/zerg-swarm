// compress_gap20261101_04_test.go — GAP-20261101-04 的回归牙：**工具输出不许变成空壳**。
//
// 缺口原文（2026-11-01 · 会话 chat_20261101_035412_103d8b）：一轮里 8 次工具调用，
// 每条结果模型都只看到「compressed, no content visible」——工具确实跑成功了（观测面
// 50 条 tool 事件全 ok），但正文到不了模型手里，等于全程瞎着干活，最后 max_rounds 降级。
//
// 本件钉两段（都是「模型实收的正文」这一件事，不改任何行为）：
//
//	① 压缩面：8 条大工具输出被压之后，凡留在窗口里的 tool 消息**必须还带可见正文**
//	   （头/尾片段），不许只剩一句标记/指针 ⇒ 模型不会拿到「有调用、没内容」的空壳；
//	② 回传面：一轮 8 个调用执行完，下一发请求里 8 条 tool 消息的 content **逐条带
//	   各自的结果正文**（不是 [成功·N字] 壳、不是空串）。
package loopcore

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// gap44BigToolOutput — 造一条「较大的」工具输出（首尾各带可认锚点，中间是可压的长正文）。
func gap44BigToolOutput(i int) string {
	head := fmt.Sprintf("GAP44-OUT-%d-HEAD 命令：zerg help task\n", i)
	tail := fmt.Sprintf("GAP44-OUT-%d-TAIL 结束\n", i)
	return head + strings.Repeat("· 正文中段（可压）     ", 300) + "\n" + tail
}

// gap44Session — 8 轮工具调用（assistant + tool 成对），外加一句用户收口。
func gap44Session() []map[string]any {
	msgs := []map[string]any{{"role": "user", "content": "用 8 条命令把 task 族查清楚"}}
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("call_%d", i)
		msgs = append(msgs,
			map[string]any{"role": "assistant", "content": fmt.Sprintf(`{"command":"zerg help %d"}`, i),
				"tool_calls": []any{map[string]any{"id": id, "type": "function",
					"function": map[string]any{"name": "zerg", "arguments": fmt.Sprintf(`{"command":"zerg help %d"}`, i)}}}},
			map[string]any{"role": "tool", "tool_call_id": id, "content": gap44BigToolOutput(i)},
		)
	}
	return append(msgs, map[string]any{"role": "user", "content": "给结论"})
}

// TestGAP20261101_04_CompressedToolOutputKeepsVisibleText —— 压缩之后，留在窗口里的
// tool 消息仍带可见正文（≥ 200 符文且含自己的首/尾锚点），不许是空壳。
func TestGAP20261101_04_CompressedToolOutputKeepsVisibleText(t *testing.T) {
	msgs := gap44Session()
	// 预算刻意压小（400 token）⇒ free 剪枝必然动手：既走单条超限闸、也走余量闸。
	cfg := Config{KeepRecent: 1, CompactBudget: 400}
	out, ok := compactMessagesViaCompress(context.Background(), cfg, "test-model", Deps{}, msgs)
	if !ok {
		t.Fatalf("预算 400 下 8 条大工具输出应当被压，实测未压")
	}

	var toolMsgs, shells int
	for _, m := range out {
		if role, _ := m["role"].(string); role != "tool" {
			continue
		}
		toolMsgs++
		body, _ := m["content"].(string)
		id, _ := m["tool_call_id"].(string)
		if strings.TrimSpace(body) == "" {
			t.Errorf("tool 消息（id=%q）正文为空 —— 正是「no content visible」的空壳形态", id)
			shells++
			continue
		}
		// 只剩一句「已卸载/已压缩」标记而没有正文的，同样算空壳。
		if len([]rune(strings.TrimSpace(body))) < 200 {
			t.Errorf("tool 消息（id=%q）正文只剩 %d 符文，疑似被压成标记壳：%q",
				id, len([]rune(strings.TrimSpace(body))), string([]rune(body)[:min(len([]rune(body)), 80)]))
			shells++
			continue
		}
		if !strings.Contains(body, "-HEAD") && !strings.Contains(body, "-TAIL") {
			t.Errorf("tool 消息（id=%q）压后既无头段也无尾段，模型拿不到任何正文：%q",
				id, string([]rune(body)[:min(len([]rune(body)), 80)]))
			shells++
		}
	}
	if toolMsgs == 0 {
		t.Fatalf("压后窗口里一条 tool 消息都没有 —— 工具结果整体消失了（与空壳同害）")
	}
	if shells > 0 {
		t.Fatalf("%d/%d 条 tool 消息在压缩后变成了空壳", shells, toolMsgs)
	}
}

// TestGAP20261101_04_ToolResultReachesNextRequest —— 一轮 8 个调用 ⇒ 下一发请求里
// 8 条 tool 消息各自带自己的结果正文（不是 [成功·N字] 壳、不是空串）。
func TestGAP20261101_04_ToolResultReachesNextRequest(t *testing.T) {
	var calls []ToolCall
	for i := 0; i < 8; i++ {
		calls = append(calls, ToolCall{
			ID:      fmt.Sprintf("call_%d", i),
			Name:    "zerg",
			Args:    map[string]any{"command": fmt.Sprintf("zerg help %d", i)},
			RawArgs: fmt.Sprintf(`{"command":"zerg help %d"}`, i),
		})
	}
	infer, got := captureMsgs([]Response{{ToolCalls: calls}, {Content: "结论"}})
	d := Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			cmd, _ := args["command"].(string)
			var i int
			fmt.Sscanf(cmd, "zerg help %d", &i)
			return gap44BigToolOutput(i), "2ms", nil
		},
	}
	res := Run(context.Background(), Config{MaxRounds: 4, KeepRecent: 3}, "m", "sys",
		[]map[string]any{{"role": "user", "content": "跑 8 条"}}, d)
	if res.Err != "" {
		t.Fatalf("循环失败：%s", res.Err)
	}
	if len(*got) < 2 {
		t.Fatalf("应至少两发请求（工具轮 + 收口轮），实测 %d 发", len(*got))
	}

	seen := map[int]bool{}
	for _, m := range (*got)[1] {
		if role, _ := m["role"].(string); role != "tool" {
			continue
		}
		body, _ := m["content"].(string)
		id, _ := m["tool_call_id"].(string)
		var i int
		fmt.Sscanf(id, "call_%d", &i)
		seen[i] = true
		if strings.TrimSpace(body) == "" {
			t.Errorf("第二发请求里 tool 消息（id=%q）正文为空 —— 模型拿不到结果", id)
			continue
		}
		if !strings.Contains(body, fmt.Sprintf("GAP44-OUT-%d-HEAD", i)) ||
			!strings.Contains(body, fmt.Sprintf("GAP44-OUT-%d-TAIL", i)) {
			t.Errorf("tool 消息（id=%q）没带自己的结果首尾：%q", id, string([]rune(body)[:min(len([]rune(body)), 120)]))
		}
	}
	for i := 0; i < 8; i++ {
		if !seen[i] {
			t.Errorf("第 %d 条工具结果没进下一发请求（调用与结果对不上）", i)
		}
	}

	// ★ 配对闸就是当年「静默吃掉」这些结果的那道门：assistant 回传若不带标准
	//   tool_calls，8 条 tool 消息会被整批当孤儿丢掉（模型只看到调用、拿不到结果）。
	//   这里把下一发请求的 msgs 原样过一遍配对闸 —— 一条都不许掉。
	kept := sanitizeToolPairing((*got)[1])
	var keptTool int
	for _, m := range kept {
		if role, _ := m["role"].(string); role == "tool" {
			if body, _ := m["content"].(string); strings.TrimSpace(body) != "" {
				keptTool++
			}
		}
	}
	if keptTool != 8 {
		t.Fatalf("配对闸后可见的 tool 消息 %d 条，应为 8 条 —— 少的那几条就是模型看到的「空壳」", keptTool)
	}
}
