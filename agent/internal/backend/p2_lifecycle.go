// p2_lifecycle.go —— P2：状态机与竞态修补（《设计-子端沙箱化-20260914》§7 / §7.7 / §7.2 / §13 Q5/Q6）。
//
// 本文件承载三件事（分三批落地，口径全部已拍定，Mr2109 2026-09-15）：
//
//  1. 在飞引用计数（唯一真源）+ 卸载锁内赢权（§7.7 修补 3 / §7.1 补记）：
//     「在飞」只有一个真源——子端自己的引用计数 subproc.inflight；引擎 /slots（parseSlotBusy）
//     降为交叉校验，不参与任何卸载/切换判定（ds4 类引擎未必提供 /slots——正确性不挂在引擎特性上）。
//     卸载必须「从状态里赢得权利」：锁内判（状态==空窗计时中 且 到期 且 在飞==0）⇒ 锁内置 draining
//     ⇒ 出锁后才停进程。请求侧在同一把锁上计数 +1/唤醒——谁先拿锁谁赢，输方看到的一定是新状态。
//
//  2. 显式状态「空窗计时中」（idle armed）+ 时间戳低频巡检（§7.7 修补 1/2）：
//     状态串 ready → 空窗计时中 → draining → stopped。只记「最后一次活动时间戳」（lastUsed），
//     低频巡检判 now-lastUsed > 每卵阈值（idle_unload_s，P1 已加字段；缺省 600s）。
//     **代码里不存在「sleep N 后直接杀」路径**——「重置空窗」退化为更新一个时间戳。
//
//  3. 队列出队重校验 + 不打断在飞（§7.7 修补 4 / §7.2）：见本文件下半部。
package backend

import (
	"fmt"
	"log"
	"os/exec"
	"sort"
	"sync"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
	"github.com/Mr2109/zerg-swarm/shared/prio"
	"github.com/Mr2109/zerg-swarm/shared/resources"
)

// ── 状态机：显式状态「空窗计时中」（idle armed）与 draining（§7.1 补记 / §7.7 修补 1）─────

const (
	// StateIdleArmed 显式状态「空窗计时中」：在飞为零、空窗计时已启动、尚未到期的「待卸」档。
	// 缺它则「待卸」与「在跑」在实现上长得一样（两者都是"进程活着、在飞为零"）——竞态必然发生（§7.7 修补 1）。
	StateIdleArmed = "idle_armed"
	// StateDraining 排空中：已赢得收卵权利（锁内置位）、在飞归零待停/正在停。
	// 进入本状态后不再接新请求（acquireInflight 拒绝）。
	StateDraining = "draining"
)

// p2Draining 是 evictSubprocLocked 内部使用的「排空中」标记（与 StateDraining 同值，
// 独立常量仅为注释可读：卸载动作在锁内置位它、出锁后才真正停进程——§7.7 修补 3）。
const p2Draining = StateDraining

// eggIdleUnloadThreshold 每卵「空窗收走阈值」（§4.3 第九项 / §13 Q21）。
// P1 已在卵声明加 idle_unload_s 字段；未声明（<=0）取 DefaultIdleUnloadSeconds（600s）。
func eggIdleUnloadThreshold(entry *registry.ModelEntry) time.Duration {
	if entry == nil {
		return time.Duration(registry.DefaultIdleUnloadSeconds) * time.Second
	}
	return time.Duration(entry.IdleUnloadSeconds()) * time.Second
}

// p2ReapResult 单次巡检判定的内部结果（仅供 ReapIdle 组装）。
type p2ReapResult struct {
	name  string
	why   string
	entry *registry.ModelEntry
}

// p2pickExpiredLocked 锁内判定：哪些驻留卵「空窗计时中且到期且在飞==0」⇒ 赢得收卵权利。
// 这是 §7.7 修补 3 的「卸载侧」判据——判据只有三个输入，全部来自子端自身状态：
//   - 状态 == 空窗计时中（不是 ready——ready 下没在计时，谈不上到期）；
//   - now - lastActivity > 每卵阈值（时间戳口径，§7.7 修补 2；lastUsed 即最后一次活动时间戳）；
//   - 在飞引用计数 == 0（唯一真源——**不是** /slots 的看法）。
//
// 命中即在锁内置 draining（赢权），返回需出锁停进程的清单。pin 未到期、加载中、外部项照旧被挡
// （红线①③与 M10 铁律不因 P2 放宽）。调用方需持锁。
func (m *Manager) p2pickExpiredLocked(now time.Time) []p2ReapResult {
	ttl := m.idleTTL
	if ttl <= 0 {
		return nil
	}
	var out []p2ReapResult
	for name, sp := range m.procs {
		if sp == nil || name == "" {
			continue
		}
		if sp.state != StateIdleArmed {
			continue // 不是「空窗计时中」：ready（在跑）/loading（被等待）/draining（已赢权）都不在此列
		}
		if sp.inflight != 0 {
			continue // 在飞引用计数 != 0 ⇒ 不卸（§7.7 修补 3；唯一真源，/slots 不参与）
		}
		if pinned, _ := pinState(sp, now); pinned {
			continue // 红线③：pin 未到期不卸
		}
		threshold := eggIdleUnloadThreshold(sp.entry)
		if threshold <= 0 {
			threshold = time.Duration(registry.DefaultIdleUnloadSeconds) * time.Second
		}
		// 巡检触发条件：now − lastActivity > 阈值。注意管理器级 TTL 是总开关（<=0 = 整个机制关闭），
		// 每卵阈值决定各自到期时刻（Q21：小模型 120s、缺省 600s）。
		_ = ttl
		if sp.lastUsed.IsZero() || now.Sub(sp.lastUsed) <= threshold {
			continue // 未到期
		}
		// 赢权：锁内置 draining（出锁后才停进程——§7.7 修补 3）
		sp.state = p2Draining
		out = append(out, p2ReapResult{name: name, why: fmt.Sprintf("空窗到期(空闲>%s)", threshold), entry: sp.entry})
	}
	return out
}

// ReapIdle 卸载「空窗计时中且到期且在飞==0」的驻留卵，返回被收走的别名（已排序）。
//
// P2 语义（覆盖旧 reqCount/lastUsed 直判版；旧行为向后兼容性见下）：
//   - 判据 = 状态==空窗计时中 且 到期 且 在飞==0（唯一真源：inflight 引用计数）；
//   - 锁内赢权（置 draining）⇒ 出锁后才停进程（§7.7 修补 3）；
//   - TTL<=0（未启用）⇒ 空操作（逃生门不变）。
//
// 并发纪律（-race 下的硬约束）：出锁后**只停进程句柄**（纯动作，不碰 m.procs）；
// map 摘除与记账在**重新持锁**的 finalize 里做。两段式保证：
//   - 停进程期间任何请求/巡检读 map 都安全（m.mu 未被长时间占用）；
//   - 摘除前卵已是 draining ⇒ acquireInflight 拒绝（不可能给将死卵计数）；
//   - finalize 幂等（先查 draining 归属），防与其它卸载路径双停。
func (m *Manager) ReapIdle(now time.Time) []string {
	m.mu.Lock()
	winners := m.p2pickExpiredLocked(now)
	type victim struct {
		name string
		sp   *subproc
		why  string
		proc *exec.Cmd // 停进程所需句柄（接管——后续动作不再经 sp 读共享字段）
	}
	victims := make([]victim, 0, len(winners))
	for _, w := range winners {
		sp, ok := m.procs[w.name]
		if !ok || sp.state != p2Draining {
			continue
		}
		victims = append(victims, victim{name: w.name, sp: sp, why: w.why, proc: sp.proc})
	}
	m.mu.Unlock()

	var reaped []string
	for _, v := range victims {
		// 出锁：只做停进程这个「动作」（§7.7 修补 3 的本意——不占锁等引擎退出）
		m.stopVictimProcess(v.proc, v.sp)
		// 重新持锁：map 摘除 + 占用记账 + 事件日志（与所有读者互斥）
		m.mu.Lock()
		if cur, ok := m.procs[v.name]; ok && cur == v.sp {
			gb := resources.OccupiedGb(residentEntryOf(v.name, v.sp, time.Now()))
			log.Printf("[backend] %s: 卸载 %s (释放 ≈%.1fGB)", v.why, v.name, gb)
			delete(m.procs, v.name)
			reaped = append(reaped, v.name)
		}
		m.mu.Unlock()
	}
	if len(reaped) > 0 {
		sortStrings(reaped)
	}
	return reaped
}

// stopVictimProcess 停一个已赢权的进程句柄（SIGTERM → 等 5s → SIGKILL）。
// 与 stopSubproc 相同的动作序列，但**只操作句柄参数**、不读写任何共享状态——
// 这是「出锁后才动手」的落地：动作阶段与锁完全无关，-race 干净。
// 观测钩子：m.stopHook 非 nil 时先回调（此刻状态必为 draining——锁内已赢权）。
func (m *Manager) stopVictimProcess(cmd *exec.Cmd, sp *subproc) {
	if sp != nil && m.stopHook != nil {
		m.stopHook(sp)
	}
	// 批 2：孵化路径的卵没有本端进程句柄（cmd 为 nil）⇒ 收卵 = 停单元（Collect 幂等）。
	// 开关关时 sp.Unit 恒空 ⇒ 判据与原来逐字等价（ReapIdle / 淘汰 / 定向卸载三条路都经这里）。
	if sp != nil && sp.Unit != "" {
		m.collectUnit(sp.Unit)
		return
	}
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		log.Printf("[backend] SIGTERM 发送失败: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			log.Printf("[backend] 进程退出: %v", err)
		} else {
			log.Printf("[backend] 进程已优雅退出")
		}
	case <-time.After(5 * time.Second):
		log.Printf("[backend] 等待退出超时 (5s)，发送 SIGKILL")
		cmd.Process.Kill()
		cmd.Wait()
	}
}

// sortStrings 小排序（避免为此引入 sort 到本文件——residency.go 已有）。
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ── 在飞引用计数（唯一真源）───────────────────────────────────────────────────

// acquireInflight 请求到达：同一把锁下 计数+1、更新活动时间戳、并按状态机迁移：
//   - 空窗计时中 ⇒ 转 ready（取消空窗——§7.1 补记第 2 行：请求到达取消空窗，不换卵不停进程）；
//   - ready ⇒ 保持（有在飞）。
//
// 返回 false 表示该卵当前不可服务（未驻留 / loading / crashed / draining / sleeping）——
// 调用方（server 层/Start 复用路径）应走加载流程而不是直接转发。
// 谁先拿到锁谁赢：本调用与巡检卸载在同一把锁上竞争，输方一定看到新状态（§7.7 修补 3）。
func (m *Manager) acquireInflight(model string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	sp, ok := m.procs[model]
	if !ok {
		return false
	}
	switch sp.state {
	case StateReady, StateIdleArmed:
		sp.inflight++
		sp.lastUsed = time.Now() // 最后活动时间戳：请求到达即更新（§7.7 修补 2）
		if sp.state == StateIdleArmed {
			sp.state = StateReady // 取消空窗：计时戳已归零（fresh lastUsed），状态回 ready
			log.Printf("[backend] 空窗取消: model=%s（请求到达，回 ready）", model)
		}
		return true
	default:
		// loading / crashed / draining / sleeping：不可服务
		return false
	}
}

// releaseInflight 请求完成（成功或失败都算完成）：同一把锁下 计数−1。
// 最后一个在飞完成（归零）且卵仍 ready ⇒ 转「空窗计时中」（§7.1 补记第 1 行：
// 最后一个在飞请求完成 ⇒ 只记最后一次活动时间戳，不起定时器）。
func (m *Manager) releaseInflight(model string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sp, ok := m.procs[model]
	if !ok {
		return // 卵已被收走：无害空操作（竞态下的合法路径）
	}
	if sp.inflight > 0 {
		sp.inflight--
	}
	if sp.inflight != 0 {
		return
	}
	// 归零：最后一个在飞完成 ⇒ 转「空窗计时中」（只记时间戳，不起定时器——§7.7 修补 2）
	if sp.state == StateReady {
		sp.state = StateIdleArmed
		sp.lastUsed = time.Now() // 空窗计时起点 = 最后一个在飞完成时刻
		log.Printf("[backend] 空窗计时中: model=%s（在飞清零，阈值=%s）", model, eggIdleUnloadThreshold(sp.entry))
	}
}

// inflightCount 读某模型当前在飞数（观测面/交叉校验用；不持锁版本供测试与日志）。
func (m *Manager) inflightCount(model string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sp, ok := m.procs[model]; ok {
		return sp.inflight
	}
	return 0
}

// ── 批 2：异模型提前收卵（§7.7 末条「更优路径」）与观测面 ────────────────────────

// RequestModel 请求入口的状态机迁移（§7.7 末条 / §7.1 补记，同一把锁内完成）：
//   - 同模型请求（model == 当前在孵卵）：取消空窗——计时戳归零（刷新 lastUsed）、转回 ready、
//     继续用当前卵（不换卵、不停进程，§7.7 修补 3 请求侧）；
//   - 异模型请求（model != 当前在孵卵）：当前卵**无在飞** ⇒ 锁内赢权转 draining，返回 needUnload=true
//     ——调用方出锁后停进程、再走孵化流程装新模型（「600s 只是没人用的优化，不是必须占满」，§1.1）；
//     当前卵**有在飞** ⇒ 拒绝提前收卵（needUnload=false 且 blocked=true），等待在飞生成跑完
//     （不打断在飞——§7.2 / §13 Q6），调用方走排队等待路径。
//
// 返回 (needUnload, blocked)。请求未涉及当前卵（无驻留/卵不匹配）时返回 (false, false)。
func (m *Manager) RequestModel(model string) (needUnload, blocked bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 当前在孵卵 = ready / 空窗计时中 的那个（draining 已在收尾，无需重复动作）
	for name, sp := range m.procs {
		if sp.state != StateReady && sp.state != StateIdleArmed {
			continue
		}
		if name == model {
			// 同模型：取消空窗（§7.1 补记第 2 行）——计时戳归零、转 ready，不换卵不停进程
			sp.lastUsed = time.Now()
			sp.state = StateReady
			log.Printf("[backend] 空窗取消（同模型请求到达）: model=%s 回 ready", model)
			return false, false
		}
		// 异模型：提前收卵（前提无在飞；有在飞先等生成跑完——不硬杀，§7.2/Q6）
		if sp.inflight != 0 {
			log.Printf("[backend] 异模型请求 %s：当前卵 %s 有在飞（%d），先等生成跑完再收", model, name, sp.inflight)
			return false, true
		}
		if pinned, remain := pinState(sp, time.Now()); pinned {
			// 红线③：pin 未到期的卵不许提前收——走原加载路径（会按五档裁决处理 pin）
			if sp.pinStart {
				// GAP-20261105-01：显式 start 的短保护窗口内被异模型请求撞上 —— 如实点名，
				// 别让运维只看到「请求挂住 120s 然后照旧」而不知道为什么。
				log.Printf("[backend] ⏸ 收卵推迟：%s 在 start-pin 窗口内（请求 %s，剩余 %.0fs）",
					name, model, remain)
			}
			return false, true
		}
		sp.state = StateDraining // 锁内赢权
		log.Printf("[backend] 异模型请求 %s：提前收卵 %s（无在飞，锁内置 draining）", model, name)
		return true, false
	}
	return false, false
}

// StateOf 读某模型当前状态（观测面 / §5.4 只读回答「此刻处于 ready 还是空窗计时中」）。
// 未驻留返回空串。
func (m *Manager) StateOf(model string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sp, ok := m.procs[model]; ok {
		return sp.state
	}
	return ""
}

// IdleArmedRemainingS 某模型「空窗计时中」的剩余秒数；ok=false 表示不在计时中（或未驻留）。
func (m *Manager) IdleArmedRemainingS(model string) (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sp, ok := m.procs[model]
	if !ok || sp.state != StateIdleArmed {
		return 0, false
	}
	threshold := eggIdleUnloadThreshold(sp.entry)
	remain := threshold - time.Since(sp.lastUsed)
	if remain <= 0 {
		return 0, true
	}
	return remain.Seconds(), true
}

// ── 队列出队重校验 + 不打断在飞（批 3，§7.7 修补 4 / §7.2）────────────────────────

// qReq 等待队列项：切换期到达的请求挂起在此，出队时必须重校验当前卵。
type qReq struct {
	model string // 它要的模型（入队时的快照——出队时可能已不是当前卵）
	req   interface{}
	// eta 预计等待（Q5：排队必须含 ETA；出队/入队时估算填充）
	eta time.Duration
	// class 优先档（queue-class）：interactive > cocoon > batch，真源 shared/prio。
	// 空 ⇒ cocoon（Q-F：与主控 prioqueue 同一口径，老调用方零感知）。
	class prio.Class
	// seq 入队序号（push 内自增）：同档先来先服务；跨档也用它破平（判序是全序）。
	seq uint64
}

// p2Queue 最小等待队列（§7.2：切换期到达的请求挂起；§13 Q5：限长 + ETA）。
// mu 保护全部字段；notify 用于唤醒出队方。
type p2Queue struct {
	mu      sync.Mutex
	items   []qReq
	maxLen  int
	notify  chan struct{}
	dropped int
	nextSeq uint64 // 入队序号发号器（持 mu 自增；判序见 queue_class.go）
}

// newP2Queue 造一个限长队列（maxLen<=0 用默认 64）。
func newP2Queue(maxLen int) *p2Queue {
	if maxLen <= 0 {
		maxLen = 64
	}
	return &p2Queue{maxLen: maxLen, notify: make(chan struct{}, 1)}
}

// push 入队。队列满 ⇒ 立即 false（上层回 429——Q5：不排队、不挂起）。
func (q *p2Queue) push(r qReq) bool {
	q.mu.Lock()
	if len(q.items) >= q.maxLen {
		q.mu.Unlock()
		return false
	}
	q.nextSeq++
	r.seq = q.nextSeq // 序号由队列发，调用方不必传：同档 FIFO 只认它
	q.items = append(q.items, r)
	q.mu.Unlock()
	select {
	case q.notify <- struct{}{}:
	default:
	}
	return true
}

// popDequeue 出队 + 重校验（§7.7 修补 4 核心）：取**服务序第 0 名**（queue-class：
// 高档先、同档按入队序号）后，先问当前卵是不是它要的模型——
//   - 一致 ⇒ 正常出队；
//   - 不一致（卵已换/已被收）⇒ **不得直接转发**：把该项重新送回队首并返回 mismatch，
//     让上层重走孵化流程（Start/doStart 那条）；重走时该项仍留在队首，避免饿死。
//
// 返回 (item, ok, mismatch)。ok=false 且 mismatch=false 表示队列空（等待 notify 或直接返回）。
// 并发消费语义：每项恰好被一个消费者取走——重校验（currentModel 回调）与摘除在同一个
// 临界区内完成，检查通过即摘除；检查失败（卵已换）⇒ 不摘、上报 mismatch。
// （注：currentModel 回调在持锁状态下调用——实现必须只做无阻塞的读；如需读 Manager
// 状态请用已缓存的值或 Manager 提供的快照，不得回调里再抢同一把锁。）
func (q *p2Queue) popDequeue(currentModel func() string, wait bool) (qReq, bool, bool) {
	for {
		q.mu.Lock()
		if len(q.items) == 0 {
			q.mu.Unlock()
			if !wait {
				return qReq{}, false, false
			}
			<-q.notify
			continue
		}
		// 服务序第 0 名（queue-class：高档先，同档按入队序号）—— 不是切片第 0 位。
		idx := q.bestIndexLocked()
		head := q.items[idx]
		if head.model != currentModel() {
			// 重校验不一致：卵已换 ⇒ 不出队、上报 mismatch（上层重走孵化；该项保持不动）
			q.mu.Unlock()
			return head, false, true
		}
		// 一致 ⇒ 同临界区内摘除（每项恰好被一个消费者取走；保序删除，不打乱同档 FIFO）
		q.items = append(q.items[:idx], q.items[idx+1:]...)
		q.mu.Unlock()
		return head, true, false
	}
}

// lenOf 当前队列长度（观测面）。
func (q *p2Queue) lenOf() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// dropHead 摘除并返回**服务序第 0 名**（队空 ⇒ ok=false）。供「重走孵化后仍不匹配」的
// 兜底使用，避免该项卡死饿死后续项（见 waitqueue.go WaitQDropHead）。
// ★ 必须与 popDequeue 选中**同一件**（同一个 bestIndexLocked）；
// 否则兜底会摘错件：低档件被误杀，而真正装不起来的那件永远留在队首。
func (q *p2Queue) dropHead() (qReq, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return qReq{}, false
	}
	idx := q.bestIndexLocked()
	head := q.items[idx]
	q.items = append(q.items[:idx], q.items[idx+1:]...)
	return head, true
}

// peekAll 取当前队列快照（观测面/测试断言用，不出队）。
func (q *p2Queue) peekAll() []qReq {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]qReq, len(q.items))
	copy(out, q.items)
	// ★ 观测面按**服务序**返回（不按入队位）：否则 WaitQHeadETA / SSE 报的「队头」
	//   会是个 batch 件，而真正下一件是刚到的交互件 —— 读数与派发对不上。
	//   （排的是 out 副本，队列本体顺序不动；判序与出队共用同一份 outranks。）
	sort.SliceStable(out, func(i, j int) bool { return outranks(out[i], out[j]) })
	return out
}

// p2QueueCapacity 队列限长默认值（Q5：队列必须限长——一满立即 429，防雪崩）。
const p2QueueCapacity = 64
