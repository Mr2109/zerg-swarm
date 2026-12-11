package main

// task_group.go —— 任务「归组」单一真源（Mr2109 定 · 2026-11-22）。
//
// 病：跑过但没成功的任务（paused / waiting_retry / failed）一重排队，status 就与首跑件同是
// `queued` ⇒ 799 条队列里人眼分不清「跑过 N 次没成」与「从未跑过」。
//
// 口径（写死）：
//   - 终态成功（done）⇒ 「✅ 完成」
//   - 跑过且未成功：状态 ∈ {paused, failed, waiting_retry}，或 attempt>0（重派过），或 fail_reason 非空
//     ⇒ 「🔁 失败 / 待续」
//   - 其余（queued 且 attempt==0 且无 fail_reason）⇒ 「待跑」
//   - cancelled/terminated ⇒ 「已撤销」（不混进上面三组）
//
// 「跑过」的证据不新造字段：`attempt`（重派次数）与 `fail_reason` 都是既有持久化面。

import "strconv"

const (
	taskGroupRetry   = "🔁 失败 / 待续"
	taskGroupPending = "待跑"
	taskGroupDone    = "✅ 完成"
	taskGroupVoided  = "已撤销"
)

// taskGroupOf —— 由 status / attempt / fail_reason 三个既有字段判组。
func taskGroupOf(status, attempt, failReason string) string {
	switch status {
	case "done":
		return taskGroupDone
	case "cancelled", "terminated":
		return taskGroupVoided
	case "paused", "failed", "waiting_retry":
		return taskGroupRetry
	}
	if n, err := strconv.Atoi(attempt); err == nil && n > 0 {
		return taskGroupRetry
	}
	if failReason != "" && failReason != "-" {
		return taskGroupRetry
	}
	return taskGroupPending
}

// taskGroupRank —— 排序权重：失败的排最前（最需要人处理），其次待跑，再完成，最后撤销。
func taskGroupRank(g string) int {
	switch g {
	case taskGroupRetry:
		return 0
	case taskGroupPending:
		return 1
	case taskGroupDone:
		return 2
	}
	return 3
}
