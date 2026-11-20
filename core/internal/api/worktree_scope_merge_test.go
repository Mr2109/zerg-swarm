package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMergeRefusesOutOfScope —— 片8 判据：树内改动越出 scope_paths ⇒ **拒绝合回**，树与分支都留着。
//
// 为什么：树隔离只防「抢文件」，不防「改错文件」。跑歪的任务可以在树里改任何件，
// 合回时一次性搬进主干 —— 越界改动无拦就是这条。
func TestMergeRefusesOutOfScope(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZERG_STATE_DIR", filepath.Join(dir, "state"))
	run := func(d string, args ...string) (string, error) {
		c := exec.Command("git", args...)
		c.Dir = d
		b, err := c.CombinedOutput()
		return string(b), err
	}
	if _, err := run(repo, "init", "-q", "-b", "main"); err != nil {
		t.Skipf("git 不可用：%v", err)
	}
	_, _ = run(repo, "config", "user.email", "t@t")
	_, _ = run(repo, "config", "user.name", "t")
	for _, f := range []string{"a.txt", "b.txt"} {
		_ = os.WriteFile(filepath.Join(repo, f), []byte("x\n"), 0o644)
	}
	run(repo, "add", "-A")
	if out, err := run(repo, "commit", "-q", "-m", "init"); err != nil {
		t.Fatalf("初始提交失败：%v %s", err, out)
	}

	wt, err := createWorktree(repo, "wt-scope")
	if err != nil {
		t.Fatalf("建树失败：%v", err)
	}
	// 树元数据：只许改 a.txt
	if err := os.WriteFile(filepath.Join(wt, ".zerg-tree.json"),
		[]byte(`{"task_id":"task-scope","branch":"wt-scope","state":"ready","scope_paths":["a.txt"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// 树内改了两处：a.txt（合规）+ b.txt（越界）
	_ = os.WriteFile(filepath.Join(wt, "a.txt"), []byte("scoped\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wt, "b.txt"), []byte("out-of-scope\n"), 0o644)
	if err := os.WriteFile(filepath.Join(wt, "report.md"), []byte("# done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(wt, "add", "-A")
	if out, err := run(wt, "commit", "-q", "-m", "work"); err != nil {
		t.Fatalf("树内提交失败：%v %s", err, out)
	}

	err = mergeWorktree(wt)
	if err == nil {
		t.Fatal("越界改动必须拒绝合回，实际合成功了")
	}
	if !strings.Contains(err.Error(), "越界") {
		t.Fatalf("错误信息应点名越界，实得：%v", err)
	}
	if !strings.Contains(err.Error(), "b.txt") {
		t.Fatalf("错误应点名越界文件，实得：%v", err)
	}
	// 主干不该被合（仍只有初始提交）
	if out, _ := run(repo, "log", "--oneline", "-1", "--format=%s"); strings.TrimSpace(out) != "init" {
		t.Fatalf("main 不该有新提交，实得 %q", out)
	}
	// 树与分支都要留着（人来看怎么处理）
	if _, statErr := os.Stat(wt); statErr != nil {
		t.Fatalf("拒绝合回时树必须留着：%v", statErr)
	}
	if b, _ := run(repo, "branch", "--list", "wt-scope"); strings.TrimSpace(b) == "" {
		t.Fatal("拒绝合回时分支必须留着")
	}
}
