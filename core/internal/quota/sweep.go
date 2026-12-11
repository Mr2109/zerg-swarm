package quota

import "database/sql"

// SweepExpiredHolds 删掉 expires_at <= now 的 hold 行，返回删除行数。
// 用途：进程被 kill -9 后，未 Settle 的预占会永久占着窗口额度 ⇒ 启动时扫一遍释放。
func (s *Store) SweepExpiredHolds(now int64) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	res, err := tx.Exec(`DELETE FROM hold WHERE expires_at <= ?`, now)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// SweepAndReport 同 SweepExpiredHolds，但把「被释放的预占总量」也算出来返回：
//
//	freed, err := SweepAndReport(now) —— freed = 被删掉的 hold.estimate 之和（不是行数）
func (s *Store) SweepAndReport(now int64) (freed int64, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var sum sql.NullInt64
	err = tx.QueryRow(`SELECT SUM(estimate) FROM hold WHERE expires_at <= ?`, now).Scan(&sum)
	if err != nil {
		return 0, err
	}
	if sum.Valid {
		freed = sum.Int64
	}

	if _, err = tx.Exec(`DELETE FROM hold WHERE expires_at <= ?`, now); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return freed, nil
}
