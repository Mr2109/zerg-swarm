// check_artifact_source_parity.go —— 判据件 `scripts/gates/check-artifact-source-parity.py`（476 行）的 **Go 真搬**
// （M2 · 甲案 C 类第 17 枚 · 入口 `checkArtifactSourceParityGateMain`）。
//
// 搬什么：门74「制品 ↔ 源码两代分离」只读判据 —— 盘上那件**制品**（缺省 `bin/zerg`）与**现读源码树**
//   是不是同一代。三档退码（与 `precommit-gates.sh` 的 tri 档逐格同义）：
//     0 = 同源 · 1 = 分离（逐条点名分在哪）· 2 = 不给结论（制品不在盘 / 跑不起来 / 自报面认不出 /
//     HEAD 取不到 / 输入面空转）。判据各只有一个定义处，都不写死时点读数。
//
// 三个面（与 py 逐字同构）：
//   面A 提交面：制品自报 commit ⟷ `git rev-parse HEAD`（真源 `scripts/build/cmd/zerg-build-all/main.go` · `gitSha()`）。
//     ★ 同笔判据自 2026-10-29 起 = 闸⑥ 同一口径（`mfCommitBase` ＋ `mfSameCommit` · 唯一化 40 位全串后逐字相等 ·
//       前缀比已废 ⇒ 见 `aspSameCommit` 与文末未覆盖面 ⑫）。
//   面B 内容面（2026-10-28 起 · P4 `src_fp`）：`bin/build-info.json` 记的 `src_fp`（建构那一刻输入面的
//     逐件 `git hash-object` blob sha 摘要）⟷ 现算 `src_fp`；**逐字相等即「制品已包含现读输入面」，不看 mtime**。
//     记录**无** `src_fp`（旧制品）⇒ 回退「build_time ⟷ 输入面最后一次改动 mtime」，且**输出必带
//     「回退：制品无 src_fp」**（✗ 不许静默）。
//     ★ 为什么换信号：mtime 只是「输入面变没变」的近似，**跨树不成立** —— 34 号把索引物化到
//     `.zerg-gate-idx-*` 后每件 mtime 都是物化时刻 ⇒ 旧时点面在物化树下**恒判落后**（实测假红）。
//     取数面见 `check_artifact_source_parity_srcfp.go`（本文件只留判据落点）。
//   面C 脏标记：只登记不判红（dirty 是建构常态）。
//   ★ 面A 的「sha 落后」本身不判红 —— 只有面B（建构之后输入面又改过）才是真分离。
//
// ★ 外部交互点（现读逐点列，全部锁死输入）：
//   ① 取制品身份：**先读制品自身嵌入段**（`artifactEmbeddedIdentity` · `debug/buildinfo` 只读文件头 ·
//      **不执行该件**）；**读不出**才回落到 起子进程 `<制品> --version`（对应 py `subprocess.run`）：
//      只取自报身份一行；env 剥掉 ZERG_STATE_DIR / ZERG_REPO / ZERG_PROPOSAL_DIR（与 py 同）；超时 15s。
//   ② 起子进程 `git -C <root> …`：rev-parse HEAD / rev-parse --short HEAD / status --porcelain /
//      cat-file -e / merge-base --is-ancestor / rev-list --count；超时 30s。
//   ③ 起子进程 `git`（自检里 init/add/commit，cwd = 夹具目录）。
//   ④ 起子进程 = 夹具里的假制品 shell 脚本（自检专用）。
//   ⇒ 本件属**制品/子进程类**：输入确定（锁定制品 sha256 + 锁定 git 摆位）时输出逐字可对拍。
//
// ★ 遍历面与输出序（逐点交代）：
//   ① 遍历 = 对 `core` / `shared` 两棵根做 `os.walk`（topdown · followlinks=False）。
//      Go 侧 `os.ReadDir` / `filepath.WalkDir` **会排序** ⇒ 本件用 `f.ReadDir(-1)` 保 readdir 原序，
//      且**先产完当前层文件、再按原序逐子目录下钻**（复刻 os.walk 的产出序）。
//   ② 目录分类用 `os.Stat`（跟随符号链接 = py `entry.is_dir()`）；**指向目录的符号链接不下钻**
//      （followlinks=False），但它会进 dirnames 参与剪枝。
//   ③ 剪枝：目录名 ∈ {.git, __pycache__, node_modules, target, testdata} 或以 `.` / `_` 开头 ⇒ 不进；
//      文件名以 `.` / `_` 开头或形如 `*_test.go` ⇒ 不进。
//   ④ ★ **输出行序的决定者 = py 第 151 行 `files = sorted(set(files) | set(embeds))`**
//      （显式排序，**不是**遍历序）⇒ 本件用 `sort.Strings`（UTF-8 字节序 == py 码点序）。
//      `lagging` 再按 mtime **降序**（py `sorted(..., key=mtime, reverse=True)` · 稳定 ⇒ 同刻保持 face 序）；
//      `newest_input` 取 `max(..., key=mtime)`（同刻取 face 序**最先**那件）。⇒ 本件**零 Go map 迭代进输出**。
//
// ★ 出厂声明行：
//   (a) **默认根定位差异**：py 从 `__file__` 上溯两层得仓根 ⟷ Go 无 `__file__` 语境、只能从 cwd 上溯
//       （取最近的含 `.git` 的祖先）⇒ 「脚本位置 ≠ cwd」时路径推导面不同，✗ 不声称逐字对齐。
//   (b) **自指检查**：本件落在**它自己的扫描面内**（`core/**/*.go` 是制品输入面的一部分）。
//       处理 = 全文**零物理行**以自门嵌入口径的指令原串起头（该口径一律描述式写，✗ 不落原串）⇒
//       自门现读本件时**不新增任何 embed 资产**（命中数 0）。落件前后自门对扫描面的读数逐字对照见回执。
//
// ★ 本件声明的口径差 / 未覆盖面见文件末「未覆盖面」注释块。

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const aspTool = "check-artifact-source-parity.py"
const aspToolVersion = "v1.0.0"
const aspProg = "check-artifact-source-parity.py"

const aspRCOK, aspRCFail, aspRCBlocked = 0, 1, 2

var aspRCName = map[int]string{0: "OK（同源）", 1: "FAIL（两代分离）", 2: "BLOCKED（不给结论）"}

var aspInputRoots = []string{"core", "shared"}
var aspGoModFiles = []string{"go.mod", "go.sum"}
var aspSkipDirNames = map[string]bool{
	".git": true, "__pycache__": true, "node_modules": true, "target": true, "testdata": true,
}

const aspVersionTimeout = 15 // 秒（只跑 --version）
const aspGitTimeout = 30     // 秒（与 py 的 git 子进程超时同）

// 制品自报面（`version.Line`）：<件名> <版本> <commit>[+dirty] <build_time>
var aspIDRE = regexp.MustCompile("(?P<comp>\\S+)\\s+(?P<ver>\\S+)\\s+(?P<commit>[0-9a-fA-F]{7,40})(?P<dirty>\\+dirty)?\\s+(?P<build>\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}Z)\\s*$")
var aspEmbedRE = regexp.MustCompile("^\\s*//go:embed\\s+(?P<pat>.+?)\\s*$")

var aspEnvStrip = []string{"ZERG_STATE_DIR", "ZERG_REPO", "ZERG_PROPOSAL_DIR"}

const aspUsageText = "usage: check-artifact-source-parity.py [-h] [--root ROOT]\n" +
	"                                       [--artifact ARTIFACT] [--json]\n" +
	"                                       [--self-test] [--list-rules]\n"

const aspHelpText = aspUsageText + "\n" +
	"optional arguments:\n" +
	"  -h, --help           show this help message and exit\n" +
	"  --root ROOT\n" +
	"  --artifact ARTIFACT\n" +
	"  --json\n" +
	"  --self-test\n" +
	"  --list-rules\n"

const aspRulesText = "门74 制品↔源码两代分离 · 规则表（check-artifact-source-parity.py v1.0.0）\n" +
	"判据面A 提交面：制品 `--version` 自报 commit ⟷ `git rev-parse HEAD`\n" +
	"  · 同笔判据 = 闸⑥ 同一口径（mfCommitBase 剥 `+<后缀>` ⇒ mfSameCommit 在**判树**里各自 rev-parse 唯一化成 40 位全串 ⇒ 逐字全串相等）；✗ 前缀/包含比 · 歧义或解析不出 ⇒ 不同笔（fail-closed）· 拿不到判树 ⇒ 不给结论\n" +
	"  · 真源 scripts/build/cmd/zerg-build-all/main.go（Go 构建器真身 · gitSha() ⇒ git rev-parse --short HEAD[+dirty]）\n" +
	"判据面B 内容面（2026-10-28 起 · P4 内容指纹 src_fp）：bin/build-info.json 的 src_fp ⟷ 现算 src_fp\n" +
	"  src_fp = sha256(排序后的「相对路径\\0git-blob-sha」条目，以 \\n 连接) · 逐字相等即「制品已包含现读输入面」\n" +
	"  ★ 不比 mtime：mtime 跨树不成立（索引物化树 .zerg-gate-idx-* 每件 mtime 都是物化时刻 ⇒ 旧时点面恒判落后）\n" +
	"  记录无 src_fp（旧制品）⇒ 回退 mtime（build_time ⟷ 输入面末改），且输出必带「回退：制品无 src_fp」\n" +
	"  记录与制品非同代（记录 build_time ≠ 制品自报）⇒ 同回退时点面并明写原因（件/记录同代归面D）\n" +
	"  输入面 = core/shared 下非测试 *.go + go.mod/go.sum + 源码 //go:embed 点到的资产（现读，不写死）\n" +
	"判据面B 清单面（2026-10-29 起 · P4b src_fp_names）：按**记录的清单**在判树逐件取数（不再按判树自己的名单）\n" +
	"  记录 = bin/build-info.src-fp-names.txt（每行 `<blob sha>` + TAB + `<路径>`，按路径升序）+ json 里 src_fp_names_sha256/src_fp_names_files\n" +
	"  逐件内容变了 / 判树多出件 ⇒ 仍判分离并点名（强度不降）· 清单件在判树读不到 ⇒ 「判树缺件」单列、不算分离\n" +
	"  「判树缺件」豁免只给**物化索引树形态**（<判树>/.git 是符号链接）；工作树形态少件 = 件已删 ⇒ 判分离\n" +
	"  记录无清单 ⇒ 回退（按整串摘要 + 件数判）且输出必带「回退：记录无清单」· 清单与 src_fp 不自洽 ⇒ 「回退：清单不可回放」\n" +
	"判据面C 脏标记：只登记不判红（dirty 是常态）\n" +
	"退码：0 同源 · 1 分离（逐条点名）· 2 不给结论（制品不在盘/跑不起来/自报面认不出/HEAD 取不到/输入面空转）\n" +
	"只读：不写任何件 · 不重编 · 不跑 go build / go test · 不读状态目录\n"

// ═══════════════════════ py 路径语义家族（自写同构 · 见 references/porting-standards） ═══════════════════════

// aspPyJoin 复刻 posixpath.join —— 逐段规则直译（✗ 不用 filepath.Join：`..`/绝对段/空段三态会差）。
func aspPyJoin(parts ...string) string {
	out := ""
	for _, p := range parts {
		switch {
		case strings.HasPrefix(p, "/"):
			out = p
		case out == "" || strings.HasSuffix(out, "/"):
			out += p
		default:
			out += "/" + p
		}
	}
	return out
}

// aspPyNormpath 复刻 posixpath.normpath（保留恰两个前导斜杠的特例）。
func aspPyNormpath(path string) string {
	if path == "" {
		return "."
	}
	initialSlashes := 0
	if strings.HasPrefix(path, "/") {
		initialSlashes = 1
		if strings.HasPrefix(path, "//") && !strings.HasPrefix(path, "///") {
			initialSlashes = 2
		}
	}
	var comps []string
	for _, comp := range strings.Split(path, "/") {
		switch {
		case comp == "" || comp == ".":
		case comp != ".." || (initialSlashes == 0 && len(comps) == 0) || (len(comps) > 0 && comps[len(comps)-1] == ".."):
			comps = append(comps, comp)
		default:
			if len(comps) > 0 {
				comps = comps[:len(comps)-1]
			}
		}
	}
	out := strings.Join(comps, "/")
	if initialSlashes > 0 {
		out = strings.Repeat("/", initialSlashes) + out
	}
	if out == "" {
		return "."
	}
	return out
}

// aspPySplit 复刻 posixpath.split（head 除纯斜杠外剥尾斜杠）。
func aspPySplit(p string) (string, string) {
	i := strings.LastIndex(p, "/") + 1
	head, tail := p[:i], p[i:]
	if head != "" && head != strings.Repeat("/", len(head)) {
		head = strings.TrimRight(head, "/")
	}
	return head, tail
}

// aspPyDirname 复刻 posixpath.dirname。
func aspPyDirname(p string) string {
	h, _ := aspPySplit(p)
	return h
}

// aspPyAbspath 复刻 posixpath.abspath：纯词法（cwd 由调用方传入 · ✗ 不在函数里 os.Getwd）。
func aspPyAbspath(cwd, path string) string {
	return aspPyNormpath(aspPyJoin(cwd, path))
}

// aspPyRelpath 复刻 posixpath.relpath（start 传 cwd）。
func aspPyRelpath(cwd, path, start string) string {
	if path == "" {
		return ""
	}
	split := func(p string) []string {
		var out []string
		for _, c := range strings.Split(p, "/") {
			if c != "" {
				out = append(out, c)
			}
		}
		return out
	}
	s, p := split(aspPyAbspath(cwd, start)), split(aspPyAbspath(cwd, path))
	i := 0
	for i < len(s) && i < len(p) && s[i] == p[i] {
		i++
	}
	var rel []string
	for k := 0; k < len(s)-i; k++ {
		rel = append(rel, "..")
	}
	rel = append(rel, p[i:]...)
	if len(rel) == 0 {
		return "."
	}
	return strings.Join(rel, "/")
}

// aspFnmatchCase 复刻 fnmatch.fnmatchcase：`*` / `?` **跨 /`** · 大小写敏感（POSIX）。
// ★ py 还认 `[seq]` / `[!seq]`：本件**一并实现**（真仓现读 embed pattern 全为字面件名 ⇒ 不触发，见未覆盖面）。
func aspFnmatchCase(name, pat string) bool {
	return aspFnmatch([]rune(name), []rune(pat))
}

func aspFnmatch(n, p []rune) bool {
	for len(p) > 0 {
		switch p[0] {
		case '*':
			for len(p) > 0 && p[0] == '*' {
				p = p[1:]
			}
			if len(p) == 0 {
				return true
			}
			for i := 0; i <= len(n); i++ {
				if aspFnmatch(n[i:], p) {
					return true
				}
			}
			return false
		case '?':
			if len(n) == 0 {
				return false
			}
			n, p = n[1:], p[1:]
		case '[':
			if len(n) == 0 {
				return false
			}
			matched, rest, ok := aspMatchClass(n[0], p)
			if !ok { // 未闭合的 `[` ⇒ 按字面
				if n[0] != '[' {
					return false
				}
				n, p = n[1:], p[1:]
				continue
			}
			if !matched {
				return false
			}
			n, p = n[1:], rest
		default:
			if len(n) == 0 || n[0] != p[0] {
				return false
			}
			n, p = n[1:], p[1:]
		}
	}
	return len(n) == 0
}

// aspMatchClass 解析 `[...]`（支持 `!`/`^` 取反与 a-z 区间）。ok=false 表示未闭合。
func aspMatchClass(c rune, p []rune) (bool, []rune, bool) {
	i := 1
	neg := false
	if i < len(p) && (p[i] == '!' || p[i] == '^') {
		neg = true
		i++
	}
	matched := false
	if i < len(p) && p[i] == ']' { // `]` 紧邻开头 ⇒ 字面成员
		if c == ']' {
			matched = true
		}
		i++
	}
	for i < len(p) && p[i] != ']' {
		lo := p[i]
		if i+2 < len(p) && p[i+1] == '-' && p[i+2] != ']' {
			hi := p[i+2]
			if c >= lo && c <= hi {
				matched = true
			}
			i += 3
			continue
		}
		if c == lo {
			matched = true
		}
		i++
	}
	if i >= len(p) {
		return false, nil, false
	}
	return matched != neg, p[i+1:], true
}

// aspHasMagic 复刻 glob 的 magic 判定。
func aspHasMagic(s string) bool {
	return strings.ContainsAny(s, "*?[")
}

// aspScandirNames 保 readdir 原序取目录项名（读不了 ⇒ 空，对应 py glob 的 OSError⇒[]）。
func aspScandirNames(dir string) []string {
	target := dir
	if target == "" {
		target = "."
	}
	f, err := os.Open(target)
	if err != nil {
		return nil
	}
	ents, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

// aspGlob 复刻 glob.glob（逐段展开 · 非递归 · 隐藏项仅在 pattern 段以 `.` 开头时参与）。
func aspGlob(pattern string) []string {
	if !aspHasMagic(pattern) {
		if _, err := os.Lstat(pattern); err == nil {
			return []string{pattern}
		}
		return nil
	}
	abs := strings.HasPrefix(pattern, "/")
	segs := strings.Split(pattern, "/")
	if abs {
		segs = segs[1:]
	}
	dirs := []string{""}
	if abs {
		dirs = []string{"/"}
	}
	for _, seg := range segs {
		var next []string
		for _, d := range dirs {
			if !aspHasMagic(seg) {
				p := aspPyJoin(d, seg)
				if _, err := os.Lstat(p); err == nil {
					next = append(next, p)
				}
				continue
			}
			hiddenPat := strings.HasPrefix(seg, ".")
			for _, nm := range aspScandirNames(d) {
				if !hiddenPat && strings.HasPrefix(nm, ".") {
					continue
				}
				if aspFnmatchCase(nm, seg) {
					next = append(next, aspPyJoin(d, nm))
				}
			}
		}
		dirs = next
	}
	return dirs
}

// ═══════════════════════ py 字符串原语（逐处现读） ═══════════════════════

// aspIsPySpace 复刻 py `str.strip()` 的空白集（含 \x1c-\x1f；Go unicode.IsSpace 不含这四个）。
func aspIsPySpace(r rune) bool {
	switch r {
	case 0x1c, 0x1d, 0x1e, 0x1f:
		return true
	}
	return unicode.IsSpace(r)
}

// aspPyStrip 复刻 py `str.strip()`。
func aspPyStrip(s string) string {
	return strings.TrimFunc(s, aspIsPySpace)
}

func aspIsPyDigit(r rune) bool { return unicode.IsDigit(r) }

// aspSplitLines 复刻 py `str.splitlines()`（含 \v \f \x1c-\x1e \x85 \u2028 \u2029 边界）。
func aspSplitLines(s string) []string {
	var out []string
	rs := []rune(s)
	start := 0
	i := 0
	for i < len(rs) {
		c := rs[i]
		boundary := false
		switch c {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			boundary = true
		case '\r':
			boundary = true
			if i+1 < len(rs) && rs[i+1] == '\n' {
				i++
			}
		}
		if boundary {
			out = append(out, string(rs[start:i]))
			i++
			start = i
			continue
		}
		i++
	}
	if start < len(rs) {
		out = append(out, string(rs[start:]))
	}
	return out
}

// aspIterLines 复刻 py 文本模式逐行迭代（universal newlines：\n / \r / \r\n；不切 \v \f 等）。
func aspIterLines(s string) []string {
	var out []string
	start := 0
	i := 0
	for i < len(s) {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			i++
			start = i
		} else if s[i] == '\r' {
			out = append(out, s[start:i])
			i++
			if i < len(s) && s[i] == '\n' {
				i++
			}
			start = i
		} else {
			i++
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func aspCountContains(lines []string, sub string) int {
	n := 0
	for _, ln := range lines {
		if strings.Contains(ln, sub) {
			n++
		}
	}
	return n
}

func aspPyListJoin(items []string, sep string) string { return strings.Join(items, sep) }

// ═══════════════════════ 有序 JSON（复刻 `json.dumps(data, ensure_ascii=False, indent=2)`） ═══════════════════════

type aspKV struct {
	K string
	V any
}
type aspDict []aspKV

func aspJSONDump(d aspDict) string {
	var b strings.Builder
	aspJSONWrite(&b, d, 0)
	return b.String()
}

func aspJSONWrite(b *strings.Builder, v any, lvl int) {
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if t {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case int:
		b.WriteString(strconv.Itoa(t))
	case string:
		b.WriteString(aspJSONStr(t))
	case aspDict:
		aspJSONWriteDict(b, t, lvl)
	case []any:
		aspJSONWriteList(b, t, lvl)
	default:
		b.WriteString("null")
	}
}

func aspJSONWriteDict(b *strings.Builder, d aspDict, lvl int) {
	if len(d) == 0 {
		b.WriteString("{}")
		return
	}
	ind := strings.Repeat("  ", lvl+1)
	closeInd := strings.Repeat("  ", lvl)
	b.WriteString("{\n")
	for i, kv := range d {
		b.WriteString(ind)
		b.WriteString(aspJSONStr(kv.K))
		b.WriteString(": ")
		aspJSONWrite(b, kv.V, lvl+1)
		if i < len(d)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString(closeInd + "}")
}

func aspJSONWriteList(b *strings.Builder, l []any, lvl int) {
	if len(l) == 0 {
		b.WriteString("[]")
		return
	}
	ind := strings.Repeat("  ", lvl+1)
	closeInd := strings.Repeat("  ", lvl)
	b.WriteString("[\n")
	for i, e := range l {
		b.WriteString(ind)
		aspJSONWrite(b, e, lvl+1)
		if i < len(l)-1 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString(closeInd + "]")
}

func aspJSONStr(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		case '\b':
			b.WriteString("\\b")
		case '\f':
			b.WriteString("\\f")
		default:
			if r < 0x20 {
				b.WriteString(fmt.Sprintf("\\u%04x", r))
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// ═══════════════════════ 取数面 ═══════════════════════

type aspIdent struct {
	commit    string
	commitRaw string
	dirty     bool
	version   string
	component string
	buildSec  int64
	buildTime string
}

func aspIsExecutable(p string) bool {
	fi, err := os.Stat(p)
	if err != nil {
		return false
	}
	if fi.IsDir() { // py os.access(dir, X_OK) 通常为真
		return true
	}
	return fi.Mode().Perm()&0o111 != 0
}

func aspStderrSuffix(se string) string {
	if aspPyStrip(se) != "" {
		return "\n" + se
	}
	return ""
}

func aspStrippedEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		k := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			k = kv[:i]
		}
		strip := false
		for _, s := range aspEnvStrip {
			if k == s {
				strip = true
				break
			}
		}
		if !strip {
			out = append(out, kv)
		}
	}
	return out
}

// aspReadArtifactIdentity 对应 py `read_artifact_identity` ⇒ (ident, 失败原因, 原始输出)。
//
// ★ 2026-10-11（门74 取身份改走**嵌入段** · 设计 §5 `O-12` 取（乙））：**先读制品自身嵌入段**
//
//	（`artifactEmbeddedIdentity` ⇒ `-tags commit=<sha>,build_time=<ts>` · `debug/buildinfo` **只读文件头**
//	⇒ **不执行该件**也读得到 ⇒ 交叉件（如 `linux-amd64`）同样读得出）；**读不出**才回落到
//	跑 `<制品> --version` 自报。⇒ 判定不再取决于「制品在本机跑得动」这一**架构偶然性**
//	（旧读法下交叉件恒 rc=2）。★ 本轮**只换取身份的手段**，面A/面B 的严格性逐字未动。
func aspReadArtifactIdentity(art string) (*aspIdent, string, string) {
	// ── 甲路（优先 · **不跑件**）：制品自身嵌入段 ──
	if code, built := artifactEmbeddedIdentity(art); code != buildEmbeddedNone && code != "" {
		if bt, perr := time.Parse("2006-01-02T15:04:05Z", built); perr == nil {
			return &aspIdent{
				commit:    strings.ToLower(strings.TrimSuffix(code, "+dirty")),
				commitRaw: code,
				dirty:     strings.HasSuffix(code, "+dirty"),
				version:   "", // 嵌入段不含 version（见 family_build.go buildIdentity 注）
				component: "",
				buildSec:  bt.Unix(),
				buildTime: built,
			}, "", ""
		}
	}
	// ── 乙路（回落 · 嵌入段读不出时）：跑 `<制品> --version` 自报 ──
	if _, err := os.Stat(art); err != nil {
		return nil, fmt.Sprintf("无法取自报：制品不在盘（%s）", art), ""
	}
	if !aspIsExecutable(art) {
		return nil, fmt.Sprintf("无法取自报：制品不可执行（不是可跑的一件）：%s", art), ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), aspVersionTimeout*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, art, "--version")
	cmd.Env = aspStrippedEnv()
	var so, se bytes.Buffer
	cmd.Stdout = &so
	cmd.Stderr = &se
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Sprintf("无法取自报：跑 `--version` 超时（>%ds）", aspVersionTimeout), ""
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			out := so.String() + aspStderrSuffix(se.String())
			return nil, fmt.Sprintf("`--version` rc=%d", ee.ExitCode()), aspPyStrip(out)
		}
		return nil, fmt.Sprintf("无法取自报：跑不起来：%s", err), ""
	}
	out := so.String() + aspStderrSuffix(se.String())
	for _, line := range aspSplitLines(so.String()) {
		m := aspIDRE.FindStringSubmatch(aspPyStrip(line))
		if m == nil {
			continue
		}
		bt, perr := time.Parse("2006-01-02T15:04:05Z", m[5])
		if perr != nil {
			// py 此处裸 strptime 抛 ValueError ⇒ 回溯 rc=1；本件按 C 类口径 fail-closed rc=2（见未覆盖面）。
			return nil, "自报面时刻不可解析（py 该档裸回溯 rc=1 · 本件 fail-closed）", aspPyStrip(out)
		}
		return &aspIdent{
			commit:    strings.ToLower(m[3]),
			commitRaw: m[3],
			dirty:     m[4] != "",
			version:   m[2],
			component: m[1],
			buildSec:  bt.Unix(),
			buildTime: m[5],
		}, "", aspPyStrip(out)
	}
	return nil, "自报面认不出（没有 `<件名> <版本> <commit>[+dirty] <ISO8601Z>` 那样一行）", aspPyStrip(out)
}

// aspGit 对应 py `git(root, *args)`（rc≠0 / OSError / 超时 ⇒ (\"\", false)）。
func aspGit(root string, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), aspGitTimeout*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	var so bytes.Buffer
	cmd.Stdout = &so
	cmd.Stderr = &bytes.Buffer{}
	if err := cmd.Run(); err != nil {
		return "", false
	}
	return strings.TrimSpace(so.String()), true
}

type aspFileMT struct {
	path string
	mt   float64
}

// aspWalkPy 复刻 os.walk(topdown=True, followlinks=False) 的产出序 + py 的剪枝。
func aspWalkPy(top string, unreadable *[]string, visit func(string, []string)) {
	f, err := os.Open(top)
	if err != nil {
		// ★ B 类读失败 ⇒ 登记 + 判红（✗ 不再静默跳过）· 体例照同包已治件 check_token_argv.go。
		*unreadable = append(*unreadable, top)
		return
	}
	ents, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return
	}
	var fileNames []string
	var descend []string
	for _, e := range ents {
		p := aspPyJoin(top, e.Name())
		fi, serr := os.Stat(p) // 跟随符号链接 = py entry.is_dir()
		isDir := serr == nil && fi.IsDir()
		if isDir {
			if li, lerr := os.Lstat(p); lerr != nil || li.Mode()&os.ModeSymlink == 0 {
				descend = append(descend, e.Name()) // followlinks=False ⇒ 符号链接目录不下钻
			}
			continue
		}
		fileNames = append(fileNames, e.Name())
	}
	visit(top, fileNames)
	for _, d := range descend {
		if aspSkipDirNames[d] {
			continue
		}
		if strings.HasPrefix(d, ".") || strings.HasPrefix(d, "_") {
			continue
		}
		aspWalkPy(aspPyJoin(top, d), unreadable, visit)
	}
}

// aspCollectInputFace 对应 py `collect_input_face` ⇒ (face, embed 件数, 扫描面件数)。
func aspCollectInputFace(root string) ([]aspFileMT, int, int, []string) {
	var files []string
	var embeds []string
	var unreadable []string
	for _, rel := range aspInputRoots {
		base := aspPyJoin(root, rel)
		fi, err := os.Stat(base)
		if err != nil || !fi.IsDir() {
			continue
		}
		aspWalkPy(base, &unreadable, func(dirpath string, fnames []string) {
			for _, fn := range fnames {
				if strings.HasPrefix(fn, ".") || strings.HasPrefix(fn, "_") {
					continue
				}
				if strings.HasSuffix(fn, "_test.go") {
					continue
				}
				p := aspPyJoin(dirpath, fn)
				if strings.HasSuffix(fn, ".go") {
					files = append(files, p)
					data, rerr := os.ReadFile(p)
					if rerr != nil {
						// ★ B 类读失败 ⇒ 登记 + 判红（✗ 不再静默跳过）。
						unreadable = append(unreadable, aspPyRelpath("", p, root))
						continue
					}
					for _, line := range aspIterLines(string(data)) {
						m := aspEmbedRE.FindStringSubmatch(line)
						if m == nil {
							continue
						}
						for _, tok := range strings.Fields(m[1]) {
							for _, hit := range aspGlob(aspPyJoin(dirpath, tok)) {
								if st, serr2 := os.Stat(hit); serr2 == nil && !st.IsDir() {
									embeds = append(embeds, hit)
								}
							}
						}
					}
				} else if fn == "go.mod" || fn == "go.sum" {
					files = append(files, p)
				}
			}
		})
	}
	uniq := map[string]bool{}
	for _, p := range files {
		uniq[p] = true
	}
	for _, p := range embeds {
		uniq[p] = true
	}
	paths := make([]string, 0, len(uniq))
	for p := range uniq {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var face []aspFileMT
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			face = append(face, aspFileMT{path: p, mt: aspMtimeFloat(fi)})
		} else {
			// ★ B 类读失败 ⇒ 登记 + 判红（✗ 不再静默跳过）。
			unreadable = append(unreadable, aspPyRelpath("", p, root))
		}
	}
	emb := map[string]bool{}
	for _, p := range embeds {
		emb[p] = true
	}
	return face, len(emb), len(paths), unreadable
}

func aspMtimeFloat(fi os.FileInfo) float64 {
	mt := fi.ModTime()
	return float64(mt.Unix()) + float64(mt.Nanosecond())/1e9
}

func aspISO(epoch float64) string {
	sec := int64(epoch)
	nsec := int64((epoch - float64(sec)) * 1e9)
	return time.Unix(sec, nsec).UTC().Format("2006-01-02T15:04:05Z")
}

func aspLocal(epoch int64) string {
	return time.Unix(epoch, 0).Local().Format("2006-01-02 15:04:05")
}

// ═══════════════════════ 面A 提交身份判据 ═══════════════════════

// ★ 判据定义处**只有一处**：同包闸⑥ `check_manifest_freshness.go` 的 `mfCommitBase` ＋ `mfSameCommit`
//   （门㉕ `check_manifest_freshness_two_criteria.go` 也直接调这两个函数 ⇒ 三闸一份口径）。
//   本件**不许**再写第二份字符串比。2026-10-29 收口前这里写的就是反例 —— 三向前缀比：
//
//	HasPrefix(headFull, art) || HasPrefix(headShort, art) || HasPrefix(art, headShort)
//
//   ⇒ 只要**串前缀**撞上就判「同一笔」：形态上分不出「制品自报的就是这笔」还是「一笔同位前缀的别笔」。
//   实测可造：仓里存在与 HEAD 前 9 位同名的 ref（`git update-ref refs/heads/4ed9c02ba <A>`）时，
//   `git rev-parse 4ed9c02ba^{commit}` **解析到别笔**（git 自己报 `refname '…' is ambiguous`），
//   前缀比却仍判绿 ⇒ 面A 落「同一笔」、跳过祖先/分叉判定 = **假绿通道**。
//   正确口径（= 闸⑥，fail-closed）：两侧各自在**判树 `root`**（门74 判的是被测树/私有仓，✗ 不是 cwd）
//   里唯一化成 40 位全串后**逐字全串相等**才算同笔；歧义 / 解析不出 ⇒ **不同笔**，由面A 后续格落红或 BLOCKED。
//   拿不到判树 repo 上下文 ⇒ **判不了（BLOCKED）**，✗ 不许回退成前缀/包含比。

// aspCommitIdentity —— 面A 身份判据的三档结论（`aspCommitUnjudgeable` ⇒ 调用方必须 BLOCKED）。
type aspCommitIdentity int

const (
	aspCommitDifferent   aspCommitIdentity = iota // 不同笔（含「解析不出」· fail-closed）
	aspCommitSame                                 // 同一笔（唯一化后 40 位全串逐字相等）
	aspCommitUnjudgeable                          // 判不了：拿不到判树 repo 上下文 / HEAD 全串空
)

// aspSameCommit —— 面A「制品自报 commit ⟷ 现读 HEAD 是否同一笔」。判据**全权委托**闸⑥：
// `mfCommitBase`（剥第一个 `+` 及其后：`1ffaafec0+dirty` ⇒ `1ffaafec0`）⇒ `mfSameCommit`。
// 第二返回值非空 = 判不了的判词（`aspCommitUnjudgeable`），此时调用方落 BLOCKED。
func aspSameCommit(repo, artCommit, headFull string) (aspCommitIdentity, string) {
	if repo == "" {
		return aspCommitUnjudgeable, "拿不到判树（repo）上下文 ⇒ 起不了 git 面，身份判据无从落"
	}
	if headFull == "" {
		return aspCommitUnjudgeable, "现读 HEAD 全串为空"
	}
	base := mfCommitBase(artCommit)
	if base == "" {
		// 空串对不上任何提交：✗ 不许让「制品没写 sha」空过（与闸⑥ 同：空侧即不同笔）。
		return aspCommitDifferent, ""
	}
	if mfSameCommit(repo, base, headFull) {
		return aspCommitSame, ""
	}
	return aspCommitDifferent, ""
}

// ═══════════════════════ 主判据 ═══════════════════════

// aspJudge 对应 py `judge`（不打印；⇒ rc / lines / data）。data 保 py 的插入序。
func aspJudge(root, art string) (int, []string, aspDict) {
	cwd, _ := os.Getwd()
	root = aspPyAbspath(cwd, root)
	art = aspPyAbspath(cwd, art)
	var lines []string
	data := aspDict{{K: "root", V: root}, {K: "artifact", V: art}}
	add := func(k string, v any) { data = append(data, aspKV{K: k, V: v}) }

	lines = append(lines, "门74 制品↔源码两代分离（只读 · 现读对拍）")
	lines = append(lines, fmt.Sprintf("  制品侧 %s", art))

	ident, errMsg, raw := aspReadArtifactIdentity(art)
	if ident == nil {
		lines = append(lines, fmt.Sprintf("  ✗ 2 不给结论：%s", errMsg))
		if raw != "" {
			lines = append(lines, fmt.Sprintf("    制品自报原文：%s", strings.ReplaceAll(raw, "\n", " ⏎ ")))
		}
		lines = append(lines, "    ★ 「取不到数」不当绿 —— 无制品 / 认不出 ⇒ BLOCKED")
		add("reason", errMsg)
		return aspRCBlocked, lines, data
	}

	add("artifact_commit", ident.commit)
	add("artifact_dirty", ident.dirty)
	add("artifact_version", ident.version)
	add("artifact_build", ident.buildTime)
	dirtyMark := ""
	if ident.dirty {
		dirtyMark = "+dirty"
	}
	lines = append(lines, fmt.Sprintf("  制品侧：版本 %s · 代码 %s%s · 构建 %s（取自制品自身 · 嵌入段优先 · 读不出才跑 `--version`）",
		ident.version, ident.commitRaw, dirtyMark, ident.buildTime))

	headFull, okHead := aspGit(root, "rev-parse", "HEAD")
	if !okHead || headFull == "" {
		lines = append(lines, fmt.Sprintf("  ✗ 2 不给结论：源码侧 HEAD 取不到（%s 不是 git 仓 / git 不可用）", root))
		add("reason", "HEAD unavailable")
		return aspRCBlocked, lines, data
	}
	headShortRaw, okShort := aspGit(root, "rev-parse", "--short", "HEAD")
	headShort := headShortRaw
	if !okShort || headShort == "" {
		if len(headFull) >= 7 {
			headShort = headFull[:7]
		} else {
			headShort = headFull
		}
	}
	status, _ := aspGit(root, "status", "--porcelain")
	dirtyCount := 0
	for _, x := range aspSplitLines(status) {
		if aspPyStrip(x) != "" {
			dirtyCount++
		}
	}
	add("head_full", headFull)
	add("head_short", headShort)
	add("tree_dirty", dirtyCount)
	lines = append(lines, fmt.Sprintf("  源码侧 %s：HEAD %s（短 %s）· 工作树未提交 %d 件",
		root, headFull, headShort, dirtyCount))

	face, embedN, _, unreadable := aspCollectInputFace(root)
	if len(unreadable) > 0 {
		lines = append(lines, fmt.Sprintf("  ✗ 2 不给结论：制品输入面件读不了 %d 件（B 类读失败 ⇒ 登记 + 判红 · rc=2 · 读不到不许当健康）", len(unreadable)))
		for i, u := range unreadable {
			if i >= 20 {
				lines = append(lines, fmt.Sprintf("    · …另 %d 件", len(unreadable)-20))
				break
			}
			lines = append(lines, fmt.Sprintf("    · %s", u))
		}
		add("reason", "input face unreadable")
		return aspRCBlocked, lines, data
	}
	if len(face) == 0 {
		lines = append(lines, fmt.Sprintf("  ✗ 2 不给结论：制品输入面空转（%s 下 0 件可读 —— 空转不许当绿）",
			aspPyListJoin(aspInputRoots, " / ")))
		add("reason", "input face empty")
		return aspRCBlocked, lines, data
	}
	newest := face[0]
	for _, fm := range face[1:] {
		if fm.mt > newest.mt {
			newest = fm
		}
	}
	add("input_files", len(face))
	add("embed_files", embedN)
	add("newest_input", aspPyRelpath("", newest.path, root))
	add("newest_input_mtime", aspISO(newest.mt))
	lines = append(lines, fmt.Sprintf("  源码侧制品输入面：%d 件（含 go:embed 资产 %d 件）· 最后一次改动 %s  %s",
		len(face), embedN, aspISO(newest.mt), aspPyRelpath("", newest.path, root)))

	// ── 面A 提交面 ──
	// ★ 身份判据 = `aspSameCommit`（委托闸⑥ `mfCommitBase` ＋ `mfSameCommit` · 判树 = root · fail-closed）。
	//   ✗ 前缀比（2026-10-29 前那三向 `HasPrefix` 是假绿通道，见 `aspSameCommit` 上方注释）。
	artCommit := ident.commit
	identVerdict, identWhy := aspSameCommit(root, artCommit, headFull)
	if identVerdict == aspCommitUnjudgeable {
		lines = append(lines, fmt.Sprintf("  ✗ 2 不给结论：面A 提交身份判不了 —— %s（✗ 不回退成前缀/包含比）", identWhy))
		add("face_a", "**判不了**："+identWhy)
		add("reason", "commit identity unjudgeable")
		return aspRCBlocked, lines, data
	}
	same := identVerdict == aspCommitSame
	_, known := aspGit(root, "cat-file", "-e", artCommit)
	var behind *int
	var faceA string
	if same {
		faceA = "同一笔（制品自报 sha 就是现读 HEAD）"
	} else if known {
		if _, anc := aspGit(root, "merge-base", "--is-ancestor", artCommit, "HEAD"); anc {
			cntS, _ := aspGit(root, "rev-list", "--count", artCommit+"..HEAD")
			if cntS != "" && aspAllASCIIDigits(cntS) {
				if n, cerr := strconv.Atoi(cntS); cerr == nil {
					behind = &n
				}
			}
			bStr := "?"
			if behind != nil {
				bStr = strconv.Itoa(*behind)
			}
			faceA = fmt.Sprintf("制品那一代是 HEAD 的祖先 · 落后 %s 笔（建构之后又落了提交）", bStr)
		} else {
			faceA = "**分叉**：制品那一代不是现读 HEAD 的祖先（两条线）"
		}
	} else {
		faceA = "**制品那一代不在本仓对象库**（sha 不是本仓任何一代）"
	}
	add("face_a", faceA)
	if behind != nil {
		add("behind", *behind)
	} else {
		add("behind", nil)
	}
	add("ancestor_known", known)

	// ── 面B 时点面 ──
	buildEpoch := float64(ident.buildSec)
	var lagging []aspFileMT
	for _, fm := range face {
		// ★ GAP-20261025-02：建构时刻只有**秒精度**，而文件 mtime 带亚秒 ⇒ 同一秒内改的件
		//   会被判「落后」，逼人白白重编一次（实测连红两次：18:19:50 / 19:07:32 均同秒）。
		//   口径改成「至少新 1 秒才算落后」—— 同秒是无法分辨的，判不了就不判红。
		if fm.mt >= buildEpoch+1 {
			lagging = append(lagging, fm)
		}
	}
	sort.SliceStable(lagging, func(i, j int) bool { return lagging[i].mt > lagging[j].mt })
	add("lagging_count", len(lagging))
	lagList := []any{}
	for i, fm := range lagging {
		if i >= 10 {
			break
		}
		lagList = append(lagList, aspDict{
			{K: "file", V: aspPyRelpath("", fm.path, root)},
			{K: "mtime", V: aspISO(fm.mt)},
		})
	}
	add("lagging", lagList)

	// ── 面B 输入面面：**内容指纹优先**（P4 · `src_fp` · 2026-10-28）──
	// 判据：`bin/build-info.json` 记的 `src_fp`（建构那一刻输入面的逐件 blob sha 摘要）⟷ 现算 `src_fp`。
	//   逐字相等 ⇒ 制品已包含现读输入面（**不看 mtime**）。只有「记录无 src_fp」（旧制品）才回退 mtime，
	//   且**必须在输出里明写「回退：制品无 src_fp」**（✗ 不许静默 —— 静默回退 = 让人以为内容面已判过）。
	fpNow, fpFiles, fpErr := aspSrcFingerprint(root, face)
	recFP, recFiles, recPath, recBuild, recErr := aspRecordSrcFP(root)
	fpMode, fpNote := "mtime", aspNoFPFallback
	switch {
	case fpErr != nil:
		fpNote = fmt.Sprintf("回退：src_fp 算不出（%v）", fpErr)
	case recFP == "":
		if recErr != nil {
			fpNote = fmt.Sprintf("%s（%s 读不出：%v）", aspNoFPFallback, aspPyRelpath("", recPath, root), recErr)
		} else {
			fpNote = fmt.Sprintf("%s（%s 无该键）", aspNoFPFallback, aspPyRelpath("", recPath, root))
		}
	case recBuild != "" && ident.buildTime != "" && recBuild != ident.buildTime:
		// 记录不是**这件制品**那一趟写的 ⇒ 那份 src_fp 不是它的指纹（比了就是拿别人的指纹判这件 = 假红）。
		// 件/记录是否同代归面D（混代判据）管；面B 这里只回退时点面并**明写原因**。
		fpNote = fmt.Sprintf("回退：记录与制品非同代（记录 build_time %s ≠ 制品自报 %s ⇒ 那份 src_fp 不是这件制品的）", recBuild, ident.buildTime)
	default:
		fpMode = "content"
		fpNote = "" // 内容面**没有回退**（2026-10-29 · P4b）：--json 里也不许留一枚「回退：制品无 src_fp」误导人
	}
	faceBLag := len(lagging) > 0 // mtime 面（内容模式下 lagging 只是「点名提示」，不是判据）
	if fpMode == "content" {
		faceBLag = fpNow != recFP
	}
	add("fp_mode", fpMode)
	add("source_fp", fpNow)
	add("record_src_fp", recFP)
	add("fp_files", fpFiles)
	add("record_src_fp_files", recFiles)
	add("fp_note", fpNote)

	lines = append(lines, fmt.Sprintf("  面A 提交面：%s", faceA))
	early := "不早于"
	concl := "制品已包含现读输入面"
	if faceBLag {
		early = "早于"
		concl = "**落后**"
	}
	if fpMode == "content" {
		cmp := "逐字相等 ⇒ 制品已包含现读输入面（**判内容 · 不看 mtime**）"
		if faceBLag {
			cmp = "**不符 ⇒ 落后**（现读输入面的内容与建构那一刻不一样）"
		}
		lines = append(lines, fmt.Sprintf("  面B 输入面面（内容指纹 · src_fp）：现算 %d 件 %s ⟷ 制品记录 %d 件 %s ⇒ %s",
			fpFiles, fpNow, recFiles, recFP, cmp))
	} else {
		lines = append(lines, fmt.Sprintf("  面B 时点面：%s ⇒ 制品建构 %s（%s）%s 输入面最后一次改动 %s  ⇒ %s",
			fpNote, ident.buildTime, aspLocal(ident.buildSec), early, aspISO(newest.mt), concl))
	}
	// ★ 清单面三格（P4b · 2026-10-29）：`内容面` / `回退` / `判树缺件` 分开写 ——
	//   本修只换**枚举口径**（按记录清单取数，不再按判树自己的名单取），判据强度一格未降：
	//   内容变了仍红并点名，判树缺件单列且只有物化树形态才豁免。实现见 check_artifact_source_parity_srcfp.go。
	if fpMode == "content" {
		a := aspFPNamesLast(root, face, recFP, recFiles)
		lines = append(lines, aspFaceBListGrid(root, face, recFP, recFiles, recPath)...)
		// 机器面（--json）同三格：清单口径 / 判树缺件件数 / 内容变了件数（人面看上面那几行）。
		add("fp_names_mode", a.List.Status)
		add("judge_missing_count", len(a.Missing))
		add("judge_changed_count", len(a.Changed))
		add("judge_extra_count", len(a.Extras))
	}

	// 落后档的措辞随判据面走（内容面：mtime 只作点名提示；时点面：mtime 就是判据）。
	sepHead := "  ✗ 1 **分离（落后）**：制品建构之后，下列制品输入面又改过 —— 这些改动没进制品："
	sepFileFmt := "    · %s（源码侧 %s ＞ 制品侧 %s）"
	if fpMode == "content" {
		sepHead = "  ✗ 1 **分离（内容面不符）**：现读输入面的内容指纹 ⟷ 制品记录不一致 ⇒ 这些改动没进制品" +
			"（**mtime 只作点名提示 · 不作判据**）："
		sepFileFmt = "    · %s（mtime 提示 %s ＞ 制品建构 %s）"
	}
	lines = append(lines, fmt.Sprintf("  面C 脏标记：制品自报 %s —— dirty 是常态（建构时工作树有未提交改动），"+
		"**本件不因 dirty 判红**", func() string {
		if ident.dirty {
			return "+dirty"
		}
		return "无 dirty"
	}()))

	rc := aspRCOK
	if faceBLag {
		rc = aspRCFail
		lines = append(lines, sepHead)
		for i, fm := range lagging {
			if i >= 10 {
				break
			}
			lines = append(lines, fmt.Sprintf(sepFileFmt,
				aspPyRelpath("", fm.path, root), aspISO(fm.mt), ident.buildTime))
		}
		// 内容模式下 mtime 只是提示 ⇒ 提示为空 / 件数变了，都要如实说清（✗ 让「不符」变成无解释的红）。
		if fpMode == "content" {
			if len(lagging) == 0 {
				lines = append(lines, "    · 逐件 mtime 提示为空 —— 改动件的磁盘 mtime 不晚于建构时刻（旧时点面**看不见**这种改动；"+
					"内容指纹看得见）⇒ 点名靠不住时以「内容不符」为准，按治法整批重编")
			}
			if recFiles > 0 && recFiles != fpFiles {
				lines = append(lines, fmt.Sprintf("    · 件数 %d ≠ 记录 %d：输入面有件增/删（mtime 面同样看不见删件）", fpFiles, recFiles))
			}
		}
		if len(lagging) > 10 {
			lines = append(lines, fmt.Sprintf("    · …另 %d 件（同一判据，此处只列前 10）", len(lagging)-10))
		}
		lines = append(lines, "    ⇒ 治法：`zerg build all`（**全量档**）重编（旧件自动留档入 bin/_history/）")
	} else if !known {
		rc = aspRCBlocked
		lines = append(lines, "  ✗ 2 不给结论：面A 说「制品那一代不在本仓对象库」⇒ 两代关系判不了（不猜、不当绿）")
	} else if behind != nil && *behind > 0 {
		lines = append(lines, fmt.Sprintf("  ✓ 0 同源（提交面落后 %d 笔是**常态**：先改 → 重编 → 再提交，制品已含 HEAD 的内容；"+
			"判据落在面B）", *behind))
	} else if same {
		lines = append(lines, "  ✓ 0 同源：面A 同笔 · 面B 未落后")
	} else {
		// 面A 不是同笔、behind 也取不到（= 制品那一代不是 HEAD 的祖先 ⇒ 分叉）：✗ 不许冒「面A 同笔」
		// —— 前缀比时代这一格正是这么写出假绿的（实测：相撞前缀 + 分叉 ⇒ 旧件打「同一笔」）。
		lines = append(lines, "  ✓ 0 同源（面A ≠ 同笔：制品那一代不是现读 HEAD 的祖先 ⇒ **分叉** · 退码归面B："+
			"面B 未落后 ⇒ 同源）")
	}
	add("rc", rc)
	add("rc_name", aspRCName[rc])
	return rc, lines, data
}

func aspAllASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ═══════════════════════ 自检（合成夹具 · 一律落临时树） ═══════════════════════

func aspRunGitIn(dir string, args ...string) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdout = &bytes.Buffer{}
	cmd.Stderr = &bytes.Buffer{}
	_ = cmd.Run()
}

// aspMkRepo 对应 py `_mk_repo`：合成一个真 git 仓（一筆提交 + 一个 core/*.go 输入件）。
func aspMkRepo(tmp, tag, shaBody string) string {
	r := aspPyJoin(tmp, tag)
	_ = os.MkdirAll(aspPyJoin(r, "core"), 0o755)
	_ = os.WriteFile(aspPyJoin(r, "core", "a.go"), []byte("package main\n"+shaBody+"\n"), 0o644)
	aspRunGitIn(r, "init", "-q")
	aspRunGitIn(r, "-c", "user.email=s@x", "-c", "user.name=s", "add", "-A")
	aspRunGitIn(r, "-c", "user.email=s@x", "-c", "user.name=s", "commit", "-qm", "x")
	return r
}

// aspFakeArtifact 对应 py `_fake_artifact`：写一个自报身份的假制品 shell 脚本。
func aspFakeArtifact(root, name, commit, buildISO string, dirty bool) string {
	p := aspPyJoin(root, name)
	d := ""
	if dirty {
		d = "+dirty"
	}
	content := "#!/bin/sh\necho \"zerg 2.5.12 " + commit + d + " " + buildISO + "\"\n"
	_ = os.WriteFile(p, []byte(content), 0o755)
	return p
}

// aspSetMtime 对应 py `_set_mtime`：把件 mtime 钉到指定 ISO 时刻。
func aspSetMtime(path, iso string) {
	t, err := time.Parse("2006-01-02T15:04:05Z", iso)
	if err != nil {
		return
	}
	_ = os.Chtimes(path, t, t)
}

func aspFirst16(s string) string {
	if len(s) > 16 {
		return s[:16]
	}
	return s
}

// aspDictGetStr —— data 面取字符串（缺键 / 非字符串 ⇒ ""）。测试件用。
func aspDictGetStr(d aspDict, k string) string {
	for _, kv := range d {
		if kv.K == k {
			if s, ok := kv.V.(string); ok {
				return s
			}
		}
	}
	return ""
}

func aspDictGetInt(d aspDict, k string) int {
	for _, kv := range d {
		if kv.K == k {
			if n, ok := kv.V.(int); ok {
				return n
			}
		}
	}
	return -999999
}

func aspDictHas(d aspDict, k string) bool {
	for _, kv := range d {
		if kv.K == k {
			return true
		}
	}
	return false
}

func aspRepr(v any) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case bool:
		if t {
			return "True"
		}
		return "False"
	case int:
		return strconv.Itoa(t)
	case string:
		return "'" + strings.ReplaceAll(strings.ReplaceAll(t, "\\", "\\\\"), "'", "\\'") + "'"
	}
	return fmt.Sprintf("%v", v)
}

func aspAnyEq(a, b any) bool {
	switch x := a.(type) {
	case int:
		y, ok := b.(int)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case nil:
		return b == nil
	}
	return false
}

// aspSelfTest 对应 py `run_self_test`（合成夹具 · 真起 git 子进程 · 打印逐字对齐）。
func aspSelfTest(stdout, stderr io.Writer) int {
	total, bad := 0, 0
	chk := func(name string, got, want any) {
		total++
		if !aspAnyEq(got, want) {
			bad++
			fmt.Fprintf(stdout, "  ✗ 断言失败：%s —— 得到 %s，期望 %s\n", name, aspRepr(got), aspRepr(want))
		}
	}
	fmt.Fprint(stdout, "门74 制品↔源码两代分离 · 自检（合成夹具 · 临时树）\n")
	tmp, err := os.MkdirTemp("", "g74-selftest-")
	if err != nil {
		fmt.Fprint(stdout, "自检跑不了：造不出临时目录\n")
		return 1
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	// ① 正控：制品 sha = HEAD 短 sha，且建构晚于输入面 ⇒ rc=0
	r1 := aspMkRepo(tmp, "same", "// v1")
	h1, _ := aspGit(r1, "rev-parse", "HEAD")
	a1 := aspFakeArtifact(r1, "art1", aspFirst16(h1), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r1, "core", "a.go"), "2026-09-28T09:00:00Z")
	rc1, _, _ := aspJudge(r1, a1)
	chk("① 制品 sha = HEAD 且建构不早于输入面 ⇒ rc=0", rc1, 0)

	// ② 分离（落后）：制品建构早于输入面最后一次改动 ⇒ rc=1 且点名那一件
	r2 := aspMkRepo(tmp, "lag", "// v1")
	h2, _ := aspGit(r2, "rev-parse", "HEAD")
	a2 := aspFakeArtifact(r2, "art2", aspFirst16(h2), "2026-09-27T00:00:00Z", false)
	aspSetMtime(aspPyJoin(r2, "core", "a.go"), "2026-09-28T09:00:00Z")
	rc2, lines2, _ := aspJudge(r2, a2)
	chk("② 制品建构早于输入面改动 ⇒ rc=1（真落后）", rc2, 1)
	chk("② 逐条点名分在哪（报的是 core/a.go）", aspCountContains(lines2, "· core/a.go（源码侧"), 1)
	chk("② 报告里同时印出两侧值（制品侧建构时刻）", aspCountContains(lines2, "2026-09-27T00:00:00Z") >= 1, true)

	// ③ 负控（换回）：同一夹具把制品换回「建构晚于输入面」⇒ 回 0
	r3 := aspMkRepo(tmp, "back", "// v1")
	h3, _ := aspGit(r3, "rev-parse", "HEAD")
	a3 := aspFakeArtifact(r3, "art3", aspFirst16(h3), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r3, "core", "a.go"), "2026-09-28T09:00:00Z")
	rc3, _, _ := aspJudge(r3, a3)
	chk("③ 负控（换回）⇒ rc=0", rc3, 0)

	// ④ ★ 反误报：dirty 常态 + 提交面落后 ⇒ 必须 rc=0
	r4 := aspMkRepo(tmp, "dirty", "// v1")
	aspRunGitIn(r4, "-c", "user.email=s@x", "-c", "user.name=s", "commit", "-q", "--allow-empty", "-m", "y")
	h4old, _ := aspGit(r4, "rev-list", "--max-count=1", "HEAD~1")
	a4 := aspFakeArtifact(r4, "art4", aspFirst16(h4old), "2026-09-28T10:00:00Z", true)
	aspSetMtime(aspPyJoin(r4, "core", "a.go"), "2026-09-28T09:00:00Z")
	rc4, lines4, d4 := aspJudge(r4, a4)
	chk("④ dirty + 提交面落后 1 笔 + 建构不早于输入面 ⇒ rc=0（禁把常态判红）", rc4, 0)
	chk("④ 面C 如实登记了 dirty", aspCountContains(lines4, "面C 脏标记：制品自报 +dirty"), 1)
	chk("④ 面A 如实说明落后笔数", aspDictGetInt(d4, "behind"), 1)

	// ⑤ 取数面拿不到（制品不在盘）⇒ rc=2
	rc5, lines5, _ := aspJudge(r3, aspPyJoin(tmp, "没有这一件", "zerg"))
	chk("⑤ 制品不在盘 ⇒ rc=2（不给结论）", rc5, 2)
	chk("⑤ 报的是「制品不在盘」", aspCountContains(lines5, "制品不在盘"), 1)

	// ⑥ 制品自报面认不出 ⇒ rc=2
	badp := aspPyJoin(r3, "art-bad")
	_ = os.WriteFile(badp, []byte("#!/bin/sh\necho 我不知道\n"), 0o755)
	rc6, lines6, _ := aspJudge(r3, badp)
	chk("⑥ 自报面认不出 ⇒ rc=2", rc6, 2)
	chk("⑥ 报的是「自报面认不出」", aspCountContains(lines6, "自报面认不出"), 1)

	// ⑦ 制品那一代不在本仓对象库 ⇒ rc=2
	a7 := aspFakeArtifact(r3, "art7", "deadbee1234", "2026-09-28T10:00:00Z", false)
	rc7, _, _ := aspJudge(r3, a7)
	chk("⑦ 制品 sha 不是本仓对象 ⇒ rc=2（判不了）", rc7, 2)

	// ⑦a ★ 面A 身份判据（2026-10-29 收口）：委托闸⑥ `mfCommitBase` ＋ `mfSameCommit`（一份口径）。
	// 三格钉方向：真同一笔（短 sha）⇒ 同一笔 · 前缀相撞但 git 解析到别笔 ⇒ 不同笔 · 拿不到判树 ⇒ 判不了。
	r7a := aspMkRepo(tmp, "ident", "// v1")
	h7a, _ := aspGit(r7a, "rev-parse", "HEAD")
	aspRunGitIn(r7a, "-c", "user.email=s@x", "-c", "user.name=s", "commit", "-q", "--allow-empty", "-m", "y")
	h7b, _ := aspGit(r7a, "rev-parse", "HEAD")
	s7b, _ := aspGit(r7a, "rev-parse", "--short", "HEAD")
	v7a, _ := aspSameCommit(r7a, s7b, h7b)
	chk("⑦a 短 sha（真同一笔）⇒ 同一笔", int(v7a), int(aspCommitSame))
	// 造「前缀相撞」：HEAD 前 9 位同名 ref 钉在**前一笔**上 ⇒ git 自己报 refname ambiguous 并解析到前一笔。
	pfx7 := h7b[:9]
	aspRunGitIn(r7a, "update-ref", "refs/heads/"+pfx7, h7a)
	got7, _ := aspGit(r7a, "rev-parse", "--verify", "--quiet", pfx7+"^{commit}")
	chk("⑦a 该前缀在 git 面确实解析到**前一笔**（相撞不是靠猜）", got7, h7a)
	v7b, _ := aspSameCommit(r7a, pfx7, h7b)
	chk("⑦a 前缀相撞但不同笔 ⇒ 不同笔（旧三向前缀比在此格判绿 = 假绿通道）", int(v7b), int(aspCommitDifferent))
	v7c, _ := aspSameCommit("", pfx7, h7b)
	chk("⑦a 拿不到判树 repo（空）⇒ 判不了（BLOCKED 档 · ✗ 回退成前缀比）", int(v7c), int(aspCommitUnjudgeable))

	// ⑧ 输入面空转 ⇒ rc=2
	r8 := aspPyJoin(tmp, "empty")
	_ = os.MkdirAll(aspPyJoin(r8, "core"), 0o755)
	aspRunGitIn(r8, "init", "-q")
	a8 := aspFakeArtifact(r8, "art8", strings.Repeat("0", 16), "2026-09-28T10:00:00Z", false)
	rc8, _, _ := aspJudge(r8, a8)
	chk("⑧ 输入面空转 ⇒ rc=2（空转不许当绿）", rc8, 2)

	// ⑨ 测试件不算制品输入面（*_test.go 改了不许判红）
	r9 := aspMkRepo(tmp, "testonly", "// v1")
	h9, _ := aspGit(r9, "rev-parse", "HEAD")
	a9 := aspFakeArtifact(r9, "art9", aspFirst16(h9), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r9, "core", "a.go"), "2026-09-28T09:00:00Z")
	tp := aspPyJoin(r9, "core", "a_test.go")
	_ = os.WriteFile(tp, []byte("package main\n"), 0o644)
	aspSetMtime(tp, "2026-09-28T11:00:00Z")
	rc9, _, _ := aspJudge(r9, a9)
	chk("⑨ 只改了 *_test.go ⇒ rc=0（测试件不进制品）", rc9, 0)

	// ⑩ 自门嵌入口径点到的资产改了要判红（资产是编译进制品的）
	r10 := aspMkRepo(tmp, "embed", "// v1")
	_ = os.WriteFile(aspPyJoin(r10, "core", "a.go"),
		[]byte("package main\n\n//go:embed asset.json\nvar raw string\n"), 0o644)
	_ = os.WriteFile(aspPyJoin(r10, "core", "asset.json"), []byte("{}\n"), 0o644)
	aspRunGitIn(r10, "-c", "user.email=s@x", "-c", "user.name=s", "add", "-A")
	aspRunGitIn(r10, "-c", "user.email=s@x", "-c", "user.name=s", "commit", "-qm", "e")
	h10, _ := aspGit(r10, "rev-parse", "HEAD")
	a10 := aspFakeArtifact(r10, "art10", aspFirst16(h10), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r10, "core", "a.go"), "2026-09-28T09:00:00Z")
	aspSetMtime(aspPyJoin(r10, "core", "asset.json"), "2026-09-28T11:00:00Z")
	rc10, lines10, d10 := aspJudge(r10, a10)
	chk("⑩ go:embed 资产被现读认了出来（1 件）", aspDictGetInt(d10, "embed_files"), 1)
	chk("⑩ 资产改了（建构之后）⇒ rc=1", rc10, 1)
	chk("⑩ 点名的是 core/asset.json", aspCountContains(lines10, "· core/asset.json（源码侧"), 1)

	// ⑩a-⑩d 面B **内容指纹**（P4 · `src_fp` · 2026-10-28）——四格成对：正控 / 负控一 / 负控二 / matRoot 探针。
	// ★ 编号避让：⑫-⑱ 已被「面D 批次面」那一笔占用（本件只占 ⑩a-⑩d，不改既有编号）。
	// ⑩a 正控：记录里的 `src_fp` == 同树现算值 ⇒ rc=0，且走的是**内容面**（不是回退）。
	r10a := aspMkRepo(tmp, "srcfp-ok", "// v1")
	h10a, _ := aspGit(r10a, "rev-parse", "HEAD")
	a10a := aspFakeArtifact(r10a, "art10a", aspFirst16(h10a), "2026-09-28T10:00:00Z", false)
	aspSetMtime(aspPyJoin(r10a, "core", "a.go"), "2026-09-28T09:00:00Z")
	_, fp10a := aspWriteSrcFPRecord(r10a, "2026-09-28T10:00:00Z", true)
	rc10a, lines10a, _ := aspJudge(r10a, a10a)
	chk("⑩a 正控：记录 src_fp ⟷ 同树现算 逐字相等 ⇒ rc=0", rc10a, 0)
	chk("⑩a 走内容面（印「内容指纹」且**不**印回退）",
		aspCountContains(lines10a, "面B 输入面面（内容指纹 · src_fp）")+aspCountContains(lines10a, aspNoFPFallback), 1)
	chk("⑩a 印出的记录值就是现算值（逐字）", fp10a != "" && aspCountContains(lines10a, fp10a) == 1, true)

	// ⑩b 负控一：改输入面**一个字节**（不重建）⇒ rc=1 且点名那一件（内容面看得见 mtime 面看不见的改法）。
	_ = os.WriteFile(aspPyJoin(r10a, "core", "a.go"), []byte("package main\n// v1!\n"), 0o644)
	rc10b, lines10b, _ := aspJudge(r10a, a10a)
	chk("⑩b 负控一：改输入面一个字节（不重建）⇒ rc=1", rc10b, 1)
	chk("⑩b 负控一点名改过的那一件（core/a.go）", aspCountContains(lines10b, "· core/a.go（mtime 提示"), 1)
	chk("⑩b 判据写的是「内容面不符」（不是时点面）", aspCountContains(lines10b, "分离（内容面不符）"), 1)

	// ⑩c 负控二：记录里**没有** `src_fp`（旧制品）⇒ 回退 mtime，且输出**必须**出现「回退：制品无 src_fp」。
	aspWriteSrcFPRecord(r10a, "2026-09-28T10:00:00Z", false)
	rc10c, lines10c, _ := aspJudge(r10a, a10a)
	chk("⑩c 负控二：记录无 src_fp ⇒ 输出明写「回退：制品无 src_fp」", aspCountContains(lines10c, aspNoFPFallback), 1)
	chk("⑩c 回退后真按 mtime 判（刚改过的件 mtime 新 ⇒ rc=1，✗ 不是静默放行）", rc10c, 1)
	chk("⑩c 回退档印的是「时点面」（✗ 不冒充内容面）", aspCountContains(lines10c, "面B 时点面"), 1)

	// ⑩d ★ matRoot 探针（本修要治的病）：**同内容、mtime 全新**的树 ⇒ 必须 rc=0。
	// 形状 = 34 号物化索引树（`.zerg-gate-idx-*`）：`git checkout-index --prefix` 把整棵索引重写一遍
	// ⇒ 每件 mtime 都是物化时刻 ⇒ 旧时点面**恒**判「落后」（实测假红：shared/resources / core/monitor.go）；
	// 内容面据 `src_fp` 判 ⇒ 同源。★ 这一格若红，说明修法没治到病。
	r10d := aspMkRepo(tmp, "srcfp-matroot", "// v1")
	h10d, _ := aspGit(r10d, "rev-parse", "HEAD")
	a10d := aspFakeArtifact(r10d, "art10d", aspFirst16(h10d), "2026-09-28T10:00:00Z", false)
	_, fp10d := aspWriteSrcFPRecord(r10d, "2026-09-28T10:00:00Z", true)
	if face10d, _, _, _ := aspCollectInputFace(r10d); len(face10d) > 0 {
		for _, fm := range face10d { // 「物化」：内容一字不动，只把 mtime 推到建构之后
			aspSetMtime(fm.path, "2026-09-28T12:00:00Z")
		}
	}
	rc10d, lines10d, d10d := aspJudge(r10d, a10d)
	chk("⑩d matRoot 探针：同内容 · mtime 全新 ⇒ rc=0（旧时点面在这一格必判红）", rc10d, 0)
	chk("⑩d 夹具真造出了「mtime 面判落后」（lagging_count>0 ⇒ 旧判据确会红）", aspDictGetInt(d10d, "lagging_count") > 0, true)
	chk("⑩d 指纹未变（记录值仍逐字相等 ⇒ 判的是内容，不是 mtime）", fp10d != "" && aspCountContains(lines10d, fp10d) == 1, true)

	// ⑩e 分格：记录与制品**不同代**（记录 build_time ≠ 制品自报）⇒ 那份 src_fp 不是这件制品的
	// ⇒ **不用**内容面：回退时点面并明写原因（拿别人的指纹判这件 = 又造一枚假红；件/记录同代与否归面D）。
	r10e := aspMkRepo(tmp, "srcfp-foreign", "// v1")
	h10e, _ := aspGit(r10e, "rev-parse", "HEAD")
	a10e := aspFakeArtifact(r10e, "art10e", aspFirst16(h10e), "2026-09-28T10:00:00Z", false)
	aspWriteSrcFPRecord(r10e, "2026-09-28T09:00:00Z", true)              // 记录那一趟 ≠ 这件制品那一趟
	aspSetMtime(aspPyJoin(r10e, "core", "a.go"), "2026-09-28T11:00:00Z") // 时点面会说「落后」
	rc10e, lines10e, _ := aspJudge(r10e, a10e)
	chk("⑩e 记录与制品非同代 ⇒ 输出明写「回退：记录与制品非同代」", aspCountContains(lines10e, "回退：记录与制品非同代"), 1)
	chk("⑩e 回退后按 mtime 判（mtime 新 ⇒ rc=1；若误比内容指纹会得 0）", rc10e, 1)
	chk("⑩e 印的是「时点面」（✗ 不冒充内容面）", aspCountContains(lines10e, "面B 时点面"), 1)

	// ⑪ --json 面可解析且字段齐
	_, _, dj := aspJudge(r1, a1)
	chk("⑪ --json 面字段齐（rc / 制品侧 / 源码侧三格）",
		aspDictHas(dj, "rc") && aspDictHas(dj, "artifact_commit") && aspDictHas(dj, "head_full"), true)

	// ⑩f-⑩j 清单面（P4b · `src_fp_names_*` · 2026-10-29）—— 实现在 srcfp.go（判据件同包）。
	tNames, bNames := aspSrcFPNamesSelfTest(stdout, tmp)
	total += tNames
	bad += bNames

	fmt.Fprintf(stdout, "── 自检结论：断言 %d 条 · 失败 %d 条 ──\n", total, bad)
	if bad == 0 {
		return 0
	}
	return 1
}

// ═══════════════════════ 入口 ═══════════════════════

func aspArgErr(stderr io.Writer, detail string) int {
	fmt.Fprint(stderr, aspUsageText)
	fmt.Fprintf(stderr, "%s: error: %s\n", aspProg, detail)
	return aspRCBlocked
}

// aspRepoRoot —— py 从 `__file__` 上溯两层；Go 无 __file__ ⇒ 从 cwd 上溯找最近的含 `.git` 的祖先
// （见声明行 (a) · 判据本质需要一棵 git 仓）。
func aspRepoRoot(cwd string) string {
	d := cwd
	for i := 0; i < 12; i++ {
		if _, err := os.Stat(aspPyJoin(d, ".git")); err == nil {
			return d
		}
		parent := aspPyDirname(d)
		if parent == d || parent == "" {
			break
		}
		d = parent
	}
	return cwd
}

// checkArtifactSourceParityGateMain —— 入口（= py `main()`）。
func checkArtifactSourceParityGateMain(stdout, stderr io.Writer, argv []string) int {
	root, artifact := "", ""
	haveRoot, haveArtifact := false, false
	asJSON, selfTest, listRules, wantHelp := false, false, false, false
	i := 0
	for i < len(argv) {
		a := argv[i]
		switch {
		case a == "-h" || a == "--help":
			wantHelp = true
		case a == "--root":
			if i+1 >= len(argv) {
				return aspArgErr(stderr, "argument --root: expected one argument")
			}
			i++
			root, haveRoot = argv[i], true
		case strings.HasPrefix(a, "--root="):
			root, haveRoot = a[len("--root="):], true
		case a == "--artifact":
			if i+1 >= len(argv) {
				return aspArgErr(stderr, "argument --artifact: expected one argument")
			}
			i++
			artifact, haveArtifact = argv[i], true
		case strings.HasPrefix(a, "--artifact="):
			artifact, haveArtifact = a[len("--artifact="):], true
		case a == "--json":
			asJSON = true
		case a == "--self-test":
			selfTest = true
		case a == "--list-rules":
			listRules = true
		default:
			return aspArgErr(stderr, "unrecognized arguments: "+a)
		}
		i++
	}
	if wantHelp {
		fmt.Fprint(stdout, aspHelpText)
		return aspRCOK
	}
	if listRules {
		fmt.Fprint(stdout, aspRulesText)
		return aspRCOK
	}
	if selfTest {
		return aspSelfTest(stdout, stderr)
	}

	cwd, _ := os.Getwd()
	r := root
	if !haveRoot {
		r = aspRepoRoot(cwd)
	}
	rt := aspPyAbspath(cwd, r)
	at := artifact
	if !haveArtifact {
		at = aspPyJoin(rt, "bin/zerg")
	}
	at = aspPyAbspath(cwd, at)
	rc, lines, data := aspJudge(rt, at)
	if asJSON {
		fmt.Fprintln(stdout, aspJSONDump(data))
	} else {
		for _, ln := range lines {
			fmt.Fprintln(stdout, ln)
		}
	}
	return rc
}

// ═══════════════════════ 未覆盖面（照实声明 · ✗ 不声称逐字对齐） ═══════════════════════
//
// ① argparse 帮助/用法正文：`-h` / `--help` 与用法错的**正文**按本机默认宽度逐字抄入；COLUMNS 变宽/变窄时
//    argparse 会换行不同 ⇒ 该档只在默认宽度下逐字同。用法错（未知旗标 / 缺值）的 error 行正文与 argparse 逐字对齐，
//    但 argparse 支持的**前缀缩写**（`--sel` ⇒ `--self-test`）本件**未实现** ⇒ 该形态本件 rc=2。
// ② 制品「跑不起来」档：py 打 `跑不起来：[Errno 13] Permission denied: '<p>'` ⟷ Go 打 `跑不起来：fork/exec <p>: permission denied`
//    ⇒ 该格**只对齐 rc=2 与首句**，OS 错误正文不复刻（含本机 errno 文本）。
// ③ 制品自报 build 字段越界（如 `2026-99-99T99:99:99Z` 过正则但 strptime 失败）：py 裸回溯 rc=1（C 类）⇒
//    本件 fail-closed 改 rc=2 ＋ 具名文案 ⇒ 与 py 该档 rc 不同（py 该档无正文可比）。
// ④ 正则 Unicode 语义差：py `\s`/`\S`/`\d` 默认 Unicode ⟷ Go RE2 ASCII ⇒ 制品自报行含 U+00A0 一类空白时可能分叉
//    （现役 `bin/zerg --version` 实测纯 ASCII · 不触发）；`\d{4}` 同理。
// ⑤ `str.isdigit()` 认 Unicode 数字 ⟷ 本件 `aspAllASCIIDigits` 只认 ASCII ⇒ git 返回非 ASCII 数字时该档不同
//    （git 恒出 ASCII ⇒ 不触发）。
// ⑥ 读文本时的非法 UTF-8：py `errors='replace'` 按非法**序列**替换一个 U+FFFD ⟷ Go 保留原字节 ⇒ 只在
//    非法 UTF-8 的 `.go` 件上分叉（真仓恒合法 UTF-8 ⇒ 不触发）。
// ⑦ 文件遍历的 `\v`/`\f`/`\x1c` 一类「行边界」：py 文件迭代按 universal newlines（仅 \n \r \r\n）⟷ 本件
//    `aspIterLines` 同 ⇒ 该面**已对齐**；但 `str.splitlines()` 面（制品 stdout 解析）本件用 `aspSplitLines` 全对齐。
// ⑧ 外部工具链面：本件依赖 `git`（自检 + 判据）与系统 exec ⇒ 版本面差列入未覆盖面；回执报工具链指纹。
// ⑨ B 类真口子（逐字照搬 · ✗ 不擅自改成红）：`os.walk` 读不了的**目录**静默跳过（onerror=None）·
//    读不了的 `.go` 件静默不做 embed 扫描（`except OSError: pass`）· `os.stat` 失败的件静默移出输入面
//    （`except OSError: pass`）⇒ 被跳过的件既不进「可判」也不进「判不了」。经 `check_artifact_source_parity_test.go`
//    的专测子用例把这个现状钉住（日后谁修了口子，用例立刻红）。
// ⑩ 自指面：本件落在自门扫描面（`core/**/*.go`）内 ⇒ 处理 = 全文零物理行以自门嵌入口径原串起头（描述式写）⇒
//    自门现读本件**新增 embed 资产 0**；但**新增 1 个输入面件**（这是件存在的必然，非缺陷）⇒ input_files +1。
// ⑪ 只读面：本件不写仓内仓外任何件（自检夹具落 `os.MkdirTemp` 临时树并 `defer os.RemoveAll` 回收，
//    与 py 的 `shutil.rmtree` 对应）· 不重编 · 不跑 go build/go test · 不读状态目录。
// ⑫ **面A 同笔判据的口径差（2026-10-29 收口 · 有意为之，✗ 不算复刻缺陷）**：本件 2026-10-29 前的实现
//    （与 py 逐字同构的那段）是三向**前缀**比 —— `HasPrefix(headFull,c) || HasPrefix(headShort,c) ||
//    HasPrefix(c,headShort)` ⇒ 串前缀一撞就判「同一笔」（实测：40 位 sha 只改末位、或 HEAD 前 9 位同名
//    ref 钉在别笔上，旧口径全判绿 = 假绿通道）。本件改成与闸⑥/门㉕ **同一份实现**（`mfCommitBase` ＋
//    `mfSameCommit`：各侧 `git rev-parse --verify <rev>^{commit}` 唯一化成 40 位全串后**逐字全串相等**）
//    ⇒ 歧义 / 解析不出即「不同笔」· 拿不到判树即 BLOCKED。
//    后果：旧前缀比的假绿格在现口径转红（判词落「落后 N 笔」/「分叉」/BLOCKED）；真同笔（短 sha
//    ⟷ 全串）仍判绿（git 唯一化后相等）⇒ 真仓读数不变（实测逐字相同，见回执 asp-same-commit-20261029.md）。
