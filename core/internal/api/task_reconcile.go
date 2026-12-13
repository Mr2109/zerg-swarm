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
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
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
	// ★ 2026-12-14（实测「假删」）：`task rm` 只摘账不删目录 ⇒ 每次启动/周期对账把件收回
	//   （一次 rm 13 条，重启回来 4 条 running）。墓碑 = 删除时落的一行 id；
	//   对账见到墓碑**一律不收**（目录可能因权限没删掉，但账绝不会复活）。
	tombs := loadTaskTombstones()
	recovered := 0
	for _, e := range ents {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "task-") {
			continue
		}
		// ★ 2026-11-21：`task reset` 会把旧目录改名为 `<原id>.reset-<yyyymmdd-hhmmss>` 留档。
		//   对账器原先把它当「盘上有目录、账上无记录」⇒ 每 reset 一次就造一条 paused 垃圾任务
		//   （实测一次 reset 13 条任务 ⇒ 3 条垃圾；11-19 的 reset 目录同样被回收过）。
		//   留档目录不是任务，跳过。同理 `.orphan` 是工作树孤儿账，也不是任务。
		if strings.Contains(e.Name(), ".reset-") || strings.HasSuffix(e.Name(), ".orphan") {
			continue
		}
		id := e.Name()
		if known[id] {
			continue
		}
		if tombs[id] {
			continue // 已人工删除 ⇒ 不收回
		}
		// ★ 2026-11-21（缺口「对账收回造垃圾任务」）：**不再拿报告首行当描述**。
		//   实测 74 条垃圾任务，描述形如「（对账收回 · 原报告首行）已收口。」—— 首行往往是
		//   上一次收回时写进去的元信息，于是自我复制；而且这些件**直接入队会再跑一遍**，
		//   跑完又生成新目录 ⇒ 越收越多。
		//   现在：描述固定为可读的「盘上有目录、账上无记录」，点名条数；状态置 **paused**
		//   （留着但不自动派发），由人 `task resume` 或 `task cancel` 二选一收口。
		// ★ 2026-12-12（GAP-20261212-09 真因）：**先查账再收回** —— 账上若有这一行，
		//   直接沿用原记录；以前这里无条件造占位（`SliceID:"recovered"`、无 `gap_id`/步账），
		//   一旦账里其实有这条（内存未载入/保存竞态），就把真记录**覆盖**掉：
		//   实测 task-1797079763188365000 的 `gap_id=GAP-20261212-06` 就是这样丢的。
		if t := taskFromAccount(id); t != nil {
			t.applyStatus(StatusPaused, time.Now()) // 仍然不自动派发，只等人工核
			known[id] = true
			heap.Push(&s.queue, t)
			recovered++
			log.Printf("🩹 scheduler: 盘上任务 %s 不在内存账 ⇒ 已按**账上原记录**收回为 paused（gap_id/slice_id/步账原样保留）", id)
			continue
		}
		desc := fmt.Sprintf("（对账收回）盘上有任务目录 %s、账上无记录 —— 请核完 resume 或 cancel", id)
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
		// paused 而不是 queued：这些件的「活」本来就是人核，自动派发只会再造一轮垃圾。
		task.applyStatus(StatusPaused, time.Now())
		known[id] = true
		heap.Push(&s.queue, task)
		recovered++
		log.Printf("🩹 scheduler: 盘上任务 %s 不在账上 ⇒ 已收回为 paused（不自动派发 · 请 resume 或 cancel）", id)
	}
	return recovered
}

// taskFromAccount —— 从持久化任务账（zerg-tasks.json）按 id 取**原记录**（读不到 ⇒ nil）。
//
// 为什么单独一个口：对账收回要判「账上到底有没有这一行」。拿内存三表判是不够的 ——
// 重启早期内存可能还没载入完，造占位就会把真记录覆盖（GAP-20261212-09 实测）。
func taskFromAccount(id string) *Task {
	buf, err := os.ReadFile(tasksReadPath())
	if err != nil {
		return nil
	}
	var data persistedTasks
	if err := json.Unmarshal(buf, &data); err != nil {
		return nil
	}
	if t, ok := data.History[id]; ok && t != nil {
		return t
	}
	for _, t := range data.Queue {
		if t != nil && t.ID == id {
			return t
		}
	}
	if t, ok := data.Running[id]; ok && t != nil {
		return t
	}
	if t, ok := data.Waiting[id]; ok && t != nil {
		return t
	}
	return nil
}

// taskTombstonePath —— 已删除任务的墓碑账（一行一个 task id）。
//
// 为什么要它（2026-12-14）：对账器以「盘上有目录」为真源，而 `task rm` 当时只摘账本，
// 于是删掉的件在下次启动时被「收回」成 paused/running —— 删除等于没删。
// 墓碑是**删除意图**的持久记录；目录删没删掉都不影响它不再复活。
func taskTombstonePath() string {
	return filepath.Join(statepath.Dir(), "zerg-task-tombstones.txt")
}

func loadTaskTombstones() map[string]bool {
	out := map[string]bool{}
	raw, err := os.ReadFile(taskTombstonePath())
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out[line] = true
		}
	}
	return out
}

func appendTaskTombstone(id string) {
	f, err := os.OpenFile(taskTombstonePath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(id + "\n")
}
