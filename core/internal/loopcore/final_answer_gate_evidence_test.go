// final_answer_gate_evidence_test.go — GAP-20261105-01（P0）：收尾闸不得在「零工具证据」时喊停手
//
// 实测（会话 chat_20261106_004055_7894da · 6219→6221 / 6230→6235 / 6252→6254 三连）：
// 首轮模型只写「让我先看看…」、一次工具都没调 ⇒ 收尾闸注入「本轮请不要再调工具」⇒ 模型照办，
// 交白卷，并把白卷解释成「系统指示本轮不调」。这句话在改前是**真的**（闸就是这么说的）。
//
// 本组四格（全是真循环，不是只调判据函数）：
//
//	① 零工具调用就触发 ⇒ 不许喊停手，改注入「必须调工具」，且只给一次（不死循环）；
//	② 正常多轮（工具 → 打算）⇒ 闸照旧，但提示带内核真实统计（轮 / 调用 / 写成功）；
//	③ 有写入后触发 ⇒ 统计里「写成功」= 1（不是 0）；
//	④ 负控：直接给结论 / 正常「工具→结论」⇒ 不被推着多跑、正文一字不改。
package loopcore

import (
	"context"
	"strings"
	"testing"
)

// hintsIn — 把这一发请求里所有「系统提示」类注入拼起来（只看注入，不看用户消息）。
func hintsIn(ms []map[string]any) string {
	var b strings.Builder
	for _, m := range ms {
		c, _ := m["content"].(string)
		if strings.Contains(c, "【系统提示") {
			b.WriteString(c)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func gateTools() []map[string]any {
	return []map[string]any{{"type": "function", "function": map[string]any{"name": "zerg"}}}
}

// ① 零工具调用就触发 ⇒ 改要工具（不是喊停手），拿到真回执后才收尾。
func TestGate_ZeroToolEvidence_AsksForToolsNotStop(t *testing.T) {
	infer, calls, seen := scriptInfer([]Response{
		{Content: "让我先看看 chat send 的帮助文本，再决定改哪一行。"}, // 零工具 · 纯打算
		zergToolCall("c1"), // 收到「必须调工具」后真跑
		{Content: "① 命令：zerg code find recentRequests ② 零命中 ③ 结论：仍缺 ④ 缺的工具：无"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	// MaxRounds: 0 = 与生产对话同一档（chat.MaxToolRounds=0，轮次不设上限）
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)

	if len(*calls) != 3 {
		t.Fatalf("应 3 发（打算→要工具→结论），实得 %d 发", len(*calls))
	}
	second := hintsIn((*seen)[1])
	t.Logf("第 1 轮（零工具+打算）之后的注入 ⇒ %s", second)
	if !strings.Contains(second, ToolsRequiredMark) {
		t.Fatalf("首轮零工具 + 打算 ⇒ 必须注入「必须调工具」，实得注入：%q", second)
	}
	if strings.Contains(second, "不要再调工具") {
		t.Fatalf("零工具证据时仍喊「不要再调工具」—— 模型只能交白卷：%q", second)
	}
	if len(res.Traces) != 1 || res.ExitKind != "natural" {
		t.Fatalf("要过工具后应真执行 1 次并自然收尾：traces=%d kind=%q", len(res.Traces), res.ExitKind)
	}
	if !strings.Contains(res.Content, "仍缺") {
		t.Fatalf("交付正文应是结论：%q", res.Content)
	}
	t.Logf("最终交付正文 ⇒ %s", res.Content)
}

// ① 的边界：只给一次「必须调工具」⇒ 仍不调就直接走收尾闸，不死循环。
func TestGate_ZeroToolEvidence_NudgeOnlyOnce(t *testing.T) {
	plan := Response{Content: "让我再查一下，然后再给结论。"}
	infer, calls, _ := scriptInfer([]Response{plan, plan, plan, plan, plan})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 8}, "m", "sys", nil, d)
	if len(*calls) != 3 {
		t.Fatalf("「要工具」+「收尾闸」各一次应共 3 发，实得 %d 发 —— 有死循环风险", len(*calls))
	}
	if strings.TrimSpace(res.Content) == "" {
		t.Fatal("仍不交时不得把正文掏空（应退回那份「打算」）")
	}
	if !strings.Contains(res.Content, "内核统计") {
		t.Fatalf("收尾正文没带内核真实统计 ⇒「系统不让我干」这类自述无法被拆穿：%q", res.Content)
	}
}

// ② 正常多轮后触发 ⇒ 闸照旧，但提示与交付正文都带真实统计。
func TestGate_AfterToolRound_HintCarriesRealStats(t *testing.T) {
	infer, calls, seen := scriptInfer([]Response{
		zergToolCall("c1"),
		{Content: "零命中。让我看源码上下文。"},
		{Content: "① 命令：zerg code find recentRequests ② 零命中 ③ 结论：仍缺 ④ 无"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 8}, "m", "sys", nil, d)

	if len(*calls) != 3 {
		t.Fatalf("已有证据 ⇒ 闸照旧补一轮，应 3 发，实得 %d", len(*calls))
	}
	h := hintsIn((*seen)[2])
	if !strings.Contains(h, ForcedAnswerHintSourceMark) {
		t.Fatalf("已有证据时收尾闸被改坏了（没注入交答案提示）：%q", h)
	}
	for _, want := range []string{"本程 2 轮", "往返 1 次（工具调用）", "写成功 0 次", "输出 token", "耗时"} {
		if !strings.Contains(h, want) {
			t.Fatalf("收尾提示缺真实统计 %q：%q", want, h)
		}
	}
	if !strings.Contains(res.Content, "内核统计") {
		t.Fatalf("交付正文没带真实统计：%q", res.Content)
	}
}

// ③ 有写入后触发 ⇒ 统计里「写成功」必须是真的 1（口径与无进展判据同一套）。
func TestGate_AfterWrite_StatsCountWrite(t *testing.T) {
	writeCall := Response{ToolCalls: []ToolCall{{
		ID: "w1", Name: "write", Args: map[string]any{"path": "x.txt"},
		RawArgs: `{"path":"x.txt"}`,
	}}}
	infer, calls, seen := scriptInfer([]Response{
		writeCall,
		{Content: "已落件。让我再验一遍帮助文本输出。"},
		{Content: "① 命令：zerg chat send --help ② 已含单轮硬限 ③ 结论：已落 ④ 无"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 8}, "m", "sys", nil, d)

	if len(*calls) != 3 {
		t.Fatalf("应 3 发（写入→打算→结论），实得 %d", len(*calls))
	}
	h := hintsIn((*seen)[2])
	for _, want := range []string{"往返 1 次（工具调用）", "写成功 1 次"} {
		if !strings.Contains(h, want) {
			t.Fatalf("写成功没被如实统计（%q）：%q", want, h)
		}
	}
	if res.ExitKind != "natural" {
		t.Fatalf("补轮后应自然收尾：%q", res.ExitKind)
	}
}

// ④ 负控 A：一上来就给结论（零工具、非打算口吻）⇒ 一发即收，不注入任何提示、正文逐字不改。
func TestGate_NegativeControl_DirectAnswerUntouched(t *testing.T) {
	const answer = "chat send 的单轮硬限是 240 秒。"
	infer, calls, seen := scriptInfer([]Response{{Content: answer}})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 8}, "m", "sys", nil, d)

	if len(*calls) != 1 {
		t.Fatalf("直接交付不该被补轮，实得 %d 发", len(*calls))
	}
	if res.Content != answer || res.ExitKind != "natural" {
		t.Fatalf("正常交付被改动：kind=%q content=%q", res.ExitKind, res.Content)
	}
	if h := hintsIn((*seen)[0]); h != "" {
		t.Fatalf("正常交付被注入了提示：%q", h)
	}
}

// ④ 负控 B：正常多轮工具调用（工具→工具→结论）⇒ 不注入任何「系统提示」，也不加统计后缀。
func TestGate_NegativeControl_MultiRoundNotNudged(t *testing.T) {
	infer, calls, seen := scriptInfer([]Response{
		zergToolCall("c1"),
		zergToolCall("c2"),
		{Content: "① 命令：两条 ② 都零命中 ③ 结论：仍缺 ④ 无"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 8}, "m", "sys", nil, d)

	if len(*calls) != 3 || len(res.Traces) != 2 {
		t.Fatalf("正常多轮被改动：calls=%d traces=%d", len(*calls), len(res.Traces))
	}
	for i := 1; i < len(*seen); i++ {
		if h := hintsIn((*seen)[i]); h != "" {
			t.Fatalf("第 %d 发被注入提示（正常多轮不该被拦停）：%q", i+1, h)
		}
	}
	if strings.Contains(res.Content, "内核统计") {
		t.Fatalf("闸没响却加了统计后缀：%q", res.Content)
	}
}

// ④ 负控 C：工具面为空（没有工具可调）⇒ 不许注入「必须调工具」（那是死路），退回原闸。
func TestGate_ZeroToolEvidence_NoToolsConfiguredFallsBack(t *testing.T) {
	infer, calls, seen := scriptInfer([]Response{
		{Content: "让我先把这条结论写出来。"},
		{Content: "① 命令：无（本程无工具面）② 结果：无 ③ 结论：仍缺 ④ 无"},
	})
	d := Deps{Infer: infer, Exec: okExec}
	res := Run(context.Background(), Config{MaxRounds: 8}, "m", "sys", nil, d)
	if len(*calls) != 2 {
		t.Fatalf("无工具面 ⇒ 应走原闸补一轮（共 2 发），实得 %d 发", len(*calls))
	}
	if h := hintsIn((*seen)[1]); strings.Contains(h, ToolsRequiredMark) {
		t.Fatalf("工具面为空仍注入「必须调工具」—— 这是死路：%q", h)
	}
	if res.ExitKind != "natural" {
		t.Fatalf("应自然收尾：%q", res.ExitKind)
	}
}
