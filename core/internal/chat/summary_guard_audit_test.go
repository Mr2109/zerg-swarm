package chat

// summary_guard_audit_test.go — #08 的**只读**真库体检（默认跳过）。
//
// 用法：把真库拷一份到仓外（含 -wal），再
//
//	ZERG_CHAT_AUDIT_DB=/path/to/chat.db go test ./internal/chat -run TestScanSummaryAuditRealDB -v
//
// 只读纪律：只 SELECT；OpenChatStore 会跑迁移，所以指到副本、绝不指真库。

import (
	"os"
	"testing"
)

// TestScanSummaryAuditRealDB — 统计真库里的摘要行数，并对 3 条「最像摘要」的真实助手文本给出判定。
func TestScanSummaryAuditRealDB(t *testing.T) {
	p := os.Getenv("ZERG_CHAT_AUDIT_DB")
	if p == "" {
		t.Skip("未设 ZERG_CHAT_AUDIT_DB（只读体检默认不跑）")
	}
	t.Setenv("ZERG_CHAT_DB_PATH", p)
	st, err := OpenChatStore()
	if err != nil {
		t.Fatalf("打开副本失败: %v", err)
	}
	defer st.Close()

	var total, sumRows int
	if err := st.db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(CASE WHEN content LIKE '【历史摘要】%' OR content LIKE '【上下文摘要】%' THEN 1 ELSE 0 END), 0) FROM messages`,
	).Scan(&total, &sumRows); err != nil {
		t.Fatalf("读库失败: %v", err)
	}
	t.Logf("真库读数：messages=%d · 摘要行(【历史摘要】/【上下文摘要】)=%d", total, sumRows)

	rows, err := st.db.Query(
		`SELECT id, content FROM messages
		 WHERE role = 'assistant' AND (content LIKE '%下一步%' OR content LIKE '%已完成%')
		   AND length(content) BETWEEN 80 AND 1200
		 ORDER BY id DESC LIMIT 3`)
	if err != nil {
		t.Fatalf("取样失败: %v", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id int64
		var c string
		if err := rows.Scan(&id, &c); err != nil {
			t.Fatalf("扫描失败: %v", err)
		}
		n++
		g := ScanSummary(c)
		verdict := "正常（不降级）"
		if g.Hit() {
			verdict = "命中 ⇒ suspect=summary_injection（发送面降级）"
		}
		t.Logf("样本%d id=%d 字数=%d 判定=%s hits=%v", n, id, len([]rune(c)), verdict, g.Hits)
	}
	if n == 0 {
		t.Log("真库里没有符合取样条件的助手文本（进度型复盘）")
	}
}
