package api

// slice_handoff.go —— 片与片之间的注入链路（2026-12-13 Mr2109 指出：注入链路有**步间**也有**片间**）。
//
// 现状（改前）：片间只有 `depends_on` 调度顺序 + 撞件体检 —— **没有任何内容注入**：
// 下一片的第一句话里，上一个片做了什么、交付了什么、留下了什么坑，全都拿不到。
//
// 口径（设计稿 §十三 H3 期）：
//   · 依赖片有已完成任务 ⇒ 注入「片 → 任务 id → 交付件 → 最后一份交接单（截断）」
//   · 依赖片没有已完成任务 ⇒ **显式写「没有」**（✗ 让模型假设它的产物存在）
//   · 总量 ≤ 900 字（片间块比步间块粗，细节靠 H7 指针回读）

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

const sliceHandoffMaxRunes = 900

// loadTasksLedger —— 读持久化任务账（真源件 zerg-tasks.json）里的全部任务。
// 读失败返回空表（片间注入是**增强**，不是硬依赖；缺了不能阻断任务）。
func loadTasksLedger() map[string]*Task {
	out := map[string]*Task{}
	raw, err := os.ReadFile(statepath.Dir() + "/zerg-tasks.json")
	if err != nil {
		return out
	}
	var doc struct {
		History map[string]*Task `json:"history"`
		Running map[string]*Task `json:"running"`
		Waiting map[string]*Task `json:"waiting"`
		Queue   []*Task          `json:"queue"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return out
	}
	for _, m := range []map[string]*Task{doc.History, doc.Running, doc.Waiting} {
		for id, t := range m {
			if t != nil {
				out[id] = t
			}
		}
	}
	for _, t := range doc.Queue {
		if t != nil {
			out[t.ID] = t
		}
	}
	return out
}

// lastHandoffText —— 取某任务最新一份交接单正文（handoff-<n>.md 里 n 最大者）。
func lastHandoffText(taskID string) string {
	dir := filepath.Join(taskWorkRoot(), taskID)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	best, bestN := "", -1
	for _, e := range ents {
		name := e.Name()
		if !strings.HasPrefix(name, "handoff-") || !strings.HasSuffix(name, ".md") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "handoff-"), ".md"))
		if err != nil || n <= bestN {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		best, bestN = strings.TrimSpace(string(b)), n
	}
	return best
}

// sliceHandoffText —— 依赖片的注入块（无依赖 ⇒ 空串）。
func sliceHandoffText(task *Task) string {
	if task == nil || len(task.DependsOn) == 0 {
		return ""
	}
	led := loadTasksLedger()
	var sb strings.Builder
	for _, dep := range task.DependsOn {
		dep = strings.TrimSpace(dep)
		if dep == "" {
			continue
		}
		var done []*Task
		for _, t := range led {
			if t == nil || t.SliceID != dep || t.Status != "done" || t.ID == task.ID {
				continue
			}
			done = append(done, t)
		}
		if len(done) == 0 {
			fmt.Fprintf(&sb, "- 依赖片「%s」：**没有已完成任务**（✗ 不要假设它的产物存在）\n", dep)
			continue
		}
		sort.Slice(done, func(i, j int) bool {
			ti, tj := done[i].CompletedAt, done[j].CompletedAt
			if ti.IsZero() || tj.IsZero() {
				return done[i].ID < done[j].ID
			}
			return ti.Before(tj)
		})
		latest := done[len(done)-1]
		fmt.Fprintf(&sb, "- 依赖片「%s」← 任务 %s（完成 %d 条）\n", dep, latest.ID, len(done))
		if len(latest.ExpectedFiles) > 0 {
			fmt.Fprintf(&sb, "  交付件：%s\n", strings.Join(latest.ExpectedFiles, " · "))
		}
		if hb := lastHandoffText(latest.ID); hb != "" {
			fmt.Fprintf(&sb, "  上一片交接（节选）：%s\n", truncateRunes(hb, 300))
		} else {
			fmt.Fprintf(&sb, "  上一片无交接单（只有交付件清单，细节回读交付件）\n")
		}
	}
	out := sb.String()
	if len([]rune(out)) > sliceHandoffMaxRunes {
		out = truncateRunes(out, sliceHandoffMaxRunes)
	}
	return out
}
