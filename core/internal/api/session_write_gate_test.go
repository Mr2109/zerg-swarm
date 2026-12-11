package api

import "testing"

// TestSessionWriteGate —— 工作树隔离第 ④ 步：子会话写旗标闸（纯函数两件）。
//
// Mr2109 2026-11-25 拍的口径：
//
//	· push ⇒ **任何情况都拒**（不分分支）
//	· merge ⇒ 拒（合并即动主干）
//	· checkout / reset ⇒ 仅当点名 main/master/origin/* 时拒
//	· commit / add / reset(本分支) ⇒ **放行**（自保）
//
// 无树主会话由调用方整道短路（`GetChatSessionWorkdir(id)==""`），不在本测试范围。
func TestSessionWriteGate(t *testing.T) {
	cases := []struct {
		name    string
		argv    []string
		wantBlk bool // 期望被拒
		why     string
	}{
		{"push 自家分支也要拒", []string{"repo", "push", "chat-20261126-x"}, true, "push 一律拒"},
		{"push 主干", []string{"repo", "push", "origin", "main"}, true, "push 一律拒"},
		{"merge", []string{"repo", "merge", "chat-20261126-x"}, true, "merge 即动主干"},
		{"checkout main", []string{"repo", "checkout", "main"}, true, "点名主干"},
		{"reset 主干", []string{"repo", "reset", "--hard", "main"}, true, "点名主干"},
		{"commit 放行", []string{"repo", "commit", "--message", "x"}, false, "commit 自保"},
		{"add 放行", []string{"repo", "add", "core/x.go"}, false, "add 自保"},
		{"checkout 自家分支", []string{"repo", "checkout", "chat-20261126-x"}, false, "非主干"},
	}
	for _, c := range cases {
		blocked := sessionWriteGateBlocks(c.argv)
		if blocked != c.wantBlk {
			t.Fatalf("%s：argv=%v ⇒ blocked=%v，want %v（%s）", c.name, c.argv, blocked, c.wantBlk, c.why)
		}
	}
}

// TestSessionWriteGateNoFalsePositive —— 纯读命令不许被误拦（主会话/只读动作的安全边界）。
func TestSessionWriteGateNoFalsePositive(t *testing.T) {
	for _, argv := range [][]string{
		{"repo", "status"},
		{"repo", "diff", "--stat"},
		{"worktree", "ls"},
		{"code", "show", "core/x.go"},
	} {
		if hits := sessionRepoWriteHits(argv); len(hits) > 0 {
			t.Fatalf("纯读命令被误判为写旗标：%v ⇒ %v", argv, hits)
		}
	}
}
