// residency_adopt.go —— 「账与进程脱节」的收口（2026-11-05）。
//
// # 病（真机）
//
// agentd 重启后 `Manager.procs` 是空的，而上一代 spawn 的 llama-server 还活着（持有端口、
// 占着显存）。此时 `zerg model stop <名>` 走 UnloadBy：`m.procs[name]` 查不到 ⇒
// `skipped / reasons=not_resident` ⇒ 主控按幂等语义回「已在此状态（未装载）」。
// 结果：进程还在、命令说没装载、账本里那条还是 loaded —— 账与进程两套事实。
//
// # 治法（保守、可证伪）
//
// 只在**三条证据同时成立**时把账本里那条恢复成 m.procs 里的托管项（adopt）：
//
//	① 驻留账本里有该名字的 loaded 记录（这条记录只会在本端真观测到活进程时落盘）；
//	② 记录里的 pid 仍活着，且**监听该端口的正是这个 pid**；
//	③ 该 pid 的真 argv 的 -m/--model 逐字等于「名字 → 蛋 → 主权重」解析出的路径。
//
// 三条缺一 ⇒ 不接管（保持 not_resident）。这条闸门保证：绝不因为「端口上有个 llama-server」
// 就误杀别人的进程（红线②），认的只是**我们自己记过账、且权重身份对得上**的那一枚。
package backend

import (
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

// adoptLedgerResidentLocked 尝试把「账本里有、进程还在、权重身份对得上」的驻留恢复进
// m.procs。调用方必须持 m.mu（锁序 m.mu → resMu）。
//
// 返回 nil = 三条证据不齐，不接管。
func (m *Manager) adoptLedgerResidentLocked(name string) *subproc {
	if m == nil || residencyDisabled() {
		return nil
	}
	m.resMu.Lock()
	m.residencyLoadLocked()
	var pid, port int
	if rec := m.residency[name]; rec != nil && rec.State == ResidencyStateLoaded {
		pid, port = rec.PID, rec.Port
	}
	m.resMu.Unlock()
	if pid <= 0 || port <= 0 || !pidAlive(pid) {
		return nil
	}
	entry, ok := m.registry.Get(name)
	if !ok || entry == nil {
		return nil
	}
	weight, eggDir, _, werr := resolveStartWeight(name, entry)
	if werr != nil {
		log.Printf("[backend] 账本接管跳过 %s：权重解析不出（%v）", name, werr)
		return nil
	}
	if verr := verifyWeightIdentity(name, strings.TrimSpace(entry.Egg), weight, eggDir, pid, port); verr != nil {
		log.Printf("[backend] 账本接管跳过 %s：%v", name, verr)
		return nil
	}
	sp := &subproc{
		model:     name,
		entry:     entry,
		port:      port,
		enginePID: pid, // 无 exec.Cmd 句柄 ⇒ 停机走 enginePID 分支（见 stopSubproc）
		state:     StateReady,
		lastUsed:  time.Now(),
	}
	log.Printf("[backend] 账本接管：%s pid=%d port=%d 权重=%s（进程仍在、身份已对账 ⇒ 恢复托管，可被 stop/TTL 收走）",
		name, pid, port, weight)
	return sp
}

// adoptForgottenResidentLocked —— 账本里**记过这个名字**、但那条记录已经过期
// （pid 换了 / 端口变了，乃至已被巡检判 vanished），而端口池里确有一枚进程加载的正是
// 「这个名字 → 蛋 → 主权重」解析出的那份权重 ⇒ 认它。
//
// # 为什么还要这一手（真机 · 2026-11-05 · Mr2109）
//
// `example-35b-v2-1.5-9b` 的账停在 pid=29748/port=9401（已 vanished），而池里 pid=16828 正加载
// `~/models/example-35b-v2-1.5-9B/example-35b-v2-1.5-9B-Q5_K_M.gguf` 听 9400。记录的那一枚没了、
// 真的那一枚还在 ⇒ 只看记录里的 pid 就核不到，`model stop` 回 not_resident，主控遂报
// 「已在此状态（未装载）」—— 对正在跑的进程说了假话（GAP-20261105-01 的下半）。
//
// # 门槛（与 adoptLedgerResidentLocked 同一档证据，另加三条）
//
//	① 账本里**有**该名字的记录，且不是 `released`（released = 人按的停，绝不复活）；
//	② 池内（portPoolBounds —— 与 findFreePort 同一区间）只有**一个** pid 的 argv `-m`
//	   逐字指向该名字解析出的权重（零枚/多枚 ⇒ 不判，宁可不认）；
//	③ 该 pid 的 argv `--port` 若写了，必须与它真在听的端口一致；
//	④ 该 pid 不得已被本端以**别的名字**托管（否则重复记账、误停别人名下的卵）。
//
// 任何一条不齐 ⇒ nil（UnloadBy 保持 not_resident；红线②：端口上有个 llama-server
// 不等于它是我们的那一枚）。本函数**只识别、不动手** —— 动手仍在 UnloadBy 的唯一收口
// evictSubprocLocked → stopByPID。
func (m *Manager) adoptForgottenResidentLocked(name string) *subproc {
	if m == nil || residencyDisabled() {
		return nil
	}
	m.resMu.Lock()
	m.residencyLoadLocked()
	rec := m.residency[name]
	m.resMu.Unlock()
	if rec == nil || rec.State == ResidencyStateReleased {
		return nil
	}
	entry, ok := m.registry.Get(name)
	if !ok || entry == nil {
		return nil
	}
	weight, eggDir, _, werr := resolveStartWeight(name, entry)
	if werr != nil {
		log.Printf("[backend] 找回在跑者跳过 %s：权重解析不出（%v）", name, werr)
		return nil
	}
	lo, hi := portPoolBounds()
	listeners, lerr := listenerPIDsInRangeFn(lo, hi)
	if lerr != nil {
		log.Printf("[backend] 找回在跑者跳过 %s：读端口区间 %d-%d 失败（%v）", name, lo, hi, lerr)
		return nil
	}
	managedBy := map[int]string{}
	for other, sp := range m.procs {
		if sp == nil {
			continue
		}
		if pid := enginePIDOf(sp); pid > 0 {
			managedBy[pid] = other
		}
	}
	type hit struct{ pid, port int }
	var hits []hit
	for pid, port := range listeners {
		if pid <= 0 || port <= 0 {
			continue // -1 = 同 pid 多端口，证据不唯一
		}
		if other, taken := managedBy[pid]; taken && other != name {
			continue
		}
		argv, aerr := readProcessArgvFn(pid)
		if aerr != nil {
			continue
		}
		actual, hasArg := modelArgValue(argv)
		switch {
		case hasArg:
			if !sameWeightPath(actual, weight) {
				continue
			}
		case eggDir != "":
			if !argvPointsAt(argv, eggDir) {
				continue
			}
		default:
			continue
		}
		if p, ok := portArgValue(argv); ok && p != port {
			continue
		}
		hits = append(hits, hit{pid, port})
	}
	if len(hits) != 1 {
		log.Printf("[backend] 找回在跑者跳过 %s：池内 %d-%d 权重身份命中 %d 枚（要恰好 1 枚才认）", name, lo, hi, len(hits))
		return nil
	}
	log.Printf("[backend] 找回在跑者：%s pid=%d port=%d 权重=%s（账本记录 state=%s，pid/端口已过期但权重身份逐字对上 ⇒ 恢复托管，可被 stop 收走）",
		name, hits[0].pid, hits[0].port, weight, rec.State)
	return &subproc{
		model:     name,
		entry:     entry,
		port:      hits[0].port,
		enginePID: hits[0].pid, // 无 exec.Cmd 句柄 ⇒ 停机走 enginePID 分支（见 stopSubproc）
		state:     StateReady,
		lastUsed:  time.Now(),
	}
}

// stopByPID 对「没有 exec.Cmd 句柄」的托管进程（账本接管项）执行引擎定义的停机计划。
func (m *Manager) stopByPID(pid int, entry *registry.ModelEntry) {
	if pid <= 0 {
		return
	}
	plan := stopPlanFor(entry)
	if len(plan.Cmd) > 0 {
		out, cerr := exec.Command(plan.Cmd[0], plan.Cmd[1:]...).CombinedOutput()
		if cerr != nil {
			log.Printf("[backend] 引擎停机命令失败（回落信号 %v）：%v（输出：%s）", plan.Signal, cerr, strings.TrimSpace(string(out)))
		}
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		log.Printf("[backend] 接管进程 pid=%d 找不到：%v", pid, err)
		return
	}
	if err := p.Signal(plan.Signal); err != nil {
		log.Printf("[backend] 接管进程 pid=%d 信号 %v 发送失败: %v", pid, plan.Signal, err)
	}
	deadline := time.Now().Add(plan.Grace)
	for time.Now().Before(deadline) {
		if !pidAlive(pid) {
			log.Printf("[backend] 接管进程 pid=%d 已退出", pid)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	if pidAlive(pid) {
		log.Printf("[backend] 接管进程 pid=%d 等待退出超时（grace=%s），发送 SIGKILL", pid, plan.Grace)
		_ = p.Kill()
		// ★ 2026-12-09（GAP-20261208-03 剩余面 · T11X 复核）：SIGKILL 之后**必须有界等待**。
		//   旧写法 kill 完立刻返回 ⇒ 控制面早已回 unload，台账/调用方看到 ok，进程可能还在（D 状态
		//   或子进程占管道）⇒ 表现为「egg stop 说停了、进程却活着」。这里等 10s，仍不消失就**如实报 pid**。
		killDeadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(killDeadline) {
			if !pidAlive(pid) {
				log.Printf("[backend] 接管进程 pid=%d SIGKILL 后已退出", pid)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		log.Printf("[backend] ⚠ 接管进程 pid=%d SIGKILL 后 10s 仍未退出 —— 台账会继续显示该 pid，需人工核查", pid)
	}
}
