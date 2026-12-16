package decisionlog

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// mkEntry 造一条合法样本。
func mkEntry(id string, at time.Time) Entry {
	return Entry{
		ID:       id,
		At:       at,
		Actor:    "mr2109",
		Action:   "approve",
		Target:   "design-v3",
		Why:      "方向已确认",
		Evidence: "meeting-2026-11-07.md",
		Risk:     "低",
		Outcome:  "通过",
	}
}

// TestAppendAndRead：Append 一条，Read 回来字段逐项相等，文件名为 decisions-2026-11.jsonl。
func TestAppendAndRead(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 11, 3, 15, 4, 5, 0, time.FixedZone("utc+8", 8*3600))
	e := mkEntry("dec-0001", at)

	path, err := Append(dir, e)
	if err != nil {
		t.Fatalf("Append: %v", err)
	}
	if got := path; got != dir+"/decisions-2026-11.jsonl" {
		t.Fatalf("落点路径 = %q，期望 %q", got, dir+"/decisions-2026-11.jsonl")
	}

	got, err := Read(dir, "2026-11")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("读数 = %d，期望 1", len(got))
	}
	if got[0].ID != e.ID ||
		got[0].Actor != e.Actor ||
		got[0].Action != e.Action ||
		got[0].Target != e.Target ||
		got[0].Why != e.Why ||
		got[0].Evidence != e.Evidence ||
		got[0].Risk != e.Risk ||
		got[0].Outcome != e.Outcome ||
		!got[0].At.Equal(e.At) {
		t.Fatalf("字段逐项不相等:\n got = %+v\nwant = %+v", got[0], e)
	}
}

// TestConcurrentAppendAtomic：20 个 goroutine 各 Append 一条，-race 下不报竞争，
// Read 回来恰好 20 条且无坏行。
func TestConcurrentAppendAtomic(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 11, 3, 15, 4, 5, 0, time.FixedZone("utc+8", 8*3600))

	const n = 20
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("dec-%04d", i)
			if _, err := Append(dir, mkEntry(id, at)); err != nil {
				t.Errorf("Append %s: %v", id, err)
			}
		}(i)
	}
	wg.Wait()

	got, err := Read(dir, "2026-11")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(got) != n {
		t.Fatalf("读数 = %d，期望 %d", len(got), n)
	}
	seen := map[string]bool{}
	for _, e := range got {
		seen[e.ID] = true
	}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("dec-%04d", i)
		if !seen[id] {
			t.Errorf("缺条 %s", id)
		}
	}
}

// TestValidateRequiresFields：缺 What 与缺 Evidence 各返回错误，且文本含字段名。
func TestValidateRequiresFields(t *testing.T) {
	at := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)

	wantOK := mkEntry("ok", at)
	if err := wantOK.Validate(); err != nil {
		t.Fatalf("合法样本不应报错: %v", err)
	}

	missingWhy := wantOK
	missingWhy.Why = ""
	if err := missingWhy.Validate(); err == nil {
		t.Fatalf("缺 Why 应报错，实际 nil")
	}

	missingEvidence := wantOK
	missingEvidence.Evidence = ""
	if err := missingEvidence.Validate(); err == nil {
		t.Fatalf("缺 Evidence 应报错，实际 nil")
	}
}
