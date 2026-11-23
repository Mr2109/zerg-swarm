// 文件 core/internal/ticket/machine.go
//
// 指挥件（ticket）八态状态机 —— 规则 31。
//
// 状态流转：
//
//	drafted → submitted → accepted → running → done | rejected | failed | expired
//
// 终态（done / rejected / failed / expired）不可再迁移。崩溃后停在非终态、
// 又超期的指挥件由 Dangling 扫入「悬空清单」。
package ticket

import (
	"fmt"
	"sort"
)

// State 是指挥件的生命周期状态（小写、包内可见）。
type State string

const (
	drafted   State = "drafted"
	submitted State = "submitted"
	accepted  State = "accepted"
	running   State = "running"
	done      State = "done"
	rejected  State = "rejected"
	failed    State = "failed"
	expired   State = "expired"
)

// Terminal 报告 s 是否为终态。终态不再迁移。
func Terminal(s State) bool {
	switch s {
	case done, rejected, failed, expired:
		return true
	}
	return false
}

// Allowed 报告从 from 迁移到 to 是否合法。
//
// 规则：
//   - drafted → submitted | expired
//   - submitted → accepted | rejected | expired
//   - accepted → running | failed | expired
//   - running → done | failed | expired
//   - 终态 → 任何状态：全部禁止
//   - 其余（含回退、跳级、自环）：禁止
func Allowed(from, to State) bool {
	if Terminal(from) {
		return false
	}
	var targets []State
	switch from {
	case drafted:
		targets = []State{submitted, expired}
	case submitted:
		targets = []State{accepted, rejected, expired}
	case accepted:
		targets = []State{running, failed, expired}
	case running:
		targets = []State{done, failed, expired}
	default:
		return false
	}
	for _, t := range targets {
		if to == t {
			return true
		}
	}
	return false
}

// Transition 执行一次迁移；非法时返回原状态与错误（错误文本含 from 与 to）。
func Transition(from, to State) (State, error) {
	if !Allowed(from, to) {
		return from, fmt.Errorf("invalid transition: %s -> %s", from, to)
	}
	return to, nil
}

// Ticket 是一个指挥件记录。
type Ticket struct {
	ID    string
	State State
	At    int64
}

// Dangling 返回「非终态 且 now-At >= staleAfter」的 ID，按 ID 升序。
//
// 用于扫出崩溃后停在非终态、又已过观察期的悬空指挥件。
func Dangling(ts []Ticket, staleAfter int64, now int64) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		if Terminal(t.State) {
			continue
		}
		if now-t.At >= staleAfter {
			out = append(out, t.ID)
		}
	}
	sort.Strings(out)
	return out
}
