package chat

// compact_index_none_test.go — 负向判据：压缩空转（不触发）时，发送面里
// 不许出现目录段（【段目录】）。钉住 compress_wire.go 的早退保护。
//
// 正向判据（compact_index_e2e_test.go）证明"真压缩后出现【段目录】"；
// 本件证明"没压缩时【段目录】不出现"——两条合起来钉住接线分支。

import (
	"context"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

func TestCompactIndexNone(t *testing.T) {
	t.Setenv(loopcore.RoundBudgetEnv, "20")
	t.Setenv(loopcore.CompactLegacyEnv, "0")
	ctx := context.Background()

	fx := &c10Fixture{}
	res := c10Run(ctx, 1<<30, fx)
	if res.Err != "" {
		t.Fatalf("运行失败：%s", res.Err)
	}

	// 断言②（前提）：该轮确实没压缩——否则断言①无意义。
	if fx.effCompact != 0 {
		t.Fatalf("[断言②] effCompact=%d，want 0（压缩确实发生了，断言①无意义）事件=%v",
			fx.effCompact, fx.effectiveLog)
	}

	// 断言①：全程不压缩 ⇒ 任何一条请求里都不许出现【段目录】。
	for i, req := range fx.requests {
		if strings.Contains(c10Flat(req), "【段目录】") {
			t.Fatalf("[断言①] 第 %d 条请求出现【段目录】，但全程未压缩（effCompact=%d）⇒ 早退保护漏了",
				i+1, fx.effCompact)
		}
	}

	t.Logf("[S34] 负向通过：%d 条请求均无【段目录】· effCompact=0（前提成立）",
		len(fx.requests))
}
