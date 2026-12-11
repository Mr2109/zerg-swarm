package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestWriteAuditChangedFilesExpandsUntrackedDir —— 回归：未跟踪目录必须被展开成单文件。
// git status 默认会把未跟踪目录折叠成 `dir/`，导致按文件路径的审计/基线匹配不上；
// writeAuditChangedFiles 必须用 -uall 展开，返回 `sub/a.txt` 而不是 `sub/`。
func TestWriteAuditChangedFilesExpandsUntrackedDir(t *testing.T) {
	dir := t.TempDir()
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	// 造仓：init + 提交一个已跟踪件
	for _, args := range [][]string{
		{"init"},
		{"-c", "user.email=t@t", "-c", "user.name=t", "add", "tracked.txt"},
		{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "commit", "-m", "init"},
	} {
		if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("original\n"), 0644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	// 未跟踪目录 sub/ 内放 sub/a.txt
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "a.txt"), []byte("new\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// 同时改一个已跟踪件
	if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("modified\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	files, _, err := writeAuditChangedFiles()
	if err != nil {
		t.Fatalf("writeAuditChangedFiles: %v", err)
	}

	has := func(name string) bool {
		for _, f := range files {
			if f == name {
				return true
			}
		}
		return false
	}

	// 断言 1：未跟踪目录被展开成单文件 sub/a.txt（不是折叠的 sub/）
	if !has("sub/a.txt") {
		t.Errorf("断言1失败：期望列表含 sub/a.txt（未跟踪目录须展开），实际=%v", files)
	}
	if has("sub/") {
		t.Errorf("断言1失败：列表出现折叠目录 sub/，-uall 未生效，实际=%v", files)
	}
	// 断言 2：已跟踪件的改动也在列表里
	if !has("tracked.txt") {
		t.Errorf("断言2失败：期望列表含 tracked.txt（已跟踪件改动），实际=%v", files)
	}
}
