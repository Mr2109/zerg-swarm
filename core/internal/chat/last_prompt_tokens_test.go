package chat

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestLastPromptTokens — 会话级本轮 prompt 用量覆盖写语义（GAP-20261124-04 治本）：
// ① 迁移后 sessions 表含 last_prompt_tokens 列；
// ② 覆盖写 ≠ 累加：连调两次 TouchSession(…,100,…) / TouchSession(…,250,…) ⇒
//
//	last_prompt_tokens == 250（本轮真值）且 input_tokens == 350（终身累计）。
//
// ③ GetSession 与 ListSessions 读出的 LastPromptTokens 都等于 250。
func TestLastPromptTokens(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "chat.db")
	t.Setenv("ZERG_CHAT_DB_PATH", dbPath)

	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	defer st.Close()

	// ① 实读 sessions 列定义，断言 last_prompt_tokens 存在。
	rows, err := st.db.Query("PRAGMA table_info(sessions)")
	if err != nil {
		t.Fatalf("PRAGMA table_info(sessions) 失败: %v", err)
	}
	defer rows.Close()

	var hasLastPromptTokens bool
	for rows.Next() {
		var (
			cid       int
			name      string
			ctype     string
			notnull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dfltValue, &pk); err != nil {
			t.Fatalf("扫描 PRAGMA 列失败: %v", err)
		}
		if name == "last_prompt_tokens" {
			hasLastPromptTokens = true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历 PRAGMA 结果失败: %v", err)
	}
	if !hasLastPromptTokens {
		t.Fatalf("sessions 表缺少 last_prompt_tokens 列（迁移未落库）")
	}

	// 先建一条会话（TouchSession 是 UPDATE，会话不存在时影响 0 行不建行）。
	se, err := st.CreateSession("Mr2109", "desktop", "", "test")
	if err != nil {
		t.Fatalf("CreateSession 失败: %v", err)
	}
	id := se.ID

	// ② 覆盖写 ≠ 累加：同一会话连调两次。
	if err := st.TouchSession(id, 100, 0, 0); err != nil {
		t.Fatalf("第一次 TouchSession(100) 失败: %v", err)
	}
	if err := st.TouchSession(id, 250, 0, 0); err != nil {
		t.Fatalf("第二次 TouchSession(250) 失败: %v", err)
	}

	se, err = st.GetSession(id)
	if err != nil {
		t.Fatalf("GetSession 失败: %v", err)
	}
	// 覆盖写：本轮真值 = 250（不是 100+250=350）。
	if se.LastPromptTokens != 250 {
		t.Fatalf("last_prompt_tokens 覆盖写失败：got %d，want 250（覆盖写，非累加）", se.LastPromptTokens)
	}
	// 累加保留：input_tokens 仍是终身累计 100+250=350。
	if se.InputTokens != 350 {
		t.Fatalf("input_tokens 累加失败：got %d，want 350", se.InputTokens)
	}

	// ③ ListSessions 读出的 LastPromptTokens 也等于 250。
	list, err := st.ListSessions(100)
	if err != nil {
		t.Fatalf("ListSessions 失败: %v", err)
	}
	found := false
	for _, s := range list {
		if s.ID == id {
			found = true
			if s.LastPromptTokens != 250 {
				t.Fatalf("ListSessions 读出 LastPromptTokens 失败：got %d，want 250", s.LastPromptTokens)
			}
		}
	}
	if !found {
		t.Fatalf("ListSessions 未找到会话 %q", id)
	}
}

// TestTouchSessionZeroDoesNotClobberTruth — inputTokens=0 时不得把真值覆盖成 0。
//
// 病态（2026-11-25 实测）：部分引擎回执只给 total（PromptTokens=0）⇒ 原来无条件
// 覆盖写 last_prompt_tokens=0 ⇒ 压缩判定回落估算，实测出现 127,022 → 0。
func TestTouchSessionZeroDoesNotClobberTruth(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "chat.db")
	t.Setenv("ZERG_CHAT_DB_PATH", dbPath)
	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	defer st.Close()
	se, err := st.CreateSession("gemma-12B", "desktop", "", "零值不覆盖")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.TouchSession(se.ID, 127022, 900, 0); err != nil {
		t.Fatal(err)
	}
	if err := st.TouchSession(se.ID, 0, 300, 0); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetSession(se.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastPromptTokens != 127022 {
		t.Fatalf("inputTokens=0 不该覆盖真值：期望 127022，实际 %d", got.LastPromptTokens)
	}
}
