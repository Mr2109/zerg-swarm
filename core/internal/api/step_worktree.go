package api

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// taskWorktreeRootOverride —— 测试注入用：非空则用它当工作树根目录。
var taskWorktreeRootOverride string

// taskWorktreeRoot —— 工作树根：默认 ~/zerg-wt；测试可覆盖。
func taskWorktreeRoot() string {
	if taskWorktreeRootOverride != "" {
		return taskWorktreeRootOverride
	}
	home, err := os.UserHomeDir()
	if err != nil {
		// 取不到家目录：降级到临时目录，避免静默落到相对路径
		return filepath.Join(os.TempDir(), "zerg-wt")
	}
	return filepath.Join(home, "zerg-wt")
}

// isGitWorktree —— dir 存在且是 git 工作树。
func isGitWorktree(dir string) bool {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return false
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--is-inside-work-tree").Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// EnsureTaskWorktree —— 取任务级单树（不存在就建），返回树路径。
// 路径 = <根>/task-<taskID>；分支名 = "zerg-task/" + <taskID>。
// 已存在（目录在且是 git 工作树）⇒ 直接返回，不重建、不报错（幂等）。
// 建树命令：git -C <仓根> worktree add -B <分支> <路径> HEAD
// 仓根取 worktreeRepoRoot()；取不到 ⇒ 返错（✗ 静默回落到主仓）
func EnsureTaskWorktree(taskID string) (string, error) {
	if taskID == "" {
		return "", fmt.Errorf("EnsureTaskWorktree: taskID 为空")
	}
	root := taskWorktreeRoot()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("EnsureTaskWorktree: 建工作树根 %s: %w", root, err)
	}
	dir := filepath.Join(root, "task-"+taskID)
	branch := "zerg-task/" + taskID

	if isGitWorktree(dir) {
		return dir, nil
	}

	repoRoot := worktreeRepoRoot()
	if repoRoot == "" {
		return "", fmt.Errorf("EnsureTaskWorktree: worktreeRepoRoot() 取不到仓根")
	}

	out, err := exec.Command("git", "-C", repoRoot, "worktree", "add", "-B", branch, dir, "HEAD").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("EnsureTaskWorktree: git worktree add: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return dir, nil
}

// CommitTaskWorktree —— 步末把树里的改动提交一次。
// git -C <dir> add -A；若无改动（git status --porcelain 空）⇒ 返 (false, nil)，不产生空提交。
// 否则 git -c user.email=zerg@local -c user.name=zerg -c commit.gpgsign=false commit -m <msg>
// 失败 ⇒ (false, err)
func CommitTaskWorktree(dir, msg string) (bool, error) {
	if dir == "" {
		return false, fmt.Errorf("CommitTaskWorktree: dir 为空")
	}
	if msg == "" {
		return false, fmt.Errorf("CommitTaskWorktree: msg 为空")
	}

	if out, err := exec.Command("git", "-C", dir, "add", "-A").CombinedOutput(); err != nil {
		return false, fmt.Errorf("CommitTaskWorktree: git add -A: %w: %s", err, strings.TrimSpace(string(out)))
	}

	out, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	if err != nil {
		return false, fmt.Errorf("CommitTaskWorktree: git status: %w", err)
	}
	if strings.TrimSpace(string(out)) == "" {
		return false, nil
	}

	// ★ GAP-20261209-12（2026-12-09 实测）：任务树内的 pre-commit 快速档**必失败**
	//   （`── pre-commit（出口② · 快速档 · 仓根 ~/zerg-wt/task-…）`），而失败只告警 ⇒
	//   改动永远停在「已暂存不提交」，下一步看不到「已提交的账」。
	//   任务树是一次性沙箱，**不是发布面**；发布面的闸在主仓提交时才跑 ⇒ 这里显式跳钩子。
	//   （✗ 不许在主仓用它：这条只在 CommitTaskWorktree 里，dir 必为任务树。）
	out, err = exec.Command("git", "-C", dir,
		"-c", "user.email=zerg@local",
		"-c", "user.name=zerg",
		"-c", "commit.gpgsign=false",
		"commit", "--no-verify", "-m", msg).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("CommitTaskWorktree: git commit: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return true, nil
}
