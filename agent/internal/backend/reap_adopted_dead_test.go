package backend

// reap_adopted_dead_test.go —— GAP-20261129-06 的牙。
//
// 守三件事：
//  1. 账本接管（proc==nil）的引擎、端口不通 ⇒ 改判 crashed 并清 port/enginePID（这就是「不再假 ready」）
//  2. 端口通 ⇒ 一个字不动（不许把活的判死 —— 那是更贵的错）
//  3. 有 proc 的条目不由本方法管（Wait 回收者负责，本方法不许越界抢它的活）

import (
	"net"
	"os/exec"
	"testing"
	"time"
)

// openPort 起一个真监听，返回端口与关闭函数。
func openPort(t *testing.T) (int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("起临时监听失败：%v", err)
	}
	return ln.Addr().(*net.TCPAddr).Port, func() { _ = ln.Close() }
}

// closedPort 拿一个刚刚释放的端口（几乎不可能有人监听）。
func closedPort(t *testing.T) int {
	t.Helper()
	p, closeIt := openPort(t)
	closeIt()
	return p
}

// ① 端口不通 ⇒ crashed（假 ready 的根治点）
func TestReapAdoptedDead_MarksCrashedWhenPortDead(t *testing.T) {
	m := &Manager{procs: map[string]*subproc{
		"dead": {state: StateReady, port: closedPort(t), enginePID: 12345},
	}}
	n := m.ReapAdoptedDead(200 * time.Millisecond)
	if n != 1 {
		t.Fatalf("应清理 1 条，实得 %d", n)
	}
	sp := m.procs["dead"]
	if sp.state != StateCrashed {
		t.Errorf("应改判 %q，实得 %q", StateCrashed, sp.state)
	}
	if sp.port != 0 {
		t.Errorf("port 应清零，实得 %d", sp.port)
	}
	if sp.enginePID != 0 {
		t.Errorf("enginePID 应清零，实得 %d", sp.enginePID)
	}
	// 收尾之后 ResidentEngines 不许再收它（这是「不再写进快照」的直接判据）
	if got := m.ResidentEngines(); len(got) != 0 {
		t.Errorf("改判后 ResidentEngines 必须为空，实得 %+v", got)
	}
}

// ② 端口通 ⇒ 不许动（判死活的是更贵的错）
func TestReapAdoptedDead_KeepsAliveWhenPortOpen(t *testing.T) {
	port, closeIt := openPort(t)
	defer closeIt()
	m := &Manager{procs: map[string]*subproc{
		"alive": {state: StateReady, port: port, enginePID: 999},
	}}
	if n := m.ReapAdoptedDead(200 * time.Millisecond); n != 0 {
		t.Fatalf("活的引擎不许被清理，实得清理 %d 条", n)
	}
	sp := m.procs["alive"]
	if sp.state != StateReady || sp.port != port {
		t.Errorf("活的引擎必须原样保留，实得 state=%q port=%d", sp.state, sp.port)
	}
	if got := m.ResidentEngines(); len(got) != 1 || got[0].Port != port {
		t.Errorf("活的引擎必须仍在 ResidentEngines 里，实得 %+v", got)
	}
}

// ③ 有 proc 的条目归 Wait 回收者管，本方法不许碰
func TestReapAdoptedDead_SkipsOwnedProc(t *testing.T) {
	m := &Manager{procs: map[string]*subproc{
		"owned": {state: StateReady, port: closedPort(t), proc: &exec.Cmd{}},
	}}
	if n := m.ReapAdoptedDead(200 * time.Millisecond); n != 0 {
		t.Fatalf("有 proc 的条目不该被本方法处置，实得清理 %d", n)
	}
	if sp := m.procs["owned"]; sp.state != StateReady {
		t.Errorf("有 proc 的条目 state 不许变，实得 %q", sp.state)
	}
}

// ④ nil Manager / 空表 不许 panic
func TestReapAdoptedDead_NilAndEmpty(t *testing.T) {
	var m *Manager
	if n := m.ReapAdoptedDead(50 * time.Millisecond); n != 0 {
		t.Errorf("nil Manager 应回 0，实得 %d", n)
	}
	empty := &Manager{procs: map[string]*subproc{}}
	if n := empty.ReapAdoptedDead(50 * time.Millisecond); n != 0 {
		t.Errorf("空表应回 0，实得 %d", n)
	}
}
