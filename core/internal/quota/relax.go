package quota

import (
	"database/sql"
	"time"
)

const defaultTTL int64 = 3600

// AddRelax 加一条临时放宽（同 model+window 覆盖旧的）
func (s *Store) AddRelax(model, window string, limit int64, ttlSeconds int64, reason, by string) error {
	if ttlSeconds <= 0 {
		ttlSeconds = defaultTTL
	}
	now := time.Now().Unix()
	expiresAt := now + ttlSeconds

	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS relax(
		model TEXT, window TEXT, limit_ INTEGER, expires_at INTEGER, reason TEXT, by_ TEXT,
		PRIMARY KEY(model, window))`)
	if err != nil {
		return err
	}

	_, err = s.db.Exec(`INSERT OR REPLACE INTO relax(model, window, limit_, expires_at, reason, by_) VALUES(?,?,?,?,?,?)`,
		model, window, limit, expiresAt, reason, by)
	return err
}

// ActiveRelax 取当前生效的放宽上限；没有/已过期 ⇒ ok=false
func (s *Store) ActiveRelax(model, window string, now int64) (limit int64, ok bool, err error) {
	_, err = s.db.Exec(`CREATE TABLE IF NOT EXISTS relax(
		model TEXT, window TEXT, limit_ INTEGER, expires_at INTEGER, reason TEXT, by_,
		PRIMARY KEY(model, window))`)
	if err != nil {
		return 0, false, err
	}

	var l int64
	err = s.db.QueryRow(`SELECT limit_ FROM relax WHERE model=? AND window=? AND expires_at > ?`,
		model, window, now).Scan(&l)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return l, true, nil
}
