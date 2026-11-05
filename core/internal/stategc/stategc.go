// Package stategc —— 状态目录里**超龄 `.tmp-*`** 的启动回收（缺口 `GAP-20261102-05` · P2）。
//
// 病：原子写（`os.CreateTemp(dir, ".tmp-…")` ＋ rename）在进程被杀 / 崩溃时留下
// 「写一半」的临时件；rename 永不会来收它，也没有别的路径回收 ⇒ 越积越多。
//
// 本包的回收面一条一道，逐条钉死：
//
//	① 只在状态目录内：`os.OpenRoot` 圈住根（符号链接指向根外 ⇒ 内核对不上，拒），
//	   删也只经 `Root.Remove` —— **不**拼 `..`、**不**跟随链接出根。
//	② 只删名字以 `.tmp-` 开头的**普通件**：目录、符号链接、`*.tmp`、别的名字一律不动
//	   （`*.tmp` 属 `zerg work tmp clean` 的宽口径，不在启动面里偷扩）。
//	③ 只删超龄件：阈值缺省 24h，`ZERG_STATE_TMP_MAX_AGE`（`24h` / `90m`）可改。
//	④ 删前**逐件打日志**（`<状态目录>/tmp-gc.log`），删后计数落 `tmp-gc.json`。
//	⑤ 扫描有预算（缺省 20000 条目）：本机状态目录实测 29 万件 / 18G —— 启动面**不许**
//	   为了一次清扫把每条命令拖成秒级；预算打满 ⇒ 结果记 `Truncated`（**照实说没扫全**，
//	   不冒充全量）。
//	⑥ 节流：同一状态目录在 `ZERG_STATE_TMP_GC_INTERVAL`（缺省 1h）内只扫一次；`0` = 不节流。
//	⑦ 关闸：`ZERG_STATE_TMP_GC=0` ⇒ 一件不扫（判据件 / 特殊部署用）。
//
// 失败一律**不阻断**：回收是后台卫生，不是命令的前置条件 —— 调用点只看计数，不看错误。
package stategc

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

const (
	// DefaultMaxAge —— 缺省「多老才算死透了」：24h（与 `work tmp clean` 同一口径）。
	DefaultMaxAge = 24 * time.Hour
	// DefaultInterval —— 缺省节流窗：1h（同一状态目录一小时最多扫一次）。
	DefaultInterval = time.Hour
	// DefaultScanBudget —— 单次扫描最多走多少个目录条目（防「清扫把命令拖慢」）。
	DefaultScanBudget = 20000
	// StatsFile —— 计数落点（状态目录内、**不**以 `.tmp-` 开头 ⇒ 不会被自己扫掉）。
	StatsFile = "tmp-gc.json"
	// LogFile —— 逐件删除日志（同上，不以 `.tmp-` 开头）。
	LogFile = "tmp-gc.log"
	// EnvEnable / EnvMaxAge / EnvInterval —— 三枚旋钮（`0` / `24h` / `1h`）。
	EnvEnable   = "ZERG_STATE_TMP_GC"
	EnvMaxAge   = "ZERG_STATE_TMP_MAX_AGE"
	EnvInterval = "ZERG_STATE_TMP_GC_INTERVAL"
)

// TmpPrefix —— 本面唯一的命名判据（只认前缀，不认后缀）。
const TmpPrefix = ".tmp-"

// IsTmpName —— 名字是否属于「写一半的临时件」。
func IsTmpName(base string) bool { return strings.HasPrefix(base, TmpPrefix) }

// Options —— 一次清扫的全部输入（零值可用：Dir 必填，其余取缺省）。
type Options struct {
	Dir        string // 状态目录（扫描根 · 删除只在此根内）
	MaxAge     time.Duration
	Now        time.Time                        // 零值 = time.Now()（判据件可拨表）
	ScanBudget int                              // <=0 = DefaultScanBudget
	Logf       func(format string, args ...any) // nil = 不记；删前逐件调一次
	DryRun     bool                             // true = 只统计不删（给判据件与人工核）
}

// Result —— 一次清扫的现读（计数即观测面：日志 / JSON 都从这一份来）。
type Result struct {
	Root           string    `json:"root"`
	StartedAt      time.Time `json:"started_at"`
	ElapsedMS      int64     `json:"elapsed_ms"`
	Visited        int       `json:"visited"`
	Truncated      bool      `json:"truncated"`
	Matched        int       `json:"matched"`
	Removed        int       `json:"removed"`
	RemovedBytes   int64     `json:"removed_bytes"`
	SkippedYoung   int       `json:"skipped_young"`
	SkippedHeld    int       `json:"skipped_held"`
	SkippedChanged int       `json:"skipped_changed"`
	Failed         int       `json:"failed"`
	Errors         []string  `json:"errors,omitempty"`
	MaxAgeSeconds  int64     `json:"max_age_seconds"`
}

// Work —— 这次清扫是否「有话说」（够格写计数 / 日志）。干净且扫全 ⇒ false。
func (r Result) Work() bool {
	return r.Matched > 0 || r.Removed > 0 || r.Failed > 0 || r.Truncated
}

// Record —— `<状态目录>/tmp-gc.json` 的形状：上次结果 ＋ 累计。
type Record struct {
	Version           int       `json:"version"`
	LastAt            time.Time `json:"last_at"`
	MaxAgeSeconds     int64     `json:"max_age_seconds"`
	IntervalSeconds   int64     `json:"interval_seconds"`
	Last              Result    `json:"last"`
	Runs              int64     `json:"runs"`
	TotalRemoved      int64     `json:"total_removed"`
	TotalRemovedBytes int64     `json:"total_removed_bytes"`
	TotalFailed       int64     `json:"total_failed"`
}

// candidate —— 扫描阶段记下的一件待删（删前还要复核，不复用旧读数）。
type candidate struct {
	rel   string
	bytes int64
	mtime time.Time
	age   time.Duration
}

// ageText —— 人面年龄：`37m` / `19h` / `3d4h`（与 `work tmp` 同一写法 ⇒ 可对拍）。
func ageText(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	hours := d / time.Hour
	switch {
	case hours < 1:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case hours < 48:
		return fmt.Sprintf("%dh", int(hours))
	default:
		return fmt.Sprintf("%dd%dh", int(hours)/24, int(hours)%24)
	}
}

// Sweep —— 扫一次、删一批、给计数。**不返回 error**：出错进 Result（调用方按计数决策）。
func Sweep(opts Options) (res Result) {
	if opts.MaxAge <= 0 {
		opts.MaxAge = DefaultMaxAge
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.ScanBudget <= 0 {
		opts.ScanBudget = DefaultScanBudget
	}
	res = Result{Root: opts.Dir, StartedAt: opts.Now, MaxAgeSeconds: int64(opts.MaxAge / time.Second)}
	started := time.Now()
	defer func() { res.ElapsedMS = time.Since(started).Milliseconds() }()

	root, err := os.OpenRoot(opts.Dir)
	if err != nil {
		addErr(&res, opts.Dir+"：打不开状态目录（"+strings.TrimSpace(err.Error())+"）")
		return res
	}
	defer func() { _ = root.Close() }()

	var cands []candidate
	queue := []string{"."}
	stop := false
	for len(queue) > 0 && !stop {
		dir := queue[0]
		queue = queue[1:]
		ents, rerr := fs.ReadDir(root.FS(), dir)
		if rerr != nil {
			addErr(&res, path.Join(opts.Dir, dir)+"："+strings.TrimSpace(rerr.Error()))
			continue
		}
		for _, e := range ents {
			if res.Visited >= opts.ScanBudget {
				res.Truncated = true
				stop = true
				break
			}
			res.Visited++
			name := e.Name()
			rel := name
			if dir != "." {
				rel = dir + "/" + name
			}
			switch {
			case e.IsDir():
				if name == ".git" { // 元数据目录：里面的 `.tmp-*` 不是状态残件
					continue
				}
				queue = append(queue, rel)
				continue
			case e.Type()&fs.ModeSymlink != 0:
				continue // 链接既不当件删，也不跟进去（出根由 Root 兜底）
			case !e.Type().IsRegular():
				continue
			case !IsTmpName(name):
				continue
			}
			info, ierr := e.Info()
			if ierr != nil {
				addErr(&res, path.Join(opts.Dir, rel)+"："+strings.TrimSpace(ierr.Error()))
				continue
			}
			res.Matched++
			age := opts.Now.Sub(info.ModTime())
			if age < opts.MaxAge {
				res.SkippedYoung++
				continue
			}
			cands = append(cands, candidate{rel: rel, bytes: info.Size(), mtime: info.ModTime(), age: age})
		}
	}

	sort.Slice(cands, func(i, j int) bool { return cands[i].rel < cands[j].rel })
	for _, c := range cands {
		abs := filepath.Join(opts.Dir, filepath.FromSlash(c.rel))
		held, why := heldNow(root, c.rel)
		if held {
			res.SkippedHeld++
			logf(opts.Logf, "跳过 %s · 被进程持有（%s）", abs, why)
			continue
		}
		info, lerr := root.Lstat(c.rel)
		if lerr != nil {
			res.SkippedChanged++
			logf(opts.Logf, "跳过 %s · 删前复核：件不见了（%v）", abs, lerr)
			continue
		}
		if !info.Mode().IsRegular() {
			res.SkippedChanged++
			logf(opts.Logf, "跳过 %s · 删前复核：不再是普通件", abs)
			continue
		}
		if info.Size() != c.bytes || !info.ModTime().Equal(c.mtime) {
			res.SkippedChanged++
			logf(opts.Logf, "跳过 %s · 删前复核：件刚被写过（%d B）", abs, info.Size())
			continue
		}
		if opts.Now.Sub(info.ModTime()) < opts.MaxAge {
			res.SkippedYoung++
			logf(opts.Logf, "跳过 %s · 删前复核：未到 %s", abs, ageText(opts.MaxAge))
			continue
		}
		if opts.DryRun {
			logf(opts.Logf, "将删 %s · %d B · 龄 %s（干跑）", abs, c.bytes, ageText(c.age))
			continue
		}
		// 删前**先点名**（可审计：每一件都有据，不是一条通配）。
		logf(opts.Logf, "删 %s · %d B · 龄 %s", abs, c.bytes, ageText(c.age))
		if rerr := root.Remove(c.rel); rerr != nil {
			if errors.Is(rerr, fs.ErrNotExist) {
				continue // 被人先一步删了：结果与本人想干的一致，不算失败
			}
			addErr(&res, abs+"："+strings.TrimSpace(rerr.Error()))
			continue
		}
		res.Removed++
		res.RemovedBytes += c.bytes
	}
	return res
}

// heldNow —— 一件还在不在被写：`flock(LOCK_EX|LOCK_NB)` 被拒 ⇒ 活进程扣着。
// 打不开也按「持有」处理（fail-closed：判不了就不删）。
func heldNow(root *os.Root, rel string) (bool, string) {
	f, err := root.Open(rel)
	if err != nil {
		return true, "打不开"
	}
	defer func() { _ = f.Close() }()
	lerr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if lerr == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return false, ""
	}
	if errors.Is(lerr, syscall.EWOULDBLOCK) || errors.Is(lerr, syscall.EAGAIN) {
		return true, "flock"
	}
	return true, "flock 探不了"
}

// maxErrors —— 计数里最多留多少条错误原文（余下的只计数、不再存 —— 计数件不许被错误面撑爆）。
const maxErrors = 20

// addErr —— 记一条扫不了 / 删不了（超上限只留 `…（+N）` 的尾巴）。
func addErr(res *Result, msg string) {
	res.Failed++
	if len(res.Errors) < maxErrors {
		res.Errors = append(res.Errors, msg)
		return
	}
	if len(res.Errors) == maxErrors {
		res.Errors = append(res.Errors, "…（更多错误已省略，只计入 failed）")
	}
}

func logf(fn func(string, ...any), format string, args ...any) {
	if fn != nil {
		fn(format, args...)
	}
}

func envDuration(name string, def time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		return def
	}
	return d
}

// enabled —— `ZERG_STATE_TMP_GC=0/false/off/no` ⇒ 关；其余（含未设）⇒ 开。
func enabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvEnable))) {
	case "0", "false", "off", "no":
		return false
	}
	return true
}

// ReadRecord —— 读上次计数（读不到 / 坏了 ⇒ ok=false，不报错）。
func ReadRecord(dir string) (Record, bool) {
	b, err := os.ReadFile(filepath.Join(dir, StatsFile))
	if err != nil {
		return Record{}, false
	}
	var rec Record
	if err := json.Unmarshal(b, &rec); err != nil {
		return Record{}, false
	}
	return rec, true
}

// WriteRecord —— 原子落计数（同目录 `.tmp-*` ＋ rename ⇒ 半截件自愈，且自己的残件也能被下一次扫走）。
func WriteRecord(dir string, rec Record) error {
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	f, err := os.CreateTemp(dir, TmpPrefix+StatsFile+"-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, filepath.Join(dir, StatsFile)); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// appendLog —— `<状态目录>/tmp-gc.log` 追加一行（带 UTC+本地时间戳）；写不了 ⇒ 静默放弃
// （卫生日志不许反噬命令面）。
func appendLog(path string, format string, args ...any) {
	// 只留一代：>1MB 就把旧账挪成 `<log>.1`（覆盖旧的 .1）—— 卫生日志不许无限长。
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, args...))
}

// SweepOnStartup —— 命令面启动时调一次：按旋钮节流，扫状态目录、删超龄 `.tmp-*`、
// 逐件写日志、计数落盘。**永不报错、永不阻断**。
func SweepOnStartup() {
	if !enabled() {
		return
	}
	dir := statepath.Dir()
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return
	}
	maxAge := envDuration(EnvMaxAge, DefaultMaxAge)
	if maxAge <= 0 {
		maxAge = DefaultMaxAge
	}
	interval := envDuration(EnvInterval, DefaultInterval)
	now := time.Now()
	rec, hadRec := ReadRecord(dir)
	if hadRec && interval > 0 && now.Sub(rec.LastAt) < interval {
		return // 节流窗内：不扫、不写、零痕迹
	}
	logPath := filepath.Join(dir, LogFile)
	res := Sweep(Options{Dir: dir, MaxAge: maxAge, Now: now, Logf: func(format string, args ...any) {
		appendLog(logPath, format, args...)
	}})
	if res.Matched > 0 || res.Failed > 0 || res.Truncated {
		appendLog(logPath, "清扫完成：走到 %d 条 · 命中 %d 件 · 删 %d 件 / %d B · 跳过 未到龄 %d / 被持有 %d / 复核变样 %d · 失败 %d · 未扫全=%v",
			res.Visited, res.Matched, res.Removed, res.RemovedBytes, res.SkippedYoung, res.SkippedHeld, res.SkippedChanged, res.Failed, res.Truncated)
	}
	if !hadRec && !res.Work() {
		return // 干净且扫全、此前也无账 ⇒ 不落任何件（判据件的临时状态目录保持干净）
	}
	rec.Version = 1
	rec.LastAt = now
	rec.MaxAgeSeconds = int64(maxAge / time.Second)
	rec.IntervalSeconds = int64(interval / time.Second)
	rec.Last = res
	rec.Runs++
	rec.TotalRemoved += int64(res.Removed)
	rec.TotalRemovedBytes += res.RemovedBytes
	rec.TotalFailed += int64(res.Failed)
	_ = WriteRecord(dir, rec)
}

// LastLine —— 人面一行（`work tmp list` 观测格）；没账 ⇒ 空串。
func LastLine(dir string) string {
	rec, ok := ReadRecord(dir)
	if !ok || rec.Runs == 0 {
		return ""
	}
	trunc := ""
	if rec.Last.Truncated {
		trunc = " · 未扫全（预算打满）"
	}
	return fmt.Sprintf("状态目录启动回收：上次 %s · 删 %d 件 / %d B · 跳过 未到龄 %d / 被持有 %d%s · 累计删 %d 件",
		rec.LastAt.Local().Format("2006-01-02T15:04:05"),
		rec.Last.Removed, rec.Last.RemovedBytes, rec.Last.SkippedYoung, rec.Last.SkippedHeld, trunc, rec.TotalRemoved)
}
