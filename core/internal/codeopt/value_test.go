package codeopt

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestComputeValueScore(t *testing.T) {
	if got := ComputeValueScore(0, 0, 0); got != 0 {
		t.Errorf("all zero: got %d, want 0", got)
	}
	if got := ComputeValueScore(1, 1, 1); got != 100 {
		t.Errorf("all one: got %d, want 100", got)
	}
	// 0.5*0.6 + 0.3*0.4 + 0.2*0.2 = 0.30+0.12+0.04 = 0.46 ⇒ 46
	if got := ComputeValueScore(0.6, 0.4, 0.2); got != 46 {
		t.Errorf("mixed: got %d, want 46", got)
	}
}

func TestAdmit(t *testing.T) {
	// score < 20 ⇒ false
	if Admit(19, 5, 0.1) {
		t.Error("score<20 should be false")
	}
	// freq==0 && locDrop<0.05 ⇒ false
	if Admit(50, 0, 0.04) {
		t.Error("freq=0 & locDrop<0.05 should be false")
	}
	// freq==0 && locDrop>=0.05 ⇒ true
	if !Admit(50, 0, 0.05) {
		t.Error("freq=0 & locDrop>=0.05 should be true")
	}
	// freq>0 ⇒ true (score>=20)
	if !Admit(20, 1, 0.01) {
		t.Error("score>=20 & freq>0 should be true")
	}
}

func TestChangeFreqNonGitRepo(t *testing.T) {
	dir := t.TempDir()
	count, err := ChangeFreq(dir, "x.go", 30)
	if err != nil {
		t.Fatalf("non-git repo should return nil error, got: %v", err)
	}
	if count != 0 {
		t.Errorf("non-git repo should return 0, got %d", count)
	}
}

func TestChangeFreqGitRepo(t *testing.T) {
	dir := t.TempDir()
	// init git repo
	if err := exec.Command("git", "init", "-b", "main", dir).Run(); err != nil {
		t.Fatalf("git init: %v", err)
	}
	// set user
	exec.Command("git", "-C", dir, "config", "user.email", "test@test.com").Run()
	exec.Command("git", "-C", dir, "config", "user.name", "Test").Run()

	// create a file and commit
	f := filepath.Join(dir, "x.go")
	os.WriteFile(f, []byte("package main\n"), 0644)
	if err := exec.Command("git", "-C", dir, "add", "x.go").Run(); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if err := exec.Command("git", "-C", dir, "commit", "-m", "c1").Run(); err != nil {
		t.Fatalf("git commit 1: %v", err)
	}

	// second commit
	os.WriteFile(f, []byte("package main\n// v2\n"), 0644)
	if err := exec.Command("git", "-C", dir, "add", "x.go").Run(); err != nil {
		t.Fatalf("git add 2: %v", err)
	}
	if err := exec.Command("git", "-C", dir, "commit", "-m", "c2").Run(); err != nil {
		t.Fatalf("git commit 2: %v", err)
	}

	// third commit (non-merge)
	os.WriteFile(f, []byte("package main\n// v3\n"), 0644)
	if err := exec.Command("git", "-C", dir, "add", "x.go").Run(); err != nil {
		t.Fatalf("git add 3: %v", err)
	}
	if err := exec.Command("git", "-C", dir, "commit", "-m", "c3").Run(); err != nil {
		t.Fatalf("git commit 3: %v", err)
	}

	// create a branch and merge (should be excluded by --no-merges)
	exec.Command("git", "-C", dir, "checkout", "-b", "feature").Run()
	os.WriteFile(f, []byte("package main\n// v4\n"), 0644)
	exec.Command("git", "-C", dir, "add", "x.go").Run()
	exec.Command("git", "-C", dir, "commit", "-m", "c4").Run()
	exec.Command("git", "-C", dir, "checkout", "main").Run()
	// merge with --no-ff to create a merge commit
	if err := exec.Command("git", "-C", dir, "merge", "--no-ff", "-m", "merge", "feature").Run(); err != nil {
		t.Fatalf("git merge: %v", err)
	}

	// ChangeFreq should count 4 non-merge commits (c1,c2,c3,c4), not the merge
	count, err := ChangeFreq(dir, "x.go", 30)
	if err != nil {
		t.Fatalf("ChangeFreq error: %v", err)
	}
	if count != 4 {
		t.Errorf("expected 4 non-merge commits, got %d", count)
	}
}
