package stategc_test

// stategc_test —— 状态目录超龄 `.tmp-*` 回收的判据件（缺口 `GAP-20261102-05`）。
//
// 每组一条正控 ＋ 一条负控：
//
//	① 够老、`.tmp-` 前缀、普通件 ⇒ 删；不够老 ⇒ 留；**不是 `.tmp-` 的（含 `*.tmp`）⇒ 一件不动**。
//	② 阈值可配：同一批件在 1h / 24h 两个门槛下删留不同。
//	③ 只删普通件：目录 / 符号链接不动，且穿过链接的根外件**一件不删**（Root 圈住）。
//	④ 被 flock 扣住 ⇒ 跳过（活进程正在写）。
//	⑤ 扫描预算打满 ⇒ `Truncated=true`（照实说没扫全）。
//	⑥ 启动面：删 ＋ 计数落 `tmp-gc.json` ＋ 逐件落 `tmp-gc.log`；节流窗内不再扫；
//	   干净目录**零痕迹**（不污染判据件 / 别的命令的状态目录）。
//	⑦ 关闸 `ZERG_STATE_TMP_GC=0` ⇒ 件还在。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/stategc"
)

// aged —— 造一件并把 mtime 拨到 N 前（不靠 sleep）。
func aged(t *testing.T, path, body string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建目录：%v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("写件 %s：%v", path, err)
	}
	ts := time.Now().Add(-age)
	if err := os.Chtimes(path, ts, ts); err != nil {
		t.Fatalf("拨 mtime %s：%v", path, err)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// collectLog —— 把 Logf 收成切片，供「删前点名」断言。
func collectLog() (func(string, ...any), *[]string) {
	var lines []string
	return func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	}, &lines
}

// ① 正控：超龄 `.tmp-*` 删（含子目录）；负控：不够老 / 不是 `.tmp-` 的件一件不动。
func TestSweepDeletesOnlyAgedTmpPrefix(t *testing.T) {
	dir := t.TempDir()
	dead := filepath.Join(dir, ".tmp-dead")
	nested := filepath.Join(dir, "sub", ".tmp-nested")
	young := filepath.Join(dir, ".tmp-young")
	suffixTmp := filepath.Join(dir, "half.tmp") // 负控：后缀 `.tmp` 不在本面口径
	plain := filepath.Join(dir, "notes.txt")    // 负控：普通件
	tmpish := filepath.Join(dir, "tmp-old")     // 负控：像但没前缀点

	aged(t, dead, "half-written", 48*time.Hour)
	aged(t, nested, "half-written", 30*time.Hour)
	aged(t, young, "fresh", time.Hour)
	aged(t, suffixTmp, "half-written", 48*time.Hour)
	aged(t, plain, "keep me", 48*time.Hour)
	aged(t, tmpish, "keep me", 48*time.Hour)

	logf, lines := collectLog()
	res := stategc.Sweep(stategc.Options{Dir: dir, MaxAge: 24 * time.Hour, Logf: logf})

	if res.Truncated || res.Failed != 0 {
		t.Fatalf("小目录不该截断/失败：%+v", res)
	}
	for _, p := range []string{dead, nested} {
		if exists(p) {
			t.Errorf("超龄 `.tmp-` 件应删：%s", p)
		}
	}
	for _, p := range []string{young, suffixTmp, plain, tmpish} {
		if !exists(p) {
			t.Fatalf("负控件被删了（%s）—— 判据只能是「超龄 ＋ .tmp- 前缀」", p)
		}
	}
	if res.Matched != 3 || res.Removed != 2 || res.SkippedYoung != 1 {
		t.Fatalf("计数不对：matched=%d removed=%d young=%d（要 3/2/1）", res.Matched, res.Removed, res.SkippedYoung)
	}
	joined := strings.Join(*lines, "\n")
	for _, p := range []string{dead, nested} {
		if !strings.Contains(joined, "删 "+p) {
			t.Errorf("删前必须逐件点名 `删 <绝对路径>`，缺 %s：\n%s", p, joined)
		}
	}
	if strings.Contains(joined, suffixTmp) {
		t.Errorf("负控件不该出现在日志里：\n%s", joined)
	}
}

// ② 阈值可配：同一件在两档门槛下删留不同（缺省 24h 不是写死的唯一口径）。
func TestSweepThresholdIsConfigurable(t *testing.T) {
	dir := t.TempDir()
	twoHours := filepath.Join(dir, ".tmp-two-hours")
	aged(t, twoHours, "x", 2*time.Hour)

	if res := stategc.Sweep(stategc.Options{Dir: dir, MaxAge: 24 * time.Hour}); res.Removed != 0 {
		t.Fatalf("24h 门槛下 2h 的件不该删：%+v", res)
	}
	if !exists(twoHours) {
		t.Fatal("24h 门槛删了 2h 的件")
	}
	res := stategc.Sweep(stategc.Options{Dir: dir, MaxAge: time.Hour})
	if res.Removed != 1 || exists(twoHours) {
		t.Fatalf("1h 门槛下 2h 的件应删：%+v", res)
	}
}

// ③ 只删普通件 ＋ 不出根：目录、符号链接不动；穿过链接的根外件一件不删。
func TestSweepKeepsDirsSymlinksAndOutsideRoot(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	outFile := filepath.Join(outside, ".tmp-outside")
	aged(t, outFile, "outside", 48*time.Hour)

	tmpDir := filepath.Join(dir, ".tmp-is-a-dir")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, ".tmp-link")
	if err := os.Symlink(outFile, link); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(dir, "outside-link")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Fatal(err)
	}

	res := stategc.Sweep(stategc.Options{Dir: dir, MaxAge: 24 * time.Hour})
	if res.Removed != 0 {
		t.Fatalf("目录/链接一件都不许删：%+v", res)
	}
	if !exists(outFile) {
		t.Fatal("根外件被穿过链接删掉了（出根）")
	}
	if st, err := os.Lstat(tmpDir); err != nil || !st.IsDir() {
		t.Fatalf("名叫 `.tmp-` 的目录不许删：%v", err)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("符号链接不许删：%v", err)
	}
}

// ④ 被 flock 扣住 ⇒ 跳过（活进程正在写）。
func TestSweepSkipsHeldFile(t *testing.T) {
	dir := t.TempDir()
	held := filepath.Join(dir, ".tmp-held")
	aged(t, held, "still-writing", 48*time.Hour)

	f, err := os.OpenFile(held, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatalf("扣锁：%v", err)
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()

	logf, lines := collectLog()
	res := stategc.Sweep(stategc.Options{Dir: dir, MaxAge: 24 * time.Hour, Logf: logf})
	if res.SkippedHeld != 1 || res.Removed != 0 {
		t.Fatalf("被持有件应跳过：%+v", res)
	}
	if !exists(held) {
		t.Fatal("被持有的件被删了")
	}
	if !strings.Contains(strings.Join(*lines, "\n"), "被进程持有") {
		t.Errorf("跳过原因要点名「被进程持有」：%v", *lines)
	}
}

// ⑤ 预算打满 ⇒ 照实说没扫全（不冒充全量）。
func TestSweepReportsTruncation(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 40; i++ {
		aged(t, filepath.Join(dir, fmt.Sprintf(".tmp-%02d", i)), "x", 48*time.Hour)
	}
	res := stategc.Sweep(stategc.Options{Dir: dir, MaxAge: 24 * time.Hour, ScanBudget: 5})
	if !res.Truncated {
		t.Fatalf("预算 5 条却扫完 40 件 ⇒ 必须标 truncated：%+v", res)
	}
	if res.Visited > 5 {
		t.Fatalf("走到 %d 条，超预算 5", res.Visited)
	}
	if res.Removed > 5 {
		t.Fatalf("截断后的删除面不许超预算：%+v", res)
	}
}

// ⑥ 启动面：删＋计数＋日志；节流窗内不重扫；干净目录零痕迹。
func TestStartupSweepCountsLogsAndThrottles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	t.Setenv(stategc.EnvMaxAge, "24h")
	t.Setenv(stategc.EnvInterval, "1h")
	t.Setenv(stategc.EnvEnable, "1")

	first := filepath.Join(dir, ".tmp-first")
	aged(t, first, "half", 48*time.Hour)

	stategc.SweepOnStartup()
	if exists(first) {
		t.Fatal("启动面没删掉超龄 `.tmp-` 件")
	}
	raw, err := os.ReadFile(filepath.Join(dir, stategc.StatsFile))
	if err != nil {
		t.Fatalf("计数没落盘：%v", err)
	}
	var rec stategc.Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("计数不是合法 JSON：%v\n%s", err, raw)
	}
	if rec.Runs != 1 || rec.Last.Removed != 1 || rec.TotalRemoved != 1 {
		t.Fatalf("计数不对：runs=%d last.removed=%d total=%d（要 1/1/1）", rec.Runs, rec.Last.Removed, rec.TotalRemoved)
	}
	logRaw, err := os.ReadFile(filepath.Join(dir, stategc.LogFile))
	if err != nil {
		t.Fatalf("日志没落盘：%v", err)
	}
	if !strings.Contains(string(logRaw), "删 "+first) || !strings.Contains(string(logRaw), "清扫完成") {
		t.Fatalf("日志缺逐件点名或合计：\n%s", logRaw)
	}
	if !strings.Contains(stategc.LastLine(dir), "删 1 件") {
		t.Fatalf("观测行读数不对：%q", stategc.LastLine(dir))
	}

	// 负控：节流窗内再放一件 ⇒ 不扫（不删）、计数不涨。
	second := filepath.Join(dir, ".tmp-second")
	aged(t, second, "half", 48*time.Hour)
	stategc.SweepOnStartup()
	if !exists(second) {
		t.Fatal("节流窗内不该扫（却删了件）")
	}
	raw2, _ := os.ReadFile(filepath.Join(dir, stategc.StatsFile))
	var rec2 stategc.Record
	_ = json.Unmarshal(raw2, &rec2)
	if rec2.Runs != 1 {
		t.Fatalf("节流窗内不许改计数：runs=%d", rec2.Runs)
	}

	// 关掉节流（0）⇒ 同一目录立刻再扫一次，件被删、计数到 2。
	t.Setenv(stategc.EnvInterval, "0")
	stategc.SweepOnStartup()
	if exists(second) {
		t.Fatal("关掉节流后该删掉 `.tmp-second`")
	}
	raw3, _ := os.ReadFile(filepath.Join(dir, stategc.StatsFile))
	var rec3 stategc.Record
	_ = json.Unmarshal(raw3, &rec3)
	if rec3.Runs != 2 || rec3.TotalRemoved != 2 {
		t.Fatalf("第二次清扫计数不对：runs=%d total=%d（要 2/2）", rec3.Runs, rec3.TotalRemoved)
	}
}

// ⑥b 干净目录 ⇒ 启动面零痕迹（不许往别人的状态目录里塞文件）。
func TestStartupSweepLeavesCleanDirEmpty(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	t.Setenv(stategc.EnvInterval, "0")
	t.Setenv(stategc.EnvEnable, "1")

	stategc.SweepOnStartup()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 0 {
		names := make([]string, 0, len(ents))
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Fatalf("干净状态目录被写了件：%v", names)
	}
	if line := stategc.LastLine(dir); line != "" {
		t.Fatalf("没扫过就报了观测行：%q", line)
	}
}

// ⑦ 关闸：`ZERG_STATE_TMP_GC=0` ⇒ 超龄件也一件不删。
func TestStartupSweepDisabled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	t.Setenv(stategc.EnvInterval, "0")
	t.Setenv(stategc.EnvEnable, "0")

	keep := filepath.Join(dir, ".tmp-keep")
	aged(t, keep, "half", 48*time.Hour)

	stategc.SweepOnStartup()
	if !exists(keep) {
		t.Fatal("关闸后仍删了件")
	}
	if _, err := os.Stat(filepath.Join(dir, stategc.StatsFile)); !os.IsNotExist(err) {
		t.Fatalf("关闸后不该落计数：%v", err)
	}
}
