//go:build darwin

// backend_seatbelt_reap_darwin_test.go — `[X]-7` 修复的五格（真跑，本机 darwin 才有意义）。
//
// 判据（每一格都断言**行为**，不只看错误串）：
//
//	① 正常进程            ⇒ 两值对上 ⇒ 收干净（pid 号与进程组都没了）
//	② pid 被复用（假 meta）⇒ 起时刻对不上 ⇒ **拒收**，进程**还活着**（一个都没杀）
//	③ 进程已死            ⇒ 幂等成功（nil，连调两次都是 nil）
//	④ 无起时刻（老 meta）  ⇒ **拒收**并明告，进程**还活着**
//	⑤ 真跑 `sleep 300`     ⇒ 真被杀（close 之后不再活着）
//
// ★ 负控（`neg/` 那份变体，见包内 README §4）：把起时刻比对**删掉** ⇒ ② 必须变红
//
//	（进程被杀掉）。变不红说明这道闸没牙，`backend_pid_starts` 只是装饰。
package cocoon

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// seatbeltProcState — 现读 pid 的「在不在」（ps 的判据，与 kill(0) 互相独立：
// 僵尸在 kill(0) 眼里是活的，ps 的 state=Z 能分开）。
func seatbeltProcState(t *testing.T, pid int) (alive bool, state string) {
	t.Helper()
	out, err := exec.Command("/bin/ps", "-o", "state=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return false, ""
	}
	st := strings.TrimSpace(string(out))
	return st != "", st
}

// seatbeltWaitDead — 等 pid 真不在了（最多 d）；返回最后的 state 便于报错。
func seatbeltWaitDead(t *testing.T, pid int, d time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(d)
	var state string
	for time.Now().Before(deadline) {
		alive, st := seatbeltProcState(t, pid)
		if !alive {
			return ""
		}
		state = st
		if strings.HasPrefix(strings.ToUpper(st), "Z") {
			// 僵尸：已经退出，只是还没被收尸者回收 ⇒ 对「进程还在跑」这件事而言已是死。
			// 再等一小会儿让收尸发生，好让下面的 kill(0) 判据也干净。
			time.Sleep(50 * time.Millisecond)
			if alive2, _ := seatbeltProcState(t, pid); !alive2 {
				return ""
			}
			continue
		}
		time.Sleep(50 * time.Millisecond)
	}
	return state
}

// seatbeltAssertAlive — 断言进程还在（拒收格必须过这一条：拒收 = 一个都没杀）。
func seatbeltAssertAlive(t *testing.T, pid int, why string) {
	t.Helper()
	alive, st := seatbeltProcState(t, pid)
	if !alive {
		t.Fatalf("%s：pid=%d 已经不在了（state=%q）—— 拒收不该杀任何进程", why, pid, st)
	}
}

// seatbeltSpawnSleep — 起一个后台档 `sleep <secs>`（真进程、真 setsid），返回 pid 与起时刻。
func seatbeltSpawnSleep(t *testing.T, be *SeatbeltBackend, inst Instance, secs string) (int, map[int]string) {
	t.Helper()
	ctx := context.Background()
	// 后台档必须落日志（见 ExecOpts 的硬约束：管道读端会随起进程消失 ⇒ EPIPE）。
	logPath := filepath.Join(inst.Root, "logs", "reap-test.log")
	if inst.Root == "" {
		logPath = filepath.Join(t.TempDir(), "reap-test.log")
	}
	res, err := be.Exec(ctx, inst, []string{"/bin/sleep", secs}, ExecOpts{Detach: true, LogPath: logPath})
	if err != nil {
		t.Fatalf("Exec(detach, sleep %s): %v", secs, err)
	}
	if res.PID <= 0 {
		t.Fatalf("后台档没给 pid（res=%+v）", res)
	}
	starts := be.InstancePIDStarts(inst)
	if start := starts[res.PID]; strings.TrimSpace(start) == "" {
		t.Fatalf("后端没记下 pid=%d 的起时刻（InstancePIDStarts=%v）—— [X]-7 的写入端没生效", res.PID, starts)
	}
	t.Cleanup(func() {
		// 兜底：测试半路失败时别把 sleep 留在机器上（用真起时刻收，走同一条闸）。
		_ = be.ReapPersistedVerified(context.Background(), inst, []int{res.PID}, be.InstancePIDStarts(inst))
	})
	return res.PID, starts
}

// ── ① 正常进程 ⇒ 收干净 ────────────────────────────────────────────────

func TestSeatbeltReapCell1Normal(t *testing.T) {
	be, inst, _ := seatbeltLiveBackend(t)
	pid, starts := seatbeltSpawnSleep(t, be, inst, "300")

	// 前置：活着，且现读起时刻与 meta 里的那格逐字相等（两值都对上）。
	if live, _ := seatbeltProcState(t, pid); !live {
		t.Fatalf("前置失败：pid=%d 没起来", pid)
	}
	now, err := seatbeltProcStart(pid)
	if err != nil {
		t.Fatalf("seatbeltProcStart(%d): %v", pid, err)
	}
	if !seatbeltSameStart(now, starts[pid]) {
		t.Fatalf("前置失败：现读起时刻 %q ≠ 记账 %q", now, starts[pid])
	}

	if err := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, starts); err != nil {
		t.Fatalf("① 正常进程应收干净，得到错误：%v", err)
	}
	if state := seatbeltWaitDead(t, pid, 3*time.Second); state != "" {
		t.Fatalf("① pid=%d 收完还活着（state=%q）", pid, state)
	}
	if seatbeltGroupAlive(pid) {
		t.Fatalf("① pid=%d 的进程组还在（只收了组长？）", pid)
	}
	t.Logf("① 正常进程 pid=%d 收干净（起时刻 %q）", pid, starts[pid])
}

// ── ② pid 被复用（假 meta）⇒ 拒收，进程仍在 ──────────────────────────────

func TestSeatbeltReapCell2PIDReused(t *testing.T) {
	be, inst, _ := seatbeltLiveBackend(t)
	pid, starts := seatbeltSpawnSleep(t, be, inst, "300")

	// 假 meta：同一个 pid 号，起时刻换成一个「不是它」的值 —— 这就是 pid 复用后的样子。
	forged := map[int]string{pid: "Mon Jan  1 00:00:00 2001"}
	err := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, forged)
	if err == nil {
		t.Fatalf("② pid 复用（起时刻对不上）必须拒收，却返回 nil（进程已被杀 = 误杀）")
	}
	if !errors.Is(err, ErrReapIdentityUnverified) {
		t.Fatalf("② 拒收码不对：得到 %v（要 errors.Is ErrReapIdentityUnverified）", err)
	}
	if !strings.Contains(err.Error(), "复用") {
		t.Fatalf("② 拒收理由要说明「pid 被复用」，得到：%v", err)
	}
	seatbeltAssertAlive(t, pid, "② pid 复用")

	// 清理：真起时刻 ⇒ 收掉（证明拒收只是这一格，不是整条路坏掉）。
	if cerr := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, starts); cerr != nil {
		t.Fatalf("② 清理失败（真起时刻也收不掉）：%v", cerr)
	}
	t.Logf("② pid=%d 起时刻被伪造 ⇒ 拒收（%v），进程仍在；用真值收干净", pid, err)
}

// ── ③ 进程已死 ⇒ 幂等成功 ──────────────────────────────────────────────

func TestSeatbeltReapCell3AlreadyDead(t *testing.T) {
	be, inst, _ := seatbeltLiveBackend(t)
	pid, starts := seatbeltSpawnSleep(t, be, inst, "300")

	// 用**别的**手段杀掉（这里直接 SIGKILL 组，模拟「服务自己退了 / 有人先收过」）。
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	if state := seatbeltWaitDead(t, pid, 3*time.Second); state != "" {
		t.Fatalf("③ 前置失败：pid=%d 没死掉（state=%q）", pid, state)
	}

	// 已死 + 起时刻齐全 ⇒ 幂等成功。
	if err := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, starts); err != nil {
		t.Fatalf("③ 进程已死应幂等成功，得到：%v", err)
	}
	// 再收一次（同一份 meta）：还是 nil。
	if err := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, starts); err != nil {
		t.Fatalf("③ 第二次收（幂等）应为 nil，得到：%v", err)
	}
	// 已死 + **没有**起时刻：也不该拒收（刀都没处下，就没有「杀错」这回事）。
	if err := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, nil); err != nil {
		t.Fatalf("③ 已死且无起时刻也应幂等成功，得到：%v", err)
	}

	// ③b 僵尸档：起一个子进程、让它退出但**不 Wait**（留着僵尸），收它必须 nil。
	//   僵尸在 kill(pid,0) 眼里是活的、lstart 也读得到 ⇒ 不单列会假红。
	z := exec.Command("/bin/sh", "-c", "exit 0")
	if err := z.Start(); err != nil {
		t.Fatalf("③b 起僵尸: %v", err)
	}
	zpid := z.Process.Pid
	deadline := time.Now().Add(2 * time.Second)
	for {
		if seatbeltProcZombie(zpid) || !seatbeltPidRunning(zpid) {
			break
		}
		if time.Now().After(deadline) {
			_ = z.Wait()
			t.Fatalf("③b 没等到 pid=%d 变僵尸", zpid)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := be.ReapPersistedVerified(context.Background(), inst, []int{zpid}, nil); err != nil {
		t.Fatalf("③b 僵尸（无起时刻）应幂等成功，得到：%v", err)
	}
	_ = z.Wait()
	t.Logf("③ pid=%d 已死 ⇒ 三次调用都 nil（幂等）；③b 僵尸 pid=%d ⇒ nil", pid, zpid)
}

// ── ④ 无起时刻的旧 meta ⇒ 拒收并明告 ────────────────────────────────────

func TestSeatbeltReapCell4NoStartOldMeta(t *testing.T) {
	be, inst, _ := seatbeltLiveBackend(t)
	pid, starts := seatbeltSpawnSleep(t, be, inst, "300")

	// 老 meta：只有 backend_pids，没有 backend_pid_starts。
	err := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, nil)
	if err == nil {
		t.Fatalf("④ 无起时刻的旧 meta 必须拒收，却返回 nil（盲杀 = [X]-7 修回原形）")
	}
	if !errors.Is(err, ErrReapIdentityUnverified) {
		t.Fatalf("④ 拒收码不对：得到 %v", err)
	}
	if !strings.Contains(err.Error(), "起时刻") {
		t.Fatalf("④ 拒收理由要明说「没记起时刻」，得到：%v", err)
	}
	seatbeltAssertAlive(t, pid, "④ 老 meta 无起时刻")

	// 老入口（HandleReaper，同样没有起时刻）也必须拒收 —— 不许成为绕过校验的后门。
	if lerr := be.ReapPersisted(context.Background(), inst, []int{pid}); !errors.Is(lerr, ErrReapIdentityUnverified) {
		t.Fatalf("④ ReapPersisted（老入口）也应收敛到拒收，得到：%v", lerr)
	}
	seatbeltAssertAlive(t, pid, "④ 老入口")

	if cerr := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, starts); cerr != nil {
		t.Fatalf("④ 清理失败：%v", cerr)
	}
	t.Logf("④ pid=%d 无起时刻 ⇒ 拒收（%v），进程仍在；用真值收干净", pid, err)
}

// ── ⑤ 真跑 `sleep 300` ⇒ 真被杀 ────────────────────────────────────────

func TestSeatbeltReapCell5RealSleepKilled(t *testing.T) {
	be, inst, _ := seatbeltLiveBackend(t)
	pid, starts := seatbeltSpawnSleep(t, be, inst, "300")

	// 前置①：真是一个 `sleep 300`（cmdline 的判据在这里只用于**断言测试对象**，
	// 不用于收尾决策 —— 收尾的判据只有 pid + 起时刻）。
	cmdline, cerr := exec.Command("/bin/ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if cerr != nil {
		t.Fatalf("读 pid=%d 的 cmdline 失败：%v", pid, cerr)
	}
	if !strings.Contains(string(cmdline), "sleep 300") {
		t.Fatalf("前置失败：pid=%d 不是 sleep 300（cmdline=%q）", pid, strings.TrimSpace(string(cmdline)))
	}
	// 前置②：杀之前起时刻读得到（否则这一格证不了「两值都对上才杀」）。
	if _, serr := seatbeltProcStart(pid); serr != nil {
		t.Fatalf("前置失败：读不到 pid=%d 的起时刻：%v", pid, serr)
	}

	start := time.Now()
	if err := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, starts); err != nil {
		t.Fatalf("⑤ 收 sleep 300 失败：%v", err)
	}
	if state := seatbeltWaitDead(t, pid, 3*time.Second); state != "" {
		t.Fatalf("⑤ close 之后 sleep 300 还活着（state=%q）—— [X]-7 没修好", state)
	}
	// 起时刻也随之读不到了（同一个号若被复用，也不会是这一格）。
	if s, err := seatbeltProcStart(pid); err == nil {
		t.Fatalf("⑤ pid=%d 收完之后还读得到起时刻 %q（进程没死？）", pid, s)
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatalf("⑤ pid=%d 收完之后 kill(0) 仍成功（进程没死）", pid)
	}
	t.Logf("⑤ sleep 300 pid=%d 真被杀，耗时 %v（起时刻 %q）", pid, time.Since(start).Round(time.Millisecond), starts[pid])
}

// ── meta 面：pid + 起时刻 一起落盘、一起读回 ─────────────────────────────

func TestSeatbeltMetaPIDStartsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m := New("sb-meta", "egg", "owner")
	m.Backend = seatbeltBackendName
	m.BackendPIDs = []int{4242}
	m.BackendPIDStarts = map[int]string{4242: "Tue Oct 27 01:23:45 2026"}
	p := MetaPath(dir)
	if err := Save(p, m); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.BackendPIDStarts[4242] != "Tue Oct 27 01:23:45 2026" {
		t.Fatalf("起时刻没往返：%v", got.BackendPIDStarts)
	}

	// 空串那一格不许落盘（「假装记了」比缺格更难判）。
	bad := New("sb-meta-bad", "egg", "owner")
	bad.BackendPIDs = []int{4242}
	bad.BackendPIDStarts = map[int]string{4242: "   "}
	if err := Save(MetaPath(t.TempDir()), bad); !errors.Is(err, ErrInvalidMeta) {
		t.Fatalf("空的起时刻应被 Validate 拒，得到：%v", err)
	}
	// 非正 pid 也不许。
	bad2 := New("sb-meta-bad2", "egg", "owner")
	bad2.BackendPIDStarts = map[int]string{0: "Tue Oct 27 01:23:45 2026"}
	if err := Save(MetaPath(t.TempDir()), bad2); !errors.Is(err, ErrInvalidMeta) {
		t.Fatalf("pid=0 的起时刻应被 Validate 拒，得到：%v", err)
	}
}

// ── 并发安全：两个 pid 一起收（多服务茧） ────────────────────────────────

func TestSeatbeltReapTwoPIDs(t *testing.T) {
	be, inst, _ := seatbeltLiveBackend(t)
	pidA, _ := seatbeltSpawnSleep(t, be, inst, "300")
	pidB, _ := seatbeltSpawnSleep(t, be, inst, "300")
	if pidA == pidB {
		t.Fatalf("两个 exec 拿到同一个 pid（%d）", pidA)
	}
	starts := be.InstancePIDStarts(inst)
	if len(starts) != 2 {
		t.Fatalf("两个进程的起时刻应各一格，得到 %v", starts)
	}
	var wg sync.WaitGroup
	for _, pid := range []int{pidA, pidB} {
		wg.Add(1)
		go func(pid int) {
			defer wg.Done()
			if err := be.ReapPersistedVerified(context.Background(), inst, []int{pid}, starts); err != nil {
				t.Errorf("并发收 pid=%d 失败：%v", pid, err)
			}
		}(pid)
	}
	wg.Wait()
	for _, pid := range []int{pidA, pidB} {
		if state := seatbeltWaitDead(t, pid, 3*time.Second); state != "" {
			t.Fatalf("并发收之后 pid=%d 还在（state=%q）", pid, state)
		}
	}
}
