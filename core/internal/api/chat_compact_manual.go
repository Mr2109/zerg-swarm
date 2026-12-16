// chat_compact_manual.go — 【压缩·15】`zerg chat compact` 的主控面（2026-11-05）
//
// 两条铁律（与 task-1793478621515815000 逐条对齐）：
//
//	① **先算后写**：`dry_run` 缺省为 true ⇒ 只跑 `chat.PlanCompact`（纯读数、零写），
//	   人面拿到的「原 N 条 / 预计压到 M 条 / 释放 ≈ T tokens」与真写面同一份账；
//	② **只影响发送面**：真压**只经既有单一入口** `store.MaybeCompact(..., force=true)` ——
//	   它写的是 `messages.pruned_content`（发送面视图）、软归档标记与摘要行，
//	   `messages.content` 一个字节都不改。压完本件**抽一条回读**、比 sha256 证明存储面没动。
//
// ✗ 本件不实现任何压缩算法、不新造第二个压缩入口、不碰阈值/分段。
package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// ChatCompactHandler — POST /api/chat/sessions/{id}/compact
//
// 请求体（可省）：{"dry_run": true|false} —— 缺省 true（干跑）。
// 响应：{ok, session_id, dry_run, plan{...}, compacted, after{messages,tokens}, readback{...}, error}
func (h *ChatHandlers) ChatCompactHandler(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chiURLParam(r, "id"))
	if id == "" {
		writeChatError(w, http.StatusBadRequest, fmt.Errorf("chat compact: 会话 id 必填"))
		return
	}
	dryRun := true
	if r.Body != nil && r.ContentLength != 0 {
		var req struct {
			DryRun *bool `json:"dry_run"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeChatError(w, http.StatusBadRequest, fmt.Errorf("chat compact: 请求体不是合法 JSON：%w", err))
			return
		}
		if req.DryRun != nil {
			dryRun = *req.DryRun
		}
	}

	se, err := h.store.GetSession(id)
	if err != nil || se == nil {
		// ★ 会话不存在按 404 报：CLI 侧据此落 8（blocked），✗ 不许读成「无需压缩」的假绿。
		writeChatError(w, http.StatusNotFound, fmt.Errorf("chat compact: 会话 %s 不存在：%v", id, err))
		return
	}
	msgs, err := h.store.GetActiveMessages(id)
	if err != nil {
		writeChatError(w, http.StatusInternalServerError, fmt.Errorf("chat compact: 读消息失败：%w", err))
		return
	}

	plan := chat.PlanCompact(msgs, se.Model, "", "")
	resp := map[string]any{"ok": true, "session_id": id, "dry_run": dryRun, "plan": plan}
	if dryRun {
		writeChatJSON(w, http.StatusOK, resp)
		return
	}

	if h.infer == nil {
		// ✗ 缺摘要器就不写：只归档不落摘要 = 中段从发送面消失却没有替代品。
		writeChatError(w, http.StatusServiceUnavailable,
			fmt.Errorf("chat compact: 摘要器未接（infer=nil）⇒ 拒绝写入"))
		return
	}

	did, cerr := h.store.MaybeCompact(r.Context(), id, se.Model, msgs,
		chat.LinguaFn(), chat.SummarizeWithInfer(h.infer, id, se.Model), true)
	resp["compacted"] = did
	if cerr != nil {
		// ✗ 不谎报成功：压了半截也照实带回原文错误，由人面判退码。
		resp["error"] = cerr.Error()
	}

	if after, aerr := h.store.GetActiveMessages(id); aerr == nil {
		ap := chat.PlanCompact(after, se.Model, "", "")
		resp["after"] = map[string]any{"messages": ap.MessagesBefore, "tokens": ap.TokensBefore}
	}

	// 抽检：中段第一条的**原文**压后还在不在、字节变没变。
	if did && plan.FirstMiddleID != 0 {
		if rows, rerr := h.store.ListMessagesByID(plan.FirstMiddleID); rerr == nil && len(rows) > 0 {
			now := compactSHA256(rows[0].Content)
			resp["readback"] = map[string]any{
				"message_id": plan.FirstMiddleID,
				"sha256":     now,
				"unchanged":  now == plan.FirstMiddleSHA,
				"prefix":     compactPrefix(rows[0].Content, 60),
			}
		}
	}
	writeChatJSON(w, http.StatusOK, resp)
}

// compactSHA256 — 原文指纹（与 `shasum -a 256` 同形：小写十六进制）。
func compactSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// compactPrefix — 回读片段（人面复述用；跑马灯不参与判定）。
func compactPrefix(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n]) + "…"
}
