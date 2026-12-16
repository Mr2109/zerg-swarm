package api

import (
	"strings"
	"time"
)

// 片4 auto-steploop-yield：让路信号与安全点 helper（设计稿 v1.7 §6）。
// 信号真源 = Task.YieldRequested *atomic.Bool（nil-safe：nil 视为不让路）。
// 写=调度器短锁内 Store；读=步循环无锁 Load。

func taskYieldRequested(t *Task) bool {
	if t == nil || t.YieldRequested == nil {
		return false
	}
	return t.YieldRequested.Load()
}

// yieldAtStepTop —— 安全点①：步与步之间。
func yieldAtStepTop(t *Task) bool { return taskYieldRequested(t) }

// yieldAtRoundBoundary —— 安全点②：当前一步的 LLM 轮次边界（不打断正在生成的单次推理）。
func yieldAtRoundBoundary(t *Task) bool { return taskYieldRequested(t) }

// yieldSettleTask —— 让路结账：状态 queued + PreemptReason；
// 不计 attempt、不升 fail_count、不算降级、不落 paused；已完成步/Partial/工作树全部保留。
func yieldSettleTask(task *Task, step int, reason string) string {
	if task == nil {
		return ""
	}
	if strings.TrimSpace(reason) == "" {
		reason = "yield"
	}
	task.PreemptReason = reason
	task.applyStatus(StatusQueued, time.Now())
	return reason
}
