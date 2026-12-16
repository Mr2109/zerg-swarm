package api

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWorktreeBranchNaming —— 分支名前缀只在一处拼（① 的统一入口）。
//
// 口径（实测依据）：
//   - 任务 id 常已带 `task-` 前缀 ⇒ 不叠加（历史事故：建成 task-task-1795…）
//   - 会话号形如 `chat_20261125_…` ⇒ 下划线换连字符；已带 `chat-` 也不再叠加（历史事故：chat-chat-…）
func TestWorktreeBranchNaming(t *testing.T) {
	cases := []struct{ kind, id, want string }{
		{worktreeKindTask, "task-1795", "task-1795"},
		{worktreeKindTask, "1795", "task-1795"},
		{worktreeKindChat, "chat_20261125_233740_c38a02", "chat-20261125-233740-c38a02"},
		{worktreeKindChat, "chat-20261125-233740-c38a02", "chat-20261125-233740-c38a02"},
	}
	for _, c := range cases {
		if got := worktreeBranchName(c.kind, c.id); got != c.want {
			t.Fatalf("worktreeBranchName(%q,%q)=%q，want %q", c.kind, c.id, got, c.want)
		}
	}
	// 两个旧入口必须与新函数逐字一致（行为不变）
	if worktreeBranchFor("task-1795") != "task-1795" {
		t.Fatal("worktreeBranchFor 行为被改了（不许叠 task-）")
	}
	if chatWorktreeBranchFor("chat_20261125_233740_c38a02") != "chat-20261125-233740-c38a02" {
		t.Fatal("chatWorktreeBranchFor 行为被改了")
	}
	if chatWorktreeBranchFor("chat-x") == "chat-chat-x" {
		t.Fatal("会话分支不许叠成 chat-chat-…")
	}
}

// TestFindGitRootUpward —— 取仓根兜底：主控常从非仓目录启动（实测 cwd=/Volumes/AHZ/00），
// 这时必须能从可执行件/任意目录上溯找到 .git，否则对话懒建树会静默返空 ⇒ 写盘回落主树。
func TestFindGitRootUpward(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := findGitRootUpward(deep); got != root {
		t.Fatalf("从上溯应找到 %q，实得 %q", root, got)
	}
	// 找不到 ⇒ 空串（✗ 不许猜一个「干净」的 repo）
	bare := t.TempDir()
	if got := findGitRootUpward(bare); got != "" {
		t.Fatalf("无 .git 时应返空串，实得 %q", got)
	}
}
