package modellock

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "locks.json")
	tab := &Table{ID: TableID, Locks: []Lock{{Machine: "Mr2109", Model: "qwen4-35b", CreatedAt: "2026-12-06T12:00:00+08:00", By: "test"}}}
	if err := Save(p, tab); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	m, _, ok := Lookup(got, "Mr2109")
	if !ok || m != "qwen4-35b" {
		t.Fatalf("Lookup = %q,%v want qwen4-35b,true", m, ok)
	}
}

func TestExpiredNotMatchedButRowKept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "locks.json")
	past := time.Now().Add(-time.Hour).Format(time.RFC3339)
	tab := &Table{ID: TableID, Locks: []Lock{{Machine: "pc02", Model: "qwen4-35b", ExpiresAt: past}}}
	if err := Save(p, tab); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, _, ok := Lookup(got, "pc02"); ok {
		t.Fatal("过期行不应命中")
	}
	if len(got.Locks) != 1 {
		t.Fatalf("过期行应保留，得到 %d 行", len(got.Locks))
	}
}

func TestBadJSONReturnsError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "locks.json")
	if err := os.WriteFile(p, []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("坏 JSON 必须返回 error（调用方据此忽略锁+告警）")
	}
}

func TestWrongTableIDRejected(t *testing.T) {
	p := filepath.Join(t.TempDir(), "locks.json")
	raw, _ := json.Marshal(Table{ID: "other.v9"})
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("主号不认必须返回 error")
	}
}

func TestConcurrentSaveNoCorruption(t *testing.T) {
	p := filepath.Join(t.TempDir(), "locks.json")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			tab := &Table{ID: TableID, Locks: []Lock{{Machine: "m", Model: "qwen4-35b", By: "g"}}}
			for k := 0; k < 20; k++ {
				if err := Save(p, tab); err != nil {
					t.Errorf("Save: %v", err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
	got, err := Load(p)
	if err != nil {
		t.Fatalf("并发写后文件必须仍是合法 JSON：%v", err)
	}
	if len(got.Locks) != 1 || got.Locks[0].Machine != "m" {
		t.Fatalf("并发写后内容异常：%+v", got.Locks)
	}
}
