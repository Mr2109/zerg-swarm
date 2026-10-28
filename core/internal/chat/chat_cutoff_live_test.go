// chat_cutoff_live_test.go — 本单（2026-10-29）的**真模型**三格实测（活服务 · 不是单测）
//
// 为什么在这里：`chatMaxOutputTokens` 与「成稿被截断/丢稿」的判据都在本包与 loopcore 里，
// 但只有对着**真网关 + 真卵**跑一次，才能证明「上限够用」「两把工具轮之后能成稿」「截断可见」。
// 全部走 loopcore.Run（真循环），Infer 用本包的 ChatInfer（真 /v1/chat/completions 流式）。
//
// 三格（与验收 ①②③ 一一对应）：
//
//	A 短任务·不调工具·写 800 字   ⇒ 正文够长、finish 不是 length、无「已截断」标
//	B 要调两次工具·再写三问结论     ⇒ 两条工具轨迹 + 三问都在 + 不是 length
//	C 负控：ZERG_CHAT_MAX_TOKENS=64 ⇒ 仍会截断，但**带「已截断」标**且**不丢已有内容**
//
// 跑法（依赖网关 8082 + 卵在线；默认跳过，防 CI 红）：
//
//	ZERG_LIVE=1 go test ./internal/chat -run TestLiveChengGao -count=1 -v -timeout 40m
//
// 模型可用 ZERG_LIVE_MODEL 覆盖（默认 Nemotron-3.5-Super-VL-120B-A12B——就是实测出事那枚）。
package chat

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

func liveModelName() string {
	if m := strings.TrimSpace(os.Getenv("ZERG_LIVE_MODEL")); m != "" {
		return m
	}
	return "Nemotron-3.5-Super-VL-120B-A12B"
}

// liveLoopInfer — 真 ChatInfer 包成 loopcore.Infer（流式；delta 由内核给的那只 sink 消费）。
func liveLoopInfer(t *testing.T) loopcore.Infer {
	t.Helper()
	tok := config.ResolveAuthToken()
	c := NewChatInfer(statepath.GatewayBaseURL(), tok)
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
			out.ToolCalls = append(out.ToolCalls, loopcore.ToolCall{ID: tc.ID, Name: tc.Name, Args: tc.Args, RawArgs: tc.RawArgs})
		}
		return out, nil
	}
}

// probeEchoTool — 一个**只读**工具声明：名字用 `glob`（控制层 rules.yaml 里显式 allow 的名字；
// 自造名会被网关按默认档 block ⇒ 一发 403，实测过）。它的执行落在本文件的桩里（不真读盘），
// 作用不是干活，而是把「两轮工具之后还能不能成稿」这件事逼出来。
func probeEchoTool() []map[string]any {
	return []map[string]any{{
		"type": "function",
		"function": map[string]any{
			"name":        "glob",
			"description": "按模式列出一个匹配项（本机诊断用，只读）。",
			"parameters": map[string]any{
				"type":       "object",
				"properties": map[string]any{"pattern": map[string]any{"type": "string", "description": "要匹配的模式"}},
				"required":   []string{"pattern"},
			},
		},
	}}
}

func probeEchoExec(ctx context.Context, name string, args map[string]any) (string, string, error) {
	pat, _ := args["pattern"].(string)
	return "glob " + pat + " → 1 条匹配：" + strings.TrimSpace(pat) + ".txt（活体测试桩回执 · rc=0）", "1ms", nil
}

// runLiveGrid — 跑一格：真循环 + 事件收集（环提示就是"warnings"）。
func runLiveGrid(t *testing.T, msgs []map[string]any, tools []map[string]any, maxRounds int) *loopcore.Result {
	t.Helper()
	model := liveModelName()
	var hints []string
	res := loopcore.Run(context.Background(), loopcore.Config{
		MaxRounds:    maxRounds,
		WallClock:    WallClockFor(model),
		RoundTimeout: RoundTimeoutFor(model),
		KeepRecent:   3,
	}, model, "你是虫族对话助手。回答用中文；需要证据就调用工具，然后给出结论。", msgs, loopcore.Deps{
		Infer: liveLoopInfer(t),
		Exec:  probeEchoExec,
		Tools: tools,
		Events: func(event, payload string) {
			if event == "loop_hint" || event == "retry" || event == "stream_broken" {
				hints = append(hints, event+":"+payload)
			}
		},
	})
	t.Logf("格读数：exit=%s finish=%q content=%d 符文 reasoning=%d 符文 traces=%d tokens=%d",
		res.ExitKind, res.Finish, len([]rune(res.Content)), len([]rune(res.Reasoning)), len(res.Traces), res.Usage.TotalTokens)
	t.Logf("格 warnings（环提示/重试）：%v", hints)
	if res.Err != "" {
		t.Fatalf("推理失败：%s", res.Err)
	}
	return res
}

func TestLiveChengGao(t *testing.T) {
	if os.Getenv("ZERG_LIVE") == "" {
		t.Skip("真模型实测——ZERG_LIVE=1 才跑（依赖网关 8082 + 卵在线）")
	}
	if config.ResolveAuthToken() == "" {
		t.Skip("未配置共享令牌——跳过活体测试")
	}
	// 现读值（本单要报的数）
	t.Logf("读值：chatMaxOutputTokens()=%d（ZERG_CHAT_MAX_TOKENS=%q）", chatMaxOutputTokens(), os.Getenv("ZERG_CHAT_MAX_TOKENS"))

	// ── 格 A：短任务 · 不调工具 · 写 800 字 ──────────────────────────────
	t.Run("A_800字_不调工具", func(t *testing.T) {
		res := runLiveGrid(t, []map[string]any{{"role": "user",
			"content": "请用中文写一段约 800 字的散文，主题是「雨夜」。只写正文，不要标题、不要解释、不要分点。"}}, nil, 4)
		runes := len([]rune(res.Content))
		if loopcore.IsTruncatedFinish(res.Finish) || strings.Contains(res.Content, loopcore.TruncatedMark) {
			t.Fatalf("800 字任务仍被截断（上限=%d）：content=%d 符文 finish=%q", chatMaxOutputTokens(), runes, res.Finish)
		}
		if runes < 600 {
			t.Fatalf("正文过短（不是上限问题的另一种形态，需人看）：%d 符文", runes)
		}
		t.Logf("格A 通过：%d 符文 · finish=%q · 无「已截断」标", runes, res.Finish)
	})

	// ── 格 B：要调两次工具，再写三问结论 ────────────────────────────────
	t.Run("B_两把工具_三问成稿", func(t *testing.T) {
		prompt := "请**严格按两步**做：\n" +
			"第一步：调用工具 glob **两次**——第一次 pattern=\"alpha\"，第二次 pattern=\"beta\"（必须两次，别合并）。\n" +
			"第二步：拿到两次回执后，写一份三问结论（Q1/Q2/Q3），每问都要逐字引用你实际拿到的回执：\n" +
			"  Q1：列出 8 条以上「与雨夜有关的意象」，每条一行；\n" +
			"  Q2：说明两次 glob 分别返回了什么（逐字引用回执）；\n" +
			"  Q3：给出一句总结。\n" +
			"全文不少于 600 字。"
		res := runLiveGrid(t, []map[string]any{{"role": "user", "content": prompt}}, probeEchoTool(), 8)
		if len(res.Traces) < 2 {
			t.Fatalf("只跑了 %d 条工具轨迹 —— 两把工具的形态没测到（模型没按指示调两次）", len(res.Traces))
		}
		if loopcore.IsTruncatedFinish(res.Finish) || strings.Contains(res.Content, loopcore.TruncatedMark) {
			t.Fatalf("两把工具之后就写成半截（上限=%d）：content=%d 符文 finish=%q",
				chatMaxOutputTokens(), len([]rune(res.Content)), res.Finish)
		}
		for _, want := range []string{"Q1", "Q2", "Q3", "alpha", "beta"} {
			if !strings.Contains(res.Content, want) {
				t.Fatalf("成稿缺 %q —— 没写完（content=%q）", want, res.Content)
			}
		}
		if len([]rune(res.Content)) < 500 {
			t.Fatalf("成稿过短：%d 符文", len([]rune(res.Content)))
		}
		t.Logf("格B 通过：%d 条工具轨迹 · %d 符文 · finish=%q", len(res.Traces), len([]rune(res.Content)), res.Finish)
	})

	// ── 格 C：负控 —— 把上限调到很小 ────────────────────────────────────
	t.Run("C_负控_上限极小仍带已截断标", func(t *testing.T) {
		// 512（而不是 64）：64 时整轮额度会被思考段吃光 ⇒ 正文为空，只剩「已截断」那枚报白说明
		// （实测过，那一支也有用例钉着）；512 能留下**半截正文**，才是「截断但内容不丢」的形态。
		t.Setenv("ZERG_CHAT_MAX_TOKENS", "512")
		if got := chatMaxOutputTokens(); got != 512 {
			t.Fatalf("负控没生效：chatMaxOutputTokens()=%d，want 512", got)
		}
		res := runLiveGrid(t, []map[string]any{{"role": "user",
			"content": "请用中文写一段约 800 字的散文，主题是「雨夜」。只写正文，不要标题。"}}, nil, 3)
		if !strings.Contains(res.Content, loopcore.TruncatedMark) {
			t.Fatalf("上限被压到 512 token 却没带「已截断」标：finish=%q content=%q", res.Finish, res.Content)
		}
		body := res.Content
		if i := strings.Index(body, loopcore.TruncatedMark); i > 0 {
			body = body[:i]
		}
		if len([]rune(body)) >= 800 {
			t.Fatalf("负控没真的截断（正文 %d 符文）：检查 ZERG_CHAT_MAX_TOKENS 是否被网关忽略", len([]rune(body)))
		}
		t.Logf("格C 通过：截断可见（finish=%q）· 正文 %d 符文（8 字任务必然写不完 ⇒ 必须被截）· 已截断标在看",
			res.Finish, len([]rune(body)))
	})

	// ── 格 C2：负控的第二态 —— 上限**小到能留下半截正文** ⇒ 半截必须原样保留 + 带标 ──
	// 这正是现网真实形状（2026-10-29 会话 chat_20261029_004117_163ab0：557 字符、断在半个词上）。
	t.Run("C2_负控_半截正文一字不丢", func(t *testing.T) {
		t.Setenv("ZERG_CHAT_MAX_TOKENS", "1500")
		res := runLiveGrid(t, []map[string]any{{"role": "user",
			"content": "请用中文写一段约 800 字的散文，主题是「雨夜」。只写正文，不要标题，不要解释。"}}, nil, 3)
		if !loopcore.IsTruncatedFinish(res.Finish) && !strings.Contains(res.Content, loopcore.TruncatedMark) {
			t.Fatalf("1500 token 也写不出 800 字却没被标截断：finish=%q content=%d 符文",
				res.Finish, len([]rune(res.Content)))
		}
		body := res.Content
		if i := strings.Index(body, loopcore.TruncatedMark); i > 0 {
			body = body[:i]
		}
		if len([]rune(body)) < 50 {
			t.Fatalf("半截正文被丢了（只剩 %d 符文）—— 这正是「已写出的必须原样保留」那条：%q",
				len([]rune(body)), res.Content)
		}
		t.Logf("格C2 通过：半截正文 %d 符文原样保留 + 已截断标（finish=%q）", len([]rune(body)), res.Finish)
	})
}
