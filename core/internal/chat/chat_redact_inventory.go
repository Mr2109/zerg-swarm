package chat

// chat_redact_inventory.go — 摘要正文脱敏的**只读盘点**（压缩·07）。
//
// 病：脱敏只对**新入库**的摘要生效（硬约束：已有摘要不写回、不迁移）。那存量里到底有多少条
// 会命中？没有读数就只能靠猜。本文件给的就是这条读数 —— 只数，不改：
//
//	· 只 `SELECT`，没有任何 `UPDATE`/`INSERT`/`DELETE`（审查时看这一个文件的 SQL 就够）；
//	· **不返回 content**：盘点结果只有计数，原文连函数出口都不出（否则「盘点」本身成了泄漏面）；
//	· 目标行 = 摘要行（`【历史摘要】` / `【上下文摘要】` 前缀）—— 普通消息不参与统计，
//	  否则计数里混进用户正文的邮箱/内网地址，读数就不可比了。
//
// 判据：`TestRedactInventory_ReadOnlyCounts`（构造库：命中/不命中/非摘要行 三类各一条）。

import "github.com/Mr2109/zerg-swarm/core/internal/obs/redact"

// 摘要行的两个可识别前缀（**定义在各自的生产方**，这里只是读侧口径）：
//
//	【历史摘要】 chat 侧 `InsertSummaryMidFlagged` 拼的前缀
//	【上下文摘要】 loopcore 侧 `CompactSummaryMark`
//
// ✗ 不 import loopcore：chat 的测试 import loopcore，生产代码反向引会成环
// （redact_summary.go 的同一约束）。两个常量在此逐字重述，由 `summary_marks_test.go`
// 与两侧的生产常量对拍防漂移。
const (
	summaryMarkHistory = "【历史摘要】"
	summaryMarkContext = "【上下文摘要】"
)

// RedactInventory — 一次只读盘点的读数（**只有计数，没有原文**）。
type RedactInventory struct {
	Scanned   int            // 扫到的摘要行数（= 存量摘要总数）
	Sessions  int            // 覆盖的会话数
	HitRows   int            // 至少命中一类的摘要行数
	CleanRows int            // 零命中的摘要行数
	Hits      map[string]int // 逐类命中处数（token/home/internal_ip/email）
}

// RedactInventory — 只读盘点：把库里**已有**摘要逐行跑一遍脱敏，统计逐类命中数。
//
// 用途：新入库的摘要已经过脱敏；本函数回答的是「存量里还有多少条带着敏感串走遍全局」，
// 供是否要另行清洗的决策用。**不写库**。
func (s *ChatStore) RedactInventory() (RedactInventory, error) {
	out := RedactInventory{Hits: map[string]int{}}
	rows, err := s.db.Query(
		`SELECT session_id, content FROM messages
		  WHERE content IS NOT NULL
		    AND (content LIKE ? OR content LIKE ?)`,
		"%"+summaryMarkHistory+"%", "%"+summaryMarkContext+"%")
	if err != nil {
		return out, err
	}
	defer rows.Close()

	sessions := map[string]struct{}{}
	for rows.Next() {
		var sid, content string
		if err := rows.Scan(&sid, &content); err != nil {
			return out, err
		}
		out.Scanned++
		sessions[sid] = struct{}{}
		_, hits := redact.RedactSummaryText(content)
		if len(hits) == 0 {
			out.CleanRows++
			continue
		}
		out.HitRows++
		for k, n := range hits {
			out.Hits[k] += n
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.Sessions = len(sessions)
	return out, nil
}
