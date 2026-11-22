// served_info.go —— 「谁在应答」五格（缺口 GAP-20261019-01 的可分辨面）。
//
// 背景：原先这段与 `Manager.ServedInfo` 一起长在 `default_pin.go` 里（默认模型上钉那件）。
// 2026-11-23 Mr2109 定：**机器级默认模型整件删除**（全系统只有一个对话默认模型，core 侧
// `chat-default-model.json`）。但「响应头里点名实际应答的那一枚」是**独立功能**，与"默认"
// 无关 ⇒ 本件把它独立重写，语义不变、不含任何 default-model 判据。
//
// 为什么必须由子端报、不能由请求的 model 推断：路由表、请求参数、队列都可能与"真正驻留的那一枚"
// 不同（默认模型被挤掉时正是这样）。调用方据此分辨"谁在答"，✗ 不许拿请求名当答案。
package backend

import "time"

// ServedInfoT 一次应答的实际服务方。
type ServedInfoT struct {
	Model  string
	Host   string
	Port   int
	Pid    int
	Pinned bool // 是否在 pin 窗口内（显式 start-pin 或人工 pin）
}

// PinnedHeaderValue 头部取值（"1"/"0"，✗ 不写 true/false）。
func (s ServedInfoT) PinnedHeaderValue() string {
	if s.Pinned {
		return "1"
	}
	return "0"
}

// ServedInfo 返回该模型**实际驻留且 ready** 的服务方；不在驻留表 / 未就绪 ⇒ false。
//
// pid 口径：孵化路径 `sp.proc` 恒 nil ⇒ 用 `enginePID`（实读到空间内引擎 pid）；
// 裸 exec 路径 `enginePID` 为 0 ⇒ 用子进程 pid。两路都不猜。
func (m *Manager) ServedInfo(model string) (ServedInfoT, bool) {
	if m == nil {
		return ServedInfoT{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sp, ok := m.procs[model]
	if !ok || sp == nil || sp.state != StateReady {
		return ServedInfoT{}, false
	}
	pid := sp.enginePID
	if pid == 0 && sp.proc != nil && sp.proc.Process != nil {
		pid = sp.proc.Process.Pid
	}
	pinned := !sp.pinUntil.IsZero() && time.Now().Before(sp.pinUntil)
	return ServedInfoT{
		Model:  model,
		Host:   m.machine,
		Port:   sp.port,
		Pid:    pid,
		Pinned: pinned,
	}, true
}
