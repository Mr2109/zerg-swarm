package chat

// compact_10step_test.go — 压缩·13 回归：10+ 步任务中途触发压缩后，任务仍能跑完，
// 且「早期关键事实 / 约束与待办」都在发送面、压缩只发生一次。
//
// 形状（全部夹具驱动，不起真模型）：
//
//	第 1..12 轮  工具调用，逐步累积历史
//	第 13 轮开头 历史 token 越线 ⇒ 触发压缩（摘要器也是假的：由同一夹具按 sys 提示分流）
//	第 13..14 轮 压缩后继续 2 轮工具调用（任务照常推进）
//	第 15 轮     无工具调用 ⇒ 交结论，自然收尾
//
// 预算不靠猜：先用同一夹具跑一遍「预算无限 ⇒ 不压缩」的基线，量出第 13 轮开头的历史 token，
// 再把它当预算 ⇒ 触发点被钉在「第 12 轮工具调用之后」这一格上。
// 量用量必须用生产同一把尺（loopcore.CompactUsageTokens = 触发判据的实现）：自己另数一套
// （只数 content）会让预算偏小，触发点提前 —— 那是校准错，不是压缩回归。
//
// 断言四组：① 跑完（natural，无 error，14 条工具轨迹）② 压缩后仍拿得到早期关键事实
// ③ 约束/待办未丢（且没有 constraint_lost 事件） ④ 有效压缩只发生一次。

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

const (
	c10Fact       = "关键事实：rc=7 来自 core/internal/parse/header.go:88 的空指针判断"
	c10Constraint = "约束：只加测试，不动生产代码"
	c10Todo       = "待办：压缩后仍要跑完剩余三步"
	c10OriginMark = "原始任务书（压缩前全文）" // 只出现在被压掉的原消息里 ⇒ 用它证明「真压了」
	c10SummarySys = "你是上下文压缩器"     // compactSummaryPrompt 的开头，用来分流摘要调用

	c10ToolRounds  = 12 // 先跑满 12 轮工具调用
	c10MoreRounds  = 3  // 压缩之后再跑 3 轮（其中最后 1 轮交结论）
	c10TotalRounds = c10ToolRounds + c10MoreRounds
	c10TotalCalls  = c10TotalRounds - 1 // 收尾轮不带工具调用
)

// c10Fixture —— 假模型：执行轮返回工具调用，摘要轮返回「只做事实归并」的摘要。
type c10Fixture struct {
	execCalls int
	requests  [][]map[string]any // 每次执行模型调用收到的 msgs（发送面快照）
	sumCalls  int
	sumInputs []string

	events       []string
	effCompact   int      // 有效压缩（before != after）次数
	failReasons  []string // compact_result 里 result=fail 的原因
	effectiveLog []string // 每次 compact_result 的读数（before/after/mechanism/fallback）
}

func (f *c10Fixture) infer(_ context.Context, _, sys string, msgs []map[string]any,
	_ func(string, string), _ []map[string]any) (*loopcore.Response, error) {
	if strings.Contains(sys, c10SummarySys) {
		f.sumCalls++
		in := c10Flat(msgs)
		f.sumInputs = append(f.sumInputs, in)
		return &loopcore.Response{Content: c10Summarize(in)}, nil
	}
	f.execCalls++
	f.requests = append(f.requests, c10Copy(msgs))
	n := f.execCalls
	if n <= c10TotalCalls {
		return &loopcore.Response{ToolCalls: []loopcore.ToolCall{{
			ID:      fmt.Sprintf("call-%02d", n),
			Name:    "c10_probe",
			Args:    map[string]any{"seq": n},
			RawArgs: fmt.Sprintf("<tool_call>{\"name\":\"c10_probe\",\"seq\":%d}</tool_call>", n),
		}}}, nil
	}
	return &loopcore.Response{
		Content: "结论：12 轮取证与 3 轮收尾均完成，压缩后关键事实与约束仍在。",
		Finish:  "stop",
	}, nil
}

func (f *c10Fixture) sink(event, payload string) {
	f.events = append(f.events, event+" "+payload)
	if event != "compact_result" {
		return
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		return
	}
	if r, _ := m["result"].(string); r == "fail" {
		reason, _ := m["fail_reason"].(string)
		f.failReasons = append(f.failReasons, reason)
		return
	}
	before, _ := m["before"].(float64)
	after, _ := m["after"].(float64)
	if before != after {
		f.effCompact++
	}
	f.effectiveLog = append(f.effectiveLog, fmt.Sprintf("before=%v after=%v mech=%v fallback=%v",
		m["before"], m["after"], m["mechanism"], m["fallback"]))
}

// c10Summarize —— 假摘要器：只回吐「输入里确实出现过」的关键行（不凭空造）。
// 这样断言②③测的是「压缩管线把事实带出来了」，而不是夹具自己背了答案。
// 摘要引擎按「一条工具产出一批」分批调用 ⇒ 不含关键行的批次回最短的归并行，
// 否则每批都回一份长摘要会把总输出顶过 MaxRatio（那正是真摘要器也会踩的线）。
func c10Summarize(input string) string {
	var lines []string
	for _, key := range []string{c10Fact, c10Constraint, c10Todo} {
		if strings.Contains(input, key) {
			lines = append(lines, key)
		}
	}
	if len(lines) > 0 {
		return "已确认的事实汇总：\n" + strings.Join(lines, "\n")
	}
	// 每批摘要都要**互不相同**：完全相同的段会被 free 的「去重」规则合并，
	// 那样「摘要段数恒定」这条判据就会被去重误伤，分不清「压一次」与「压多次」。
	if m := c10StepRe.FindString(input); m != "" {
		return "已归并：" + m + "。"
	}
	return "已归并：尾段。"
}

var c10StepRe = regexp.MustCompile(`第 \d+ 步`)

func c10Seed() []map[string]any {
	return []map[string]any{{
		"role": "user",
		"content": c10OriginMark + "\n任务目标：修掉 parseHeader 的 rc=7。\n" +
			c10Fact + "\n" + c10Constraint + "\n" + c10Todo,
	}}
}

func c10Exec(_ context.Context, _ string, args map[string]any) (string, string, error) {
	seq, _ := args["seq"].(int)
	switch {
	case seq <= 9:
		// 前 9 步是「大块取证」：历史 token 主要靠它们涨起来。
		return fmt.Sprintf("第 %d 步：读取分片 %d，命中 %d 条，校验通过。%s",
			seq, seq, 40+seq, strings.Repeat("补证数据无异常，偏移量递增，校验通过。", 30)), "1ms", nil
	case seq <= c10ToolRounds:
		// 第 10..12 步收窄：让「最近 KeepRecent 条」很小，摘要结果才压得进 MaxRatio。
		return fmt.Sprintf("第 %d 步：复核通过。", seq), "1ms", nil
	}
	return fmt.Sprintf("第 %d 步收尾核验：通过。", seq), "1ms", nil
}

func c10Run(ctx context.Context, budget int, fx *c10Fixture) *loopcore.Result {
	return loopcore.Run(ctx, loopcore.Config{
		MaxRounds:     20,
		CompactBudget: budget,
		KeepRecent:    2,
	}, "c10-fixture-model", "你是执行器，按用户任务逐步取证。", c10Seed(), loopcore.Deps{
		Infer:       fx.infer,
		Exec:        c10Exec,
		Events:      fx.sink,
		MustSurvive: func() []string { return []string{c10Constraint, c10Todo} },
	})
}

func c10Flat(msgs []map[string]any) string {
	var b strings.Builder
	for _, m := range msgs {
		if s, ok := m["content"].(string); ok {
			b.WriteString(s)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func c10Copy(msgs []map[string]any) []map[string]any {
	out := make([]map[string]any, len(msgs))
	copy(out, msgs)
	return out
}

func TestCompact10StepTaskSurvivesCompaction(t *testing.T) {
	// 运维旋钮对本用例必须确定：轮数预算固定 20、legacy 回退开关关闭。
	t.Setenv(loopcore.RoundBudgetEnv, "20")
	t.Setenv(loopcore.CompactLegacyEnv, "0")
	ctx := context.Background()

	// ── 基线：同一夹具 + 预算无限 ⇒ 不压缩，量出每轮开头的历史 token ──
	base := &c10Fixture{}
	baseRes := c10Run(ctx, 1<<30, base)
	if baseRes.Err != "" {
		t.Fatalf("基线运行失败：%s", baseRes.Err)
	}
	if base.execCalls != c10TotalRounds || base.sumCalls != 0 {
		t.Fatalf("基线形状不对：执行调用=%d（want %d）摘要调用=%d（want 0）",
			base.execCalls, c10TotalRounds, base.sumCalls)
	}
	// 校准的尺必须是**生产那一把**（loopcore.CompactUsageTokens）：触发判据
	// （compactMessagesViaCompress 里的 usage<trigger 闸）踩的就是它。自己再数一遍
	// content 会漏掉 reasoning 与 tool_calls —— 同一夹具下第 12 轮开头
	// content-only=5,781 / 生产=6,034（差 253），预算因此比真值少 253，
	// 第 10 轮开头（生产 5,900）就越过线 ⇒ 压缩提前两轮（2026-11-07 断言②逮到）。
	// 这是**校准口径过期**，不是压缩行为回归：压缩本应发生在第 13 轮开头。
	tokBefore := loopcore.CompactUsageTokens(base.requests[c10ToolRounds-1]) // 第 12 轮开头
	tokAfter12 := loopcore.CompactUsageTokens(base.requests[c10ToolRounds])  // 第 13 轮开头 = 12 轮工具调用之后
	if tokAfter12 <= tokBefore {
		t.Fatalf("基线 token 未随轮次增长：第12轮=%d 第13轮=%d", tokBefore, tokAfter12)
	}
	// 预算取「第 12 轮开头 + 1」：第 12 轮不压、第 13 轮必压；
	// 且 head（≈ 总量 − 20% 尾部）/ budget ≈ 0.88 ≥ CompactPct(0.8) ⇒ 走摘要引擎而不是纯剪枝。
	budget := tokBefore + 1
	// 校准自检：预算必须把触发点钉在「12 轮工具调用之后」，提前到第 10 轮就不是本用例的形状。
	if u10 := loopcore.CompactUsageTokens(base.requests[c10ToolRounds-3]); u10 >= budget {
		t.Fatalf("[校准] 预算没钉住触发点：第10轮开头用量=%d ≥ 预算=%d（尺用错了？）", u10, budget)
	}
	t.Logf("[校准] 生产口径用量：第10轮开头=%d 第12轮开头=%d 第13轮开头=%d ⇒ 预算=%d",
		loopcore.CompactUsageTokens(base.requests[c10ToolRounds-3]), tokBefore, tokAfter12, budget)

	fx := &c10Fixture{}
	res := c10Run(ctx, budget, fx)
	if res == nil {
		t.Fatal("Run 返回 nil")
	}

	// ── ① 能跑完 ──
	if res.Err != "" {
		t.Fatalf("[断言①] 循环报错：%s", res.Err)
	}
	if res.ExitKind != "natural" {
		t.Fatalf("[断言①] 终局不是 natural：exit=%s reason=%s", res.ExitKind, res.ExitReason)
	}
	if !strings.Contains(res.Content, "结论") {
		t.Fatalf("[断言①] 交付正文不对：%q", res.Content)
	}
	if fx.execCalls != c10TotalRounds {
		t.Fatalf("[断言①] 执行轮数=%d，want %d（12 轮工具 + 压缩后 3 轮）", fx.execCalls, c10TotalRounds)
	}
	if len(res.Traces) != c10TotalCalls {
		t.Fatalf("[断言①] 工具轨迹=%d，want %d", len(res.Traces), c10TotalCalls)
	}
	t.Logf("[断言①] 跑完：err=%q exit=%s 执行轮=%d 工具轨迹=%d content=%q",
		res.Err, res.ExitKind, fx.execCalls, len(res.Traces), res.Content)

	// ── ② 压缩后仍拿得到早期关键事实（在发送面）──
	firstSum := -1
	for i, r := range fx.requests {
		if strings.Contains(c10Flat(r), loopcore.CompactSummaryMark) {
			firstSum = i
			break
		}
	}
	if firstSum < 0 {
		t.Fatalf("[断言②] 发送面从未出现压缩摘要（压缩没发生？摘要调用=%d 事件=%v）", fx.sumCalls, fx.effectiveLog)
	}
	if firstSum != c10ToolRounds {
		t.Fatalf("[断言②] 首次压缩出现在第 %d 轮，want 第 13 轮（12 轮工具调用之后）", firstSum+1)
	}
	// 摘要器真的看到了原始任务书与关键事实（证明它压的是「原文」，不是空气）。
	if len(fx.sumInputs) == 0 ||
		!strings.Contains(fx.sumInputs[0], c10OriginMark) ||
		!strings.Contains(fx.sumInputs[0], c10Fact) {
		t.Fatalf("[断言②] 摘要器输入没拿到早期原文（fail-closed）：%q", strings.Join(fx.sumInputs, "|"))
	}
	post := fx.requests[firstSum:]
	for i, r := range post {
		if !strings.Contains(c10Flat(r), c10Fact) {
			t.Fatalf("[断言②] 压缩后第 %d 发请求丢了关键事实", firstSum+i+1)
		}
		if !strings.Contains(c10Flat(r), loopcore.CompactSummaryMark) {
			t.Fatalf("[断言②] 压缩后第 %d 发请求丢了摘要段", firstSum+i+1)
		}
	}
	if strings.Contains(c10Flat(fx.requests[firstSum]), c10OriginMark) {
		t.Fatalf("[断言②] 原始任务书仍在发送面 ⇒ 没有真压，断言无效")
	}
	t.Logf("[断言②] 关键事实：压缩轮=%d 压缩后请求=%d 发 每发都含事实=%v 原始任务书仍在=%v",
		firstSum+1, len(post), true, false)

	// ── ③ 约束/待办未丢 ──
	for i, r := range post {
		j := c10Flat(r)
		if !strings.Contains(j, c10Constraint) || !strings.Contains(j, c10Todo) {
			t.Fatalf("[断言③] 压缩后第 %d 发请求丢了约束/待办", firstSum+i+1)
		}
	}
	lost := 0
	for _, reason := range fx.failReasons {
		if strings.HasPrefix(reason, "constraint_lost") {
			lost++
		}
	}
	if lost != 0 {
		t.Fatalf("[断言③] 出现 constraint_lost=%d（%v）", lost, fx.failReasons)
	}
	t.Logf("[断言③] 约束/待办：压缩后 %d 发请求全部命中；compact fail 事件=%d，其中 constraint_lost=%d",
		len(post), len(fx.failReasons), lost)

	// ── ④ 只压一次 ──
	// 注：摘要引擎按批次调用摘要器 ⇒ 一次压缩会调用多次、「【上下文摘要】」段也不止一条；
	// 所以「只压一次」的判据是：① 有效压缩事件恰好 1 条 ② 压缩后每发请求的摘要段数恒定
	// （不再新增 ⇒ 没有二次压缩）③ 没有第二轮压缩轮次。
	marks0 := strings.Count(c10Flat(post[0]), loopcore.CompactSummaryMark)
	if marks0 == 0 {
		t.Fatalf("[断言④] 压缩后请求里没有摘要段")
	}
	for i, m := range post {
		if got := strings.Count(c10Flat(m), loopcore.CompactSummaryMark); got != marks0 {
			t.Fatalf("[断言④] 第 %d 发请求摘要段数=%d，want %d（压缩后又压了一轮？）事件=%v",
				firstSum+i+1, got, marks0, fx.effectiveLog)
		}
	}
	if fx.effCompact != 1 {
		t.Fatalf("[断言④] 有效压缩=%d 次，want 1（事件=%v）", fx.effCompact, fx.effectiveLog)
	}
	if fx.sumCalls == 0 {
		t.Fatalf("[断言④] 摘要器一次都没被调用 ⇒ 走的是纯剪枝，没测到摘要路径")
	}
	t.Logf("[断言④] 只压一次：有效压缩=%d 每发摘要段=%d（%d 发恒定）摘要器调用=%d 事件总条数=%d 读数=%v",
		fx.effCompact, marks0, len(post), fx.sumCalls, len(fx.events), fx.effectiveLog)
}
