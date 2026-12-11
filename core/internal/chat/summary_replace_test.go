package chat

// summary_replace_test.go — 压缩·06 验收：摘要**替换**而非叠加。
//
// 构造两次真压缩（force=true，不靠 token 阈值）：
//   第一次：30 条 → 摘要 #A（底稿 "指纹=AAA"）
//   第二次：再 30 条 → 摘要 #B
// 断言：
//   ① 发送面（GetActiveMessages）在任何时刻只有 **1** 条摘要，且是 id 最大的那份；
//   ② 库内摘要行数 = 2（**一份都没删**）；
//   ③ 旧摘要行 active=0 / compacted=1 / superseded=1（只标不删）；
//   ④ 第二次摘要器的输入里带着旧摘要正文（"指纹=AAA"）和「整体重写一份」的口径（吸收，不是拼接）；
//   ⑤ 日志逐字：`📝 摘要替换：旧 <old> → 新 <new>（旧标 superseded）`。

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"strings"
	"testing"
)

func TestSummaryReplacementNotStacking(t *testing.T) {
	st, _ := newCompactStore(t)
	se, err := st.CreateSession("gemma-12B", "desktop", "", "摘要替换制会话")
	if err != nil {
		t.Fatal(err)
	}
	sid := se.ID

	// 第一批 30 条（长文本 ⇒ token 够，但 force=true 本来也不看阈值）
	compactSeed(t, st, sid, 30, strings.Repeat("测", 300))

	// 摘要器：第一次给 #A，第二次给 #B；同时把每次输入扣下来做证据。
	var inputs [][]map[string]any
	sum := func(_ context.Context, msgs []map[string]any) (string, error) {
		cp := make([]map[string]any, len(msgs))
		copy(cp, msgs)
		inputs = append(inputs, cp)
		if len(inputs) == 1 {
			return "\n## Goal\n建库\n## Critical Context\n指纹=AAA\n", nil
		}
		return "\n## Goal\n建库并压测\n## Critical Context\n指纹=AAA\n新增=BBB\n", nil
	}

	// 日志捕获（只在本测试内接管，defer 还原）
	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	ctx := context.Background()
	did1, err := st.MaybeCompact(ctx, sid, "gemma-12B", compactActive(t, st, sid), nil, sum, true)
	if err != nil || !did1 {
		t.Fatalf("第一次压缩应成功: did=%v err=%v", did1, err)
	}

	oldID, oldText := st.LatestActiveSummaryText(sid, 0)
	if oldID == 0 || !strings.Contains(oldText, "指纹=AAA") {
		t.Fatalf("第一次压缩后应有摘要 #A: id=%d text=%q", oldID, oldText)
	}
	face1 := compactActive(t, st, sid)
	t.Logf("【压缩前/后 ①】第一次压缩后：发送面 %d 条，其中摘要 %d 条（id=%d）；库内摘要 %d 条",
		len(face1), countSummaries(face1), oldID, countSummaryRows(t, st, sid))

	// 第二批 30 条：时间戳整体后移（compactSeed 用的是固定基准，再调一次会和第一批交错）
	for i := 0; i < 30; i++ {
		if _, err := st.AddMessage(&Message{
			SessionID: sid, Role: ssRoleFor(i), Content: strings.Repeat("压", 300), Active: true,
			Timestamp: 1757600000.0 + float64(i),
		}); err != nil {
			t.Fatalf("插第二批消息失败: %v", err)
		}
	}

	did2, err := st.MaybeCompact(ctx, sid, "gemma-12B", compactActive(t, st, sid), nil, sum, true)
	if err != nil || !did2 {
		t.Fatalf("第二次压缩应成功: did=%v err=%v", did2, err)
	}
	if len(inputs) != 2 {
		t.Fatalf("摘要器应被调 2 次，实为 %d", len(inputs))
	}

	// ④ 吸收而非拼接：第二次输入里有旧摘要正文 + 「整体重写一份」口径，且摘要消息只出现 1 次
	second := inputs[1]
	var priorHits int
	var joined strings.Builder
	for _, m := range second {
		c, _ := m["content"].(string)
		joined.WriteString(c)
		joined.WriteString("\n")
		if strings.HasPrefix(c, summaryMarker) {
			priorHits++
		}
	}
	in := joined.String()
	if priorHits != 1 {
		t.Fatalf("摘要器输入里旧摘要应恰好 1 条（不叠加），实为 %d 条", priorHits)
	}
	if !strings.Contains(in, "指纹=AAA") {
		t.Fatalf("第二次摘要器输入未带旧摘要正文（旧要点会失传）")
	}
	if !strings.Contains(in, "整体重写一份") {
		t.Fatalf("第二次摘要器输入未带「整体重写一份」的口径")
	}

	// ①②③ 发送面 / 库内 / 标记
	newID, _ := st.LatestActiveSummaryText(sid, 0)
	face2 := compactActive(t, st, sid)
	if n := countSummaries(face2); n != 1 {
		t.Fatalf("发送面应只剩 1 份摘要，实为 %d 份", n)
	}
	if got := summaryIDsIn(face2); len(got) != 1 || got[0] != newID {
		t.Fatalf("发送面里的摘要应是最新一份 %d，实为 %v", newID, got)
	}
	if rows := countSummaryRows(t, st, sid); rows != 2 {
		t.Fatalf("库内摘要行应保留 2 条（只标不删），实为 %d", rows)
	}
	var active, compacted, superseded int
	if err := st.db.QueryRow(
		`SELECT active, compacted, superseded FROM messages WHERE id = ? AND session_id = ?`,
		oldID, sid).Scan(&active, &compacted, &superseded); err != nil {
		t.Fatalf("旧摘要行应仍在库内（只标不删）: %v", err)
	}
	if active != 0 || compacted != 1 || superseded != 1 {
		t.Fatalf("旧摘要标记应为 active=0/compacted=1/superseded=1，实为 %d/%d/%d",
			active, compacted, superseded)
	}

	// ⑤ 日志逐字
	wantLog := fmt.Sprintf("📝 摘要替换：旧 %d → 新 %d（旧标 superseded）", oldID, newID)
	if !strings.Contains(logBuf.String(), wantLog) {
		t.Fatalf("日志缺替换行 %q；实际日志：\n%s", wantLog, logBuf.String())
	}

	t.Logf("【压缩前/后 ②】第二次压缩后：发送面 %d 条，其中摘要 %d 条（id=%d）；库内摘要 %d 条（旧 #%d 仍在，active=0 compacted=1 superseded=1）",
		len(face2), countSummaries(face2), newID, countSummaryRows(t, st, sid), oldID)
	t.Logf("【日志】%s", strings.TrimSpace(logBuf.String()))
}

// countSummaries — 发送面里的摘要条数
func countSummaries(msgs []*Message) int {
	n := 0
	for _, m := range msgs {
		if isSummaryMessage(m) {
			n++
		}
	}
	return n
}

// summaryIDsIn — 发送面里的摘要 id 列表
func summaryIDsIn(msgs []*Message) []int64 {
	var out []int64
	for _, m := range msgs {
		if isSummaryMessage(m) {
			out = append(out, m.ID)
		}
	}
	return out
}

// countSummaryRows — 库内摘要行数（全状态，不筛 active）
func countSummaryRows(t *testing.T, st *ChatStore, sid string) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow(
		`SELECT count(*) FROM messages WHERE session_id = ? AND content LIKE '【历史摘要】%'`,
		sid).Scan(&n); err != nil {
		t.Fatalf("统计摘要行失败: %v", err)
	}
	return n
}
