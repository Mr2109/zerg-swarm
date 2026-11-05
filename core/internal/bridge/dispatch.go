// dispatch.go —— 派发登记册：**同一任务号只会被执行一次**（缺口 #2 高的第二块）。
//
// 病灶形态（要挡的那一件事）：断线重连后，主控不知道那条任务子端到底跑没跑 ⇒
// 顺手再派一次 ⇒ 同一条任务被执行两遍。所以：
//
//	· 派发前先过登记册，**任务号**是唯一幂等键；
//	· 第二次派发**不执行**，返回 *Duplicate（errors.Is(err, ErrAlreadyDispatched)）；
//	· `Classify` 给出「新的 / 重发的 / 已终态」，两端都能据此分辨（任务书原文要求）。
//
// ★ 三个态与主控状态机**同名同义**（queued/running/done），不另开一套语汇；
// ★ 本文件**没有 failed** —— 断链、重连、对账都不许把一个任务变成失败。
package bridge

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// 登记册里的任务态（与主控状态机同名；本册不引入新态，也不产生终态里的 failed）。
const (
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusDone    = "done"
)

// 派发分类（回答「这条是重发的还是新的」）。
type DispatchKind string

const (
	KindNew    DispatchKind = "new"    // 没见过 ⇒ 新的
	KindReplay DispatchKind = "replay" // 已派发过、还没结 ⇒ 重发的（✗ 不执行）
	KindDone   DispatchKind = "done"   // 已终态 ⇒ 拒绝
)

var (
	// ErrUnknownTask —— 没登记就派发（fail-closed：✗ 不静默替它建一条）。
	ErrUnknownTask = errors.New("bridge: 任务未登记（先 Enqueue 再派发）")
	// ErrAlreadyDispatched —— 同一任务号已派发过 ⇒ 拒绝重复执行。
	ErrAlreadyDispatched = errors.New("bridge: 同一任务号已派发过（拒绝重复执行）")
	// ErrTaskDone —— 已终态，拒绝再派。
	ErrTaskDone = errors.New("bridge: 任务已终态，拒绝再派发")
	// ErrNotReleasable —— 只有「派过但未结」的条目才可放行下一代（queued 也算：对账把它降回来正是为了重试）。
	ErrNotReleasable = errors.New("bridge: 该任务没有可放行的派发记录（要已派发过且未终态）")
)

// Duplicate —— 重复派发的事实（带 attempts/generation，便于两端对账）。
type Duplicate struct {
	TaskID     string
	Attempts   int
	Generation int
}

func (d *Duplicate) Error() string {
	return fmt.Sprintf("bridge: 任务 %s 已派发 %d 次（第 %d 代）⇒ 拒绝重复执行",
		d.TaskID, d.Attempts, d.Generation)
}

func (d *Duplicate) Unwrap() error { return ErrAlreadyDispatched }

// TaskRecord —— 一条任务的派发账（对外只读快照）。
type TaskRecord struct {
	ID           string
	Machine      string
	Status       string
	Attempts     int // 派发次数（幂等判据）
	Generation   int // 第几代派发（重试 = 新一代 ⇒ 子端能分辨「新的」）
	DispatchedAt time.Time
}

// registryEntry —— 内部条目（多一格 released 供显式放行）。
type registryEntry struct {
	TaskRecord
	released bool
}

// Registry —— 派发登记册（并发安全）。
type Registry struct {
	mu    sync.Mutex
	tasks map[string]*registryEntry
}

// NewRegistry 造空册。
func NewRegistry() *Registry { return &Registry{tasks: map[string]*registryEntry{}} }

// Enqueue 登记一条待派任务（幂等：已存在则一字不动，不改态）。
func (r *Registry) Enqueue(id string) {
	if id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tasks[id]; ok {
		return
	}
	r.tasks[id] = &registryEntry{TaskRecord: TaskRecord{ID: id, Status: StatusQueued}}
}

// Dispatch 派发一条任务；成功 = 这一次是它**唯一**的一次执行。
//
// 拒执三态（都**不改任何状态**——拒执不该有副作用）：
//   - 未登记            ⇒ ErrUnknownTask
//   - 已派发且未放行    ⇒ *Duplicate（errors.Is → ErrAlreadyDispatched）
//   - 已终态            ⇒ ErrTaskDone
func (r *Registry) Dispatch(id, machine string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	e, ok := r.tasks[id]
	if !ok {
		return ErrUnknownTask
	}
	if e.Status == StatusDone {
		return ErrTaskDone
	}
	if e.Attempts > 0 && !e.released {
		return &Duplicate{TaskID: id, Attempts: e.Attempts, Generation: e.Generation}
	}
	if e.released || e.Generation == 0 {
		e.Generation++
		e.released = false
	}
	e.Attempts++
	e.Machine = machine
	e.Status = StatusRunning // 主控语义：派发即 running（与既有调度器一致）
	e.DispatchedAt = at
	return nil
}

// Release 显式放行**下一代**派发（重试用）。
//
// ★ 三条护栏，正是不许拿它蒙混「重连就重跑」的地方：
//  1. 只能对「派过 + 未终态」的条目调用（queued 也算：对账把 running 降回 queued
//     正是"子端确认没起跑"的形态，那时候才轮到裁决方决定要不要重试）；
//  2. 由**裁决方显式调用**（人 / 复核逻辑），重连路径**不调用**它；
//  3. 放行后 Generation+1：子端收到同号任务时凭 generation 分辨「新的」还是「重发」。
func (r *Registry) Release(id string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	e, ok := r.tasks[id]
	if !ok {
		return 0, ErrUnknownTask
	}
	if e.Status == StatusDone || e.Attempts == 0 {
		return 0, ErrNotReleasable
	}
	e.released = true
	return e.Generation + 1, nil
}

// Finish 落终态（done）。本册**不提供 failed**：失败不由链路判定。
func (r *Registry) Finish(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.tasks[id]; ok {
		e.Status = StatusDone
		e.Machine = ""
	}
}

// Classify 回答「这条是重发的还是新的」。
func (r *Registry) Classify(id string) DispatchKind {
	r.mu.Lock()
	defer r.mu.Unlock()

	e, ok := r.tasks[id]
	if !ok {
		return KindNew
	}
	if e.Status == StatusDone {
		return KindDone
	}
	if e.Attempts > 0 {
		return KindReplay
	}
	return KindNew
}

// Get 只读快照（ok=false ⇒ 未登记）。
func (r *Registry) Get(id string) (TaskRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	e, ok := r.tasks[id]
	if !ok {
		return TaskRecord{}, false
	}
	return e.TaskRecord, true
}

// Snapshot 某台机器上的全部任务（machine=="" ⇒ 全册），按 ID 排序。
func (r *Registry) Snapshot(machine string) []TaskRecord {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]TaskRecord, 0, len(r.tasks))
	for _, e := range r.tasks {
		if machine != "" && e.Machine != machine {
			continue
		}
		out = append(out, e.TaskRecord)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Len 现读册内条数（对账/测试用）。
func (r *Registry) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.tasks)
}
