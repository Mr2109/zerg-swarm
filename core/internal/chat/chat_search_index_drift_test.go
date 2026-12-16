// chat_search_index_drift_test.go — 索引漂移守卫的回归（检测 / 补齐 / 幂等）
//
// 造临时库（newTestStore 走 ZERG_CHAT_DB_PATH → t.TempDir，不碰 ~/.zerg-chat/chat.db），
// 故意删掉一条 fts 行模拟「写入路径静默失败」，断言：
//   IndexDrift() > 0 → RepairIndex() 补齐 → IndexDrift() == 0 → MATCH 能命中。
// ★ 命中一律用 MATCH 直查，**不用 SearchMessages**：它对「零命中且含 CJK」会降级 LIKE，
//   那层兜底恰好会把漏索引掩盖掉（漏检在正门上无声），拿它做断言等于什么都没测。

package chat

import (
	"testing"
)

// ftsHits — 直查 FTS5（绕开 SearchMessages 的 LIKE 兜底），返回 MATCH 命中条数
func ftsHits(t *testing.T, st *ChatStore, q string) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow(`SELECT count(*) FROM messages_fts WHERE messages_fts MATCH ?`, q).Scan(&n); err != nil {
		t.Fatalf("MATCH 查询失败(%q): %v", q, err)
	}
	return n
}

// TestFTSIndexDrift — 删一条索引行 ⇒ drift 必须是 1（且 MATCH 确实已经搜不到）
func TestFTSIndexDrift(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "索引漂移检测")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	id1, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: "第一条索引漂移样本：会话检索应在三字以上命中", Active: true, Timestamp: now()})
	if err != nil {
		t.Fatalf("写消息失败: %v", err)
	}
	if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "assistant", Content: "第二条消息与漂移无关的内容", Active: true, Timestamp: now()}); err != nil {
		t.Fatalf("写消息失败: %v", err)
	}

	// 干净库：零漂移
	if n, err := st.IndexDrift(); err != nil {
		t.Fatalf("IndexDrift 出错: %v", err)
	} else if n != 0 {
		t.Fatalf("新库不应有漂移，得到 %d", n)
	}
	if hits := ftsHits(t, st, "索引漂移"); hits != 1 {
		t.Fatalf("删前 MATCH 应命中 1 条，得到 %d", hits)
	}

	// 模拟历史漂移（messages 有行、fts 无行）
	if _, err := st.db.Exec("DELETE FROM messages_fts WHERE rowid = ?", id1); err != nil {
		t.Fatalf("删索引行失败: %v", err)
	}
	n, err := st.IndexDrift()
	if err != nil {
		t.Fatalf("IndexDrift 出错: %v", err)
	}
	if n != 1 {
		t.Fatalf("删一条索引行后 drift 应为 1，得到 %d", n)
	}
	if hits := ftsHits(t, st, "索引漂移"); hits != 0 {
		t.Fatalf("删索引行后 MATCH 应零命中（正是漏检真相），得到 %d", hits)
	}
}

// TestRepairIndex — 补齐：缺 2 条 → 补 2 条 → 归零 → MATCH 回血；再调一次为幂等零写
func TestRepairIndex(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "索引补齐")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	contents := []string{
		"补齐样本甲：三字以上中文检索命中",
		"补齐样本乙：另一条应被补进倒排",
		"补齐样本丙：这条索引完好不应被动",
	}
	var ids []int64
	for _, c := range contents {
		id, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: c, Active: true, Timestamp: now()})
		if err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
		ids = append(ids, id)
	}
	// 删两条，留一条完整
	for _, id := range ids[:2] {
		if _, err := st.db.Exec("DELETE FROM messages_fts WHERE rowid = ?", id); err != nil {
			t.Fatalf("删索引行失败: %v", err)
		}
	}
	if n, err := st.IndexDrift(); err != nil || n != 2 {
		t.Fatalf("补齐前 drift 应为 2，得到 %d (err=%v)", n, err)
	}

	fixed, err := st.RepairIndex()
	if err != nil {
		t.Fatalf("RepairIndex 出错: %v", err)
	}
	if fixed != 2 {
		t.Fatalf("应补齐 2 条，得到 %d", fixed)
	}
	if n, err := st.IndexDrift(); err != nil || n != 0 {
		t.Fatalf("补齐后 drift 应归零，得到 %d (err=%v)", n, err)
	}
	if hits := ftsHits(t, st, "补齐样本甲"); hits != 1 {
		t.Fatalf("补齐后 MATCH 应命中 1 条，得到 %d", hits)
	}
	if hits := ftsHits(t, st, "补齐样本丙"); hits != 1 {
		t.Fatalf("原本完好的索引不应被破坏，得到 %d", hits)
	}

	// 幂等：无漂移时零写、返回 0
	if fixed, err := st.RepairIndex(); err != nil || fixed != 0 {
		t.Fatalf("二次 RepairIndex 应幂等返回 0，得到 %d (err=%v)", fixed, err)
	}

	// 空内容消息：AddMessage 故意不写 FTS，差集口径下也算漂移，补齐同样能归零
	if _, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: "", Active: true, Timestamp: now()}); err != nil {
		t.Fatalf("写空内容消息失败: %v", err)
	}
	if n, err := st.IndexDrift(); err != nil || n != 1 {
		t.Fatalf("空内容消息应计入 drift=1，得到 %d (err=%v)", n, err)
	}
	if fixed, err := st.RepairIndex(); err != nil || fixed != 1 {
		t.Fatalf("空内容补齐应补 1 条，得到 %d (err=%v)", fixed, err)
	}
	if n, err := st.IndexDrift(); err != nil || n != 0 {
		t.Fatalf("空内容补齐后 drift 应归零，得到 %d (err=%v)", n, err)
	}
}
