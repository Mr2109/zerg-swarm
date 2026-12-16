package api

import "testing"

// TestChatSessionWorkdirRegistry —— 片1b 判据①：会话工作目录登记表的三态（登记/读取/注销）。
//
// 这张表存在的理由：对话工具工作目录原先只有一个包级常量（所有会话共用仓根），
// 一任务一树在默认路径上无路可走；并发 2 路时也不能改全局变量（会互相踩）。
func TestChatSessionWorkdirRegistry(t *testing.T) {
	const sid = "chat_test_workdir_1"
	if got := GetChatSessionWorkdir(sid); got != "" {
		t.Fatalf("未登记应返回空串（回落默认），实得 %q", got)
	}

	SetChatSessionWorkdir(sid, "/tmp/zerg-wt/task-x")
	if got := GetChatSessionWorkdir(sid); got != "/tmp/zerg-wt/task-x" {
		t.Fatalf("登记后应读到值，实得 %q", got)
	}

	// 另一个会话不受影响（并发 2 路互不踩）
	if got := GetChatSessionWorkdir("chat_other"); got != "" {
		t.Fatalf("别的会话不该读到登记值，实得 %q", got)
	}

	SetChatSessionWorkdir(sid, "")
	if got := GetChatSessionWorkdir(sid); got != "" {
		t.Fatalf("注销后应回落空串，实得 %q", got)
	}

	// 空会话号不登记（不制造脏键）
	SetChatSessionWorkdir("", "/tmp/x")
	if got := GetChatSessionWorkdir(""); got != "" {
		t.Fatalf("空会话号不该有登记值，实得 %q", got)
	}
}
