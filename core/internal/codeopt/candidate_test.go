package codeopt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCandidateValidateAllMissing(t *testing.T) {
	c := Candidate{}
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error for empty candidate")
	}
	// must list ALL missing fields
	for _, field := range []string{"id", "file", "symbol", "patch_path", "rollback.sha256"} {
		if !strings.Contains(err.Error(), field) {
			t.Errorf("error should list %q, got: %s", field, err.Error())
		}
	}
}

func TestCandidateValidatePartialMissing(t *testing.T) {
	c := Candidate{ID: "x1", File: "a.go", Symbol: "Foo", PatchPath: "/tmp/p.json"}
	// rollback.sha256 missing
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "rollback.sha256") {
		t.Errorf("should list rollback.sha256, got: %s", err.Error())
	}
	// should NOT list fields that are present
	if strings.Contains(err.Error(), "id") {
		t.Errorf("should not list present field 'id'")
	}
}

func TestCandidateValidateOK(t *testing.T) {
	c := Candidate{
		ID:        "x1",
		File:      "a.go",
		Symbol:    "Foo",
		PatchPath: "/tmp/p.json",
		Rollback:  Rollback{SHA256: "abc123"},
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDedupKeySameContent(t *testing.T) {
	dir := t.TempDir()
	patchFile := filepath.Join(dir, "patch.json")
	os.WriteFile(patchFile, []byte("hello"), 0644)

	c1 := Candidate{File: "a.go", Symbol: "Foo", PatchPath: patchFile}
	c2 := Candidate{File: "a.go", Symbol: "Foo", PatchPath: patchFile}
	if c1.DedupKey() != c2.DedupKey() {
		t.Fatal("same content should produce same key")
	}
}

func TestDedupKeyDifferentContent(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "p1.json")
	p2 := filepath.Join(dir, "p2.json")
	os.WriteFile(p1, []byte("hello"), 0644)
	os.WriteFile(p2, []byte("world"), 0644)

	c1 := Candidate{File: "a.go", Symbol: "Foo", PatchPath: p1}
	c2 := Candidate{File: "a.go", Symbol: "Foo", PatchPath: p2}
	if c1.DedupKey() == c2.DedupKey() {
		t.Fatal("different content should produce different key")
	}
}

func TestDedupKeyFallback(t *testing.T) {
	c := Candidate{File: "a.go", Symbol: "Foo", PatchPath: "/nonexistent/path.json"}
	key := c.DedupKey()
	if key != "a.go|Foo|/nonexistent/path.json" {
		t.Errorf("fallback key wrong: %s", key)
	}
}

func TestSaveAndLoadCandidate(t *testing.T) {
	dir := t.TempDir()
	c := Candidate{
		ID:        "test1",
		File:      "a.go",
		Symbol:    "Foo",
		PatchPath: "/tmp/p.json",
		Rollback:  Rollback{SHA256: "abc"},
	}
	path, err := SaveCandidate(dir, c)
	if err != nil {
		t.Fatalf("SaveCandidate: %v", err)
	}
	if filepath.Base(path) != "test1.json" {
		t.Errorf("wrong filename: %s", path)
	}

	loaded, err := LoadCandidate(dir, "test1")
	if err != nil {
		t.Fatalf("LoadCandidate: %v", err)
	}
	if loaded.ID != "test1" || loaded.File != "a.go" {
		t.Errorf("loaded mismatch: %+v", loaded)
	}
}

func TestSaveCandidateOverwrite(t *testing.T) {
	dir := t.TempDir()
	c := Candidate{ID: "x1", File: "a.go", Symbol: "F", PatchPath: "/p", Rollback: Rollback{SHA256: "abc"}}
	SaveCandidate(dir, c)
	c.File = "b.go"
	SaveCandidate(dir, c)
	loaded, err := LoadCandidate(dir, "x1")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.File != "b.go" {
		t.Errorf("overwrite failed: file=%s", loaded.File)
	}
}

func TestListCandidates(t *testing.T) {
	dir := t.TempDir()
	c1 := Candidate{ID: "b", File: "a.go", Symbol: "F", PatchPath: "/p", Rollback: Rollback{SHA256: "abc"}}
	c2 := Candidate{ID: "a", File: "b.go", Symbol: "G", PatchPath: "/p", Rollback: Rollback{SHA256: "def"}}
	SaveCandidate(dir, c1)
	SaveCandidate(dir, c2)
	list, err := ListCandidates(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2, got %d", len(list))
	}
	if list[0].ID != "a" || list[1].ID != "b" {
		t.Errorf("not sorted: %s, %s", list[0].ID, list[1].ID)
	}
}

func indexOf(s, sub string) int {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
