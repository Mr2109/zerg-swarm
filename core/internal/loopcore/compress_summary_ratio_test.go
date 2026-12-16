package loopcore

import (
	"context"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/compress"
)

// 判据（task-1794120173602538000 · 压缩摘要器空转）：
//
// 病：摘要提示词过去只要求「保真」、一个字没提长度，而下游引擎要求输出 ≤ 输入 25%（MaxRatio）
// ⇒ 模型按保真写、输出与输入同量级（实测 93706 → 93706 token）⇒ 整份作废 ⇒ 只剩剪枝。
//
// 这里钉两件事（✗ 只看「有没有改坏」）：
//  ① 首发超上限 ⇒ **必须**带实测三个数重试一次，且第二发产物被采用（calls 恰好 2）
//  ② 两发都超 ⇒ 必须**显式报错**（✗ 把超长摘要塞回历史、✗ 悄悄退化成剪枝）

// ratioFixtureSegs —— 足够大的待压切片：保证上限远大于 400 的地板，比例闸真正起作用。
func ratioFixtureSegs() []compress.Segment {
	big := strings.Repeat("读了 core/internal/loopcore/compress_wire.go，闸 rc=0，结论：产物未变。", 400)
	return []compress.Segment{{Kind: compress.KindRepresentation, Text: big}}
}

// ratioFirstN —— 报错/断言里截一小段原文（避免把整份文案刷进测试输出）。
func ratioFirstN(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// ① 首发超上限、第二发达标 ⇒ 成功，且**用的是第二发**。
func TestCompactSummaryRetriesOverCapOnce(t *testing.T) {
	calls := 0
	d := Deps{Infer: func(ctx context.Context, model, sysPrompt string,
		msgs []map[string]any, onDelta func(deltaType, text string),
		tools []map[string]any) (*Response, error) {
		calls++
		if calls == 1 {
			// 第一发：原样复述形状（正是空转的实测形态）
			return &Response{Content: strings.Repeat("把原文抄回来", 3000)}, nil
		}
		// 第二发：提示词必须带上实测三个数（只说「再压一点」实测无效）
		if !strings.Contains(sysPrompt, "上一发未达标") {
			t.Errorf("第二发提示词没带实测数字：%q", ratioFirstN(sysPrompt, 80))
		}
		if !strings.Contains(sysPrompt, "必须把输出压到") {
			t.Errorf("第二发提示词缺硬指令：%q", ratioFirstN(sysPrompt, 80))
		}
		return &Response{Content: "摘要：前若干轮读了文件、跑了闸，结论与锚点保留。"}, nil
	}}

	out, err := compactSummaryFn(d, "m")(context.Background(), ratioFixtureSegs())
	if err != nil {
		t.Fatalf("首发超限但重试达标 ⇒ 应成功，实得错误：%v", err)
	}
	if calls != 2 {
		t.Errorf("应恰好两发（首发 + 带数字重试），实得 %d 发", calls)
	}
	if len(out) != 1 {
		t.Fatalf("摘要应折成一段，实得 %d 段", len(out))
	}
	if !strings.Contains(out[0].Text, "结论与锚点保留") {
		t.Errorf("采用的不是第二发产物：%q", ratioFirstN(out[0].Text, 80))
	}
	if !strings.HasPrefix(strings.TrimSpace(out[0].Text), CompactSummaryMark) {
		t.Errorf("产物缺可识别标记 %q：%q", CompactSummaryMark, ratioFirstN(out[0].Text, 60))
	}
}

// ② 两发都超上限 ⇒ 必须报错（✗ 静默通过、✗ 退化成剪枝）。
func TestCompactSummaryErrorsWhenStillOverCap(t *testing.T) {
	calls := 0
	d := Deps{Infer: func(ctx context.Context, model, sysPrompt string,
		msgs []map[string]any, onDelta func(deltaType, text string),
		tools []map[string]any) (*Response, error) {
		calls++
		return &Response{Content: strings.Repeat("把原文抄回来", 3000)}, nil
	}}

	_, err := compactSummaryFn(d, "m")(context.Background(), ratioFixtureSegs())
	if err == nil {
		t.Fatal("两发都超上限却过了 ⇒ 超长摘要会被塞回历史（本任务正是要堵这个）")
	}
	if !strings.Contains(err.Error(), "未压进上限") {
		t.Errorf("报错形状不对（应点明 token 三格）：%v", err)
	}
	if calls != 2 {
		t.Errorf("应恰好两发，实得 %d 发", calls)
	}
}
