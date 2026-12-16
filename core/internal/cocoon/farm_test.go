package cocoon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ── 夹具 ──────────────────────────────────────────────────────────────

func farmWriteFile(t *testing.T, p, body string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatalf("建目录 %s：%v", filepath.Dir(p), err)
	}
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatalf("写 %s：%v", p, err)
	}
	// WriteFile 的 mode 受 umask 影响；这里显式钉住，判据才不随环境漂。
	if err := os.Chmod(p, mode); err != nil {
		t.Fatalf("chmod %s：%v", p, err)
	}
	return p
}

func farmSHA(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读 %s：%v", p, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func farmFakeInst(t *testing.T) (*FakeBackend, Instance) {
	t.Helper()
	be := NewFakeBackend()
	inst, err := be.Provision(context.Background(), &Spec{})
	if err != nil {
		t.Fatalf("Provision：%v", err)
	}
	inst.Root = t.TempDir() // 假后端不落盘；农场要一个茧根
	return be, inst
}

// farmMounts — 造 N 条 /data 下的只读依赖，每条是一个含两件的小视图目录。
func farmMounts(t *testing.T, n int) []OrchestrateMount {
	t.Helper()
	base := t.TempDir()
	out := make([]OrchestrateMount, 0, n)
	for i := 0; i < n; i++ {
		dir := filepath.Join(base, fmt.Sprintf("view%d", i))
		farmWriteFile(t, filepath.Join(dir, "a.txt"), fmt.Sprintf("dep-%d-a", i), 0o444)
		farmWriteFile(t, filepath.Join(dir, "b.txt"), fmt.Sprintf("dep-%d-b", i), 0o444)
		out = append(out, OrchestrateMount{
			Host:  dir,
			Inner: fmt.Sprintf("/data/ns%d", i),
			RO:    true,
		})
	}
	return out
}

// ── 计划面 ────────────────────────────────────────────────────────────

func TestPlanFarmSkipsWhenNotWorthIt(t *testing.T) {
	one := []OrchestrateMount{{Host: "/v/a", Inner: "/data/a", RO: true}}
	two := []OrchestrateMount{
		{Host: "/v/a", Inner: "/data/a", RO: true},
		{Host: "/v/b", Inner: "/data/b", RO: true},
	}
	cases := []struct {
		name   string
		mounts []OrchestrateMount
		want   string // Skip 必须含这段
	}{
		{"没有数据面", []OrchestrateMount{{Host: "/s", Inner: StubInnerPath, RO: true}}, "没有 /data 下的依赖"},
		{"只有一条", one, "<2"},
		{"有可写", []OrchestrateMount{
			{Host: "/v/a", Inner: "/data/a", RO: true},
			{Host: "/v/b", Inner: "/data/b", RO: false},
		}, "可写挂载"},
		{"落点重复", []OrchestrateMount{
			{Host: "/v/a", Inner: "/data/a", RO: true},
			{Host: "/v/b", Inner: "/data/a", RO: true},
		}, "重复"},
		{"落点嵌套", []OrchestrateMount{
			{Host: "/v/a", Inner: "/data/a", RO: true},
			{Host: "/v/b", Inner: "/data/a/b", RO: true},
		}, "嵌套"},
		{"整根", []OrchestrateMount{
			{Host: "/v/a", Inner: "/data", RO: true},
			{Host: "/v/b", Inner: "/data/b", RO: true},
		}, "就是 /data 本身"},
		{"上跳", []OrchestrateMount{
			{Host: "/v/a", Inner: "/data/../etc", RO: true},
			{Host: "/v/b", Inner: "/data/b", RO: true},
		}, "不在 /data/ 之下"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := PlanFarm(c.mounts)
			if len(g.Mounts) != 0 {
				t.Fatalf("不该有农场，得 %d 条", len(g.Mounts))
			}
			if !strings.Contains(g.Skip, c.want) {
				t.Fatalf("Skip 应含 %q，得 %q", c.want, g.Skip)
			}
			if len(g.Rest) != len(c.mounts) {
				t.Fatalf("退回表应含全部 %d 条，得 %d", len(c.mounts), len(g.Rest))
			}
		})
	}
	// 正控：两条干净的数据面 + 一条非数据面 ⇒ 2 进农场、1 留 Rest。
	g := PlanFarm(append(append([]OrchestrateMount{}, two...),
		OrchestrateMount{Host: "/s", Inner: StubInnerPath, RO: true}))
	if len(g.Mounts) != 2 || len(g.Rest) != 1 || g.Skip != "" {
		t.Fatalf("正控：want 2 农场 + 1 Rest，得 %d/%d skip=%q", len(g.Mounts), len(g.Rest), g.Skip)
	}
}

// ── 建农场 ────────────────────────────────────────────────────────────

func TestBuildFarmHardlinksPreservePaths(t *testing.T) {
	base := t.TempDir()
	depDir := filepath.Join(base, "view")
	f1 := farmWriteFile(t, filepath.Join(depDir, "one.txt"), "ONE", 0o444)
	f2 := farmWriteFile(t, filepath.Join(depDir, "sub", "two.txt"), "TWO", 0o444)
	single := farmWriteFile(t, filepath.Join(base, "single.bin"), "SINGLE", 0o444)

	dst := filepath.Join(base, "root", FarmDirName)
	var logs []string
	rep, err := BuildFarm(dst, []OrchestrateMount{
		{Host: depDir, Inner: "/data/app", RO: true},
		{Host: single, Inner: "/data/app/two.bin", RO: true}, // 同一 ns 下的第二件
	}, func(l string) { logs = append(logs, l) })
	if err != nil {
		t.Fatalf("BuildFarm：%v", err)
	}
	if rep.Mounts != 1 {
		t.Fatalf("农场挂载次数必须为 1，得 %d", rep.Mounts)
	}
	if rep.Linked != 3 || rep.Copied != 0 || rep.Entries != 3 {
		t.Fatalf("want 3 硬链 / 0 复制，得 linked=%d copied=%d entries=%d（日志 %v）",
			rep.Linked, rep.Copied, rep.Entries, logs)
	}

	// ① 路径不变：茧内 /data/app/one.txt ⇒ 农场 <dst>/app/one.txt
	pairs := map[string]string{
		filepath.Join(dst, "app", "one.txt"):        f1,
		filepath.Join(dst, "app", "sub", "two.txt"): f2,
		filepath.Join(dst, "app", "two.bin"):        single,
	}
	for got, src := range pairs {
		gi, err := os.Stat(got)
		if err != nil {
			t.Fatalf("农场缺件 %s：%v", got, err)
		}
		si, err := os.Stat(src)
		if err != nil {
			t.Fatalf("源缺件 %s：%v", src, err)
		}
		if !os.SameFile(gi, si) {
			t.Fatalf("%s 不是 %s 的硬链（不是同一 inode）", got, src)
		}
		if gi.Mode().Perm()&0o222 != 0 {
			t.Fatalf("农场件 %s 带写位 %04o（只读承诺破了）", got, gi.Mode().Perm())
		}
	}
	// ② 建农场必须是零降级（有降级就会进 Fallbacks，日志在 placeFile 里出）。
	if len(logs) != 0 || len(rep.Fallbacks) != 0 {
		t.Fatalf("干净依赖不该有降级日志：logs=%v fallbacks=%+v", logs, rep.Fallbacks)
	}
}

func TestBuildFarmWritableSourceCopies(t *testing.T) {
	base := t.TempDir()
	src := farmWriteFile(t, filepath.Join(base, "w.txt"), "W", 0o644) // 带写位
	dst := filepath.Join(base, "farm")

	var logs []string
	rep, err := BuildFarm(dst, []OrchestrateMount{{Host: src, Inner: "/data/ns/w.txt", RO: true}},
		func(l string) { logs = append(logs, l) })
	if err != nil {
		t.Fatalf("BuildFarm：%v", err)
	}
	if rep.Linked != 0 || rep.Copied != 1 {
		t.Fatalf("源带写位必须走复制：linked=%d copied=%d", rep.Linked, rep.Copied)
	}
	if len(rep.Fallbacks) != 1 || rep.Fallbacks[0].Kind != FarmFallbackWritableSrc {
		t.Fatalf("降级记录不对：%+v", rep.Fallbacks)
	}
	got := filepath.Join(dst, "ns", "w.txt")
	gi, _ := os.Stat(got)
	si, _ := os.Stat(src)
	if gi == nil || os.SameFile(gi, si) {
		t.Fatalf("带写位的源不该与农场件同 inode")
	}
	if gi.Mode().Perm() != 0o444 {
		t.Fatalf("复制件必须 0444，得 %04o", gi.Mode().Perm())
	}
	if joined := strings.Join(logs, "\n"); !strings.Contains(joined, FarmFallbackWritableSrc) {
		t.Fatalf("降级必须打日志（%s），得：%v", FarmFallbackWritableSrc, logs)
	}
}

func TestBuildFarmCrossDeviceFallbackInjected(t *testing.T) {
	base := t.TempDir()
	src := farmWriteFile(t, filepath.Join(base, "x.txt"), "XDEV", 0o444)
	dst := filepath.Join(base, "farm")

	old := farmLink
	farmLink = func(string, string) error {
		return &os.LinkError{Op: "link", Old: src, New: filepath.Join(dst, "ns", "x.txt"), Err: syscall.EXDEV}
	}
	defer func() { farmLink = old }()

	var logs []string
	rep, err := BuildFarm(dst, []OrchestrateMount{{Host: src, Inner: "/data/ns/x.txt", RO: true}},
		func(l string) { logs = append(logs, l) })
	if err != nil {
		t.Fatalf("EXDEV 必须回退复制而不是报错：%v", err)
	}
	if rep.Copied != 1 || rep.Linked != 0 || len(rep.Fallbacks) != 1 ||
		rep.Fallbacks[0].Kind != FarmFallbackCrossDevice {
		t.Fatalf("EXDEV 记账不对：%+v", rep)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "ns", "x.txt")); string(b) != "XDEV" {
		t.Fatalf("回退复制的内容不对：%q", b)
	}
	if !strings.Contains(strings.Join(logs, "\n"), FarmFallbackCrossDevice) {
		t.Fatalf("EXDEV 降级必须打日志，得：%v", logs)
	}
}

// TestBuildFarmCrossDeviceReal —— 真跨设备（源在另一卷）。
//
// 需要一枚**与 TMPDIR 不同卷**的目录：ZERG_FARM_XDEV_DIR=<另一卷上的可写目录>。
// 未设 ⇒ skip（不伪造跨设备读数）。
func TestBuildFarmCrossDeviceReal(t *testing.T) {
	other := os.Getenv("ZERG_FARM_XDEV_DIR")
	if strings.TrimSpace(other) == "" {
		t.Skip("未设 ZERG_FARM_XDEV_DIR（另一卷上的可写目录）⇒ 跳过真跨设备用例")
	}
	dir, err := os.MkdirTemp(other, "xdev-")
	if err != nil {
		t.Fatalf("在 %s 建临时目录：%v", other, err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	const n = 5
	mounts := make([]OrchestrateMount, 0, n)
	for i := 0; i < n; i++ {
		d := filepath.Join(dir, fmt.Sprintf("dep%d", i))
		farmWriteFile(t, filepath.Join(d, "a.bin"), strings.Repeat("z", 8*1024), 0o444)
		farmWriteFile(t, filepath.Join(d, "b.bin"), strings.Repeat("y", 8*1024), 0o444)
		mounts = append(mounts, OrchestrateMount{
			Host:  d,
			Inner: fmt.Sprintf("/data/ns%d", i),
			RO:    true,
		})
	}
	dst := filepath.Join(t.TempDir(), "farm") // 系统盘（与 other 不同卷）

	var logs []string
	rep, err := BuildFarm(dst, mounts, func(l string) { logs = append(logs, l) })
	if err != nil {
		t.Fatalf("真跨设备必须回退复制：%v（日志 %v）", err, logs)
	}
	if rep.Mounts != 1 || rep.Copied != 2*n || rep.Linked != 0 {
		t.Fatalf("真跨设备应 1 次挂载 / %d 条复制 / 0 硬链：%+v（日志 %v）", 2*n, rep, logs)
	}
	if len(rep.Fallbacks) != 2*n {
		t.Fatalf("每件都要有一条 cross_device 记录：%+v", rep.Fallbacks)
	}
	for _, fb := range rep.Fallbacks {
		if fb.Kind != FarmFallbackCrossDevice {
			t.Fatalf("降级类别应为 %s：%+v", FarmFallbackCrossDevice, fb)
		}
	}
	t.Logf("真跨设备回退：%s", rep.Summary())
	t.Logf("真跨设备回退日志：%v", logs)
}

// ── 只读性反控 ────────────────────────────────────────────────────────

func TestFarmFileWriteCannotTouchSource(t *testing.T) {
	base := t.TempDir()
	src := farmWriteFile(t, filepath.Join(base, "ro.txt"), "IMMUTABLE", 0o444)
	before := farmSHA(t, src)

	dst := filepath.Join(base, "farm")
	if _, err := BuildFarm(dst, []OrchestrateMount{{Host: src, Inner: "/data/ns/ro.txt", RO: true}}, nil); err != nil {
		t.Fatalf("BuildFarm：%v", err)
	}
	got := filepath.Join(dst, "ns", "ro.txt")

	// ① 直接写农场件必须失败（0444；同 uid 也拿不到写权限）。
	f, err := os.OpenFile(got, os.O_WRONLY|os.O_TRUNC, 0o644)
	if err == nil {
		f.Close()
		t.Fatalf("写农场件竟然成功了（只读承诺破了）")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatalf("期望 EACCES，得 %v", err)
	}

	// ② 源一字节未变。
	if after := farmSHA(t, src); after != before {
		t.Fatalf("源被改动了：%s → %s", before, after)
	}
}

// ── 编排面接线 ────────────────────────────────────────────────────────

func TestApplyMountsFarmsOnce(t *testing.T) {
	be, inst := farmFakeInst(t)
	mounts := farmMounts(t, 5)
	var logs []string
	if err := applyMounts(context.Background(), be, inst, mounts, func(l string) { logs = append(logs, l) }); err != nil {
		t.Fatalf("applyMounts：%v", err)
	}
	got := be.Mounts(inst)
	if len(got) != 1 {
		t.Fatalf("5 条依赖应只挂 1 次，得 %d 次：%+v", len(got), got)
	}
	if got[0].Inner != FarmInnerRoot || !got[0].RO {
		t.Fatalf("农场必须只读挂在 %s，得 %+v", FarmInnerRoot, got[0])
	}
	// 茧内路径不变：农场根下的结构与 /data 下逐段对齐。
	for i := 0; i < 5; i++ {
		p := filepath.Join(got[0].Host, fmt.Sprintf("ns%d", i), "a.txt")
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("农场缺 /data/ns%d/a.txt（%s）：%v", i, p, err)
		}
	}
	if !strings.Contains(strings.Join(logs, "\n"), "5 条依赖 ⇒ 1 次挂载") {
		t.Fatalf("日志缺折算读数：%v", logs)
	}
}

// failDataMount — 只让「农场那一次 /data」失败，用来验退回。
type failDataMount struct{ *FakeBackend }

func (b failDataMount) Mount(ctx context.Context, inst Instance, host, inner string, ro bool) error {
	if inner == FarmInnerRoot {
		return fmt.Errorf("模拟：一次挂载失败")
	}
	return b.FakeBackend.Mount(ctx, inst, host, inner, ro)
}

func TestApplyMountsFallsBackWhenFarmMountFails(t *testing.T) {
	base, inst := farmFakeInst(t)
	be := failDataMount{base}
	mounts := farmMounts(t, 3)
	var logs []string
	if err := applyMounts(context.Background(), be, inst, mounts,
		func(l string) { logs = append(logs, l) }); err != nil {
		t.Fatalf("农场挂不上应退回逐条挂，而不是整次失败：%v", err)
	}
	got := base.Mounts(inst)
	if len(got) != 3 {
		t.Fatalf("退回后应逐条挂 3 次，得 %d：%+v", len(got), got)
	}
	for _, m := range got {
		if m.Inner == FarmInnerRoot {
			t.Fatalf("失败的那次不该留在挂载表里：%+v", m)
		}
	}
	if !strings.Contains(strings.Join(logs, "\n"), "退回逐条挂载") {
		t.Fatalf("退回必须打日志：%v", logs)
	}
}

func TestApplyMountsRefusesRWDataMount(t *testing.T) {
	be, inst := farmFakeInst(t)
	dir := t.TempDir()
	mounts := []OrchestrateMount{
		{Host: farmWriteFile(t, filepath.Join(dir, "a"), "A", 0o444), Inner: "/data/a", RO: true},
		{Host: farmWriteFile(t, filepath.Join(dir, "b"), "B", 0o444), Inner: "/data/b", RO: false},
	}
	var logs []string
	if err := applyMounts(context.Background(), be, inst, mounts, func(l string) { logs = append(logs, l) }); err != nil {
		t.Fatalf("applyMounts：%v", err)
	}
	if got := be.Mounts(inst); len(got) != 2 {
		t.Fatalf("有可写数据面时不许农场：得 %d 次挂载", len(got))
	}
	if !strings.Contains(strings.Join(logs, "\n"), "跳过") {
		t.Fatalf("跳过农场必须打日志：%v", logs)
	}
}

func TestApplyMountsEmptyIsNoop(t *testing.T) {
	be, inst := farmFakeInst(t)
	if err := applyMounts(context.Background(), be, inst, nil, nil); err != nil {
		t.Fatalf("空表应 no-op：%v", err)
	}
	if got := be.Mounts(inst); len(got) != 0 {
		t.Fatalf("空表不该挂任何东西，得 %+v", got)
	}
}

// ── 读数（N=5 / N=20） ────────────────────────────────────────────────

// TestFarmReadings —— 三组对比读数：现实现（逐条 bind）· 农场 · 跨设备回退。
//
// 口径（✗ 混着报）：
//   - mounts = 后端 Mount 调用次数（确定性计数；nsjail 每条对应一次 bind(2)）；
//   - ms     = **Go 侧**耗时（建农场/登记挂载），不含内核 bind 与 nsjail 启动；
//     本机 macOS 无 bind mount，内核侧读不出来 —— 不拿它冒充。
func TestFarmReadings(t *testing.T) {
	for _, n := range []int{5, 20} {
		n := n
		t.Run(fmt.Sprintf("N=%d", n), func(t *testing.T) {
			mounts := farmMounts(t, n)

			// ① 现实现：逐条挂（农场的回退落点，也是今天的路径）。
			oldBe, oldInst := farmFakeInst(t)
			t0 := time.Now()
			if err := mountEach(context.Background(), oldBe, oldInst, mounts); err != nil {
				t.Fatalf("mountEach：%v", err)
			}
			oldMS := float64(time.Since(t0).Microseconds()) / 1000.0
			oldMounts := len(oldBe.Mounts(oldInst))

			// ② 农场：N 条硬链 + 1 次挂载。
			newBe, newInst := farmFakeInst(t)
			var logs []string
			t0 = time.Now()
			if err := applyMounts(context.Background(), newBe, newInst, mounts,
				func(l string) { logs = append(logs, l) }); err != nil {
				t.Fatalf("applyMounts：%v", err)
			}
			newMS := float64(time.Since(t0).Microseconds()) / 1000.0
			newMounts := len(newBe.Mounts(newInst))
			rep := farmReportFromLogs(logs)

			// ③ 跨设备回退：同一批依赖，硬链全 EXDEV ⇒ 全复制 + 1 次挂载。
			xBe, xInst := farmFakeInst(t)
			old := farmLink
			farmLink = func(src, dst string) error {
				return &os.LinkError{Op: "link", Old: src, New: dst, Err: syscall.EXDEV}
			}
			var xlogs []string
			t0 = time.Now()
			err := applyMounts(context.Background(), xBe, xInst, mounts,
				func(l string) { xlogs = append(xlogs, l) })
			farmLink = old
			if err != nil {
				t.Fatalf("跨设备回退：%v", err)
			}
			xMS := float64(time.Since(t0).Microseconds()) / 1000.0
			xMounts := len(xBe.Mounts(xInst))
			xrep := farmReportFromLogs(xlogs)

			t.Logf("N=%d | ① 逐条挂: mounts=%d go_ms=%.2f | ② 农场: mounts=%d go_ms=%.2f links=%d copies=%d | ③ 跨设备: mounts=%d go_ms=%.2f links=%d copies=%d bytes=%d",
				n, oldMounts, oldMS, newMounts, newMS, rep.Linked, rep.Copied,
				xMounts, xMS, xrep.Linked, xrep.Copied, xrep.Bytes)
			if oldMounts != n || newMounts != 1 || xMounts != 1 {
				t.Fatalf("挂载次数不符：old=%d new=%d xdev=%d", oldMounts, newMounts, xMounts)
			}
			if rep.Linked != 2*n || rep.Copied != 0 {
				t.Fatalf("农场应 %d 条硬链 0 复制，得 %+v", 2*n, rep)
			}
			if xrep.Copied != 2*n || xrep.Linked != 0 {
				t.Fatalf("跨设备应 %d 条复制 0 硬链，得 %+v", 2*n, xrep)
			}
		})
	}
}

// farmReportFromLogs —— 从日志摘要里取回读数（不给生产代码加"给测试用的返回值"）。
// 摘要形如：…：5 条依赖 ⇒ 1 次挂载；硬链 10／复制 0（0 字节，5 目录）；0.3ms
func farmReportFromLogs(logs []string) FarmReport {
	var rep FarmReport
	for _, l := range logs {
		if i := strings.Index(l, "硬链 "); i >= 0 {
			fmt.Sscanf(l[i:], "硬链 %d／复制 %d（%d 字节，%d 目录）",
				&rep.Linked, &rep.Copied, &rep.Bytes, &rep.Dirs)
		}
	}
	return rep
}
