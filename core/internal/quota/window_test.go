package quota

import (
	"testing"
	"time"
)

// 固定 +8 时区：窗口必须按**本地**切，不是 UTC（评审 C10/D3）。
func cst() *time.Location { return time.FixedZone("CST", 8*3600) }

func TestWindowDailyLocalMidnight(t *testing.T) {
	loc := cst()
	now := time.Date(2026, 12, 9, 15, 30, 0, 0, loc)
	s, e, err := WindowStart(now, WindowDaily, loc)
	if err != nil {
		t.Fatal(err)
	}
	wantS := time.Date(2026, 12, 9, 0, 0, 0, 0, loc).Unix()
	wantE := time.Date(2026, 12, 10, 0, 0, 0, 0, loc).Unix()
	if s != wantS || e != wantE {
		t.Fatalf("daily 起点/终点错：got (%d,%d) want (%d,%d)", s, e, wantS, wantE)
	}
}

func TestWindowWeeklyStartsMonday(t *testing.T) {
	loc := cst()
	// 2026-12-09 是周三 ⇒ 本周一 = 12-07
	now := time.Date(2026, 12, 9, 15, 30, 0, 0, loc)
	s, e, err := WindowStart(now, WindowWeekly, loc)
	if err != nil {
		t.Fatal(err)
	}
	wantS := time.Date(2026, 12, 7, 0, 0, 0, 0, loc).Unix()
	wantE := time.Date(2026, 12, 14, 0, 0, 0, 0, loc).Unix()
	if s != wantS || e != wantE {
		t.Fatalf("weekly 起点/终点错：got (%d,%d) want (%d,%d)", s, e, wantS, wantE)
	}
}

func TestWindowMonthlyCrossYear(t *testing.T) {
	loc := cst()
	now := time.Date(2026, 12, 31, 23, 59, 59, 0, loc)
	s, e, err := WindowStart(now, WindowMonthly, loc)
	if err != nil {
		t.Fatal(err)
	}
	wantS := time.Date(2026, 12, 1, 0, 0, 0, 0, loc).Unix()
	wantE := time.Date(2027, 1, 1, 0, 0, 0, 0, loc).Unix()
	if s != wantS || e != wantE {
		t.Fatalf("monthly 跨年错：got (%d,%d) want (%d,%d)", s, e, wantS, wantE)
	}
}

func TestParseWindowStrict(t *testing.T) {
	if _, err := ParseWindow("yearly"); err == nil {
		t.Fatal("yearly 应报错，却 nil")
	}
	w, err := ParseWindow("monthly")
	if err != nil || w != WindowMonthly {
		t.Fatalf("monthly 应解析成功：w=%q err=%v", w, err)
	}
}
