package codeopt

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testPoolDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	return dir
}

func makeCandidate(id string, score int, createdAt string) Candidate {
	return Candidate{
		ID:         id,
		File:       "a.go",
		Symbol:     "Foo",
		PatchPath:  "/tmp/patch_" + id,
		Rollback:   Rollback{File: "a.go", SHA256: "abc", Line: 1},
		ValueScore: score,
		Status:     "pending",
		CreatedAt:  createdAt,
	}
}

func TestPoolDedup(t *testing.T) {
	dir := testPoolDir(t)
	p, err := OpenPool(dir, 10)
	if err != nil {
		t.Fatal(err)
	}

	c := makeCandidate("c1", 50, "2026-01-01T00:00:00Z")
	// Create patch file so DedupKey works.
	patchPath := c.PatchPath
	if err := os.WriteFile(patchPath, []byte("patch content"), 0644); err != nil {
		t.Fatal(err)
	}

	ok, reason, err := p.Put(c)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || reason != "" {
		t.Fatalf("first put: got ok=%v reason=%q", ok, reason)
	}

	// Second put with same DedupKey.
	ok, reason, err = p.Put(c)
	if err != nil {
		t.Fatal(err)
	}
	if ok || reason != "dup" {
		t.Fatalf("dedup: got ok=%v reason=%q, want false/dup", ok, reason)
	}
}

func TestPoolEviction(t *testing.T) {
	dir := testPoolDir(t)
	p, err := OpenPool(dir, 2)
	if err != nil {
		t.Fatal(err)
	}

	// Create patch files for dedup keys.
	for _, id := range []string{"c1", "c2", "c3"} {
		patchPath := "/tmp/patch_" + id
		if err := os.WriteFile(patchPath, []byte("patch_"+id), 0644); err != nil {
			t.Fatal(err)
		}
	}

	c1 := makeCandidate("c1", 30, "2026-01-01T00:00:00Z")
	c2 := makeCandidate("c2", 50, "2026-01-02T00:00:00Z")
	c3 := makeCandidate("c3", 40, "2026-01-03T00:00:00Z")

	// Put c1, c2 (fills cap).
	for _, c := range []Candidate{c1, c2} {
		_, _, err := p.Put(c)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Put c3 => evicts c1 (score 30, lowest).
	ok, _, err := p.Put(c3)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("c3 should be accepted")
	}

	// Pool should have 2 items: c2(50) and c3(40).
	list, err := p.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("want 2, got %d", len(list))
	}
	// c1 should be gone.
	for _, c := range list {
		if c.ID == "c1" {
			t.Fatal("c1 should have been evicted")
		}
	}

	// Check pool.log has evict line.
	logPath := filepath.Join(dir, "..", "pool.log")
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("pool.log not found: %v", err)
	}
	var entry map[string]string
	if err := json.Unmarshal(data, &entry); err != nil {
		t.Fatalf("pool.log parse: %v", err)
	}
	if entry["action"] != "evict" || entry["id"] != "c1" {
		t.Fatalf("pool.log entry: %v", entry)
	}
}

func TestPoolNext(t *testing.T) {
	dir := testPoolDir(t)
	p, err := OpenPool(dir, 10)
	if err != nil {
		t.Fatal(err)
	}

	// Create patch files.
	for _, id := range []string{"c1", "c2", "c3"} {
		patchPath := "/tmp/patch_" + id
		if err := os.WriteFile(patchPath, []byte("patch_"+id), 0644); err != nil {
			t.Fatal(err)
		}
	}

	// Same score, different created_at.
	c1 := makeCandidate("c1", 50, "2026-01-01T00:00:00Z")
	c2 := makeCandidate("c2", 50, "2026-01-02T00:00:00Z")
	c3 := makeCandidate("c3", 60, "2026-01-03T00:00:00Z")

	for _, c := range []Candidate{c1, c2, c3} {
		_, _, err := p.Put(c)
		if err != nil {
			t.Fatal(err)
		}
	}

	// Next should be c3 (score 60).
	next, ok, err := p.Next()
	if err != nil {
		t.Fatal(err)
	}
	if !ok || next.ID != "c3" {
		t.Fatalf("next: got %v, want c3", next.ID)
	}

	// Remove c3, next should be c1 (score 50, earlier created_at).
	_ = os.Remove(filepath.Join(dir, "candidates", "c3.json"))
	next, ok, err = p.Next()
	if err != nil {
		t.Fatal(err)
	}
	if !ok || next.ID != "c1" {
		t.Fatalf("next after c3 removed: got %v, want c1", next.ID)
	}
}

func TestPoolMarkApplied(t *testing.T) {
	dir := testPoolDir(t)
	p, err := OpenPool(dir, 10)
	if err != nil {
		t.Fatal(err)
	}

	c := makeCandidate("c1", 50, "2026-01-01T00:00:00Z")
	patchPath := c.PatchPath
	if err := os.WriteFile(patchPath, []byte("patch content"), 0644); err != nil {
		t.Fatal(err)
	}

	_, _, err = p.Put(c)
	if err != nil {
		t.Fatal(err)
	}

	if err := p.MarkApplied("c1", "abc123"); err != nil {
		t.Fatal(err)
	}

	// Read JSON as map to verify.
	data, err := os.ReadFile(filepath.Join(dir, "candidates", "c1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m["status"] != "applied" {
		t.Fatalf("status: got %v, want applied", m["status"])
	}
	if m["commit_sha"] != "abc123" {
		t.Fatalf("commit_sha: got %v, want abc123", m["commit_sha"])
	}
	// Other fields preserved.
	if m["id"] != "c1" {
		t.Fatalf("id: got %v, want c1", m["id"])
	}
	if m["value_score"] != float64(50) {
		t.Fatalf("value_score: got %v, want 50", m["value_score"])
	}
}

func TestPoolSweep(t *testing.T) {
	dir := testPoolDir(t)
	p, err := OpenPool(dir, 10)
	if err != nil {
		t.Fatal(err)
	}

	// Create patch files.
	for _, id := range []string{"c1", "c2"} {
		patchPath := "/tmp/patch_" + id
		if err := os.WriteFile(patchPath, []byte("patch_"+id), 0644); err != nil {
			t.Fatal(err)
		}
	}

	// c1 is 100 days old, c2 is 10 days old.
	now := time.Now().UTC()
	old := now.Add(-100 * 24 * time.Hour).Format(time.RFC3339)
	newer := now.Add(-10 * 24 * time.Hour).Format(time.RFC3339)

	c1 := makeCandidate("c1", 50, old)
	c2 := makeCandidate("c2", 50, newer)

	_, _, err = p.Put(c1)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = p.Put(c2)
	if err != nil {
		t.Fatal(err)
	}

	// Sweep with ttlDays=90 should archive c1 only.
	count, err := p.Sweep(now, 90)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("sweep count: got %d, want 1", count)
	}

	// c1 should be in archived/.
	archPath := filepath.Join(dir, "candidates", "archived", "c1.json")
	if _, err := os.Stat(archPath); err != nil {
		t.Fatalf("c1 not in archived: %v", err)
	}

	// c2 should still be in candidates/.
	list, err := p.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "c2" {
		t.Fatalf("list after sweep: %v", list)
	}

	// Check pool.log has archive line.
	logPath := filepath.Join(dir, "..", "pool.log")
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("pool.log not found: %v", err)
	}
	var entry map[string]string
	if err := json.Unmarshal(data, &entry); err != nil {
		t.Fatalf("pool.log parse: %v", err)
	}
	if entry["action"] != "archive" || entry["id"] != "c1" {
		t.Fatalf("pool.log entry: %v", entry)
	}
}
