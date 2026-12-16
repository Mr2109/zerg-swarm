// gate_lock_heartbeat_test.go —— T-04 四组（全部可 `-race`）：
//
//	① 心跳正常 ⇒ 等锁方有界失败（不是无限等），且**不判死**；
//	② 持锁方心跳停（仍持有 flock）⇒ 等锁方**快速**判死（rc=2 · 点名持锁者 · 不接管）；
//	③ 活锁不误判：心跳一直在跳，超过 stale 窗口也不判死；
//	④ 双进程真抢锁 ⇒ 恰好一个成功，另一个明确退出（rc=2），不存在双持。
//
// 时间参数都压到秒级（beat=1s / stale=1~3s），故整组 < 10s。
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// lhBuf —— 带锁的 stderr 缓冲：心跳泵在**另一个 goroutine** 里写，测试主线同时读
// （`-race` 会当场抓 bytes.Buffer 的并发读写）。生产里传的是 os.Stderr，本身并发安全。
type lhBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *lhBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *lhBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// lhSetup —— 每个用例一把独立锁（`ZERG_GATE_LOCK_DIR` = 临时目录），时间旋钮按秒给。
// 不用 t.Parallel：t.Setenv 会 panic。
func lhSetup(t *testing.T, beat, stale int) {
	t.Helper()
	t.Setenv("ZERG_LOCK_HEARTBEAT_S", strconv.Itoa(beat))
	t.Setenv("ZERG_LOCK_STALE_S", strconv.Itoa(stale))
	t.Setenv("ZERG_GATE_LOCK_DIR", t.TempDir())
	t.Setenv("ZERG_GATE_NO_LOCK", "")
}

// lhWaitPresent —— 等首次心跳落盘（心跳泵的第一次写就在 announce 里，这里只挡文件系统延迟）。
func lhWaitPresent(t *testing.T, d time.Duration) gateLockBeatProbe {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		p := gateLockProbeBeat(gateInstanceLockPath(), time.Now())
		if p.Present || time.Now().After(deadline) {
			return p
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ① 心跳正常 ⇒ 等锁方最多等 stale 秒后报错（实际是毫秒级），且不判死。
func TestGateLockAliveHolderBoundedFail(t *testing.T) {
	lhSetup(t, 1, 3)
	var hb lhBuf
	lk, rc := gateRunAcquireInstance("t04-alive", &hb)
	if rc != exitOK || lk == nil {
		t.Fatalf("第一发要拿到锁，得到 rc=%d lock=%v · stderr=%q", rc, lk, hb.String())
	}
	defer lk.release()
	if p := lhWaitPresent(t, 2*time.Second); !p.Present {
		t.Fatalf("心跳没落盘：%+v · stderr=%q", p, hb.String())
	}

	var w bytes.Buffer
	start := time.Now()
	lk2, rc2 := gateRunAcquireInstance("t04-alive", &w)
	elapsed := time.Since(start)
	if lk2 != nil {
		lk2.release()
		t.Fatalf("第二发**不许**拿到锁（双持）")
	}
	if rc2 != exitUsage {
		t.Fatalf("第二发要 rc=%d（不给结论），得到 %d", exitUsage, rc2)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("等锁方等了 %v（上限 = stale 3s）—— 有界失败被破坏", elapsed)
	}
	out := w.String()
	if !strings.Contains(out, "🔒 锁 gate-run 心跳") {
		t.Errorf("要报心跳读数，stderr=%q", out)
	}
	if strings.Contains(out, "⇒ 判死") {
		t.Errorf("心跳还新 ⇒ **不许**判死，stderr=%q", out)
	}
	t.Logf("① 实测：elapsed=%v rc=%d", elapsed, rc2)
}

// ② 持锁方心跳停（flock 仍被持有）⇒ 快速判死：rc=2、点名 pid、不接管。
func TestGateLockStaleHolderFailsFast(t *testing.T) {
	lhSetup(t, 1, 1)
	var hb lhBuf
	lk, rc := gateRunAcquireInstance("t04-stale", &hb)
	if rc != exitOK || lk == nil {
		t.Fatalf("第一发要拿到锁，得到 rc=%d · stderr=%q", rc, hb.String())
	}
	defer lk.release()
	if lk.hb == nil {
		t.Fatalf("心跳没起（hb=nil）· stderr=%q", hb.String())
	}
	// 停泵但**不放锁**：模拟「进程活着、卡死、不再心跳」。
	lk.hb.stop()
	time.Sleep(1500 * time.Millisecond)
	p := gateLockProbeBeat(gateInstanceLockPath(), time.Now())
	if !p.Present || p.Age <= time.Second {
		t.Fatalf("夹具没造出 stale：present=%v age=%v", p.Present, p.Age)
	}

	var w bytes.Buffer
	start := time.Now()
	lk2, rc2 := gateRunAcquireInstance("t04-stale", &w)
	elapsed := time.Since(start)
	if lk2 != nil {
		lk2.release()
		t.Fatalf("判死**不等于接管**：第二发不许拿到锁")
	}
	if rc2 != exitUsage {
		t.Fatalf("要 rc=%d，得到 %d（stderr=%q）", exitUsage, rc2, w.String())
	}
	if elapsed > 1*time.Second {
		t.Fatalf("心跳已停还要等 %v —— 不是快速失败", elapsed)
	}
	out := w.String()
	for _, want := range []string{"⚠️ 锁 gate-run 心跳停", "判死", "kill -0", "不接管"} {
		if !strings.Contains(out, want) {
			t.Errorf("判死判词缺 %q，stderr=%q", want, out)
		}
	}
	// 原锁没被抢：第三发仍然拿不到。
	var w3 lhBuf
	if lk3, rc3 := gateRunAcquireInstance("t04-stale", &w3); lk3 != nil || rc3 != exitUsage {
		if lk3 != nil {
			lk3.release()
		}
		t.Fatalf("原持有者被抢锁了（第三发 rc=%d）", rc3)
	}
	t.Logf("② 实测：elapsed=%v rc=%d age=%v", elapsed, rc2, p.Age)
}

// ③ 活锁不误判：心跳正常跳 3 拍（> stale=2s），等锁方仍不判死。
func TestGateLockLiveHeartbeatNotJudgedDead(t *testing.T) {
	lhSetup(t, 1, 2)
	var hb lhBuf
	lk, rc := gateRunAcquireInstance("t04-live", &hb)
	if rc != exitOK || lk == nil {
		t.Fatalf("第一发要拿到锁，得到 rc=%d · stderr=%q", rc, hb.String())
	}
	defer lk.release()
	time.Sleep(3200 * time.Millisecond)

	p := gateLockProbeBeat(gateInstanceLockPath(), time.Now())
	if !p.Present {
		t.Fatalf("心跳行丢了：%+v", p)
	}
	if p.Age > 2*time.Second {
		t.Fatalf("心跳泵没在跳：age=%v（stale=2s）", p.Age)
	}
	var w bytes.Buffer
	lk2, rc2 := gateRunAcquireInstance("t04-live", &w)
	if lk2 != nil {
		lk2.release()
		t.Fatalf("双持")
	}
	if rc2 != exitUsage {
		t.Fatalf("rc=%d", rc2)
	}
	if strings.Contains(w.String(), "⇒ 判死") {
		t.Errorf("活锁被误判死，stderr=%q", w.String())
	}
	if n := strings.Count(hb.String(), "🔒 锁 gate-run 心跳"); n < 2 {
		t.Errorf("心跳日志只有 %d 行（应 ≥2）· stderr=%q", n, hb.String())
	}
	t.Logf("③ 实测：age=%v 心跳日志=%d 行", p.Age, strings.Count(hb.String(), "🔒 锁 gate-run 心跳"))
}

// TestGateLockHelperHolder —— ④ 的子进程夹具（只有带 ZERG_LOCK_HELPER=1 才真跑）。
func TestGateLockHelperHolder(t *testing.T) {
	if os.Getenv("ZERG_LOCK_HELPER") != "1" {
		t.Skip("helper only")
	}
	var eb bytes.Buffer
	lk, rc := gateRunAcquireInstance("t04-duel", &eb)
	if rc != exitOK || lk == nil {
		fmt.Fprintf(os.Stderr, "%s", eb.String())
		os.Exit(exitUsage)
	}
	fmt.Println("HELD")
	time.Sleep(3 * time.Second)
	lk.release()
	os.Exit(0)
}

// ④ 双进程真抢锁 ⇒ 恰好一个成功；另一个明确退出（rc=2），不存在双持。
func TestGateLockTwoProcessesOnlyOneWins(t *testing.T) {
	lhSetup(t, 1, 5)
	mk := func() (*exec.Cmd, *bytes.Buffer, *bytes.Buffer) {
		var out, errb bytes.Buffer
		c := exec.Command(os.Args[0], "-test.run=^TestGateLockHelperHolder$", "-test.timeout=60s")
		c.Env = append(os.Environ(), "ZERG_LOCK_HELPER=1")
		c.Stdout, c.Stderr = &out, &errb
		return c, &out, &errb
	}
	c1, o1, e1 := mk()
	c2, o2, e2 := mk()
	if err := c1.Start(); err != nil {
		t.Fatalf("起子进程 1：%v", err)
	}
	if err := c2.Start(); err != nil {
		_ = c1.Process.Kill()
		t.Fatalf("起子进程 2：%v", err)
	}
	err1, err2 := c1.Wait(), c2.Wait()

	code := func(err error) int {
		if err == nil {
			return 0
		}
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return -1
	}
	r1, r2 := code(err1), code(err2)
	held := strings.Count(o1.String(), "HELD") + strings.Count(o2.String(), "HELD")
	if held != 1 {
		t.Fatalf("要恰好一个 HELD，得到 %d：p1(code=%d,out=%q,err=%q) p2(code=%d,out=%q,err=%q)",
			held, r1, o1.String(), e1.String(), r2, o2.String(), e2.String())
	}
	if !((r1 == 0 && r2 == exitUsage) || (r2 == 0 && r1 == exitUsage)) {
		t.Fatalf("要 [0, %d] 两个退码，得到 [%d, %d] · p1err=%q p2err=%q",
			exitUsage, r1, r2, e1.String(), e2.String())
	}
	loser := e1.String()
	if r1 == 0 {
		loser = e2.String()
	}
	if !strings.Contains(loser, "已有在飞的门跑") || !strings.Contains(loser, "拒绝并发") {
		t.Errorf("败者要明确报「已有在飞的门跑 ⇒ 拒绝并发」，stderr=%q", loser)
	}
	t.Logf("④ 实测：p1 code=%d · p2 code=%d · HELD=%d", r1, r2, held)
}
