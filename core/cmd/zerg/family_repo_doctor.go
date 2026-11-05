package main

// family_repo_doctor.go —— `zerg repo doctor`：**只读仓体检面**（缺口 `GAP-20261102-06` · P2）。
//
// 症状（本单要治的那一格）：模型被问「仓现在啥状态」时，只能拿 `git status` + `repo diff`
// 自己拼、自己数 —— 每次口径不同（有人数 `M`、有人连 `??` 一起数），同一个仓同一刻给出不同答案，
// 不可复现、也不可对拍。本命令把答案**一次钉成五格**：
//
//	① 分支 + HEAD 短 sha + 脏没脏（脏件按 `M` / `??` / `D` 分列，另有「其他」收 A/R/C/T/U）
//	② 未跟踪件总字节 + 最大的 3 件（逐件 Lstat 现读）
//	③ 与远端的领先/落后笔数（`git rev-list --left-right --count` 现读 · **不 fetch · 不联网**）
//	④ 遗留物：`*.orig` / `*.rej` / `.tmp-*` / `*.bak` 计数（**只数不删**）
//	⑤ 一眼结论：`干净` / `脏 N 件` / `有遗留物 M 件`
//
// 铁律（本单硬约束，逐条落在代码里而不是只写在注释里）：
//
//	① **绝对只读**：每条 git 都走 `gitRunNoLock`（`git --no-optional-locks`）⇒ 连 `git status`
//	   会顺手做的 `.git/index` 刷新都**不做**（`--no-optional-locks` 的语义就是「只读就别拿锁、
//	   别写索引」）。不 `fetch` / 不 `gc` / 不 `stash` / 不建索引 / 不写任何仓内件。
//	   写旗标（`repoWriteWords` 闭集：`--fetch` / `--gc` / `--stash` …）先扫原样 argv ⇒ 命中就拒 2。
//	② **三态退码**：正常（**含脏树** —— 脏不是错，如实报）⇒ 0；不是 git 仓 ⇒ 2（并说明）；
//	   读得到但某一格读不全 ⇒ 照实标「判不了」，不装绿、也不拿 0 顶替成一个好看的「同步」。
//	③ **只数不删**：遗留物一格只统计件数，绝不 `rm`（本命令里没有任何删除调用）。
//	④ **判不了就说判不了**：本分支没配 upstream ⇒ ③ 写「判不了（不是「同步」）」，
//	   `--json` 的 `ahead`/`behind` 也出「判不了」而不是 `0`。

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// repoDoctorFields —— 行面冻结字段表（`--json` 点得出来的那些）。
// 与 `cmdtable_repo.go` 里 `fields:` 同一份；改这里必须同步改那里（门73 的字段面对拍）。
var repoDoctorFields = []string{
	"branch", "head", "dirty", "modified", "untracked", "deleted", "other",
	"untracked_bytes", "untracked_top", "upstream", "ahead", "behind",
	"leftovers", "leftovers_total", "verdict",
}

// repoDoctorSkipDirs —— 遗留物扫描**跳过的目录**（逐字登在输出里，不静默少扫）。
// 为什么跳：`.git` 是元数据（`*.orig` 出现在里面不是工作树遗留物）；`node_modules`/`dist`/`vendor`
// 是依赖/构建产物（本仓 `dist/` 实测 1.7G，走一遍 70s ⇒ 体检面不能这么慢）。跳过就在结论面上写明。
var repoDoctorSkipDirs = []string{".git", "node_modules", "dist", "vendor"}

// repoDoctorLeftoverPats —— 遗留物四类（顺序 = 输出顺序；只数不删）。
var repoDoctorLeftoverPats = []string{"*.orig", "*.rej", ".tmp-*", "*.bak"}

// repoDoctorVerdictClean —— 结论「干净」的**唯一字面**（测试与渲染同源，禁两处各写一份）。
const repoDoctorVerdictClean = "干净"

// repoDoctorJudgementAbsent —— 「判不了」的**唯一字面**（三值纪律：✗ 拿空串 / 0 顶替）。
const repoDoctorJudgementAbsent = "判不了"

// repoDoctorTopN —— 未跟踪件只报最大的 3 件（本单口径，写死）。
const repoDoctorTopN = 3

// repoDoctorFile —— 未跟踪件的一件（路径 + 现读字节）。
type repoDoctorFile struct {
	path string
	size int64
}

// repoDoctorReport —— 五格体检的**唯一数据面**：人面与 `--json` 都从这里渲染（禁两条取数路）。
type repoDoctorReport struct {
	root string

	branch   string
	head     string
	headNote string // HEAD 读不到时的照实占位（空 = 读到了）

	modified  int // 工作树/索引里的 `M`
	deleted   int // `D`
	untracked int // `??`
	other     int // A/R/C/T/U 等（单列，不混进 M/D）

	untrackedBytes  int64
	untrackedUnread int // Lstat 读不到的件数（照实计，不猜 0 字节）
	top             []repoDoctorFile

	upstream     string
	ahead        int
	behind       int
	upstreamNote string // 非空 ⇒ ③ 这一格「判不了」，逐字说明原因

	leftovers      map[string]int
	leftoversTotal int
	leftoverUnread int // 扫不进的目录数（照实标「可能漏」）
}

// dirtyTotal —— 「脏件」总件数 = M + D + 其他 + 未跟踪（结论行与 json 的 `dirty` 同源）。
func (r *repoDoctorReport) dirtyTotal() int {
	return r.modified + r.deleted + r.other + r.untracked
}

// verdict —— 第 ⑤ 格：`干净` / `脏 N 件` / `有遗留物 M 件`（可叠成 `脏 N 件 · 有遗留物 M 件`）。
func (r *repoDoctorReport) verdict() string {
	var parts []string
	if n := r.dirtyTotal(); n > 0 {
		parts = append(parts, fmt.Sprintf("脏 %d 件", n))
	}
	if r.leftoversTotal > 0 {
		parts = append(parts, fmt.Sprintf("有遗留物 %d 件", r.leftoversTotal))
	}
	if len(parts) == 0 {
		return repoDoctorVerdictClean
	}
	return strings.Join(parts, " · ")
}

// cmdRepoDoctor —— `repo doctor` 的入口（只读 · 三态退码）。
func cmdRepoDoctor(inv *invocation, stdout, stderr io.Writer) int {
	// ① 写旗标先拒：本命令跑在真仓上，`--fetch`/`--gc`/`--stash` 这类词解析器可能静默收下
	//   （它们是别的子命令的真旗标）⇒ 必须自己再判一道，且**绝不代跑**任何 git 写子命令。
	if hits := repoWriteHits(inv.orig); len(hits) > 0 {
		inv.setErr("usage", "write_flag_refused", "仓体检面只读 · 写旗标一律拒")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：命令行里出现写旗标 %v\n", progName, hits)
		fmt.Fprintf(stderr, "%s: `repo doctor` **只读** —— 不写仓内件 / 不建索引 / 不 fetch / 不 gc / 不 stash\n", progName)
		return exitUsage
	}

	roots := []string{}
	for _, r := range inv.flagVals("--root") {
		if s := strings.TrimSpace(r); s != "" {
			roots = append(roots, s)
		}
	}
	if len(roots) > 1 {
		inv.setErr("usage", "root_repeated", "仓体检面一次只体一仓")
		fmt.Fprintf(stderr, "%s: 拒（退码 2 · 不给结论）：`--root` 给了 %d 次 —— 本命令一次只体检一仓（多仓请逐条跑）\n", progName, len(roots))
		return exitUsage
	}
	root := ""
	if len(roots) == 1 {
		root = roots[0]
	} else {
		root = repoRoot()
	}
	if root == "" {
		inv.setErr("usage", "repo_root_absent", "定不到仓根（非 git 仓）")
		fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：定不到仓根 —— 当前目录不在 git 仓里，也没给 `--root` / env `ZERG_REPO`\n", progName)
		return exitUsage
	}

	rep, err := repoDoctorInspect(root)
	if err != nil {
		inv.setErr("usage", "not_a_git_repo", "不是 git 仓")
		fmt.Fprintf(stderr, "%s: 退码 2（不给结论）：%v\n", progName, err)
		fmt.Fprintf(stderr, "%s: 体检面只认 git 仓（`git rev-parse --show-toplevel` 必须成功）—— 非 git 目录不编造一个「干净」\n", progName)
		return exitUsage
	}

	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{repoDoctorRow(rep)})
	}
	repoDoctorPrint(stdout, rep)
	return exitOK
}

// repoDoctorInspect —— 取五格的**唯一取数处**（只读）。
// 返回 error ⇒ 只可能是「不是 git 仓」（调用方映射 rc=2）；其余读不全一律写进 report 的 note 格。
func repoDoctorInspect(root string) (*repoDoctorReport, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	// 仓根以 git 自己认的为准（子目录 / worktree 的 `.git` 是文件 ⇒ 不能只看 `.git` 在不在）。
	topOut, err := gitRunNoLock(abs, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("%s 不是 git 仓（%v）", abs, err)
	}
	top := strings.TrimSpace(topOut)
	if top == "" {
		return nil, fmt.Errorf("%s 不是 git 仓（`git rev-parse --show-toplevel` 给空）", abs)
	}

	rep := &repoDoctorReport{root: top, leftovers: map[string]int{}}

	// ---- ① 分支 + HEAD ----
	if out, err := gitRunNoLock(top, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
		rep.branch = strings.TrimSpace(out)
	}
	if rep.branch == "" {
		rep.branch = "（detached HEAD）"
	}
	if out, err := gitRunNoLock(top, "rev-parse", "--short", "HEAD"); err == nil {
		rep.head = strings.TrimSpace(out)
	}
	if rep.head == "" {
		rep.headNote = "HEAD 未出生（仓里还没有提交）"
		rep.head = "（无）"
	}

	// ---- ① 脏件（真源 = git porcelain；`-z` 免引号/免重命名歧义）----
	stOut, stErr := gitRunNoLock(top, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	var untrackedPaths []string
	if stErr != nil {
		// 读不到 ⇒ 照实标，不把「读不到」当「干净」。
		rep.headNote = strings.TrimSpace(rep.headNote + " · 工作树状态读不到：" + stErr.Error())
	} else {
		untrackedPaths = repoDoctorStatus(stOut, rep)
	}

	// ---- ② 未跟踪件总字节 + 最大 3 件 ----
	for _, rel := range untrackedPaths {
		full := filepath.Join(top, filepath.FromSlash(rel))
		info, err := os.Lstat(full)
		if err != nil || info.IsDir() {
			rep.untrackedUnread++
			continue
		}
		rep.untrackedBytes += info.Size()
		rep.top = append(rep.top, repoDoctorFile{path: rel, size: info.Size()})
	}
	sort.Slice(rep.top, func(i, j int) bool {
		if rep.top[i].size != rep.top[j].size {
			return rep.top[i].size > rep.top[j].size
		}
		return rep.top[i].path < rep.top[j].path // 同大小按路径定序 ⇒ 两跑逐字一致
	})
	if len(rep.top) > repoDoctorTopN {
		rep.top = rep.top[:repoDoctorTopN]
	}

	// ---- ③ 与远端的领先/落后（只读 rev-list · 不 fetch）----
	upOut, upErr := gitRunNoLock(top, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	switch {
	case upErr != nil:
		rep.upstreamNote = "本分支没配 upstream"
	case strings.TrimSpace(upOut) == "":
		rep.upstreamNote = "本分支的 upstream 名为空"
	default:
		rep.upstream = strings.TrimSpace(upOut)
		if out, err := gitRunNoLock(top, "rev-list", "--left-right", "--count", "HEAD...@{upstream}"); err == nil {
			left, right, ok := repoDoctorCountPair(out)
			if !ok {
				rep.upstreamNote = "`git rev-list --left-right --count` 输出解析不了：" + strings.TrimSpace(out)
			} else {
				rep.ahead, rep.behind = left, right
			}
		} else {
			rep.upstreamNote = "`git rev-list` 读不到：" + err.Error()
		}
	}

	// ---- ④ 遗留物（只数不删）----
	repoDoctorScanLeftovers(top, rep)

	return rep, nil
}

// repoDoctorStatus —— 解 porcelain v1 `-z`，把每一条分进 M / ?? / D / 其他（返回未跟踪件路径）。
//
// `-z` 形态：每条 `<XY> <PATH>\0`；`R`/`C` 条后面**紧跟一条** `原路径\0`（要多吃一格，否则错位）。
func repoDoctorStatus(out string, rep *repoDoctorReport) []string {
	var untracked []string
	i := 0
	for i < len(out) {
		// 逐条切：到下一个 NUL 为止（末条可能没有结尾 NUL）。
		j := strings.IndexByte(out[i:], 0)
		var ent string
		if j < 0 {
			ent = out[i:]
			i = len(out)
		} else {
			ent = out[i : i+j]
			i += j + 1
		}
		if len(ent) < 4 {
			continue
		}
		xy, path := ent[:2], ent[3:]
		if xy[0] == 'R' || xy[0] == 'C' {
			// 多吃一格原路径（`-z` 下它是一条独立 NUL 段）。
			if k := strings.IndexByte(out[i:], 0); k >= 0 {
				i += k + 1
			} else {
				i = len(out)
			}
		}
		switch {
		case xy == "??":
			rep.untracked++
			untracked = append(untracked, path)
		case strings.ContainsRune(xy, 'D'):
			rep.deleted++
		case strings.ContainsRune(xy, 'M'):
			rep.modified++
		default:
			rep.other++
		}
	}
	return untracked
}

// repoDoctorCountPair —— 解 `git rev-list --left-right --count` 的 `<左>\t<右>`（左=ahead · 右=behind）。
func repoDoctorCountPair(out string) (int, int, bool) {
	f := strings.Fields(out)
	if len(f) != 2 {
		return 0, 0, false
	}
	l, err1 := strconv.Atoi(f[0])
	r, err2 := strconv.Atoi(f[1])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return l, r, true
}

// repoDoctorScanLeftovers —— 走一遍工作树数四类遗留物（**只数不删** · 跳过 `repoDoctorSkipDirs`）。
//
// 读不进的目录 ⇒ `leftoverUnread` +1（输出里明写「可能漏」，✗ 当 0）。
func repoDoctorScanLeftovers(top string, rep *repoDoctorReport) {
	skip := map[string]bool{}
	for _, d := range repoDoctorSkipDirs {
		skip[d] = true
	}
	_ = filepath.WalkDir(top, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				rep.leftoverUnread++
			}
			return nil // 单点读不到不中断整趟（照实计数，不当 0）
		}
		if d.IsDir() {
			if path != top && skip[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		base := d.Name()
		for _, pat := range repoDoctorLeftoverPats {
			if ok, _ := filepath.Match(pat, base); ok {
				rep.leftovers[pat]++
				rep.leftoversTotal++
				break
			}
		}
		return nil
	})
}

// repoDoctorPrint —— 人面五格（stdout · 一行一格，模型可直接贴）。
func repoDoctorPrint(w io.Writer, r *repoDoctorReport) {
	fmt.Fprintf(w, "zerg repo doctor · 仓体检（只读 · 不写盘 / 不建索引 / 不 fetch）· 仓 %s\n", r.root)

	// ① 分支 + HEAD + 脏没脏（M / ?? / D 分列）
	tree := repoDoctorVerdictClean
	if r.dirtyTotal() > 0 {
		tree = fmt.Sprintf("脏（M %d · ?? %d · D %d · 其他 %d）", r.modified, r.untracked, r.deleted, r.other)
	}
	head := r.head
	if r.headNote != "" {
		head = r.head + "（" + r.headNote + "）"
	}
	fmt.Fprintf(w, "1) 分支 %s · HEAD %s · 树 %s\n", r.branch, head, tree)

	// ② 未跟踪件总字节 + 最大 3 件
	if r.untracked == 0 {
		fmt.Fprintf(w, "2) 未跟踪 0 件 · 共 0 字节\n")
	} else {
		fmt.Fprintf(w, "2) 未跟踪 %d 件 · 共 %d 字节（%s）", r.untracked, r.untrackedBytes, repoDoctorBytes(r.untrackedBytes))
		if r.untrackedUnread > 0 {
			fmt.Fprintf(w, " · 读不到 %d 件（字节数可能偏小）", r.untrackedUnread)
		}
		fmt.Fprintf(w, "｜最大 %d：", repoDoctorTopN)
		for i, f := range r.top {
			if i > 0 {
				fmt.Fprintf(w, " · ")
			}
			fmt.Fprintf(w, "%s（%d 字节）", f.path, f.size)
		}
		if len(r.top) < repoDoctorTopN {
			fmt.Fprintf(w, " · 只有 %d 件", len(r.top))
		}
		fmt.Fprintln(w)
	}

	// ③ 与远端的领先/落后（现读 · 未 fetch）
	if r.upstreamNote != "" {
		fmt.Fprintf(w, "3) 远端 %s —— %s（判不了 ≠ 同步 · `git rev-list --left-right --count` 现读 · 未 fetch · 不联网）\n",
			repoDoctorJudgementAbsent, r.upstreamNote)
	} else {
		fmt.Fprintf(w, "3) 远端 %s · 领先 %d / 落后 %d（`git rev-list --left-right --count` 现读 · 未 fetch · 不联网 · 不含远端新提交）\n",
			r.upstream, r.ahead, r.behind)
	}

	// ④ 遗留物（只数不删）
	parts := make([]string, 0, len(repoDoctorLeftoverPats))
	for _, pat := range repoDoctorLeftoverPats {
		parts = append(parts, fmt.Sprintf("%s %d", pat, r.leftovers[pat]))
	}
	fmt.Fprintf(w, "4) 遗留物：%s（共 %d 件 · 只数不删 · 跳过 %s）\n",
		strings.Join(parts, " · "), r.leftoversTotal, strings.Join(repoDoctorSkipDirs, "/"))
	if r.leftoverUnread > 0 {
		fmt.Fprintf(w, "   扫不进 %d 个目录 ⇒ 本格可能漏（不当 0）\n", r.leftoverUnread)
	}

	// ⑤ 一眼结论
	fmt.Fprintf(w, "5) 结论：%s\n", r.verdict())
}

// repoDoctorRow —— `--json` 的一行（键 = `repoDoctorFields`；值一律字符串，判不了就照写「判不了」）。
func repoDoctorRow(r *repoDoctorReport) map[string]string {
	ahead, behind := strconv.Itoa(r.ahead), strconv.Itoa(r.behind)
	if r.upstreamNote != "" {
		ahead, behind = repoDoctorJudgementAbsent, repoDoctorJudgementAbsent
	}
	tops := make([]string, 0, len(r.top))
	for _, f := range r.top {
		tops = append(tops, fmt.Sprintf("%s:%d", f.path, f.size))
	}
	lo := make([]string, 0, len(repoDoctorLeftoverPats))
	for _, pat := range repoDoctorLeftoverPats {
		lo = append(lo, fmt.Sprintf("%s:%d", pat, r.leftovers[pat]))
	}
	up := r.upstream
	if up == "" {
		up = repoDoctorJudgementAbsent
	}
	return map[string]string{
		"branch":          r.branch,
		"head":            r.head,
		"dirty":           strconv.Itoa(r.dirtyTotal()),
		"modified":        strconv.Itoa(r.modified),
		"untracked":       strconv.Itoa(r.untracked),
		"deleted":         strconv.Itoa(r.deleted),
		"other":           strconv.Itoa(r.other),
		"untracked_bytes": strconv.FormatInt(r.untrackedBytes, 10),
		"untracked_top":   strings.Join(tops, ","),
		"upstream":        up,
		"ahead":           ahead,
		"behind":          behind,
		"leftovers":       strings.Join(lo, ","),
		"leftovers_total": strconv.Itoa(r.leftoversTotal),
		"verdict":         r.verdict(),
	}
}

// repoDoctorBytes —— 字节数的人面刻度（`0 B` / `1.5 KB` / `2.0 MB` …；整数原值另处照写，不四舍五入掉真值）。
func repoDoctorBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	f := float64(n) / 1024
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}
