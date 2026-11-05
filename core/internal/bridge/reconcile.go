// reconcile.go —— 重连对齐：子端自报 running/pending，主控以此**纠偏**（缺口 #2 高的第三块）。
//
// 为什么必须由子端上报：断线期间主控那边只有「我派过它」这一条事实，
// 「它到底起跑没有 / 跑完没有」只有子端知道。所以对齐的输入**必须是子端的事实**，
// 主控的旧视图只做对拍、不做推断。
//
// 四种差异，四种处置（每条都钉死，✗ 不许有第五种"顺手重来"）：
//
//	① 子端 running、主控也记 running  ⇒ 一致，不动（corrected 不计）
//	② 子端 running、主控没记/记 queued ⇒ **认领**为 running（corrected+1；不会再被派发）
//	③ 子端 pending、主控记 running     ⇒ 降回 queued（corrected+1；**不标 failed**）
//	④ 主控记 running、子端 running 与 pending 都没有 ⇒ **orphaned（待裁）**，状态一字不动
//
// ★ ④ 为什么**不自动回队**：那条可能已经跑完、结果丢了 —— 回队 = 第二次执行。
//
//	这正是「不得用重连就重跑蒙混」的边界：自动路径只做「认领」与「降级」，从不做「重派」。
//
// ★ 本文件同样**没有 failed**：链路与对账都不产生失败判定（失败只来自执行结果）。
package bridge

import (
	"errors"
	"fmt"
	"sort"
)

// ErrNoMachine —— 上报没带机器名（fail-closed：✗ 不猜是谁）。
var ErrNoMachine = errors.New("bridge: 重连上报缺 machine（✗ 不猜机器）")

// Report —— 子端重连时自报的事实（线上 JSON 形状；两端各自构造/解码）。
//
// ★ 两个集合都必须是**子端此刻的真实视图**：
//   - Running：正在跑的任务号
//   - Pending：已收下、还没起跑的任务号
//
// 空集合是真事实（"一条都没有"），与"这一格没报"不是一回事 —— 解码侧用 nil 判后者。
type Report struct {
	Machine string   `json:"machine"`
	Running []string `json:"running"`
	Pending []string `json:"pending"`
}

// Alignment —— 一次对齐的结果（全部可机检；也是那条 ♻️ 日志的数字来源）。
type Alignment struct {
	Machine    string
	Running    int      // 子端自报在跑条数
	Pending    int      // 子端自报待跑条数
	Corrected  int      // 主控被纠偏的条数（认领 + 降级）
	Adopted    []string // ② 子端在跑、主控没记/记错 ⇒ 认领为 running
	Demoted    []string // ③ 主控记 running、子端说还没起跑 ⇒ 降回 queued
	Orphaned   []string // ④ 主控记 running、子端两处都没有 ⇒ 待裁（状态不动）
	Unexpected []string // 子端 pending 里有主控没登记过的号（上一代主控留下的？）
}

// Line —— 重连对齐的日志行（格式按任务书逐字：`♻️ bridge 重连 <machine> 对齐：running=<n> pending=<n> 纠偏=<n>`）。
func (a Alignment) Line() string {
	return fmt.Sprintf("♻️ bridge 重连 %s 对齐：running=%d pending=%d 纠偏=%d",
		a.Machine, a.Running, a.Pending, a.Corrected)
}

// Reconcile 拿子端事实纠偏主控登记册（纯内存 · 不加锁地调 Registry 的公开面）。
//
// 返回值里的三个列表只用于**留证**（日志/回执/测试），调用方不需要再解析。
func (r *Registry) Reconcile(rep Report) Alignment {
	r.mu.Lock()
	defer r.mu.Unlock()

	run := toSet(rep.Running)
	pend := toSet(rep.Pending)
	a := Alignment{Machine: rep.Machine, Running: len(run), Pending: len(pend)}

	// ② 子端在跑的事实优先：主控没记 ⇒ 认领（认领即挡住重复派发），记错机器 ⇒ 改记。
	for _, id := range sortedKeys(run) {
		e, ok := r.tasks[id]
		if !ok {
			r.tasks[id] = &registryEntry{TaskRecord: TaskRecord{
				ID: id, Machine: rep.Machine, Status: StatusRunning,
				Attempts: 1, Generation: 1,
			}}
			a.Adopted = append(a.Adopted, id)
			a.Corrected++
			continue
		}
		if e.Status == StatusDone || (e.Status == StatusRunning && e.Machine == rep.Machine) {
			continue // 已终态不翻回去（那是执行事实，链路无权改）；一致则不动
		}
		e.Status = StatusRunning
		e.Machine = rep.Machine
		if e.Attempts == 0 {
			e.Attempts = 1
		}
		if e.Generation == 0 {
			e.Generation = 1
		}
		a.Adopted = append(a.Adopted, id)
		a.Corrected++
	}

	// ③ 子端说"还没起跑" ⇒ 主控的 running 是旧视图，降回 queued（**不标 failed**）。
	for _, id := range sortedKeys(pend) {
		e, ok := r.tasks[id]
		if !ok {
			// 子端手上有、主控没登记：登一条 queued（它是子端队列里的事实），
			// 但**不派发**（已经在子端手上了，再派就是重复投递）。
			r.tasks[id] = &registryEntry{TaskRecord: TaskRecord{
				ID: id, Machine: rep.Machine, Status: StatusQueued, Generation: 1,
			}}
			a.Unexpected = append(a.Unexpected, id)
			a.Corrected++
			continue
		}
		if e.Status == StatusRunning {
			e.Status = StatusQueued
			a.Demoted = append(a.Demoted, id)
			a.Corrected++
		}
	}

	// ④ 主控记在跑、子端既不在 running 也不在 pending ⇒ 待裁（状态不动）。
	for id, e := range r.tasks {
		if e.Machine != rep.Machine || e.Status != StatusRunning {
			continue
		}
		if run[id] || pend[id] {
			continue
		}
		a.Orphaned = append(a.Orphaned, id)
	}
	sort.Strings(a.Orphaned)
	return a
}

// Bridge —— 一块桥的全部判据（判定 + 登记册 + 对齐），也是外部唯一入口。
//
// 三个方法就是三件事，语义互不渗透：
//
//	Heartbeat/Sweep  —— 只判链路（不碰任务）
//	Dispatch         —— 只查幂等（不判链路：断线时也一样拒重复派发）
//	Reconnect        —— 对账 + 恢复在线 + 两条日志
type Bridge struct {
	Mon *Monitor
	Reg *Registry
}

// New 造一块桥（cfg 零值即可用；Sink==nil ⇒ log.Printf）。
func New(cfg Config) *Bridge {
	return &Bridge{Mon: NewMonitor(cfg), Reg: NewRegistry()}
}

// Heartbeat 收一拍心跳（纯心跳 · 不带对账数据）。
//
// 恢复在线由数据本身触发（**无需人工**）；这拍没有 running/pending 事实 ⇒ 不做纠偏，
// 因此只写 `🔗 心跳恢复` 一行，不冒充 `♻️ 重连对齐` 那行（那行必须带真实数字）。
func (b *Bridge) Heartbeat(machine string) (Event, bool) {
	return b.Mon.Beat(machine, b.Mon.now())
}

// Sweep 判一轮离线（返回迁移事件；调用方按需处置 —— 本包不处置任务）。
func (b *Bridge) Sweep() []Event { return b.Mon.Sweep(b.Mon.now()) }

// State 现读一台机的链路态（online/offline/unknown）。
//
// ★ 与 Sweep 同一口时钟：投影面（`/api/fleet/status` 的 `link` 格）若自取 time.Now()，
// 注入时钟的测试与线上就是两套时间 —— 判决与读数必须同源。
func (b *Bridge) State(machine string) LinkState { return b.Mon.State(machine, b.Mon.now()) }

// Reconnect 子端重连上报：先按事实纠偏，再恢复在线，然后写日志。
//
// 顺序不可倒：日志里的 running/pending/纠偏 三个数必须来自**这一次**对齐。
// `♻️` 这行只在**真的重连**时写（此前判过离线，或静默已超阈值）；
// 链路一直好好的例行上报不冒充"重连"（否则运维日志里全是假重连）。
func (b *Bridge) Reconnect(rep Report) (Alignment, error) {
	if rep.Machine == "" {
		return Alignment{}, ErrNoMachine
	}
	a := b.Reg.Reconcile(rep)

	now := b.Mon.now()
	silent, seen := b.Mon.SilentFor(rep.Machine, now)
	reconnect := !seen || silent >= b.Mon.OfflineAfter() ||
		b.Mon.State(rep.Machine, now) == LinkOffline
	// 上报本身就是活着的证据 ⇒ 恢复在线（无需人工）。
	// quiet=reconnect：这拍要写的是更准的 ♻️ 对齐行，不再叠一条没有数字的 🔗。
	b.Mon.beat(rep.Machine, now, reconnect)

	if reconnect {
		b.Mon.sink(a.Line())
	}
	return a, nil
}

// toSet 去重（空串不算一条任务号 —— 缺 ≠ 有）。
func toSet(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		out[id] = true
	}
	return out
}

// sortedKeys 稳定顺序（对账结果的列表不随 map 迭代抖）。
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
