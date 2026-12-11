package api

import (
	"os"
	"path/filepath"
	"testing"
)

// TestIsValidWorktreeDir —— 重启后认领既有树的判据（2026-11-26）。
//
// 病：`chatWorkdirs` 是内存 map，主控重启即空；若直接 createWorktree，
// `git worktree add -b <branch>` 会因分支已存在失败 ⇒ fail-closed 把旧会话全部拒写。
// 治：先认领既有树。认领的判据就是本函数（目录里有 `.git` 指针件）。
func TestIsValidWorktreeDir(t *testing.T) {
	dir := t.TempDir()
	if isValidWorktreeDir(dir) {
		t.Fatal("没有 .git 的目录不该被认成工作树（否则会把普通目录当树认领，写盘落错地方）")
	}
	// worktree 的 .git 是**文件**（指向主仓 worktrees/<name>）
	wt := filepath.Join(dir, "wt")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: /repo/.git/worktrees/wt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isValidWorktreeDir(wt) {
		t.Fatal(".git 是指针文件的工作树应被认领（这是 git worktree add 的标准形态）")
	}
	// 普通仓库的 .git 是**目录**，同样算数
	plain := filepath.Join(dir, "plain")
	if err := os.MkdirAll(filepath.Join(plain, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isValidWorktreeDir(plain) {
		t.Fatal(".git 是目录的普通仓库也应可认领")
	}
	// 空串路径 ⇒ false（✗ 不许把"没给路径"当有效树）
	if isValidWorktreeDir("  ") {
		t.Fatal("空路径不该被认领")
	}
}
