package chat

import (
	"path/filepath"
	"strings"
	"testing"
)

// 判据（GAP-20261124-03 · 2026-11-24 实测）：
// **工具面一变，冻结提示必须重建** —— 否则模型看不见新工具，只能瞎猜 CLI 直到超时。
//
// 复现现场：老会话提示冻结时工具面还是 7 件，之后新增 chat_dispatch；
// 老会话复用旧提示 ⇒ 正文自问 "chat_dispatch 是什么？"，3 轮 0 工具调用，烧满 240s。
func TestPromptRebuildsWhenToolFaceKeyStale(t *testing.T) {
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开库失败: %v", err)
	}
	defer st.Close()

	se, err := st.CreateSessionKind("m", "test", "", "主", "", "main")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}

	// 首次：正常冻结（键里带 tf:）
	p1 := st.SessionSystemPrompt(se.ID, "base", "m", nil)
	if !strings.Contains(p1, "chat_dispatch") {
		t.Fatalf("新建提示应含 chat_dispatch（工具面 8 件），实得 %d 字", len(p1))
	}
	if _, _, key := st.frozenPrompt(se.ID); !strings.Contains(key, "|tf:") {
		t.Fatalf("冻结键应带工具面指纹 |tf:，实得 %q", key)
	}

	// 伪造"本修之前冻结的老提示"：键里没有 tf 指纹，正文也没有 chat_dispatch。
	if err := st.saveFrozenPrompt(se.ID, "旧提示：<tools>只有 zerg</tools>", "m||old"); err != nil {
		t.Fatalf("写旧冻结失败: %v", err)
	}

	// 再取一次：键不匹配 ⇒ **必须重建**，且新提示含 chat_dispatch。
	p2 := st.SessionSystemPrompt(se.ID, "base", "m", nil)
	if strings.Contains(p2, "旧提示") {
		t.Fatal("旧提示被复用了 —— 工具面新增的工具对老会话仍不可见（缺口未修）")
	}
	if !strings.Contains(p2, "chat_dispatch") {
		t.Fatalf("重建后的提示应含 chat_dispatch，实得 %d 字", len(p2))
	}
}

// 工具面指纹必须稳定（同进程内两次调用一致）——否则每轮都重建，冻结等于失效。
func TestToolFaceTagStable(t *testing.T) {
	a := toolFaceTag()
	b := toolFaceTag()
	if a == "" || a != b {
		t.Fatalf("工具面指纹应非空且稳定：%q vs %q", a, b)
	}
	if len(a) != 12 {
		t.Fatalf("指纹应为 12 位十六进制，实得 %q", a)
	}
}
