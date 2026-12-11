package api

import (
	"strings"
	"testing"
)

// TestEnsureChatWorktreeFailClosed —— 验 C：**取不到仓根时必须拒写**，✗ 不许静默回落主树。
//
// 这是今晚事故（4 路写主树互相覆盖）的防线：旧实现建树失败就 return ""，
// 调用方把空串当"没树也能写" ⇒ 写盘落到主树。本测试守两件事：
//  1. 建树失败 ⇒ 返回错误且点名 `worktree_required`（fail-closed）
//  2. 显式 `ZERG_WORKTREE_OPTIONAL=1` ⇒ 才允许"放弃隔离"（逃生门，默认关）
func TestEnsureChatWorktreeFailClosed(t *testing.T) {
	// 指向一个**不是 git 仓**的路径 ⇒ createWorktree 必失败
	t.Setenv("ZERG_REPO", "/tmp/zerg-no-such-repo-"+t.Name())
	t.Setenv("ZERG_WORKTREE_OPTIONAL", "")

	wt, err := ensureChatWorktreeOrErr("chat_TEST_FAILCLOSED")
	if err == nil {
		t.Fatalf("取不到仓根时必须拒写，实得 wt=%q err=nil", wt)
	}
	if !strings.Contains(err.Error(), "worktree_required") {
		t.Fatalf("拒词应点名 worktree_required（便于 grep / 便于模型看懂）：%v", err)
	}

	// 逃生门：显式声明后才允许放弃隔离（且返回值必须是空串 = 用默认 workdir）
	t.Setenv("ZERG_WORKTREE_OPTIONAL", "1")
	wt2, err2 := ensureChatWorktreeOrErr("chat_TEST_FAILCLOSED")
	if err2 != nil {
		t.Fatalf("逃生门开了不该报错：%v", err2)
	}
	if wt2 != "" {
		t.Fatalf("逃生门下应回空串（用默认 workdir），实得 %q", wt2)
	}
}
