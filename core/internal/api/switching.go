// switching.go —— 「换装中」标记（GAP-20261207-03 · 2026-12-07 · 设计-设备模型锁定 v0.4 第⑤条）。
//
// 病：`POST /api/control/load` 是异步受理（真正换模在后台），而 `POST /api/fleet/lock`
// 不判这个窗口 ⇒ 换装过程中仍可给该机加锁，锁会落到「正在换模」的机上（判据 12 类场景）。
//
// 治：Load 受理时给该机打一个**带 TTL 的换装标记**；FleetLock 见到标记 ⇒ 409，并提示等换装完成。
// ★ 只在内存里（重启即清）—— 标记是「此刻正在换」，不是持久事实；TTL 到点自动失效，
//
//	防「换装崩了 ⇒ 该机永远锁不上」。
package api

import (
	"strings"
	"sync"
	"time"
)

// switchingTTL —— 换装窗口上界（llama.cpp 换 30B 级模型实测 1~3 分钟；到点自动失效，防换装崩了把该机永久锁死）。
const switchingTTL = 3 * time.Minute

var (
	switchingMu   sync.Mutex
	switchingTill = map[string]time.Time{}
)

// markSwitching —— 记「该机正在换装」。machine 为空 ⇒ 不记。
func markSwitching(machine string) {
	machine = strings.TrimSpace(machine)
	if machine == "" {
		return
	}
	switchingMu.Lock()
	defer switchingMu.Unlock()
	if switchingTill == nil {
		switchingTill = map[string]time.Time{}
	}
	switchingTill[machine] = time.Now().Add(switchingTTL)
}

// clearSwitching —— 换装结束（成功/失败）清标记。
func clearSwitching(machine string) {
	machine = strings.TrimSpace(machine)
	if machine == "" {
		return
	}
	switchingMu.Lock()
	defer switchingMu.Unlock()
	delete(switchingTill, machine)
}

// switchingSince —— 该机是否正处换装窗口；是则返回剩余时间。
func switchingSince(machine string) (time.Duration, bool) {
	machine = strings.TrimSpace(machine)
	if machine == "" {
		return 0, false
	}
	switchingMu.Lock()
	defer switchingMu.Unlock()
	till, ok := switchingTill[machine]
	if !ok {
		return 0, false
	}
	left := time.Until(till)
	if left <= 0 {
		delete(switchingTill, machine)
		return 0, false
	}
	return left, true
}
