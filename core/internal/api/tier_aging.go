package api

import (
	"log"
	"sync/atomic"
	"time"
)

// 片3 接线：排队等待 aging —— 在 dispatchDecideLocked 开头刷新每件排队任务的 AgingBumps 并记日志。
// 只更新 AgingBumps（持久 tier 不变；effectiveTierRank 在排序/让路判断时再算）。
func (s *MasterScheduler) refreshAgingLocked(now time.Time) {
	for _, t := range s.queue {
		if t == nil || t.Status != StatusQueued {
			continue
		}
		b := agingBumpsFor(t, now)
		if b > t.AgingBumps {
			t.AgingBumps = b
			log.Printf("⏳ scheduler: task %s aging 升档 bumps=%d（原档 %s ⇒ 有效 P%d）", t.ID, b, normalizeTier(t.Tier), effectiveTierRank(t, now))
		}
	}
}

// 片3 接线：分级让路 —— 在跑任务 vs 队列里的新任务按 PreemptPolicy 判定；
// 需让路 ⇒ 置 Task.YieldRequested=true（片4 step_loop 在两个安全点读它结账回队列）。
func (s *MasterScheduler) applyPreemptPolicyLocked() {
	if len(s.running) == 0 || len(s.queue) == 0 {
		return
	}
	for _, rt := range s.running {
		if rt == nil {
			continue
		}
		for _, qt := range s.queue {
			if qt == nil || qt.Status != StatusQueued || qt.ID == rt.ID {
				continue
			}
			if PreemptPolicy(rt.Tier, qt.Tier) == "queue" {
				continue
			}
			if rt.YieldRequested == nil {
				rt.YieldRequested = &atomic.Bool{}
			}
			if !rt.YieldRequested.Load() {
				rt.YieldRequested.Store(true)
				rt.PreemptReason = "preempt:" + normalizeTier(qt.Tier)
				log.Printf("✋ scheduler: task %s（%s）为 task %s（%s）让路 ⇒ YieldRequested=true", rt.ID, normalizeTier(rt.Tier), qt.ID, normalizeTier(qt.Tier))
			}
			break
		}
	}
}
