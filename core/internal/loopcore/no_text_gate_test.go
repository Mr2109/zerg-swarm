// no_text_gate_test.go —— GAP-20261109-10/12 的判据件（四格，全是真循环）。
//
// ① 正文闸：连续 NoTextRoundLimit 轮「只调工具、零正文」⇒ 注入 NoTextHint 且**下一发真的不带工具**
// ② 正文闸不误伤：正常「工具 → 结论」路径一个字不改（✗ 多跑一轮）
// ③ 截断重跑：finish=length + 零正文 ⇒ 补一发（不带工具、带 NoReasoningHint），补到就交付
// ④ 负控：非 length 的零正文不触发截断重跑（那属于"没查到"，不是额度问题）
package loopcore

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// noTextTool — 空转轮的脚本：每轮**换一个参数**（同工具同参数会被既有 loopguard 判「原地打转」，
// 那正是 GAP-20261109-10 里 206 次调用没被拦下的原因：真实空转每轮读的是不同文件）。
func noTextTool(i int) Response {
	return Response{ToolCalls: []ToolCall{{
		ID:   fmt.Sprintf("c%d", i),
		Name: "zerg",
		Args: map[string]any{"command": fmt.Sprintf("zerg code show file%d.go", i)},
	}}}
}

// ① 连续空转 ⇒ 硬收口 + 下一发不带工具。
func TestNoTextGate_FiresAndDropsTools(t *testing.T) {
	resp := make([]Response, 0, NoTextRoundLimit+2)
	for i := 0; i < NoTextRoundLimit; i++ {
		resp = append(resp, noTextTool(i))
	}
	resp = append(resp, Response{Content: "① 查到了三点 ② 结论：可以收口"})

	infer, steps := scriptInferSteps(resp)
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)

	// 第 NoTextRoundLimit 发（0 基：下标 limit-1）之后才判红 ⇒ 收口那一发是下标 limit。
	if len(*steps) <= NoTextRoundLimit {
		t.Fatalf("应至少发 %d 次（%d 轮空转 + 收口轮），实得 %d", NoTextRoundLimit+1, NoTextRoundLimit, len(*steps))
	}
	fired := (*steps)[NoTextRoundLimit]
	if !strings.Contains(hintsIn(fired.msgs), "不再提供任何工具") {
		t.Fatalf("第 %d 发没收到收口提示，实得注入：%q", NoTextRoundLimit+1, hintsIn(fired.msgs))
	}
	if len(fired.tools) != 0 {
		t.Fatalf("收口那一发仍带着 %d 个工具 —— 提示词管不住，必须硬禁", len(fired.tools))
	}
	if strings.TrimSpace(res.Content) == "" || !strings.Contains(res.Content, "结论：可以收口") {
		t.Fatalf("收口后没交付正文：%q（exit=%s）", res.Content, res.ExitKind)
	}
}

// ② 不误伤：正常「工具 → 结论」不被注入。
func TestNoTextGate_NoFalsePositive(t *testing.T) {
	infer, steps := scriptInferSteps([]Response{
		noTextTool(1),
		{Content: "结论：一切正常"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)
	if len(*steps) != 2 {
		t.Fatalf("正常路径应 2 发，实得 %d", len(*steps))
	}
	if strings.Contains(hintsIn((*steps)[1].msgs), "不再提供任何工具") {
		t.Fatal("正常路径被误判成空转")
	}
	if res.Content != "结论：一切正常" {
		t.Fatalf("正文被改写：%q", res.Content)
	}
}

// ③ 截断重跑：length + 零正文 ⇒ 补一发（不带工具、带禁推理提示）。
func TestTruncRetry_RecoversBody(t *testing.T) {
	infer, steps := scriptInferSteps([]Response{
		{Content: "", Finish: "length"},
		{Content: "① 结论：流程在 run.go 收尾 ② 没查到：无"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)

	if len(*steps) != 2 {
		t.Fatalf("应补一发（共 2 发），实得 %d", len(*steps))
	}
	retry := (*steps)[1]
	if !strings.Contains(hintsIn(retry.msgs), "不要推理") {
		t.Fatalf("补的那发没带「不要推理」提示：%q", hintsIn(retry.msgs))
	}
	if len(retry.tools) != 0 {
		t.Fatalf("补的那发仍带 %d 个工具", len(retry.tools))
	}
	if !strings.Contains(res.Content, "结论：流程在 run.go 收尾") {
		t.Fatalf("补轮拿到的正文没被采用：%q", res.Content)
	}
	if strings.Contains(res.Content, "已截断") && strings.Contains(res.Content, "没有吐出任何正文") {
		t.Fatalf("补轮成功却仍标「零正文」：%q", res.Content)
	}
}

// ④ 负控：非 length 的零正文不触发截断重跑。
func TestTruncRetry_NotOnPlainEmpty(t *testing.T) {
	infer, steps := scriptInferSteps([]Response{
		{Content: "", Finish: "stop"},
		{Content: "兜底结论"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	_ = Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)
	for i, st := range *steps {
		if strings.Contains(hintsIn(st.msgs), "不要推理") {
			t.Fatalf("第 %d 发被当成截断重跑了 —— finish=stop 与 length 必须分开", i)
		}
	}
}

// ⑤ 复核实测的绕过点一：正文只写填充符（… 。 -）—— TrimSpace 判非空，旧版计数被清零。
func TestNoTextGate_PunctuationPadding(t *testing.T) {
	resp := make([]Response, 0, NoTextRoundLimit+1)
	for i := 0; i < NoTextRoundLimit; i++ {
		r := noTextTool(i)
		r.Content = "…。" // 纯标点填充
		resp = append(resp, r)
	}
	resp = append(resp, Response{Content: "结论：收口"})
	infer, steps := scriptInferSteps(resp)
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)
	if len(*steps) <= NoTextRoundLimit {
		t.Fatalf("填充符骗过了闸：只发了 %d 次，没收口", len(*steps))
	}
	if len((*steps)[NoTextRoundLimit].tools) != 0 {
		t.Fatal("收口那一发仍带工具")
	}
	if !strings.Contains(res.Content, "收口") {
		t.Fatalf("没交付正文：%q", res.Content)
	}
}

// ⑥ 绕过点二：零宽符（U+200B）—— 不是 unicode.IsSpace，TrimSpace 剥不掉。
func TestNoTextGate_ZeroWidthPadding(t *testing.T) {
	resp := make([]Response, 0, NoTextRoundLimit+1)
	for i := 0; i < NoTextRoundLimit; i++ {
		r := noTextTool(i)
		r.Content = "\u200b\u200b\u200b"
		resp = append(resp, r)
	}
	resp = append(resp, Response{Content: "结论：收口"})
	infer, steps := scriptInferSteps(resp)
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	_ = Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)
	if len(*steps) <= NoTextRoundLimit {
		t.Fatalf("零宽符骗过了闸：只发了 %d 次", len(*steps))
	}
	if len((*steps)[NoTextRoundLimit].tools) != 0 {
		t.Fatal("收口那一发仍带工具")
	}
}

// ⑦ 补轮自己也被截断 ⇒ 还有第二次机会（旧版"一生一次"会白丢）。
func TestTruncRetry_SecondChance(t *testing.T) {
	infer, steps := scriptInferSteps([]Response{
		{Content: "", Finish: "length"},
		{Content: "", Finish: "length"}, // 第一次补轮仍被吃光
		{Content: "结论：第三次给出来了"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)
	if len(*steps) < 3 {
		t.Fatalf("第一次补轮失败后没给第二次机会：只发了 %d 次", len(*steps))
	}
	if !strings.Contains(res.Content, "第三次给出来了") {
		t.Fatalf("第二次补轮的正文没被采用：%q", res.Content)
	}
}

// ⑤ 有进展（写成功）⇒ 不判空转（2026-11-11）。
//
// 为什么加这一格：施工类任务天然「读若干轮 → 写」，正文闸只认正文会把这种链
// 在写完之前掐断（实测 E2/E3 两路都是这么死的）。这里让每两轮有一次写成功，
// 跑满 30 轮零正文，闸**不许**响。
func TestNoTextGate_ProgressResetsStreak(t *testing.T) {
	resp := make([]Response, 0, 32)
	for i := 0; i < 30; i++ {
		if i%2 == 0 {
			resp = append(resp, Response{ToolCalls: []ToolCall{{
				ID:   fmt.Sprintf("w%d", i),
				Name: "zerg",
				Args: map[string]any{"command": fmt.Sprintf("zerg fs write a%d.go", i)},
			}}})
			continue
		}
		resp = append(resp, noTextTool(i))
	}
	resp = append(resp, Response{Content: "结论：写完了"})

	infer, steps := scriptInferSteps(resp)
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)

	for i, st := range *steps {
		if len(st.tools) == 0 {
			t.Fatalf("第 %d 发工具被撤了 —— 期间有成功写入，不该判空转", i+1)
		}
	}
}

// ⑥ 撤工具那一发必须**说明原因**（2026-11-11）。
//
// 没有这句时，模型只能看到空工具列表，回执写成「本轮没有工具可用」——
// 父代无法判断是系统收回还是模型找借口（实测 E2a/E3a）。
func TestNoTextGate_WithdrawExplained(t *testing.T) {
	resp := make([]Response, 0, NoTextRoundLimit+2)
	for i := 0; i < NoTextRoundLimit; i++ {
		resp = append(resp, noTextTool(i))
	}
	resp = append(resp, Response{Content: "结论：被中断"})

	infer, steps := scriptInferSteps(resp)
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)

	fired := (*steps)[NoTextRoundLimit]
	if got := hintsIn(fired.msgs); !strings.Contains(got, "本次工具是被系统收回的") {
		t.Fatalf("撤工具那一发没写原因，实得注入：%q", got)
	}
}
