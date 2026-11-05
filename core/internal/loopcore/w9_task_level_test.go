package loopcore

// w9_task_level_test.go — W9（压缩·13）：任务级十步回归。
//
// 要证明的三件事（缺一条都不算过）：
//   1. 10+ 轮工具调用中途**真的触发压缩**（compact_result 事件里有非 fail 的一条）；
//   2. 任务**仍然完成**（最终交付正文非空，退出原因 natural）；
//   3. 约束（must_survive）**一条没丢** —— 压缩后校验若丢一条会整次作废，所以
//      "完成"本身就证明约束还在；这里再显式核一次最终请求里仍有该约束。

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestW9TaskLevelTenRoundsWithCompaction(t *testing.T) {
	const mustKeep = "硬约束：不许 sudo"

	var lastMsgs []map[string]any
	var compactEvents int
	round := 0

	d := Deps{
		Infer: func(ctx context.Context, model, sys string, msgs []map[string]any,
			onDelta func(string, string), tools []map[string]any) (*Response, error) {
			lastMsgs = msgs
			round++
			if round <= 12 {
				return &Response{ToolCalls: []ToolCall{{
					ID:      fmt.Sprintf("call-%d", round),
					Name:    "read",
					Args:    map[string]any{"path": fmt.Sprintf("f%d.txt", round)},
					RawArgs: "{}",
				}}}, nil
			}
			return &Response{Content: "完成：12 轮读取完毕", Finish: "stop"}, nil
		},
		Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
			// 每轮产出大块证据，逼 token 涨 -> 触发压缩
			return fmt.Sprintf("证据 f%d: %s", round, strings.Repeat("数据", 400)), "1ms", nil
		},
		Events: func(event, payload string) {
			if event == "compact_result" && !strings.Contains(payload, `"fail"`) {
				compactEvents++
			}
		},
		MustSurvive: func() []string { return []string{mustKeep} },
	}

	msgs := []map[string]any{
		{"role": "system", "content": "系统提示"},
		{"role": "user", "content": mustKeep + "；请执行 12 轮读取"},
	}
	cfg := Config{MaxRounds: 0, CompactBudget: 2000, KeepRecent: 2}

	res := Run(context.Background(), cfg, "test-model", "系统提示", msgs, d)
	if res == nil {
		t.Fatal("Run 返回 nil")
	}
	if !strings.Contains(res.Content, "完成") {
		t.Fatalf("任务未完成：content=%q exit=%s", res.Content, res.ExitKind)
	}
	if compactEvents == 0 {
		t.Fatalf("12 轮工具调用**一次压缩都没触发**（预算 2000 太小？round=%d）", round)
	}
	joined := ""
	for _, m := range lastMsgs {
		if s, ok := m["content"].(string); ok {
			joined += s + "\n"
		}
	}
	if !strings.Contains(joined, mustKeep) {
		t.Fatalf("最终请求里丢了必须保留的约束：%q", mustKeep)
	}
}
