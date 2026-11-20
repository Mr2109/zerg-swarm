package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// TestSettleWorktreeAfterDone —— 片 simple绕树③ 判据：
// 任务 done 之后树必须被处置——能合回就合回（no-ff），合不回就记孤儿账，✗ 不许留无人认领的树。
//
// 实测病灶：task-1795179315008303000 状态 done、树留在 ../zerg-wt/ 里、main 无合并提交。
func TestSettleWorktreeAfterDone(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZERG_STATE_DIR", filepath.Join(dir, "state"))
	t.Setenv("ZERG_REPO", repo)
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
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644)
	run(repo, "add", "-A")
	if out, err := run(repo, "commit", "-q", "-m", "init"); err != nil {
		t.Fatalf("初始提交失败：%v %s", err, out)
	}

	// ① 能合回：树里没报告，报告在状态目录（系统代落盘那条路）⇒ 补进树后合回
	taskID := "task-settle-1"
	wt, err := createWorktree(repo, "wt-settle-1")
	if err != nil {
		t.Fatalf("建树失败：%v", err)
	}
	_ = os.WriteFile(filepath.Join(wt, "b.txt"), []byte("b\n"), 0o644)
	run(wt, "add", "-A")
	run(wt, "commit", "-q", "-m", "work")
	repDir := filepath.Join(statepath.Dir(), "zerg-tasks", taskID)
	if err := os.MkdirAll(repDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repDir, "report.md"), []byte("# report\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := &MasterScheduler{running: map[string]*Task{}, history: map[string]*Task{}}
	s.settleWorktreeAfterDone(taskID, wt)

	if _, statErr := os.Stat(wt); statErr == nil {
		t.Fatalf("合回成功后树应已清理，实际还在：%s", wt)
	}
	out, _ := run(repo, "rev-list", "--parents", "-n", "1", "main")
	if n := len(strings.Fields(strings.TrimSpace(out))); n != 3 {
		t.Fatalf("合回后 main 头应是 2 父合并提交，实得 %d 字段：%q", n, strings.TrimSpace(out))
	}

	// ② 合不回：树里有未提交的冲突改动且无报告 ⇒ 树改名成 -orphan（产物不静默丢）
	wt2, err := createWorktree(repo, "wt-settle-2")
	if err != nil {
		t.Fatalf("建树失败：%v", err)
	}
	// 制造真冲突：同一个文件两边各改各的 ⇒ merge 必然冲突失败
	_ = os.WriteFile(filepath.Join(wt2, "a.txt"), []byte("from-tree\n"), 0o644)
	run(wt2, "add", "-A")
	run(wt2, "commit", "-q", "-m", "tree changes a")
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("from-main\n"), 0o644)
	run(repo, "add", "-A")
	run(repo, "commit", "-q", "-m", "main changes a")
	s.settleWorktreeAfterDone("task-settle-2", wt2)
	if _, statErr := os.Stat(wt2 + "-orphan"); statErr != nil {
		t.Fatalf("合不回时应留孤儿树 %s-orphan（✗ 静默删）：%v", wt2, statErr)
	}
}
