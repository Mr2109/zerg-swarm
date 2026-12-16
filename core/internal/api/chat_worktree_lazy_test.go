package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestEnsureChatWorktreeLazy —— 片7 判据：对话路「首次要写盘才建树」。
//
// ① 第一次写盘 ⇒ 建树 + 登记会话工作目录
// ② 同一会话第二次 ⇒ 复用同一棵树（不重复建）
// ③ 分支名 = chat-<会话号>，且分支真的存在
// ④ 只读工具不算写盘（fs_read 不触发建树）
func TestEnsureChatWorktreeLazy(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZERG_STATE_DIR", filepath.Join(dir, "state"))
	t.Setenv("ZERG_REPO", repo)

	run := func(args ...string) (string, error) {
		c := exec.Command("git", args...)
		c.Dir = repo
		b, err := c.CombinedOutput()
		return string(b), err
	}
	if _, err := run("init", "-q", "-b", "main"); err != nil {
		t.Skipf("git 不可用：%v", err)
	}
	_, _ = run("config", "user.email", "t@t")
	_, _ = run("config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	if out, err := run("commit", "-q", "-m", "init"); err != nil {
		t.Fatalf("初始提交失败：%v %s", err, out)
	}

	sid := "chat_20261120_lazy_probe"
	// ④ 只读工具不触发建树
	if isChatWriteTool("fs_read") {
		t.Fatal("fs_read 不该被判成写盘工具（否则只读会话也会白建树）")
	}
	if !isChatWriteTool("fs_write") || !isChatWriteTool("patch_file") {
		t.Fatal("fs_write / patch_file 必须被判成写盘工具")
	}

	// ① 首次写盘 ⇒ 建树
	wt := ensureChatWorktree(sid)
	if wt == "" {
		t.Fatal("首次写盘应建出工作树，实得空（会退回改主干）")
	}
	if _, err := os.Stat(filepath.Join(wt, "a.txt")); err != nil {
		t.Fatalf("树应是从主干签出的完整工作区：%v", err)
	}
	if got := GetChatSessionWorkdir(sid); got != wt {
		t.Fatalf("会话工作目录应登记为树路径，实得 %q", got)
	}
	// ③ 分支存在且命名可循
	branch := chatWorktreeBranchFor(sid)
	if b, _ := run("branch", "--list", branch); !strings.Contains(b, branch) {
		t.Fatalf("树分支 %q 不存在：%s", branch, b)
	}

	// ② 第二次写盘 ⇒ 复用
	wt2 := ensureChatWorktree(sid)
	if wt2 != wt {
		t.Fatalf("同一会话应复用同一棵树：第一次 %q，第二次 %q", wt, wt2)
	}
	entries, _ := os.ReadDir(filepath.Dir(wt))
	n := 0
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "chat-") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("同一会话应只有一棵树，实得 %d", n)
	}
}
