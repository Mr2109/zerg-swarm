package chat

// compact_boundary_test.go — #04 判据：压缩边界 = 「开始压那一刻的 id 快照」。
//
// 规则（设计稿 §A3）：摘要生成要几十秒，期间新到的消息**不得**被标成已压缩 ——
// 否则用户刚说的话会凭空消失。MarkCompacted 只吃传进来的 id 列表，从不重新查询。

import (
	"fmt"
	"strings"
	"testing"
)

func TestMarkCompacted_OnlySnapshotIDs(t *testing.T) {
	st := newTestStore(t)
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", "边界快照")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	add := func(c string) int64 {
		id, err := st.AddMessage(&Message{SessionID: se.ID, Role: "user", Content: c, Active: true, Timestamp: 1})
		if err != nil {
			t.Fatalf("写消息失败: %v", err)
		}
		return id
	}
	id1 := add("一")
	id2 := add("二")
	snapshot := []int64{id1, id2} // 压缩开始时捕获
	id3 := add("三（压缩期间到达）")

	if err := st.MarkCompacted(se.ID, snapshot); err != nil {
		t.Fatalf("MarkCompacted 失败: %v", err)
	}
	act, err := st.GetActiveMessages(se.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(act) != 1 || act[0].ID != id3 {
		t.Fatalf("应只剩压缩期间新到的那条（id=%d），实得 %d 条", id3, len(act))
	}

	// 幂等：重跑同一份快照不改结果
	if err := st.MarkCompacted(se.ID, snapshot); err != nil {
		t.Fatalf("幂等重跑失败: %v", err)
	}
	if act2, _ := st.GetActiveMessages(se.ID); len(act2) != 1 || act2[0].ID != id3 {
		t.Fatalf("幂等性破坏：active=%d", len(act2))
	}
}

// ── 压缩·04 写面：边界快照 + 区间守卫（本组是「摘要期间新到 3 条」的机检）──────

// seedBoundaryStore — 建会话 + 顺序写 n 条 user 消息，返回 (sessionID, 升序 id)。
func seedBoundaryStore(t *testing.T, st *ChatStore, n int, tag string) (string, []int64) {
	t.Helper()
	se, err := st.CreateSession("ornith-1.5-35b", "desktop", "", tag)
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	ids := make([]int64, 0, n)
	for i := 1; i <= n; i++ {
		id, aerr := st.AddMessage(&Message{SessionID: se.ID, Role: "user",
			Content: fmt.Sprintf("%s-%d", tag, i), Active: true, Timestamp: float64(i)})
		if aerr != nil {
			t.Fatalf("写消息失败: %v", aerr)
		}
		ids = append(ids, id)
	}
	return se.ID, ids
}

// compactedFlagOf — 读一条消息的 (active, compacted) 真值（只读）。
func compactedFlagOf(t *testing.T, st *ChatStore, id int64) (active, compacted int) {
	t.Helper()
	if err := st.db.QueryRow("SELECT active, compacted FROM messages WHERE id = ?", id).Scan(&active, &compacted); err != nil {
		t.Fatalf("读消息 %d 失败: %v", id, err)
	}
	return active, compacted
}

// TestCompactBoundary_NewArrivalsDuringSummaryNotMarked — ③ 实测：摘要期间新到 3 条，一条都不许被标。
func TestCompactBoundary_NewArrivalsDuringSummaryNotMarked(t *testing.T) {
	st := newTestStore(t)
	sid, ids := seedBoundaryStore(t, st, 5, "边界新到")

	b, err := CompactBoundaryOf(ids)
	if err != nil {
		t.Fatalf("取边界失败: %v", err)
	}

	// 摘要生成期间的 3 条新消息（id 必然大于 b.ToID —— 这正是区间守卫的判据面）
	arrived := make([]int64, 0, 3)
	for i := 1; i <= 3; i++ {
		id, aerr := st.AddMessage(&Message{SessionID: sid, Role: "user",
			Content: fmt.Sprintf("压缩期间新到-%d", i), Active: true, Timestamp: float64(100 + i)})
		if aerr != nil {
			t.Fatalf("写新消息失败: %v", aerr)
		}
		arrived = append(arrived, id)
	}

	affected, arrivedN, err := st.MarkCompactedRange(sid, b)
	if err != nil {
		t.Fatalf("区间归档失败: %v", err)
	}
	if affected != len(ids) {
		t.Fatalf("影响行数 = %d，期望 %d", affected, len(ids))
	}
	if arrivedN != 3 {
		t.Fatalf("「期间新到」读数 = %d，期望 3", arrivedN)
	}
	for _, id := range arrived {
		if act, comp := compactedFlagOf(t, st, id); act != 1 || comp != 0 {
			t.Fatalf("压缩期间新到的消息 %d 被标了（active=%d compacted=%d）", id, act, comp)
		}
	}
	for _, id := range ids {
		if act, comp := compactedFlagOf(t, st, id); act != 0 || comp != 1 {
			t.Fatalf("快照内消息 %d 未被归档（active=%d compacted=%d）", id, act, comp)
		}
	}
	t.Logf("📸 压缩边界 %d..%d（%d 条）· 期间新到 %d 条不参与 · 新到 id=%v · 快照 id=%v",
		b.FromID, b.ToID, affected, arrivedN, arrived, ids)
}

// TestCompactBoundary_RowCountMismatchRollsBack — ④ 实测：影响行数与预期不符 ⇒ 回滚 + 报，消息一条不动。
//
// 造法：快照拍了 3 条，落库前其中 1 条被**别的路**归档（= 期间被删被改 / 并发压缩）。
// 这次 UPDATE 只可能命中 2 行 ⇒ 2 != 3 ⇒ 必须整笔回滚，而不是「少标 2 条」静默收场。
func TestCompactBoundary_RowCountMismatchRollsBack(t *testing.T) {
	st := newTestStore(t)
	sid, ids := seedBoundaryStore(t, st, 3, "边界行数")

	// 制造漂移：快照之后、落库之前，第 2 条已不 active
	if err := st.MarkCompacted(sid, []int64{ids[1]}); err != nil {
		t.Fatalf("制造漂移失败: %v", err)
	}

	b, err := CompactBoundaryOf(ids)
	if err != nil {
		t.Fatalf("取边界失败: %v", err)
	}
	affected, _, merr := st.MarkCompactedRange(sid, b)
	if merr == nil {
		t.Fatalf("行数不符必须报错，实得打平（affected=%d）", affected)
	}
	if !strings.Contains(merr.Error(), "行数不符") {
		t.Fatalf("错误文案没点名「行数不符」：%v", merr)
	}
	if !strings.Contains(merr.Error(), "已回滚") {
		t.Fatalf("错误文案没点名「已回滚」：%v", merr)
	}
	if affected != 2 {
		t.Fatalf("实得行数 = %d，期望 2（快照 3 条里有 1 条已不 active）", affected)
	}
	for _, id := range []int64{ids[0], ids[2]} {
		if act, comp := compactedFlagOf(t, st, id); act != 1 || comp != 0 {
			t.Fatalf("回滚失败：消息 %d active=%d compacted=%d（应一条都没标）", id, act, comp)
		}
	}
	t.Logf("回滚读数：%v · id=%d/%d 仍 active=1 compacted=0", merr, ids[0], ids[2])
}

// TestCompactBoundary_HolesStayActive — 区间内的空洞（约束承载消息）必须活着，且不算进行数。
func TestCompactBoundary_HolesStayActive(t *testing.T) {
	st := newTestStore(t)
	sid, ids := seedBoundaryStore(t, st, 3, "边界空洞")
	carrier := ids[1] // 中间那条是 must_survive 承载消息

	b, err := CompactBoundaryOf([]int64{ids[0], ids[2]})
	if err != nil {
		t.Fatalf("取边界失败: %v", err)
	}
	affected, _, err := st.MarkCompactedRange(sid, b)
	if err != nil {
		t.Fatalf("带空洞的区间归档失败: %v", err)
	}
	if affected != 2 {
		t.Fatalf("影响行数 = %d，期望 2", affected)
	}
	if act, comp := compactedFlagOf(t, st, carrier); act != 1 || comp != 0 {
		t.Fatalf("空洞消息 %d 被归档了（active=%d compacted=%d）", carrier, act, comp)
	}
}

// TestCompactBoundary_RejectsBadBoundary — 空集 / 越界 id ⇒ 拒执且零写入。
func TestCompactBoundary_RejectsBadBoundary(t *testing.T) {
	st := newTestStore(t)
	sid, ids := seedBoundaryStore(t, st, 2, "边界拒执")

	if _, err := CompactBoundaryOf(nil); err == nil {
		t.Fatal("空 id 集必须拒")
	}
	b := CompactBoundary{FromID: ids[0], ToID: ids[0], IDs: []int64{ids[0], ids[1]}}
	if _, _, err := st.MarkCompactedRange(sid, b); err == nil {
		t.Fatal("集合越出边界必须拒")
	}
	for _, id := range ids {
		if act, comp := compactedFlagOf(t, st, id); act != 1 || comp != 0 {
			t.Fatalf("拒执却写了库：消息 %d active=%d compacted=%d", id, act, comp)
		}
	}
}
