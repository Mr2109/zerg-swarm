package api

import (
	"strings"
	"time"
)

// 片3 auto-preempt-scheduler：档位 / aging / 让路策略表 / 闲置门（设计稿 v1.7 §4–§7）。
// 纯函数，供 dispatchLocked / 结账路径调用；不改 Decide 签名。

// normalizeTier —— 空/未知视为 P2（档缺省）。
func normalizeTier(tier string) string {
	switch strings.ToUpper(strings.TrimSpace(tier)) {
	case "P0":
		return "P0"
	case "P1":
		return "P1"
	case "P3":
		return "P3"
	default:
		return "P2"
	}
}

// tierRank —— P0=0 … P3=3（小者优先）。
func tierRank(tier string) int {
	switch normalizeTier(tier) {
	case "P0":
		return 0
	case "P1":
		return 1
	case "P3":
		return 3
	default:
		return 2
	}
}

// agingBumpsFor —— 队列等待每满 10 分钟升一档，封顶 P1（不升 P0）。
func agingBumpsFor(task *Task, now time.Time) int {
	if task == nil || task.CreatedAt.IsZero() {
		return 0
	}
	waited := now.Sub(task.CreatedAt)
	if waited < 10*time.Minute {
		return 0
	}
	return int(waited / (10 * time.Minute))
}

// effectiveTierRank —— 含 aging 的排序档位：原档位 - 升档数，最小 1（P1）。
func effectiveTierRank(task *Task, now time.Time) int {
	r := tierRank(task.Tier)
	r -= agingBumpsFor(task, now)
	if r < 1 {
		r = 1
	}
	return r
}

// PreemptPolicy —— 分级让路策略表：
//
//	在跑 P3 遇 P0/P1/P2 ⇒ yield-now（下一安全点停，回原档队首）
//	在跑 P2 遇 P0/P1   ⇒ yield-step（步间停）
//	其余（同级/低让高排队/P2 遇 P2/P3/P1遇P0等）⇒ queue（不打断，排队）
func PreemptPolicy(runningTier, incomingTier string) string {
	r, in := normalizeTier(runningTier), normalizeTier(incomingTier)
	switch r {
	case "P3":
		if in == "P0" || in == "P1" || in == "P2" {
			return "yield-now"
		}
	case "P2":
		if in == "P0" || in == "P1" {
			return "yield-step"
		}
	}
	return "queue"
}

// p0Cap —— P0 并发上限 = 名册里可达设备台数（全局一个上限；掉线不回收已超额，只停发新）。
func p0Cap(reachable int) int {
	if reachable < 1 {
		return 1
	}
	return reachable
}

// idleGate —— P3 启动条件：无 P0–P2 排队 && 该设备无 running && 该设备空闲 ≥60s。
func idleGate(highQueued int, deviceRunning int, idleFor time.Duration) bool {
	return highQueued == 0 && deviceRunning == 0 && idleFor >= 60*time.Second
}

// resumeStickyOrder —— 让路任务恢复时「尽量钉回原设备」：把 Task.Machine 候选前置（不改 Decide 签名）。
func resumeStickyOrder(task *Task, candidates []string) []string {
	if task == nil || strings.TrimSpace(task.Machine) == "" {
		return candidates
	}
	out := make([]string, 0, len(candidates))
	out = append(out, task.Machine)
	for _, c := range candidates {
		if c != task.Machine {
			out = append(out, c)
		}
	}
	return out
}
