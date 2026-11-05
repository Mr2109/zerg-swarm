// parity_compare.go —— 比较器 `publish/parity-compare.py`（364 行）的 **Go 真搬**。
//
// 为什么有这件（M2 · AlltoGo · 第一批 · 粒 3）：
//
//	`zerg publish verify`（`family_publish_verify_native.go`）的主对拍 ＋ 四条负例控制全走这件；
//	它同时是「两器产出一致性」的唯一判据。纯标准库、零联网、零兄弟 py 依赖（**仅 `--repo` 档例外**）、
//	输入 = 两棵树 + 契约档 ⇒ 输出完全确定性 ⇒ 适合做逐字对拍。
//
// 口径差（逐一声明）：
//
//	① `--repo` 档（追加「过滤口径对账」）**真搬**：判定面只有 6 行 `excluded()`（噪声后缀/目录 +
//	   excludes 表），纯数据、无 Python 生态依赖 ⇒ 直接照抄成 `ppcExcluded()`。★ 不加载
//	   `check-history-secrets.py`（py 半已退役 · 盘上不在）与 `mirror-public-lib.py`：两态判定逐字同构。
//	② `git()` 失败：py 抛 `SystemExit("✗ git … 失败（…）：…")` ⇒ stderr ＋ rc=1；本件同文案同退码。
//	③ 非 UTF-8 路径名：py `decode("utf-8","surrogateescape")` 能读出「代理对」串；Go 侧按原始字节转
//	   串（✗ 不造 UTF-8 非法串）—— 仅在路径名本身非 UTF-8 时影响显示，判据（集合/blob sha）不受影响。
//	④ argparse：支持全名旗标与 `--k=v`；**不支持**前缀缩写（与 py 原件同用的都是全名）。
//
// 入口：`parityCompareMain(stdout, stderr, argv)` · argv = 旗标段（不含命令名）。
package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const ppcProg = "parity-compare.py"

const ppcUsage = `usage: parity-compare.py [-h] --old OLD --new NEW [--old-ref OLD_REF]
                         [--new-ref NEW_REF] [--contract CONTRACT]
                         [--repo REPO] [--private-ref PRIVATE_REF]
                         [--json JSON_OUT]
`

const ppcHelpText = ppcUsage + `
两器产出一致性比较器

optional arguments:
  -h, --help            show this help message and exit
  --old OLD             旧压平发布器的产出目录（git 仓）
  --new NEW             镜像器的产出目录（git 仓）
  --old-ref OLD_REF
  --new-ref NEW_REF
  --contract CONTRACT
  --repo REPO           私有仓路径（给了就追加「过滤口径对账」）
  --private-ref PRIVATE_REF
  --json JSON_OUT
`

// ppcKinds —— 契约允许的 kind 闭集（逐字同 py）。
var ppcKinds = []string{"only_old", "only_new", "content", "mode", "drop_mismatch", "any"}

const ppcMaxPathsPerRule = 20

// ppcArgs —— 旗标面。
type ppcArgs struct {
	old        string
	newDir     string
	oldRef     string
	newRef     string
	contract   string
	repo       string
	privateRef string
	jsonOut    string
}

// ppcEntry —— 一条路径的 (mode, blob_sha)。
type ppcEntry struct {
	Mode string
	Blob string
}

// ppcRule —— 契约一行。
type ppcRule struct {
	Line    int
	Pattern string
	Kind    string
	Why     string
}

// ppcDiff —— 一处差异。
type ppcDiff struct {
	Path string
	Kind string
	Old  *ppcEntry
	New  *ppcEntry
	Rule *ppcRule
}

// parityCompareMain —— 入口。
func parityCompareMain(stdout, stderr io.Writer, argv []string) int {
	return parityCompareRun(repoRoot(), stdout, stderr, argv)
}

// ppcParseArgs —— argparse 等价（全名 · `--k v` / `--k=v`）。
func ppcParseArgs(stdout, stderr io.Writer, argv []string, defaultContract string) (ppcArgs, int, bool) {
	a := ppcArgs{oldRef: "HEAD", newRef: "refs/heads/main", contract: defaultContract, privateRef: "HEAD"}
	seen := map[string]bool{}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "-h" || arg == "--help" {
			fmt.Fprint(stdout, ppcHelpText)
			return a, 0, true
		}
		name, val, hasVal := arg, "", false
		if strings.HasPrefix(arg, "--") {
			if k := strings.Index(arg, "="); k >= 0 {
				name, val, hasVal = arg[:k], arg[k+1:], true
			}
		}
		switch name {
		case "--old", "--new", "--old-ref", "--new-ref", "--contract", "--repo", "--private-ref", "--json":
		default:
			fmt.Fprint(stderr, ppcUsage)
			fmt.Fprintf(stderr, "%s: error: unrecognized arguments: %s\n", ppcProg, arg)
			return a, 2, true
		}
		if !hasVal {
			if i+1 >= len(argv) {
				fmt.Fprint(stderr, ppcUsage)
				fmt.Fprintf(stderr, "%s: error: argument %s: expected one argument\n", ppcProg, name)
				return a, 2, true
			}
			i++
			val = argv[i]
		}
		switch name {
		case "--old":
			a.old = val
		case "--new":
			a.newDir = val
		case "--old-ref":
			a.oldRef = val
		case "--new-ref":
			a.newRef = val
		case "--contract":
			a.contract = val
		case "--repo":
			a.repo = val
		case "--private-ref":
			a.privateRef = val
		case "--json":
			a.jsonOut = val
		}
		seen[name] = true
	}
	var missing []string
	for _, n := range []string{"--old", "--new"} {
		if !seen[n] {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		fmt.Fprint(stderr, ppcUsage)
		fmt.Fprintf(stderr, "%s: error: the following arguments are required: %s\n", ppcProg, strings.Join(missing, ", "))
		return a, 2, true
	}
	return a, 0, false
}

// ppcIsGitRepo —— `.git` 存在即算（目录 / gitfile 两态）。
func ppcIsGitRepo(d string) bool {
	_, err := os.Lstat(filepath.Join(d, ".git"))
	return err == nil
}

// ppcGitBytes —— `git -C repo <args>` 取原始 stdout；非零 ⇒ (nil, stderr)（调用方 fail-closed）。
func ppcGitBytes(repo string, args ...string) ([]byte, string, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		return nil, errb.String(), err
	}
	return []byte(out.String()), "", nil
}

// ppcGitFail —— py `git()` 的 SystemExit 文案（stderr ＋ rc=1）。
func ppcGitFail(stderr io.Writer, args []string, repo, errText string) {
	fmt.Fprintf(stderr, "✗ git %s 失败（%s）：%s\n", strings.Join(args, " "), repo, strings.TrimSpace(errText))
}

// ppcTreeMap —— `git ls-tree -r -z --full-tree` 的等价读法（含 ref 回退与非 git 仓分支）。
func ppcTreeMap(repo, ref string, refUsed map[string]string, stderr io.Writer) (map[string]ppcEntry, int) {
	if !ppcIsGitRepo(repo) {
		fmt.Fprintf(stderr, "  · %s 不是 git 仓（无 .git）⇒ 该侧改走文件系统等价读法（口径与 git ls-tree 对齐）\n", repo)
		refUsed[repo] = "（非 git 仓 · 文件系统读法）"
		return ppcFsTreeMap(repo), 0
	}
	// ref 存在性探针：不存在 ⇒ 回退 HEAD（默认分支名取决于 git 配置）。
	probe := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", ref)
	probe.Stdout = io.Discard
	probe.Stderr = io.Discard
	if probe.Run() != nil {
		fmt.Fprintf(stderr, "  · %s 里没有 %s ⇒ 回退 HEAD（默认分支名取决于 git 配置，判的是树不是分支名）\n", repo, ref)
		ref = "HEAD"
	}
	refUsed[repo] = ref
	raw, errText, err := ppcGitBytes(repo, "ls-tree", "-r", "-z", "--full-tree", ref)
	if err != nil {
		ppcGitFail(stderr, []string{"ls-tree", "-r", "-z", "--full-tree", ref}, repo, errText)
		return nil, 1
	}
	out := map[string]ppcEntry{}
	for _, tok := range strings.Split(string(raw), "\x00") {
		if tok == "" {
			continue
		}
		meta, path, ok := strings.Cut(tok, "\t")
		if !ok {
			continue
		}
		bits := strings.Fields(meta)
		if len(bits) >= 3 && bits[1] == "blob" {
			out[path] = ppcEntry{Mode: bits[0], Blob: bits[2]}
		}
	}
	return out, 0
}

// ppcFsTreeMap —— 普通文件树的等价读法（mode 100644/100755/120000 · blob = git blob sha1）。
func ppcFsTreeMap(root string) map[string]ppcEntry {
	out := map[string]ppcEntry{}
	_ = filepath.Walk(root, func(full string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if info.Name() == ".git" && full != root {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, full)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if info.Mode()&os.ModeSymlink != 0 {
			target, lerr := os.Readlink(full)
			if lerr != nil {
				return nil
			}
			out[rel] = ppcEntry{Mode: "120000", Blob: ppcBlobSHA([]byte(target))}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, rerr := os.ReadFile(full)
		if rerr != nil {
			return nil
		}
		mode := "100644"
		if info.Mode().Perm()&0o111 != 0 {
			mode = "100755"
		}
		out[rel] = ppcEntry{Mode: mode, Blob: ppcBlobSHA(data)}
		return nil
	})
	return out
}

// ppcBlobSHA —— git blob 对象名：sha1("blob <n>\0" + 内容)。
func ppcBlobSHA(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// ppcLoadContract —— 读契约（逐字同 py 的三类拒：字段不足 / 空字段 / 通配符 / kind 非法）。
func ppcLoadContract(path string, stderr io.Writer) ([]*ppcRule, int) {
	var rules []*ppcRule
	if path == "" {
		return rules, 0
	}
	if _, err := os.Stat(path); err != nil {
		return rules, 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return rules, 0
	}
	lineNo := 0
	for _, raw := range strings.Split(string(data), "\n") {
		lineNo++
		line := strings.TrimSuffix(raw, "\n")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			fmt.Fprintf(stderr, "✗ 契约第 %d 行字段不足（需 pattern<TAB>kind<TAB>理由）：%s\n", lineNo, ppcPyRepr(line))
			return nil, 1
		}
		pat, kind, why := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		if pat == "" || why == "" {
			fmt.Fprintf(stderr, "✗ 契约第 %d 行有空字段（pattern/理由必填）\n", lineNo)
			return nil, 1
		}
		if pat == "*" || pat == "*/*" || pat == "**" {
			fmt.Fprintf(stderr, "✗ 契约第 %d 行用通配符 %s 放行一切 —— 契约是例外清单，不是许可证\n", lineNo, ppcPyRepr(pat))
			return nil, 1
		}
		valid := false
		for _, k := range ppcKinds {
			if k == kind {
				valid = true
				break
			}
		}
		if !valid {
			fmt.Fprintf(stderr, "✗ 契约第 %d 行 kind=%s 非法（可用：%s）\n", lineNo, ppcPyRepr(kind), strings.Join(ppcKinds, "/"))
			return nil, 1
		}
		rules = append(rules, &ppcRule{Line: lineNo, Pattern: pat, Kind: kind, Why: why})
	}
	return rules, 0
}

// ppcFnmatchCase —— `fnmatch.fnmatchcase` 的等价翻译（`*` 跨 `/` · `?` 单字符 · `[seq]` 集合）。
func ppcFnmatchCase(name, pattern string) bool {
	re, err := regexp.Compile(ppcFnmatchRegexp(pattern))
	if err != nil {
		return false
	}
	return re.MatchString(name)
}

// ppcFnmatchRegexp —— 把 fnmatch 模式翻成正则（`*`→`.*` · `?`→`.` · `[!a]`→`[^a]`）。
func ppcFnmatchRegexp(pattern string) string {
	var b strings.Builder
	b.WriteString(`(?s)^`)
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			b.WriteString(`.*`)
		case '?':
			b.WriteString(`.`)
		case '[':
			j := i + 1
			if j < len(pattern) && (pattern[j] == '!' || pattern[j] == '^') {
				j++
			}
			if j < len(pattern) && pattern[j] == ']' {
				j++
			}
			for j < len(pattern) && pattern[j] != ']' {
				j++
			}
			if j >= len(pattern) {
				b.WriteString(`\[`)
				continue
			}
			inner := pattern[i+1 : j]
			if strings.HasPrefix(inner, "!") {
				inner = "^" + inner[1:]
			}
			b.WriteString("[")
			b.WriteString(inner)
			b.WriteString("]")
			i = j
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString(`$`)
	return b.String()
}

// ppcExplain —— 第一条命中（kind 相符或 any）的契约规则。
func ppcExplain(path, kind string, rules []*ppcRule) *ppcRule {
	for _, r := range rules {
		if (r.Kind == kind || r.Kind == "any") && ppcFnmatchCase(path, r.Pattern) {
			return r
		}
	}
	return nil
}

// ppcSortedKeys —— 字典序取键。
func ppcSortedKeys(m map[string]ppcEntry) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// parityCompareRun —— 真身（与 py `main()` 同序同文 · `--repo` 档 fail-closed）。
func parityCompareRun(root string, stdout, stderr io.Writer, argv []string) int {
	defaultContract := filepath.Join(root, "publish", "parity-contract.tsv")
	a, rc, done := ppcParseArgs(stdout, stderr, argv, defaultContract)
	if done {
		return rc
	}
	for _, d := range []string{a.old, a.newDir} {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			fmt.Fprintf(stdout, "✗ 目录不存在：%s\n", d)
			return 2
		}
	}

	rules, crc := ppcLoadContract(a.contract, stderr)
	if crc != 0 {
		return crc
	}
	refUsed := map[string]string{}
	oldTree, trc := ppcTreeMap(a.old, a.oldRef, refUsed, stderr)
	if trc != 0 {
		return trc
	}
	newTree, trc := ppcTreeMap(a.newDir, a.newRef, refUsed, stderr)
	if trc != 0 {
		return trc
	}

	// 差异：only_old → only_new → 共同路径（先 mode 后 content · 逐路径单条）。
	var diffs []ppcDiff
	for _, p := range ppcSortedKeys(oldTree) {
		if _, ok := newTree[p]; !ok {
			e := oldTree[p]
			diffs = append(diffs, ppcDiff{Path: p, Kind: "only_old", Old: &e})
		}
	}
	for _, p := range ppcSortedKeys(newTree) {
		if _, ok := oldTree[p]; !ok {
			e := newTree[p]
			diffs = append(diffs, ppcDiff{Path: p, Kind: "only_new", New: &e})
		}
	}
	var common []string
	for p := range oldTree {
		if _, ok := newTree[p]; ok {
			common = append(common, p)
		}
	}
	sort.Strings(common)
	for _, p := range common {
		o, n := oldTree[p], newTree[p]
		if o.Mode != n.Mode {
			oe, ne := o, n
			diffs = append(diffs, ppcDiff{Path: p, Kind: "mode", Old: &oe, New: &ne})
		} else if o.Blob != n.Blob {
			oe, ne := o, n
			diffs = append(diffs, ppcDiff{Path: p, Kind: "content", Old: &oe, New: &ne})
		}
	}

	explained := make([]ppcDiff, 0, len(diffs))
	unexplained := make([]ppcDiff, 0, len(diffs))
	for _, d := range diffs {
		d.Rule = ppcExplain(d.Path, d.Kind, rules)
		if d.Rule != nil {
			explained = append(explained, d)
		} else {
			unexplained = append(unexplained, d)
		}
	}

	// 契约「过度覆盖」护栏：kind=any 一条最多解释 20 个路径。
	var over []string
	for _, r := range rules {
		if r.Kind != "any" {
			continue
		}
		cnt := 0
		for _, d := range explained {
			if d.Rule == r {
				cnt++
			}
		}
		if cnt > ppcMaxPathsPerRule {
			over = append(over, fmt.Sprintf("契约第 %d 行 kind=any 解释了 %d 个路径（上限 %d）——请收窄 pattern",
				r.Line, cnt, ppcMaxPathsPerRule))
		}
	}

	fmt.Fprintf(stdout, "旧器树: %s@%s（%d 路径）\n", a.old, refUsed[a.old], len(oldTree))
	fmt.Fprintf(stdout, "镜像树: %s@%s（%d 路径）\n", a.newDir, refUsed[a.newDir], len(newTree))
	commonN := len(common)
	fmt.Fprintf(stdout, "共同路径: %d · 完全相同: %d · 差异: %d（契约内 %d / 契约外 %d）\n",
		commonN, commonN-len(diffs)+countDiffKind(diffs, "only_old")+countDiffKind(diffs, "only_new"),
		len(diffs), len(explained), len(unexplained))

	if len(explained) > 0 {
		fmt.Fprintf(stdout, "\n· 契约内已知差异（逐条给理由，不静默）：\n")
		for _, d := range explained {
			fmt.Fprintf(stdout, "    [%s] %s\n", d.Kind, d.Path)
			fmt.Fprintf(stdout, "        理由：%s（契约第 %d 行：pattern=%s kind=%s）\n", d.Rule.Why, d.Rule.Line, d.Rule.Pattern, d.Rule.Kind)
		}
	}

	// ── 过滤口径对账（`--repo` 档 · 逐字同 py 的 accounting 段）──────────────
	var accounting any
	if a.repo != "" {
		entries := ppcLoadLines(filepath.Join(root, "publish", "whitelist.txt"))
		exclSrc := filepath.Join(root, "publish", "excludes.txt")
		ex := ppcLoadLines(exclSrc)
		fmt.Fprintf(stdout, "  排除项（excludes.txt 单一真源）：抽到 %d 条（%s）\n", len(ex), exclSrc)
		if len(ex) == 0 {
			fmt.Fprintf(stderr, "✗ `publish/excludes.txt` 解析出 0 条活跃条目（%s 读不到 / 全注释）\n   ⇒ 过滤口径对账无牙（本该排除的件会被算作「未归因」/静默缩面）—— 拒绝出结论\n", exclSrc)
			return 2
		}
		src, srcRC := ppcTreeMap(a.repo, a.privateRef, refUsed, stderr)
		if srcRC != 0 {
			return srcRC
		}
		var applicable []string
		for _, p := range ppcSortedKeys(src) {
			hit := false
			for _, e := range entries {
				if strings.HasSuffix(e, "/") && strings.HasPrefix(p, e) {
					hit = true
					break
				}
			}
			if !hit {
				for _, e := range entries {
					if p == e {
						hit = true
						break
					}
				}
			}
			if hit {
				applicable = append(applicable, p)
			}
		}
		dropOld := ppcMinus(applicable, oldTree)
		dropNew := ppcMinus(applicable, newTree)
		reasons := map[string][]string{}
		reasonsOrder := []string{}
		union := map[string]bool{}
		for _, p := range dropOld {
			union[p] = true
		}
		for _, p := range dropNew {
			union[p] = true
		}
		unionKeys := make([]string, 0, len(union))
		for p := range union {
			unionKeys = append(unionKeys, p)
		}
		sort.Strings(unionKeys)
		for _, p := range unionKeys {
			r := ppcWhyDropped(p, ex)
			if _, ok := reasons[r]; !ok {
				reasonsOrder = append(reasonsOrder, r)
			}
			reasons[r] = append(reasons[r], p)
		}
		sort.Strings(reasonsOrder)
		unexplainedDrops := append([]string{}, reasons["未归因"]...)
		sort.Strings(unexplainedDrops)
		var mappedIn []string
		for _, p := range ppcSortedKeys(newTree) {
			if _, ok := src[p]; !ok {
				mappedIn = append(mappedIn, p)
			}
		}
		asym := ppcSymDiff(dropOld, dropNew)
		acc := ppcAccounting{
			WhitelistEntries: len(entries),
			Excludes:         nonNilStrings(ex),
			PrivatePaths:     len(src),
			Applicable:       len(applicable),
			DropOld:          len(dropOld),
			DropNew:          len(dropNew),
			DropAsymmetry:    nonNilStrings(asym),
			DropReasons:      ppcCountMap(reasonsOrder, reasons),
			UnexplainedDrops: nonNilStrings(unexplainedDrops),
			MappedIn:         len(mappedIn),
		}
		fmt.Fprintf(stdout, "\n· 过滤口径对账（两个发布器读的是**同一份**白名单与同一份 EXCLUDES）：\n")
		fmt.Fprintf(stdout, "    白名单条目: %d 条（publish/whitelist.txt）\n", len(entries))
		fmt.Fprintf(stdout, "    排除项:     %d 条（publish/excludes.txt —— 镜像器/压平器也解析这一份）\n", len(ex))
		fmt.Fprintf(stdout, "    私有仓 %s: %d 路径 ⇒ 白名单内 %d 路径\n", a.privateRef, len(src), len(applicable))
		fmt.Fprintf(stdout, "    未入公开面: 旧器 %d · 镜像器 %d · 不对称 %d\n", len(dropOld), len(dropNew), len(asym))
		for _, k := range reasonsOrder {
			fmt.Fprintf(stdout, "       · %-6d %s\n", len(reasons[k]), k)
		}
		fmt.Fprintf(stdout, "    覆盖映射进来（私有树无同名路径）: %d 条（publish/LICENSE→LICENSE 这类）\n", len(mappedIn))
		if len(asym) > 0 {
			for _, p := range asym {
				unexplained = append(unexplained, ppcDiff{Path: p, Kind: "drop_mismatch"})
			}
		}
		if len(unexplainedDrops) > 0 {
			fmt.Fprintf(stdout, "    ✗ 有 %d 条白名单内路径消失了却归不了因（前 10）：\n", len(unexplainedDrops))
			for i, p := range unexplainedDrops {
				if i >= 10 {
					break
				}
				fmt.Fprintf(stdout, "        %s\n", p)
			}
			for _, p := range unexplainedDrops {
				unexplained = append(unexplained, ppcDiff{Path: p, Kind: "drop_mismatch"})
			}
		}
		accounting = acc
	}

	ok := len(unexplained) == 0 && len(over) == 0
	if len(unexplained) > 0 {
		fmt.Fprintf(stdout, "\n✗ 契约外差异 %d 处 —— 两器产出**不一致**（不自动放行）：\n", len(unexplained))
		for i, d := range unexplained {
			if i >= 60 {
				break
			}
			switch d.Kind {
			case "only_old":
				fmt.Fprintf(stdout, "    - 只有旧器有: %s  mode=%s\n", d.Path, d.Old.Mode)
			case "only_new":
				fmt.Fprintf(stdout, "    + 只有镜像器有: %s  mode=%s\n", d.Path, d.New.Mode)
			case "mode":
				fmt.Fprintf(stdout, "    ~ 模式不同: %s  %s ≠ %s\n", d.Path, d.Old.Mode, d.New.Mode)
			case "content":
				fmt.Fprintf(stdout, "    ~ 内容不同: %s  blob %s ≠ %s\n", d.Path, d.Old.Blob[:ppcMinInt(12, len(d.Old.Blob))], d.New.Blob[:ppcMinInt(12, len(d.New.Blob))])
			default:
				fmt.Fprintf(stdout, "    ! 过滤口径不对称: %s\n", d.Path)
			}
		}
		if len(unexplained) > 60 {
			fmt.Fprintf(stdout, "    …（其余 %d 处省略）\n", len(unexplained)-60)
		}
	}
	if len(over) > 0 {
		fmt.Fprintf(stdout, "\n✗ 契约本身不合规：\n")
		for _, m := range over {
			fmt.Fprintf(stdout, "    %s\n", m)
		}
	}

	if a.jsonOut != "" {
		type jsonExplained struct {
			Path string `json:"path"`
			Kind string `json:"kind"`
			Why  string `json:"why"`
		}
		type jsonUnexplained struct {
			Path string `json:"path"`
			Kind string `json:"kind"`
		}
		je := make([]jsonExplained, 0, len(explained))
		for _, d := range explained {
			je = append(je, jsonExplained{Path: d.Path, Kind: d.Kind, Why: d.Rule.Why})
		}
		ju := make([]jsonUnexplained, 0, len(unexplained))
		for _, d := range unexplained {
			ju = append(ju, jsonUnexplained{Path: d.Path, Kind: d.Kind})
		}
		payload := struct {
			OldPaths    int               `json:"old_paths"`
			NewPaths    int               `json:"new_paths"`
			Explained   []jsonExplained   `json:"explained"`
			Unexplained []jsonUnexplained `json:"unexplained"`
			Accounting  any               `json:"accounting"`
		}{len(oldTree), len(newTree), je, ju, accounting}
		var buf strings.Builder
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(payload); err == nil {
			_ = os.WriteFile(a.jsonOut, []byte(strings.TrimSuffix(buf.String(), "\n")), 0o644)
		}
	}

	if ok {
		fmt.Fprintf(stdout, "\n结果: 一致 —— 差异集合 ⊆ 契约清单（契约内 %d 处、契约外 0 处；路径集合逐条相等、blob sha 逐条相同）\n", len(explained))
		return 0
	}
	return 1
}

// countDiffKind —— 数一数某类差异（用于「完全相同」那一格）。
func countDiffKind(diffs []ppcDiff, kind string) int {
	n := 0
	for _, d := range diffs {
		if d.Kind == kind {
			n++
		}
	}
	return n
}

func ppcMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ppcPyRepr —— Python `repr(str)` 的等价（契约错误文案里 py 用 %r · 引号形态要逐字同）。
//
// 口径：默认单引号；串里既有单引号又有双引号之外的情况才换双引号（同 CPython 的 chose_quotes）。
func ppcPyRepr(s string) string {
	quote := byte('\'')
	if strings.Contains(s, "'") && !strings.Contains(s, "\"") {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case quote:
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			if c < 0x20 || c == 0x7f {
				b.WriteString(fmt.Sprintf(`\x%02x`, c))
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// ppcLoadLines —— `load_whitelist` / `load_excludes_table` 的同一口径：逐行 strip · 空行与 `#` 跳过 · 缺件给空。
func ppcLoadLines(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return []string{}
	}
	out := []string{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// ppcExcluded —— `check-history-secrets.py::excluded` 的逐字同构（噪声后缀/目录 + excludes 表）。
func ppcExcluded(rel string, ex []string) bool {
	if strings.HasSuffix(rel, ".bak") || strings.HasSuffix(rel, ".orig") || strings.HasSuffix(rel, ".rej") {
		return true
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "__pycache__" {
			return true
		}
	}
	for _, e := range ex {
		if rel == e || strings.HasPrefix(rel, strings.TrimSuffix(e, "/")+"/") {
			return true
		}
	}
	return false
}

// ppcWhyDropped —— 白名单内却不在公开树里的路径：逐条归因（归不了因 = 可疑）。
func ppcWhyDropped(p string, ex []string) string {
	if ppcExcluded(p, ex) {
		return "EXCLUDES/噪声（publish/excludes.txt 的排除项 + *.bak/.orig/.rej/__pycache__）"
	}
	if strings.HasPrefix(p, "publish/") {
		return "发布资产（publish/ 下的覆盖映射：规则表/白名单/黑名单本身不入公开面）"
	}
	return "未归因"
}

// ppcMinus —— sorted(set(list) - set(dict))。
func ppcMinus(list []string, tree map[string]ppcEntry) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range list {
		if _, ok := tree[p]; !ok && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// ppcSymDiff —— sorted(set(a) ^ set(b))。
func ppcSymDiff(a, b []string) []string {
	sa, sb := map[string]bool{}, map[string]bool{}
	for _, p := range a {
		sa[p] = true
	}
	for _, p := range b {
		sb[p] = true
	}
	out := []string{}
	for p := range sa {
		if !sb[p] {
			out = append(out, p)
		}
	}
	for p := range sb {
		if !sa[p] {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// ppcAccounting —— `--repo` 档的过滤口径对账（键序 = py dict 插入序）。
type ppcAccounting struct {
	WhitelistEntries int            `json:"whitelist_entries"`
	Excludes         []string       `json:"excludes"`
	PrivatePaths     int            `json:"private_paths"`
	Applicable       int            `json:"applicable"`
	DropOld          int            `json:"drop_old"`
	DropNew          int            `json:"drop_new"`
	DropAsymmetry    []string       `json:"drop_asymmetry"`
	DropReasons      *ppcOrderedMap `json:"drop_reasons"`
	UnexplainedDrops []string       `json:"unexplained_drops"`
	MappedIn         int            `json:"mapped_in"`
}

// ppcOrderedMap —— 有序 map（`drop_reasons` 的键序 = 排序后的理由串）。
type ppcOrderedMap struct {
	Keys []string
	Vals []int
}

func (m *ppcOrderedMap) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	b.WriteString("{")
	for i, k := range m.Keys {
		if i > 0 {
			b.WriteString(",")
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteString(":")
		b.WriteString(fmt.Sprintf("%d", m.Vals[i]))
	}
	b.WriteString("}")
	return []byte(b.String()), nil
}

func ppcCountMap(order []string, reasons map[string][]string) *ppcOrderedMap {
	m := &ppcOrderedMap{Keys: order, Vals: make([]int, 0, len(order))}
	for _, k := range order {
		m.Vals = append(m.Vals, len(reasons[k]))
	}
	return m
}

// nonNilStrings —— json 面：空切片给 `[]`（✗ 不给 `null`）。
func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
