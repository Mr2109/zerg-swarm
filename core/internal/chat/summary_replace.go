package chat

// summary_replace.go — 压缩·06：摘要**替换**而非叠加。
//
// 三条不变量（本文件是唯一实现处）：
//  1. **发送面只认最新一份摘要**：即使库里有历史遗留的多条 active 摘要（老版本写的），
//     GetActiveMessages 也只放行 id 最大的那一条（newestSummaryOnly）⇒ 上下文里永远只有一段摘要。
//  2. **旧摘要只标不删**：MarkOldSummariesCompacted 打 active=0 / compacted=1 / superseded=1；
//     行与 content 一个字节都不动（库是证据面，session_search 仍可取回）。
//  3. **新摘要吸收旧摘要**：摘要器的输入里带一条【历史摘要】旧文＋「整体重写一份」的口径，
//     而不是把旧摘要当成普通对话消息并列拼进待压缩段（那会滚雪球）。
//
// 为什么读侧还要兜一层（第 1 条）：写侧标记只覆盖「本次压缩看得到」的那些旧摘要；
// 老库升级、并发写入、或单条压缩中途失败都可能留下多条 active 摘要 ⇒ 读侧兜底才是硬保证。

import (
	"database/sql"
	"strings"
)

const (
	// summaryMarker — 摘要消息的角色前缀（llama-server 要求 system 唯一且在开头 ⇒ 摘要走 role=user/assistant）
	summaryMarker = "【历史摘要】"

	// summaryRewriteInstruction — 交给摘要器的口径：**重写一份**，不是拼接/叠加两份。
	summaryRewriteInstruction = "（已有摘要内容如下，请整体重写一份：吸收其中仍成立的要点，把已完成项归入已完成；" +
		"不得把旧摘要原文并列拼接或叠加输出。新摘要必须自身完整、可单独阅读。）"

	// summaryReplaceLogFmt — 摘要替换日志（压缩·06 验收口径，逐字）
	summaryReplaceLogFmt = "📝 摘要替换：旧 %d → 新 %d（旧标 superseded）"
)

// isSummaryMessage — 是不是摘要消息（只看角色前缀，不看 role 字段）。
func isSummaryMessage(m *Message) bool {
	return m != nil && strings.HasPrefix(m.Content, summaryMarker)
}

// newestSummaryOnly — 只保留**最新一份**摘要（id 最大者）参与发送面，其余摘要消息一律滤掉。
// 非摘要消息按原序保留。没有摘要 ⇒ 原样返回（不复制、不改序）。
func newestSummaryOnly(msgs []*Message) []*Message {
	newest := int64(-1)
	for _, m := range msgs {
		if isSummaryMessage(m) && m.ID > newest {
			newest = m.ID
		}
	}
	if newest < 0 {
		return msgs
	}
	out := make([]*Message, 0, len(msgs))
	for _, m := range msgs {
		if isSummaryMessage(m) && m.ID != newest {
			continue
		}
		out = append(out, m)
	}
	return out
}

// LatestActiveSummaryText — 取本会话**最新一份**仍 active 的摘要：返回 (id, 去掉前缀的正文)。
// excludeID > 0 时排除该行（本次刚插入的新摘要）。没有 ⇒ (0, "")。
func (s *ChatStore) LatestActiveSummaryText(sessionID string, excludeID int64) (int64, string) {
	var id int64
	var content string
	err := s.db.QueryRow(
		`SELECT id, COALESCE(content, '') FROM messages
		 WHERE session_id = ? AND active = 1 AND id <> ?
		   AND content LIKE '【历史摘要】%'
		 ORDER BY id DESC LIMIT 1`, sessionID, excludeID).Scan(&id, &content)
	if err != nil {
		if err != sql.ErrNoRows {
			return 0, ""
		}
		return 0, ""
	}
	return id, strings.TrimPrefix(content, summaryMarker)
}

// withPriorSummary — 把旧摘要作为摘要器输入的**第一条**（带角色前缀 ⇒ 摘要器认得出它是旧摘要，
// 不会当普通对话再压一遍），并附「整体重写一份」的指令；源对话里如果还夹着摘要消息则剔除
// （避免同一份内容在输入里出现两次）。
//
// 没有旧摘要时原样返回（首次压缩的输入逐字节不变）。
func withPriorSummary(in []map[string]any, oldID int64, oldText string) []map[string]any {
	if oldText == "" {
		return in
	}
	out := make([]map[string]any, 0, len(in)+1)
	out = append(out, map[string]any{
		"role":    "system",
		"content": summaryMarker + summaryRewriteInstruction + "\n" + oldText,
	})
	for _, m := range in {
		if c, _ := m["content"].(string); strings.HasPrefix(c, summaryMarker) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// pendingSummaryIDs — 本会话里**还没标过** superseded 的旧摘要 id（本次压缩将标的那批）。
//
// 为什么要单独查：落在本次压缩区间里的旧摘要会先被 MarkCompactedRange 标成 active=0，
// 而 activeSummaryIDs 只查 active=1 ⇒ 会漏掉它；只标 active 的那批旧摘要就永远拿不到 superseded 标记。
func (s *ChatStore) pendingSummaryIDs(sessionID string, keepID int64) []int64 {
	rows, err := s.db.Query(
		`SELECT id FROM messages WHERE session_id = ? AND id <> ?
		   AND content LIKE '【历史摘要】%' AND COALESCE(superseded, 0) = 0
		 ORDER BY id`, sessionID, keepID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// mergeIDs — 合并两组 id（去重、保序）。
func mergeIDs(a, b []int64) []int64 {
	seen := make(map[int64]struct{}, len(a)+len(b))
	out := make([]int64, 0, len(a)+len(b))
	for _, id := range append(append([]int64{}, a...), b...) {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
