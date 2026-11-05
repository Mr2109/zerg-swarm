// chat_compact_log_handler.go —— 压缩**边界快照**的只读 HTTP 面（压缩·04）。
//
// GET /api/chat/sessions/{id}/compact-log
//
// 一句话：把 `compact_snapshots` 表里该会话的行**原样**列出来（按时间序），供 `zerg chat compact-log`
// 渲染。三态（与命令面同一口径，判据在两侧都钉）：
//
//	会话不存在           ⇒ 404（命令面落 **8**，同 `chat model` 的 not_found 档）
//	会话在、快照 0 行    ⇒ 200 + `count:0` + `items:[]`（**不是错误**：没压过就是没压过）
//	会话在、快照 N 行    ⇒ 200 + 按 at 升序的 items
//
// ★ 只读：本文件只有一个 `SELECT` 面（store 侧 `ListCompactSnapshots`），不写库、不改压缩状态、
// 不触发送面。`?limit=` 不收 —— 快照一行一压，量级小；截断会让「为什么压」这个问题少一半证据。
//
// ★ 压缩·07 增：`?redact-inventory=1` —— **摘要脱敏存量盘点**（同一路由的第二模）。
// 见 `ChatCompactLogHandler` 的说明。
package api

import (
	"fmt"
	"net/http"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/obs/redact"
)

// ChatCompactLogHandler — GET /api/chat/sessions/{id}/compact-log
//
// ★ `?redact-inventory=1` —— 同一路由上的**只读盘点**模式（压缩·07）：
//
//	不说会话（命令面打 `-` 占位 id）、只扫摘要行、只回计数（**不回原文**）：
//	{"scanned":N,"sessions":M,"hit_rows":X,"clean_rows":Y,"hits":{kind:count},"total":K}
//
//	为什么复用这条路由：它是压缩的**审计面**，而「存量摘要里还有多少敏感串」是同一族的
//	读数；新开一条路径要动端点表/注册数/文档三处，收益不抵风险。
func (h *ChatHandlers) ChatCompactLogHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("redact-inventory") == "1" {
		inv, err := h.store.RedactInventory()
		if err != nil {
			writeChatError(w, http.StatusInternalServerError, fmt.Errorf("chat: 摘要脱敏盘点失败: %w", err))
			return
		}
		writeChatJSON(w, http.StatusOK, map[string]any{
			"scanned":    inv.Scanned,
			"sessions":   inv.Sessions,
			"hit_rows":   inv.HitRows,
			"clean_rows": inv.CleanRows,
			"hits":       inv.Hits,
			"total":      redact.SummaryHitTotal(inv.Hits),
			"note":       "只读盘点：只出计数，不出原文；存量不回写",
		})
		return
	}
	id := chiURLParam(r, "id")
	if id == "" {
		writeChatError(w, http.StatusBadRequest, fmt.Errorf("chat: 会话 id 必填"))
		return
	}
	// 先证存在：与 `chat compact-reset` 同样的坑 —— 「读不到会话」不许伪装成「没有压缩记录」。
	if _, err := h.store.GetSession(id); err != nil {
		writeChatError(w, http.StatusNotFound, fmt.Errorf("chat: session %s not found: %w", id, err))
		return
	}
	snaps, err := h.store.ListCompactSnapshots(id)
	if err != nil {
		writeChatError(w, http.StatusInternalServerError, fmt.Errorf("chat: 读压缩快照失败: %w", err))
		return
	}
	items := snaps
	if items == nil {
		items = []chat.CompactSnapshot{} // 恒数组（✗ null）：空表是「没压过」，不是「读不到」
	}
	writeChatJSON(w, http.StatusOK, map[string]any{
		"session_id": id,
		"count":      len(items),
		"items":      items,
	})
}
