// check_gap_pool_private.go —— 门：**建议候选池的私有面**不得漏进仓内 / 公开面。
//
// 病（T62 · 设计稿 `建议闭环-设计-20261106.md` p3）：`gap idea add` 把建议落进
// `<状态目录>/<池件>`（本机私有，见 `publish/private-paths.txt`）。池行带 `cid`（形如
// `CAND-<8 位日期>-<2 位序号>`）—— 一旦这种号或**池的私有路径**出现在仓内文件（更别说
// 公开面），私有的待办清单就等于被抄进了会外发的那棵树：号能反查会话、路径能反推目录结构。
// 本门把这件事变成一条**静态只读**判据，绿/红当场可见。
//
// 判据（两枚命中词 · 任一命中即 rc=1 · 逐处点名 件:行 ＋ 现行文本）：
//
//	N1 cid 号   —— 正体 `CAND-` + 8 位数字 + `-` + 2 位数字（正则见 `gppCIDRe`）。
//	N2 池私有路径 —— `<家目录>/.zerg/state/<池件名>`（`~` 形式与绝对形式两枚写法都算）。
//
//	★ 裸件名（只有 `<池件名>`、不含私有根）**不是**命中词：正式面 CLI 参考文档
//	  （`docs/zh/参考-命令行.md` 等）本来就要写「落一行到 `<状态目录>/<池件名>`」这条用法。
//	  本门只认「私有根 ＋ 池件名」连成的路径，和「真池号」这两件。见件末「未覆盖面 ①」。
//
// 退码（三档，与同目录门同口径）：
//
//	0 = 扫面非空 且 零命中（判到了 · 绿）
//	1 = 有命中（逐处点名）
//	2 = **不给结论**：仓根取不到 / 扫面 0 件 / 用法错（未知旗标 · `--json` 未实现 ·
//	    `-h` 之外的裸参数）—— ✗ 不静默绿、✗ 不猜
//
// 用法：
//
//	check-gap-pool-private [--root <树根>]... [--self-test] [-h]
//	  · `--root` 可重复：默认可省（从 cwd 上溯找含 `core/` 与 `scripts/gates/` 的目录）。
//	    要扫**公开面导出树**就把那棵树显式给成第二个 `--root` —— 判据同一套，不另写一份。
//	  · `--self-test` 合成夹具（正控 + 成对负控 · 全在 mktemp 建的临时根里，跑完自回收）
//
// 自指检查（本件落在自己的扫描面内 ⇒ 三处刻意规避，后续动本件者别改回原串形态）：
//
//	① 两枚命中词的**字面量**都在源码里被拆成两段拼接（`gppCIDRe` / `gppPoolPathFrag`），
//	   ⇒ 本件正文里不存在连成一串的池号或池私有路径；
//	② 本件与它的 `_test.go`、说明书 `.md`、私有面清册 `publish/private-paths.txt`
//	   在 `gppAllow` 里显式豁免（这四件都必须写出那些名字，且四件本身永不出仓）；
//	③ `--self-test` 的夹具正文用运行时拼接的命中词（正文里不写原串）。
//
// 未覆盖面（✗ 不声称）：
//
//	① 不判「裸件名」外泄：正式面文档合法写出 `<池件名>`（见上「判据」段的 ★）。要收它得先改
//	   文档口径 ⇒ 另立项，别在本门里偷偷收紧（收紧即当场判红本仓的正式面）。
//	② 只判**文本件**（前 8 KiB 含 NUL 的当二进制跳过）与**未压缩件**：`.gz` / `.zip` 里的同一串不拆包查。
//	③ 不判运行期：池文件内容是否被某进程读走、是否经非文件通道外发 —— 那是审计面，不是静态判据。
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const gppProg = "check-gap-pool-private"

// N1：cid 号（拆两段拼接 ⇒ 本件正文里没有连成一串的池号）。
var gppCIDRe = regexp.MustCompile("CA" + "ND-[0-9]{8}-[0-9]{2}")

// N2：池私有路径的**后半截**（`/.zerg/state/<池件名>`）。前半截是家目录写法（`~` / `/Users/<名>` /
// `/home/<名>` / `$HOME`），在扫描时按「该行含本片段」判定 ⇒ 不用把绝对家目录写进源码。
var gppPoolPathFrag = "/.zerg/" + "state/" + "zerg-cli-gap-candidates" + ".jsonl"

// 跳过目录：构建产物 / 依赖 / 版本库 / 运行态。`.` 开头的一律跳过（另见 gppWalk）。
var gppSkipDirs = map[string]bool{
	".git": true, "bin": true, "vendor": true, "node_modules": true,
	"dist": true, "target": true, "__pycache__": true, ".codecov": true,
}

// 显式豁免（仓根相对路径 · 只放这四件，理由见件头「自指检查 ②」）。
var gppAllow = map[string]bool{
	"core/cmd/zerg/check_gap_pool_private.go":      true,
	"core/cmd/zerg/check_gap_pool_private_test.go": true,
	"scripts/gates/check-gap-pool-private.md":      true,
	"publish/private-paths.txt":                    true,
}

// gppHit —— 一处命中。
type gppHit struct {
	File string
	Line int
	Kind string // "cid" | "path"
	Text string
}

const gppTextCap = 200 // 单行现行文本的回显上限（字节）
const gppShowCap = 40  // 逐处点名的行数上限（超出只报总数）
const gppFileSizeCap int64 = 4 << 20

// gppDefaultRoot —— 从 cwd 上溯找「含 `core/` 与 `scripts/gates/` 的目录」（同目录门体例）。
func gppDefaultRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for i := 0; i < 6; i++ {
		if gppIsDir(filepath.Join(dir, "core")) && gppIsDir(filepath.Join(dir, "scripts", "gates")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func gppIsDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// gppScanRoot —— 扫一棵树；返回「扫到的件数」与命中。走读序确定（每层 sorted）。
func gppScanRoot(root string) (files int, hits []gppHit, err error) {
	// ── 2026-11-26 P1-C：先收集候选件，再**多协程读**（原单线程逐件读 22473 件要 65s）──
	//   判据不变：跳过规则、8KB 头判二进制、池号/池私有路径两条正则逐行照旧；
	//   只把「读+匹配」并行化，结果最后统一排序 ⇒ 输出与串行版逐字相同。
	type cand struct{ rel, abs string }
	var cands []cand
	walkErr := filepath.Walk(root, func(p string, info os.FileInfo, werr error) error {
		if werr != nil {
			return werr
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if info.IsDir() {
			base := info.Name()
			if gppSkipDirs[base] || strings.HasPrefix(base, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.Mode().IsRegular() || info.Size() > gppFileSizeCap || gppAllow[rel] {
			return nil
		}
		cands = append(cands, cand{rel: rel, abs: p})
		return nil
	})
	if walkErr != nil {
		return 0, nil, walkErr
	}

	const workers = 16
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		firstErr error
		nFiles   int
	)
	ch := make(chan cand)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := []gppHit{}
			nf := 0
			for c := range ch {
				body, rerr := os.ReadFile(c.abs)
				if rerr != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = rerr // 读不动 ⇒ 交回调用方判「不给结论」，✗ 静默当绿
					}
					mu.Unlock()
					continue
				}
				head := body
				if len(head) > 8<<10 {
					head = head[:8<<10]
				}
				if strings.IndexByte(string(head), 0) >= 0 {
					continue // 二进制件跳过
				}
				nf++
				isTest := strings.HasSuffix(c.rel, "_test.go")
				for i, line := range strings.Split(string(body), "\n") {
					if !isTest && gppCIDRe.MatchString(line) {
						local = append(local, gppHit{File: c.rel, Line: i + 1, Kind: "cid", Text: gppClip(line)})
						continue
					}
					if strings.Contains(line, gppPoolPathFrag) {
						local = append(local, gppHit{File: c.rel, Line: i + 1, Kind: "path", Text: gppClip(line)})
					}
				}
			}
			mu.Lock()
			hits = append(hits, local...)
			nFiles += nf
			mu.Unlock()
		}()
	}
	for _, c := range cands {
		ch <- c
	}
	close(ch)
	wg.Wait()
	if firstErr != nil {
		return 0, nil, firstErr
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].File != hits[j].File {
			return hits[i].File < hits[j].File
		}
		return hits[i].Line < hits[j].Line
	})
	return nFiles, hits, nil
}

func gppClip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > gppTextCap {
		s = s[:gppTextCap] + "…"
	}
	return s
}

func gppUsage(w io.Writer) {
	fmt.Fprintf(w, "usage: %s [--root <树根>]... [--self-test] [-h]\n", gppProg)
	fmt.Fprintf(w, "  判据：N1 `%s` 式池号 / N2 池私有路径（`<家目录>%s`）任一出现在扫面 ⇒ rc=1\n",
		"CA"+"ND-<8位数字>-<2位数字>", gppPoolPathFrag)
	fmt.Fprintf(w, "  退码：0 零命中 · 1 有命中（逐处点名）· 2 不给结论（根取不到 / 扫面 0 件 / 用法错）\n")
	fmt.Fprintf(w, "  `--root` 可重复（要扫公开面导出树就把它另给一个根；判据同一套）\n")
	fmt.Fprintf(w, "  示例：%s --root . --root ../公开树\n", gppProg)
}

// gppParse —— 极简旗标解析：只认 `--root`（可重复）、`--self-test`、`-h/--help`；其余一律用法错。
func gppParse(argv []string) (roots []string, selfTest bool, rc int) {
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "-h" || a == "--help":
			return nil, false, -2 // 由调用方打印用法后回 0
		case a == "--self-test":
			selfTest = true
		case a == "--root":
			if i+1 >= len(argv) {
				return nil, false, 2
			}
			i++
			roots = append(roots, argv[i])
		case strings.HasPrefix(a, "--root="):
			roots = append(roots, strings.TrimPrefix(a, "--root="))
		default:
			return nil, false, 2
		}
	}
	return roots, selfTest, 0
}

func gapPoolPrivateGateMain(stdout, stderr io.Writer, argv []string) int {
	roots, selfTest, rc := gppParse(argv)
	if rc == -2 {
		gppUsage(stdout)
		return 0
	}
	if rc != 0 {
		fmt.Fprintf(stderr, "%s: 用法错 —— 只认 `--root <树根>`（可重复）/ `--self-test` / `-h`\n", gppProg)
		gppUsage(stderr)
		return 2
	}
	if selfTest {
		fmt.Fprint(stdout, "── 自检（合成夹具 · 正控 + 成对负控）──\n")
		if rc := gppSelfTest(stdout); rc != 0 {
			fmt.Fprint(stdout, "自检结论: 不过（拒绝扫真目标）\n")
			return rc
		}
		fmt.Fprint(stdout, "自检结论: 全过\n")
		return 0
	}
	if len(roots) == 0 {
		if r := gppDefaultRoot(); r != "" {
			roots = []string{r}
		}
	}
	if len(roots) == 0 {
		fmt.Fprintf(stderr, "BLOCKED —— 取不到输入：仓根（从 cwd 上溯找不到含 `core/` 与 `scripts/gates/` 的目录）⇒ rc=2 不给结论\n")
		return 2
	}
	totalFiles, totalHits := 0, 0
	for _, root := range roots {
		if !gppIsDir(root) {
			fmt.Fprintf(stderr, "BLOCKED —— 取不到输入：树根 %s 不是目录 ⇒ rc=2 不给结论\n", root)
			return 2
		}
		files, hits, err := gppScanRoot(root)
		if err != nil {
			fmt.Fprintf(stderr, "BLOCKED —— 读不动（%v）⇒ rc=2 不给结论\n", err)
			return 2
		}
		totalFiles += files
		totalHits += len(hits)
		fmt.Fprintf(stdout, "── 扫面：%s（%d 件）\n", root, files)
		for i, h := range hits {
			if i >= gppShowCap {
				fmt.Fprintf(stdout, "  …（还有 %d 处未逐条列出）\n", len(hits)-gppShowCap)
				break
			}
			tag := "N1 池号"
			if h.Kind == "path" {
				tag = "N2 池私有路径"
			}
			fmt.Fprintf(stdout, "  ✗ %s %s:%d  %s\n", tag, h.File, h.Line, h.Text)
		}
	}
	if totalFiles == 0 {
		fmt.Fprintf(stderr, "BLOCKED —— 空域：扫面 0 件 ⇒ rc=2 不给结论（✗ 不当绿）\n")
		return 2
	}
	if totalHits > 0 {
		fmt.Fprintf(stdout, "结果: 判红——命中 %d 处（池号/池私有路径不得进仓内/公开面）· 扫 %d 件\n", totalHits, totalFiles)
		fmt.Fprintf(stdout, "修法: 删掉那几处字面量；要引用建议就写「建议池」不写池号与池路径（清册登记见 publish/private-paths.txt）\n")
		return 1
	}
	fmt.Fprintf(stdout, "结果: 通过——仓内/公开面零命中（池号 0 · 池私有路径 0）· 扫 %d 件\n", totalFiles)
	return 0
}

// ── `--self-test`：合成夹具（正控 + 成对负控 · 一件真东西都不碰）──────────────────
//
// 夹具里**不写**连成一串的池号/池私有路径（件头「自指检查 ③」）：池号与路径片段都在运行时
// 由 `gppSelfNeedles()` 拼接得到 ⇒ 本件源码自身在真仓扫面上仍然零命中。
func gppSelfNeedles() (cid, pathEx string) {
	return "CA" + "ND-20260101-01", "~" + gppPoolPathFrag
}

// gppSelfTree —— 造一棵临时树（`map[仓根相对路径]正文`），返回根。
func gppSelfTree(files map[string]string) (string, error) {
	root, err := os.MkdirTemp("", "gappoolpriv-selftest-")
	if err != nil {
		return "", err
	}
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return root, err
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return root, err
		}
	}
	return root, nil
}

func gppSelfTest(stdout io.Writer) int {
	cid, pathEx := gppSelfNeedles()
	pass, fail := 0, 0
	chk := func(name string, want, got int) {
		if want == got {
			pass++
			fmt.Fprintf(stdout, "  ✓ %s（rc=%d）\n", name, got)
			return
		}
		fail++
		fmt.Fprintf(stdout, "  ✗ %s（want rc=%d · got rc=%d）\n", name, want, got)
	}
	run := func(files map[string]string, argv []string) int {
		root, err := gppSelfTree(files)
		if err != nil && root == "" {
			return -1
		}
		defer os.RemoveAll(root)
		var out, errb strings.Builder
		return gapPoolPrivateGateMain(&out, &errb, append([]string{"--root", root}, argv...))
	}

	// ① 正控：干净树 ⇒ 0（含一件正式面风格的文档：只写裸件名，不写池号/私有路径）
	chk("正控·干净树（裸件名不算命中）", 0, run(map[string]string{
		"docs/zh/参考-命令行.md": "落一行到 `<状态目录>/" + "zerg-cli-gap-candidates.jsonl`\n",
		"core/a.go":         "package main\n",
	}, nil))
	// ② 负控：池号出现在普通件 ⇒ 1
	chk("负控·池号命中", 1, run(map[string]string{
		"core/a.go": "// 见 " + cid + " 那一行\n",
	}, nil))
	// ③ 负控：池私有路径（`~` 写法）⇒ 1
	chk("负控·池私有路径命中", 1, run(map[string]string{
		"docs/x.md": "件：" + pathEx + "\n",
	}, nil))
	// ④ 负控：池私有路径（绝对家目录写法）⇒ 1（同一片段判定覆盖两种写法）
	chk("负控·绝对路径写法同样命中", 1, run(map[string]string{
		"docs/y.md": "件：/Users/" + "someone" + gppPoolPathFrag + "\n",
	}, nil))
	// ⑤ 成对：同一行内容落在 `_test.go` 里 ⇒ 绿（合成夹具豁免）
	chk("成对·_test.go 里的池号豁免", 0, run(map[string]string{
		"core/a_test.go": "// fixture " + cid + "\n",
	}, nil))
	// ⑥ 成对：清册自身豁免（它必须写出池私有路径）
	chk("成对·private-paths.txt 自身豁免", 0, run(map[string]string{
		"publish/private-paths.txt": pathEx + "\n",
		"core/a.go":                 "package main\n",
	}, nil))
	// ⑦ 负控（空集守卫）：只有被跳过的目录 ⇒ 扫面 0 件 ⇒ 2
	chk("负控·空域 0 件 ⇒ 不给结论", 2, run(map[string]string{
		"bin/keep.bin": "\x00\x01",
	}, nil))
	// ⑧ 负控：根不存在 ⇒ 2
	{
		var out, errb strings.Builder
		chk("负控·根不存在 ⇒ 不给结论", 2,
			gapPoolPrivateGateMain(&out, &errb, []string{"--root", filepath.Join(os.TempDir(), "gpp-不存在-"+cid[4:])}))
	}
	// ⑨ 负控：未知旗标 ⇒ 2
	{
		var out, errb strings.Builder
		chk("负控·未知旗标 ⇒ 用法错", 2, gapPoolPrivateGateMain(&out, &errb, []string{"--bogus"}))
	}
	// ⑩ 正控：`-h` ⇒ 0
	{
		var out, errb strings.Builder
		chk("正控·-h ⇒ 0", 0, gapPoolPrivateGateMain(&out, &errb, []string{"-h"}))
	}
	fmt.Fprintf(stdout, "自检: %d/%d 通过\n", pass, pass+fail)
	if fail > 0 {
		return 1
	}
	return 0
}
