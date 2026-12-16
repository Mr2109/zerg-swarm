package codeopt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLockAcquireFresh(t *testing.T) {
	dir := t.TempDir()
	l, ok, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected lock acquired on fresh dir")
	}
	if l.PID != os.Getpid() {
		t.Fatalf("pid mismatch: got %d want %d", l.PID, os.Getpid())
	}
	// Lock file exists.
	lockPath := filepath.Join(dir, "lock.json")
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatal("lock.json not created")
	}
}

func TestLockAcquireBusy(t *testing.T) {
	dir := t.TempDir()

	// Write a lock with our own PID (alive).
	now := time.Now().UTC().Format(time.RFC3339)
	existing := Lock{
		UnitKey:     "u1",
		PID:         os.Getpid(),
		StartedAt:   now,
		HeartbeatAt: now,
	}
	data, _ := json.Marshal(existing)
	lockPath := filepath.Join(dir, "lock.json")
	if err := os.WriteFile(lockPath, data, 0644); err != nil {
		t.Fatal(err)
	}

	_, ok, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("expected busy (false) when live PID holds lock")
	}

	// Verify skipped_busy row was appended.
	progPath := filepath.Join(dir, "progress.jsonl")
	content, err := os.ReadFile(progPath)
	if err != nil {
		t.Fatal("progress.jsonl not written")
	}
	var row ProgressRow
	if err := json.Unmarshal(content, &row); err != nil {
		t.Fatalf("cannot parse progress row: %v", err)
	}
	if row.Err != "skipped_busy" {
		t.Fatalf("expected skipped_busy, got %s", row.Err)
	}
}

func TestLockTakeoverDeadPID(t *testing.T) {
	dir := t.TempDir()

	// Write a lock with a dead PID and expired heartbeat.
	deadPID := 999999999
	oldHB := time.Now().UTC().Add(-200 * time.Second).Format(time.RFC3339)
	existing := Lock{
		UnitKey:     "u2",
		PID:         deadPID,
		StartedAt:   oldHB,
		HeartbeatAt: oldHB,
	}
	data, _ := json.Marshal(existing)
	lockPath := filepath.Join(dir, "lock.json")
	if err := os.WriteFile(lockPath, data, 0644); err != nil {
		t.Fatal(err)
	}

	l, ok, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected takeover when heartbeat expired and pid dead")
	}
	if l.PID != os.Getpid() {
		t.Fatalf("pid mismatch: got %d want %d", l.PID, os.Getpid())
	}
}

func TestLockHeartbeat(t *testing.T) {
	dir := t.TempDir()
	l, ok, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected lock acquired")
	}

	// Heartbeat should update the file.
	time.Sleep(1 * time.Millisecond)
	if err := l.Heartbeat(); err != nil {
		t.Fatal(err)
	}

	lockPath := filepath.Join(dir, "lock.json")
	data, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	var stored Lock
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.HeartbeatAt == l.StartedAt {
		t.Fatal("heartbeat did not update timestamp")
	}
}

func TestLockRelease(t *testing.T) {
	dir := t.TempDir()
	l, ok, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected lock acquired")
	}

	lockPath := filepath.Join(dir, "lock.json")
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatal("lock.json should be removed after Release")
	}
}
