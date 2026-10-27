//go:build !darwin

// backend_seatbelt_other.go — 非 darwin 平台上的 seatbelt 后端：**有类型、没能力**。
//
// 与 backend_nsjail_other.go 同一条口径（照着抄是对的，这不是重复）：
// 调用方要能不判平台就把后端名映射成一个 Backend；类型不存在会让每个调用点各写一遍
//
//	if runtime.GOOS == "darwin"
//
// 而且总有一处会忘。这里让五个动作**统一**返回 ErrBackendUnsupported —— 失败得早、
// 失败得明（不是「跑了个空茧」那种假成功）。
//
// ★ 也不许「降级成假后端」：FakeBackend 会把结果照预设吐出来，一个真茧被静默替换成
// 假后端，恰恰是「谎报能力」的那类缺陷。
package cocoon

import (
	"context"
	"fmt"
	"runtime"
)

// seatbeltUnsupported — 统一的「本平台没有 seatbelt 后端」错误（带平台名与动作名，便于审计）。
func seatbeltUnsupported(op string) error {
	return fmt.Errorf("%w: seatbelt 后端只在 %s 上可用（本平台 %s，%s 不可用）",
		ErrBackendUnsupported, PlatformDarwin, runtime.GOOS, op)
}

// Provision — 本平台不支持。
func (b *SeatbeltBackend) Provision(context.Context, *Spec) (Instance, error) {
	return Instance{}, seatbeltUnsupported("Provision")
}

// Exec — 本平台不支持。
func (b *SeatbeltBackend) Exec(context.Context, Instance, []string, ExecOpts) (ExecResult, error) {
	return ExecResult{}, seatbeltUnsupported("Exec")
}

// Mount — 本平台不支持。
func (b *SeatbeltBackend) Mount(context.Context, Instance, string, string, bool) error {
	return seatbeltUnsupported("Mount")
}

// Expose — 本平台不支持。
func (b *SeatbeltBackend) Expose(context.Context, Instance, int, string) (int, error) {
	return 0, seatbeltUnsupported("Expose")
}

// Destroy — 本平台不支持：这里什么都没 provision 过，返回 nil 等于假装「销毁成功」。
func (b *SeatbeltBackend) Destroy(context.Context, Instance) error {
	return seatbeltUnsupported("Destroy")
}

// Capabilities — 本平台没有这份能力：返回错误而不是一张「全 false 的表」
// （全 false 的表会被误读成「后端在，只是弱」；事实上是后端根本不在）。
func (b *SeatbeltBackend) Capabilities() (Capabilities, error) {
	return Capabilities{}, seatbeltUnsupported("Capabilities")
}

// InstancePIDs — 本平台不起进程 ⇒ 没有 pid 可报（空列表就是实话，不是错误）。
func (b *SeatbeltBackend) InstancePIDs(Instance) []int { return nil }

// InstancePIDStarts — 同上：没起过进程 ⇒ 没有起时刻可报（nil 就是实话）。
// ★ 与 PIDStartReporter 的语义对齐：没记成就报空，✗ 不编一个时刻去凑「两值都对上」。
func (b *SeatbeltBackend) InstancePIDStarts(Instance) map[int]string { return nil }

// ReapPersisted — 本平台没起过进程 ⇒ 也没有「按盘上句柄收」这回事：
// 返回 ErrBackendUnsupported 而不是 nil（nil 会被读成「收干净了」）。
func (b *SeatbeltBackend) ReapPersisted(context.Context, Instance, []int) error {
	return seatbeltUnsupported("ReapPersisted")
}

// ReapPersistedVerified — 同上（防复用那一维在本平台没有对象可核）。
func (b *SeatbeltBackend) ReapPersistedVerified(context.Context, Instance, []int, map[int]string) error {
	return seatbeltUnsupported("ReapPersistedVerified")
}

// DetachedStatus — 本平台没起过后台档进程 ⇒ 一律「已退 + RC=1」
// （✗ 不许报 RC=0：0 会被读成「正常完成」）。
func (b *SeatbeltBackend) DetachedStatus(int) (bool, bool, ExecResult) {
	return false, true, ExecResult{RC: 1}
}
