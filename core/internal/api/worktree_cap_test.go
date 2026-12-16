package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWorktreeCapErr —— 片10 判据：树数闸（≥4 告警线 / ≥8 硬上限）。
//
// 为什么要闸：树越多，编译越慢、磁盘与内存越吃。今晚实测两路并发编译 22s / 内存空闲 52%
// ⇒ 限流不必做，但**上限必须有**（跑飞的清理会把树堆到几十棵）。
func TestWorktreeCapErr(t *testing.T) {
	for n := 0; n < worktreeMaxN; n++ {
		if err := worktreeCapErr(n); err != nil {
			t.Fatalf("%d 棵不该拒绝：%v", n, err)
		}
	}
	err := worktreeCapErr(worktreeMaxN)
	if err == nil {
		t.Fatalf("%d 棵必须拒绝（硬上限）", worktreeMaxN)
	}
	if !strings.Contains(err.Error(), "上限") {
		t.Fatalf("错误应点名上限，实得：%v", err)
	}
}

// TestCountWorktrees —— 只数目录，不数文件；目录不存在 ⇒ 0。
func TestCountWorktrees(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if n := countWorktrees(repo); n != 0 {
		t.Fatalf("无 zerg-wt 目录应得 0，实得 %d", n)
	}
	wtRoot := filepath.Join(dir, "zerg-wt")
	for _, d := range []string{"t1", "t2", "t3"} {
		if err := os.MkdirAll(filepath.Join(wtRoot, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(wtRoot, "not-a-dir.txt"), []byte("x"), 0o644)
	if n := countWorktrees(repo); n != 3 {
		t.Fatalf("应数出 3 棵树（文件不算），实得 %d", n)
	}
}
