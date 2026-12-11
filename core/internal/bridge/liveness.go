// Package bridge —— 主控 ⇄ 子端 bridge 链路的**断线 / 重连语义**（缺口 #2 高 · 原状「未定」）。
//
// 三条必须可预测的事，各由一块实现，互不越界：
//
//	① 断线不丢任务（liveness.go）—— 心跳超时只改**可达性**，✗ 不改任务态。
//	   本文件对任务面一无所知（既不 import 任务态代码，也不提供"把任务标成 X"的入口），
//	   所以「离线」在结构上就不可能被翻译成 failed。
//	② 重连不重跑（dispatch.go）—— 派发以**任务号**为幂等键：同一任务号第二次派发被拒
//	   （ErrAlreadyDispatched），并给 `Classify` 让两端分清「这条是重发的」还是「新的」。
//	③ 重连后状态对齐（reconcile.go）—— 子端上报 running/pending，主控据此纠偏；
//	   子端**没报**的在跑任务只记 `orphaned`（待裁），✗ 不自动回队 ——
//	   那条可能已经跑完了，回队就是重复执行。
//
// 一条贯穿三块的口径：**「没报」≠「没有」**（unknown ≠ offline / orphaned ≠ failed）。
// 这是本仓既有的判据习惯（同 `same_origin=unknown`、`vram_known=false`），此处照抄。
package bridge

import (
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// EnvOfflineAfter —— 心跳超时阈值（秒）的旋钮：X 可配，缺省 30。
	EnvOfflineAfter = "ZERG_BRIDGE_OFFLINE_SEC"

	// DefaultOfflineAfter —— 未配置（或配错）时的判定窗口。
	DefaultOfflineAfter = 30 * time.Second
)

// LinkState —— 一台机器的链路态（闭集 · 机器可读）。
//
//	unknown —— 从没见过它的心跳（**缺 ≠ 离线**：主控重启后名册里的机器一开始都是这一态）
//	online  —— 最近一次心跳在阈值之内
//	offline —— 见过，但静默已超阈值
type LinkState string

const (
	LinkUnknown LinkState = "unknown"
	LinkOnline  LinkState = "online"
	LinkOffline LinkState = "offline"
)

// EventKind —— 链路状态**迁移**（只在跨态那一刻产生一次，不刷屏）。
type EventKind string

const (
	EventOffline EventKind = "offline" // online/unknown → offline
	EventOnline  EventKind = "online"  // offline → online（心跳恢复）
)

// Event —— 一次链路迁移的事实（调用方据此决定要不要动作；本包自己不动作）。
type Event struct {
	Machine    string
	Kind       EventKind
	Silent     time.Duration // 距上一次心跳静默了多久
	OfflineFor time.Duration // 只对 EventOnline 有意义：这轮离线持续了多久
}

// Config —— Monitor 的构造参数（零值即可用）。
type Config struct {
	// OfflineAfter 心跳超时阈值；<=0 ⇒ DefaultOfflineAfter（✗ 把 0 解释成"立刻离线"）。
	OfflineAfter time.Duration
	// Now 可注入时钟（零值 ⇒ time.Now）。测试靠它造「30s 断线」而不真等。
	Now func() time.Time
	// Sink 日志出口（零值 ⇒ log.Printf）。只在状态迁移时写，不按拍写。
	Sink func(line string)
	// Note ConfigFromEnv 的裁决说明：非空 = 环境值被拒（New 时打一条 ⚠）。
	Note string
}

// ConfigFromEnv 按 `<EnvOfflineAfter>` 造 Config（值非法 ⇒ 回落默认并**留说明**，不静默）。
//
// 为什么不 fail-closed 拒绝启动：这个阈值只影响「判定/对账的显示与时机」，
// 不影响任何任务态的合法性 ⇒ 配错时**保住可用性**并让人看见那条 ⚠，比整条 bridge 起不来更对。
func ConfigFromEnv(getenv func(string) string) Config {
	cfg := Config{OfflineAfter: DefaultOfflineAfter}
	if getenv == nil {
		return cfg
	}
	raw := strings.TrimSpace(getenv(EnvOfflineAfter))
	if raw == "" {
		return cfg
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		cfg.Note = fmt.Sprintf("⚠ 忽略 %s=%q（要正整数秒）⇒ 心跳超时仍按默认 %ds 判",
			EnvOfflineAfter, raw, int(DefaultOfflineAfter/time.Second))
		return cfg
	}
	cfg.OfflineAfter = time.Duration(n) * time.Second
	return cfg
}

// link —— 一台机器的判定状态（迁移只在 offline 那一刻报一次）。
type link struct {
	seen      bool
	lastSeen  time.Time
	offline   bool
	offlineAt time.Time // 进入离线判定的时刻（用于报告这轮离线持续多久）
}

// Monitor —— 心跳判定器（**只判可达性，不碰任务**）。
type Monitor struct {
	mu    sync.Mutex
	after time.Duration
	now   func() time.Time
	sink  func(string)
	links map[string]*link
}

// NewMonitor 造判定器；cfg.Note 非空时先打一条 ⚠（配置被拒的痕迹）。
func NewMonitor(cfg Config) *Monitor {
	m := &Monitor{
		after: cfg.OfflineAfter,
		now:   cfg.Now,
		sink:  cfg.Sink,
		links: map[string]*link{},
	}
	if m.after <= 0 {
		m.after = DefaultOfflineAfter
	}
	if m.now == nil {
		m.now = time.Now
	}
	if m.sink == nil {
		m.sink = func(line string) { log.Printf("%s", line) }
	}
	if cfg.Note != "" {
		m.sink(cfg.Note)
	}
	return m
}

// OfflineAfter 现读判定窗口（X 秒 · 已裁决的值）。
func (m *Monitor) OfflineAfter() time.Duration { return m.after }

// Beat 收一拍心跳。返回 (event, true) 仅当**离线 → 在线**这次迁移成立。
//
// ★ 空机器名直接忽略（返回零值 event / false）：宁可不判，也不给一台无名机器造状态。
// ★ 心跳恢复**不需要任何人工动作** —— 这条迁移由数据本身触发，没有任何"人工放行"入口。
func (m *Monitor) Beat(machine string, at time.Time) (Event, bool) {
	return m.beat(machine, at, false)
}

// beat —— Beat 的实现；quiet=true 时**不写**「心跳恢复」那行（调用方自己会写一条更准的）。
//
// 为什么要这个旋钮：重连上报既是一次心跳、又是一次对账。两条都写会让运维日志里
// 同一件事出现两遍（而且 🔗 那行没有对齐数字）⇒ 由重连路径独占 `♻️` 那行。
func (m *Monitor) beat(machine string, at time.Time, quiet bool) (Event, bool) {
	machine = strings.TrimSpace(machine)
	if machine == "" {
		return Event{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	l := m.links[machine]
	if l == nil {
		l = &link{}
		m.links[machine] = l
	}
	silent := time.Duration(0)
	if l.seen {
		silent = at.Sub(l.lastSeen)
	}
	l.seen = true
	l.lastSeen = at
	if !l.offline {
		return Event{}, false
	}
	forOff := at.Sub(l.offlineAt)
	l.offline = false
	if !quiet {
		m.sink(fmt.Sprintf("🔗 bridge 心跳恢复 %s 已 %ds", machine, int(silent/time.Second)))
	}
	return Event{Machine: machine, Kind: EventOnline, Silent: silent, OfflineFor: forOff}, true
}

// Sweep 按当前时刻判一轮：静默超阈值的在线机器 → offline（每台**只报一次**）。
//
// ★ 这是「断线」唯一的判定口。它**不返回也不修改任何任务** —— 返回的 Event 只描述链路。
func (m *Monitor) Sweep(at time.Time) []Event {
	m.mu.Lock()
	defer m.mu.Unlock()

	names := make([]string, 0, len(m.links))
	for name := range m.links {
		names = append(names, name)
	}
	sort.Strings(names) // 日志顺序稳定（同秒多台不出随机序）

	var out []Event
	for _, name := range names {
		l := m.links[name]
		if !l.seen || l.offline {
			continue
		}
		silent := at.Sub(l.lastSeen)
		if silent < m.after {
			continue
		}
		l.offline = true
		l.offlineAt = at
		m.sink(fmt.Sprintf("🔌 bridge 断开 %s 已 %ds", name, int(silent/time.Second)))
		out = append(out, Event{Machine: name, Kind: EventOffline, Silent: silent})
	}
	return out
}

// State 现读一台机器的链路态（未知 ≠ 离线：没心跳过就是 unknown）。
func (m *Monitor) State(machine string, at time.Time) LinkState {
	m.mu.Lock()
	defer m.mu.Unlock()

	l := m.links[machine]
	if l == nil || !l.seen {
		return LinkUnknown
	}
	if l.offline || at.Sub(l.lastSeen) >= m.after {
		return LinkOffline
	}
	return LinkOnline
}

// SilentFor 一台机器距上次心跳静默了多久；从没心跳过 ⇒ (0,false)。
func (m *Monitor) SilentFor(machine string, at time.Time) (time.Duration, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	l := m.links[machine]
	if l == nil || !l.seen {
		return 0, false
	}
	return at.Sub(l.lastSeen), true
}

// Machines 现读见过的机器（排序 · 供对账遍历）。
func (m *Monitor) Machines() []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]string, 0, len(m.links))
	for name := range m.links {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
