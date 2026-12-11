package api

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestWorktreeRepoRoot_ZERGRepoExplicit —— 断言 1：ZERG_REPO 显式给 ⇒ 返回值恰为该值（不查盘、不信空值）。
func TestWorktreeRepoRoot_ZERGRepoExplicit(t *testing.T) {
	t.Setenv("ZERG_REPO", "/tmp/somewhere-repo")
	got := worktreeRepoRoot()
	if got != "/tmp/somewhere-repo" {
		t.Fatalf("worktreeRepoRoot() = %q, want %q", got, "/tmp/somewhere-repo")
	}
}

// TestWorktreeRepoRoot_GitFallback —— 断言 2：清掉 env，在真 git 仓里 ⇒ 返回值 == git rev-parse --show-toplevel。
func TestWorktreeRepoRoot_GitFallback(t *testing.T) {
	t.Setenv("ZERG_REPO", "")

	repoDir := t.TempDir()
	cmd := exec.Command("git", "init")
	cmd.Dir = repoDir
	if err := cmd.Run(); err != nil {
		t.Fatalf("git init 失败: %v", err)
	}

	cmd = exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse --show-toplevel 失败: %v", err)
	}
	want := strings.TrimSpace(string(out))

	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd 失败: %v", err)
	}
	if err := os.Chdir(repoDir); err != nil {
		t.Fatalf("os.Chdir(%s) 失败: %v", repoDir, err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(origDir); err != nil {
			t.Errorf("还原 cwd 失败: %v", err)
		}
	})

	got := worktreeRepoRoot()
	if got != want {
		t.Fatalf("worktreeRepoRoot() = %q, want %q", got, want)
	}
}

// TestWorktreeRepoRoot_NonGitDir —— 断言 3：清掉 env，在非 git 目录 ⇒ 返回 ""。
func TestWorktreeRepoRoot_NonGitDir(t *testing.T) {
	t.Setenv("ZERG_REPO", "")

	nonGitDir := t.TempDir()

	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd 失败: %v", err)
	}
	if err := os.Chdir(nonGitDir); err != nil {
		t.Fatalf("os.Chdir(%s) 失败: %v", nonGitDir, err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(origDir); err != nil {
			t.Errorf("还原 cwd 失败: %v", err)
		}
	})

	got := worktreeRepoRoot()
	if got != "" {
		t.Fatalf("worktreeRepoRoot() = %q, want %q", got, "")
	}
}
