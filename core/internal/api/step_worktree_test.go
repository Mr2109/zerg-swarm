package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 任务级单树判据测试（契约：EnsureTaskWorktree / CommitTaskWorktree，见 step_worktree.go）。
// 写法参考 step_artifact_git_test.go：t.TempDir + exec git。

// newTestGitRepo 造一个真 git 仓（init + a.txt + add + commit），返回仓根。
func newTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		full := append([]string{"-C", dir}, args...)
		out, err := exec.Command("git", full...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatalf("write a.txt: %v", err)
	}
	runGit("init")
	runGit("-c", "user.email=t@t", "-c", "user.name=t", "add", ".")
	runGit("-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-m", "init")
	return dir
}

// setTaskWorktreeRoot 注入工作树根（taskWorktreeRootOverride），测试结束还原。
func setTaskWorktreeRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "wt")
	prev := taskWorktreeRootOverride
	taskWorktreeRootOverride = root
	t.Cleanup(func() { taskWorktreeRootOverride = prev })
	return root
}

// 断言 1：真 git 仓可造——init+commit 成功，HEAD 恰有 1 条提交。
func TestTaskWorktreeRealGitRepo(t *testing.T) {
	repo := newTestGitRepo(t)
	out, err := exec.Command("git", "-C", repo, "log", "--oneline").CombinedOutput()
	if err != nil {
		t.Fatalf("git log: %v\n%s", err, out)
	}
	if n := len(strings.Split(strings.TrimSpace(string(out)), "\n")); n != 1 {
		t.Fatalf("新仓应恰有 1 条提交，实际 %d 条:\n%s", n, out)
	}
}

// 断言 2：override 生效（taskWorktreeRoot 返回注入值），且 worktreeRepoRoot
// 经 ZERG_REPO 能取到测试仓（取不到即 setup 失败，不硬碰）。
func TestTaskWorktreeRootOverrideAndRepoRoot(t *testing.T) {
	repo := newTestGitRepo(t)
	t.Setenv("ZERG_REPO", repo)
	root := setTaskWorktreeRoot(t)
	if got := taskWorktreeRoot(); got != root {
		t.Fatalf("taskWorktreeRoot() = %q，want %q（override 未生效）", got, root)
	}
	if got := worktreeRepoRoot(); got != filepath.Clean(repo) {
		t.Fatalf("worktreeRepoRoot() = %q，want %q（ZERG_REPO 未生效）", got, filepath.Clean(repo))
	}
}

// 断言 3：幂等——连续两次 EnsureTaskWorktree("t1") 返回同一路径且不报错。
func TestEnsureTaskWorktreeIdempotent(t *testing.T) {
	repo := newTestGitRepo(t)
	t.Setenv("ZERG_REPO", repo)
	setTaskWorktreeRoot(t)
	dir1, err1 := EnsureTaskWorktree("t1")
	if err1 != nil {
		t.Fatalf("第一次 EnsureTaskWorktree: %v", err1)
	}
	dir2, err2 := EnsureTaskWorktree("t1")
	if err2 != nil {
		t.Fatalf("第二次 EnsureTaskWorktree: %v", err2)
	}
	if dir1 == "" {
		t.Fatal("EnsureTaskWorktree 返回空路径")
	}
	if dir1 != dir2 {
		t.Fatalf("幂等失败：%q != %q", dir1, dir2)
	}
}

// 断言 4：CommitTaskWorktree 干净目录 ⇒ (false,nil)；改一个文件后 ⇒ (true,nil)，
// 且 git -C dir log --oneline 至少 2 条。
func TestCommitTaskWorktree(t *testing.T) {
	repo := newTestGitRepo(t)
	submitted, err := CommitTaskWorktree(repo, "干净目录不应有提交")
	if err != nil {
		t.Fatalf("干净目录 CommitTaskWorktree: %v", err)
	}
	if submitted {
		t.Fatal("干净目录应返回 submitted=false")
	}
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("b"), 0o644); err != nil {
		t.Fatalf("rewrite a.txt: %v", err)
	}
	submitted, err = CommitTaskWorktree(repo, "改动应被提交")
	if err != nil {
		t.Fatalf("改动后 CommitTaskWorktree: %v", err)
	}
	if !submitted {
		t.Fatal("有改动应返回 submitted=true")
	}
	out, err := exec.Command("git", "-C", repo, "log", "--oneline").CombinedOutput()
	if err != nil {
		t.Fatalf("git log: %v\n%s", err, out)
	}
	if n := len(strings.Split(strings.TrimSpace(string(out)), "\n")); n < 2 {
		t.Fatalf("log 应至少 2 条，实际 %d 条:\n%s", n, out)
	}
}
