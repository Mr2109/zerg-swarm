package chat

import (
	"fmt"
	"time"
)

// PruneEmptySessions —— 删掉「一条消息都没有」的会话（对话-卫生-2516）。
//
// 病灶：`chat new` 一建就落库（实测曾 195/249 个是空壳），列表被空壳灌满，
// 真正有内容的会话反而被挤到后面。
//
// 参数 olderThanSec > 0 ⇒ 只清「创建超过这么久」的空壳（避免与正在用但还没写消息的会话打架）；
// = 0 ⇒ 全清（测试/手工清理用）。
func (s *ChatStore) PruneEmptySessions(olderThanSec float64) (int, error) {
	// 2026-12-06（任务 1795017418119859000 · 先备份再删）：VACUUM INTO 出一致副本；
	// 备份失败 ⇒ 整个 prune 不执行（宁可不删，不带着没备份的库删）。
	bakPath := ""
	if p := ResolveChatDBPath(); p != "" && p != ":memory:" {
		bakPath = fmt.Sprintf("%s.bak-%s", p, time.Now().Format("20060102-150405"))
		if _, err := s.db.Exec("VACUUM INTO ?", bakPath); err != nil {
			return 0, fmt.Errorf("chat: prune 备份失败（未删任何会话）: %w", err)
		}
	}
	q := `DELETE FROM sessions WHERE id NOT IN (SELECT DISTINCT session_id FROM messages WHERE session_id IS NOT NULL AND session_id != '')`
	var args []any
	if olderThanSec > 0 {
		q += ` AND created_at < ?`
		args = append(args, float64(time.Now().Unix())-olderThanSec)
	}
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return 0, fmt.Errorf("chat: prune empty sessions: %w", err)
	}
	n, _ := res.RowsAffected()
	// 删后核对：残留必须为 0（否则如实报错，不谎报成功）。
	var left int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE id NOT IN (SELECT DISTINCT session_id FROM messages WHERE session_id IS NOT NULL AND session_id != '')`).Scan(&left); err != nil {
		return int(n), fmt.Errorf("chat: prune 后核对失败: %w", err)
	}
	if left != 0 {
		return int(n), fmt.Errorf("chat: prune 后仍有 %d 个空会话残留（备份 %s）", left, bakPath)
	}
	return int(n), nil
}
