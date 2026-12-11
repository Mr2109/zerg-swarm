package quota

import (
	"fmt"
	"time"
)

// PurgeBefore 删掉 window_start < cutoff 的 usage 与 hold 行，返回删除行数（两个表合计）
func (s *Store) PurgeBefore(cutoff int64) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	resU, err := tx.Exec(`DELETE FROM usage WHERE window_start < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	nU, err := resU.RowsAffected()
	if err != nil {
		return 0, err
	}

	resH, err := tx.Exec(`DELETE FROM hold WHERE window_start < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	nH, err := resH.RowsAffected()
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return nU + nH, nil
}

// PurgeKeepWindows 按「保留最近 n 个窗口」算 cutoff 并调 PurgeBefore
// 这里只做「删 usage/hold」，不碰 relax 表
func (s *Store) PurgeKeepWindows(now int64, n int, w Window, loc *time.Location) (int64, error) {
	if n <= 0 {
		n = 12
	}
	cutoff, err := keepCutoff(now, n, w, loc)
	if err != nil {
		return 0, err
	}
	return s.PurgeBefore(cutoff)
}

// keepCutoff 用同包 WindowStart 算当前窗起点，往前推 n 个窗口作为 cutoff；
// WindowStart 不可用时退化为 now - n*窗口秒数。
func keepCutoff(now int64, n int, w Window, loc *time.Location) (int64, error) {
	sec, err := windowSeconds(w)
	if err != nil {
		return 0, err
	}
	if start, _, werr := WindowStart(time.Unix(now, 0), w, loc); werr == nil {
		return start - int64(n)*sec, nil
	}
	return now - int64(n)*sec, nil
}

func windowSeconds(w Window) (int64, error) {
	switch w {
	case WindowDaily:
		return 86400, nil
	case WindowWeekly:
		return 604800, nil
	case WindowMonthly:
		return 2592000, nil
	default:
		return 0, fmt.Errorf("未知窗口 %q", w)
	}
}
