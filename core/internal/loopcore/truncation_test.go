// truncation_test.go — 本单（2026-10-29）两枚必给的反向断言：
//
//	㋐ 上游 finish_reason=length ⇒ 正文**一字不丢**且带「已截断」标（不许静默半句话）；
//	㋑ forced_answer 闸下的稿 ⇒ 无论从哪条出口结束（轮数用尽 / 推理报错早退）都必须落在 res.Content
//	   里并带「未成稿」标（旧形态在 `res.Content = ""` 之后只有循环尾巴能补回 ⇒ 中途出口丢稿）。
//
// 每组都跑**真循环**（假推断器），不是只调判据函数。
package loopcore

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// planText — 会被 NeedsForcedAnswer 判为「打算」的正文（开头即「让我」）。
const planText = "让我先看看 family_agent.go 的实现，再决定怎么改。"

// errInfer — 从第 errAt 发（0 基）起一律报错，其余按脚本走（覆盖「推理报错早退」这条丢稿出口）。
// 错误文案**刻意不含 500/502**：那两个码会进瞬时故障重试（2 次 × 2s），本条要测的是早退而不是重试。
func errInfer(resp []Response, errAt int) Infer {
	i := 0
	return func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*Response, error) {
		n := i
		i++
		if n >= errAt {
			return nil, errors.New("上游连接被重置（假推断器）")
		}
		r := resp[min(n, len(resp)-1)]
		cp := r
		return &cp, nil
	}
}

// ㋐① 截断：正文保留 + 「已截断」标 + 终局名不变（不新造状态名）。
func TestTruncatedContentKeptAndMarked(t *testing.T) {
	half := "Q1 结论 + 清单：`zerg chat` 现有动作 12 条 · 已开放 11 · 1. `zerg chat [--session"
	infer, _ := mockInfer([]Response{{Content: half, Finish: "length"}})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{Infer: infer})
	if !strings.HasPrefix(res.Content, half) {
		t.Fatalf("截断时正文被改动（一字不许丢）：%q", res.Content)
	}
	if !strings.Contains(res.Content, TruncatedMark) || !strings.Contains(res.Content, "已截断") {
		t.Fatalf("截断没有标记 —— 用户只拿到半句话：%q", res.Content)
	}
	if res.ExitKind != "natural" {
		t.Fatalf("终局名被改动（只标注、不改名）：%q", res.ExitKind)
	}
	if res.Finish != "length" {
		t.Fatalf("res.Finish 没有如实带出上游原值：%q", res.Finish)
	}
}

// ㋐② 正常收尾（stop）⇒ 不得加标（防给正常终答加假标）。
func TestStopFinishNotMarked(t *testing.T) {
	infer, _ := mockInfer([]Response{{Content: "结论：仍缺（rc=0）。", Finish: "stop"}})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{Infer: infer})
	if strings.Contains(res.Content, TruncatedMark) || strings.Contains(res.Content, "已截断") {
		t.Fatalf("stop 不得加「已截断」标：%q", res.Content)
	}
}

// ㋐③ 空产出不加料（既有契约零回归）：空正文且**不是**截断 ⇒ 只报白、不塞人造文本。
func TestEmptyContentStaysEmpty(t *testing.T) {
	infer, _ := mockInfer([]Response{{Content: "", Finish: "stop"}})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{Infer: infer})
	if res.Content != "" {
		t.Fatalf("空产出不得加料：%q", res.Content)
	}
	if res.ExitKind == "natural" {
		t.Fatalf("零正文不得记 natural：%q", res.ExitKind)
	}
}

// ㋐④ 空正文 + 截断（额度被思考吃光）⇒ 只报「被截断」这一个事实（不编结论）——
// 否则它与「模型没查到」在库里同形（实测 content="" 的会话就是这么白掉的）。
func TestEmptyContentWithLengthReportsTruncation(t *testing.T) {
	infer, _ := mockInfer([]Response{{Content: "", Finish: "length"}})
	res := Run(context.Background(), Config{MaxRounds: 3}, "m", "sys", nil, Deps{Infer: infer})
	if !strings.Contains(res.Content, TruncatedMark) {
		t.Fatalf("零正文 + length 没报「已截断」：%q", res.Content)
	}
	if res.ExitKind == "natural" {
		t.Fatalf("零正文不得记 natural：%q", res.ExitKind)
	}
}

// ㋑① 轮数用尽：闸下的稿必须还在（旧形态靠循环尾巴补，这条能过；下一组才是真漏）。
func TestForcedAnswerDraftSurvivesMaxRounds(t *testing.T) {
	infer, _ := mockInfer([]Response{
		zergToolCall("c1"),
		{Content: planText},
	})
	res := Run(context.Background(), Config{MaxRounds: 2}, "m", "sys", nil, Deps{
		Infer: infer, Exec: okExec,
		Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "zerg"}}},
	})
	if !strings.Contains(res.Content, "让我先看看") {
		t.Fatalf("闸下的稿被丢了（轮数用尽出口）：%q", res.Content)
	}
	if !strings.Contains(res.Content, DraftKeptMark) {
		t.Fatalf("交付的是「打算」却没标未成稿：%q", res.Content)
	}
	if res.ExitKind != "max_rounds" {
		t.Fatalf("终局名应为 max_rounds：%q", res.ExitKind)
	}
}

// ㋑② **丢稿的真出口**：补轮推理报错 ⇒ 旧形态走 `res.Err` 早退，尾巴那段补回逻辑根本不执行
// ⇒ 落库 content=""；现在草稿留在 Content 里，必须还能拿到。
func TestForcedAnswerDraftSurvivesInferError(t *testing.T) {
	infer := errInfer([]Response{
		zergToolCall("c1"),
		{Content: planText},
	}, 2) // 第 3 发（补轮那一发）报错
	res := Run(context.Background(), Config{MaxRounds: 5}, "m", "sys", nil, Deps{
		Infer: infer, Exec: okExec,
		Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "zerg"}}},
	})
	if res.Err == "" {
		t.Fatal("脚本应让补轮报错（否则这条用例没测到早退出口）")
	}
	if !strings.Contains(res.Content, "让我先看看") {
		t.Fatalf("推理报错早退时草稿被丢了（content=%q）—— 这正是 DB 里留过 content=\"\" 的那条路", res.Content)
	}
	if !strings.Contains(res.Content, DraftKeptMark) {
		t.Fatalf("早退交付的草稿没有「未成稿」标：%q", res.Content)
	}
}

// ㋑③ 补轮真写成稿 ⇒ 草稿标必须撤掉（不许把成稿标成「未成稿」）。
func TestForcedAnswerDraftReplacedByRealAnswer(t *testing.T) {
	conclusion := "① 结论：仍缺 ② 命令：zerg code find x ③ 零命中 ④ 缺工具：无"
	infer, _ := mockInfer([]Response{
		zergToolCall("c1"),
		{Content: planText},
		{Content: conclusion},
	})
	res := Run(context.Background(), Config{MaxRounds: 6}, "m", "sys", nil, Deps{
		Infer: infer, Exec: okExec,
		Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "zerg"}}},
	})
	if res.ExitKind != "natural" {
		t.Fatalf("补轮交稿应记 natural：%q", res.ExitKind)
	}
	if !strings.Contains(res.Content, "仍缺") || strings.Contains(res.Content, DraftKeptMark) {
		t.Fatalf("成稿不该带「未成稿」标：%q", res.Content)
	}
}

// ㋑④ 草稿本身被上游截断 ⇒ 两枚标都要在（先「未成稿」再「已截断」），内容仍一字不丢。
func TestTruncatedDraftCarriesBothMarks(t *testing.T) {
	infer, _ := mockInfer([]Response{
		zergToolCall("c1"),
		{Content: planText, Finish: "length"},
	})
	res := Run(context.Background(), Config{MaxRounds: 2}, "m", "sys", nil, Deps{
		Infer: infer, Exec: okExec,
		Tools: []map[string]any{{"type": "function", "function": map[string]any{"name": "zerg"}}},
	})
	if !strings.Contains(res.Content, planText) {
		t.Fatalf("草稿正文被丢：%q", res.Content)
	}
	if !strings.Contains(res.Content, DraftKeptMark) || !strings.Contains(res.Content, TruncatedMark) {
		t.Fatalf("两枚标没凑齐：%q", res.Content)
	}
}
