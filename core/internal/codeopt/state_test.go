package codeopt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStateTransitionValid(t *testing.T) {
	dir := t.TempDir()
	p, err := OpenProgress(dir)
	if err != nil {
		t.Fatal(err)
	}

	key := UnitKey("a.go", "abc12345678901234567890")

	// pending -> scanning
	if err := p.SetState(key, "a.go", StateScanning, ""); err != nil {
		t.Fatal(err)
	}

	// scanning -> patched
	if err := p.SetState(key, "a.go", StatePatched, ""); err != nil {
		t.Fatal(err)
	}

	// patched -> pooled
	if err := p.SetState(key, "a.go", StatePooled, ""); err != nil {
		t.Fatal(err)
	}

	// pooled -> done
	if err := p.SetState(key, "a.go", StateDone, ""); err != nil {
		t.Fatal(err)
	}
}

func TestStateTransitionInvalid(t *testing.T) {
	dir := t.TempDir()
	p, err := OpenProgress(dir)
	if err != nil {
		t.Fatal(err)
	}

	key := UnitKey("b.go", "deadbeef")

	// pending -> done (illegal direct jump)
	err = p.SetState(key, "b.go", StateDone, "")
	if err == nil {
		t.Fatal("expected error for pending->done")
	}
	// R5#2：只判「有错」不够 —— IO 故障也会非 nil。必须断言是**状态机拒绝**。
	if !strings.Contains(err.Error(), "invalid transition") {
		t.Fatalf("pending->done 应报 invalid transition，实得：%v", err)
	}

	// pending -> patched (illegal)
	err = p.SetState(key, "b.go", StatePatched, "")
	if err == nil {
		t.Fatal("expected error for pending->patched")
	}
	if !strings.Contains(err.Error(), "invalid transition") {
		t.Fatalf("pending->patched 应报 invalid transition，实得：%v", err)
	}

	// scanning -> done (illegal)
	if err := p.SetState(key, "b.go", StateScanning, ""); err != nil {
		t.Fatal(err)
	}
	err = p.SetState(key, "b.go", StateDone, "")
	if err == nil {
		t.Fatal("expected error for scanning->done")
	}
	if !strings.Contains(err.Error(), "invalid transition") {
		t.Fatalf("scanning->done 应报 invalid transition，实得：%v", err)
	}
}

func TestUnitKeyIdempotent(t *testing.T) {
	key1 := UnitKey("x.go", "aaaa11112222333344445555")
	key2 := UnitKey("x.go", "bbbb11112222333344445555")
	if key1 == key2 {
		t.Fatal("same path different sha must produce different keys")
	}

	key3 := UnitKey("x.go", "aaaa11112222333344445555")
	if key1 != key3 {
		t.Fatal("same path same sha must produce same key")
	}

	// Verify format: path + "@" + sha[:16]
	expected := "x.go@aaaa111122223333"
	if key1 != expected {
		t.Fatalf("got %s, want %s", key1, expected)
	}
}

func TestProgressJSONLReopen(t *testing.T) {
	dir := t.TempDir()
	p, err := OpenProgress(dir)
	if err != nil {
		t.Fatal(err)
	}

	key := UnitKey("c.go", "cafe")
	if err := p.SetState(key, "c.go", StateScanning, ""); err != nil {
		t.Fatal(err)
	}

	// Reopen and verify data persisted.
	p2, err := OpenProgress(dir)
	if err != nil {
		t.Fatal(err)
	}
	row, ok := p2.Get(key)
	if !ok {
		t.Fatal("key not found after reopen")
	}
	if row.State != StateScanning {
		t.Fatalf("state mismatch: got %s", row.State)
	}
}

func TestProgressCorruptLine(t *testing.T) {
	dir := t.TempDir()

	// Write a corrupt line manually.
	fpath := filepath.Join(dir, "progress.jsonl")
	content := "not valid json\n" + "{\"unit_key\":\"k1\",\"path\":\"a.go\",\"state\":\"scanning\",\"ts\":\"2026-01-01T00:00:00Z\"}\n"
	if err := os.WriteFile(fpath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	p, err := OpenProgress(dir)
	if err != nil {
		t.Fatal(err)
	}

	if p.CorruptCount() != 1 {
		t.Fatalf("corrupt count = %d, want 1", p.CorruptCount())
	}

	row, ok := p.Get("k1")
	if !ok {
		t.Fatal("valid row not found")
	}
	if row.State != StateScanning {
		t.Fatalf("state = %s, want scanning", row.State)
	}
}

func TestCountByState(t *testing.T) {
	dir := t.TempDir()
	p, err := OpenProgress(dir)
	if err != nil {
		t.Fatal(err)
	}

	k1 := UnitKey("a.go", "aaa")
	k2 := UnitKey("b.go", "bbb")

	// R5#1：原来四个返回值全丢 —— SetState 静默失败也会让下面的计数碰巧通过。
	for _, c := range []struct {
		key  string
		path string
		st   UnitState
		err  string
	}{
		{k1, "a.go", StateScanning, ""},
		{k1, "a.go", StatePatched, ""},
		{k2, "b.go", StateScanning, ""},
		{k2, "b.go", StateFailed, "err"},
	} {
		if err := p.SetState(c.key, c.path, c.st, c.err); err != nil {
			t.Fatalf("SetState(%s→%s): %v", c.key, c.st, err)
		}
	}

	m := p.CountByState()
	if m[StatePatched] != 1 {
		t.Fatalf("patched count = %d, want 1", m[StatePatched])
	}
	if m[StateFailed] != 1 {
		t.Fatalf("failed count = %d, want 1", m[StateFailed])
	}
}

func TestWatermark(t *testing.T) {
	dir := t.TempDir()
	p, err := OpenProgress(dir)
	if err != nil {
		t.Fatal(err)
	}

	k := UnitKey("w.go", "sha")
	p.SetState(k, "w.go", StateScanning, "")
	p.SetState(k, "w.go", StatePatched, "")
	p.SetState(k, "w.go", StatePooled, "")
	p.SetState(k, "w.go", StateDone, "")

	if p.Watermark() != "w.go" {
		t.Fatalf("watermark = %s, want w.go", p.Watermark())
	}
}
