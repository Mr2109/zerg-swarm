package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestFailOnWorktreeBuild_KeepsBranch —— D9/D16 判据（片2）：
// 建树失败时**不许删分支**，任务直接标 failed 收口，且不建出树目录。
//
// 这条钉的是一段真出事过的逻辑：旧代码在 createWorktree 失败后
// `git branch -D <branch>` 再重试一次——探针5 实测触发过（分支已存在 ⇒ 强删重建），
// 上游 worktrunk 记着这类回滚删过用户自己的分支。
func TestFailOnWorktreeBuild_KeepsBranch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", filepath.Join(dir, "state"))
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		c := exec.Command("git", args...)
		c.Dir = repo
		b, err := c.CombinedOutput()
		return string(b), err
	}
	if _, err := run("init", "-q", "-b", "main"); err != nil {
		t.Skipf("git 不可用：%v", err)
	}
	_, _ = run("config", "user.email", "t@t")
	_, _ = run("config", "user.name", "t")
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644)
	if _, err := run("add", "."); err != nil {
		t.Fatal(err)
	}
	if _, err := run("commit", "-q", "-m", "init"); err != nil {
		t.Fatal(err)
	}

	branch := "wt-collide"
	// 先造一个同名分支（模拟「重跑任务分支残留」——正是旧逻辑要强删的那种情形）
	if out, err := run("branch", branch); err != nil {
		t.Fatalf("造同名分支失败：%v %s", err, out)
	}

	// ① 建树必然失败（分支已存在）
	wt, err := createWorktree(repo, branch)
	if err == nil {
		t.Fatalf("分支已存在时建树应当失败，实得 wt=%q", wt)
	}

	// ② 原分支必须还在（旧逻辑会把它 -D 掉）
	out, _ := run("branch", "--list", branch)
	clean := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(out), "+* "))
	if clean != branch {
		t.Fatalf("建树失败后原分支消失了：git branch --list %q ⇒ %q", branch, out)
	}

	// ③ 没建出树目录
	if _, statErr := os.Stat(filepath.Join(repo, "zerg-wt", branch)); statErr == nil {
		t.Fatalf("建树失败却留下了树目录 %s", filepath.Join(repo, "zerg-wt", branch))
	}

	// ④ 失败出口：任务标 failed、写原因、进 history，且原因里写明「不删分支」
	task := &Task{ID: "task-" + branch, Status: "running", ScopePaths: []string{"a.txt"}}
	s := &MasterScheduler{
		running: map[string]*Task{task.ID: task},
		history: map[string]*Task{},
	}
	s.failOnWorktreeBuildLocked(task, filepath.Join(repo, "zerg-wt", branch), err)
	if task.Status != "failed" {
		t.Fatalf("建树失败的任务应标 failed，实得 %q", task.Status)
	}
	if !strings.Contains(task.FailReason, "不删分支") {
		t.Fatalf("FailReason 应写明不删分支，实得 %q", task.FailReason)
	}
	if _, ok := s.history[task.ID]; !ok {
		t.Fatal("失败任务应进 history（否则重启后丢）")
	}
	if _, ok := s.running[task.ID]; ok {
		t.Fatal("失败任务不该还留在 running")
	}
}
