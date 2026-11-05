// residency_adopt_test.go —— 「账与进程脱节」的收口判据：只有三条证据齐全才接管。
package backend

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

// spawnFakeEngine 起一个真进程：argv 里带 `-m <weight>`，并真的监听 port。
// 返回 pid；测试结束由 t.Cleanup 收尸。
func spawnFakeEngine(t *testing.T, weight string, port int) int {
	t.Helper()
	code := fmt.Sprintf(`import socket,time
s=socket.socket(); s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
s.bind(("127.0.0.1",%d)); s.listen(1); time.sleep(60)`, port)
	cmd := exec.Command("python3", "-c", code, "-m", weight)
	if err := cmd.Start(); err != nil {
		t.Fatalf("起假引擎失败: %v", err)
	}
	pid := cmd.Process.Pid
	// 必须有人收尸：否则进程退出后成僵尸，pidAlive()（kill(pid,0)）仍然为真，
	// 会把「已退出」误判成「还在活」。真机上被接管的进程不是本端子进程，不存在这一层。
	go func() { _, _ = cmd.Process.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	// 等端口真的进入 LISTEN（否则 lsof 视图有窗口）
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ids, _ := portListenerPIDsFn(port); len(ids) > 0 {
			return pid
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("假引擎（pid=%d）没绑上端口 %d", pid, port)
	return 0
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port
}

// adoptTestManager 造一台 Manager：注册表里一枚指向 weight 的裸权重模型。
func adoptTestManager(t *testing.T, weight string) *Manager {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "agent_models.yaml")
	yaml := fmt.Sprintf("adopt-me:\n  backend: llama-server\n  file: %s\n  mem_gb: 1\n", weight)
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := registry.New(path)
	if err != nil {
		t.Fatalf("加载测试注册表失败: %v", err)
	}
	return NewManager(reg, "node-a")
}

func writeLedger(t *testing.T, stateDir, model string, pid, port int, state string) {
	t.Helper()
	doc := map[string]interface{}{
		"schema":     "zerg-egg-residency/1",
		"updated_at": time.Now().UTC().Format(time.RFC3339),
		"records": []map[string]interface{}{{
			"egg_id": model, "model": model, "pid": pid, "port": port, "state": state,
		}},
	}
	b, _ := json.Marshal(doc)
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "egg-residency.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// 三条证据齐全 ⇒ 接管成功，且能按 pid 真收掉进程（账与进程重新合一）。
func TestAdoptLedgerResident_AdoptsAndKills(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	weight := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(weight, []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	pid := spawnFakeEngine(t, weight, port)
	writeLedger(t, stateDir, "adopt-me", pid, port, ResidencyStateLoaded)

	m := adoptTestManager(t, weight)
	m.mu.Lock()
	sp := m.adoptLedgerResidentLocked("adopt-me")
	m.mu.Unlock()
	if sp == nil {
		t.Fatal("账本有记录 + pid 活 + 监听者/权重都对 ⇒ 必须接管")
	}
	if sp.enginePID != pid || sp.port != port {
		t.Fatalf("接管项 pid/port 不符：got (%d,%d) want (%d,%d)", sp.enginePID, sp.port, pid, port)
	}
	m.stopSubproc(sp)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !pidAlive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("接管项未被收掉（stopSubproc 的 enginePID 分支没生效）")
}

// 权限门槛：账本说 loaded，但该 pid 的真 argv 加载的是**别的**权重 ⇒ 绝不接管。
func TestAdoptLedgerResident_RefusesForeignWeight(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	weight := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(weight, []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other.gguf")
	if err := os.WriteFile(other, []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	pid := spawnFakeEngine(t, other, port) // 进程加载的是 other
	writeLedger(t, stateDir, "adopt-me", pid, port, ResidencyStateLoaded)

	m := adoptTestManager(t, weight) // 名字解析出 weight
	m.mu.Lock()
	sp := m.adoptLedgerResidentLocked("adopt-me")
	m.mu.Unlock()
	if sp != nil {
		t.Fatalf("权重身份不符（%s ≠ %s）却接管了 —— 会误杀别人的模型", weight, other)
	}
	if !pidAlive(pid) {
		t.Fatal("拒绝接管时不得触碰进程")
	}
	_ = strconv.Itoa
}

// 账本里没有 loaded 记录（已 released / vanished）⇒ 不接管。
func TestAdoptLedgerResident_RefusesNonLoadedRecord(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	weight := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(weight, []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	pid := spawnFakeEngine(t, weight, port)
	writeLedger(t, stateDir, "adopt-me", pid, port, ResidencyStateReleased)

	m := adoptTestManager(t, weight)
	m.mu.Lock()
	sp := m.adoptLedgerResidentLocked("adopt-me")
	m.mu.Unlock()
	if sp != nil {
		t.Fatal("非 loaded 记录不得接管")
	}
}
