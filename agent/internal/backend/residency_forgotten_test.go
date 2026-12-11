// residency_forgotten_test.go —— 「账本记录过期、进程还在」那一路的找回判据。
//
// 缺口 GAP-20261105-01（下半）：`model stop` 对**正在跑**的进程回 not_resident ⇒
// 主控报「已在此状态（未装载）」。本组用例钉住「认哪一枚」的四条门槛：
//   - 记录过期（pid 换了 / 端口变了 / 已判 vanished）+ 权重身份逐字对上 ⇒ 认（能停）；
//   - 权重对不上 / 多枚命中 / 没记过账 / 已 released ⇒ 不认（红线②：绝不误杀）。
package backend

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// forgotTestManager 造一台 Manager 并把端口池**压到这几枚端口**上（池 = 设定面，
// 找回面只在这个区间里找；用例绝不碰真机池 9400-9499）。
func forgotTestManager(t *testing.T, weight string, ports ...int) *Manager {
	t.Helper()
	lo, hi := ports[0], ports[0]
	for _, p := range ports {
		if p < lo {
			lo = p
		}
		if p > hi {
			hi = p
		}
	}
	t.Setenv(EnvPortPool, fmt.Sprintf("%d-%d", lo, hi))
	return adoptTestManager(t, weight)
}

func writeForgottenWeight(t *testing.T) string {
	t.Helper()
	w := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(w, []byte("gguf"), 0o644); err != nil {
		t.Fatal(err)
	}
	return w
}

// 记录已判 vanished（pid 已不在），但池里那一枚加载的正是这个名字的权重 ⇒ 认。
func TestAdoptForgotten_FindsLiveByWeightAfterVanished(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	weight := writeForgottenWeight(t)
	port := freePort(t)
	pid := spawnFakeEngine(t, weight, port)
	// 账本停在一个早已不在的 pid 上（真机形态：pid 换了、端口也换了）
	writeLedger(t, stateDir, "adopt-me", pid+1, port+1, ResidencyStateVanished)

	m := forgotTestManager(t, weight, port)
	m.mu.Lock()
	sp := m.adoptForgottenResidentLocked("adopt-me")
	m.mu.Unlock()
	if sp == nil {
		t.Fatal("记录过期但池里那一枚权重身份逐字对上 ⇒ 必须认（否则 stop 会报「未装载」）")
	}
	if sp.enginePID != pid || sp.port != port {
		t.Fatalf("认错进程：got pid=%d port=%d want pid=%d port=%d", sp.enginePID, sp.port, pid, port)
	}
}

// 账本里根本没有这个名字 ⇒ 绝不认（端口上有个 llama-server 不等于它是我们的）。
func TestAdoptForgotten_RefusesWithoutLedgerRecord(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	weight := writeForgottenWeight(t)
	port := freePort(t)
	pid := spawnFakeEngine(t, weight, port)
	// 账本只有**别人的**记录
	writeLedger(t, stateDir, "someone-else", pid, port, ResidencyStateLoaded)

	m := forgotTestManager(t, weight, port)
	m.mu.Lock()
	sp := m.adoptForgottenResidentLocked("adopt-me")
	m.mu.Unlock()
	if sp != nil {
		t.Fatal("没记过账 ⇒ 不得认（红线②：不许拿端口上有 llama-server 当凭据）")
	}
	if !pidAlive(pid) {
		t.Fatal("拒绝认领时不得触碰进程")
	}
}

// 记录是 released（人按的停）⇒ 绝不复活。
func TestAdoptForgotten_RefusesReleasedRecord(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	weight := writeForgottenWeight(t)
	port := freePort(t)
	pid := spawnFakeEngine(t, weight, port)
	writeLedger(t, stateDir, "adopt-me", pid, port, ResidencyStateReleased)

	m := forgotTestManager(t, weight, port)
	m.mu.Lock()
	sp := m.adoptForgottenResidentLocked("adopt-me")
	m.mu.Unlock()
	if sp != nil {
		t.Fatal("released = 人按的停 ⇒ 不得因端口上还有进程就把它认回来")
	}
}

// 记录过期，但池里那一枚加载的是**别的**权重 ⇒ 不认（会误杀别人的模型）。
func TestAdoptForgotten_RefusesForeignWeight(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	weight := writeForgottenWeight(t)
	other := writeForgottenWeight(t)
	port := freePort(t)
	pid := spawnFakeEngine(t, other, port)
	writeLedger(t, stateDir, "adopt-me", pid+1, port, ResidencyStateVanished)

	m := forgotTestManager(t, weight, port)
	m.mu.Lock()
	sp := m.adoptForgottenResidentLocked("adopt-me")
	m.mu.Unlock()
	if sp != nil {
		t.Fatalf("权重身份不符（%s ≠ %s）却认了 —— 会误杀别人的模型", weight, other)
	}
	if !pidAlive(pid) {
		t.Fatal("拒绝认领时不得触碰进程")
	}
}

// 池里有两枚都加载着同一份权重 ⇒ 证据不唯一，不认（宁可不认，不许猜）。
func TestAdoptForgotten_RefusesAmbiguousHits(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)
	weight := writeForgottenWeight(t)
	p1 := freePort(t)
	p2 := freePort(t)
	for p2 == p1 {
		p2 = freePort(t)
	}
	spawnFakeEngine(t, weight, p1)
	spawnFakeEngine(t, weight, p2)
	writeLedger(t, stateDir, "adopt-me", 1, p1, ResidencyStateVanished)

	m := forgotTestManager(t, weight, p1, p2)
	m.mu.Lock()
	sp := m.adoptForgottenResidentLocked("adopt-me")
	m.mu.Unlock()
	if sp != nil {
		t.Fatalf("两枚都命中（%d/%d）⇒ 不唯一，不得认", p1, p2)
	}
}
