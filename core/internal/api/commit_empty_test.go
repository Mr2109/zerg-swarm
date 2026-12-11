package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 判据：任务树无改动时不产生空提交（契约：CommitTaskWorktree，见 step_worktree.go）。
// 写法参考 step_worktree_test.go：t.TempDir + exec git。

// countCommits 返回 dir 仓 git log --oneline 的行数（提交条数）。
func countCommits(t *testing.T, dir string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "--oneline").CombinedOutput()
	if err != nil {
		t.Fatalf("git log: %v\n%s", err, out)
	}
	return len(strings.Split(strings.TrimSpace(string(out)), "\n"))
}

// 断言 1：仓干净时 CommitTaskWorktree ⇒ (false,nil)，且 log 仍只有 1 条（无空提交）。
// 断言 2：改一个文件再调 ⇒ (true,nil)，log 变 2 条。
func TestCommitTaskWorktreeNoEmptyCommit(t *testing.T) {
	dir := newTestGitRepo(t) // init + a.txt + 首版提交（恰 1 条）

	// 断言 1：干净仓不产生空提交
	submitted, err := CommitTaskWorktree(dir, "noop")
	if err != nil {
		t.Fatalf("干净仓 CommitTaskWorktree: %v", err)
	}
	if submitted {
		t.Fatal("干净仓应返回 submitted=false")
	}
	if n := countCommits(t, dir); n != 1 {
		t.Fatalf("干净仓不应产生空提交，log 应仍 1 条，实际 %d 条", n)
	}

	// 断言 2：有改动 ⇒ 提交
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("b"), 0o644); err != nil {
		t.Fatalf("rewrite a.txt: %v", err)
	}
	submitted, err = CommitTaskWorktree(dir, "change")
	if err != nil {
		t.Fatalf("改动后 CommitTaskWorktree: %v", err)
	}
	if !submitted {
		t.Fatal("有改动应返回 submitted=true")
	}
	if n := countCommits(t, dir); n != 2 {
		t.Fatalf("改动后 log 应恰 2 条，实际 %d 条", n)
	}
}
