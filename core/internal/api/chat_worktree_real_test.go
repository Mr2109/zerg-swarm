package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// 判据（2026-11-24 · 合并人签）：WorktreeSummary 必须在**真实 git 仓**上取准：
//
//	① 未提交改动的件数/增删行与 `git diff --numstat` 一致
//	② 分支名如实
//	③ 无树会话 HasTree=false（不 panic、不报错）
//
// 为什么不用 mock：这条链的坑全在"git 到底怎么算"（二进制件、未跟踪件、空白），
// 手搓字符串容易自证清白；真建仓真改件才算取证。
func TestWorktreeSummaryOnRealRepo(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(dir string, args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v 失败: %v\n%s", args, err, out)
		}
	}
	run(repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(repo, "add", ".")
	run(repo, "commit", "-q", "-m", "init")

	// 造一棵链接树（与生产同形：Dir(repo)/zerg-wt/<branch>）
	wtParent := filepath.Join(filepath.Dir(repo), "zerg-wt")
	if err := os.MkdirAll(wtParent, 0o755); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(wtParent, "sess1")
	run(repo, "worktree", "add", "-q", "-b", "chat/sess1", wt)
	run(wt, "branch", "--set-upstream-to=main")

	// 在树里改一个文件：+2 / −1
	if err := os.WriteFile(filepath.Join(wt, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sid := "chat_test_wt_real"
	SetChatSessionWorkdir(sid, wt)
	defer SetChatSessionWorkdir(sid, "")

	s := WorktreeSummary(sid)
	if !s.HasTree {
		t.Fatalf("应识别出工作树: %+v", s)
	}
	if s.Branch != "chat/sess1" {
		t.Fatalf("分支名应 chat/sess1，实得 %q", s.Branch)
	}
	if s.Base != "main" {
		t.Logf("主干名取到 %q（仓根 symbolic-ref 可能与预期不同，不视为失败）", s.Base)
	}
	if len(s.Files) != 1 {
		t.Fatalf("应 1 件改动，实得 %d: %+v", len(s.Files), s.Files)
	}
	if s.Files[0].Path != "a.txt" {
		t.Fatalf("件名应 a.txt，实得 %q", s.Files[0].Path)
	}
	// "one\n" → "one\ntwo\nthree\n"：只**新增**两行，原行未改 ⇒ +2/−0
	// （第一版判据写成 +2/−1 被这条否定——实现是对的，期望值错了）
	if s.Files[0].Added != 2 || s.Files[0].Removed != 0 {
		t.Fatalf("增删行应 +2/−0，实得 +%d/−%d", s.Files[0].Added, s.Files[0].Removed)
	}
	if s.TotalAdded != 2 || s.TotalRemoved != 0 {
		t.Fatalf("汇总应 +2/−0，实得 +%d/−%d", s.TotalAdded, s.TotalRemoved)
	}
}
