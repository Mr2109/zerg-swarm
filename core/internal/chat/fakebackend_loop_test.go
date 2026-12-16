package chat

// fakebackend_loop_test.go — 「成稿被截断」这条契约的**默认面**（不需要真模型）。
//
// 来由：chat_cutoff_live_test.go 里的 A/C 两格原本只有 ZERG_LIVE=1 才跑（真网关 + 真卵），
// 于是「截断必须可见」在默认 CI 上是**空的** —— 一旦 loopcore 那层不再补标，没人会发现。
// 本件把同两条契约搬到假引擎上：默认就跑；真引擎那一半仍留在活体用例里（Skip 带理由）。
//
//	A 正常长文（finish=stop）      ⇒ 正文一字不丢、不加「已截断」标
//	C 撞上限（finish=length）      ⇒ 已写出的正文一字不丢，且正文里带 TruncatedMark
//
// 走真链路：loopcore.Run → 本包 ChatInfer → 假引擎（真 HTTP / SSE），不是把 Response 直接喂给内核。

import (
	"context"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
	"github.com/Mr2109/zerg-swarm/core/internal/testutil"
)

// fakeBackendLoopInfer — 把绑在假引擎上的 ChatInfer 包成 loopcore.Infer（流式，delta 交给内核的 sink）。
func fakeBackendLoopInfer(c *ChatInfer) loopcore.Infer {
	return func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*loopcore.Response, error) {
		ir, err := c.InferStream(ctx, model, sysPrompt, msgs, onDelta, tools)
		if err != nil {
			return nil, err
		}
		out := &loopcore.Response{
			Content: ir.Content, Reasoning: ir.Reasoning, Finish: ir.Finish,
			TotalTokens: int64(ir.InputTokens + ir.OutputTokens + ir.ReasoningTokens),
		}
		for _, tc := range ir.ToolCalls {
			out.ToolCalls = append(out.ToolCalls, loopcore.ToolCall{
				ID: tc.ID, Name: tc.Name, Args: tc.Args, RawArgs: tc.RawArgs,
			})
		}
		return out, nil
	}
}

// runFakeBackendLoop — 跑一格真循环，Infer 落到假引擎。
func runFakeBackendLoop(t *testing.T, fb *testutil.FakeBackend) *loopcore.Result {
	t.Helper()
	const model = "Qwen3.8-27B"
	ci := fbEngineInfer(t, fb)
	res := loopcore.Run(context.Background(), loopcore.Config{
		MaxRounds:    4,
		WallClock:    WallClockFor(model),
		RoundTimeout: RoundTimeoutFor(model),
		KeepRecent:   3,
	}, model, "你是虫族对话助手。回答用中文；需要证据就调用工具，然后给出结论。",
		[]map[string]any{{"role": "user", "content": "写一段长结论"}},
		loopcore.Deps{
			Infer: fakeBackendLoopInfer(ci),
			Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
				return "", "", nil
			},
		})
	if res.Err != "" {
		t.Fatalf("循环失败：%s", res.Err)
	}
	return res
}

func TestFakeBackendLoopTruncationDefaults(t *testing.T) {
	t.Setenv("ZERG_EGG_PROFILE_DIR", t.TempDir())
	long := strings.Repeat("甲", 800)

	t.Run("A_正常长文不丢不加标", func(t *testing.T) {
		fb := testutil.NewFakeBackend(t, testutil.ReplySSE(long))
		res := runFakeBackendLoop(t, fb)
		if res.Content != long {
			t.Fatalf("正常长文被改：want %d 符文，got %d 符文", len([]rune(long)), len([]rune(res.Content)))
		}
		if loopcore.IsTruncatedFinish(res.Finish) || strings.Contains(res.Content, loopcore.TruncatedMark) {
			t.Fatalf("finish=stop 不该出现截断标：finish=%q", res.Finish)
		}
		if fb.RequestCount() != 1 {
			t.Fatalf("应恰好 1 轮推理，实际 %d", fb.RequestCount())
		}
	})

	t.Run("C_撞上限带已截断标且正文不丢", func(t *testing.T) {
		const partial = "前半截已经写出来的正文"
		fb := testutil.NewFakeBackend(t, testutil.ReplyLengthCapped(partial))
		res := runFakeBackendLoop(t, fb)
		if !strings.Contains(res.Content, loopcore.TruncatedMark) {
			t.Fatalf("finish=length 必须在正文里带 %q（否则用户只看到半句话）：%q", loopcore.TruncatedMark, res.Content)
		}
		body := strings.TrimSpace(strings.SplitN(res.Content, loopcore.TruncatedMark, 2)[0])
		if !strings.Contains(body, partial) {
			t.Fatalf("已写出的正文被丢了：%q", res.Content)
		}
	})
}
