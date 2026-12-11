package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// initRepoWithCommit 建一个空 git 仓并有一次初始提交（供 createWorktree 从 main 检出）。
func initRepoWithCommit(t *testing.T, dir string) {
	t.Helper()
	for _, arg := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "test"},
	} {
		c := exec.Command("git", append([]string{"-C", dir}, arg...)...)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(arg, " "), err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# test repo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := exec.Command("git", "-C", dir, "add", "README.md")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	c = exec.Command("git", "-C", dir, "commit", "-q", "-m", "init", "--no-gpg-sign")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
}

// passScript 一个 agentCmd 脚本：在 -workdir（worktree）里写报告 + 做一次 git 提交 ⇒ 确定性验证通过 ⇒ worktree 被保留。
func passScript(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "pass.sh")
	src := `#!/bin/sh
# args: -json -model <m> -workdir <wt> -task <desc>
wd=""
while [ $# -gt 0 ]; do
  case "$1" in
    -workdir) wd="$2"; shift 2;;
    *) shift;;
  esac
done
if [ -n "$wd" ]; then
  printf 'This is a real execution report for the worktree build test.\n\nBody:\n- modified a file in the worktree\n- added wt-scope-test.txt\n' > "$wd/internal-task-report.md"
  cd "$wd" 2>/dev/null && printf 'hello from worktree build test\n' > wt-scope-test.txt && git add -A && git -c user.email=t@t -c user.name=t commit -q -m "scope build test"
fi
exit 0
`
	if err := os.WriteFile(script, []byte(src), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

// worktreeAt 计算派发给定 repo 时该任务会建的 worktree 路径（<repo> 父目录/zerg-wt/<branch>）。
func worktreeAt(repoDir, taskID string) string {
	return filepath.Join(filepath.Dir(repoDir), "zerg-wt", worktreeBranchFor(taskID))
}

// TestWorktreeBuild_HasScopePaths ① 有 scope_paths 的改码任务 ⇒ 建树，路径在 <repo>/../zerg-wt/ 下。
func TestWorktreeBuild_HasScopePaths(t *testing.T) {
	isolateTasksFile(t)
	isolateTaskRoot(t)
	t.Setenv("ZERG_TASK_EXEC", "process")

	repoDir := t.TempDir()
	initRepoWithCommit(t, repoDir)
	t.Setenv("ZERG_REPO", repoDir)

	s := NewMasterScheduler(passScript(t), 2)
	// ★ 2026-11-26（25-06）：本用例会派生后台 runTask/复查链；返回前必须收尾，
	// 否则 goroutine 在本用例 TempDir 被清掉后仍落盘 ⇒ `TempDir RemoveAll cleanup: unlinkat` 红。
	t.Cleanup(func() { drainDispatchedWork(t, s) })
	task := &Task{
		ID:          "task-wt-scope-1",
		Description: "do work",
		Priority:    PriorityInternal,
		Type:        "external", // 故意外部——判据不看 Type
		ScopePaths:  []string{"core/internal/api"},
		Workdir:     "/tmp/requested-wrong-dir", // 请求方填的假 workdir，不应被当树根
	}
	s.runTask(task)

	want := worktreeAt(repoDir, task.ID)
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("有 scope_paths 的任务应建树——worktree %s 不存在：%v", want, err)
	}
	t.Logf("✅ 有 scope_paths 的任务建树：worktree=%s", want)
}

// TestWorktreeBuild_ScopeNil ② scope_paths 为 nil ⇒ 不建树。
func TestWorktreeBuild_ScopeNil(t *testing.T) {
	isolateTasksFile(t)
	isolateTaskRoot(t)
	t.Setenv("ZERG_TASK_EXEC", "process")

	repoDir := t.TempDir()
	initRepoWithCommit(t, repoDir)
	t.Setenv("ZERG_REPO", repoDir)

	s := NewMasterScheduler(passScript(t), 2)
	// ★ 2026-11-26（25-06）：本用例会派生后台 runTask/复查链；返回前必须收尾，
	// 否则 goroutine 在本用例 TempDir 被清掉后仍落盘 ⇒ `TempDir RemoveAll cleanup: unlinkat` 红。
	t.Cleanup(func() { drainDispatchedWork(t, s) })
	task := &Task{
		ID:          "task-wt-scope-nil",
		Description: "do work",
		Priority:    PriorityInternal,
		Type:        "internal", // 故意内部——判据不看 Type
		ScopePaths:  nil,
	}
	s.runTask(task)

	want := worktreeAt(repoDir, task.ID)
	if _, err := os.Stat(want); !os.IsNotExist(err) {
		t.Fatalf("scope_paths 为 nil 的任务不建树——%s 不应存在（err=%v）", want, err)
	}
	t.Logf("✅ scope_paths 为 nil 的任务不建树")
}

// TestWorktreeBuild_RequestsWorkdirIgnored ③ Workdir 被请求方填了别的值 ⇒ 仍以派发方为准。
func TestWorktreeBuild_RequestsWorkdirIgnored(t *testing.T) {
	isolateTasksFile(t)
	isolateTaskRoot(t)
	t.Setenv("ZERG_TASK_EXEC", "process")

	// 两个仓必须**父目录不同**：树路径是 <repo>/../zerg-wt/<branch>，
	// 若两仓同父（t.TempDir() 两次得到 …/001 与 …/002），算出的树路径会撞成同一条，
	// 断言就变成自我满足（2026-11-20 实测踩过）。
	baseDir := t.TempDir()
	repoDir := filepath.Join(baseDir, "dispatcher", "repo")
	requestedRepo := filepath.Join(baseDir, "requester", "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(requestedRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	initRepoWithCommit(t, repoDir)
	t.Setenv("ZERG_REPO", repoDir)
	initRepoWithCommit(t, requestedRepo)

	s := NewMasterScheduler(passScript(t), 2)
	// ★ 2026-11-26（25-06）：本用例会派生后台 runTask/复查链；返回前必须收尾，
	// 否则 goroutine 在本用例 TempDir 被清掉后仍落盘 ⇒ `TempDir RemoveAll cleanup: unlinkat` 红。
	t.Cleanup(func() { drainDispatchedWork(t, s) })
	task := &Task{
		ID:          "task-wt-wrong-wdir",
		Description: "do work",
		Priority:    PriorityInternal,
		ScopePaths:  []string{"core/internal/api"},
		Workdir:     requestedRepo, // 请求方指向另一个仓——绝不当树根
	}
	s.runTask(task)

	want := worktreeAt(repoDir, task.ID)
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("worktree 应走派发方 ZERG_REPO——%s 不存在：%v", want, err)
	}
	// 请求方填的仓里不得被建 worktree。
	requestedWt := worktreeAt(requestedRepo, task.ID)
	if _, err := os.Stat(requestedWt); !os.IsNotExist(err) {
		t.Fatalf("worktree 不得用请求方填的 Workdir——%s 不应存在（err=%v）", requestedWt, err)
	}
	t.Logf("✅ 请求方 Workdir 被忽略，以派发方为准：worktree=%s", want)
}

// TestWorktreeRepoRoot_UsesZERGRepo —— worktreeRepoRoot 取 ZERG_REPO（派发方强制指向）。
func TestWorktreeRepoRoot_UsesZERGRepo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_REPO", dir) // t.Setenv 自带复原（禁用裸 os.Setenv：会污染同包其它用例）
	got := worktreeRepoRoot()
	if got != filepath.Clean(dir) {
		t.Fatalf("worktreeRepoRoot 应返回 ZERG_REPO——实际 %s", got)
	}
	t.Logf("✅ worktreeRepoRoot 取 ZERG_REPO=%s", got)
}

// TestShouldBuildWorktree — 判据：非空 scope_paths ⇒ 建；nil 或显式空 ⇒ 不建。
func TestShouldBuildWorktree(t *testing.T) {
	if !shouldBuildWorktree(&Task{ScopePaths: []string{"a"}}) {
		t.Fatalf("非空 scope_paths 应建树")
	}
	if shouldBuildWorktree(&Task{ScopePaths: nil}) {
		t.Fatalf("nil scope_paths 不应建树")
	}
	if shouldBuildWorktree(&Task{ScopePaths: []string{}}) {
		t.Fatalf("显式空 scope_paths 不应建树")
	}
	t.Log("✅ shouldBuildWorktree 三态正确")
}
