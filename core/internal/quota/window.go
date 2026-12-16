package quota

import (
	"fmt"
	"time"
)

// Window —— 额度窗口。只认三种，别的一律报错（fail-closed）。
type Window string

const (
	WindowDaily   Window = "daily"
	WindowWeekly  Window = "weekly"
	WindowMonthly Window = "monthly"
)

// ParseWindow 严格解析窗口名（写错必须拒，不许静默回落）。
func ParseWindow(s string) (Window, error) {
	switch Window(s) {
	case WindowDaily, WindowWeekly, WindowMonthly:
		return Window(s), nil
	}
	return "", fmt.Errorf("未知窗口 %q（只认 daily / weekly / monthly）", s)
}

// WindowStart 返回窗口起点与**终点（不含）**，单位 unix 秒。
//
// 口径（设计 v0.2 §3）：一律先把 t 转到 loc 再切边界；默认**本地时区**（不是 UTC）——
// UTC 0 点 = 本地 8 点重置，与「天」的直觉错位（四路评审 C10/D3 一致要求）。
//
//	daily   = 当日 00:00 → 次日 00:00
//	weekly  = 本周一 00:00 → 下周一 00:00（ISO 周，周日算上一周）
//	monthly = 当月 1 日 00:00 → 次月 1 日 00:00
func WindowStart(t time.Time, w Window, loc *time.Location) (start int64, end int64, err error) {
	if loc == nil {
		loc = time.Local
	}
	lt := t.In(loc)
	y, m, d := lt.Date()
	var s, e time.Time
	switch w {
	case WindowDaily:
		s = time.Date(y, m, d, 0, 0, 0, 0, loc)
		e = s.AddDate(0, 0, 1)
	case WindowWeekly:
		s = time.Date(y, m, d, 0, 0, 0, 0, loc)
		// Go 里 Sunday=0 ⇒ 换算成「距本周一几天」
		off := (int(s.Weekday()) + 6) % 7
		s = s.AddDate(0, 0, -off)
		e = s.AddDate(0, 0, 7)
	case WindowMonthly:
		s = time.Date(y, m, 1, 0, 0, 0, 0, loc)
		e = s.AddDate(0, 1, 0)
	default:
		return 0, 0, fmt.Errorf("未知窗口 %q", w)
	}
	return s.Unix(), e.Unix(), nil
}
