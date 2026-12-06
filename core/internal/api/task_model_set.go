package api

import (
	"container/heap"
	"fmt"
	"log"
	"strings"
)

// SetTaskModel 改任务的派发模型（GAP-20261206-04 · Mr2109 2026-12-06 定）。
//
// 口径：
//
//	① 准入：排队 / 在跑 / 暂停态可改；已终态（done/cancelled/…) 拒（要重跑先 task retry）；
//	② 落盘走与 SetPriority 同一条 saveTasksLockedAt，改完即持久化——**不手改账**；
//	③ 在跑任务改了只影响下次派发（本轮已发出的请求不受影响），日志明说。
func (s *MasterScheduler) SetTaskModel(taskID, model string) error {
	model = strings.TrimSpace(model)
	if model == "" {
		return fmt.Errorf("缺 --model（要一个模型名，如 qwen4-35b）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, t := range s.queue {
		if t.ID == taskID {
			t.Model = model
			heap.Fix(&s.queue, i)
			if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
				return fmt.Errorf("模型落盘失败: %w", err)
			}
			log.Printf("🧭 scheduler: task %s model → %s（在队）", taskID, model)
			return nil
		}
	}
	if t, ok := s.running[taskID]; ok {
		t.Model = model
		if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
			return fmt.Errorf("模型落盘失败: %w", err)
		}
		log.Printf("🧭 scheduler: task %s model → %s（在跑 · 生效于下次派发）", taskID, model)
		return nil
	}
	if t, ok := s.history[taskID]; ok {
		switch t.Status {
		case "paused", "queued":
			t.Model = model
			if err := saveTasksLockedAt(s.persistPath, s.queue, s.running, s.history, s.waiting); err != nil {
				return fmt.Errorf("模型落盘失败: %w", err)
			}
			log.Printf("🧭 scheduler: task %s model → %s（%s · retry 后生效）", taskID, model, t.Status)
			return nil
		default:
			return fmt.Errorf("任务已终态（%s）⇒ 改模型没有意义（要重跑先 task retry）", t.Status)
		}
	}
	return fmt.Errorf("任务 %s 不在队列/在跑/历史里（先 task show 核 id）", taskID)
}
