package api

import (
	"testing"
	"time"
)

// F-2 速率闸的三条不变量（6/h 稳态 · 8/h 上限 · 4/30min）。
func TestRateAllow(t *testing.T) {
	now := time.Now()
	set := func(ts ...time.Time) {
		rateMu.Lock()
		rateStarts = append([]time.Time(nil), ts...)
		rateMu.Unlock()
	}

	// ① 空窗口 ⇒ 放行
	rateResetForTest()
	if ok, why := rateAllow(now); !ok {
		t.Fatalf("空窗口应放行，实际拒绝：%s", why)
	}

	// ② 半小时内已派 4 单 ⇒ 拒（30 分钟闸先咬）
	set(now.Add(-1*time.Minute), now.Add(-2*time.Minute), now.Add(-3*time.Minute), now.Add(-4*time.Minute))
	if ok, _ := rateAllow(now); ok {
		t.Fatalf("30 分钟内已 4 单 ⇒ 应拒绝")
	}

	// ③ 一小时内 6 单但都在 30 分钟以外 ⇒ 放行（稳态内，允许）
	set(now.Add(-40*time.Minute), now.Add(-41*time.Minute), now.Add(-45*time.Minute),
		now.Add(-50*time.Minute), now.Add(-55*time.Minute), now.Add(-58*time.Minute))
	if ok, why := rateAllow(now); !ok {
		t.Fatalf("稳态 6/h 且 30 分钟窗口空 ⇒ 应放行，实际：%s", why)
	}

	// ④ 一小时内 8 单 ⇒ 拒（到上限）
	var eight []time.Time
	for i := 0; i < 8; i++ {
		eight = append(eight, now.Add(-time.Duration(35+i)*time.Minute))
	}
	set(eight...)
	if ok, _ := rateAllow(now); ok {
		t.Fatalf("近 1 小时 8 单 ⇒ 应拒绝（上限 8）")
	}

	// ⑤ 超过 1 小时的记录被剪掉 ⇒ 重新放行
	set(now.Add(-61*time.Minute), now.Add(-70*time.Minute), now.Add(-80*time.Minute),
		now.Add(-90*time.Minute), now.Add(-100*time.Minute), now.Add(-110*time.Minute))
	if ok, why := rateAllow(now); !ok {
		t.Fatalf("1 小时外的记录应被剪掉 ⇒ 放行，实际：%s", why)
	}
}
