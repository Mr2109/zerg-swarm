package codeopt

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestC12RevertQuery(t *testing.T) {
	// Create a temp git repo.
	dir := t.TempDir()
	if err := exec.Command("git", "init", dir).Run(); err != nil {
		t.Fatal(err)
	}

	// Commit A.
	f := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(f, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", dir, "add", ".").Run(); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", dir, "commit", "-m", "commit A").Run(); err != nil {
		t.Fatal(err)
	}
	// Get commit A SHA.
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	shaA := string(out[:len(out)-1]) // strip trailing newline

	// Commit B (unrelated).
	f2 := filepath.Join(dir, "b.txt")
	if err := os.WriteFile(f2, []byte("world"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", dir, "add", ".").Run(); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", dir, "commit", "-m", "commit B").Run(); err != nil {
		t.Fatal(err)
	}

	// Revert commit A.
	if err := exec.Command("git", "-C", dir, "revert", "--no-edit", shaA).Run(); err != nil {
		t.Fatal(err)
	}

	since := time.Now().Add(-1 * time.Hour)

	// RevertQuery on commit A should return true.
	reverted, evidence, err := RevertQuery(dir, shaA, since)
	if err != nil {
		t.Fatal(err)
	}
	if !reverted {
		t.Fatalf("expected reverted=true for commit A, got false")
	}
	if evidence == "" {
		t.Fatal("expected non-empty evidence")
	}

	// RevertQuery on commit B should return false.
	outB, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD~1").Output()
	if err != nil {
		t.Fatal(err)
	}
	shaB := string(outB[:len(outB)-1])
	revertedB, _, err := RevertQuery(dir, shaB, since)
	if err != nil {
		t.Fatal(err)
	}
	if revertedB {
		t.Fatalf("expected reverted=false for commit B, got true")
	}
}

func TestC12PenalizeFile(t *testing.T) {
	dir := t.TempDir()
	file := "test.go"

	// Initial weight should be 1.0.
	w, err := FileWeight(dir, file)
	if err != nil {
		t.Fatal(err)
	}
	if w != 1.0 {
		t.Fatalf("expected initial weight 1.0, got %f", w)
	}

	// Penalize 3 times: 1.0 → 0.8 → 0.6 → 0.4.
	w1, err := PenalizeFile(dir, file, "reverted")
	if err != nil {
		t.Fatal(err)
	}
	if w1 != 0.8 {
		t.Fatalf("expected 0.8, got %f", w1)
	}

	w2, err := PenalizeFile(dir, file, "gate_red")
	if err != nil {
		t.Fatal(err)
	}
	if w2 != 0.6 {
		t.Fatalf("expected 0.6, got %f", w2)
	}

	w3, err := PenalizeFile(dir, file, "reverted")
	if err != nil {
		t.Fatal(err)
	}
	if w3 != 0.4 {
		t.Fatalf("expected 0.4, got %f", w3)
	}

	// FileWeight should read 0.4.
	w, err = FileWeight(dir, file)
	if err != nil {
		t.Fatal(err)
	}
	if w != 0.4 {
		t.Fatalf("expected FileWeight=0.4, got %f", w)
	}

	// Floor test: penalize 10 more times, weight should not go below 0.
	for i := 0; i < 10; i++ {
		w, err = PenalizeFile(dir, file, "gate_red")
		if err != nil {
			t.Fatal(err)
		}
		if w < 0.0 {
			t.Fatalf("weight went below 0: %f", w)
		}
	}
	w, err = FileWeight(dir, file)
	if err != nil {
		t.Fatal(err)
	}
	if w != 0.0 {
		t.Fatalf("expected floor weight 0.0, got %f", w)
	}
}

func TestC12AuditOutcome(t *testing.T) {
	dir := t.TempDir()
	if err := exec.Command("git", "init", dir).Run(); err != nil {
		t.Fatal(err)
	}

	// Make a commit.
	f := filepath.Join(dir, "x.go")
	if err := os.WriteFile(f, []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", dir, "add", ".").Run(); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", dir, "commit", "-m", "apply").Run(); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	sha := string(out[:len(out)-1])

	rec := ApplyRecord{
		CandidateID: "c1",
		File:        "x.go",
		CommitSHA:   sha,
		AppliedAt:   time.Now().Format(time.RFC3339),
	}

	// gateFn returns (false, "C1 red") → bad=true, reason="gate_red".
	gateFn := func(file string) (bool, string) { return false, "C1 red" }
	bad, reason, err := AuditOutcome(dir, rec, gateFn)
	if err != nil {
		t.Fatal(err)
	}
	if !bad || reason != "gate_red" {
		t.Fatalf("expected bad=true reason=gate_red, got bad=%v reason=%s", bad, reason)
	}

	// gateFn=nil + no revert → bad=false.
	bad, reason, err = AuditOutcome(dir, rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bad || reason != "" {
		t.Fatalf("expected bad=false reason=empty, got bad=%v reason=%s", bad, reason)
	}
}
