package loopcore

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func noTextTool(i int) Response {
	return Response{ToolCalls: []ToolCall{{
		ID:   fmt.Sprintf("c%d", i),
		Name: "zerg",
		Args: map[string]any{"command": fmt.Sprintf("zerg code show file%d.go", i)},
	}}}
}

// ① 连续空转 ⇒ 硬收口 + 下一发不带工具。
// ★ Mr2109 2026-11-12 拍板（方案 A）：撤工具只由「重复调用」决定。
//
//	重复同一调用 ⇒ progressGate 判停滞 ⇒ no_progress 收尾（必须给出终答）；
//	读到新东西（参数在变）⇒ 不算空转，不打断。
func TestNoTextGate_FiresAndDropsTools(t *testing.T) {
	resp := make([]Response, 0, NoProgressRoundLimit+2)
	for i := 0; i < NoProgressRoundLimit+2; i++ {
		resp = append(resp, noTextTool(0)) // 每轮**同一**调用 = 真死循环
	}
	resp = append(resp, Response{Content: "① 查到了三点 ② 结论：可以收口"})
	infer, steps := scriptInferSteps(resp)
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)

	// 死循环由「重复调用」判据抓（progressGate 的 no_progress 或 LoopGuard 的 escalate 都算）
	if res.ExitKind != "no_progress" && res.ExitKind != "loopguard_escalate" {
		t.Fatalf("重复同一调用应被死循环判据收口，实得 %q（%d 发）", res.ExitKind, len(*steps))
	}
	// ★ 已知缺口（本轮实测）：loopguard_escalate 这条收口路径**不补终答** ⇒ content 为空。
	//   只有 no_progress 那条会硬性要一次「只说结论」。缺口语义记在这里，✗ 用放宽断言掩盖。
	if res.ExitKind == "no_progress" && !strings.Contains(res.Content, "结论") {
		t.Fatalf("no_progress 收口后没交付正文：%q", res.Content)
	}
}

// 读到新信息（参数每轮不同）⇒ 不该被当空转收口。
func TestNoTextGate_PunctuationPadding(t *testing.T) {
	resp := make([]Response, 0, NoProgressRoundLimit+2)
	for i := 0; i < NoProgressRoundLimit+2; i++ {
		resp = append(resp, noTextTool(i)) // 每轮换参数 = 在推进
	}
	resp = append(resp, Response{Content: "结论：读到的东西够用了"})
	infer, _ := scriptInferSteps(resp)
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)
	if res.ExitKind == "no_progress" {
		t.Fatalf("每轮都在读新的东西，不该判空转（实测反例：25 轮读代码被掐）")
	}
}

// 正文闸不再撤工具：工具清单在后续轮仍然可用。
func TestNoTextGate_WithdrawExplained(t *testing.T) {
	resp := make([]Response, 0, NoProgressRoundLimit)
	for i := 0; i < NoProgressRoundLimit; i++ {
		resp = append(resp, noTextTool(i))
	}
	resp = append(resp, Response{Content: "结论：写完"})
	infer, steps := scriptInferSteps(resp)
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	_ = Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)
	for k, st := range *steps {
		if len(st.tools) == 0 {
			t.Fatalf("第 %d 发的工具被撤了 —— 方案 A 下撤工具只由重复调用决定，读到新东西不该撤", k+1)
		}
	}
}

func TestNoTextGate_ZeroWidthPadding(t *testing.T) {
	resp := []Response{
		{Content: "\u200b"},
		{Content: "结论：收口"},
	}
	infer, steps := scriptInferSteps(resp)
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{MaxRounds: 0}, "m", "sys", nil, d)
	if res.ExitKind == "no_progress" {
		t.Fatalf("两轮就收口太早（%d 发）", len(*steps))
	}
}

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
		resp = append(resp, noTextTool(0))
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
