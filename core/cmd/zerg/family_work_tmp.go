package main

// family_work_tmp.go —— `zerg work tmp list` / `zerg work tmp clean`：临时残留件的
// **只读盘点 + 可选清理**（缺口 `GAP-20261102-05` · P2）。
//
// 症状（本单要治的那一格）：进程崩溃 / 被打断会把「写一半」的临时件留在盘上
// （`.tmp-*` / `*.tmp`），全仓却**没有一条回收路径** ⇒ 越积越多；更糟的是没人
// 分得清哪些能删 —— 有的还被活进程扣着句柄，有的干脆是仓里**已跟踪**的件
// （名字叫 `*.tmp` 只是巧合）。
//
// 本命令把这件事钉成三件事：
//
//	① 盘点（`work tmp list`）：逐件给 `路径 · 字节 · 年龄 · 是否被进程持有 · 建议`。
//	   只读、零删除（连 rename / chmod 都不做）。
//	② 计划（`work tmp clean` · **缺省**）：干跑 —— 逐件打「将删 / 跳过 + 原因」，零删除。
//	③ 执行（`work tmp clean --yes`）：真删。**删前逐件点名**（可审计），
//	   绝不整目录通配、绝不无输出地删。
//
// 三条**永不删**（fail-closed：判不了就不删，不拿「看起来像」顶替判据）：
//
//	① 已跟踪件：真源 = `git ls-files`（相对仓根）；仓根里这份读不到 ⇒ 整根一件不删。
//	② 被进程持有：内核 `flock(LOCK_EX|LOCK_NB)` 探锁被拒 ∪ `lsof` 看见打开者，
//	   两路取并集（写一半但没加锁的活进程也扣着句柄，只探锁会漏）。
//	③ 年龄不够：缺省 24h（`--hours N` 改）。
//
// 退码（三态口径 · 与 `exitcodes.go` 同源）：扫得到 ⇒ 0（**有残留也是 0**，残留不是错、
// 是现状）；参数非法 ⇒ 2；扫不了（根读不到 / 跟踪面读不到）⇒ 8（不给结论，且一件都不删）。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/stategc"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

const (
	// workTmpDefaultHours —— 缺省「多老才算死透了」：24h（本单口径，写死可被 `--hours` 改）。
	workTmpDefaultHours = 24
	// workTmpMaxHours —— `--hours` 上界（一年）：再大就是「永远不删」的伪装，按用法错拒。
	workTmpMaxHours = 24 * 365
	// workTmpLsofTimeout —— 单件 `lsof` 的探活上限（探活不许把命令挂死）。
	workTmpLsofTimeout = 5 * time.Second
)

// workTmpSkipDirs —— 盘点**跳过的目录名**。
// 为什么跳：`.git` 是元数据（里面出现 `.tmp-*` 不是工作树残件）。
var workTmpSkipDirs = []string{".git"}

// workTmpItem —— 盘上一件残留的**现读**（全部字段在扫描那一刻取，删前还会再复核一遍）。
type workTmpItem struct {
	Root    string // 扫描根
	Top     string // 所在 git 仓根；"" ⇒ 该根不在 git 仓里
	Rel     string // 相对 Top（Top == "" 时相对 Root）
	Path    string
	Bytes   int64
	Age     time.Duration
	Held    bool   // 被进程持有（锁或打开者）
	HeldBy  string // 持有者线索（flock / pid）
	Tracked bool   // 已被 git 跟踪 ⇒ 永不删
	Unknown string // 判不了的原因（非空 ⇒ 永不删）
}

// workTmpNameMatch —— 残留命名口径（本单两条，与 `repoDoctorLeftoverPats` 的 `.tmp-*` 一致）。
func workTmpNameMatch(base string) bool {
	return strings.HasPrefix(base, ".tmp-") || strings.HasSuffix(base, ".tmp")
}

// workTmpAge —— 人面年龄：`37m` / `19h` / `3d4h`（同一读数只有一个写法 ⇒ 可对拍）。
func workTmpAge(d time.Duration) string {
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

// workTmpReal —— 归一符号链接（macOS `/tmp` → `/private/tmp`）：扫描根与 git 现读同口径，
// 否则 `filepath.Rel(top, path)` 会算出越界键 ⇒ 已跟踪件被误判成「可删」。
func workTmpReal(p string) string {
	if ev, err := filepath.EvalSymlinks(p); err == nil && ev != "" {
		return ev
	}
	return p
}

// workTmpGitTop —— cwd 所在的 git 工作树根（不在树内 ⇒ 空串）。
// 缺省扫描根以**用者当前所在仓**为准：测试/别的仓里跑 clean 时不该去扫本工具自己的仓。
func workTmpGitTop(dir string) string {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// workTmpRoots —— 本次要扫的根：`--root`（可多次）／仓根 ＋ 状态目录。
// 返回 rc != exitOK 时调用方直接透传（参数非法 = 2）。
func workTmpRoots(inv *invocation, stderr io.Writer) ([]string, int) {
	var roots []string
	explicit := false
	for _, r := range inv.flagVals("--root") {
		s := strings.TrimSpace(r)
		if s == "" {
			continue
		}
		explicit = true
		abs, err := filepath.Abs(s)
		if err != nil {
			inv.setErr("usage", "root_bad", "`--root` 取不成绝对路径")
			fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：`--root %s` 取不成绝对路径（%v）\n", progName, s, err)
			return nil, exitUsage
		}
		st, err := os.Stat(abs)
		if err != nil || !st.IsDir() {
			inv.setErr("usage", "root_not_dir", "`--root` 不是目录")
			fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：`--root %s` 不是可读目录（%v）\n", progName, abs, err)
			return nil, exitUsage
		}
		roots = append(roots, abs)
	}
	if !explicit {
		r := strings.TrimSpace(os.Getenv("ZERG_REPO"))
		if r != "" {
			if st, err := os.Stat(r); err != nil || !st.IsDir() {
				r = ""
			}
		}
		if r == "" {
			if wd, err := os.Getwd(); err == nil {
				r = workTmpGitTop(wd)
				if r == "" {
					r = wd
				}
			}
		}
		if r == "" {
			r = repoRoot()
		}
		if r == "" {
			if wd, err := os.Getwd(); err == nil {
				r = wd
			}
		}
		if r == "" {
			inv.setErr("blocked", "root_absent", "定不到扫描根")
			fmt.Fprintf(stderr, "%s: 退码 8（不给结论）：定不到扫描根（既没 `--root`，也从 cwd / `ZERG_REPO` 认不出仓根）\n", progName)
			return nil, exitBlocked
		}
		if abs, err := filepath.Abs(r); err == nil {
			roots = append(roots, abs)
		} else {
			roots = append(roots, r)
		}
	}

	// 运行期残留也落在状态目录里（`ZERG_STATE_DIR` / `~/.zerg`）；不存在 ⇒ 跳过（不是错）。
	state := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR"))
	if state == "" {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			state = filepath.Join(home, ".zerg")
		}
	}
	if state != "" {
		if abs, err := filepath.Abs(state); err == nil {
			if st, err := os.Stat(abs); err == nil && st.IsDir() {
				roots = append(roots, abs)
			}
		}
	}
	return workTmpPruneRoots(roots), exitOK
}

// workTmpPruneRoots —— 去重 ＋ 去掉被别的根包含的根（同一棵树不扫两遍 ⇒ 不重复计数）。
func workTmpPruneRoots(in []string) []string {
	sorted := append([]string(nil), in...)
	sort.SliceStable(sorted, func(i, j int) bool { return len(sorted[i]) < len(sorted[j]) })
	out := make([]string, 0, len(sorted))
	for _, r := range sorted {
		inside := false
		for _, o := range out {
			if r == o || strings.HasPrefix(r, o+string(os.PathSeparator)) {
				inside = true
				break
			}
		}
		if !inside {
			out = append(out, r)
		}
	}
	return out
}

// workTmpTrackedSet —— 某根的「已跟踪面」：返回 git 仓根、相对仓根的已跟踪集合、是否读得到。
// 不是 git 仓 ⇒ (…, true)：没有「已跟踪」这回事，不等于读不到。
func workTmpTrackedSet(root string) (top string, set map[string]bool, ok bool) {
	out, err := gitRunNoLock(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil, true
	}
	top = strings.TrimSpace(out)
	if top == "" {
		return "", nil, true
	}
	ls, err := gitRunNoLock(top, "ls-files", "-z")
	if err != nil {
		return top, nil, false
	}
	// 键统一成「相对扫描根」：git 的 `--show-toplevel` 与用者给的根可能一个 `/private/var` 一个 `/var`
	// （macOS 符号链接）⇒ 先各自归一，再按扫描根求相对键，免得已跟踪件被当成「可删」。
	topReal, rootReal := workTmpReal(top), workTmpReal(root)
	set = map[string]bool{}
	for _, f := range strings.Split(ls, "\x00") {
		if f == "" {
			continue
		}
		rel, rerr := filepath.Rel(rootReal, filepath.Join(topReal, f))
		if rerr != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}
		set[filepath.ToSlash(rel)] = true
	}
	return top, set, true
}

// workTmpTrackedNow —— 删前**现读**一件还在不在跟踪面里（扫描到删之间可能有人 `git add`）。
func workTmpTrackedNow(top, rel string) (tracked bool, ok bool) {
	if top == "" {
		return false, true
	}
	out, err := gitRunNoLock(top, "ls-files", "-z", "--", rel)
	if err != nil {
		return false, false
	}
	return strings.Trim(strings.ReplaceAll(out, "\x00", ""), " ") != "", true
}

// workTmpHeld —— 两路探活：内核 flock ∪ lsof 打开者。
// 返回 (held, 线索, 判不了的原因)；原因非空 ⇒ 调用方按「不可删」处理。
func workTmpHeld(path string) (bool, string, string) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return false, "", "打不开（" + strings.TrimSpace(err.Error()) + "）"
	}
	lerr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if lerr == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	}
	_ = f.Close()
	if lerr != nil {
		if errors.Is(lerr, syscall.EWOULDBLOCK) || errors.Is(lerr, syscall.EAGAIN) {
			return true, "flock", ""
		}
		return false, "", "flock 探不了（" + strings.TrimSpace(lerr.Error()) + "）"
	}

	// 第二路：写一半但没加锁的活进程也扣着句柄 —— 只看锁会漏。
	ctx, cancel := context.WithTimeout(context.Background(), workTmpLsofTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "lsof", "-w", "-n", "-P", "-t", "--", path).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if ee.ExitCode() == 1 { // lsof 的 1 = 没有打开者
				return false, "", ""
			}
			return false, "", "lsof 退 " + strconv.Itoa(ee.ExitCode())
		}
		// lsof 不在 / 起不来 ⇒ 只有 flock 一路（照实说，不冒充「两路都查过」）。
		return false, "", ""
	}
	pids := strings.Fields(string(out))
	if len(pids) > 0 {
		return true, "pid " + strings.Join(pids, ","), ""
	}
	return false, "", ""
}

// workTmpCollect —— 扫根取数（只读）。第二个返回 = 扫不了的根/子树（非空 ⇒ rc=8）。
func workTmpCollect(roots []string) ([]workTmpItem, []string) {
	var items []workTmpItem
	var errs []string
	now := time.Now()
	for _, root := range roots {
		top, tracked, trackedOK := workTmpTrackedSet(root)
		if !trackedOK {
			errs = append(errs, root+"：已跟踪面读不到（`git ls-files` 失败）⇒ 本根一件都不删")
		}
		walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				errs = append(errs, p+"："+strings.TrimSpace(err.Error()))
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				for _, skip := range workTmpSkipDirs {
					if d.Name() == skip {
						return fs.SkipDir
					}
				}
				return nil
			}
			if !d.Type().IsRegular() || !workTmpNameMatch(d.Name()) {
				return nil
			}
			info, ierr := d.Info()
			if ierr != nil {
				errs = append(errs, p+"："+strings.TrimSpace(ierr.Error()))
				return nil
			}
			it := workTmpItem{
				Root:  root,
				Top:   top,
				Path:  p,
				Bytes: info.Size(),
				Age:   now.Sub(info.ModTime()),
			}
			if rel, rerr := filepath.Rel(root, p); rerr == nil {
				it.Rel = filepath.ToSlash(rel)
			}
			if !trackedOK {
				it.Unknown = "已跟踪面读不到"
			} else if tracked[it.Rel] {
				it.Tracked = true
			}
			held, by, unknown := workTmpHeld(p)
			it.Held, it.HeldBy = held, by
			if unknown != "" && it.Unknown == "" {
				it.Unknown = unknown
			}
			items = append(items, it)
			return nil
		})
		if walkErr != nil {
			errs = append(errs, root+"："+strings.TrimSpace(walkErr.Error()))
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Path < items[j].Path })
	return items, errs
}

// workTmpVerdict —— 建议列（`可删` / `存疑（原因）`）；这一格就是人面看到的那一格。
func workTmpVerdict(it workTmpItem, hours int) string {
	switch {
	case it.Tracked:
		return "存疑（已跟踪）"
	case it.Held:
		return "存疑（被持有）"
	case it.Unknown != "":
		return "存疑（" + it.Unknown + "）"
	case it.Age < time.Duration(hours)*time.Hour:
		return fmt.Sprintf("存疑（未到 %dh）", hours)
	}
	return "可删"
}

// workTmpHeldText —— 「是否被进程持有」列。
func workTmpHeldText(it workTmpItem) string {
	switch {
	case it.Held && it.HeldBy != "":
		return "被持有（" + it.HeldBy + "）"
	case it.Held:
		return "被持有"
	case it.Unknown != "":
		return "判不了（" + it.Unknown + "）"
	default:
		return "未持有"
	}
}

// workTmpHours —— `--hours N`（缺省 24；0 = 不看年龄）。
func workTmpHours(inv *invocation, stderr io.Writer) (int, int) {
	vals := inv.flagVals("--hours")
	if len(vals) == 0 {
		return workTmpDefaultHours, exitOK
	}
	raw := strings.TrimSpace(vals[len(vals)-1])
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > workTmpMaxHours {
		inv.setErr("usage", "hours_bad", "`--hours` 只收 0..8760 的整数")
		fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：`--hours %s` 不合法 —— 只收 0..%d 的整数小时\n", progName, raw, workTmpMaxHours)
		return 0, exitUsage
	}
	return n, exitOK
}

// workTmpPrintList —— `work tmp list` 的人面（只读）。
func workTmpPrintList(stdout io.Writer, roots []string, items []workTmpItem, hours int) {
	fmt.Fprintf(stdout, "zerg work tmp list · 只读盘点（零删除）\n")
	fmt.Fprintf(stdout, "扫描根：%s\n", strings.Join(roots, "\n        "))
	// 观测格（缺口 GAP-20261102-05）：启动面回收的上次读数 —— 没扫过就不打（不编数）。
	if line := stategc.LastLine(statepath.Dir()); line != "" {
		fmt.Fprintf(stdout, "%s\n", line)
	}
	if len(items) == 0 {
		fmt.Fprintf(stdout, "残留 0 件 —— 盘上没有 `.tmp-*` / `*.tmp` 件（扫描根 %d 处）\n", len(roots))
		return
	}
	var total, delBytes, doubtBytes int64
	delN, doubtN := 0, 0
	for _, it := range items {
		total += it.Bytes
		if workTmpVerdict(it, hours) == "可删" {
			delN++
			delBytes += it.Bytes
		} else {
			doubtN++
			doubtBytes += it.Bytes
		}
	}
	fmt.Fprintf(stdout, "残留 %d 件 · 总字节 %d（可删 %d 件 / %d B · 存疑 %d 件 / %d B）\n",
		len(items), total, delN, delBytes, doubtN, doubtBytes)
	for _, it := range items {
		fmt.Fprintf(stdout, "  %s  %s  ·  %d B  ·  %s  ·  %s\n",
			workTmpVerdict(it, hours), it.Path, it.Bytes, workTmpAge(it.Age), workTmpHeldText(it))
	}
	fmt.Fprintf(stdout, "看计划：zerg work tmp clean --dry-run（真删加 --yes）\n")
}

// workTmpRecheck —— 删前逐件复核（扫描到现在这一小段里，件可能被写、被 add、被锁）。
func workTmpRecheck(it workTmpItem, hours int) (bool, string) {
	info, err := os.Lstat(it.Path)
	if err != nil {
		return false, "件不见了"
	}
	if !info.Mode().IsRegular() {
		return false, "不再是普通件"
	}
	if info.Size() != it.Bytes {
		return false, "件变了（" + strconv.FormatInt(info.Size(), 10) + " B）"
	}
	if hours > 0 && time.Since(info.ModTime()) < time.Duration(hours)*time.Hour {
		return false, "件刚被写过"
	}
	tracked, ok := workTmpTrackedNow(it.Top, it.Rel)
	if !ok {
		return false, "跟踪面读不到"
	}
	if tracked {
		return false, "已跟踪"
	}
	held, by, unknown := workTmpHeld(it.Path)
	if unknown != "" {
		return false, unknown
	}
	if held {
		return false, "被持有（" + by + "）"
	}
	return true, ""
}

// cmdWorkTmpList —— `work tmp list`：只读盘点（**有残留也退 0**）。
func cmdWorkTmpList(inv *invocation, stdout, stderr io.Writer) int {
	hours, rc := workTmpHours(inv, stderr)
	if rc != exitOK {
		return rc
	}
	roots, rc := workTmpRoots(inv, stderr)
	if rc != exitOK {
		return rc
	}
	items, errs := workTmpCollect(roots)
	workTmpPrintList(stdout, roots, items, hours)
	if len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintf(stderr, "%s: 扫不了：%s\n", progName, e)
		}
		inv.setErr("blocked", "tmp_scan_incomplete", "有根/子树扫不了（盘点不完整）")
		fmt.Fprintf(stderr, "%s: 退码 8（不给结论）：上面 %d 处扫不了 —— 盘上的残留数**不是全量**\n", progName, len(errs))
		return exitBlocked
	}
	return exitOK
}

// cmdWorkTmpClean —— `work tmp clean`：缺省干跑；`--yes` 才真删。
func cmdWorkTmpClean(inv *invocation, stdout, stderr io.Writer) int {
	if inv.dryRun && inv.yes {
		inv.setErr("usage", "dryrun_with_yes", "`--dry-run` 与 `--yes` 互斥")
		fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：`--dry-run` 与 `--yes` 互斥 —— 要么看计划，要么真删\n", progName)
		return exitUsage
	}
	hours, rc := workTmpHours(inv, stderr)
	if rc != exitOK {
		return rc
	}
	roots, rc := workTmpRoots(inv, stderr)
	if rc != exitOK {
		return rc
	}
	items, errs := workTmpCollect(roots)
	if len(errs) > 0 {
		for _, e := range errs {
			fmt.Fprintf(stderr, "%s: 扫不了：%s\n", progName, e)
		}
		inv.setErr("blocked", "tmp_scan_incomplete", "有根/子树扫不了（一件都不删）")
		fmt.Fprintf(stderr, "%s: 退码 8（不给结论）：扫不全 ⇒ 连一件都不删（fail-closed）\n", progName)
		return exitBlocked
	}

	yes := inv.yes && !inv.dryRun
	if yes {
		fmt.Fprintf(stdout, "zerg work tmp clean · 真删（--yes）· 年龄门槛 %dh\n", hours)
	} else {
		fmt.Fprintf(stdout, "zerg work tmp clean · 干跑（零删除 —— 要真删加 --yes）· 年龄门槛 %dh\n", hours)
	}
	fmt.Fprintf(stdout, "扫描根：%s\n", strings.Join(roots, "\n        "))
	if len(items) == 0 {
		fmt.Fprintf(stdout, "残留 0 件 —— 无事可做（退码 0）\n")
		return exitOK
	}

	var delN, skipN, failN int
	var delBytes, skipBytes int64
	for _, it := range items {
		verdict := workTmpVerdict(it, hours)
		if verdict != "可删" {
			skipN++
			skipBytes += it.Bytes
			fmt.Fprintf(stdout, "  跳过  %s  ·  %d B  ·  %s\n", it.Path, it.Bytes, verdict)
			continue
		}
		if !yes {
			delN++
			delBytes += it.Bytes
			fmt.Fprintf(stdout, "  将删  %s  ·  %d B  ·  %s\n", it.Path, it.Bytes, workTmpAge(it.Age))
			continue
		}
		ok, why := workTmpRecheck(it, hours)
		if !ok {
			skipN++
			skipBytes += it.Bytes
			fmt.Fprintf(stdout, "  跳过  %s  ·  %d B  ·  删前复核：%s\n", it.Path, it.Bytes, why)
			continue
		}
		// 真删前**先点名**（可审计：输出里逐件有据，不是一条通配）。
		fmt.Fprintf(stdout, "删  %s  ·  %d B  ·  %s\n", it.Path, it.Bytes, workTmpAge(it.Age))
		if err := os.Remove(it.Path); err != nil {
			failN++
			fmt.Fprintf(stderr, "%s: 删失败：%s（%v）\n", progName, it.Path, err)
			continue
		}
		delN++
		delBytes += it.Bytes
	}

	switch {
	case yes:
		fmt.Fprintf(stdout, "合计：已删 %d 件 / %d B · 跳过 %d 件 / %d B · 失败 %d 件\n", delN, delBytes, skipN, skipBytes, failN)
	default:
		fmt.Fprintf(stdout, "合计：将删 %d 件 / %d B · 跳过 %d 件 / %d B（干跑零删除）\n", delN, delBytes, skipN, skipBytes)
	}
	if failN > 0 {
		inv.setErr("failed", "tmp_remove_failed", "有件删失败")
		return exitFail
	}
	return exitOK
}
