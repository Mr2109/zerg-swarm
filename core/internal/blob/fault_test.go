package blob

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ─────────────── 故障注入（kill -9 / 半成品 / 换根窗口）───────────────
//
// 纪律：注入必须**看见窗口**才算数。每条都记「命中了哪种崩溃面」——
// 全是「跑完了才被杀」的注入等于没注入，判据要照实说。

// TestHelperProc —— 子进程入口（`-test.run=TestHelperProc`）。
func TestHelperProc(t *testing.T) {
	mode := os.Getenv("BLOB_HELPER")
	if mode == "" {
		t.Skip("helper 子进程专用")
	}
	switch mode {
	case "farm":
		s, err := Open(os.Getenv("BLOB_ROOT"))
		if err != nil {
			t.Fatal(err)
		}
		f, err := NewFarm(os.Getenv("BLOB_DATA"), s)
		if err != nil {
			t.Fatal(err)
		}
		if os.Getenv("BLOB_SLOW_LINK") != "" {
			f.testHook = func(stage string) {
				if stage == "linking" {
					time.Sleep(300 * time.Microsecond) // 把建视图窗口拉长到几十 ms，注入才落得进去
				}
			}
		}
		if os.Getenv("BLOB_SLOW_SWAP") != "" {
			prev := f.testHook
			f.testHook = func(stage string) {
				if prev != nil {
					prev(stage)
				}
				if stage == "old-retired" {
					time.Sleep(30 * time.Second) // 父进程在这段里 kill：制造「没有 view」
				}
			}
		}
		b, _ := os.ReadFile(os.Getenv("BLOB_SHAS"))
		var shas []string
		for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if ln != "" {
				shas = append(shas, ln)
			}
		}
		if _, err := f.BuildView(os.Getenv("BLOB_NS"), shas); err != nil {
			t.Fatal(err)
		}
	case "bus":
		s, err := Open(os.Getenv("BLOB_ROOT"))
		if err != nil {
			t.Fatal(err)
		}
		bus, err := OpenBus(s.Root)
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.PutBytes([]byte("bus-payload"))
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; ; i++ {
			rec := BusRecord{SHA: r.SHA, Meta: map[string]string{"p": strings.Repeat("x", 3700), "i": strconv.Itoa(i)}}
			if _, err := bus.Publish("app", "hot", rec); err != nil {
				fmt.Fprintln(os.Stderr, "publish:", err)
				os.Exit(3)
			}
		}
	case "gc-intent", "gc-moved":
		s, err := Open(os.Getenv("BLOB_ROOT"))
		if err != nil {
			t.Fatal(err)
		}
		g := DefaultGC(s)
		stage := "intent-written"
		if mode == "gc-moved" {
			stage = "moved"
		}
		g.testHook = func(st string) {
			if st == stage {
				time.Sleep(30 * time.Second) // 父进程在这段里 kill
			}
		}
		if _, err := g.Sweep(); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("未知 helper 模式 %q", mode)
	}
}

func spawnHelper(t *testing.T, env map[string]string) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=TestHelperProc$", "-test.timeout=120s")
	cmd.Env = append(os.Environ(), "BLOB_HELPER="+env["BLOB_HELPER"])
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd
}

func killAfter(t *testing.T, cmd *exec.Cmd, d time.Duration) (signaled bool) {
	t.Helper()
	time.Sleep(d)
	_ = cmd.Process.Kill()
	err := cmd.Wait()
	if ee, ok := err.(*exec.ExitError); ok {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
			return ws.Signaled()
		}
	}
	return false
}

// 注入 ①：建视图途中 kill -9（600 条硬链之间）。判据：
//   - live 存在的每次都必须**完整**（没有半套被当成可见面）；
//   - Recover 之后必须有一套完整视图，件数 = 600；
//   - CAS 对象零损坏（抽样验内容 hash）。
func TestKill9FarmBuild(t *testing.T) {
	delays := []time.Duration{5 * time.Millisecond, 10 * time.Millisecond, 15 * time.Millisecond,
		20 * time.Millisecond, 30 * time.Millisecond, 40 * time.Millisecond}
	var hitWindow, completed, recovered int
	for i, d := range delays {
		dir := t.TempDir()
		s, err := Open(filepath.Join(dir, "cas"))
		if err != nil {
			t.Fatal(err)
		}
		shas := seed(t, s, 200)
		data := filepath.Join(dir, "data")
		// 先有一代旧视图：崩溃只可能落在「重建」的窗口里（首次建视图没有旧套可退，
		// 那不是崩溃面，是「本来就没有」）。
		preFarm, err := NewFarm(data, s)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := preFarm.BuildView("app", shas[:100]); err != nil {
			t.Fatal(err)
		}
		shaFile := filepath.Join(dir, "shas.txt")
		os.WriteFile(shaFile, []byte(strings.Join(shas, "\n")), 0o644)

		cmd := spawnHelper(t, map[string]string{
			"BLOB_HELPER": "farm", "BLOB_ROOT": s.Root, "BLOB_DATA": data,
			"BLOB_NS": "app", "BLOB_SHAS": shaFile, "BLOB_SLOW_LINK": "1",
		})
		killed := killAfter(t, cmd, d)

		f, err := NewFarm(data, s)
		if err != nil {
			t.Fatal(err)
		}
		live := f.ViewPath("app")
		pre := "absent"
		preCount := 0
		if _, err := os.Lstat(live); err == nil {
			if !viewComplete(live) {
				t.Fatalf("run %d：崩溃后 live 存在但不是完整套（半套可见）", i)
			}
			pre = "complete"
			if m, err := f.ReadViewManifest("app"); err == nil {
				preCount = m.Count
			}
			if preCount == 200 {
				completed++ // 新套已经换根完成：这次注入落在「跑完」之后
			} else {
				hitWindow++ // live 还是旧套（100）⇒ 崩在建视图或换根窗口里
			}
		} else {
			hitWindow++ // live 缺失 ⇒ 崩在两次 rename 之间
		}
		what, err := f.Recover("app")
		if err != nil {
			t.Fatalf("run %d：Recover 失败：%v", i, err)
		}
		if !viewComplete(live) {
			t.Fatalf("run %d：Recover 后视图不完整（%s）", i, what)
		}
		m, _ := f.ReadViewManifest("app")
		// 崩在建视图/换根的任一窗口里：旧套（300）或新套（600）都合法，**半套不合法**。
		if m.Count != 100 && m.Count != 200 {
			t.Fatalf("run %d：Recover 后件数 %d（只允许 100=旧套 / 200=新套）", i, m.Count)
		}
		if what != "live" {
			recovered++
		}
		// 抽样验内容：前 10 件的视图字节必须与 CAS 同 inode（同卷 ⇒ 硬链）。
		for _, sha := range shas[:10] {
			a, _ := s.Stat(sha)
			if !a.Present || a.Nlink < 2 {
				t.Fatalf("run %d：崩溃后 CAS 件 %s 缺失或没链上（nlink=%d）", i, sha[:8], a.Nlink)
			}
		}
		t.Logf("run %d delay=%s killed=%v pre=%s(preCount=%d) recover=%s", i, d, killed, pre, preCount, what)
	}
	t.Logf("汇总：窗口命中 %d/%d · 跑完才杀 %d · Recover 扶正 %d", hitWindow, len(delays), completed, recovered)
	if hitWindow == 0 {
		t.Fatalf("%d 次注入没有一次落在建视图窗口里 ⇒ 这组注入不算证据（调小 delay 或加件数）", len(delays))
	}
}

// 注入 ②：总线追加途中 kill -9。判据：
//   - 读出的记录 seq 从 1 连续、每条都能解（残尾只可能出现在尾部）；
//   - 下一个写者能续上 seq 且把残尾修掉；
//   - 记下「自然撕裂」次数（若为 0，说明 4 KiB 单写在 APFS 上没被撕开 —— 这是读数，不是假设）。
func TestKill9BusAppend(t *testing.T) {
	delays := []time.Duration{5 * time.Millisecond, 20 * time.Millisecond, 60 * time.Millisecond,
		120 * time.Millisecond, 220 * time.Millisecond, 400 * time.Millisecond}
	torn := 0
	for i, d := range delays {
		dir := t.TempDir()
		s, _ := Open(filepath.Join(dir, "cas"))
		victim, err := s.PutBytes([]byte("bus-payload"))
		if err != nil {
			t.Fatal(err)
		}
		cmd := spawnHelper(t, map[string]string{"BLOB_HELPER": "bus", "BLOB_ROOT": s.Root})
		killed := killAfter(t, cmd, d)
		bus, _ := OpenBus(s.Root)
		recs, st, err := bus.Read("app", "hot")
		if err != nil {
			t.Fatal(err)
		}
		if st.Torn {
			torn++
		}
		for j, r := range recs {
			if r.Seq != uint64(j+1) {
				t.Fatalf("run %d：第 %d 条 seq=%d（要 %d）—— 残尾之后不该有记录", i, j, r.Seq, j+1)
			}
			if r.SHA == "" {
				t.Fatalf("run %d：第 %d 条没有 sha", i, j)
			}
		}
		want := uint64(len(recs) + 1)
		seq, err := bus.Publish("app", "hot", BusRecord{SHA: victim.SHA})
		if err != nil {
			t.Fatalf("run %d：续写失败：%v", i, err)
		}
		if seq != want {
			t.Fatalf("run %d：续写 seq=%d（要 %d）", i, seq, want)
		}
		recs2, st2, _ := bus.Read("app", "hot")
		if st2.Torn {
			t.Fatalf("run %d：续写后仍有残尾", i)
		}
		if len(recs2) != len(recs)+1 {
			t.Fatalf("run %d：续写后 %d 条（要 %d）", i, len(recs2), len(recs)+1)
		}
		t.Logf("run %d delay=%s killed=%v records=%d torn=%v", i, d, killed, len(recs), st.Torn)
	}
	t.Logf("汇总：%d 次注入 · 自然残尾 %d 次（4 KiB 单写）", len(delays), torn)
}

// 注入 ③：GC 在「意图账已写、rename 未发生」之间被 kill。
// 判据：对象仍在 CAS；账被下一次 Sweep 撤销；**零丢件**。
func TestKill9GCIntentWindow(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(filepath.Join(dir, "cas"))
	c := &fakeClock{t: time.Now().Add(-2 * time.Hour)}
	g := newGC(t, s, c)
	r, _ := s.PutBytes([]byte("gc-intent-victim"))
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(mustPath(t, s, r.SHA), old, old)
	if err := g.Candidate(r.SHA); err != nil {
		t.Fatal(err)
	}
	cmd := spawnHelper(t, map[string]string{"BLOB_HELPER": "gc-intent", "BLOB_ROOT": s.Root})
	if !killAfter(t, cmd, 800*time.Millisecond) {
		t.Fatal("子进程没被杀掉（注入无效）")
	}
	// 崩溃现场：对象必须还在，且不允许出现「对象没了也没 trash」。
	if st, _ := s.Stat(r.SHA); !st.Present {
		t.Fatal("intent 窗口崩溃后对象丢了")
	}
	g2 := DefaultGC(s)
	// 收尾的判据不是「一定留下」，而是「**一定不丢**」：留在 CAS 或进 trash 都对，
	// 两边都没有才是丢件。下一轮 Sweep 合法地可以把它重新删掉。
	if _, err := g2.Sweep(); err != nil {
		t.Fatal(err)
	}
	objThere := false
	if st, _ := s.Stat(r.SHA); st.Present {
		objThere = true
	}
	_, trashErr := os.Stat(filepath.Join(s.Root, "trash", r.SHA))
	if !objThere && trashErr != nil {
		t.Fatal("intent 窗口崩溃 + 收尾后对象既不在 CAS 也不在 trash ⇒ 丢件")
	}
	if _, err := s.Open(r.SHA); err != nil {
		t.Fatalf("收尾后应能取回（CAS 或 trash）：%v", err)
	}
}

// 注入 ④：GC 在「已 rename 进 trash、账还没更新成 trashed」之间被 kill。
// 判据：对象不在 CAS，但**在 trash**；下一次 Sweep 收尾为 trashed；Open 能救回（零丢件）。
func TestKill9GCMovedWindow(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(filepath.Join(dir, "cas"))
	c := &fakeClock{t: time.Now().Add(-2 * time.Hour)}
	g := newGC(t, s, c)
	r, _ := s.PutBytes([]byte("gc-moved-victim"))
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(mustPath(t, s, r.SHA), old, old)
	if err := g.Candidate(r.SHA); err != nil {
		t.Fatal(err)
	}
	cmd := spawnHelper(t, map[string]string{"BLOB_HELPER": "gc-moved", "BLOB_ROOT": s.Root})
	if !killAfter(t, cmd, 800*time.Millisecond) {
		t.Fatal("子进程没被杀掉（注入无效）")
	}
	if st, _ := s.Stat(r.SHA); st.Present {
		t.Fatal("夹具没造出「已移出 CAS」")
	}
	if _, err := os.Stat(filepath.Join(s.Root, "trash", r.SHA)); err != nil {
		t.Fatal("崩溃后 trash 里没有对象 ⇒ 真丢件")
	}
	g2 := DefaultGC(s)
	if _, err := g2.Sweep(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(s.Root, "trash", r.SHA+".json"))
	var m trashMeta
	json.Unmarshal(b, &m)
	if m.State != "trashed" {
		t.Fatalf("收尾后账 state=%q（要 trashed）", m.State)
	}
	if _, err := s.Open(r.SHA); err != nil {
		t.Fatalf("trash 里的件应能救回：%v", err)
	}
	if st, _ := s.Stat(r.SHA); !st.Present {
		t.Fatal("救回失败")
	}
}

// 换根窗口长度（p50）：任务单说实测 5.2 ms —— 这里给本实现的读数。
func TestSwapWindowTiming(t *testing.T) {
	s := newStore(t)
	f, _ := NewFarm(t.TempDir(), s)
	shas := seed(t, s, 100)
	var xs []float64
	for i := 0; i < 21; i++ {
		res, err := f.BuildView("app", shas)
		if err != nil {
			t.Fatal(err)
		}
		xs = append(xs, res.SwapMS)
	}
	for i := 0; i < len(xs); i++ {
		for j := i + 1; j < len(xs); j++ {
			if xs[j] < xs[i] {
				xs[i], xs[j] = xs[j], xs[i]
			}
		}
	}
	t.Logf("换根窗口 p50=%.3f ms · min=%.3f · max=%.3f（n=21 · 100 件）", xs[len(xs)/2], xs[0], xs[len(xs)-1])
}

// 注入 ⑤：换根两步之间 kill（live 已退成 retired、gen 还没扶正）。
// 判据：崩溃现场「没有 view」是允许的（集级不原子），但 Recover **必须**扶正一套完整视图，
// 且件数只能是旧套或新套 —— 一条半套都不许被当成可见面。
func TestKill9SwapWindow(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(filepath.Join(dir, "cas"))
	shas := seed(t, s, 60)
	data := filepath.Join(dir, "data")
	f, _ := NewFarm(data, s)
	if _, err := f.BuildView("app", shas[:30]); err != nil {
		t.Fatal(err)
	}
	shaFile := filepath.Join(dir, "shas.txt")
	os.WriteFile(shaFile, []byte(strings.Join(shas, "\n")), 0o644)
	cmd := spawnHelper(t, map[string]string{
		"BLOB_HELPER": "farm", "BLOB_ROOT": s.Root, "BLOB_DATA": data,
		"BLOB_NS": "app", "BLOB_SHAS": shaFile, "BLOB_SLOW_SWAP": "1",
	})
	if !killAfter(t, cmd, 1200*time.Millisecond) {
		t.Fatal("子进程没被杀掉（注入无效）")
	}
	if _, err := os.Lstat(f.ViewPath("app")); !os.IsNotExist(err) {
		t.Fatal("夹具没造出「live 缺失」窗口（子进程可能还没走到换根）")
	}
	what, err := f.Recover("app")
	if err != nil {
		t.Fatal(err)
	}
	if !viewComplete(f.ViewPath("app")) {
		t.Fatalf("Recover 后没有完整视图（%s）", what)
	}
	m, _ := f.ReadViewManifest("app")
	if m.Count != 30 && m.Count != 60 {
		t.Fatalf("扶正后件数 %d（只允许 30=旧套 / 60=新套）", m.Count)
	}
	t.Logf("换根窗口 kill：recover=%s count=%d", what, m.Count)
}
