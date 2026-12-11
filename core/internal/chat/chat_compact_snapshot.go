// chat_compact_snapshot.go —— 压缩**边界快照**（compaction boundary snapshot）。
//
// 一句话：一次**真压**（不是预压/failed）成功落盘后，落一行「压前长什么样 · 压掉了谁 · 尾巴从谁开始 ·
// 摘要落在哪一行 · 当时用了多少窗口」的**只读审计记录**，供事后回答「为什么压、压掉了什么」。
//
// 与既有件的关系（读侧先看这三条）：
//   - 已有 `messages.active/compacted` 只回答「现在谁不在上下文里」，答不了「这一刀切在哪、切之前是什么样」；
//   - 已有 `compact_journal.jsonl`（chat_compact_v2.go）只记 from/to/summary 三个 id，**没有**指纹、
//     没有完整丢弃集、没有 token 面，而且它在**状态目录**里（运维随手看不到、CLI 读不到）；
//   - 已有 `chat_obs.jsonl` 的三态事件是**观测流**（可能被轮转/清理）。
//
// ⇒ 本件是**存储面**上的第四件：一行一压，随 chat.db 一起备份，可被 `zerg chat compact-log` 只读查看。
//
// ★ 三条硬边界（写死，改本件前先读）：
//  1. **不改压缩算法**：本件只做「算指纹 + 读写表」；触发/阈值/布局/摘要一个字都不搬过来。
//  2. **best-effort 写**：快照写失败只记日志，**绝不**把一次成功的压缩判成失败（压缩结果优先）。
//  3. **不碰 `content`**：指纹只用 `id/role/content` 三个**读**字段；本件没有任何 UPDATE/写 messages 的语句。
//
// ★ 指纹口径（**可复算**是它存在的全部意义；读侧照此逐字复算）：
//
//	sha256( 对**压缩前活动消息**按入参顺序（= `ORDER BY timestamp, id`）逐条拼接 "id\tr o l e\tcontent\n" )
//
// 为什么不带 active/compacted/token_count：压缩后这三样都变了（软归档/摘要插入），带上就**复算不出来**；
// 而 `content` 在全流程里一个字节都不改（MarkCompacted 只翻标记）⇒ 用它可以事后从库里
// 「去掉摘要行 ⇒ 按 timestamp,id 排序」逐字节重建压前集合。用例 ① 就是照这条口径复算的。
package chat

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// CompactSnapshot —— 一行压缩边界快照（表 compact_snapshots 的内存形态）。
//
// 字段与任务的验收表逐字对应：session_id · at · pre_fingerprint · dropped_ids ·
// kept_tail_from_id · summary_row_id · used/avail tokens。
type CompactSnapshot struct {
	ID              int64   `json:"id"`                // 快照行自身 id（自增 · 只读面用它排序）
	SessionID       string  `json:"session_id"`        // 会话
	At              float64 `json:"at"`                // 压缩落盘时刻（unix 秒 · 与 journal 同一时钟）
	TriggerReason   string  `json:"trigger_reason"`    // token_budget / manual / error_recovery
	PreFingerprint  string  `json:"pre_fingerprint"`   // 压前消息集 sha256（口径见文件头）
	PreMessageCount int     `json:"pre_message_count"` // 压前活动消息条数
	DroppedIDs      []int64 `json:"dropped_ids"`       // 本次真被软归档的消息 id（升序）
	KeptTailFromID  int64   `json:"kept_tail_from_id"` // 保留尾巴的**起点** id（0 = 压完没有尾巴）
	SummaryRowID    int64   `json:"summary_row_id"`    // 本次插入的摘要行 id（= messages.id）
	TokensUsed      int     `json:"tokens_used"`       // 压前活动消息 token（与阈值同一估算器）
	TokensAvail     int     `json:"tokens_avail"`      // 当时可用窗口（CompactThresholdReadout.Avail）
}

// CompactFingerprint —— 压前消息集指纹（口径见文件头，**顺序敏感**）。
//
// 入参就是 MaybeCompact 收到的那串消息（调用方传压缩前快照，不要传压缩后的库读结果）。
func CompactFingerprint(msgs []*Message) string {
	h := sha256.New()
	for _, m := range msgs {
		if m == nil {
			continue
		}
		fmt.Fprintf(h, "%d\t%s\t%s\n", m.ID, m.Role, m.Content)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// compactKeptTailFromID —— 保留尾巴的起点 id。
//
// 口径：在被压段**之后**、且**不在本次丢弃集里**的第一条消息 id。
// 为什么不是 `toID+1`：约束守卫会从待压段里剔掉 must_survive 承载消息（`compactDropMessages`），
// 此时 from..to 区间里会出现「没被丢的空洞」——尾巴的语义是「第一个仍然留在上下文里的后继」。
// 压完后面没有消息 ⇒ 0（= 没有尾巴；0 与「不知道」不同义：这里 0 就是测到的 0）。
func compactKeptTailFromID(msgs []*Message, dropped []int64) int64 {
	if len(msgs) == 0 || len(dropped) == 0 {
		return 0
	}
	drop := make(map[int64]struct{}, len(dropped))
	for _, id := range dropped {
		drop[id] = struct{}{}
	}
	lastDropped := -1
	for i, m := range msgs {
		if _, ok := drop[m.ID]; ok {
			lastDropped = i
		}
	}
	if lastDropped < 0 {
		return 0 // 丢弃集与入参不相交（不该发生；返回 0 而不是瞎指一条）
	}
	for i := lastDropped + 1; i < len(msgs); i++ {
		if _, dropped := drop[msgs[i].ID]; !dropped {
			return msgs[i].ID
		}
	}
	return 0
}

// InsertCompactSnapshot — 落一行快照（只 INSERT；不 UPDATE 任何既有表）。
//
// ★ best-effort 的**落点**在调用方（chat_compact_v2.go）：本函数返回 error 是为了让人面日志能说清
// 原因，调用方只记日志、不改变压缩结论。
func (s *ChatStore) InsertCompactSnapshot(rec CompactSnapshot) error {
	if strings.TrimSpace(rec.SessionID) == "" {
		return fmt.Errorf("chat: 压缩快照缺 session_id")
	}
	if strings.TrimSpace(rec.PreFingerprint) == "" {
		return fmt.Errorf("chat: 压缩快照缺 pre_fingerprint")
	}
	dropped := make([]string, 0, len(rec.DroppedIDs))
	for _, id := range rec.DroppedIDs {
		dropped = append(dropped, strconv.FormatInt(id, 10))
	}
	_, err := s.db.Exec(
		`INSERT INTO compact_snapshots(session_id, at, trigger_reason, pre_fingerprint, pre_message_count,
		   dropped_ids, dropped_count, kept_tail_from_id, summary_row_id, tokens_used, tokens_avail)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.SessionID, rec.At, rec.TriggerReason, rec.PreFingerprint, rec.PreMessageCount,
		strings.Join(dropped, ","), len(rec.DroppedIDs), rec.KeptTailFromID, rec.SummaryRowID,
		rec.TokensUsed, rec.TokensAvail,
	)
	if err != nil {
		return fmt.Errorf("chat: 写压缩快照失败: %w", err)
	}
	return nil
}

// ListCompactSnapshots — 读某会话的**全部**快照（按时间序：at 升序，同刻按行 id 升序）。
//
// 无快照 ⇒ 空切片 + nil error（「没有」不是错误；三态的判法在命令面）。
func (s *ChatStore) ListCompactSnapshots(sessionID string) ([]CompactSnapshot, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, at, trigger_reason, pre_fingerprint, pre_message_count,
		        dropped_ids, kept_tail_from_id, summary_row_id, tokens_used, tokens_avail
		 FROM compact_snapshots WHERE session_id = ? ORDER BY at ASC, id ASC`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("chat: 读压缩快照失败: %w", err)
	}
	defer rows.Close()
	out := make([]CompactSnapshot, 0, 4)
	for rows.Next() {
		var (
			rec     CompactSnapshot
			dropped string
		)
		if err := rows.Scan(&rec.ID, &rec.SessionID, &rec.At, &rec.TriggerReason, &rec.PreFingerprint,
			&rec.PreMessageCount, &dropped, &rec.KeptTailFromID, &rec.SummaryRowID,
			&rec.TokensUsed, &rec.TokensAvail); err != nil {
			return nil, fmt.Errorf("chat: 压缩快照扫描失败: %w", err)
		}
		rec.DroppedIDs = parseDroppedIDs(dropped)
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("chat: 压缩快照读取中断: %w", err)
	}
	return out, nil
}

// parseDroppedIDs —— `dropped_ids` 文本列 → []int64（脏值跳过，不静默改数）。
func parseDroppedIDs(s string) []int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return []int64{}
	}
	parts := strings.Split(s, ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			continue
		}
		out = append(out, id)
	}
	return out
}
