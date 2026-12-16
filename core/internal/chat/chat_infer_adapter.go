package chat

import (
	"context"

	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

// InferAdapter —— 把 *ChatInfer 适配成 loopcore.Infer（内核要的函数签名带 onDelta 与 tools）。
//
// 为什么需要：ChatInfer.Infer 的签名是 (…, tools ...[]map[string]any) (*InferResult, error)，
// 而内核要的是 (…, onDelta func(string,string), tools []map[string]any) (*loopcore.Response, error)。
// 两处 handler（chat_handlers.go:934/:1571）此前各自内联了这段转换；调度器（无 http/SSE）复用本函数，
// 不再抄第三份。onDelta 在非流式调用里忽略（ChatInfer 走的是非流式通道）。
func InferAdapter(c *ChatInfer) loopcore.Infer {
	if c == nil {
		return nil
	}
	return func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*loopcore.Response, error) {
		ir, err := c.Infer(ctx, model, sysPrompt, msgs, tools)
		if err != nil {
			return nil, err
		}
		fin := ir.Finish
		if fin == "" {
			fin = "stop" // 空值兜底：与 handler 侧同一条口径
		}
		kr := &loopcore.Response{
			Content:      ir.Content,
			Reasoning:    ir.Reasoning,
			Finish:       fin,
			TotalTokens:  int64(ir.InputTokens + ir.OutputTokens + ir.ReasoningTokens),
			PromptTokens: ir.InputTokens,
			EmptyShells:  ir.EmptyShells,
		}
		for _, tc := range ir.ToolCalls {
			kr.ToolCalls = append(kr.ToolCalls, loopcore.ToolCall{ID: tc.ID, Name: tc.Name, Args: tc.Args, RawArgs: tc.RawArgs})
		}
		return kr, nil
	}
}
