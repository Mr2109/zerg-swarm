package chat

import (
	"path/filepath"
	"testing"
)

// 判据：`SessionKind` 必须如实报 main/sub/回落 sub。
// ★ 2026-11-24 注意：api 层「main ⇒ 强制 ReadOnly」已被推翻（脑应具备一切权限），
//
//	本判据只校验 kind 读取本身与 read_only 位的独立性，不再代表"恒只读"。
func TestSessionKindReportsMain(t *testing.T) {
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开库失败: %v", err)
	}
	defer st.Close()

	main, err := st.CreateSessionKind("example-35b-v2", "test", "", "主", "", "main")
	if err != nil {
		t.Fatalf("建 main 失败: %v", err)
	}
	sub, err := st.CreateSessionKind("example-35b-v2", "test", main.ID, "子", "", "sub")
	if err != nil {
		t.Fatalf("建 sub 失败: %v", err)
	}

	if got := st.SessionKind(main.ID); got != "main" {
		t.Fatalf("主对话 kind 应为 main，实得 %q", got)
	}
	if got := st.SessionKind(sub.ID); got != "sub" {
		t.Fatalf("子对话 kind 应为 sub，实得 %q", got)
	}
	// 查不到的会话按 sub 处理（fail-open 到普通档，绝不放行成全权 main）
	if got := st.SessionKind("chat_不存在"); got != "sub" {
		t.Fatalf("未知会话应回落 sub，实得 %q", got)
	}

	// 关键负控：把 read_only 位显式关掉，kind 仍是 main（api 层据此强制只读，位绕不过去）
	if err := st.SetSessionReadOnly(main.ID, false); err != nil {
		t.Fatalf("清 read_only 位失败: %v", err)
	}
	if st.SessionReadOnly(main.ID) {
		t.Fatal("read_only 位应已清")
	}
	if got := st.SessionKind(main.ID); got != "main" {
		t.Fatalf("kind 被 read_only 位影响了：实得 %q", got)
	}
}
