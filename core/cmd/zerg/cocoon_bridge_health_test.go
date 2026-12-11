package main

// cocoon_bridge_health_test.go —— `cocoon status` 的 bridge_alive 独立字段（任务 cocoon-bridge-health）。
//
// 判据（验收「status 输出含 bridge_alive 独立字段，能与 alive 组合出四种情形」）：
//
//	① bridge_alive 与 alive **正交**：四种组合各造一次，两格读数必须按预期分叉 ——
//	   能做到这一点，才证明 bridge_alive 不是 alive 的别名。
//	② 「看着在」不算通：socket 文件在但没人听（stale）⇒ bridge_alive=false；
//	   只有 broker.json 的 pid、没 socket 件 ⇒ false。
//	③ 状态件缺失 ⇒ false/absent（✗ 默认 true）。

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// bridgeTestSetup —— 独立状态目录 + 一条真监听的 unix socket；返回 (socket 路径, 清理函数)。
func bridgeTestSetup(t *testing.T, listen bool) string {
	t.Helper()
	// ★ unix socket 路径上限约 104 字节：t.TempDir() 落在 lane 深目录里会 bind: invalid argument，
	// 这里显式取一个短根（只为测试用的 socket 件，不碰真实状态目录）。
	dir, err := os.MkdirTemp("/tmp", "zbr")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("ZERG_STATE_DIR", dir)
	if err := os.MkdirAll(filepath.Join(dir, "broker"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	sock := filepath.Join(dir, "broker", "ai.sock")
	if !listen {
		return sock
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("Listen unix: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	return sock
}

func writeBrokerState(t *testing.T, pid int, sock string) {
	t.Helper()
	st := map[string]any{"pid": pid, "addr": "127.0.0.1:1", "started_at": "2026-11-05T00:00:00Z", "ai_socket": sock}
	b, _ := json.Marshal(st)
	if err := os.WriteFile(cocoonBrokerStateFile(), b, 0o644); err != nil {
		t.Fatalf("WriteFile broker.json: %v", err)
	}
}

// ④ 四种组合的表：alive = (pid 活 ∧ phase running)，bridge = 真探。
func TestBridgeAliveOrthogonalToAlive(t *testing.T) {
	deadPID := 999999 // 几乎不可能撞上真进程

	cases := []struct {
		name                   string
		pid                    int
		brokerLive, sockListen bool
		wantAlive, wantBridge  bool
		wantBridgeState        string
	}{
		{"进程在+桥通", os.Getpid(), true, true, true, true, bridgeUp},
		{"进程在+桥断", os.Getpid(), false, false, true, false, bridgeDown},
		{"进程死+桥通", deadPID, true, true, false, true, bridgeUp},
		{"进程死+桥死", deadPID, false, false, false, false, bridgeDown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sock := bridgeTestSetup(t, c.sockListen)
			brokerPID := deadPID
			if c.brokerLive {
				brokerPID = os.Getpid()
			}
			writeBrokerState(t, brokerPID, sock)

			m := &cocoon.Meta{ID: "c1", Phase: cocoon.PhaseRunning, PID: c.pid, Backend: "seatbelt"}
			pidAlive := m.PID > 0 && childTreeAlive(m.PID)
			state := cocoonStatusState(m, pidAlive)
			alive := m.Phase == cocoon.PhaseRunning && state == aliveStateAlive

			gotBridge, gotState := cocoonBridgeProbe()
			if alive != c.wantAlive {
				t.Fatalf("alive=%v，期望 %v（state=%s）", alive, c.wantAlive, state)
			}
			if gotBridge != c.wantBridge {
				t.Fatalf("bridge_alive=%v，期望 %v（bridge_state=%s）", gotBridge, c.wantBridge, gotState)
			}
			if gotState != c.wantBridgeState {
				t.Fatalf("bridge_state=%q，期望 %q", gotState, c.wantBridgeState)
			}
		})
	}
}

// ② 「看着在」不算通：socket 路径上放一个**普通文件**（件在、但不是 socket、没人听）
// ⇒ false/stale。这正是只 stat 不 dial 的实现会报 up 的那一格。
func TestBridgeAliveStaleSocketIsFalse(t *testing.T) {
	sock := bridgeTestSetup(t, false)
	if err := os.WriteFile(sock, []byte("not a socket"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	writeBrokerState(t, os.Getpid(), sock)

	got, state := cocoonBridgeProbe()
	if got || state != bridgeStale {
		t.Fatalf("非 socket 的件被判成 bridge_alive=%v state=%s（应 false/stale）", got, state)
	}
}

// ③ 没有状态件 ⇒ false/absent。
func TestBridgeAliveNoStateFileIsFalse(t *testing.T) {
	bridgeTestSetup(t, true)
	_ = os.Remove(cocoonBrokerStateFile())
	got, state := cocoonBridgeProbe()
	if got || state != bridgeAbsent {
		t.Fatalf("无状态件判成 bridge_alive=%v state=%s（应 false/absent）", got, state)
	}
	// 有 pid 但状态件里 socket 记空（本档没开 socket 面）⇒ 也是 absent。
	writeBrokerState(t, os.Getpid(), "")
	if got, state := cocoonBridgeProbe(); got || state != bridgeAbsent {
		t.Fatalf("socket 记空判成 %v/%s（应 false/absent）", got, state)
	}
}
