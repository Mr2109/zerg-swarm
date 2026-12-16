package api

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// 会话租约（2026-11-25 治本）。
//
// 病根：旧实现是**布尔标记** chatSessionBusy（进入写入、退出删除）。它分不清
//
//	①「这一轮真在跑」与 ②「goroutine 已卡死」——
//
// 客户端被硬杀、或 handler 阻塞在写已死连接上时，删除语句永远执行不到，
// 条目**永久残留**：`core restart` 被永久拦住，派发名额也永久被占一格（实测已发生）。
//
// 治本三件套：
//  1. **租约而非布尔**：每轮一条 {startedAt, lastBeat, cancel, done}。
//  2. **心跳由执行者发**（本文件 beatTurnLease，由轮内事件回调驱动）：
//     慢步骤（991s 的 go test）照样有心跳 ⇒ 不会被误判；死管道卡住 ⇒ 心跳立即停。
//     ✗ 不能由「另一个定时器」代打心跳——那等于自己给自己开证明。
//  3. **看门狗两档**：
//     · 超 soft（默认 180s，漏 6 次心跳）⇒ **不计入在飞**（重启闸放行、派发名额释放），
//     但不删——保留证据，状态记 stalled；
//     · 超 hard（默认 600s，漏 20 次心跳）⇒ cancel 让 goroutine 退场、删租约、落 reaped 日志。
//
// 一致性铁律：重启闸（ChatActiveTurns）与派发上限（FreshTurnLease）**共用同一判定**
// （fresh = now-lastBeat ≤ soft），两个消费者不可能判出两种结果。

const (
	leaseBeatEnv     = "ZERG_CHAT_TURN_SOFT_SEC" // 软线：心跳停多久算「不算在飞」
	leaseHardEnv     = "ZERG_CHAT_TURN_HARD_SEC" // 硬线：心跳停多久算「死了，收尸」
	leaseDefaultSoft = 180 * time.Second
	leaseDefaultHard = 600 * time.Second
	leaseBeatEvery   = 30 * time.Second // 心跳粒度（执行者每 30s 一次）
	leaseSweepEvery  = 30 * time.Second // 看门狗扫描粒度
)

type turnLease struct {
	sessionID string
	startedAt time.Time
	lastBeat  atomic.Int64 // unix nano（心跳：轮内任一事件）
	// lastProgress —— 上一条**消息落库**的时刻（unix nano）。判「在干活」看它，判「活着」看心跳。
	// 两路停滞的现场：心跳每秒都在走（思考片段也算事件），progress 却停在 15/33 分钟前。
	lastProgress atomic.Int64
	done         chan struct{}
	closeOnce    sync.Once

	mu         sync.Mutex
	cancel     context.CancelFunc
	softLogged atomic.Bool
	// compacting —— 本轮是否正在跑上下文压缩（心跳会停，但后台在算摘要）。
	// 供 TurnLeaseSnapshotAt 把「正在压缩」与「真卡死」区分开（GAP-20261125-02）。
	compacting atomic.Bool
}

var chatLeases sync.Map // sessionID -> *turnLease

var leaseSweepOnce sync.Once

// ---- 阈值 ----

func leaseSoftWindow() time.Duration { return leaseEnvDur(leaseBeatEnv, leaseDefaultSoft) }
func leaseHardWindow() time.Duration { return leaseEnvDur(leaseHardEnv, leaseDefaultHard) }

func leaseEnvDur(key string, def time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	return time.Duration(n) * time.Second
}

// ParseTurnLeaseEnv —— 启动时校验两个阈值（非法 ⇒ 调用方拒启，与 ZERG_COMPACT_PLAN 同范式）。
// 语义：soft 必须 < hard，否则「不算在飞」与「收尸」两条线交叉，判定无意义。
func ParseTurnLeaseEnv() error {
	soft, hard := leaseSoftWindow(), leaseHardWindow()
	for _, kv := range [][2]string{{leaseBeatEnv, os.Getenv(leaseBeatEnv)}, {leaseHardEnv, os.Getenv(leaseHardEnv)}} {
		raw := strings.TrimSpace(kv[1])
		if raw == "" {
			continue
		}
		if n, err := strconv.Atoi(raw); err != nil || n <= 0 {
			return fmt.Errorf("%s=%q 非法值（只收正整数秒）", kv[0], raw)
		}
	}
	if soft >= hard {
		return fmt.Errorf("%s(%s) 必须小于 %s(%s)", leaseBeatEnv, soft, leaseHardEnv, hard)
	}
	return nil
}

// InitTurnLease —— 启动时调一次：校验阈值、打一行、起看门狗。
func InitTurnLease() error {
	if err := ParseTurnLeaseEnv(); err != nil {
		log.Printf("[chat] 租约阈值=拒启 · %v ⇒ 拒绝启动", err)
		return err
	}
	log.Printf("[chat] 租约 soft=%s hard=%s 心跳=%s 扫描=%s",
		leaseSoftWindow(), leaseHardWindow(), leaseBeatEvery, leaseSweepEvery)
	leaseSweepOnce.Do(func() { go leaseWatchdog() })
	return nil
}

// ---- 租约生命周期 ----

// acquireTurnLease —— 取租约；已有**新鲜**租约 ⇒ 返回 false（同会话并发轮次拒绝）。
// 旧租约已过期（心跳超 soft）⇒ 接管（这就是残留自愈点），并记一行，别静默。
func acquireTurnLease(id string) (*turnLease, bool) {
	now := time.Now()
	if v, ok := chatLeases.Load(id); ok {
		if old, ok := v.(*turnLease); ok {
			if old.fresh(now) {
				return nil, false
			}
			log.Printf("🧹 chat: 会话 %s 旧租约已过期（最后心跳 %s 前）⇒ 接管",
				id, now.Sub(time.Unix(0, old.lastBeat.Load())).Truncate(time.Second))
		}
	}
	l := &turnLease{sessionID: id, startedAt: now, done: make(chan struct{})}
	l.lastBeat.Store(now.UnixNano())
	l.lastProgress.Store(now.UnixNano())
	chatLeases.Store(id, l)
	return l, true
}

// setCancel —— 把本轮的取消函数挂上：看门狗收尸时用它让 goroutine 退场。
func (l *turnLease) setCancel(c context.CancelFunc) {
	l.mu.Lock()
	l.cancel = c
	l.mu.Unlock()
}

// markTurnProgress —— 轮内**落了一条消息**（工具结果 / 助手正文）⇒ 记一次「真进展」。
//
// 为什么要与 beat 分开（GAP-20261126-09 片3）：今天两路停滞（15 分钟 / 33 分钟）期间
// **心跳一直在走**（模型在吐思考片段，每个片段都算事件），但一条消息都没落地 ——
// 人面当时只写「运行中」，等于报平安。判「活着」看心跳，判「在干活」只能看消息推进。
func markTurnProgress(id string) {
	if v, ok := chatLeases.Load(id); ok {
		if l, ok := v.(*turnLease); ok {
			l.lastProgress.Store(time.Now().UnixNano())
		}
	}
}

// beat —— 执行者打心跳（轮内任一进度点调用）。
func (l *turnLease) beat() {
	if l == nil {
		return
	}
	l.lastBeat.Store(time.Now().UnixNano())
	l.softLogged.Store(false)
	// 有事件进来 ⇒ 本轮在动，不再是「压缩中途」（压缩是一次性 apply，期间无事件；
	// compact_result 即是收尾信号，清回 false。真卡死则永远到不了这里）。
	l.compacting.Store(false)
}

// release —— 正常收工：关 done 并摘掉租约（幂等）。
func (l *turnLease) release() {
	if l == nil {
		return
	}
	l.closeOnce.Do(func() { close(l.done) })
	chatLeases.Delete(l.sessionID)
}

// fresh —— 心跳是否新鲜（唯一「在飞」判据）。
func (l *turnLease) fresh(now time.Time) bool {
	if l == nil {
		return false
	}
	return now.Sub(time.Unix(0, l.lastBeat.Load())) <= leaseSoftWindow()
}

// markCompacting —— 标记本轮是否正在跑上下文压缩（GAP-20261125-02）。
// 压缩是一次性 apply：期间不发轮内事件 ⇒ 心跳停摆但后台在算摘要。
// 设 true ⇒ TurnLeaseSnapshotAt 把 stalled 改报 compacting，避免与真卡死混淆；
// 下一次 beat()（compact_result 触发）会把心跳复位、这里由调用方在压缩收尾后清回 false。
func (l *turnLease) markCompacting(v bool) {
	if l == nil {
		return
	}
	l.compacting.Store(v)
}

// MarkSessionCompacting —— 按会话 id 标「本轮正在压缩」（无在飞租约 ⇒ 静默）。
//
// ★ 2026-11-25（GAP-20261125-02 的接线）：压缩是一次性 apply，期间不发轮内事件 ⇒ 心跳停摆，
// 而 `chat turns` 原先把它与真卡死报成同一个「停滞」。压前标 true、收尾（compact_result 触发
// beat）后标 false —— 没有这一层接线，`turnLease.compacting` 永远是 false，状态词也就永远不出现。
func MarkSessionCompacting(id string, v bool) {
	if v0, ok := chatLeases.Load(id); ok {
		if l, ok := v0.(*turnLease); ok {
			l.markCompacting(v)
		}
	}
}

// ---- 消费面（重启闸 / 派发上限共用） ----

// ChatActiveTurns —— 当前**真在飞**的轮数（只数心跳新鲜的；残留不算）。
func ChatActiveTurns() int {
	now := time.Now()
	n := 0
	chatLeases.Range(func(_, v any) bool {
		if l, ok := v.(*turnLease); ok && l.fresh(now) {
			n++
		}
		return true
	})
	return n
}

// ChatTurnSessions —— 当前**新鲜**的对话轮所属会话 id（2026-12-09 · 「在飞恒 0」修法用）。
//
// 为什么需要：对话轮跑在**主控**里（loopcore 在 zerg-core），不经过 agent 的 handleInferRequest
// ⇒ 子端心跳上报的 active_requests 恒 0，卡片上「在飞」看不到正在跑的对话。
// 这里把主控自己知道的在飞轮交出去，由 fleet 面按机聚合后与子端自报取 max（不重复计数）。
func ChatTurnSessions() []string {
	now := time.Now()
	var out []string
	chatLeases.Range(func(_, v any) bool {
		if l, ok := v.(*turnLease); ok && l.fresh(now) {
			out = append(out, l.sessionID)
		}
		return true
	})
	return out
}

// FreshTurnLease —— 该会话当前是否有**新鲜**租约（派发上限用同一判据）。
func FreshTurnLease(id string) bool {
	v, ok := chatLeases.Load(id)
	if !ok {
		return false
	}
	l, ok := v.(*turnLease)
	return ok && l.fresh(time.Now())
}

// TurnLeaseSnapshot —— 只读快照（给 `zerg chat turns`：卡死还是真在跑，一眼看得出）。
func TurnLeaseSnapshot() []map[string]any {
	return TurnLeaseSnapshotAt(time.Now())
}

// TurnLeaseSnapshotAt —— 同 TurnLeaseSnapshot，把 now 抽出来（给单测造 fresh/stale，不靠等真实时钟）。
func TurnLeaseSnapshotAt(now time.Time) []map[string]any {
	out := []map[string]any{}
	chatLeases.Range(func(k, v any) bool {
		l, ok := v.(*turnLease)
		if !ok {
			return true
		}
		idle := now.Sub(time.Unix(0, l.lastBeat.Load()))
		state := "running"
		switch {
		case !l.fresh(now) && idle <= leaseHardWindow():
			state = "stalled"
		case idle > leaseHardWindow():
			state = "dead"
		}
		// 进展初值为 0（本轮还没落过消息）⇒ 回落心跳：不能把「刚起的一轮」误判成空转。
		progBase := l.lastProgress.Load()
		if progBase == 0 {
			progBase = l.lastBeat.Load()
		}
		prog := now.Sub(time.Unix(0, progBase))
		// ★ 2026-11-26（GAP-20261126-09 片3）：心跳在走、消息却不落地 ⇒ **空转**（不是「运行中」）。
		//   阈值 5 分钟与任务面 taskStallThreshold 同口径。判词只在服务端产出，壳里不二次判。
		if state == "running" && prog > 5*time.Minute {
			state = "idle"
		}
		entry := map[string]any{
			"session":     k.(string),
			"started_at":  l.startedAt.Format(time.RFC3339),
			"last_beat_s": int(idle.Seconds()),
			"progress_s":  int(prog.Seconds()),
			"state":       state,
		}
		// GAP-20261125-02：正在压缩的轮次心跳停摆但后台在算摘要。
		compressing := l.compacting.Load()
		entry["compacting"] = compressing
		// stalled 期间若正在压 ⇒ 改报 compacting，与真卡死区分（dead 不受影响）。
		if state == "stalled" && compressing {
			entry["state"] = "compacting"
		}
		out = append(out, entry)
		return true
	})
	return out
}

// ---- 看门狗 ----

func leaseWatchdog() {
	// 启动即扫一次：进程刚起来时不该有租约，若有（上一进程残留不可能跨进程）也只可能来自本进程早期。
	sweepLeases()
	t := time.NewTicker(leaseSweepEvery)
	defer t.Stop()
	for range t.C {
		sweepLeases()
	}
}

// sweepLeases —— 两档处置：
//
//	· done 已关 ⇒ 摘掉（正常收工但 release 漏了的兜底）
//	· soft < idle ≤ hard ⇒ 只记一行（不计入在飞，但不收尸）
//	· idle > hard ⇒ cancel + 摘掉 + 落 reaped（真正收尸）
func sweepLeases() {
	now := time.Now()
	hard := leaseHardWindow()
	chatLeases.Range(func(k, v any) bool {
		l, ok := v.(*turnLease)
		if !ok {
			return true
		}
		select {
		case <-l.done:
			chatLeases.Delete(k)
			return true
		default:
		}
		idle := now.Sub(time.Unix(0, l.lastBeat.Load()))
		if idle <= leaseSoftWindow() {
			return true
		}
		if idle <= hard {
			if l.softLogged.CompareAndSwap(false, true) {
				log.Printf("⏳ chat: 会话 %s 心跳停 %s（> soft %s）⇒ 不再计入在飞；到 %s 仍无心跳即收尸",
					k.(string), idle.Truncate(time.Second), leaseSoftWindow(), hard)
			}
			return true
		}
		// 收尸
		l.mu.Lock()
		c := l.cancel
		l.mu.Unlock()
		if c != nil {
			c()
		}
		l.closeOnce.Do(func() { close(l.done) })
		chatLeases.Delete(k)
		log.Printf("🪦 chat: 会话 %s 心跳停 %s（> hard %s）⇒ 已取消并摘除租约（session=%s，非正常收工）",
			k.(string), idle.Truncate(time.Second), hard, k.(string))
		return true
	})
}
