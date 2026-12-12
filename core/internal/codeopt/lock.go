package codeopt

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Lock represents a single-unit lock persisted as lock.json.
type Lock struct {
	UnitKey     string `json:"unit_key"`
	PID         int    `json:"pid"`
	StartedAt   string `json:"started_at"`
	HeartbeatAt string `json:"heartbeat_at"`
	dir         string
}

// 死锁接管窗口：进程被硬杀（kill -9）时锁文件留在盘上，别的进程要等这么久才许接管。
//
// ★ 2026-12-11（GAP-20261211-12 ③ · W02 核查）：180s → 60s。正常退出已由 scan.go:93
//
//	`defer lock.Release()` 主动删锁，本常量只影响「被硬杀」这一种情形；180s 让扫描器
//	被一次 kill 卡死三分钟（每 tick 静默 skip），与心跳周期 60s 同量级更合理。
const heartbeatTimeout = 60 * time.Second

// AcquireLock attempts to acquire the lock in dir.
// Returns (lock, true, nil) on success.
// Returns (nil, false, nil) if another live PID holds the lock (writes skipped_busy row).
// Returns (nil, false, error) on I/O failure.
func AcquireLock(dir string) (*Lock, bool, error) {
	// P0（R1 审阅 #1）：原来「读 lock.json → 判 pid → 写 lock.json」不是原子操作，
	// 两个进程可同时通过判断 ⇒ 双持锁。这里用 .lockguard 上的 flock 把整段包成临界区：
	// 同机同内核的进程会串行进入（跨用户也生效，因为锁的是文件而不是 pid）。
	guard, err := os.OpenFile(filepath.Join(dir, ".lockguard"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(guard.Fd()), syscall.LOCK_EX); err != nil {
		guard.Close()
		return nil, false, err
	}
	defer func() {
		syscall.Flock(int(guard.Fd()), syscall.LOCK_UN)
		guard.Close()
	}()

	lockPath := filepath.Join(dir, "lock.json")

	// Try to read existing lock.
	data, rerr := os.ReadFile(lockPath)
	if rerr == nil && len(data) > 0 {
		var existing Lock
		if err := json.Unmarshal(data, &existing); err == nil {
			if isPIDAlive(existing.PID) {
				appendSkippedBusy(dir, existing.UnitKey)
				return nil, false, nil
			}
			// PID dead —— 需心跳也过期（≥180s）才允许接管（照稿 §5.3）。
			hb, perr := parseTS(existing.HeartbeatAt)
			if perr != nil || time.Since(hb) <= heartbeatTimeout {
				return nil, false, nil // 死进程但心跳还新：按稿不抢，下一 tick 再看
			}
		}
	}

	// Create new lock.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	newLock := &Lock{
		UnitKey:     "",
		PID:         os.Getpid(),
		StartedAt:   now,
		HeartbeatAt: now,
		dir:         dir,
	}

	if err := writeLock(lockPath, newLock); err != nil {
		return nil, false, err
	}
	return newLock, true, nil
}

// Heartbeat updates the heartbeat timestamp.
func (l *Lock) Heartbeat() error {
	l.HeartbeatAt = time.Now().UTC().Format(time.RFC3339Nano)
	lockPath := filepath.Join(l.dir, "lock.json")
	return writeLock(lockPath, l)
}

// Release removes the lock file.
func (l *Lock) Release() error {
	lockPath := filepath.Join(l.dir, "lock.json")
	return os.Remove(lockPath)
}

// parseTS 解析时间戳：优先纳秒精度，退回秒精度（老件兼容）。
func parseTS(v string) (time.Time, error) {
	// R1 审阅 #3：空串/坏格式不能变成「永不接管」——
	// 返回零值时间让上层按「心跳早于任何时刻」处理（可接管）。
	if strings.TrimSpace(v) == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, v)
}

// isPIDAlive checks if a process with the given PID is alive.
func isPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	// R1 审阅 #2：EPERM = 进程存在但无机权（跨用户）⇒ 必须判「活」，
	// 否则别的用户的锁会被我们当成残留抢走。
	return errors.Is(err, syscall.EPERM)
}

func writeLock(path string, l *Lock) error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func appendSkippedBusy(dir, unitKey string) {
	fpath := filepath.Join(dir, "progress.jsonl")
	f, err := os.OpenFile(fpath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()

	row := ProgressRow{
		UnitKey: unitKey,
		State:   StateSkipped,
		Err:     "skipped_busy",
		TS:      time.Now().UTC().Format(time.RFC3339Nano),
	}
	line, _ := json.Marshal(row)
	f.Write(append(line, '\n'))
}
