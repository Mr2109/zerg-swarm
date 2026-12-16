package codeopt

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// R1 审阅 #1（P0）：两路同时 AcquireLock 只能有一路成功。
func TestAcquireLockNoDoubleHold(t *testing.T) {
	dir := t.TempDir()
	const N = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, ok, err := AcquireLock(dir)
			if err != nil {
				return
			}
			if ok && l != nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("并发抢锁应只有 1 路成功，实际 %d 路（双持 = P0）", wins)
	}
}

// R1 审阅 #3：心跳为空 + pid 死 ⇒ 必须可接管（否则永久锁死）。
func TestTakeoverEmptyHeartbeat(t *testing.T) {
	dir := t.TempDir()
	dead := 999999 // 几乎必不存在的 pid
	body := `{"unit_key":"k","pid":999999,"started_at":"","heartbeat_at":""}`
	if err := os.WriteFile(filepath.Join(dir, "lock.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	l, ok, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || l == nil {
		t.Fatalf("空心跳 + 死 pid 应可接管（pid=%d）", dead)
	}
}

// R1 审阅 #5：Watermark 取 TS 最晚的 done 件，且与插入顺序无关。
func TestWatermarkDeterministic(t *testing.T) {
	dir := t.TempDir()
	p, err := OpenProgress(dir)
	if err != nil {
		t.Fatal(err)
	}
	steps := []struct{ path, st string }{
		{"a.go", string(StateScanning)},
		{"a.go", string(StatePatched)}, {"a.go", string(StatePooled)}, {"a.go", string(StateDone)},
	}
	for _, s := range steps {
		if err := p.SetState("ka", s.path, UnitState(s.st), ""); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	// b.go 走完整链，结束更晚
	for _, st := range []UnitState{StateScanning, StatePatched, StatePooled, StateDone} {
		if err := p.SetState("kb", "b.go", st, ""); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	if got := p.Watermark(); got != "b.go" {
		t.Fatalf("Watermark 应取最晚 done 的 b.go，得 %q", got)
	}
}
