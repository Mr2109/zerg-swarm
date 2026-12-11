package chat

// compact_index_e2e_test.go —— 端到端判据：压缩发生后，**模型实际收到的发送面里**
// 必须有一条目录段（KindIndex），且被压掉的原文不在、关键事实仍在。
//
// ★ 2026-12-10 父代重写：前两版用自定义夹具，两次都没压到线（9 轮自然收尾 / 小预算压不动）。
//   这里**直接复用** compact_10step_test.go 里已验证能稳定压缩的 c10Fixture + c10Run，
//   不另造夹具、不猜预算。

import (
	"context"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

func TestCompactIndexE2E(t *testing.T) {
	t.Setenv(loopcore.RoundBudgetEnv, "20")
	t.Setenv(loopcore.CompactLegacyEnv, "0")
	ctx := context.Background()

	// 基线：预算无限 ⇒ 不压缩，量出压缩触发点（与 compact_10step 同法）。
	base := &c10Fixture{}
	if res := c10Run(ctx, 1<<30, base); res.Err != "" {
		t.Fatalf("基线运行失败：%s", res.Err)
	}
	if len(base.requests) <= c10ToolRounds {
		t.Fatalf("基线请求数不足：%d（需 > %d）", len(base.requests), c10ToolRounds)
	}
	budget := loopcore.CompactUsageTokens(base.requests[c10ToolRounds-1]) + 1

	// 压缩运行：同一套夹具。
	fx := &c10Fixture{}
	res := c10Run(ctx, budget, fx)
	if res.Err != "" {
		t.Fatalf("压缩运行失败：%s", res.Err)
	}
	if fx.effCompact == 0 {
		t.Fatalf("夹具没压动（effCompact=0）；读数=%v", fx.effectiveLog)
	}

	// 断言①：压缩后的请求里必须出现目录行（`· index ·`）。
	idx := -1
	var flat string
	for i, r := range fx.requests {
		f := c10Flat(r)
		if strings.Contains(f, "【段目录】") {
			idx, flat = i, f
			break
		}
	}
	if idx < 0 {
		t.Fatalf("[断言①] 压缩确实发生了（effCompact=%d）但 %d 条请求里都没有目录行 ⇒ 接线分支没生效。\n读数=%v\n末条请求前 300 字：%s",
			fx.effCompact, len(fx.requests), fx.effectiveLog,
			func() string {
				if len(fx.requests) == 0 {
					return "(无请求)"
				}
				f := c10Flat(fx.requests[len(fx.requests)-1])
				if len(f) > 300 {
					return f[:300]
				}
				return f
			}())
	}

	// 断言②：同一条请求里，被压掉的早期原文标记不许出现。
	if strings.Contains(flat, c10OriginMark) {
		t.Fatalf("[断言②] 第 %d 条请求含目录行，但仍带被压原文 %q ⇒ 目录把正文搬回来了", idx+1, c10OriginMark)
	}

	// 断言③：关键事实仍在（目录段没把必留内容顶掉）。
	if !strings.Contains(flat, c10Fact) {
		t.Fatalf("[断言③] 第 %d 条请求含目录行，但丢了关键事实 %q", idx+1, c10Fact)
	}

	t.Logf("[S26] 端到端通过：目录行在第 %d 条请求 · 原文不在 · 关键事实在（effCompact=%d）",
		idx+1, fx.effCompact)
}
