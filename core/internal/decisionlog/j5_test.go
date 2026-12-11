package decisionlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAtomicWriteAllLedgers(t *testing.T) {
	dir := t.TempDir()

	e1 := Entry{
		ID: "d1", At: time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC),
		Actor: "actor-1", Action: "run", Target: "svc", Why: "why-1", Evidence: "e1", Risk: "low", Outcome: "ok",
	}
	e2 := Entry{
		ID: "d2", At: time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC),
		Actor: "actor-2", Action: "run", Target: "db", Why: "why-2", Evidence: "e2", Risk: "high", Outcome: "ok",
	}

	// 1. 正常件：Append 两条 ⇒ 文件存在，Read 回来 2 条且字段一致。
	if _, err := Append(dir, e1); err != nil {
		t.Fatalf("Append e1: %v", err)
	}
	if _, err := Append(dir, e2); err != nil {
		t.Fatalf("Append e2: %v", err)
	}

	entries, err := Read(dir, "2026-11")
	if err != nil {
		t.Fatalf("Read normal: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("Read normal: want 2 entries, got %d", len(entries))
	}
	if entries[0] != e1 {
		t.Errorf("Read normal: entry[0] mismatch:\n got %+v\nwant %+v", entries[0], e1)
	}
	if entries[1] != e2 {
		t.Errorf("Read normal: entry[1] mismatch:\n got %+v\nwant %+v", entries[1], e2)
	}
	if _, err := os.Stat(filepath.Join(dir, "decisions-2026-11.jsonl")); err != nil {
		t.Errorf("normal ledger file missing: %v", err)
	}

	// 2. 半写件必须拒读：末尾追加半截内容（无右括号、无换行）⇒ Read 报错且含行号。
	halfDir := t.TempDir()
	if _, err := Append(halfDir, e1); err != nil {
		t.Fatalf("Append e1 (half): %v", err)
	}
	if _, err := Append(halfDir, e2); err != nil {
		t.Fatalf("Append e2 (half): %v", err)
	}
	halfPath := filepath.Join(halfDir, "decisions-2026-11.jsonl")
	f, err := os.OpenFile(halfPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open half ledger: %v", err)
	}
	if _, err := f.WriteString(`{"id":"x-half","at":"2026-11`); err != nil {
		t.Fatalf("write half: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close half: %v", err)
	}
	_, err = Read(halfDir, "2026-11")
	if err == nil {
		t.Fatalf("Read half: want non-nil error, got nil")
	}
	if !strings.Contains(err.Error(), "3") {
		t.Errorf("Read half: error should mention line 3, got %q", err.Error())
	}

	// 3. 坏行不许被静默跳过：中间一行改成 not-json ⇒ Read 报错。
	badDir := t.TempDir()
	badContent := `{"id":"d1","at":"2026-11-01T10:00:00Z","actor":"actor-1","action":"run","target":"svc","why":"why-1","evidence":"e1","risk":"low","outcome":"ok"}
not-json
{"id":"d2","at":"2026-11-02T11:00:00Z","actor":"actor-2","action":"run","target":"db","why":"why-2","evidence":"e2","risk":"high","outcome":"ok"}
`
	if err := os.WriteFile(filepath.Join(badDir, "decisions-2026-11.jsonl"), []byte(badContent), 0o644); err != nil {
		t.Fatalf("write bad ledger: %v", err)
	}
	_, err = Read(badDir, "2026-11")
	if err == nil {
		t.Fatalf("Read bad: want non-nil error, got nil")
	}
	if !strings.Contains(err.Error(), "2") {
		t.Errorf("Read bad: error should mention line 2, got %q", err.Error())
	}
}
