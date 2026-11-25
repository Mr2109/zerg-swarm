package chat

import (
	"path/filepath"
	"testing"
)

// 判据（2026-11-24 Mr2109 定 · 设计-主对话树 v0.3 §〇）：
// **主对话可有多条** —— 每个「方向」一条，不再「全库最多一条」。
// 子对话条数不限；kind 仍是闭集 main|sub（越界必须拒）。
//
// 变更背景：旧判据 TestOnlyOneMainSession 断言「第二条 main 必须被拒」，
// 该口径已被 Mr2109 推翻（主对话可以有多个方向）⇒ 本判据改写。
func TestMultipleMainSessionsAllowed(t *testing.T) {
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(t.TempDir(), "chat.db"))
	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开库失败: %v", err)
	}
	defer st.Close()

	// 三条 main：各自是一个「方向」，都必须建得成。
	var mains []*Session
	for i := 0; i < 3; i++ {
		s, err := st.CreateSessionKind("Nemotron-3.5-Super-VL-120B-A12B", "test", "", "方向", "", "main")
		if err != nil {
			t.Fatalf("第 %d 条 main 应可建，却被拒: %v", i+1, err)
		}
		if s.Kind != "main" {
			t.Fatalf("第 %d 条落库 kind 应为 main，实得 %q", i+1, s.Kind)
		}
		mains = append(mains, s)
	}

	// 子对话挂在各自 main 下，条数不限。
	for _, m := range mains {
		for j := 0; j < 2; j++ {
			if _, err := st.CreateSessionKind("example-35b-v2", "test", m.ID, "子", "", "sub"); err != nil {
				t.Fatalf("main %s 下第 %d 条 sub 应可建: %v", m.ID, j+1, err)
			}
		}
	}

	var nMain, nSub int
	if err := st.db.QueryRow("SELECT COUNT(*) FROM sessions WHERE kind='main'").Scan(&nMain); err != nil {
		t.Fatalf("计数 main 失败: %v", err)
	}
	if err := st.db.QueryRow("SELECT COUNT(*) FROM sessions WHERE kind='sub'").Scan(&nSub); err != nil {
		t.Fatalf("计数 sub 失败: %v", err)
	}
	if nMain != 3 || nSub != 6 {
		t.Fatalf("库内应为 main=3/sub=6，实得 main=%d/sub=%d", nMain, nSub)
	}

	// 归属：每条 sub 的 parent 必须指向某条 main（树关系靠它，不靠列表排序）。
	rows, err := st.db.Query("SELECT parent_session_id FROM sessions WHERE kind='sub'")
	if err != nil {
		t.Fatalf("查 sub 归属失败: %v", err)
	}
	defer rows.Close()
	mSet := map[string]bool{}
	for _, m := range mains {
		mSet[m.ID] = true
	}
	seen := 0
	for rows.Next() {
		var parent string
		if err := rows.Scan(&parent); err != nil {
			t.Fatalf("读 parent 失败: %v", err)
		}
		if !mSet[parent] {
			t.Fatalf("子对话 parent=%q 不指向任何 main（树会断）", parent)
		}
		seen++
	}
	if seen != 6 {
		t.Fatalf("应读到 6 条 sub，实得 %d", seen)
	}

	// kind 闭集不变：越界必须拒。
	if _, err := st.CreateSessionKind("m", "test", "", "x", "", "brain"); err == nil {
		t.Fatal("kind=brain 不在闭集 main|sub，应被拒")
	}
}
