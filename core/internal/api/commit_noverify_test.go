package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestCommitTaskWorktreeSkipsPreCommitHook —— GAP-20261209-12 回归判据。
//
// 病（已亲核）：任务树里的 pre-commit 必失败（树内没有主仓的钩子依赖），
// 而 `CommitTaskWorktree` 若走普通 `git commit`，钩子一失败 ⇒ 改动永远停在「已暂存」，
// 步末提交等于没落账、下一条命令看见的还是旧内容。修法 = `--no-verify`。
//
// 三条断言（顺序即证据链）：
//
//	① hook 真的会拦：先自证同一棵树里普通 commit 必失败（否则这条判据是空转的）；
//	② CommitTaskWorktree 仍返 (true, nil) ⇒ 说明它绕过了钩子；
//	③ log 行数 1 → 2 ⇒ 提交真落账（不是「返回成功但没提交」）。
func TestCommitTaskWorktreeSkipsPreCommitHook(t *testing.T) {
	dir := newTestGitRepo(t)

	// ① 造一个恒失败的 pre-commit，并自证它会拦
	hookDir := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hookDir, 0o755); err != nil {
		t.Fatalf("mkdir hooks: %v", err)
	}
	hook := filepath.Join(hookDir, "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatalf("write hook: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatalf("write b.txt: %v", err)
	}
	runGit := func(args ...string) (string, error) {
		full := append([]string{"-C", dir}, args...)
		out, err := exec.Command("git", full...).CombinedOutput()
		return string(out), err
	}
	if _, err := runGit("-c", "user.email=t@t", "-c", "user.name=t", "add", "-A"); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if out, err := runGit("-c", "user.email=t@t", "-c", "user.name=t", "commit", "-m", "should-fail"); err == nil {
		t.Fatalf("断言①失败：pre-commit 没拦住普通 commit（out=%s）⇒ 本判据失去意义", out)
	}

	// ② CommitTaskWorktree 必须绕过钩子
	committed, err := CommitTaskWorktree(dir, "step1")
	if err != nil {
		t.Fatalf("断言②失败：CommitTaskWorktree 报错 %v（应带 --no-verify 跳过钩子）", err)
	}
	if !committed {
		t.Fatalf("断言②失败：改成 (false,nil) ⇒ 说明它认为没改动或没提交")
	}

	// ③ 提交真落账
	out, err := runGit("log", "--oneline")
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	if n := len(strings.Fields(strings.TrimSpace(out))) / 2; n != 2 {
		t.Fatalf("断言③失败：期望 2 条提交，实际 %d 条\n%s", n, out)
	}
}
