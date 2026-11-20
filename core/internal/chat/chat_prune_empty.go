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
	return int(n), nil
}
