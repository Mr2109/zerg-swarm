// gate_wait_unknown_test.go —— 「`gate wait` 把判不出当收工」的**真 flock 夹具**判据（2026-10-27 拍）。
//
// 病（`alive-known-audit-20261027.md` §4.1 / §4.2，两处实锤）：
//
//	① `cmdGateWait` 只判 `!info.alive` ⇒ 证据互斥档（aliveKnown=false ∧ alive=false）**当场 break「收工」**：
//	   `--timeout 6` 的等待 0.1s 就返回、rc=0；`--exit-status` 还把整趟的 FAIL 透成 **rc=1（假红）**。
//	② `gate progress` 在判不出档退 0，而同屏 legend 写「8=判不出」、兄弟命令 `gate ps` 的 unknown 档退 8
//	   ⇒ 三口径不一。
//
// 拍板（本文件逐条钉住）：**判不出 ⇒ 退 8；`gate wait` 必须当「还没收工」继续等，不许 break。**
//
// 四档夹具（**真 flock**：锁由**另一个进程**持有 —— 同进程持锁 `F_GETLK` 看不见，只有跨进程才是真夹具）：
//
//	N2  残件·无人持锁（件在 · pid 已死 · flock free）  ⇒ alive_state=dead ：`gate wait` 0.1s 内 break、rc=0
//	N4b flock 真被持 ＋ 锁件 pid 已死（凭据不可信）     ⇒ alive_state=unknown：`gate wait --timeout 3` **等满 3s**、rc=8
//	N5  flock 真被持 ＋ pid 活但 lstart 对不上（疑复用） ⇒ alive_state=unknown：同上（progress 8 / wait 8）
//	N6  锁件正文读不到（锁件位置是个目录）             ⇒ alive_state=unknown：rc=8（与 `gate ps` N6 同号）
//
// ★ 负控有牙：三条 unknown 断言在**修前**必红（progress rc=0 / wait 0.1s 返回 rc=0 或 1），
// 修后必须绿 —— 判据不是「打印了判不出」，而是**退码与等待时长**。
package main_test

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ── 跨进程持锁的夹具子进程 ────────────────────────────────────────────────────────────────
//
// ★ 为什么必须跨进程：`F_GETLK` 按 POSIX 语义**忽略本进程自己**持有的锁 ⇒ 同进程里 flock 完再探，
// 探针只会报 free（假绿夹具）。故用一个子进程（本测试二进制自己）持 `LOCK_EX` 不放。

const gwFlockEnv = "ZERG_TEST_GW_FLOCK_LOCKPATH"

// TestGWFlockHolderHelper —— 子进程侧：拿 `LOCK_EX` 不放，就绪后把**自己的 pid** 写进 `<锁件>.ready`。
// 正常跑测试时（无 env）直接 Skip。
func TestGWFlockHolderHelper(t *testing.T) {
	path := os.Getenv(gwFlockEnv)
	if path == "" {
		t.Skip("不是持锁子进程（无 " + gwFlockEnv + "）⇒ 跳过")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644) // ✗ O_TRUNC：父进程写的锁件正文要留着
	if err != nil {
		t.Fatalf("持锁子进程打不开锁件：%v", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("持锁子进程拿不到 LOCK_EX：%v", err)
	}
	if err := os.WriteFile(path+".ready", []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		t.Fatalf("持锁子进程写就绪件失败：%v", err)
	}
	time.Sleep(10 * time.Minute) // 一直持着，直到父进程杀掉
}

// gwHoldFlock —— 起一个**独立进程**持锁，返回持锁者 pid（就绪件里读出来）。
func gwHoldFlock(t *testing.T, lockPath string) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestGWFlockHolderHelper$")
	cmd.Env = append(os.Environ(), gwFlockEnv+"="+lockPath)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatalf("起持锁子进程失败：%v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	ready := lockPath + ".ready"
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(ready); err == nil {
			if pid, e := strconv.Atoi(strings.TrimSpace(string(b))); e == nil && pid > 0 {
				// 再加一道：就绪件写了 ≠ 锁真拿到（子进程是**先拿锁后写件**，故够了）；这里再确认它活着。
				if out, _ := exec.Command("ps", "-o", "pid=", "-p", strconv.Itoa(pid)).Output(); strings.TrimSpace(string(out)) != "" {
					return pid
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("持锁子进程未就绪（%s 没出现 / pid 已不在）", ready)
	return 0
}

// ── 夹具 ────────────────────────────────────────────────────────────────────────────────

type gwFx struct {
	repo   string
	dir    string // 那一趟（含 results.tsv）
	lock   string // 锁件路径（= $ZERG_GATE_LOCK_DIR/gate-run.lock）
	lockOf string // 锁件目录
}

// gwNewFixture —— 一趟合成产物 ＋ 隔离的 TMPDIR / 趟根 / 锁件目录。
func gwNewFixture(t *testing.T, rows [][5]string) *gwFx {
	t.Helper()
	base := t.TempDir()
	t.Setenv("TMPDIR", base)
	t.Setenv("ZERG_GATE_RUN_ROOTS", "")           // 隔离：只扫本用例这一根（GAP-20261004-05）
	t.Setenv("ZERG_GATE_LANE_ROOTS", t.TempDir()) // 2026-11-05：车道面同样隔离（默认面已含 lanes/*/tmp）
	lockDir := filepath.Join(base, "lock")
	if err := os.MkdirAll(lockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZERG_GATE_LOCK_DIR", lockDir) // ⇒ 锁件就是 <lockDir>/gate-run.lock（同源解算）
	repo := syntheticRepo(t, "sleep 60\n")
	dir := filepath.Join(base, "zerg-gates-20261027-120000")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gpWriteTSV(t, dir, rows)
	// 压旧 mtime：证明「已收工」不是靠「文件新」蒙混（与既有用例同口径）。
	old := time.Now().Add(-30 * time.Minute)
	if err := os.Chtimes(filepath.Join(dir, "results.tsv"), old, old); err != nil {
		t.Fatal(err)
	}
	return &gwFx{repo: repo, dir: dir, lock: filepath.Join(lockDir, "gate-run.lock"), lockOf: lockDir}
}

// gwWriteLock —— 写锁件正文（pid/start 两行 · 写手方言之一）。
func gwWriteLock(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gwFixtureN2 —— 残件常态：锁件在、pid 已死、**没人持 flock** ⇒ 确定 free ⇒ dead（不是判不出）。
func gwFixtureN2(t *testing.T, rows [][5]string) *gwFx {
	fx := gwNewFixture(t, rows)
	gwWriteLock(t, fx.lock, "pid: 999999\nstart: 2026-10-27T10:00:00+08:00\n")
	return fx
}

// gwFixtureN4b —— 证据互斥：flock **真被持**，而锁件里的 pid 已不在进程表（凭据不可信）。
func gwFixtureN4b(t *testing.T, rows [][5]string) *gwFx {
	fx := gwNewFixture(t, rows)
	gwWriteLock(t, fx.lock, "pid: 999999\nstart: 2026-10-27T10:00:00+08:00\n")
	gwHoldFlock(t, fx.lock) // 另一个进程持 LOCK_EX（跨进程可见）
	return fx
}

// gwFixtureN5 —— 疑 PID 重用：flock 真被持、锁件 pid **活着**，但起跑时刻对不上。
func gwFixtureN5(t *testing.T, rows [][5]string) *gwFx {
	fx := gwNewFixture(t, rows)
	pid := gwHoldFlock(t, fx.lock) // 先起持锁者拿到真 pid
	gwWriteLock(t, fx.lock, "pid: "+strconv.Itoa(pid)+"\nstart: 2000-01-01T00:00:00+08:00\n")
	return fx
}

// gwFixtureN6 —— 探不动：锁件位置是个**目录** ⇒ 正文读不到 ⇒ lock_state=unknown ⇒ 判不出。
func gwFixtureN6(t *testing.T, rows [][5]string) *gwFx {
	fx := gwNewFixture(t, rows)
	if err := os.MkdirAll(fx.lock, 0o755); err != nil {
		t.Fatal(err)
	}
	return fx
}

// ── 读数小工具 ───────────────────────────────────────────────────────────────────────────

// gwProgress —— 跑 `gate progress --json alive,alive_state,finished`，解出记录（第二行）。
func gwProgress(t *testing.T, fx *gwFx) (int, map[string]json.RawMessage, string) {
	t.Helper()
	rc, out, errb := runZergRepo(t, fx.repo, "gate", "progress", "--dir", fx.dir, "--json", "alive,alive_state,finished")
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 {
		return rc, nil, errb + " · stdout=" + out
	}
	var rec map[string]json.RawMessage
	if err := json.Unmarshal([]byte(lines[1]), &rec); err != nil {
		t.Fatalf("progress 第二条不是 JSON：%v · %q", err, lines[1])
	}
	return rc, rec, errb
}

func gwStr(rec map[string]json.RawMessage, k string) string {
	if rec == nil {
		return ""
	}
	var s string
	if err := json.Unmarshal(rec[k], &s); err != nil {
		return ""
	}
	return s
}

// gwRaw —— 原文 JSON（布尔格用它：`false` 解不进 string）。
func gwRaw(rec map[string]json.RawMessage, k string) string {
	if rec == nil {
		return ""
	}
	return strings.TrimSpace(string(rec[k]))
}

// ── ① 字段面：`alive_state` 恒在三态 ＋ `gate progress` 判不出档退 8 ────────────────────────

func TestGateProgressAliveStateThreeWay(t *testing.T) {
	green := [][5]string{{"PASS", "a", "0", "1s", ""}}

	// N2（dead）：仍退 0，alive_state=dead，alive=false、finished=true —— 老键语义零改动。
	fx := gwFixtureN2(t, green)
	rc, rec, errb := gwProgress(t, fx)
	if rc != 0 {
		t.Fatalf("N2（真收工）⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if got := gwStr(rec, "alive_state"); got != "dead" {
		t.Errorf("N2 alive_state = %q（要 dead）：%v", got, rec)
	}
	if got := gwRaw(rec, "alive"); got != "false" {
		t.Errorf("N2 alive = %q（要 false · 老键语义不许变）：%v", got, rec)
	}
	if got := gwRaw(rec, "finished"); got != "true" {
		t.Errorf("N2 finished = %q（要 true）：%v", got, rec)
	}

	// N4b / N5 / N6（unknown）：**退 8**（与 legend「8=判不出」与 `gate ps` unknown 档对齐）。
	for _, c := range []struct {
		name string
		mk   func(*testing.T, [][5]string) *gwFx
	}{
		{"N4b 锁件pid已死", gwFixtureN4b},
		{"N5 疑PID重用", gwFixtureN5},
		{"N6 锁件读不到", gwFixtureN6},
	} {
		fx := c.mk(t, green)
		rc, rec, errb := gwProgress(t, fx)
		if rc != 8 {
			t.Errorf("%s：判不出档 `gate progress` 必须退 8（✗ 退 0 —— 只看 rc 的脚本会读成健康），得到 %d · stderr=%s",
				c.name, rc, errb)
		}
		if got := gwStr(rec, "alive_state"); got != "unknown" {
			t.Errorf("%s：alive_state = %q（要 unknown）：%v", c.name, got, rec)
		}
		// 老键语义零改动：unknown 时 `alive` 仍**省键**、`alive_known:false` 照旧合成。
		if _, ok := rec["alive"]; ok {
			t.Errorf("%s：判不出档不许出 `alive`（老键语义：未知省键）：%v", c.name, rec)
		}
		if got := gwRaw(rec, "alive_known"); got != "false" {
			t.Errorf("%s：通用未知标记 alive_known 要仍为 false：%v", c.name, rec)
		}
		if got := gwRaw(rec, "finished"); got != "false" {
			t.Errorf("%s：判不出 ≠ 已收工（finished 要 false）：%v", c.name, rec)
		}
		// 三态恒在：**绝不**退化成 `alive_state_known:false`（那是省略键的产物）。
		if _, ok := rec["alive_state_known"]; ok {
			t.Errorf("%s：alive_state 必须恒在（不许出 alive_state_known）：%v", c.name, rec)
		}
	}

	// 读不到那一趟也是 unknown（✗ 省略键）——恒在三态在「空趟」这一档同样成立。
	rc, out, _ := runZergRepo(t, fx.repo, "gate", "progress", "--dir", "/nonexistent-zerg-zz", "--json", "alive_state")
	if rc != 8 {
		t.Errorf("读不到的趟 ⇒ 退 8，得到 %d", rc)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) < 2 || !strings.Contains(lines[1], `"alive_state":"unknown"`) {
		t.Errorf("读不到的趟也要出恒在三态 `alive_state:unknown`（✗ 省略成 alive_state_known:false）：%q", out)
	}
}

// ── ② `gate wait`：unknown ⇒ **等满 timeout** 才退，且退 8（不是 0.1s break）────────────────

func TestGateWaitUnknownKeepsWaitingUntilTimeout(t *testing.T) {
	// 带一条 FAIL：修前 `--exit-status` 会把它透成 1（假红）——本用例断言**不许**出现 1。
	rows := [][5]string{{"PASS", "a", "0", "1s", ""}, {"FAIL", "b", "1", "2s", ""}}

	// N4b：`--timeout 3` 必须**等满 3s**（修前 0.1s 就 break 成「收工」）· rc=8。
	fx := gwFixtureN4b(t, rows)
	start := time.Now()
	rc, _, errb := runZergRepo(t, fx.repo, "gate", "wait", "--dir", fx.dir, "--timeout", "3", "--interval", "1")
	spent := time.Since(start)
	if rc != 8 {
		t.Errorf("N4b：判不出 ⇒ `gate wait` 退 8，得到 %d · stderr=%s", rc, errb)
	}
	if spent < 2800*time.Millisecond {
		t.Errorf("N4b：判不出**不许当收工 break** —— 必须等满 timeout(3s)，实际只等了 %v（修前 0.1s 的病）", spent)
	}
	if !strings.Contains(errb, "判不出") {
		t.Errorf("N4b：人面要明说「判不出」并给出成因，stderr=%q", errb)
	}

	// `--exit-status` 在 unknown 结束 ⇒ **8**（✗ 假红 1）。
	rc2, _, errb2 := runZergRepo(t, fx.repo, "gate", "wait", "--dir", fx.dir, "--timeout", "2", "--interval", "1", "--exit-status")
	if rc2 == 1 {
		t.Errorf("N4b：`--exit-status` 在判不出档**不许退 1（假红）**（修前的病），stderr=%s", errb2)
	}
	if rc2 != 8 {
		t.Errorf("N4b：`--exit-status` 在判不出档 ⇒ 退 8，得到 %d", rc2)
	}

	// N5 / N6 同档同号（N6 与 `gate ps` 的 unknown 档对齐）。
	for _, c := range []struct {
		name string
		mk   func(*testing.T, [][5]string) *gwFx
	}{
		{"N5 疑PID重用", gwFixtureN5},
		{"N6 锁件读不到", gwFixtureN6},
	} {
		fx := c.mk(t, rows)
		rc, _, errb := runZergRepo(t, fx.repo, "gate", "wait", "--dir", fx.dir, "--timeout", "1", "--interval", "1")
		if rc != 8 {
			t.Errorf("%s：判不出 ⇒ `gate wait` 退 8，得到 %d · stderr=%s", c.name, rc, errb)
		}
	}
}

// ── ③ `gate wait`：dead ⇒ 0.1s 内 break、rc=0（正向对照：修不能把真收工也拖成等满）─────────

func TestGateWaitDeadBreaksFast(t *testing.T) {
	green := [][5]string{{"PASS", "a", "0", "1s", ""}}
	fx := gwFixtureN2(t, green)
	start := time.Now()
	rc, _, errb := runZergRepo(t, fx.repo, "gate", "wait", "--dir", fx.dir, "--timeout", "5", "--interval", "1")
	spent := time.Since(start)
	if rc != 0 {
		t.Fatalf("N2 真收工 ⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if spent >= 2*time.Second {
		t.Errorf("N2 真收工必须**立即 break**（≤2s），实际等了 %v", spent)
	}
	// dead + 全绿 + `--exit-status` ⇒ 0；dead + 有红 ⇒ 1（这是**真红**，与 unknown 的假红分开）。
	rc2, _, _ := runZergRepo(t, fx.repo, "gate", "wait", "--dir", fx.dir, "--timeout", "5", "--exit-status")
	if rc2 != 0 {
		t.Errorf("N2 全绿 ＋ `--exit-status` ⇒ 退 0，得到 %d", rc2)
	}
	fxRed := gwFixtureN2(t, [][5]string{{"PASS", "a", "0", "1s", ""}, {"FAIL", "b", "1", "2s", ""}})
	rc3, _, _ := runZergRepo(t, fxRed.repo, "gate", "wait", "--dir", fxRed.dir, "--timeout", "5", "--exit-status")
	if rc3 != 1 {
		t.Errorf("N2 有红 ＋ `--exit-status` ⇒ 透成 1（真红），得到 %d", rc3)
	}
}

// ── ④ 在跑档：等满 timeout ⇒ 11（不判死），`--exit-status` 不改变这一档 ─────────────────────

func TestGateWaitAliveTimesOutEleven(t *testing.T) {
	green := [][5]string{{"PASS", "a", "0", "1s", ""}}
	fx := gwNewFixture(t, green)
	gpStartFakeGate(t, fx.repo, fx.dir) // 真活门进程（cmd 含 --outdir <dir> ⇒ progress 认它属这一趟）

	rc, _, errb := runZergRepo(t, fx.repo, "gate", "wait", "--dir", fx.dir, "--timeout", "1", "--interval", "1")
	if rc != 11 {
		t.Fatalf("在跑档等满 timeout ⇒ 退 11（exitTimeout），得到 %d · stderr=%s", rc, errb)
	}
	// ★ 这一档的「等超时」由**共用 `--timeout` 的墙钟守卫**先到（`wallclock.go:33`），它到点就返 11
	//   并印「墙钟到点」—— 故不断言 stdout 的人面（那条由 `gate progress` 自己的快照覆盖）。
	if !strings.Contains(errb, "11") {
		t.Errorf("在跑档超时要明写退码 11（等不起 ≠ 等到坏结果）：%q", errb)
	}
	rc2, _, _ := runZergRepo(t, fx.repo, "gate", "wait", "--dir", fx.dir, "--timeout", "1", "--exit-status")
	if rc2 != 11 {
		t.Errorf("在跑档 ＋ `--exit-status` 仍退 11（这一档没有「收工码」可透），得到 %d", rc2)
	}
}
