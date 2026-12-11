package loopcore

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestBudgetGate_TriggersWhenRemainingShort —— 预算闸在「剩余 < 预估 + 安全底」时开火。
//
// 构造：WallClock 1ms（够跑到闸检查、不足以让墙钟先命中）、BudgetFloor 1h（远大于剩余）。
// 首轮 samples=0 ⇒ est = prior = BudgetFloor ⇒ 条件 1ms < 1h + 1h 必然成立。
func TestBudgetGate_TriggersWhenRemainingShort(t *testing.T) {
	infer, _, _ := scriptInfer([]Response{
		{Content: "第一轮"}, {Content: "不该跑到这里"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{
		MaxRounds:   0,
		WallClock:   time.Millisecond,
		BudgetFloor: time.Hour,
	}, "m", "sys", nil, d)

	if res.ExitKind != "time_budget_exhausted" {
		t.Fatalf("应报 time_budget_exhausted，实得 %q（原因 %q）", res.ExitKind, res.ExitReason)
	}
	if res.ExitReason == "" {
		t.Error("ExitReason 必须写明三个数（剩余/预估/安全底），不能为空")
	}
}

// TestBudgetGate_DisabledWhenFloorZero —— 零值 = 闸不启用（安全侧默认）。
//
// 同样的 WallClock，但 BudgetFloor=0 ⇒ 不该被闸拦（走正常路径）。
func TestBudgetGate_DisabledWhenFloorZero(t *testing.T) {
	infer, calls, _ := scriptInfer([]Response{
		{Content: "结论：一切正常。"},
	})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{
		MaxRounds:   0,
		WallClock:   time.Hour,
		BudgetFloor: 0,
	}, "m", "sys", nil, d)

	if res.ExitKind == "time_budget_exhausted" {
		t.Fatal("BudgetFloor=0 时闸不该开火")
	}
	if len(*calls) == 0 {
		t.Error("应至少跑一轮推理")
	}
}

// TestBudgetGate_WallClockStillWins —— ★ R5（设计稿 §12）：现有墙钟语义不被预算闸抢。
//
// 构造：WallClock 1ns（第一轮检查时必然已超）。
// 墙钟检查在预算闸**之前** ⇒ 必须报 wall_clock，不是 time_budget_exhausted。
func TestBudgetGate_WallClockStillWins(t *testing.T) {
	infer, _, _ := scriptInfer([]Response{{Content: "不该跑到这里"}})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{
		MaxRounds:   0,
		WallClock:   time.Nanosecond,
		BudgetFloor: time.Hour, // 闸也想开火，但墙钟先到
	}, "m", "sys", nil, d)

	if res.ExitKind != "wall_clock" {
		t.Fatalf("墙钟必须先赢：应报 wall_clock，实得 %q", res.ExitKind)
	}
}

// ── GAP-20261128-04：闸触发必须**补一次收尾推理**（不是只补一句原因）─────────────

// TestBudgetGate_ClosingRoundRuns —— 闸触发后要比无闸多跑一次推理。
func TestBudgetGate_ClosingRoundRuns(t *testing.T) {
	// 第一个 Response 是收尾轮（闸在轮首就 break，正常轮一发都不跑）
	infer, calls, _ := scriptInfer([]Response{{Content: "① 已完成：无 ② 还差：全部（未及开工）"}})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{
		MaxRounds:   0,
		WallClock:   time.Millisecond,
		BudgetFloor: time.Hour,
	}, "m", "sys", nil, d)

	if res.ExitKind != "time_budget_exhausted" {
		t.Fatalf("应报 time_budget_exhausted，实得 %q", res.ExitKind)
	}
	if len(*calls) != 1 {
		t.Fatalf("应补 1 次收尾推理，实得 %d 发", len(*calls))
	}
	if res.Content == "" {
		t.Error("收尾轮有正文 ⇒ res.Content 不该为空")
	}
}

// TestBudgetGate_ClosingRoundCarriesReason —— 收尾轮要看见三个数（剩余/预估/安全底），不许让模型猜。
func TestBudgetGate_ClosingRoundCarriesReason(t *testing.T) {
	infer, _, seen := scriptInfer([]Response{{Content: "结论"}})
	d := Deps{Infer: infer, Exec: okExec, Tools: gateTools()}
	Run(context.Background(), Config{
		MaxRounds:   0,
		WallClock:   time.Millisecond,
		BudgetFloor: time.Hour,
	}, "m", "sys", nil, d)

	if len(*seen) == 0 {
		t.Fatal("收尾轮没发出请求")
	}
	last := hintsIn((*seen)[0])
	for _, want := range []string{"剩余", "本轮预估", "安全底"} {
		if !strings.Contains(last, want) {
			t.Errorf("收尾轮提示应含 %q（让模型知道为什么停），实际：%q", want, last)
		}
	}
	if !strings.Contains(last, "已完成") {
		t.Errorf("收尾轮提示应要求列「已完成/还差什么」，实际：%q", last)
	}
}

// TestBudgetGate_ClosingRoundFailKeepsCarry —— 收尾轮失败也不许把已有正文吞掉。
func TestBudgetGate_ClosingRoundFailKeepsCarry(t *testing.T) {
	failInfer := func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		return nil, context.DeadlineExceeded
	}
	d := Deps{Infer: failInfer, Exec: okExec, Tools: gateTools()}
	res := Run(context.Background(), Config{
		MaxRounds:   0,
		WallClock:   time.Millisecond,
		BudgetFloor: time.Hour,
	}, "m", "sys", nil, d)

	if res.ExitKind != "time_budget_exhausted" {
		t.Fatalf("应报 time_budget_exhausted，实得 %q", res.ExitKind)
	}
	// 至少要有说明（不许静默空返回）
	if res.Content == "" {
		t.Error("收尾轮失败时也不许返回空正文 —— 至少要写明失败原因")
	}
}
