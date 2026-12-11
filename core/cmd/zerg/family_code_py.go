// family_code_py.go —— `zerg code py`：Python 存量的只读清点（缺口 `GAP-20261026-03`）。
//
// 病（缺口逐字）：gate 面没有一条「清点存量」的命令 —— 要数 `.py` 还剩多少件、多少行、各归哪一批
// （publish / evals / wall / sandbox-probes / 门禁夹具…），只能手搓 `git ls-files '*.py' | wc -l`
// 加一遍 `wc -l`。手搓有三个坑：① 口径随手变（`git ls-files` 只看索引面，未跟踪件看不见；
// `find` 又会把 `node_modules` / `.venv` / `.git` 里的件一起数进来）；② 归类没有固定词表，
// 每次口头分组；③ 没有趋势锚 —— 上一笔读数只活在缺口正文里（原文 49 件 / 9334 行），
// 下一个人再来数时无从判断「多了还是少了」。
//
// 本命令把这三件事一次做掉：
//
//	· **扫工作树**（不是索引面）：tracked + 未跟踪都算，与 `code find` 的目录闸/件闸同一套
//	  （`codeScanSkipDirs` ∪ 点项规则 ∪ `codeScanSkipFile`，✗ 不另抄第二份 —— 两处口径一旦
//	  分家就必然漂）；
//	· **行数 = `\n` 个数**（与 `wc -l` 同口径 —— 缺尾换行的最后一行不计，读数才和手搓对得上）；
//	· **归类 = 固定词表**（`cpyAreaTable`：先匹配先赢，落不进表的一律「仓内·其他」，✗ 不猜）；
//	· **趋势 = 冻结基线**（`scripts/gates/py-residue-baseline.json`，只有全仓面才比 ——
//	  子面（`--path`）与基线不同尺，不硬比）。
//
// ★ 只读（L0）：零写盘、零建目录、不改件；测试 `TestCodePyReadOnly` 用整树快照钉住。
//
// 面：`zerg code py [--path <件或目录>] [--root <仓根>] [--full] [--limit <N>] [--json <字段>] [--fail-on-hit]`
//
//	· 默认面：按**目录**聚合（一行一个目录：area / path / files / lines / bytes / share）；
//	· `--full`：**逐件**明细（files 恒 1）—— 两种面同一套字段，✗ 不留空列装「不适用」；
//	· `--limit N`：行数硬上限（真裁了才置 `truncated`，并在 stderr 与 `meta.truncated_detail` 说清）。
//
// 退码：`0` 出读数（含存量 >0 —— 默认不红）· `1` 给了 `--fail-on-hit` 且存量 >0（供 CI 棘轮）·
// `2` 用法错（`--path`/`--root` 不存在、出仓、`--limit` 非法、未知旗标、未知字段）·
// `8` 判不了（仓根解析不到 / 目录扫不动 / 有 `.py` 件读不了 ⇒ 不给结论）。
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// cpyFields —— `--json` 的字段表（K1：机器面先定）。与命令树 `fields:` 逐名同源（门58 对拍面）。
var cpyFields = []string{"area", "path", "files", "lines", "bytes", "share"}

// cpyBaselineRel —— 趋势基线件（冻结读数 · 只读）。
//
// 口径：它**不是门禁阈值**，只是「上一笔人面读数」的落点 —— 本命令只报差、不因此改退码
// （退码由 `--fail-on-hit` 单独决定）。件缺失 ⇒ 不报趋势（缺席不是「零差」）。
const cpyBaselineRel = "scripts/gates/py-residue-baseline.json"

// cpyAreaTable —— 归属面词表：**前缀 → 标签**，数组序 = 判序（先匹配先赢）。
//
// 为什么按目录前缀而不是按件名猜：缺口原文的「归类」就是按批走的（publish / evals / wall /
// sandbox-probes / 变异夹具），批与目录一一对应；按件名猜（`test_*.py` ⇒ 测试）会把
// `scripts/sandbox-probes/preflight.py` 这类探针误归进测试面。落不进表的一律「仓内·其他」。
var cpyAreaTable = []struct {
	prefix string
	label  string
	// batch：缺口正文点名、要进「Go 化任务单」的批；`脚本·其他` 是兜底面，不是批
	// （兜底面不参与「批掉出任务单」的点名 —— 否则每次都刷一行噪声）。
	batch bool
}{
	{"publish/", "发布链", true},
	{"scripts/evals/", "评测面", true},
	{"scripts/wall/", "墙测面", true},
	{"scripts/sandbox-probes/", "沙箱探针", true},
	{"scripts/gates/", "门禁夹具", true},
	{"scripts/", "脚本·其他", false},
}

// cpyAreaOf —— 一件（或一个目录）的归属面。入参是仓相对路径（`/` 分隔）。
func cpyAreaOf(rel string) string {
	for _, a := range cpyAreaTable {
		if strings.HasPrefix(rel, a.prefix) {
			return a.label
		}
	}
	return "仓内·其他"
}

// cpyItem —— 一件 `.py` 的读数。
type cpyItem struct {
	Area  string
	Path  string // 仓相对（`/` 分隔）
	Dir   string // 父目录（仓相对 · 根目录记 "."）
	Lines int64
	Bytes int64
}

// cpyRow —— 输出的一行：默认面（目录聚合）与 `--full`（逐件）**同一套字段**。
//
//	· 目录面：Path = 目录（带尾 `/`）· Files = 该目录件数；
//	· 逐件面：Path = 件（仓相对）· Files 恒 1。
//
// 两种面都不留空列 —— 「不适用的列写 0」与「没读到写 0」在机器面不可分辨，本命令不做那件事。
type cpyRow struct {
	Area  string
	Path  string
	Files int
	Lines int64
	Bytes int64
	Share float64 // 行数占全跑的比例（百分数 · 一位小数）
}

// cpyResolveRoot —— 根判据与 `code const-dup` **同一条**（`--root` 显式给了就用它，否则走
// `codeRepoRoot()` 的仓根解析）。只做转发、不另写一份，避免同族两套根口径。
func cpyResolveRoot(inv *invocation) string { return ccdResolveRoot(inv) }

// cpyCountLines —— 数一件的 `\n` 个数（= `wc -l` 口径）。
//
// 流式读（64KB 一块）：清点命令不该因为一件大 `.py` 就把整件读进内存。
func cpyCountLines(p string) (int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 64<<10)
	var n int64
	buf := make([]byte, 64<<10)
	for {
		c, rerr := br.Read(buf)
		for i := 0; i < c; i++ {
			if buf[i] == '\n' {
				n++
			}
		}
		if rerr == io.EOF {
			return n, nil
		}
		if rerr != nil {
			return n, rerr
		}
	}
}

// cpyBase —— 冻结基线件的形状。
//
//	· `total_files` / `total_lines`：缺口立案时的全仓读数（趋势的主尺）；
//	· `by_area`：**只有行数** —— 缺口正文只给了五批行数（publish 2580 / evals 1343 /
//	  wall 895 / sandbox-probes 756 / 变异夹具 674），件数当时没记。缺的格不猜：没有的批不出差。
//
// 它不是阈值：本命令只报差，退码由 `--fail-on-hit` 单独决定。
type cpyBase struct {
	TotalFiles int    `json:"total_files"`
	TotalLines int64  `json:"total_lines"`
	Source     string `json:"source"`
	ByArea     map[string]struct {
		Lines int64 `json:"lines"`
	} `json:"by_area"`
}

// cpyLoadBaseline —— 读基线件。返回 (基线, 读不动的判词)；件不存在 ⇒ (nil, "")。
//
// ★ 只有「件在但读不动」才出判词 —— 缺席是合法状态（新仓、子面夹具），不是错。
func cpyLoadBaseline(root string) (*cpyBase, string) {
	p := filepath.Join(root, filepath.FromSlash(cpyBaselineRel))
	raw, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ""
		}
		return nil, err.Error()
	}
	var b cpyBase
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err.Error()
	}
	if b.TotalFiles <= 0 && b.TotalLines <= 0 {
		return nil, "件里没有 total_files / total_lines"
	}
	return &b, ""
}

func cmdCodePy(inv *invocation, stdout, stderr io.Writer) int {
	if bad := foreignFlag(inv, "--path", "--root", "--full", "--limit", "--fail-on-hit"); bad != "" {
		// 与同族只读命令逐字同一种拒法（只打判词、不 setErr —— 机器面用法错由 dispatch 兜）。
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}
	// ★ 两种「根取不到」分开报（照 `code const-dup` 的同一口径）：`--root` 给了却不是目录 ⇒
	//   用法错 2；复算仓根解析不到 ⇒ 判不了 8。detail 一律用仓内既有字面量（门⑤）。
	root := cpyResolveRoot(inv)
	if root == "" {
		if strings.TrimSpace(inv.flagVal("--root")) != "" {
			inv.setErr("usage", "path_not_dir", "--root 不是目录")
			fmt.Fprintf(stderr, "%s: `--root` 给的不是一个目录 ⇒ 退码 2\n", progName)
			return exitUsage
		}
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 数不了存量（不给结论 · 退码 8）\n", progName)
		return exitBlocked
	}

	// 扫描面：不给 `--path` ⇒ 整仓（本命令的主用法）；给了 ⇒ 那一件/那一个目录。
	sub := strings.TrimSpace(inv.flagVal("--path"))
	base := root
	if sub != "" {
		base = filepath.Clean(filepath.FromSlash(sub))
		if !filepath.IsAbs(base) {
			base = filepath.Join(root, filepath.FromSlash(sub))
		}
		// 仓外不给扫：`--path` 是**这一仓**的子面，换树请用 `--root`（两把旋钮各管一件事）。
		if !pathWithinDir(root, base) {
			inv.setErr("usage", "path_outside_repo", "--path 出仓")
			fmt.Fprintf(stderr, "%s: --path 出仓了（%s 不在 %s 下）⇒ 退码 2（换树用 --root）\n", progName, sub, root)
			return exitUsage
		}
	}
	st, statErr := os.Stat(base)
	if statErr != nil || (!st.IsDir() && !st.Mode().IsRegular()) {
		inv.setErr("usage", "path_not_dir", "--path 既不是件也不是目录")
		fmt.Fprintf(stderr, "%s: --path 指的既不是件也不是目录：%s ⇒ 退码 2\n", progName, sub)
		return exitUsage
	}
	// 点名单件 ⇒ 默认面也只出**那一件**（把它摊成「父目录一行」会让人以为扫了整个目录）。
	single := !st.IsDir()

	// `--limit` 判在扫之前（坏值不扫一个件）；默认无上限 —— 清点是**全量**面，不该悄悄截。
	limit := 0
	if lim := strings.TrimSpace(inv.flagVal("--limit")); lim != "" {
		n, lerr := strconv.Atoi(lim)
		if lerr != nil || n <= 0 {
			inv.setErr("usage", "bad_limit", "--limit 非法")
			fmt.Fprintf(stderr, "%s: --limit 必须是正整数（得到 %q）⇒ 退码 2\n", progName, lim)
			return exitUsage
		}
		limit = n
	}

	// 路径一律按仓根相对（跨批可比 · 与 `code find` 同一种出法）。
	relBase := root

	items := []cpyItem{}
	skippedDir, skippedHidden := 0, 0
	unreadable := []string{}
	denied := []string{}
	if walkErr := filepath.Walk(base, func(p string, info os.FileInfo, werr error) error {
		if werr != nil {
			// 子目录/单件走不进去（权限、坏链接…）⇒ **记下来**：跳过 = 清点面残缺，
			// 不是「那里没有件」。根错由 walkErr 单独接。
			rel, rerr := filepath.Rel(relBase, p)
			if rerr != nil {
				rel = p
			}
			denied = append(denied, filepath.ToSlash(rel))
			return nil
		}
		if info.IsDir() {
			// 扫描根自己即便叫 `.foo` 也照扫（显式点名 ⇒ 尊重点名）；子目录走同一套目录闸。
			if p != base {
				dotDir := strings.HasPrefix(info.Name(), ".") && !codeScanKeepDots[info.Name()]
				if codeScanSkipDirs[info.Name()] || dotDir {
					skippedDir++
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil // 符号链接/设备件不算存量（会与真件重复计数）
		}
		if strings.ToLower(filepath.Ext(p)) != ".py" {
			return nil
		}
		// 件级闸与 `code find` 同一条（点件默认不进码面：`.env` 一类凭据件的邻居）。
		if codeScanSkipFile(root, p) {
			skippedHidden++
			return nil
		}
		rel, rerr := filepath.Rel(relBase, p)
		if rerr != nil {
			rel = p
		}
		rel = filepath.ToSlash(rel)
		n, cerr := cpyCountLines(p)
		if cerr != nil {
			unreadable = append(unreadable, rel)
			return nil
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		if dir == "" {
			dir = "."
		}
		items = append(items, cpyItem{
			Area:  cpyAreaOf(rel),
			Path:  rel,
			Dir:   dir,
			Lines: n,
			Bytes: info.Size(),
		})
		return nil
	}); walkErr != nil {
		inv.setErr("blocked", "walk_failed", "扫不动")
		fmt.Fprintf(stderr, "%s: 扫不动（%v）⇒ 不给结论（退码 8）\n", progName, walkErr)
		return exitBlocked
	}

	totalLines, totalBytes := int64(0), int64(0)
	for _, it := range items {
		totalLines += it.Lines
		totalBytes += it.Bytes
	}
	shareOf := func(n int64) float64 {
		if totalLines == 0 {
			return 0
		}
		return float64(n) * 100 / float64(totalLines)
	}

	var rows []cpyRow
	if inv.full || single {
		// 逐件面：一行一件（files 恒 1）。
		for _, it := range items {
			rows = append(rows, cpyRow{Area: it.Area, Path: it.Path, Files: 1, Lines: it.Lines, Bytes: it.Bytes, Share: shareOf(it.Lines)})
		}
	} else {
		// 目录面：按父目录聚合（同一目录的件必属同一归属面 —— 面词表就是按目录前缀切的）。
		type agg struct {
			area  string
			lines int64
			bytes int64
			files int
		}
		byDir := map[string]*agg{}
		for _, it := range items {
			a := byDir[it.Dir]
			if a == nil {
				a = &agg{area: cpyAreaOf(it.Dir + "/")}
				byDir[it.Dir] = a
			}
			a.files++
			a.lines += it.Lines
			a.bytes += it.Bytes
		}
		for dir, a := range byDir {
			p := dir
			if dir != "." {
				p = dir + "/"
			}
			rows = append(rows, cpyRow{Area: a.area, Path: p, Files: a.files, Lines: a.lines, Bytes: a.bytes, Share: shareOf(a.lines)})
		}
	}
	// 定序：行数降序（存量先看大的），同量按路径字典序（✗ 让 map 序决定输出）。
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Lines != rows[j].Lines {
			return rows[i].Lines > rows[j].Lines
		}
		return rows[i].Path < rows[j].Path
	})

	totalRows := len(rows)
	cut := false
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
		cut = true
	}

	// 趋势：只有**全仓面**才与基线比（子面与全仓基线不同尺）。
	var bl *cpyBase
	if sub == "" {
		b, why := cpyLoadBaseline(root)
		if why != "" {
			fmt.Fprintf(stderr, "%s: 基线件读不动（%s：%s）⇒ 本跑不报趋势\n", progName, cpyBaselineRel, why)
			inv.warnf("基线件读不动：%s", cpyBaselineRel)
		}
		bl = b
	}

	// 人面摘要（机器面只进 stderr —— stdout 的包封一个字节不动）。
	fmt.Fprintf(stderr, "%s: 扫了 %d 件 .py · %d 行 · %d 字节 · 归 %d 行（%s）",
		progName, len(items), totalLines, totalBytes, len(rows), cpyFaceName(inv, single))
	if skippedDir > 0 {
		fmt.Fprintf(stderr, " · 跳过闸内目录 %d 个", skippedDir)
	}
	if skippedHidden > 0 {
		fmt.Fprintf(stderr, " · 跳过点件 %d 个", skippedHidden)
	}
	fmt.Fprintln(stderr)
	if len(items) == 0 {
		fmt.Fprintf(stderr, "%s: 该面没有 .py 件 —— 这不是错，是「没有」（退码 0）\n", progName)
	}
	if bl != nil {
		fmt.Fprintf(stderr, "%s: 趋势 vs %s（%d 件 / %d 行）：%s 件 · %s 行\n",
			progName, cpyBaselineRel, bl.TotalFiles, bl.TotalLines,
			cpySigned(len(items)-bl.TotalFiles), cpySigned64(totalLines-bl.TotalLines))
		if len(bl.ByArea) > 0 {
			now := map[string]int64{}
			for _, it := range items {
				now[it.Area] += it.Lines
			}
			parts := make([]string, 0, len(cpyAreaTable))
			// missing：「批」在基线里没记 —— 不出差（缺席不是 0），但必须**点名**：
			// 静默略过就等于「这一批从 Go 化任务单上掉下去也没人看见」，正是缺口
			// `GAP-20261026-03` 要防的东西（evals / wall 两批必须一直在单上）。
			missing := make([]string, 0, len(cpyAreaTable))
			for _, a := range cpyAreaTable {
				if !a.batch {
					continue // 兜底面（脚本·其他）不是批，不进任务单
				}
				b, ok := bl.ByArea[a.label]
				if !ok {
					missing = append(missing, a.label)
					continue
				}
				parts = append(parts, fmt.Sprintf("%s %s 行", a.label, cpySigned64(now[a.label]-b.Lines)))
			}
			if len(parts) > 0 {
				fmt.Fprintf(stderr, "%s: 按批趋势：%s\n", progName, strings.Join(parts, " · "))
			}
			if len(missing) > 0 {
				fmt.Fprintf(stderr, "%s: 未入任务单（基线 %s 里没这一批 ⇒ 不计差、也不是 0）：%s\n",
					progName, cpyBaselineRel, strings.Join(missing, " · "))
			}
		}
	}
	if cut {
		// 真裁了 ⇒ 三件同批（块D `K-1`/`K-6` 形状 · 与 `code find` 逐字同规）：
		// 布尔 + 一条「已裁 N 行」（N 与 `dropped_items` 同一局部量）+ `meta.truncated_detail` 四键。
		dropped := totalRows - len(rows)
		inv.markTruncated()
		inv.warnf("已裁 %d 行（code py 一页 %d 行 / 真命中 %d 行）", dropped, len(rows), totalRows)
		inv.metaAddJSON("truncated_detail", fmt.Sprintf(
			`{"cut_from":"tail","kept_items":%d,"dropped_items":%d,"total_items":%d}`,
			len(rows), dropped, totalRows))
		fmt.Fprintf(stderr, "%s: --limit %d 只列前 %d 行（共 %d 行 —— 真裁了，不是全量）\n",
			progName, limit, len(rows), totalRows)
	}

	if inv.jsonGiven {
		if r := requireFields(inv, stderr); r != exitOK {
			return r
		}
		for _, f := range inv.fields {
			if !cpyFieldKnown(f) {
				inv.setErr("usage", "json_field_unknown:"+f, fmt.Sprintf("未知字段 %q", f))
				return reportBadField(stderr, inv.path, f)
			}
		}
		cmd := find(inv.path)
		if cmd == nil {
			return exitUsage
		}
		objs := make([]string, 0, len(rows))
		for _, r := range rows {
			objs = append(objs, r.cpyJSONObj(inv.fields))
		}
		scope := "."
		if r, err := filepath.Rel(relBase, base); err == nil {
			scope = filepath.ToSlash(r)
			if scope == "" {
				scope = "."
			}
		}
		inv.metaAddJSON("scope", jstr(scope))
		inv.metaAddJSON("total_files", strconv.Itoa(len(items)))
		inv.metaAddJSON("total_lines", strconv.FormatInt(totalLines, 10))
		inv.metaAddJSON("total_bytes", strconv.FormatInt(totalBytes, 10))
		inv.metaAddStr("face", cpyFaceName(inv, single))
		if bl != nil {
			inv.metaAddJSON("baseline_files", strconv.Itoa(bl.TotalFiles))
			inv.metaAddJSON("baseline_lines", strconv.FormatInt(bl.TotalLines, 10))
			inv.metaAddJSON("delta_files", strconv.Itoa(len(items)-bl.TotalFiles))
			inv.metaAddJSON("delta_lines", strconv.FormatInt(totalLines-bl.TotalLines, 10))
			inv.metaAddStr("baseline_source", cpyBaselineRel)
			if len(bl.ByArea) > 0 {
				ba := make(map[string]int64, len(bl.ByArea))
				for k, v := range bl.ByArea {
					ba[k] = v.Lines
				}
				if raw, err := json.Marshal(ba); err == nil {
					inv.metaAddJSON("baseline_by_area_lines", string(raw))
				}
			}
		}
		emitEnvelopeWith(stdout, cmd, "["+strings.Join(objs, ",")+"]", len(rows), inv)
	} else {
		fmt.Fprintln(stdout, "area\tpath\tfiles\tlines\tbytes\tshare")
		for _, r := range rows {
			fmt.Fprintf(stdout, "%s\t%s\t%d\t%d\t%d\t%.1f%%\n",
				r.Area, r.Path, r.Files, r.Lines, r.Bytes, r.Share)
		}
	}

	// 扫面残缺（有件读不了 / 有目录进不去）⇒ 本跑的总数不可信：照列已读部分，
	// 但**不给结论**（退码 8），并逐条点名。
	if len(unreadable) > 0 || len(denied) > 0 {
		shown := append(append([]string{}, unreadable...), denied...)
		if len(shown) > 5 {
			shown = shown[:5]
		}
		inv.setErr("blocked", "walk_failed", "有 .py 件读不了或有目录进不去")
		inv.warnf("扫面残缺：%d 件 .py 读不了 · %d 个路径进不去（%s）",
			len(unreadable), len(denied), strings.Join(shown, " · "))
		fmt.Fprintf(stderr, "%s: 扫面残缺（%d 件读不了 · %d 个路径进不去：%s）⇒ 总数不可信，不给结论（退码 8）\n",
			progName, len(unreadable), len(denied), strings.Join(shown, " · "))
		return exitBlocked
	}
	if len(items) > 0 && inv.hasFlag("--fail-on-hit") {
		fmt.Fprintf(stderr, "%s: 存量 %d 件 ⇒ `--fail-on-hit` 生效（退码 1 · 供 CI 棘轮）\n", progName, len(items))
		return exitFail
	}
	return exitOK
}

// cpyFaceName —— 本跑是哪一种面（人面摘要与 `meta.face` 的**同一条真源**）。
func cpyFaceName(inv *invocation, single bool) string {
	if inv != nil && inv.full {
		return "逐件面"
	}
	if single {
		return "单件面"
	}
	return "目录聚合面"
}

// cpyFieldKnown —— `--json` 字段是否在登记面（与命令树 `fields:` 同一份 `cpyFields`）。
func cpyFieldKnown(f string) bool {
	for _, x := range cpyFields {
		if x == f {
			return true
		}
	}
	return false
}

// cpyJSONObj —— 一行的机器面：**只投影点名的格**，数值是真数字（不是字符串）。
func (r cpyRow) cpyJSONObj(fields []string) string {
	var b strings.Builder
	b.WriteString("{")
	n := 0
	put := func(k, raw string) {
		if n > 0 {
			b.WriteString(",")
		}
		b.WriteString(jstr(k))
		b.WriteString(":")
		b.WriteString(raw)
		n++
	}
	for _, f := range fields {
		switch f {
		case "area":
			put("area", jstr(r.Area))
		case "path":
			put("path", jstr(r.Path))
		case "files":
			put("files", strconv.Itoa(r.Files))
		case "lines":
			put("lines", strconv.FormatInt(r.Lines, 10))
		case "bytes":
			put("bytes", strconv.FormatInt(r.Bytes, 10))
		case "share":
			put("share", strconv.FormatFloat(r.Share, 'f', 1, 64))
		}
	}
	b.WriteString("}")
	return b.String()
}

// cpySigned / cpySigned64 —— 趋势差值的带号写法（`+1` / `-3` / `0`；零不写 `+0`）。
func cpySigned(n int) string {
	if n > 0 {
		return "+" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func cpySigned64(n int64) string {
	if n > 0 {
		return "+" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}
