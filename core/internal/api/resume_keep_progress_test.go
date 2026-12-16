package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestKeepProgressDoneCount —— 续跑保留前缀：done 且未降级的连续步才保留，遇第一个未完成/降级即停。
func TestKeepProgressDoneCount(t *testing.T) {
	tk := &Task{Steps: []TaskStep{
		{N: 1, Done: true},
		{N: 2, Done: true},
		{N: 3, Done: false},
		{N: 4, Done: true},
	}}
	if k := keepProgressDoneCount(tk); k != 2 {
		t.Fatalf("want 2, got %d", k)
	}
	deg := &Task{Steps: []TaskStep{{N: 1, Done: true}, {N: 2, Done: true, Degraded: true}, {N: 3, Done: true}}}
	if k := keepProgressDoneCount(deg); k != 1 {
		t.Fatalf("degraded step must break prefix: want 1, got %d", k)
	}
	if k := keepProgressDoneCount(nil); k != 0 {
		t.Fatalf("nil task: want 0, got %d", k)
	}
	if k := keepProgressDoneCount(&Task{}); k != 0 {
		t.Fatalf("empty task: want 0, got %d", k)
	}
}

// TestRollbackTaskWorktree —— 工作树回滚到指定提交：保留该提交内容，丢弃之后提交与未跟踪/脏改。
func TestRollbackTaskWorktree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("checkout", "-q", "-b", "main")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "one")
	run("add", "-A")
	run("commit", "-q", "-m", "step1")
	sha1 := run("rev-parse", "HEAD")
	write("a.txt", "two")
	write("b.txt", "dirty")
	run("add", "-A")
	run("commit", "-q", "-m", "step2")
	if err := RollbackTaskWorktree(dir, sha1); err != nil {
		t.Fatalf("rollback err: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "one" {
		t.Fatalf("a.txt = %q, want one", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("b.txt should be gone after rollback to step1")
	}
	if head := run("rev-parse", "HEAD"); head != sha1 {
		t.Fatalf("HEAD = %s, want %s", head, sha1)
	}
	// 空 sha ⇒ main
	if err := RollbackTaskWorktree(dir, ""); err != nil {
		t.Fatalf("rollback main err: %v", err)
	}
	if head := run("rev-parse", "HEAD"); head != sha1 {
		t.Fatalf("main HEAD = %s, want %s", head, sha1)
	}
}
