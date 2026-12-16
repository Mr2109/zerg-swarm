// chat_search_index_drift.go — 对话检索索引漂移守卫（检测 + 补齐 · T4 L3）
//
// ★ 为什么需要（实测 2026-11 本地库）：messages 8105 行 / messages_fts 8094 行 ⇒ 11 条消息**在表里、
//   不在倒排里**，而 `zerg chat search` 的正门是 FTS5 MATCH ⇒ ≥3 字查询对那 11 条**永久漏检**，
//   且没有任何报错（查询侧只会在「零命中且含 CJK」时降级 LIKE，命中被 LIKE 兜回来纯属运气）。
//   索引写入是**应用层**做的（触发器在 modernc 不稳，见 AddMessage / UpdateMessage / DeleteMessage），
//   写入路径上任何一次 `_ = s.db.Exec(...)` 静默失败就会留下这种「有行无索引」的洞 ⇒ 需要可现读的守卫。
//
// 口径（✗ 不另立第二套）：漂移 = `messages.rowid` 差集 `messages_fts.rowid`，即「messages 有而 fts 没有」。
//   注意 messages.content 为空串的消息 AddMessage 会**故意**不写 FTS（见 chat_message.go），它们在差集口径下
//   同样算漂移；补齐时一并插入空内容行（trigram 对空串不产 token，零检索副作用），
//   这样「补齐后漂移归零」是可断言的不变式，不必为一条特例在查询里开口子。
//
// 边界：只做检测与补齐，✗ 重建 bigram 表、✗ 动 SearchMessages 的 LIKE 分流、✗ 碰 memory / cmd 层。

package chat

import "fmt"

// missingFTSRowsClause — 漂移谓词（检测与补齐**共用同一段 SQL**：两处口径若漂开，
// 「补齐后 drift 归零」就会变成假断言——这是本文件唯一的强约束）。
const missingFTSRowsClause = ` NOT IN (SELECT rowid FROM messages_fts)`

// IndexDrift — 索引漂移条数：messages 里有、messages_fts 里没有的消息条数（0 = 索引全覆盖）。
// 只读、单条 count(*)（走 messages 主键 / fts rowid），代价与消息数同阶，可放进启动自检或 `zerg chat` 诊断面。
func (s *ChatStore) IndexDrift() (int, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("chat: 索引漂移检测失败: store 未打开")
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM messages WHERE rowid` + missingFTSRowsClause).Scan(&n); err != nil {
		return 0, fmt.Errorf("chat: 索引漂移检测失败: %w", err)
	}
	return n, nil
}

// RepairIndex — 补齐索引漂移：把 messages 中缺索引的行按 rowid 原样补进 messages_fts（返回补齐条数）。
// 单事务；已有索引行一条不碰（✗ 不 DROP / ✗ 不重建），因此可反复调用（幂等：无漂移时返回 0、零写）。
// 提交后**复检**一次漂移，把「补齐了几条」按实测差值回报，而不是按执行计划猜。
func (s *ChatStore) RepairIndex() (int, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("chat: 索引补齐失败: store 未打开")
	}
	before, err := s.IndexDrift()
	if err != nil {
		return 0, err
	}
	if before == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("chat: 索引补齐开事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // 提交后为 no-op
	if _, err := tx.Exec(
		`INSERT INTO messages_fts(rowid, content) SELECT rowid, COALESCE(content, '') FROM messages WHERE rowid` + missingFTSRowsClause,
	); err != nil {
		return 0, fmt.Errorf("chat: 索引补齐失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("chat: 索引补齐提交失败: %w", err)
	}
	after, err := s.IndexDrift()
	if err != nil {
		return 0, err
	}
	fixed := before - after
	if after > 0 {
		return fixed, fmt.Errorf("chat: 索引补齐后仍有 %d 条缺失（补齐 %d 条）", after, fixed)
	}
	return fixed, nil
}
