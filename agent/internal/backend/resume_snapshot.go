// resume_snapshot.go —— 「换件续驻」的只读快照面（2026-11-06）。
//
// 病：`make build` 换掉 bin/zerg-agentd 后必须重启 agentd 才生效（这一条不变），而 agentd 收
// SIGTERM 走 `Manager.Stop()`（manager.go:672）逐枚卸载在跑引擎 ⇒ 换完件端口从 200 变 000、
// chat 报 503「模型未驻留」，且没人记得当初跑的是哪一枚。
//
// 本件只做一件事：让 agentd 在**停之前**拿得到「现在跑着哪几枚 · 端口 · 真 argv」，
// 由 main 落盘、新进程据此重新驻留。✗ 不改状态机、✗ 不碰 m.procs、✗ 不自动重拉（那是 main 的显式动作）。
package backend

import (
	"sort"
)

// ResidentEngine 一枚在跑引擎的换件快照（model id + 端口 + 真 argv）。
// Argv 只作证据留痕（续驻走 Manager.Start，按注册表重建 argv）；拿不到就不填，不猜。
type ResidentEngine struct {
	Model string   `json:"model"`
	Port  int      `json:"port"`
	Argv  []string `json:"argv,omitempty"`
}

// ResidentEngines 返回当前托管且在跑的引擎快照（按 model 名排序 · 只读 · 不触发巡检/装载）。
//
// 口径：state=ready / idle_armed / sleeping 且 port>0 —— 「能服务或正在空窗里等着服务」的都算在跑；
// loading（还没起来）/ crashed（已经不在）不算。引擎 pid 分支（账本接管的进程，proc=nil）也收，
// argv 用 `ps` 回读真命令行；读不到就空着，✗ 不拿「我们打算起什么」冒充。
func (m *Manager) ResidentEngines() []ResidentEngine {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ResidentEngine, 0, len(m.procs))
	for name, sp := range m.procs {
		if sp == nil || sp.port <= 0 {
			continue
		}
		switch sp.state {
		case StateReady, StateIdleArmed, StateSleeping:
		default:
			continue
		}
		e := ResidentEngine{Model: name, Port: sp.port}
		if sp.proc != nil {
			e.Argv = append([]string(nil), sp.proc.Args...)
		} else if sp.enginePID > 0 {
			if argv, err := readProcessArgv(sp.enginePID); err == nil {
				e.Argv = argv
			}
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Model < out[j].Model })
	return out
}
