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
	}
}
