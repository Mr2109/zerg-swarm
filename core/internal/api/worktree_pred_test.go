package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestIsGitWorktreeDetectsRealRepo 钉住：**真 git 仓** ⇒ 判为工作树。
//
// ★ 2026-12-09 修正：原稿只 mkdir 一个空 `.git/` 就断言 true —— 错。实现是问 git 本身
//
//	（`git rev-parse --is-inside-work-tree` 输出 "true"），空 `.git/` 目录不是仓库 ⇒ 必然 false。
//	真正的边界是「真仓 true / 非仓 false」，所以这里用 `git init` 造真仓。
func TestIsGitWorktreeDetectsRealRepo(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "-C", dir, "init")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if !isGitWorktree(dir) {
		t.Fatalf("isGitWorktree(%q) = false, want true（真 git 仓应判为工作树）", dir)
	}
	// 反面：一个**空 `.git/` 目录**不算仓库（实现问的是 git，不是看目录名）
	bare := t.TempDir()
	if err := os.Mkdir(filepath.Join(bare, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if isGitWorktree(bare) {
		t.Fatalf("isGitWorktree(%q) = true, want false（空 .git 目录不是仓库）", bare)
	}
}

// TestIsGitWorktreeEmptyDirFalse 钉住：空目录（无 .git）⇒ 不判为工作树。
func TestIsGitWorktreeEmptyDirFalse(t *testing.T) {
	dir := t.TempDir()
	if isGitWorktree(dir) {
		t.Fatalf("isGitWorktree(%q) = true, want false", dir)
	}
}

// TestTaskWorktreeRootOverrideExact 钉住：override 生效时 taskWorktreeRoot 恰返回该值，且还原。
func TestTaskWorktreeRootOverrideExact(t *testing.T) {
	want := t.TempDir()
	prev := taskWorktreeRootOverride
	taskWorktreeRootOverride = want
	t.Cleanup(func() { taskWorktreeRootOverride = prev })

	if got := taskWorktreeRoot(); got != want {
		t.Fatalf("taskWorktreeRoot() = %q, want %q", got, want)
	}
}
