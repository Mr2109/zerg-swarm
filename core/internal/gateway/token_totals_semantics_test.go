package gateway

import (
	"testing"
	"time"
)

func TestTokenTotalsNoSampleSemantics(t *testing.T) {
	// 判据 1：全新 Gateway，无样本 ⇒ ok=false（无样本不许给 0 当真值）
	g := &Gateway{rateWin: &RateWindow{}}
	in, out, ok := g.TokenTotals("Mr2109")
	if ok {
		t.Errorf("判据1失败：无样本时 ok 应为 false，实际 ok=%v (in=%d, out=%d)", ok, in, out)
	}

	// 判据 2：AddSplit 后 ⇒ ok=true, in=10, out=20
	g.rateWin.AddSplit("Mr2109", 10, time.Second, 20, time.Second)
	in, out, ok = g.TokenTotals("Mr2109")
	if !ok {
		t.Errorf("判据2失败：AddSplit 后 ok 应为 true，实际 ok=false")
	}
	if in != 10 {
		t.Errorf("判据2失败：in 应为 10，实际 in=%d", in)
	}
	if out != 20 {
		t.Errorf("判据2失败：out 应为 20，实际 out=%d", out)
	}

	// 判据 3：空主机名 ⇒ ok=false（不许把空名当一台机器）
	in, out, ok = g.TokenTotals("")
	if ok {
		t.Errorf("判据3失败：空主机名时 ok 应为 false，实际 ok=%v (in=%d, out=%d)", ok, in, out)
	}
}
