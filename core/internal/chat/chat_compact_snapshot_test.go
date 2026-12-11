// chat_compact_snapshot_test.go —— 压缩·04「边界快照」的判据（四组里的 ①②④ 在这里）。
//
//	① 压一次 ⇒ 快照行**字段齐备**且**指纹可复算**（复算口径 = 从压缩后的库里去掉摘要行、按
//	   timestamp,id 排序再拼；见 chat_compact_snapshot.go 文件头 —— 这条能过才证明 content 没被动过）
//	② 不压 ⇒ **零行**（未到阈值 / 摘要失败两条早退路径各一例）
//	④ 快照**不改变压缩结果**：同输入两跑，最终布局/正文/摘要逐字节相同，且等于既有口径
//	   （头 3 · 中段全丢 · 尾 20 · 摘要插在 fromID 前）
//
// 状态隔离：`newCompactStore` 把 ZERG_STATE_DIR 与 ZERG_CHAT_DB_PATH 都指到 t.TempDir()，
// 绝不碰真机 ~/.zerg-chat/chat.db。
package chat

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// snapshotSeed — 插 n 条**内容互不相同**的消息（指纹才有区分度；时间戳递增保证顺序确定）。
func snapshotSeed(t *testing.T, st *ChatStore, sid string, n int) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		id, err := st.AddMessage(&Message{
			SessionID: sid,
			Role:      ssRoleFor(i),
			Content:   strings.Repeat("测", 300) + fmt.Sprintf("·消息#%02d", i),
			Active:    true,
			Timestamp: 1_800_000_000.0 + float64(i),
		})
		if err != nil {
			t.Fatalf("插消息失败: %v", err)
		}
		ids = append(ids, id)
	}
	return ids
}

// snapshotSummarize — 固定摘要注入（不联网、不确定因素为零）。
func snapshotSummarize(context.Context, []map[string]any) (string, error) {
	return "边界快照摘要正文", nil
}

// snapshotTokens — 与压缩阈值**同一估算器**的压前 token 总和（复算 tokens_used 用）。
func snapshotTokens(msgs []*Message) int {
	total := 0
	for _, m := range msgs {
		total += compactMessageTokens(*m)
	}
	return total
}

// ── ① 字段齐备 + 指纹可复算 ─────────────────────────────────────────────

func TestCompactSnapshotFieldsAndFingerprint(t *testing.T) {
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "边界快照会话")
	if err != nil {
		t.Fatal(err)
	}
	sid := se.ID
	ids := snapshotSeed(t, st, sid, 30)

	t0 := time.Unix(1_800_000_000, 0)
	useCompactClock(t, t0)

	// 压缩前的事实（= MaybeCompact 的真实入参）
	pre := compactActive(t, st, sid)
	wantFP := CompactFingerprint(pre)
	wantUsed := snapshotTokens(pre)

	did, err := st.MaybeCompact(context.Background(), sid, "gemma-12B", pre, nil, snapshotSummarize, false)
	if err != nil || !did {
		t.Fatalf("压缩应成功: did=%v err=%v", did, err)
	}

	snaps, err := st.ListCompactSnapshots(sid)
	if err != nil {
		t.Fatalf("读快照失败: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("压一次应恰好 1 行快照，实得 %d 行：%+v", len(snaps), snaps)
	}
	s := snaps[0]

	// —— 字段齐备（逐格对账，缺一格都算红）——
	if s.SessionID != sid {
		t.Errorf("session_id = %q，应为 %q", s.SessionID, sid)
	}
	if s.At != float64(t0.Unix()) {
		t.Errorf("at = %v，应为 %d（与压缩同一时钟）", s.At, t0.Unix())
	}
	if s.TriggerReason != CompactTriggerTokenBudget {
		t.Errorf("trigger_reason = %q，应为 %q", s.TriggerReason, CompactTriggerTokenBudget)
	}
	if s.PreMessageCount != len(pre) {
		t.Errorf("pre_message_count = %d，应为 %d", s.PreMessageCount, len(pre))
	}
	if s.PreFingerprint != wantFP {
		t.Errorf("pre_fingerprint = %q，应为 %q", s.PreFingerprint, wantFP)
	}
	// ★ 2026-11-25：尾段按 token 预算 ⇒ dropped/kept 切点由策略算，不按固定 20 条切
	var wantDropped []int64
	if mid, _ := compactMiddleSegment(pre, CompactTailTokens("gemma-12B")); len(mid) > 0 {
		for _, m := range mid {
			wantDropped = append(wantDropped, m.ID)
		}
	}
	if len(wantDropped) == 0 {
		t.Fatal("夹具应在当前策略下可压")
	}
	// 首段（前 CompactProtectFirstN 条）绝不许被压
	if wantDropped[0] != ids[CompactProtectFirstN] {
		t.Fatalf("dropped 起点 %d 应为首段之后第一条 %d", wantDropped[0], ids[CompactProtectFirstN])
	}
	if !reflect.DeepEqual(s.DroppedIDs, wantDropped) {
		t.Errorf("dropped_ids = %v，应为 %v", s.DroppedIDs, wantDropped)
	}
	if len(s.DroppedIDs) != 0 {
		for i := 1; i < len(s.DroppedIDs); i++ {
			if s.DroppedIDs[i] <= s.DroppedIDs[i-1] {
				t.Errorf("dropped_ids 未按升序：%v", s.DroppedIDs)
				break
			}
		}
	}
	wantTail := wantDropped[len(wantDropped)-1] + 1 // 尾段第一条 = 最后一个被压 id 的下一条
	if s.KeptTailFromID != wantTail {
		t.Errorf("kept_tail_from_id = %d，应为 %d（保护尾第一条）", s.KeptTailFromID, wantTail)
	}
	sumMsg := compactFindSummary(t, st, sid)
	if sumMsg == nil {
		t.Fatal("压缩后应有摘要行")
	}
	if s.SummaryRowID != sumMsg.ID {
		t.Errorf("summary_row_id = %d，应为库里那条摘要的 id %d", s.SummaryRowID, sumMsg.ID)
	}
	if s.TokensUsed != wantUsed || s.TokensUsed <= 0 {
		t.Errorf("tokens_used = %d，应为 %d（同一估算器复算）", s.TokensUsed, wantUsed)
	}
	// 只钉「测到了」：用量**可以**超过可用窗口 —— 那正是本次压缩被触发的理由，
	// 若这里要求 used ≤ avail 就把触发条件本身写反了。
	if s.TokensAvail <= 0 {
		t.Errorf("tokens_avail = %d，应为正（当时可用窗口）", s.TokensAvail)
	}
	if want := CompactThresholdFor("gemma-12B", "", "").Threshold; s.TokensUsed < want {
		t.Errorf("tokens_used = %d 低于阈值 %d ⇒ 这次不该压（快照却落了行）", s.TokensUsed, want)
	}

	// —— 指纹可复算（拆掉摘要行 ⇒ 按 timestamp,id 排序 ⇒ 应与压前逐字节一致）——
	all, err := st.ListMessages(sid)
	if err != nil {
		t.Fatalf("列消息失败: %v", err)
	}
	rebuilt := make([]*Message, 0, len(all))
	for _, m := range all {
		if m.ID == s.SummaryRowID {
			continue
		}
		rebuilt = append(rebuilt, m)
	}
	if got := CompactFingerprint(rebuilt); got != s.PreFingerprint {
		t.Fatalf("指纹**复算不上**：库里重建 = %s，快照 = %s\n"+
			"（口径：去掉摘要行后按 timestamp,id 排；对不上说明 content 或顺序被动过）",
			got, s.PreFingerprint)
	}
	// content 逐条未变（快照只读的底线：不碰存储的 content）
	preByID := map[int64]string{}
	for _, m := range pre {
		preByID[m.ID] = m.Content
	}
	for _, m := range rebuilt {
		if want, ok := preByID[m.ID]; ok && m.Content != want {
			t.Fatalf("消息 #%d 的 content 被改动了", m.ID)
		}
	}
	t.Logf("✓ ① 快照 1 行：dropped=%d · tail_from=%d · summary_row=%d · used/avail=%d/%d · fp=%s…",
		len(s.DroppedIDs), s.KeptTailFromID, s.SummaryRowID, s.TokensUsed, s.TokensAvail, s.PreFingerprint[:16])
}

// ── ② 不压 ⇒ 零行 ───────────────────────────────────────────────────────

func TestCompactSnapshotZeroWhenNotCompacted(t *testing.T) {
	// 情形 A：消息数低于极低拦截线（5 < 6）⇒ 不压
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "未压会话")
	if err != nil {
		t.Fatal(err)
	}
	snapshotSeed(t, st, se.ID, 5)
	useCompactClock(t, time.Unix(1_800_000_000, 0))
	did, err := st.MaybeCompact(context.Background(), se.ID, "gemma-12B",
		compactActive(t, st, se.ID), nil, snapshotSummarize, false)
	if err != nil || did {
		t.Fatalf("条数不足不应压缩: did=%v err=%v", did, err)
	}
	if snaps, err := st.ListCompactSnapshots(se.ID); err != nil || len(snaps) != 0 {
		t.Fatalf("未压 ⇒ 应 0 行快照（err=%v），实得 %d 行", err, len(snaps))
	}

	// 情形 B：该压但摘要失败 ⇒ 压缩未成功 ⇒ **也不许**留快照（否则审计说「压过」而实际没压）
	st2, _ := newCompactStore(t)
	se2, err := st2.CreateSession("gemma-12B", "desktop", "", "摘要失败会话")
	if err != nil {
		t.Fatal(err)
	}
	snapshotSeed(t, st2, se2.ID, 30)
	useCompactClock(t, time.Unix(1_800_000_000, 0))
	fail := func(context.Context, []map[string]any) (string, error) {
		return "", fmt.Errorf("摘要模型 500")
	}
	did2, err2 := st2.MaybeCompact(context.Background(), se2.ID, "gemma-12B",
		compactActive(t, st2, se2.ID), nil, fail, false)
	if did2 || err2 == nil {
		t.Fatalf("摘要失败应 did=false + err：did=%v err=%v", did2, err2)
	}
	if snaps, err := st2.ListCompactSnapshots(se2.ID); err != nil || len(snaps) != 0 {
		t.Fatalf("压缩失败 ⇒ 应 0 行快照（err=%v），实得 %d 行", err, len(snaps))
	}
	t.Logf("✓ ② 未压/压失败两条路径各 0 行快照")
}

// ── ④ 快照不改变压缩结果（同输入同输出）──────────────────────────────────

// snapshotRunResult — 一次压缩的**可观测结果**（不含快照本身）。
type snapshotRunResult struct {
	Rows           []string // 每条消息 "id|role|active|compacted|content"
	SummaryContent string
	ActiveCount    int
	CompactedCount int
}

// snapshotRunOnce — 在**独立库**里跑一次完整压缩，返回最终布局。
func snapshotRunOnce(t *testing.T, label string) (snapshotRunResult, CompactSnapshot) {
	t.Helper()
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", label)
	if err != nil {
		t.Fatal(err)
	}
	snapshotSeed(t, st, se.ID, 30)
	useCompactClock(t, time.Unix(1_800_000_000, 0))
	did, err := st.MaybeCompact(context.Background(), se.ID, "gemma-12B",
		compactActive(t, st, se.ID), nil, snapshotSummarize, false)
	if err != nil || !did {
		t.Fatalf("压缩应成功: did=%v err=%v", did, err)
	}
	rows, err := st.ListMessages(se.ID)
	if err != nil {
		t.Fatalf("列消息失败: %v", err)
	}
	var out snapshotRunResult
	for _, m := range rows {
		// 摘要正文里嵌了 session_id（可搜回指针），两跑的 sid 必然不同 ⇒ 归一化后再比，
		// 否则比的是「两个会话的 id 不一样」这种废话，而不是压缩布局。
		content := strings.ReplaceAll(m.Content, se.ID, "<sid>")
		out.Rows = append(out.Rows, fmt.Sprintf("%d|%s|%v|%v|%s", m.ID, m.Role, m.Active, m.Compacted, content))
		if m.Active {
			out.ActiveCount++
		}
		if m.Compacted {
			out.CompactedCount++
		}
		if strings.HasPrefix(content, "【历史摘要】") {
			out.SummaryContent = content
		}
	}
	snaps, err := st.ListCompactSnapshots(se.ID)
	if err != nil || len(snaps) != 1 {
		t.Fatalf("应有 1 行快照（err=%v，得 %d）", err, len(snaps))
	}
	return out, snaps[0]
}

func TestCompactSnapshotDoesNotChangeCompactionResult(t *testing.T) {
	a, sa := snapshotRunOnce(t, "同输入 A")
	b, sb := snapshotRunOnce(t, "同输入 B")

	if !reflect.DeepEqual(a, b) {
		t.Fatalf("同输入两跑的压缩结果不同 ⇒ 快照改变了压缩行为\nA: %+v\nB: %+v", a, b)
	}
	// ★ 2026-11-25：尾段条数由 token 预算决定 ⇒ 只验不变量：
	//   活动 + 软归档 = 原 30 条 + 1 条摘要；首段 3 条 + 摘要 1 条必在活动面；软归档 > 0。
	if a.ActiveCount+a.CompactedCount != 30+1 {
		t.Errorf("活动 %d + 软归档 %d 应 = 31（30 原条 + 1 摘要），实得 %d",
			a.ActiveCount, a.CompactedCount, a.ActiveCount+a.CompactedCount)
	}
	if a.ActiveCount < CompactProtectFirstN+1 {
		t.Errorf("活动条数 %d 少于「头 %d + 摘要 1」", a.ActiveCount, CompactProtectFirstN)
	}
	if a.CompactedCount <= 0 {
		t.Error("软归档条数应 > 0（否则本用例无意义）")
	}
	if !strings.Contains(a.SummaryContent, "边界快照摘要正文") {
		t.Errorf("摘要正文不对：%q", a.SummaryContent)
	}
	// 两跑的快照除自增 id 外必须一致（同一输入 ⇒ 同一指纹/同一丢弃集）
	if sa.PreFingerprint != sb.PreFingerprint {
		t.Errorf("两跑指纹不同：%s vs %s", sa.PreFingerprint, sb.PreFingerprint)
	}
	if !reflect.DeepEqual(sa.DroppedIDs, sb.DroppedIDs) {
		t.Errorf("两跑丢弃集不同：%v vs %v", sa.DroppedIDs, sb.DroppedIDs)
	}
	t.Logf("✓ ④ 两跑逐字节同形：active=%d · compacted=%d · 摘要首行=%q",
		a.ActiveCount, a.CompactedCount, strings.SplitN(a.SummaryContent, "\n", 2)[0])
}
