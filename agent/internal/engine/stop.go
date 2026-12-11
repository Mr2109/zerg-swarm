package engine

import (
	"strings"
	"syscall"
	"time"
)

// DefaultGrace 未声明 grace_s 时的兜底优雅期。
//
// 为什么给 10s：本地推理引擎在停止时要落 KV / 关句柄，太短会打断它自己的清理；
// 太长则把「卡死的进程」拖住不让位。10 秒是实测 llama.cpp 与 rec 都能善终的窗口。
const DefaultGrace = 10 * time.Second

// StopPlan 一份引擎定义解析出的**停机计划**。
type StopPlan struct {
	Signal syscall.Signal // 先发的信号
	Grace  time.Duration  // 等它自己退出的上限；超时则强杀
	Cmd    []string       // 非空 ⇒ 优先用它请引擎自己停（signal 作为兜底）
}

// SignalByName 把信号名映射成 syscall 信号。
//
// 为什么要映射而不是直接收 syscall.Signal：
// 引擎定义是**数据**（YAML），里面只能写字面量 "TERM"/"INT"/"KILL"。
// 不认识的信号名一律回落 TERM —— 因为「发了不认识的信号」比「发 TERM」更可能造成僵死。
func SignalByName(name string) syscall.Signal {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "INT":
		return syscall.SIGINT
	case "KILL":
		return syscall.SIGKILL
	case "HUP":
		return syscall.SIGHUP
	case "QUIT":
		return syscall.SIGQUIT
	case "", "TERM":
		return syscall.SIGTERM
	default:
		return syscall.SIGTERM
	}
}

// StopPlanOf 从引擎定义取停机计划；未声明 stop 的引擎按 TERM + DefaultGrace。
func StopPlanOf(spec *EngineSpec) StopPlan {
	plan := StopPlan{Signal: syscall.SIGTERM, Grace: DefaultGrace}
	if spec == nil {
		return plan
	}
	s := spec.Stop
	if s.Signal != "" {
		plan.Signal = SignalByName(s.Signal)
	}
	if s.GraceS > 0 {
		plan.Grace = time.Duration(s.GraceS) * time.Second
	}
	if s.Kind == StopCmd && len(s.Cmd) > 0 {
		plan.Cmd = s.Cmd
	}
	return plan
}
