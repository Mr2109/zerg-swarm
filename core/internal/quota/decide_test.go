package quota

import "testing"

// 判据 1：撞日窗 ⇒ 拒，且带上 used/limit/window
func TestDecideRejectsDaily(t *testing.T) {
	d := Decide(TierConfig{Daily: 1000}, 0, func(Window) int64 { return 600 }, 600, false)
	if d.Allow || d.Cause != "limit_exceeded" || d.Window != WindowDaily {
		t.Fatalf("应拒且 window=daily：%+v", d)
	}
	if d.Used != 600 || d.Limit != 1000 {
		t.Fatalf("used/limit 错：%+v", d)
	}
}

// 判据 2：日窗没撞、月窗更宽 ⇒ 放
func TestDecideAllowsWhenUnderAll(t *testing.T) {
	d := Decide(TierConfig{Daily: 1000, Monthly: 100000}, 0, func(Window) int64 { return 0 }, 600, false)
	if !d.Allow {
		t.Fatalf("应放行：%+v", d)
	}
}

// 判据 3：relax 覆盖上限 ⇒ 放行且 Relaxed=true
func TestDecideRelaxOverrides(t *testing.T) {
	d := Decide(TierConfig{Daily: 1000}, 5000, func(Window) int64 { return 800 }, 600, false)
	if !d.Allow || !d.Relaxed || d.Limit != 5000 {
		t.Fatalf("relax 应覆盖：%+v", d)
	}
}

// 判据 4：首轮只记账不拦
func TestDecideFirstRoundExempt(t *testing.T) {
	d := Decide(TierConfig{Daily: 1000}, 0, func(Window) int64 { return 999 }, 999, true)
	if !d.Allow || d.Cause != "first_round_exempt" {
		t.Fatalf("首轮应豁免：%+v", d)
	}
}
