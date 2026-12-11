package api

// task_events.go —— 任务**终态事件**：虫族自己的事件面（2026-11-21）。
//
// 病灶（Mr2109 指出）：任务跑完只改状态位，**没有任何东西被通知** ——
// 发起该任务的会话不知道、UI 不知道、外部消费者只能轮询 `sched show`。
// 于是「任务体 = 对话」这条主线断在最后一步：对话提交任务后只能干等。
//
// 本件只做**一件事**：在状态收敛点（`applyStatus` 的终态分支）追加一行 JSONL。
//   · append-only · best-effort（写失败只记日志，绝不让任务收口失败）
//   · 不改变任何既有行为：没有任何读者被新增/改动
//   · 消费方式 = `tail -f <状态目录>/task-events.jsonl`（后续可加 `zerg task events --follow` 与 /api/events SSE）
//
// 为什么放在 applyStatus 而不是各调用点：那是**唯一**的终态收敛点（实测 done/failed/cancelled 都从这里过），
// 分散在各调用点必然漏派（与今晚「一纲多表」的教训一致）。

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// taskEventMu —— 串行化追加（同日多任务并发收口时防交错写）。
var taskEventMu sync.Mutex

// taskEventFile —— 事件流落点（与任务账同源目录）
func taskEventFile() string { return filepath.Join(statepath.Dir(), "task-events.jsonl") }

// TaskEvent —— 一行事件的形状（字段只增不改，消费方可忽略未知键）
type TaskEvent struct {
	TS        string `json:"ts"`
	TaskID    string `json:"task_id"`
	Status    string `json:"status"` // done / failed / cancelled
	SessionID string `json:"session_id,omitempty"`
	SliceID   string `json:"slice_id,omitempty"`
	Reason    string `json:"reason,omitempty"` // 失败原因 / 取消原因（有就带）
	Title     string `json:"title,omitempty"`  // 描述首 80 字（给通知面用，不必再查账）
}

// taskTerminalNotify —— 终态通知钩子（由装配处设置：有 chat store 就把它接到「唤醒会话」）。
//
// 为什么要钩子而不是直接在 applyStatus 里写会话：applyStatus 是 `*Task` 的方法、拿不到 chat store；
// 而包级钩子让「事件面」与「谁消费」解耦 —— 没有装配时钩子为 nil，本件只落文件，零副作用。
var taskTerminalNotify func(TaskEvent)

// SetTaskTerminalNotify —— 装配终态通知（幂等：重复设置以最后一次为准）。
func SetTaskTerminalNotify(fn func(TaskEvent)) { taskTerminalNotify = fn }

// emitTaskEvent —— 追加一条终态事件（best-effort：失败只记日志，不影响调用方）
func emitTaskEvent(t *Task, status string, now time.Time) {
	if t == nil {
		return
	}
	ev := TaskEvent{
		TS:        now.Format(time.RFC3339),
		TaskID:    t.ID,
		Status:    status,
		SessionID: t.SessionID,
		SliceID:   t.SliceID,
		Reason:    t.FailReason,
		Title:     firstRunes(t.Description, 80),
	}
	b, err := json.Marshal(ev)
	if err != nil {
		log.Printf("⚠️ task-event: 序列化失败 task=%s: %v", t.ID, err)
		return
	}
	taskEventMu.Lock()
	defer taskEventMu.Unlock()
	f, err := os.OpenFile(taskEventFile(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Printf("⚠️ task-event: 打开事件流失败（不影响收口）: %v", err)
		return
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		log.Printf("⚠️ task-event: 写入失败（不影响收口）: %v", err)
	}
	if fn := taskTerminalNotify; fn != nil {
		func() {
			defer func() { // 钩子里的 panic 不许打断任务收口
				if r := recover(); r != nil {
					log.Printf("⚠️ task-event: 通知钩子 panic 已被吞（收口不受影响）: %v", r)
				}
			}()
			fn(ev)
		}()
	}
}

// firstRunes —— 取前 n 个 rune（中文不截半个字）
func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
