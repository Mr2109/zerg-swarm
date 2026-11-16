package api

// task_reconcile.go —— 盘面 ↔ 账面对账（2026-11-16 Mr2109 定：「不管成功失败，任务不能消失」）。
//
// 为什么要它：调度器曾把件从队列**弹出**后因「会话槽位满」直接 continue（已修），
// 结果队列 67→61、history 一条没增、done 不动 —— 9 条任务**无痕消失**（盘上目录还在）。
// 修路径只解决「以后不丢」；已丢的与将来任何未知路径丢的，都需要一层对账兜底。
//
// 判据（只认事实，不猜）：
//   - 盘上 `<tasksRoot>/task-*` 目录 = 这任务**存在过**（派发时建目录）；
//   - 账（queue + running + history）里没有这个 id ⇒ 判定「丢件」；
//   - 丢件一律**收回队列**（status=queued），描述取目录里 report.md 首行，取不到就写明来源。
//
// ✗ 不删目录、✗ 不猜状态、✗ 不覆盖已有件。

import (
	"container/heap"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// reconcileTaskDirsLocked 对账并收回丢件（调用方须持 s.mu）。返回收回条数。
func (s *MasterScheduler) reconcileTaskDirsLocked() int {
	root := taskWorkRoot()
	ents, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	known := make(map[string]bool, len(s.queue)+len(s.running)+len(s.history))
	for _, t := range s.queue {
		known[t.ID] = true
	}
	for id := range s.running {
		known[id] = true
	}
	for id := range s.history {
		known[id] = true
	}
	recovered := 0
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "task-") {
			continue
		}
		id := e.Name()
		if known[id] {
			continue
		}
		desc := "（盘上有任务目录、账上无记录 ⇒ 对账收回）"
		if raw, rerr := os.ReadFile(filepath.Join(root, id, chatTaskReportName)); rerr == nil {
			for _, ln := range strings.SplitN(string(raw), "\n", 8) {
				if t := strings.TrimSpace(ln); t != "" && !strings.HasPrefix(t, "#") {
					desc = "（对账收回 · 原报告首行）" + truncateRunes(t, 80)
					break
				}
			}
		}
		task := &Task{
			ID:          id,
			Description: desc,
			Priority:    1,
			SliceID:     "recovered",
			Steps: []TaskStep{
				{Kind: "do", Text: "完成：从盘上目录恢复的任务（原记录丢失，先核实它是否已完成）"},
				{Kind: "check", Text: "验证：确认无重复工作，必要时取消"},
				{Kind: "done", Text: "收口：报告 文件:行 + 读数"},
			},
		}
		task.CreatedAt = time.Now()
		task.applyStatus(StatusQueued, time.Now())
		known[id] = true
		heap.Push(&s.queue, task)
		recovered++
		log.Printf("🩹 scheduler: 盘上任务 %s 不在账上 ⇒ 已收回队列（任务不消失）", id)
	}
	return recovered
}
