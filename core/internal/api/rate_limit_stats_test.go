package api

import (
	"testing"
	"time"
)

func TestRateStats(t *testing.T) {
	rateResetForTest()
	defer rateResetForTest()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	// 直接设置 rateStarts（按时间顺序），绕过 rateNote 的即时剪枝。
	rateMu.Lock()
	rateStarts = []time.Time{
		now.Add(-90 * time.Minute), // > 1 小时外，应被剪掉
		now.Add(-45 * time.Minute), // 1h 内、30min 外
		now.Add(-20 * time.Minute), // 30min 内
		now.Add(-5 * time.Minute),  // 30min 内
	}
	rateMu.Unlock()

	c1h, c30 := rateStats(now)

	// 剪枝后：-90min 记录被移除，剩 3 条（-45, -20, -5）。
	if c1h != 3 {
		t.Errorf("c1h = %d, want 3（1 小时外的记录应被剪掉）", c1h)
	}
	// 30 分钟窗口：-20min 和 -5min 在窗口内 ⇒ 2。
	if c30 != 2 {
		t.Errorf("c30 = %d, want 2（30 分钟窗口内应有 2 条）", c30)
	}
}
