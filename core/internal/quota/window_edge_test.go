package quota

import (
	"testing"
	"time"
)

func TestWindowStartEdgeCases(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)

	// 1. 周日归属上一周
	t.Run("sunday_belongs_to_previous_week", func(t *testing.T) {
		ts := time.Date(2026, 12, 13, 12, 0, 0, 0, cst)
		start, end, err := WindowStart(ts, WindowWeekly, cst)
		if err != nil {
			t.Fatal(err)
		}
		wantStart := time.Date(2026, 12, 7, 0, 0, 0, 0, cst).Unix()
		wantEnd := time.Date(2026, 12, 14, 0, 0, 0, 0, cst).Unix()
		if start != wantStart {
			t.Errorf("start: got %d, want %d", start, wantStart)
		}
		if end != wantEnd {
			t.Errorf("end: got %d, want %d", end, wantEnd)
		}
	})

	// 2. 闰年 2 月
	t.Run("leap_year_february", func(t *testing.T) {
		ts := time.Date(2028, 2, 29, 10, 0, 0, 0, cst)
		start, end, err := WindowStart(ts, WindowMonthly, cst)
		if err != nil {
			t.Fatal(err)
		}
		wantStart := time.Date(2028, 2, 1, 0, 0, 0, 0, cst).Unix()
		wantEnd := time.Date(2028, 3, 1, 0, 0, 0, 0, cst).Unix()
		if start != wantStart {
			t.Errorf("start: got %d, want %d", start, wantStart)
		}
		if end != wantEnd {
			t.Errorf("end: got %d, want %d", end, wantEnd)
		}
	})

	// 3. 跨年日窗
	t.Run("cross_year_daily_window", func(t *testing.T) {
		ts := time.Date(2026, 12, 31, 23, 59, 59, 0, cst)
		start, end, err := WindowStart(ts, WindowDaily, cst)
		if err != nil {
			t.Fatal(err)
		}
		wantStart := time.Date(2026, 12, 31, 0, 0, 0, 0, cst).Unix()
		wantEnd := time.Date(2027, 1, 1, 0, 0, 0, 0, cst).Unix()
		if start != wantStart {
			t.Errorf("start: got %d, want %d", start, wantStart)
		}
		if end != wantEnd {
			t.Errorf("end: got %d, want %d", end, wantEnd)
		}
	})

	// 4. UTC 时区
	t.Run("utc_timezone", func(t *testing.T) {
		ts := time.Date(2026, 12, 9, 15, 30, 0, 0, time.UTC)
		start, _, err := WindowStart(ts, WindowDaily, time.UTC)
		if err != nil {
			t.Fatal(err)
		}
		wantStart := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC).Unix()
		if start != wantStart {
			t.Errorf("start: got %d, want %d", start, wantStart)
		}
	})
}
