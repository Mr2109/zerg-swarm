package quota

import (
	"database/sql"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS usage(
  call_id TEXT PRIMARY KEY, model TEXT, machine TEXT, tier TEXT,
  window_start INTEGER, tokens INTEGER, task_id TEXT, session_id TEXT, kind TEXT);`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS hold(
  call_id TEXT PRIMARY KEY, owner_pid TEXT, owner_session TEXT, tier TEXT,
  window_start INTEGER, estimate INTEGER, expires_at INTEGER);`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_usage_tier_win ON usage(tier, window_start);`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS idx_hold_tier_win   ON hold(tier, window_start);`); err != nil {
		db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Used(tier string, windowStart int64) (int64, error) {
	var usageSum int64
	err := s.db.QueryRow(`SELECT COALESCE(SUM(tokens),0) FROM usage WHERE tier=? AND window_start=?`, tier, windowStart).Scan(&usageSum)
	if err != nil {
		return 0, err
	}

	now := time.Now().Unix()
	var holdSum int64
	err = s.db.QueryRow(`SELECT COALESCE(SUM(estimate),0) FROM hold WHERE tier=? AND window_start=? AND expires_at > ?`, tier, windowStart, now).Scan(&holdSum)
	if err != nil {
		return 0, err
	}

	return usageSum + holdSum, nil
}

func (s *Store) InsertHold(callID, ownerPID, ownerSession, tier string, windowStart, estimate, expiresAt int64) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO hold(call_id, owner_pid, owner_session, tier, window_start, estimate, expires_at) VALUES(?,?,?,?,?,?,?)`,
		callID, ownerPID, ownerSession, tier, windowStart, estimate, expiresAt)
	return err
}

func (s *Store) ReleaseHold(callID string) error {
	_, err := s.db.Exec(`DELETE FROM hold WHERE call_id=?`, callID)
	return err
}

func (s *Store) Settle(callID, model, machine, tier string, windowStart, actual int64, taskID, sessionID string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`DELETE FROM hold WHERE call_id=?`, callID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(`INSERT OR IGNORE INTO usage(call_id, model, machine, tier, window_start, tokens, task_id, session_id, kind) VALUES(?,?,?,?,?,?,?,?,?)`,
		callID, model, machine, tier, windowStart, actual, taskID, sessionID, "actual")
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Store) Reconcile(tier string, windowStart, memoryCount int64) (int64, error) {
	used, err := s.Used(tier, windowStart)
	if err != nil {
		return 0, err
	}
	return memoryCount - used, nil
}
