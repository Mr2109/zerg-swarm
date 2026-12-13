package api

// task_stall_notify.go —— 「任务停滞」提示（2026-12-13 Mr2109 拍板）。
//
// 病（当天实测）：任务干完了活却卡在 `queued`（A `audit-nonce` 就是：文件落了、测试过了、
// 我手工收件提交了，它自己始终 queued）⇒ 终态消息永远不发，**没人知道它卡着**。
// 同理 `retry/waiting_retry/paused` 长期不走，也是"系统自愈失败但无人知晓"。
//
// 治：非终态停留超时（15 分钟）或重派≥3 次 ⇒ 写一条 `__stall` 消息（与终态消息同一套 outbox
// 与幂等键）。每条任务**只发一次**（key 存在即跳过），✗ 不刷屏；进终态后自然不再出现。
//
// 为什么不是"每次重派都发"：重派是系统自愈的正常过程，发多了就没人看了 —— 通知只承载
// "需要人决策"的时刻。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	stallNotifyAfter       = 15 * time.Minute // 非终态停留多久算停滞
	stallNotifyRetries     = 3                // 或：重派次数达到多少
	stallNotifyRecentOnly  = 12 * time.Hour   // 只盯最近 12 小时建的任务（老账不刷屏）
	stallNotifyMaxPerSweep = 3                // 单次扫描最多发几条（防一次刷屏）
)

// shouldStallNotify —— 纯判据（单测钉住）：这个任务此刻该不该发停滞提示。
func shouldStallNotify(state string, age time.Duration, retries int) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "queued", "retry", "waiting_retry", "paused", "waiting":
	default:
		return false // 终态 / running 都不算（running 由 GAP-07 步滞留管）
	}
	return age >= stallNotifyAfter || retries >= stallNotifyRetries
}

// outboxKeyExists —— 该消息件是否已在 outbox（待投）或 sent（已投）。
func outboxKeyExists(key string) bool {
	dir := outboxDir()
	for _, sub := range []string{"", "sent", "failed"} {
		p := filepath.Join(dir, sub, key+".json")
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// emitStallNoticesOnce —— 扫一遍账上所有任务，给停滞的发一条（每条只发一次）。
// 调用方须**不持** s.mu（本函数内部加锁）。
func (s *MasterScheduler) emitStallNoticesOnce(now time.Time) int {
	s.mu.Lock()
	cands := make([]*Task, 0, len(s.queue)+len(s.waiting))
	cands = append(cands, s.queue...)
	for _, t := range s.waiting {
		cands = append(cands, t)
	}
	s.mu.Unlock()

	sent := 0
	for _, t := range cands {
		if t == nil || strings.TrimSpace(t.ID) == "" {
			continue
		}
		// ★ 只盯最近建的任务：老账（几天前的 paused/queued）不参与，否则一次扫出几十条刷屏
		//   （实测 2026-12-13：首次上线时 33 条，全是历史遗留）。
		if !t.CreatedAt.IsZero() && now.Sub(t.CreatedAt) > stallNotifyRecentOnly {
			continue
		}
		base := t.UpdatedAt
		if base.IsZero() {
			base = t.CreatedAt
		}
		age := time.Duration(0)
		if !base.IsZero() {
			age = now.Sub(base)
		}
		if !shouldStallNotify(string(t.Status), age, t.RetryCount) {
			continue
		}
		key := t.ID + "__stall"
		if outboxKeyExists(key) {
			continue // 已发过（幂等）
		}
		writeOutboxEntry(t, "stall", false, false, nil,
			[]string{fmt.Sprintf("停滞 %s（%s）· 重派 %d 次", age.Round(time.Minute), t.Status, t.RetryCount)},
			"")
		sent++
		if sent >= stallNotifyMaxPerSweep {
			break // 防一次刷屏：剩下的下一轮再发
		}
	}
	return sent
}
