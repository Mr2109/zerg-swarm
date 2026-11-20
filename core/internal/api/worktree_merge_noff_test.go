package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMergeWorktreeNoFF —— 片5 判据（Mr2109 2026-11-20 拍：合回一律 `merge --no-ff`）。
//
// 为什么必须 --no-ff：fast-forward 会把任务分支的提交直接搬到 main 上，
// **不留合并点** —— 事后无法回答「这次任务整体改了什么」。--no-ff 强制产生合并提交，
// 提交信息里带 REQ 号，查账/回溯有明确边界。
func TestMergeWorktreeNoFF(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", filepath.Join(dir, "state"))
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(dir2 string, args ...string) (string, error) {
		c := exec.Command("git", args...)
		c.Dir = dir2
		b, err := c.CombinedOutput()
		return string(b), err
	}
	if _, err := run(repo, "init", "-q", "-b", "main"); err != nil {
		t.Skipf("git 不可用：%v", err)
	}
	_, _ = run(repo, "config", "user.email", "t@t")
	_, _ = run(repo, "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(repo, "add", "-A")
	if out, err := run(repo, "commit", "-q", "-m", "init"); err != nil {
		t.Fatalf("初始提交失败：%v %s", err, out)
	}

	// 建任务树（走生产函数，顺带覆盖建树路径）
	wt, err := createWorktree(repo, "wt-nff")
	if err != nil {
		t.Fatalf("建树失败：%v", err)
	}
	// 树内产出：一份任务报告 + 一处改动（mergeWorktree 要求有报告才肯合）
	if err := os.WriteFile(filepath.Join(wt, "report.md"), []byte("# done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "b.txt"), []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(wt, "add", "-A")
	if out, err := run(wt, "commit", "-q", "-m", "task work"); err != nil {
		t.Fatalf("树内提交失败：%v %s", err, out)
	}

	if err := mergeWorktree(wt); err != nil {
		t.Fatalf("mergeWorktree 失败：%v", err)
	}

	// ① main 的 HEAD 必须是**合并提交**（2 个父提交）——fast-forward 只有 1 个父
	out, err := run(repo, "rev-list", "--parents", "-n", "1", "main")
	if err != nil {
		t.Fatalf("读 main 父提交失败：%v %s", err, out)
	}
	if n := len(strings.Fields(strings.TrimSpace(out))); n != 3 {
		t.Fatalf("main 头应是合并提交（1 提交 + 2 父），实得 %d 个字段：%q", n, strings.TrimSpace(out))
	}
	// ② 合并提交信息里带 REQ 号（可追溯）
	msg, _ := run(repo, "log", "-1", "--format=%s", "main")
	if !strings.Contains(msg, "merge ") {
		t.Fatalf("合并提交信息应带 REQ 号，实得 %q", msg)
	}
	// ③ 产物真在 main 上
	if _, statErr := os.Stat(filepath.Join(repo, "b.txt")); statErr != nil {
		t.Fatalf("产物 b.txt 没进 main：%v", statErr)
	}
	// ④ 树与分支已清
	if _, statErr := os.Stat(wt); statErr == nil {
		t.Fatalf("合并后树目录应已删除：%s", wt)
	}
	if b, _ := run(repo, "branch", "--list", "wt-nff"); strings.TrimSpace(b) != "" {
		t.Fatalf("合并后分支应已删除，实得 %q", b)
	}
}
