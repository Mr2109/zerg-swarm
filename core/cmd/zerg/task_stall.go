package main

import (
	"fmt"
	"time"
)

// taskStallThreshold —— 判「任务卡死」的心跳过期阈值。
//
// 取 5 分钟：与 chat 轮次租约的 stalled 口径同量级（那边是同一次心跳的判定语义），
// 避免"对话判卡死、任务还报在跑"两套尺度。
const taskStallThreshold = 5 * time.Minute

// taskStallNote —— 任务的**停滞判定**（GAP-20261126-04）。
//
// 病：`HeartbeatAt` 一直在写（master_scheduler.go:1102 领取时写、步级 276），
// 但**没有任何一处拿它做过期比较** ⇒ 任务空转后状态机仍显示 running，只能靠重启清。
// 治：判据收成一个纯函数，供 `task ls` / `task show` 的展示层直接调用。
//
// 口径：
//   - 只对 `running` 判（其它态本来就不该有心跳）
//   - 心跳为空 ⇒ 报 `stalled(no-heartbeat)`（有 running 却从没心跳，本身就是异常）
//   - 未过期 ⇒ 空串（✗ 不许印 0 分钟噪音）
func taskStallNote(now time.Time, status string, hb *time.Time) string {
	if status != "running" {
		return ""
	}
	if hb == nil || hb.IsZero() {
		return "stalled(no-heartbeat)"
	}
	idle := now.Sub(*hb)
	if idle < taskStallThreshold {
		return ""
	}
	mins := int(idle / time.Minute)
	return fmt.Sprintf("stalled(%dm)", mins)
}

// taskStallNoteISO —— 同上，但心跳是接口来的 **RFC3339 串**（`heartbeat_at`）。
//
// 为什么单独一层：任务行是 `map[string]string`（接口原文），解析失败不是错误而是"没读数"——
// 那种情况按 `no-heartbeat` 报（running 却没有可读心跳，本身就是异常），✗ 不许静默当新鲜。
func taskStallNoteISO(status, hbISO string, now time.Time) string {
	if status != "running" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, hbISO)
	if err != nil || t.IsZero() {
		return "stalled(no-heartbeat)"
	}
	return taskStallNote(now, status, &t)
}

// timeNowFn —— 取当前时刻（测试可替换的接缝；生产恒真）。
var timeNowFn = time.Now
