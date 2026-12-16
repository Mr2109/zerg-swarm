package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestWriteAuditEmitBaselineShape(t *testing.T) {
	repo := t.TempDir()

	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(origDir) })

	if err := os.Chdir(repo); err != nil {
		t.Fatal(err)
	}

	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@test.com")
	runGit("config", "user.name", "test")

	tracked := filepath.Join(repo, "tracked.txt")
	if err := os.WriteFile(tracked, []byte("original\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "tracked.txt")
	runGit("commit", "-m", "init")

	if err := os.WriteFile(tracked, []byte("modified\n"), 0644); err != nil {
		t.Fatal(err)
	}

	auditDir := t.TempDir()
	auditFile := filepath.Join(auditDir, "audit.jsonl")
	t.Setenv("ZERG_EDIT_AUDIT", auditFile)

	var buf bytes.Buffer
	rc := checkWriteAuditGateMain(&buf, io.Discard, []string{"--emit-baseline"})
	if rc != 0 {
		t.Fatalf("assert1: expected rc=0, got %d", rc)
	}

	var result struct {
		Schema string   `json:"schema"`
		Files  []string `json:"files"`
	}
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("assert2: json.Unmarshal failed: %v", err)
	}
	if result.Schema != "zerg-write-audit-baseline/1" {
		t.Fatalf("assert2: schema mismatch: got %q", result.Schema)
	}
	found := false
	for _, f := range result.Files {
		if f == "tracked.txt" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("assert2: files array missing tracked.txt: %v", result.Files)
	}

	baselinePath := filepath.Join(repo, "core", "internal", "contract", "write-audit-baseline.json")
	if _, err := os.Stat(baselinePath); err == nil {
		t.Fatalf("assert3: baseline file was written: %s", baselinePath)
	}
}
