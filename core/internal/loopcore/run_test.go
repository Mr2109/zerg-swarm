package loopcore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// mockInfer — 逐轮脚本化响应
func mockInfer(responses []Response) (Infer, *int) {
	i := 0
	return func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		r := responses[min(i, len(responses)-1)]
		i++
		cp := r
		return &cp, nil
	}, &i
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestRunNaturalFinish(t *testing.T) {
	infer, _ := mockInfer([]Response{{Content: "答案"}})
	d := Deps{Infer: infer}
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, d)
	if res.ExitKind != "natural" || res.Content != "答案" {
		t.Fatalf("natural: %+v", res)
	}
}

func TestRunToolThenFinish(t *testing.T) {
	infer, _ := mockInfer([]Response{
		{ToolCalls: []ToolCall{{ID: "c1", Name: "bash", Args: map[string]any{"command": "ls"}, RawArgs: `{"command":"ls"}`}}},
		{Content: "完成"},
	})
	execCount := 0
	d := Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			execCount++
			return "file1\nfile2", "10ms", nil
		},
	}
	res := Run(context.Background(), Config{MaxRounds: 5}, "m", "sys", nil, d)
	if res.ExitKind != "natural" || execCount != 1 || len(res.Traces) != 1 {
		t.Fatalf("tool+finish: kind=%s exec=%d traces=%d", res.ExitKind, execCount, len(res.Traces))
	}
	// [成功·N字] 标注在消息流
	if !strings.Contains(res.Traces[0].Result, "file1") {
		t.Fatal("trace result 应含工具输出")
	}
}

func TestRunLoopguardEscalate(t *testing.T) {
	same := Response{ToolCalls: []ToolCall{{ID: "c", Name: "bash", Args: map[string]any{"command": "same"}, RawArgs: "{}"}}}
	infer, _ := mockInfer([]Response{same, same, same, same, same})
	d := Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			return "out", "1ms", nil
		},
	}
	res := Run(context.Background(), Config{MaxRounds: 10}, "m", "sys", nil, d)
	if res.ExitKind != "loopguard_escalate" {
		t.Fatalf("重复 3 次应升级收尾: kind=%s", res.ExitKind)
	}
}

func TestRunEmptyArgsEscalate(t *testing.T) {
	empty := Response{ToolCalls: []ToolCall{{ID: "c", Name: "tool_a", Args: map[string]any{}}}}
	infer, _ := mockInfer([]Response{empty, empty, empty, empty})
	d := Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			return "out", "1ms", nil
		},
	}
	res := Run(context.Background(), Config{MaxRounds: 10}, "m", "sys", nil, d)
	if res.ExitKind != "empty_args" {
		t.Fatalf("连续空参数应收尾: kind=%s", res.ExitKind)
	}
}

func TestRunWallClock(t *testing.T) {
	slow := Response{ToolCalls: []ToolCall{{ID: "c", Name: "tool_a", Args: map[string]any{"x": 1}}}}
	infer, _ := mockInfer([]Response{slow, slow, {Content: "done"}})
	d := Deps{
		Infer: infer,
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			time.Sleep(30 * time.Millisecond)
			return "out", "30ms", nil
		},
	}
	res := Run(context.Background(), Config{MaxRounds: 10, WallClock: 50 * time.Millisecond}, "m", "sys", nil, d)
	if res.ExitKind != "wall_clock" {
		t.Fatalf("墙钟应触发: kind=%s", res.ExitKind)
	}
}

func TestCompactToolResults(t *testing.T) {
	var msgs []map[string]any
	for i := 0; i < 10; i++ {
		msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": string(rune('a' + i)), "content": strings.Repeat("x", 200)})
	}
	out := CompactToolResults(msgs, 3)
	full := 0
	for _, m := range out {
		if c, _ := m["content"].(string); len(c) == 200 {
			full++
		}
	}
	if full != 3 {
		t.Fatalf("最近 3 个保留完整: %d", full)
	}
}

// ── 2026-11-05（协议 · GAP-20261105-04）：回传面必须带标准 tool_calls ──────────────
// 症状：工具执行后只追加 {role:assistant, content:<tool_call>文本</tool_call>} 与
// {role:tool, tool_call_id:…}，assistant 上没有 tool_calls 字段 ⇒ 严格端点把 tool 消息
// 当孤儿丢弃（本仓 compress 的配对闸也只认「非空 id 的父轮」），模型只看到自己调了
// 工具、拿不到结果。以下四条钉住回传序列化面（执行逻辑与文本形态一字不动）。

// stdToolCall — OpenAI 标准 tool_calls 元素（只声明本组用例要核的字段）
type stdToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// captureMsgs — 记录每次推理**实收**的 msgs（浅拷贝每条：内核随后还会原地 append）
func captureMsgs(responses []Response) (Infer, *[][]map[string]any) {
	var got [][]map[string]any
	i := 0
	return func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		cp := make([]map[string]any, len(msgs))
		for j, m := range msgs {
			c := make(map[string]any, len(m))
			for k, v := range m {
				c[k] = v
			}
			cp[j] = c
		}
		got = append(got, cp)
		r := responses[min(i, len(responses)-1)]
		i++
		out := r
		return &out, nil
	}, &got
}

// sendbackRole — 取 role（非字符串按空串）
func sendbackRole(m map[string]any) string {
	r, _ := m["role"].(string)
	return r
}

// TestSendbackTwoCallsCarryMatchedToolCalls —— ①一轮 2 个工具调用 ⇒ 回传里 2 条标准
// tool_calls，且每条 id 与紧随其后的 tool 消息 tool_call_id 相同（与结果一一对应）。
func TestSendbackTwoCallsCarryMatchedToolCalls(t *testing.T) {
	two := Response{ToolCalls: []ToolCall{
		{ID: "call_a", Name: "bash", Args: map[string]any{"command": "ls"}, RawArgs: `{"command":"ls"}`},
		{ID: "call_b", Name: "read", Args: map[string]any{"path": "core/x.go"}, RawArgs: `{"path":"core/x.go"}`},
	}}
	infer, got := captureMsgs([]Response{two, {Content: "完成"}})
	execN := 0
	d := Deps{Infer: infer, Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
		execN++
		return "out-" + name, "1ms", nil
	}}
	res := Run(context.Background(), Config{MaxRounds: 4}, "m", "sys",
		[]map[string]any{{"role": "user", "content": "跑"}}, d)
	if res.ExitKind != "natural" {
		t.Fatalf("应 natural，实际 %q", res.ExitKind)
	}
	if execN != 2 {
		t.Fatalf("一轮 2 个调用应执行 2 次，实际 %d", execN)
	}
	if len(*got) < 2 {
		t.Fatalf("第二次推理实收的 msgs 应带上工具回传，实收 %d 发", len(*got))
	}
	hist := (*got)[1] // 第二轮请求看到的历史 = 第一轮的回传结果
	var ids []string
	for i, m := range hist {
		if sendbackRole(m) != "assistant" {
			continue
		}
		rawTC, ok := m["tool_calls"]
		if !ok {
			continue // 无工具轮不带该字段（口径见 ②）
		}
		b, err := json.Marshal(rawTC)
		if err != nil {
			t.Fatalf("tool_calls 序列化失败: %v", err)
		}
		var parsed []stdToolCall
		if err := json.Unmarshal(b, &parsed); err != nil {
			t.Fatalf("tool_calls 不是标准数组: %v（原文 %s）", err, string(b))
		}
		if len(parsed) != 1 {
			t.Fatalf("每条回传 assistant 应挂它自己那一次调用，实际 %d 条", len(parsed))
		}
		for _, tc := range parsed {
			if tc.Type != "function" {
				t.Fatalf("type 应为 function，实际 %q", tc.Type)
			}
			if i+1 >= len(hist) || sendbackRole(hist[i+1]) != "tool" {
				t.Fatalf("带 tool_calls 的 assistant 后面必须紧跟 tool 消息（位置 %d）", i)
			}
			if gotID, _ := hist[i+1]["tool_call_id"].(string); gotID != tc.ID {
				t.Fatalf("id 与结果不对应：assistant=%q tool=%q", tc.ID, gotID)
			}
			ids = append(ids, tc.ID)
		}
	}
	if len(ids) != 2 || ids[0] != "call_a" || ids[1] != "call_b" {
		t.Fatalf("一轮 2 调用应回传 2 条 tool_calls（call_a/call_b），实际 %v", ids)
	}
}

// TestSendbackNoToolRoundCarriesNoToolCalls —— ②无工具轮 ⇒ 回传里不带 tool_calls 字段
// （与现口径一致：不塞空数组、不塞占位）。
func TestSendbackNoToolRoundCarriesNoToolCalls(t *testing.T) {
	infer, got := captureMsgs([]Response{{Content: "直接回答"}})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys",
		[]map[string]any{{"role": "user", "content": "问"}}, Deps{Infer: infer})
	if res.ExitKind != "natural" {
		t.Fatalf("应 natural，实际 %q", res.ExitKind)
	}
	for _, req := range *got {
		for i, m := range req {
			if _, ok := m["tool_calls"]; ok {
				t.Fatalf("无工具轮不该出现 tool_calls（第 %d 条消息: %v）", i, m)
			}
			if sendbackRole(m) == "tool" {
				t.Fatalf("无工具轮不该出现 tool 消息（第 %d 条）", i)
			}
		}
	}
}

// TestSendbackLegacyHistoryReadOnlyNoBackfill —— ③老会话（无 tool_calls 的老形态消息 /
// 空 id 的孤儿 tool 结果 / 非标准 trace 形态的 tool_calls）⇒ 读取零报错、零回填：
// 一字不改，也不补 tool_calls。
func TestSendbackLegacyHistoryReadOnlyNoBackfill(t *testing.T) {
	legacy := []map[string]any{
		{"role": "user", "content": "旧问题"},
		{"role": "assistant", "content": `{"command":"ls"}`},                                        // 老形态：参数原文当正文
		{"role": "tool", "tool_call_id": "", "content": "file1"},                                    // 老形态：空 id 的孤儿结果
		{"role": "assistant", "tool_calls": `[{"round":1,"call_id":"","name":"zerg","args":"{}"}]`}, // 老形态：非标准 trace 形态
		{"role": "assistant", "content": "旧答案"},
	}
	before, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("老消息序列化失败: %v", err)
	}
	infer, got := captureMsgs([]Response{{Content: "新答案"}})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", legacy, Deps{Infer: infer})
	if res.ExitKind != "natural" || res.Err != "" {
		t.Fatalf("老会话应照常跑完，实际 kind=%q err=%q", res.ExitKind, res.Err)
	}
	gotMsgs := (*got)[0]
	if len(gotMsgs) != len(legacy) {
		t.Fatalf("老消息不应被增删：发前 %d 条、实收 %d 条", len(legacy), len(gotMsgs))
	}
	for i := range legacy {
		one, _ := json.Marshal(gotMsgs[i])
		want, _ := json.Marshal(legacy[i])
		if string(one) != string(want) {
			t.Fatalf("第 %d 条老消息被改写：before=%s after=%s", i, want, one)
		}
	}
	// 老消息整体逐字节不变 ⇒ 没有回填（tool_calls 一个都没加）
	after, _ := json.Marshal(gotMsgs)
	if string(after) != string(before) {
		t.Fatalf("老会话被回填/改写：before=%s after=%s", before, after)
	}
}

// TestSendbackToolCallsParseAsStandard —— ④标准解析器能解出 name+arguments（含模型
// 不回 id 的形态：必须补出非空 id，否则配对闸当孤儿丢掉）。
func TestSendbackToolCallsParseAsStandard(t *testing.T) {
	noID := Response{ToolCalls: []ToolCall{
		{Name: "bash", Args: map[string]any{"command": "zerg help"}, RawArgs: ""}, // id 空 ⇒ 走补 id 分支
	}}
	infer, got := captureMsgs([]Response{noID, {Content: "完成"}})
	d := Deps{Infer: infer, Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
		return "rc=0", "1ms", nil
	}}
	res := Run(context.Background(), Config{MaxRounds: 4}, "m", "sys",
		[]map[string]any{{"role": "user", "content": "跑"}}, d)
	if res.ExitKind != "natural" {
		t.Fatalf("应 natural，实际 %q", res.ExitKind)
	}
	if len(*got) < 2 {
		t.Fatalf("第二轮请求应带上工具回传")
	}
	hist := (*got)[1]
	found := false
	for i, m := range hist {
		if sendbackRole(m) != "assistant" {
			continue
		}
		rawTC, ok := m["tool_calls"]
		if !ok {
			continue
		}
		b, _ := json.Marshal(rawTC)
		var parsed []stdToolCall
		if err := json.Unmarshal(b, &parsed); err != nil {
			t.Fatalf("标准解析失败: %v（原文 %s）", err, string(b))
		}
		if len(parsed) != 1 {
			t.Fatalf("应恰好 1 条调用，实际 %d", len(parsed))
		}
		tc := parsed[0]
		if tc.ID == "" {
			t.Fatalf("空 id 必须补出非空 id（否则配对闸当孤儿丢弃）")
		}
		if gotID, _ := hist[i+1]["tool_call_id"].(string); gotID != tc.ID {
			t.Fatalf("补出的 id 必须与 tool 消息一致：assistant=%q tool=%q", tc.ID, gotID)
		}
		if tc.Function.Name != "bash" {
			t.Fatalf("name 解析错: %q", tc.Function.Name)
		}
		var args map[string]any
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
			t.Fatalf("arguments 不是 JSON 串: %v（原文 %q）", err, tc.Function.Arguments)
		}
		if args["command"] != "zerg help" {
			t.Fatalf("arguments 解析错: %v", args)
		}
		if len([]rune(tc.Function.Arguments)) < 2 || tc.Function.Arguments[0] != '{' {
			t.Fatalf("arguments 应为 JSON 对象原文，实际 %q", tc.Function.Arguments)
		}
		found = true
	}
	if !found {
		t.Fatal("回传里找不到带 tool_calls 的 assistant 消息")
	}
}
