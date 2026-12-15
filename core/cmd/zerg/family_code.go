// family_code.go —— 码面只读一条（§九 I1 · 缺口-命令面-20260921 §十一 P0-1）。
//
// 为什么它排 P0 第一位：今天手搓的 **168 行里 `grep` / `git grep` 占 37 行（最大一类）**，
// 而命令面**零覆盖**；设计稿 §二 2.3 逐字「AI agent 不许绕过命令面直拼 curl/shell」——
// 「读码」正是每一次自开发的第一环。所以它不是「顺手加一个」，是**入口**。
//
// 口径（照 §十一 P0-1 的形态，不自造）：
//
//	形态 `zerg code find <正则> [旗标…]` —— **旗标全表以 `main.go` 的树真源用法串为准**
//	  （本件**不另抄第二份**：抄了必与树真源漂 —— 缺口 `GAP-20260927-301`）
//	输出 `path/line/text` 逐条 + 命中数（人面表格 · 机器面六键包封）
//	退码 `0` 有命中 / `1` 零命中（**不是错**，是「没有」）/ `2` 用法错（正则坏）/ `8` 仓根/面读不到
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// codeScanSkipDirs —— 扫码排除表（与 §十七/§二十一 各处复跑命令**同一套**口径；
// 另把 `bin` 与对象仓排除掉：它们不是「码」，扫进去只会把命中数灌水）。
//
// ★ 2026-09-29（缺口 `GAP-20260927-66` + `GAP-20260927-72`）：由「固定点名单」改成「规则 + 白名单」，
//
//	三件事（**不新立第三张表** —— 名字与口径直接照 `scripts/gates/check-hardcoded-private-paths.py`
//	的 `SKIP_DIRS` 那一份）：
//	① 运行期/工具态目录**点名**（那份口径里的 `__pycache__`/`.pytest_cache`/`.zerg`/`.codegraph`/
//	   `.hermes`/`.cache` 等；本表只补 `__pycache__` 这一类**不带点**的名字，带点的走规则②）；
//	② 其余**任何以 `.` 开头的目录一律跳过**（= 那份口径注释「以 `.` 开头的目录一律跳过」同一条规则）
//	   —— `.zerg`/`.codegraph`/`.stage`/`.hermes`/`.cache` 由此自动落闸，不必逐个背；
//	③ 白名单 `codeScanKeepDots`：`.github`/`.githooks` 是**随码发布**的仓库配置（tracked、非运行期态）
//	   ⇒ 规则②对它们例外（点名单优先）。
//	件级闸另起（只加目录闸修不掉 `.env`）—— 见下面 `codeScanSkipFile`，理由同批。
var codeScanSkipDirs = map[string]bool{
	"target": true, "node_modules": true, "dist": true, "bin": true, "vendor": true,
	"data": true, ".git": true, ".venv": true, "venv": true, ".build": true,
	"__pycache__": true, ".pytest_cache": true, ".mypy_cache": true, ".idea": true,
}

// codeScanKeepDots —— 以 `.` 开头、但**随码发布**的目录白名单（缺口 `GAP-20260927-66` ②）。
// `.github`（CI/workflow）与 `.githooks`（提交钩子件）是仓库配置、走 git 跟踪、不随一跑就长件
// ⇒ 目录规则②（点项一律跳过）对它们例外。
var codeScanKeepDots = map[string]bool{".github": true, ".githooks": true}

// codeScanSkipFile —— 件级闸（缺口 `GAP-20260927-66`：只加目录闸修不掉 `.env`）。
//
// 病根现读（改前）：`.env` 在**仓根、不是目录** ⇒ 目录闸对它零作用；`zerg code find ZERG_AUTH_TOKEN`
// 的默认面把 `.env`（内含 `ZERG_AUTH_TOKEN` 真值）原样扫进 items 并打印命中行。
//
// 口径（与目录规则②同一条轴 —— 「点项默认不进码面」，配 `--hidden` 显式放行）：
// 以 `.` 开头的**件**（`.env`/`.env.example`/`.env.local` 这类凭据与运行期配置）默认不进码面；
// 白名单目录内部的件照进（`.github/workflows/…`、`.githooks/pre-commit`）。判在 walk 之前
// 的件级闸与 walk 内的目录闸**同一套判据**，不各写一份。
func codeScanSkipFile(root, p string) bool {
	base := filepath.Base(p)
	if !strings.HasPrefix(base, ".") {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p))
	if err == nil {
		for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
			if codeScanKeepDots[seg] {
				return false
			}
		}
	}
	return true
}

// codeFindRowCap —— 一页最多列多少条（**明说**上限，不静默截断）。
const codeFindRowCap = 200

// codeFindMaxFileBytes —— 单件超过这么大的不进扫描面（件不是码/会拖慢），并如实报出跳过数。
const codeFindMaxFileBytes = 2 << 20

// codeFindSkip —— 一件**没进扫描面**的超阈值件（人面判词 与 机器面 `meta.skipped[]` 的**同一条真源**）。
//
// 病（5026+ 次真实调用现读 · 2026-11-04）：>2MB 的件过去只累一个计数，人面缩成
// 「· 跳过 >2MB 的件 1 个」、机器面**一个键都不落**，零命中时照退 1「这不是错，是「没有」」——
// 件压根没读，却被说成「没有」。对 `--path <4.5MB 单件>` 这一跑就是**纯假阴**（扫了 0 件 · 退 1）。
//
// 口径：跳过 ≠ 没有。凡有件没搜 ⇒ 判词逐件点名（件名 + 字节 + 阈值 + 「未搜」）、
// 机器面落 `meta.skipped[]`、零命中那一档退 **8（不给结论）**（✗ 不许再用 1 装「没有」）。
type codeFindSkip struct {
	Path string // 判词用件名：仓内件给仓相对路径，仓外件给原绝对路径
	Size int64
}

// codeFindSkipIsBinary —— 该件是不是**二进制 / 模型权重 / 已构建产物**（不属源码面）。
//
// 判据只看件名（✗ 不读内容：这一面要判的正是「没搜」的那些件，读它们等于把阈值废掉）：
//
//	· 模型权重 / 推理产物：`*.safetensors` · `*.onnx*`（含 `.onnx.data`）· `*.gguf` · `*.bin` ·
//	  `*.pt` · `*.pth` · `*.ckpt`；
//	· 已构建产物：`zerg` / `zerg-agent` / `zerg-api` 这类**无扩展名**的 `zerg*` 件。
//
// 口径：这些件默认**连汇总都不提** —— 源码面里搜不到它们是**已知事实**，不是「可能漏了」；
// 它们只在 `--verbose` 的逐件明细里出现（要查「到底哪些件没扫」时仍看得见）。
func codeFindSkipIsBinary(p string) bool {
	base := strings.ToLower(filepath.Base(p))
	switch {
	case strings.HasSuffix(base, ".safetensors"),
		strings.Contains(base, ".onnx"),
		strings.HasSuffix(base, ".gguf"),
		strings.HasSuffix(base, ".bin"),
		strings.HasSuffix(base, ".pt"),
		strings.HasSuffix(base, ".pth"),
		strings.HasSuffix(base, ".ckpt"),
		strings.HasSuffix(base, ".test"): // `go test -c` 产物（`core/zerg.test`）
		return true
	}
	return strings.HasPrefix(base, "zerg") && !strings.Contains(base, ".")
}

// codeFindVerdictPath —— 判词里的件名（仓内 ⇒ 仓相对 · 仓外 ⇒ 原绝对路径；✗ 拼成 `../../…`）。
func codeFindVerdictPath(root, p string) string {
	if pathWithinDir(root, p) {
		if rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p)); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(filepath.Clean(p))
}

// codeFindSkipVerdicts —— 跳过面的**人面出口**：默认**一行汇总**；`--verbose` 才逐件点名
// （**件名 + 大小 + 阈值 + 「未搜」**，措词一字不改）。
//
// 为什么必须在结果之前就写：读表的人只看「命中 0 条」时，与「真的没有」是**同一个形状**——
// 这一行就是两者之间唯一的区分面（本命令最贵的病）。
func codeFindSkipVerdicts(stderr io.Writer, skipped []codeFindSkip, verbose bool) {
	if len(skipped) == 0 {
		return
	}
	// ★ T56（2026-11-06）：默认档**只打一行汇总**，逐件明细走 `--verbose`。
	//
	// 病（实跑现读）：`./bin/zerg code find chatShowFields` 命中 8 条，stderr 却先喷 10 行逐件
	// 判词（+1 行「另有」）—— 蛋的单次输出有限，真命中直接被挤出视野（今晚一枚蛋为找一个件
	// 烧了 35 轮）。汇总行的信息量足够判「这一跑扫不全」，件名/字节只在要追查时才需要。
	//
	// 二进制 / 模型权重 / 已构建产物不属源码面 ⇒ **完全不提**（连汇总的 N 都不计）。
	if !verbose {
		n := 0
		var max int64
		for _, s := range skipped {
			if codeFindSkipIsBinary(s.Path) {
				continue
			}
			n++
			if s.Size > max {
				max = s.Size
			}
		}
		if n == 0 {
			return
		}
		fmt.Fprintf(stderr,
			"%s: ⚠ 有 %d 件超阈值未扫（最大 %.1f MB）—— 明细：--verbose\n",
			progName, n, float64(max)/float64(1<<20))
		return
	}
	// ★ T56：`--verbose` 是**显式要明细** ⇒ 不设上限（上限只护默认档，而默认档已折成一行）。
	show := len(skipped)
	for _, s := range skipped[:show] {
		fmt.Fprintf(stderr,
			"%s: ⚠ 未搜（超阈值）：%s · %d 字节 > 阈值 %d 字节 —— 这一件**没扫**，别把它的「没有」当结论\n",
			progName, s.Path, s.Size, int64(codeFindMaxFileBytes))
	}
}

// codeFindAddSkippedMeta —— `--json` 那一态把**完整**跳过清单落 `meta.skipped[]`。
//
// 只在真有跳过时落键（缺席 ≠ 空数组：没有跳过这一格就不存在 ⇒ 旧输出逐字节不变）。
func codeFindAddSkippedMeta(inv *invocation, skipped []codeFindSkip) {
	if inv == nil || !inv.jsonGiven || len(skipped) == 0 {
		return
	}
	var b strings.Builder
	b.WriteString("[")
	for i, s := range skipped {
		if i > 0 {
			b.WriteString(",")
		}
		// 三键与判词同源：path 同 codeFindVerdictPath · size 同 info.Size() · limit 同阈值常量。
		fmt.Fprintf(&b, `{"path":%s,"size":%d,"limit":%d}`, jstr(s.Path), s.Size, int64(codeFindMaxFileBytes))
	}
	b.WriteString("]")
	inv.metaAddJSON("skipped", b.String())
}

// codeFindZeroHitRC —— 零命中那一档的**退码判据**（两档汇总共用**唯一**出口）：
//
//	· 一件都没跳过 ⇒ 退 1「这不是错，是「没有」」（人面/机器面逐字同改前）；
//	· 有件**没搜**   ⇒ 退 8「不给结论」—— 扫描面不全时，零命中**不是**结论。
func codeFindZeroHitRC(inv *invocation, stderr io.Writer, skipped []codeFindSkip) int {
	if len(skipped) > 0 {
		inv.setErr("blocked", "big_file_skipped", "超阈值件未搜")
		fmt.Fprintf(stderr,
			"%s: ⇒ 这一跑有 %d 件**没搜**（>%dMB，见上面汇总/判词；`--verbose` 逐件列）—— 零命中**不是结论**（不给结论 · 退码 8）；完整清单：--json 的 meta.skipped[]\n",
			progName, len(skipped), codeFindMaxFileBytes>>20)
		fmt.Fprintf(stderr, "下一步：把大件单独点名重搜：zerg code find <正则> --path <那件>\n")
		return exitBlocked
	}
	inv.setErr("failed", "no_match", "零命中")
	fmt.Fprintf(stderr, "%s: 零命中 —— 这不是错，是「没有」（退码 1）；要当错用得自己判\n", progName)
	return exitFail
}

// pathWithinDir —— 出仓判据按**路径段**判（不用 `strings.HasPrefix`：字符串前缀会把
// `…/模型类/Zerg-内部文档` 当成 `…/模型类/Zerg` 的「仓内」—— 那正是 `W-03` 现读的病根）。
// 判据逐字：`filepath.Rel(dir,p)` 落在 `dir` 里 ⇔ 相对路径为 `.` 或**不以 `..` 段开头**。
func pathWithinDir(dir, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(p))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// codeRepoRoot —— `code` 族的仓根（缺口 `GAP-20260928-05`：守卫按 **cwd** 拦手搓形态、把正门
// `code show` / `code find` 当替身，而这两条过去一律把根解析到**主仓** ⇒ 在**并排仓**
// （如 `Zerg-内部文档`）里 `code show <相对件>` 退 1「件不在」、`code find … --path <相对目录>` 退 2
// —— 守卫仓无关、替身主仓绑定 = 帮助/行为不一致）。
//
// 口径（判据全走**路径段** · 与 `pathWithinDir` 同源）：
//
//	· `ZERG_REPO` 显式给了 ⇒ **无条件采信**（与 `repoRoot()` 同一档，✗ 不被下面两条盖掉）；
//	· cwd 落在**另一棵**仓（最近的含 `.git` 的祖先，且与 `repoRoot()` 互不嵌套）⇒ 用 cwd 那一棵
//	  （并排仓：`…/Zerg` 与 `…/Zerg-内部文档` 互不为前缀）；
//	· 其余（cwd 在主仓内 / 在主仓的子模块里 / 不在任何仓里 / 主仓解析不到）一律回落 `repoRoot()`
//	  ⇒ **主仓侧行为逐字不变** —— 在主仓任意层跑，两棵本就是同一棵。
//
// 只读族专用：本件 6 处只读子命令（`find` / `show` / `callers` / `denom-recount` / `git-two-way` /
// `audit-readings`）统一走它 —— 换根只换「读哪棵树」，不产生任何写。
func codeRepoRoot() string {
	if v := os.Getenv("ZERG_REPO"); v != "" {
		return v
	}
	root := repoRoot()
	wd, err := os.Getwd()
	if err != nil {
		return root
	}
	w := codeGitRoot(wd)
	if root == "" {
		return w
	}
	if w == "" || w == root {
		return root
	}
	if pathWithinDir(root, w) || pathWithinDir(w, root) {
		return root
	}
	return w
}

// codeGitRoot —— 从 dir 上溯找最近的含 `.git` 的祖先（`.git` 是**目录或文件**都算：链式工作树
// 的 `.git` 是文件）。只用来**认并排仓**，✗ 不替代 `isRepoRoot()`（后者认的是 zerg 仓根判据件
// `core/internal/version/version.go`；主仓子模块那种嵌套仓靠上面「互不嵌套」那条挡掉）。
func codeGitRoot(dir string) string {
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// codeFindBackslashPipe —— 判「模式里有没有一颗**未被转义、且在字符组之外**的 `\|`」。
//
// 为什么要有这条判据（缺口 `GAP-20261008-01` · 本枚）：本命令的正则引擎是 **Go `regexp`（RE2）**，
// 不是 POSIX BRE / GNU grep。两方言对 `\|` 的读法**不同**：
//
//	POSIX BRE（`grep` 默认档 · GNU 扩展）：`\|` = **交替**；
//	RE2（Go `regexp` · git grep -E / egrep 也同）：`\|` = **字面竖线**（= `\x7c`）。
//
// ⇒ 用户按 grep 习惯写 `A\|B`：`regexp.Compile` **编译得过**（不报坏正则），但它只去找
// 「A|B」这串**字面**文本 ⇒ 必然**零命中 ∧ rc=1**，与「真的没有」**同一个形状**
// ⇒ 静默假阴（两个都各有命中的模式被一口吞成「没有」）。
//
// 判据只认**外层**那一颗：字符组 `[...]` 里的 `\|` 照旧放行（`[\|]` 是合法的字面竖线类），
// `\\|`（转义反斜杠 + 裸 `|`）也不算 —— 那颗反斜杠被前一颗转义了（逐字符跳 esc 序列即可）。
func codeFindBackslashPipe(pat string) bool {
	inClass := false
	for i := 0; i < len(pat); i++ {
		c := pat[i]
		if c == '\\' && i+1 < len(pat) {
			if pat[i+1] == '|' && !inClass {
				return true
			}
			i++ // 吞掉被转义的那一颗（含 `\\` / `[` 等）
			continue
		}
		switch {
		case c == '[' && !inClass:
			inClass = true
		case c == ']' && inClass:
			inClass = false
		}
	}
	return false
}

// codeFindUsage —— `code find` 的兜底用法串**唯一真源 = 命令树**（缺口 `GAP-20260927-301`）。
//
// 病（改前）：本件两处兜底用法串各写一份**字面量**（缺正则那一处 / 聚合档互斥那一处），与命令树里
// `code find` 那一条的 `usage:` **不同形** —— 只差旗标顺序与短形（`-A/-B/-C`），肉眼几乎看不出，
// 却让「同一命令两个用法串版本」长期并存（want 逐字：`usage-string-two-versions 补门比对两处用法串
// 同形，或让兜底串复用树真源`）。
//
// 治法（want 第二选项 · 复用树真源）：**现读命令树里那一条的 `usage`** —— `commands` 表在同包
// `main.go`（`init()` 落表，头注明言 handler 会回头读它），同包直接 `find([]string{"code", "find"})`
// 取（先例 `root.go` 的 `find([]string{"root"})`）⇒ 族件内已能拿到树真源，**不必**把常量提到 `main.go`。
// 改写后两处兜底串同源、且与树真源逐字节一致（含顺序与短形）。
func codeFindUsage() string {
	if c := find([]string{"code", "find"}); c != nil {
		return c.usage
	}
	return ""
}

func cmdCodeFind(inv *invocation, stdout, stderr io.Writer) int {
	// ★ 2026-11-04（本枚）：`--pat <正则>` 可给**多次** —— 与位置正则**隐式 OR**（任一命中即命中）。
	//
	// 病（5037 次真实调用的现读）：对话面写 `code find 'a\|b'` / `'a|b'` 这一形时，`|` 会在
	// 命令面/外壳被当成管道 ⇒ **88 次纯假阳性**（占所有 rc=2 的 36%）。交替不必靠 `|`：一条
	// 正则一枚 `--pat`，语义是 OR，且每一枚都照旧走下面的 `\|` 判据与逐枚编译校验。
	//
	// 旧用法（只给位置正则）路径**逐字节不变**：`pats` 只有一枚时 `matchPat == pat`，
	// 下面每一处用的仍是同一个串 ⇒ 命中面/退码/输出一个字不动。
	pats := []string{}
	if len(inv.args) > 0 && strings.TrimSpace(inv.args[0]) != "" {
		pats = append(pats, inv.args[0])
	}
	// 名字在 `main.go` 的 `valueFlagName` 里登记（值旗标 · 重复给 ⇒ 逐枚都收）。
	pats = append(pats, inv.flagVals("--pat")...)
	// 空串那几枚不算数（`--pat ''` 不是「匹配万物」—— 那是正则面最贵的假阳）。
	kept := make([]string, 0, len(pats))
	for _, p := range pats {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, p)
		}
	}
	pats = kept
	if len(pats) == 0 {
		inv.setErr("usage", "missing_pattern", "缺正则")
		fmt.Fprintf(stderr, "%s: `code find` 要给正则（例：zerg code find 'func cmdGate' --path core/cmd/zerg）\n", progName)
		fmt.Fprintf(stderr, "用法：%s\n", codeFindUsage())
		return exitUsage
	}
	pat := pats[0]
	// 多枚 ⇒ 合成 `(?:p1)|(?:p2)`（RE2 非捕获组）；单枚 ⇒ `matchPat` 就是原串（逐字同改前）。
	matchPat := pat
	if len(pats) > 1 {
		parts := make([]string, 0, len(pats))
		for _, p := range pats {
			parts = append(parts, "(?:"+p+")")
		}
		matchPat = strings.Join(parts, "|")
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		inv.setErr("usage", "bad_regex", "正则编译不过")
		fmt.Fprintf(stderr, "%s: 正则编译不过：%v\n", progName, err)
		fmt.Fprintf(stderr, "下一步：换一个正则（例：把 `a(` 写成 `a\\(`）\n")
		return exitUsage
	}
	// 多枚时：其余每一枚也**逐枚**编译 —— 错误要点名是哪一枚（多枚只回一句「编译不过」等于没说）。
	if len(pats) > 1 {
		for _, p := range pats[1:] {
			if _, perr := regexp.Compile(p); perr != nil {
				inv.setErr("usage", "bad_regex", "正则编译不过")
				fmt.Fprintf(stderr, "%s: 正则编译不过（--pat %q）：%v\n", progName, p, perr)
				fmt.Fprintf(stderr, "下一步：换一个正则（例：把 `a(` 写成 `a\\(`）\n")
				return exitUsage
			}
		}
		// 逐枚都合法 ⇒ 合成串不会失败（非捕获组只做分组，不改语义）。
		re, _ = regexp.Compile(matchPat)
	}
	// ★ 2026-11-26（Mr2109）：全设备搜索必须有**墙钟预算**（缺省 20s，0=不限）。
	//   现场：`code find --path <volume-path>` 在 13TB 卷上跑 16 分钟还没完（pid 被我 kill，rc=137）——
	//   对话工具 120s 就会被杀，等于「发出去了但没有结论」。这里加看门狗：
	//   超预算 ⇒ 打一行说清「扫到预算为止、未扫完」，以 **rc=8（不给结论）** 退出，
	//   ✗ 绝不退 1（那是「真的没有」）。可用 `--budget <秒>` 调，`0` = 不限。
	//   ★ 2026-11-26：到点**置旗标**（不 os.Exit）—— 看门狗 os.Exit 会连宿主进程一起杀
	//   （`go test` 里表现为「无声退出、零断言红」，本仓踩过一次）。扫描回调见到旗标即收工，
	//   由调用点在 walk 结束后返回 rc=8。
	budgetHit := int32(0)
	if sec := codeFindBudgetSecs(inv); sec > 0 {
		tm := time.AfterFunc(time.Duration(sec)*time.Second, func() {
			atomic.StoreInt32(&budgetHit, 1)
		})
		defer tm.Stop()
	}
	// ★ 缺口 `GAP-20261008-01`（本枚 · P1）：**`\|` 交替形态 ⇒ 显式出声拒绝**（fail-closed）。
	//
	//   病（现读坐实现场）：`zerg code find 'publish/install.sh\|gateway/install.sh'` ⇒ rc=1 ∧ 0 条，
	//   而两条**单独**跑各为 13 条 / 3 条。真因 = 本命令走 **RE2（Go `regexp`）**：`\|` 是**字面竖线**
	//   （= `\x7c`），不是交替（那是 POSIX BRE / GNU grep 的写法）⇒ 编译得过、只找字面「A|B」⇒
	//   必然零命中，与「真的没有」**同一个形状**（两个都有命中的模式被吞成「没有」= 静默假阴）。
	//
	//   为什么不把 `\|` **自动改写成**交替 `|`：RE2 里 `\|` 有它**确定**的意思（字面竖线），
	//   自动改写 = 静默改语义（找字面竖线的人从此拿到假阴的另一面）✗。两方言对同一串有**两种**读法
	//   ⇒ 按本仓「歧义输入 ⇒ fail-closed、✗ 不猜」的口径：**判在扫之前（零副作用）**、逐字点名 +
	//   给可行替身，退 `usage`=2（✗ 不许再退 1 装作「没有」——那正是本缺口的病）。
	// 逐枚判（多枚时点名**是哪一枚**写成了 `\\|`；单枚时输出与改前逐字相同）。
	for _, p := range pats {
		if !codeFindBackslashPipe(p) {
			continue
		}
		inv.setErr("usage", "backslash_pipe_not_alternation", "`\\|` 是字面竖线、不是交替（RE2 方言）")
		fmt.Fprintf(stderr, "%s: 模式里的 `\\|` **不是交替** —— 本命令走 **RE2（Go regexp）** 方言：\n", progName)
		fmt.Fprintf(stderr, "  `\\|` 是**字面竖线**（= `\\x7c`），所以 %q 只会去找「A|B」这种字面串 ⇒ 必然零命中。\n", p)
		fmt.Fprintf(stderr, "  · 要**交替**用**裸** `|`：A|B（例：publish/install\\.sh|gateway/install\\.sh）\n")
		fmt.Fprintf(stderr, "  · 要**字面竖线**用 `[|]` 或 `\\x7c`\n")
		fmt.Fprintf(stderr, "⇒ 退码 2（这不是「没有命中」，是模式写法不合法）\n")
		return exitUsage
	}
	// ★ 缺口 `GAP-20260927-252`（本枚 · P1）：`-i`/`--ignore-case` —— 大小写归一档（POSIX grep 惯用）。
	// 先按**原串**编译（错误信息与改前逐字同），再叠 `(?i)` 前缀（上面已验过是合法模式 ⇒ 不会再失败）。
	// 不给这一枚 ⇒ `re` 逐字同改前（默认档命中面/退码/输出一个字节不动）。
	ignoreCase := inv.hasFlag("--ignore-case")
	if ignoreCase {
		re, _ = regexp.Compile("(?i)" + matchPat)
	}
	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 扫不了码（不给结论 · 退码 8）\n", progName)
		fmt.Fprintf(stderr, "在仓内跑，或设 ZERG_REPO=<仓根>\n")
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	base := root
	// ★ 本枚（允许根单点）：`--path` 也走**同一个**解析函数（原来是本命令自己实现的一套：
	//   `IsAbs` 放行 / `..` / `pathWithinDir` 三条判据）—— 与 `fs read`/`code show` 同判据、同判词、
	//   同 `--allow-sibling-repo`。只读面同样保留遗留口径 `readOnlyExplicitAbs`（绝对路径 = 显式指一根）。
	sibName, sibRoot, src := fsToolSibling(inv, stderr, root)
	if src != exitOK {
		return src
	}
	// ★ 缺口 `GAP-20260927-307`（第一半）：`--path` 指的**那一件**的形态（`dir` / `file`）——
	//   在下面**同一处** `os.Stat(base)` 现算（✗ 不另造第二套判定）；不给 `--path` ⇒ 扫的是仓根（**目录**）。
	pathKind := codeFindPathKindDir
	if sub := strings.TrimSpace(inv.flagVal("--path")); sub != "" {
		abs, _, _, _, rrc := fsToolResolveAllowedPath(inv, stderr, root, sibName, sibRoot, sub,
			fsResolveOpts{readOnlyExplicitAbs: true, face: "code find"})
		if rrc != exitOK {
			return rrc
		}
		base = abs
	} else if sibRoot != "" {
		// 给了兄弟仓旗标却没给 `--path` ⇒ 扫的就是那棵兄弟树（与 `fs read <仓名>/…` 同口径）。
		base = sibRoot
	}
	// ★ `--path` 收**目录**与**常规件**（单件与目录在扫描面上是同一件事：
	// `filepath.Walk` 对非目录根**恰好**调 walkFn 一次）—— 卡住的只是这一行守卫。
	// 只放宽接受面：kind/detail/退码/用法串文本一律不动（kind 是闭集，见 check-error-kinds.py R3）。
	st, serr := os.Stat(base)
	if serr != nil || (!st.IsDir() && !st.Mode().IsRegular()) {
		inv.setErr("usage", "path_not_dir", "--path 既不是件也不是目录")
		fmt.Fprintf(stderr, "%s: --path 指的既不是件也不是目录：%s（路径不存在、或它不是件也不是目录 · 先 ls 确认路径名 · 退码 2）\n", progName, base)
		return exitUsage
	}
	// ★ 缺口 `GAP-20260927-307`（第一半）：`--path` 指的**那一件**是目录还是常规件 ——
	//   从**同一真源**（本处 `st.IsDir()`）现算，落 `path_kind`（`dir` / `file`）。
	if !st.IsDir() {
		pathKind = codeFindPathKindFile
	}
	glob := strings.TrimSpace(inv.flagVal("--glob"))
	// ★ 非法 `--glob` 模式**当场判住**（2026-09-28 · 本笔）：下面 walk 里那句
	// `if ok, _ := filepath.Match(glob, filepath.Base(p))` 把 `Match` 的**第二返回值
	// （`ErrBadPattern`）丢了** ⇒ 模式写坏时每一件都被 `!ok` 拦掉 ⇒ 扫了 0 件 · 命中 0 条 ·
	// 退码 1，与「真的零命中」**同一个形状**（机器面还照报 kind=failed/detail=no_match/
	// message=零命中）⇒ 使用者分不出「我的模式写坏了」与「真没有」。
	//
	// 治法照本命令既有两处**同一口径**（坏正则 :58 / 坏 --limit :118：用法错 2 + 逐字点名），
	// 判在 walk **之前** ⇒ 零副作用：拿**空名字**试一次 `filepath.Match`，把模式单独验一遍
	// （`Match` 的 `failed` 档会**继续解析模式本身** ⇒ 空名字也验得出坏模式：实测
	// 单字 `[` · `a[` · 单反斜杠 · `*.[` 全报 syntax error in pattern，好模式一律 nil）。
	// 只判**模式本身**：目录/件读不到仍走 walk 里的「跳过」那一支，**不许**把「读不到」读成
	// 「模式坏」；模式好时这一趟 `Match` 不参与扫描 ⇒ 命中面与改前逐字节相同。
	// （同族第二处同类 `family_reap.go:71` 不在本件面上 ⇒ 只记回执，不越面改。）
	if glob != "" {
		if _, gerr := filepath.Match(glob, ""); gerr != nil {
			inv.setErr("usage", "bad_glob", "--glob 模式非法")
			fmt.Fprintf(stderr, "%s: --glob 模式非法（模式 %q）：%v ⇒ 退码 2\n", progName, glob, gerr)
			fmt.Fprintf(stderr, "下一步：换一个模式（例：--glob '*.go' · --glob 'family_*.go'）—— 通配符要成对，[ 要配 ]\n")
			return exitUsage
		}
	}
	// `--limit <N>`（缺口 `GAP-20260927-15` · 2026-09-28）：本页最多列多少条（正整数 · 默认
	// `codeFindRowCap`）。此前 `code find` **没有**这一枚 —— 200 条是硬顶，页脚还建议「收窄」，
	// 真给它一枚在册旗标（`--limit`）却被**静默吞**（`--full` 也不抬顶：它只管长行截断）。
	//
	// 治法取 **ⓐ 接线**（不是退 2 + 从名表里去掉），理由三条（现读坐标见批注）：
	//   ① 截断口**本来就在本命令里**：`len(rows) < codeFindRowCap`（下面 walk 里那一行）
	//      = 一个现成的参数口，接线只是把常量换成这一趟的值；
	//   ② 名表是**跨族共用**的一张（`main.go` 的 `valueFlagName` 里 `--limit` 与 `zerg find`
	//      共用一枚名）⇒ 「从旗标登记表里去掉」会连 `zerg find --limit` 一起弄死；
	//   ③ 给这两族各开一个解析分叉是 `main.go` 明文的禁止项（「解析器不许给两条命令各开一个
	//      分叉」）⇒ 退 2 那条路在此处要么不成立、要么要动共用名表。
	// 默认（不给这一枚）时这一趟的值就是 `codeFindRowCap` ⇒ 不带旗标的 rc/输出**逐字节不变**。
	rowCap := codeFindRowCap
	if lim := strings.TrimSpace(inv.flagVal("--limit")); lim != "" {
		n, lerr := strconv.Atoi(lim)
		if lerr != nil || n <= 0 {
			inv.setErr("usage", "bad_limit", "--limit 非法")
			fmt.Fprintf(stderr, "%s: --limit 必须是正整数（得到 %q）⇒ 退码 2\n", progName, lim)
			return exitUsage
		}
		rowCap = n
	}
	// ★ 2026-11-06 · T19（缺口：蛋在 edge-node 上跑 `code find "context" --path .` 命中 2751 条、本页 200 条
	//   就断，而页脚只说「要收窄」—— 既没有翻页入口、也没有排除测试件的口子 ⇒ 蛋只能拒交）。
	//   `--offset <N>`：本页**起点**（0 起 · 默认 0 = 今天这一页）。与 `--limit` 配对成翻页：
	//   `--limit 5 --offset 5` = 第 6–10 条（**与 `--limit 5` 不重叠**）；不给 ⇒ `offSkip == 0`
	//   ⇒ 行集合/退码**逐字节**回到改前。
	offSkip := 0
	if off := strings.TrimSpace(inv.flagVal("--offset")); off != "" {
		n, oerr := strconv.Atoi(off)
		if oerr != nil || n < 0 {
			inv.setErr("usage", "bad_offset", "--offset 非法")
			fmt.Fprintf(stderr, "%s: --offset 必须是非负整数（本页起点 · 0 起 · 得到 %q）⇒ 退码 2\n", progName, off)
			return exitUsage
		}
		offSkip = n
	}
	// ★ 2026-11-06 · T19：`--no-tests`（布尔 · 默认关）—— 排除 `_test.go`。
	//   为什么不复用 `--glob`：那一枚是**包含**式（`filepath.Match` 对基名，`!*_test.go` 不是排除语法，
	//   实测 0 件进面）⇒ 想「不要测试件」今天**无法表达**。这枚只加一条**同轴**的件级闸（AND），
	//   不给 ⇒ 恒假 ⇒ 件面/命中/退码逐字节同改前。
	noTests := inv.hasFlag("--no-tests")
	// 本族只认自己那几枚旗标（`--path`/`--glob`/`--full`/`--limit`）。
	// 解析器**收下来**、本命令**不消费**的（例：`--all` 是给 `build show`/`gap verify` 一族用的
	// 全局布尔）过去被**静默吞** —— 同一个命令上因此并存两套命运（`--max` 会被点名退 2、
	// `--all` 却一声不响），这正是缺口 `GAP-20260927-16`。现按 dispatch 那条「未知旗标 2」的
	// **同一形状**归一：rc=2 + 逐字点名。判在扫之前 ⇒ 零副作用。
	if bad := foreignFlag(inv, "--path", "--glob", "--pat", "--full", "--limit", "--count", "--files-only", "--hidden", "--include-runtime", "--tracked", "--ignore-case", "--after", "--before", "--kind", "--timeout", "--offset", "--no-tests", "--verbose", "--allow-sibling-repo"); bad != "" {
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}

	// ★ 缺口 `GAP-20260927-250/251/255`（本枚 · P1）：上下文半径 / 代码-注释分流 / 面内时限三档解析。
	// 全部**判在 walk 之前** ⇒ 零副作用（坏值不扫一个件）；退码族照本命令既有两条（用法错 2 + 逐字点名）。
	afterN, aErr := codeFindCtxN(inv, "--after")
	if aErr != "" {
		inv.setErr("usage", "bad_context_n", aErr)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, aErr)
		return exitUsage
	}
	beforeN, bErr := codeFindCtxN(inv, "--before")
	if bErr != "" {
		inv.setErr("usage", "bad_context_n", bErr)
		fmt.Fprintf(stderr, "%s: %s ⇒ 退码 2\n", progName, bErr)
		return exitUsage
	}
	kindWant := strings.TrimSpace(inv.flagVal("--kind"))
	if kindWant != "" && kindWant != "code" && kindWant != "comment" {
		inv.setErr("usage", "bad_kind", "非法 --kind")
		fmt.Fprintf(stderr, "%s: --kind 只收 `code` 或 `comment`（得到 %q）⇒ 退码 2\n", progName, kindWant)
		return exitUsage
	}
	// ★ `--timeout <秒>`（缺口 `GAP-20260927-255`）：**不在本命令里再实现一遍** —— 它已是**全局墙钟**旗标
	//   （`wallclock.go` · 上级裁定 B · 到点先复原再报 · 退码 `11`），`run` 在派发**之前**统一消费。
	//   本命令只把它记进 own-list（`foreignFlag` 不拒），语义全归 `wallclockGuard`（**一处口径**，
	//   不在这里造第二个消费者 = 两义 ✗）。

	// ★ 按件聚合两档（缺口 `GAP-20260928-53` 的 ② · 在册「想要」逐字
	// `zerg code-show-lines-range-and-find-files-only-count` ⇒ 旗标名就照它取：`--count` / `--files-only`）。
	//
	// 为什么这两枚要**上全局户口**（`main.go` 的解析器）：本仓的解析器只有**一张**旗标表，
	// 而且 `main.go` 明文禁止「给两条命令各开一个分叉」⇒ 一族用的旗标只能在那一处登记
	// （与 `--full`/`--last`/`--utf8` 同一种形态：全局布尔、谁用谁读）。「不归本命令用」由本命令 +
	// 同族 `code show` + `find` 三处 own-list 兜住：这三处不认的旗标一律 rc=2 点名（见 `foreignFlag`）。
	//
	// 两档互斥（同给 = 自相矛盾 ⇒ 用法错 2），与同仓 `--dry-run`/`--yes` 那一对的判法同一条口径。
	// 判在 walk 之前 ⇒ 零副作用（不扫一个件）。
	aggFilesOnly := inv.hasFlag("--files-only")
	aggCount := inv.hasFlag("--count")
	if aggFilesOnly && aggCount {
		inv.setErr("usage", "agg_flags_conflict", "--count 与 --files-only 同给")
		fmt.Fprintf(stderr, "%s: --count 与 --files-only 是**两枚互斥的聚合档**（同给 = 自相矛盾 · 只给一枚）⇒ 退码 2\n", progName)
		fmt.Fprintf(stderr, "用法：%s\n", codeFindUsage())
		return exitUsage
	}

	// ★ 缺口 `GAP-20260928-141`（2026-10-04 · 本枚）：**字段面前置判定** —— 把 `--json` 的字段名
	//   校验从「walk 之后」（`listCmd` → `selectJSONList` → `marshalObject` 逐行查 row 缺键）**前移**
	//   到扫之前，与同族「用法面先判、零副作用」一致：改前给一枚坏字段（`--json zzz`）或一个字段都
	//   不给（`--json`）都**先扫完整棵树**才报用法错（stderr 先落「扫了 N 件」再落错误）✗。
	//   口径（**只前移判定 · 合法形态一个字节不变**）：合法字段集按**本跑选中的那一档面**的真产出集
	//   取 —— 默认面 `path/line/text` · `--count` 面 `path/count` · `--files-only` 面 `path`；三档都另加
	//   跑级落键 `truncated`/`face`/`count`（见 `markCodeFindTruncated`/`markCodeFindFace`/`markCodeFindCount`
	//   —— `count` 由缺口 `GAP-20260928-142` 加入：默认面 / `--files-only` 面 = 本跑命中条数，聚合面 = 按件命中数）。
	//   命中非法 ⇒ 与 walk 之后那条**同 kind 同 detail 同退码**（`json_field_unknown` · `reportBadField`
	//   逐字同文案）；一个字段都不给 ⇒ 走既有 `requireFields`（同 kind/detail）。合法形态 ⇒ 不进这一块。
	if inv.jsonGiven {
		if len(inv.fields) == 0 {
			return requireFields(inv, stderr)
		}
		allowed := map[string]bool{"path": true, "line": true, "text": true, "kind": true, "match": true, "truncated": true, "face": true, "count": true, "path_kind": true}
		switch {
		case aggCount:
			allowed = map[string]bool{"path": true, "count": true, "truncated": true, "face": true, "path_kind": true}
		case aggFilesOnly:
			allowed = map[string]bool{"path": true, "count": true, "truncated": true, "face": true, "path_kind": true}
		}
		for _, f := range inv.fields {
			if !allowed[f] {
				inv.setErr("usage", "json_field_unknown:"+f, fmt.Sprintf("未知字段 %q", f))
				return reportBadField(stderr, inv.path, f)
			}
		}
	}

	// ★ 显式放行两枚（缺口 `GAP-20260927-66` 的 `--hidden` · `GAP-20260927-72` 的 `--include-runtime`）：
	// 点项与运行期态默认不进码面（见 `codeScanSkipDirs`/`codeScanSkipFile` 头注），要扫进来**必须显式点**
	// —— 照 `--full`/`--all` 同一种形态（全局布尔、谁用谁读；本族只认，**不新开解析分叉**）。
	// ★ 这两枚名尚未上全局户口（`main.go` 的 `valueFlagName`）⇒ 今天真给会被 dispatch 判「未知旗标 2」
	//   （**不是静默吞**）；登记片段见回执，由父代理落。
	showHidden := inv.hasFlag("--hidden")
	includeRuntime := inv.hasFlag("--include-runtime")
	// ★ 本枚（缺口 `GAP-20260926-77`）：`--tracked` —— **只在跟踪面内搜索**（掉不进 `tools/ocr/venv`
	//   一类未跟踪/被忽略的重目录：真数据源是 `git ls-files` 的**索引面** ⇒ 那些目录**根本不进面**，
	//   不是靠排除表碰运气）。★ 跟踪面取不到（不在 git 仓 / `git ls-files` 失败）⇒ fail-closed（退 8
	//   不给结论），✗ 不静默回落全盘 —— 那会把「只在跟踪面」悄悄变成「哪儿都搜」。
	trackedOnly := inv.hasFlag("--tracked")
	trackedSet := map[string]bool{}
	if trackedOnly {
		names, gerr := gitRun(root, "ls-files")
		if gerr != nil {
			inv.setErr("blocked", "tracked_face_unreadable", "取不到跟踪面")
			fmt.Fprintf(stderr, "%s: --tracked 取不到跟踪面（git ls-files 失败）：%v ⇒ 不给结论（退码 8）\n", progName, gerr)
			fmt.Fprintf(stderr, "下一步：zerg repo status（先看 git 面）\n")
			return exitBlocked
		}
		for _, n := range splitLines(names) {
			trackedSet[filepath.ToSlash(n)] = true
		}
	}
	rows := []map[string]string{}
	// 逐件命中数（**不受一页硬顶影响** —— 「数命中」与「列一页」是两件事；下面 walk 里每命中一条就 +1）。
	fileHits := map[string]int{}
	filesOrder := []string{}
	hits, scanned, skippedBig := 0, 0, 0
	// 跳过的件逐件记账（判词与 `meta.skipped[]` 都从这里出 —— ✗ 不另算第二份）。
	skipped := []codeFindSkip{}
	// ★ 缺口 `GAP-20260927-250`（本枚）：已**列**进一页的命中数（上下文档里「一页行数」≠「命中数」，
	//   截断自报必须以「命中」为分母）。默认档 `emittedMatches == len(rows)` ⇒ 与改前逐字节同。
	emittedMatches := 0
	// ★ T19：本跑**已越过** `--offset` 的命中数（不给 `--offset` 时恒 0 ⇒ 下面两支的 `continue` 永不触发）。
	skippedMatches := 0
	walkErr := filepath.Walk(base, func(p string, info os.FileInfo, err error) error {
		// ★ 预算到点 ⇒ 回调收工（由调用点返 rc=8 并说清「未扫完」）
		if atomic.LoadInt32(&budgetHit) == 1 {
			return io.EOF
		}
		if err != nil {
			return nil // 读不动的子树跳过（只读面不许因为一件读不到就整命令失败）
		}
		if info.IsDir() {
			// 目录闸 = 点名单 ∪ 规则②（任何 `.` 开头 · 白名单例外）；`--include-runtime` 放行整档。
			dotDir := strings.HasPrefix(info.Name(), ".") && !codeScanKeepDots[info.Name()]
			if !includeRuntime && (codeScanSkipDirs[info.Name()] || dotDir) {
				return filepath.SkipDir
			}
			return nil
		}
		// 件级闸（缺口 `GAP-20260927-66`）：`.` 开头的件默认不进码面（只加目录闸修不掉 `.env`）。
		if !showHidden && !includeRuntime && codeScanSkipFile(root, p) {
			return nil
		}
		// ★ 本枚（缺口 `GAP-20260926-77`）：`--tracked` ⇒ 只在跟踪面内搜索 —— 件不在 `git ls-files`
		//   面内（未跟踪 / 被忽略）一律跳过。这是与上面各件级/目录闸**同一条 AND 轴**的又一枚闸；
		//   不给 `--tracked` 时 `trackedOnly` 恒假 ⇒ 本命令旧档的件面/命中/退码逐字节不变。
		if trackedOnly {
			if rel, rerr := filepath.Rel(root, p); rerr != nil || !trackedSet[filepath.ToSlash(rel)] {
				return nil
			}
		}
		if glob != "" {
			// 上面已验过模式：这里的第二返回值（坏模式）此刻必为 nil ⇒ 丢弃不再是吞错。
			if ok, _ := filepath.Match(glob, filepath.Base(p)); !ok {
				return nil
			}
		}
		// `--no-tests`（T19）：与上面各件级闸**同一条 AND 轴** —— 跳过 `_test.go`（不给 ⇒ 恒假）。
		// 判在 `scanned++` 之前：`扫了 N 件` 这个读数**照实**排除它们（不虚报件数）。
		if noTests && strings.HasSuffix(info.Name(), "_test.go") {
			return nil
		}
		if info.Size() > codeFindMaxFileBytes {
			skippedBig++
			skipped = append(skipped, codeFindSkip{Path: codeFindVerdictPath(root, p), Size: info.Size()})
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil || !utf8.Valid(b) {
			return nil // 二进制/读不到：不进码面（照实跳过，不猜）
		}
		scanned++
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			rel = p
		}
		rel = filepath.ToSlash(rel)
		lines := strings.Split(string(b), "\n")
		// 先按「正则 + `--kind` 分流」收集本件命中行下标（缺口 `GAP-20260927-251`）。
		var idxs []int
		for i, ln := range lines {
			if !re.MatchString(ln) {
				continue
			}
			if kindWant != "" && codeLineKind(ln) != kindWant {
				continue
			}
			idxs = append(idxs, i)
		}
		if len(idxs) == 0 {
			return nil
		}
		if fileHits[rel] == 0 {
			filesOrder = append(filesOrder, rel)
		}
		fileHits[rel] += len(idxs)
		hits += len(idxs)
		if afterN == 0 && beforeN == 0 {
			// 默认档：逐命中一行（**与改前逐字节相同** —— 只是行里多带了 `kind` 键，不被投影就不出）。
			for _, i := range idxs {
				// `--offset`：先前 `offSkip` 条命中**不列**（只在页脚报数），不占 `--limit` 的名额。
				if skippedMatches < offSkip {
					skippedMatches++
					continue
				}
				if emittedMatches >= rowCap {
					break
				}
				rows = append(rows, inv.codeFindRow(rel, i+1, lines[i], ""))
				emittedMatches++
			}
			return nil
		}
		// 上下文档（缺口 `GAP-20260927-250`）：逐命中带出 ±N 邻域，重叠窗口去重、命中行标 `match=yes`。
		matchSet := make(map[int]bool, len(idxs))
		for _, i := range idxs {
			matchSet[i] = true
		}
		lastEmit := -2
		for _, i := range idxs {
			// `--offset`（T19）：同一口径 —— 先用掉起点，再按 `--limit` 列窗（窗口去重状态不受影响：
			// 被跳过的命中**一个字节都不输出**，`lastEmit` 仍是 -2）。
			if skippedMatches < offSkip {
				skippedMatches++
				continue
			}
			if emittedMatches >= rowCap {
				break
			}
			lo, hi := i-beforeN, i+afterN
			if lo < 0 {
				lo = 0
			}
			if hi > len(lines)-1 {
				hi = len(lines) - 1
			}
			if lo <= lastEmit {
				lo = lastEmit + 1
			}
			for j := lo; j <= hi; j++ {
				mark := "no"
				if matchSet[j] {
					mark = "yes"
				}
				rows = append(rows, inv.codeFindRow(rel, j+1, lines[j], mark))
			}
			if hi > lastEmit {
				lastEmit = hi
			}
			emittedMatches++
		}
		return nil
	})
	if atomic.LoadInt32(&budgetHit) == 1 {
		// ★ 2026-11-26：预算到点（旗标由看门狗置）⇒ rc=8「不给结论」，✗ 不退 1、✗ 不 os.Exit。
		inv.setErr("blocked", "search_budget", "扫描超预算")
		fmt.Fprintf(stderr, "%s: 扫描超预算（%ds）⇒ **未扫完**，不给结论（rc=8）。缩小 --path / 加 --glob / 提高 --timeout 再来（--timeout 0 = 不限）。\n", progName, codeFindBudgetSecs(inv))
		return exitCodeOf("blocked")
	}
	if walkErr != nil {
		inv.setErr("blocked", "walk_failed", "扫不动")
		fmt.Fprintf(stderr, "%s: 扫不动（%v）⇒ 不给结论（退码 8）\n", progName, walkErr)
		fmt.Fprintf(stderr, "下一步：缩小范围重跑 zerg code find <正则> --path <子目录>\n")
		return exitBlocked
	}
	// ★ 面标记（缺口 `GAP-20260929-29` · 2026-09-29）：本命令的**机器面**自带「面」这一格读数。
	// 本命令走 `filepath.Walk` **直读工作树**（tracked + 未跟踪件）；同仓两把「词在哪儿」的正门里，
	// `impact` 的 ④a 走 `git grep` —— **索引面(tracked 件的工作树内容)**，两面对同一个词可以给出
	// 不同答案。过去「面」只在散文/口径串里说 ⇒ 机器面拿不到直读口。此处按**只增**落键：
	//   · 只写 `meta` 的**按需子键**（`face`）—— 不加第七个顶层键（`main.go` 口径 2）、
	//     不覆盖任何旧子键（`face` 不在 `envMetaReserved` 里）；
	//   · **只在 `--json` 那一态落键**（人面表格 / 退码 / 既有键逐字节不变，判在打印之前）；
	//   · 零命中那一档同样落键（**零命中 ≠ 没有** —— 正是要知道「读的是哪个面」的场合）。
	if inv.jsonGiven {
		inv.metaAddJSON("face", jstr(codeFaceWorktree))
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i]["path"] != rows[j]["path"] {
			return rows[i]["path"] < rows[j]["path"]
		}
		return atoiSafe(rows[i]["line"]) < atoiSafe(rows[j]["line"])
	})
	// ★ 聚合两档的出口（缺口 `GAP-20260928-53` 的 ②）：**件名 + 命中数**（`--count`）或**只列件名**
	// （`--files-only`）。走同一份汇总前缀（「扫了 N 件 · 命中 M 条」）⇒ 两档与默认档的读者拿到同一组底数。
	// 硬顶（本页最多 `rowCap` 行）在聚合面上仍然生效，且**照实自报**（`markTruncated` + `warnings[]` +
	// `meta.truncated_detail` 三件，与默认档同一条路 —— 缺口 `GAP-20260927-273` 的判法不许只覆盖一半）。
	if aggFilesOnly || aggCount {
		files := append([]string{}, filesOrder...)
		sort.Strings(files) // 判词确定性：map 的乱序不许决定输出次序
		aggRows := make([]map[string]string, 0, len(files))
		for _, f := range files {
			if aggFilesOnly {
				aggRows = append(aggRows, map[string]string{"path": f})
			} else {
				aggRows = append(aggRows, map[string]string{"path": f, "count": strconv.Itoa(fileHits[f])})
			}
		}
		if aggCount {
			// 命中多的在前（同数按件名字典序 —— 上面已排好 ⇒ 稳定排序给出的次序是确定的）。
			sort.SliceStable(aggRows, func(i, j int) bool {
				return atoiSafe(aggRows[i]["count"]) > atoiSafe(aggRows[j]["count"])
			})
		}
		totalFiles := len(aggRows)
		// `--offset`（T19）：同一口径 —— 聚合面也按「件」翻页（先跳过起点，再截本页页长）。
		cut := totalFiles > offSkip+rowCap
		if offSkip > 0 {
			if offSkip >= len(aggRows) {
				aggRows = aggRows[:0]
			} else {
				aggRows = aggRows[offSkip:]
			}
		}
		if len(aggRows) > rowCap {
			aggRows = aggRows[:rowCap]
		}
		fmt.Fprintf(stderr, "%s: 扫了 %d 件 · 命中 %d 条", progName, scanned, hits)
		aggFields := []string{"path"}
		if aggCount {
			aggFields = []string{"path", "count"}
		}
		fmt.Fprintf(stderr, " · 命中件 %d 个", totalFiles)
		if cut {
			fmt.Fprintf(stderr, "（本页只列前 %d 个件 —— 收窄：--path / --glob / --limit）", len(aggRows))
		}
		if skippedBig > 0 {
			fmt.Fprintf(stderr, " · 跳过 >%dMB 的件 %d 个", codeFindMaxFileBytes>>20, skippedBig)
		}
		fmt.Fprintln(stderr)
		// 判词先于结果写：跳过 ≠ 没有（机器面同一份清单 ⇐ 同一真源）。
		codeFindAddSkippedMeta(inv, skipped)
		codeFindSkipVerdicts(stderr, skipped, inv.hasFlag("--verbose"))
		if hits == 0 {
			return codeFindZeroHitRC(inv, stderr, skipped)
		}
		// 页脚（T19）：`--offset > 0` 时即便**已到末条**也把「总命中/已显示/继续」给全（否则空页无解释）。
		cutFoot := cut || offSkip > 0
		if cutFoot {
			inv.markTruncated()
			inv.warnf("已裁 %d 个件（code find 一页 %d 个件 / 真命中 %d 个件）", totalFiles-len(aggRows), len(aggRows), totalFiles)
			inv.metaAddJSON("truncated_detail", fmt.Sprintf(
				`{"cut_from":"tail","kept_items":%d,"dropped_items":%d,"total_items":%d}`,
				len(aggRows), totalFiles-len(aggRows), totalFiles))
		}
		markCodeFindTruncated(inv, aggRows, cut)
		markCodeFindFace(inv, aggRows)
		markCodeFindPathKind(inv, aggRows, pathKind)
		if aggFilesOnly {
			markCodeFindCount(inv, aggRows, hits)
		}
		rcAgg := listCmd(inv, stdout, stderr, aggFields, aggRows)
		if cutFoot {
			fmt.Fprintf(stderr, "%s\n", codeFindCutLine(inv, pats, offSkip, len(aggRows), totalFiles, rowCap, "个件"))
		}
		return rcAgg
	}
	fmt.Fprintf(stderr, "%s: 扫了 %d 件 · 命中 %d 条", progName, scanned, hits)
	// cut —— 本跑**真裁了条**（命中数比这一页多）⇒ 两面都要自报（缺口 `GAP-20260927-273`）。
	// ★ 分母是 `emittedMatches`（已列进一页的**命中**数）而非 `len(rows)`：上下文档里一页行数 ≠ 命中数
	//   （缺口 `GAP-20260927-250`）。默认档 `emittedMatches == len(rows)` ⇒ 读数与改前逐字同。
	cut := emittedMatches < hits
	if cut {
		fmt.Fprintf(stderr, "（本页只列前 %d 条 —— 收窄/翻页：--path / --glob / --limit / --offset）", emittedMatches)
	}
	if skippedBig > 0 {
		fmt.Fprintf(stderr, " · 跳过 >%dMB 的件 %d 个", codeFindMaxFileBytes>>20, skippedBig)
	}
	fmt.Fprintln(stderr)
	// 判词先于结果写：跳过 ≠ 没有（机器面同一份清单 ⇐ 同一真源）。
	codeFindAddSkippedMeta(inv, skipped)
	codeFindSkipVerdicts(stderr, skipped, inv.hasFlag("--verbose"))
	if hits == 0 {
		return codeFindZeroHitRC(inv, stderr, skipped)
	}
	// ★ 截断**自报**（缺口 `GAP-20260927-273` · 2026-09-27）。
	//
	// 病根（父代理现场实测）：命中 250 条时 `items` 只有 200 条，而包封 `truncated` 恒 `false`、
	// `warnings[]` 恒空 ⇒ **机器面**拿到的是一份「看起来完整」的残缺清单 ✗（脚本/子代理据此判
	// 「有/无」正好判错）；**人面** TTY 末行还会说「共 200 条」（同病：看起来是全集）。
	//
	// 口径（**只用既有的面** —— 不加新旗标 ✗ · 不动 `codeFindRowCap` 这个上限值 ✗）：
	//
	//	① 机器面真值 ← 复用既有包封件（顶层六键**一个不多一个不少** ✗ 第七键）：
	//	   `truncated=true`（`inv.markTruncated()` 是**唯一**置位口）
	//	   + `warnings[]` 一条「已裁 N 条」（与 `truncated=true` 同批）
	//	   + `meta.truncated_detail` 四键（块D `K-1` 形状 · 唯一判定口 `truncatedDetailJudge`）。
	//	   `cut_from` 取 `tail`：命中**攒满一页之后的那些被丢掉**（cap 判在 `len(rows) < codeFindRowCap`）；
	//	   三数自校：`kept_items + dropped_items == total_items`。
	//	② 人面末行 ← 见 `listCmd` 之后那一句：表格出完才说，**明说本页不是全集**。
	//
	// 没裁 ⇒ 三件**一律不写**（余量不是「裁了」· 缺席 ≠ 假值）：未截断两面的字节与今日**逐字相同**。
	if cut {
		inv.markTruncated()
		inv.warnf("已裁 %d 条（code find 一页 %d 条 / 真命中 %d 条）", hits-emittedMatches, emittedMatches, hits)
		inv.metaAddJSON("truncated_detail", fmt.Sprintf(
			`{"cut_from":"tail","kept_items":%d,"dropped_items":%d,"total_items":%d}`,
			emittedMatches, hits-emittedMatches, hits))
		// ★ T19：机器面也给翻页入口（`meta.how_to_restore` —— 与 `chat show` 那一格**同一条** §3.3
		//   口径：只在**真裁**时落键，一条照抄能跑的下一条命令）。
		inv.metaAddJSON("how_to_restore", jstr(codeFindResumeCmd(inv, pats, offSkip+emittedMatches, rowCap)))
	}
	markCodeFindTruncated(inv, rows, cut)
	markCodeFindFace(inv, rows)
	markCodeFindPathKind(inv, rows, pathKind)
	markCodeFindCount(inv, rows, hits)
	rc := listCmd(inv, stdout, stderr, []string{"path", "line", "text"}, rows)
	if cut {
		// 人面末行（T19）：表格之后再钉一句 —— 三件都要有，且**续查命令能直接照抄**。
		fmt.Fprintf(stderr, "%s\n", codeFindCutLine(inv, pats, offSkip, emittedMatches, hits, rowCap, "条"))
	}
	return rc
}

// codeFindPathKindDir / codeFindPathKindFile —— `code find --json path_kind` 的取值**闭集**（缺口
// `GAP-20260927-307` 第一半）：`--path` 指的**那一件**是目录（`dir`）还是常规件（`file`）。
const (
	codeFindPathKindDir  = "dir"
	codeFindPathKindFile = "file"
)

// markCodeFindPathKind —— `--json` 那一态给每条目落一格 `path_kind`（缺口 `GAP-20260927-307` 第一半）。
//
// 病（缺口逐字）：`code find --path <单件>` 在 `--json` 面**分不出 dir/file** —— 只给件名，
// 机读脚本无从知道这一跑扫的是一件还是整棵子树。
//
// 与 `markCodeFindTruncated` / `markCodeFindFace` / `markCodeFindCount` **同一形态**（逐行写 ·
// 跑级真值 · 只在 `--json` 落键 ⇒ 不给这一格时输出逐字节不变）：
//
//	· 值从**同一真源**现算 —— `--path` 分支里那一处 `os.Stat(base)` 的 `st.IsDir()`（✗ 不另造第二套判定）；
//	  不给 `--path` ⇒ 扫的是仓根（目录）⇒ `dir`；
//	· 逐行写（`items` 里每一格同一值：这是**跑级真值**、不是条目自己的属性）。
func markCodeFindPathKind(inv *invocation, rows []map[string]string, kind string) {
	if inv == nil || !inv.jsonGiven {
		return
	}
	for _, r := range rows {
		r["path_kind"] = kind
	}
}

// markCodeFindTruncated —— `GAP-20260928-118`（2026-09-28 · 本枚）：把**跑级**截断真值落到字段面上。
//
// 病灶（现读）：截断此前只有一个读口 —— 顶层包封的 `truncated`（+ `warnings[]` + `meta.truncated_detail`）；
// 字段面（`--json <字段>`）合法名字仅 `path,line,text`，点名 `truncated` 直接报未知字段 ⇒ 只想看截断位
// 的机检脚本在字段面上**拿不到直读口**（本命令三档面：默认 / `--count` / `--files-only`）。
//
// 口径（**只加新键 · 不动既有任何格 · 不新旗标**）：
//
//	· 值 = 本跑**那一档面自己的**截断真值（默认面 = 行数被一页裁掉；聚合两档 = 件数被裁掉）——
//	  与置 `inv.markTruncated()` 的**同一个** `cut` 变量同源，**不另算一遍** ✗；
//	· 逐行写（`items` 里每一格同一值：这是跑级真值，不是一个条目自己的属性 —— 注解写清，不冒充行属性）；
//	· **只在 `--json` 那一态落键**：非 JSON 面（表格）与不给这一格的调用**逐字节不变**；
//	· 值与包封 `truncated` 恒同真（不给这一格时包封那一格照旧，两处不是两套判据）。
func markCodeFindTruncated(inv *invocation, rows []map[string]string, cut bool) {
	if inv == nil || !inv.jsonGiven {
		return
	}
	v := "false"
	if cut {
		v = "true"
	}
	for _, r := range rows {
		r["truncated"] = v
	}
}

// markCodeFindFace —— `--json` 那一态给每条目落一格 `face`（缺口 `GAP-20260929-29` 的第二半）。
//
// 与 `markCodeFindTruncated` 同一形态（逐行写 · 跑级真值 · 只在 `--json` 落键）⇒ 不给这一格时
// 输出逐字节不变。本命令走 `filepath.Walk` **直读工作树**（tracked + 未跟踪件）⇒ `face` 恒为
// `codeFaceWorktree`；同仓另一把「词在哪儿」的正门（`impact` 的 ④a）走**索引面**（`codeFaceIndex`）。
// 零命中那一档同样落键（**零命中 ≠ 没有** —— 正要知道读的是哪个面）。
func markCodeFindFace(inv *invocation, rows []map[string]string) {
	if inv == nil || !inv.jsonGiven {
		return
	}
	for _, r := range rows {
		r["face"] = codeFaceWorktree
	}
}

// markCodeFindCount —— `--json` 那一态给每条目落一格 `count`（缺口 `GAP-20260928-142` · 本枚）。
//
// 与 `markCodeFindTruncated` / `markCodeFindFace` **同一形态**（逐行写 · 跑级真值 · 只在 `--json`
// 落键 ⇒ 不给这一格时输出逐字节不变）：
//
//   - 值 = 本跑**命中条数**（`hits`，≠「一页列出的条数」—— 那一格是 `meta.count`）；默认面 /
//     `--files-only` 面逐行同一值（这是**跑级真值**，不是条目自己的属性）；
//   - `--count` 聚合面**不覆盖**：那一档 `count` 是**按件命中数**（既有语义 `{path,count}`）——
//     故本函数只在行里**没有** `count` 键时才写（`continue` 保留既有格）。
//
// 为什么走这里（缺口本体）：`--json` 的**出口白名单**（`cmd.fields`）此前没登记 `count`
// ⇒ 聚合面明明产出它，`emitSelected` 却在出口把它拒成 `未知字段`；把 `count` 登进**可选字段层**
// （`optFields`，与 `approveOptionalFields` 同一体例）后，出口收下、本命令逐行产出 ⇒ 表与产出集同源。
func markCodeFindCount(inv *invocation, rows []map[string]string, hits int) {
	if inv == nil || !inv.jsonGiven {
		return
	}
	v := strconv.Itoa(hits)
	for _, r := range rows {
		if _, ok := r["count"]; ok {
			continue // `--count` 档的按件命中数：既有语义，不覆盖
		}
		r["count"] = v
	}
}

// cmdCodeShow —— `zerg code show <件:行>`：读出源码里**某一行的邻域**（只读 · 与 `code find` 同族）。
//
// 为什么与 `find` 同族却单列一条：`find` 答「**在哪**」，`show` 答「**那处长什么样**」——
// 每一次自开发都是「先找、再看」两问；两问都靠手搓 `sed -n` / `awk` 顶着，就没有命令面可言
// （设计稿 §二 2.3 逐字「AI agent 不许绕过命令面直拼 curl/shell」）。
//
// 口径（**照 `code find` 的形态与退码族，不自造**）：
//
//	形态 `zerg code show <件:行> [--ctx <N>] [--json <字段>]`
//	     · 整件读 `zerg code show <件> [--offset <N> --limit <M>]`（行号窗口 · 硬上限 2000 行）
//	输出 `path/line/text/target` 逐条（`target=yes` 标出被点的那一行 · 机器面六键包封）
//	退码 `0` 出邻域 · `1` 件不在（**不是错**，是「没有」）· `2` 用法错
//	     （缺参 / 没冒号 / 行号非正整数 / 行号越界 / 件出仓 / 点的是目录 / `--ctx` 坏）
//	     · `8` 仓根解析不到 · 件读不动或不是文本（**不给结论**）
//
// ★ 行号越界判 `2`（不是 `1`）：`1` 在本族里的语义是「**真没有**」，而越界是**你点的位置不对**
//
//	—— 用法错（任务单 `波7` 序71 的判据逐字：「负控：行号越界 ⇒ rc=2」）。
//
// ★ `--out <件>`（本枚 · edge-node 蛋实测 2026-11-06 的**第二层**）：整件读的正文**逐字节**落盘，
// stdout 只回一行回执（`已写入 <绝对路径> · N 字节 · sha256 前16`）。为什么必须有：CLI 直跑
// `code show README.md --full` 一字不裁（壳内实测 7316 字节），可回包**经蛋的工具层**时仍被
// 4000 字节首尾窗（`internal/gateway` 的 `maskToolOutput`）从**中间**挖掉 4792 字符 ⇒ 「落盘再分段读」
// 才是唯一不受窗宽影响的路。不给 `--out` ⇒ 直通旧路径（`outEmitRun` 第一句就返回）⇒ 输出逐字节不变。
// 外壳与回执文案照仓内先例 `outEmitRun`/`outEmitReceipt`（三族共用一处，✗ 不自造第二套）。
func cmdCodeShow(inv *invocation, stdout, stderr io.Writer) int {
	return outEmitRun(inv, stdout, stderr, strings.TrimSpace(inv.flagVal("--out")),
		func(w io.Writer) int { return codeShowRun(inv, w, stderr) })
}

func codeShowRun(inv *invocation, stdout, stderr io.Writer) int {
	// `--count` / `--files-only` 是 `code find` 的**按件聚合**两档（缺口 `GAP-20260928-53` 的 ②）。
	// 它们今天在本命令上是 dispatch 那条「未知旗标 2」（解析器还没有这两个名字）；
	// 现在它们**上了全局户口**（`main.go` 的解析器只有一张旗标表、且明文禁止「给两条命令
	// 各开一个分叉」⇒ 只能在那一处登记）⇒ 必须在这里按**同一形状**把「不归本命令用
	// 的旗标」留住：rc=2 + 逐字点名（与 dispatch 那两行逐字同形）。不这么做，它们会从「rc=2」
	// 退成**静默吞** —— 正是缺口 `GAP-20260927-16` 记的那一类病。判在一切之前 ⇒ 零副作用。
	if inv.hasFlag("--count") || inv.hasFlag("--files-only") {
		bad := "--count"
		if inv.hasFlag("--files-only") {
			bad = "--files-only"
		}
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}
	// ★ 按符号名取整段函数体（E6d 实测教训：只给行号窗口，模型找不到位置就把轮次烧光）。
	if inv.hasFlag("--symbol") {
		return codeShowSymbolRun(inv, stdout, stderr)
	}
	// ★ 2026-11-29（设计稿 v0.3 §4.2）：`--outline` 只出骨架（符号名+行号+签名），
	//   不出正文。排队位与 `--symbol` 同级（都在「要整件」这一档之前）——
	//   它俩都是「按文件而不是按行号」取，且都只读。
	if inv.outline {
		return codeShowOutlineRun(inv, stdout, stderr)
	}
	if !inv.hasFlag("--batch") {
		if len(inv.args) == 0 || strings.TrimSpace(inv.args[0]) == "" {
			inv.setErr("usage", "missing_target", "缺 <件:行>")
			fmt.Fprintf(stderr, "%s: `code show` 要给 <件:行>（例：zerg code show core/cmd/zerg/main.go:100）或纯件名整件读\n", progName)
			fmt.Fprintf(stderr, "用法：zerg code show <件:行 | 件:起-止 | 件> [--ctx <N>] [--symbol <名>] [--batch <件:行,…>] [--full] [--offset <N>] [--limit <M>] [--out <件>] [--json <字段>]\n")
			return exitUsage
		}
	}
	// ★ 行窗口（本枚 · `zerg code show <件> --offset N --limit M`）：**只对整件读那一档**有效。
	// 口径照 `work read`（`--offset` 1 起 · `--limit` 正整数），但这里多一条**硬上限**
	// `codeShowFileRowCap`：给超了不报错，**钳到上限**并在真裁时明报
	// `truncated=true total_lines=N`（没裁一个字不多说）。不给旗标 ⇒ off=1/limit=cap
	// ⇒ 与改前**逐字同一段窗口**（兼容）。
	offGiven, limitGiven := inv.hasFlag("--offset"), inv.hasFlag("--limit")
	off, limit := 1, codeShowFileRowCap
	hitCap := false // 给了 `--limit` 且**超硬上限** ⇒ 真裁（只在这一档明报 truncated=true）
	if offGiven {
		v := strings.TrimSpace(inv.flagVal("--offset"))
		n, oerr := strconv.Atoi(v)
		if v == "" || oerr != nil || n < 1 {
			inv.setErr("usage", "bad_offset", "--offset 不是正整数")
			fmt.Fprintf(stderr, "%s: --offset 要从 1 起的正整数（窗口起点行）：%q ⇒ 退码 2\n", progName, v)
			return exitUsage
		}
		off = n
	}
	if limitGiven {
		v := strings.TrimSpace(inv.flagVal("--limit"))
		n, lerr := strconv.Atoi(v)
		if v == "" || lerr != nil || n < 1 {
			inv.setErr("usage", "bad_limit", "--limit 不是正整数")
			fmt.Fprintf(stderr, "%s: --limit 要从 1 起的正整数（窗口行数）：%q ⇒ 退码 2\n", progName, v)
			return exitUsage
		}
		if n > codeShowFileRowCap {
			n = codeShowFileRowCap // 硬上限：钳住（真裁由 codeShowWholeFile 明报）
			hitCap = true
		}
		limit = n
	}
	// 窗口旗标只服务整件读：`<件:行>`/`件:起-止` 自带行号、`--batch` 各项目带行号
	// ⇒ 同时给属**用法错**（两条入口各管一件事，不猜调用方想听谁的）。
	windowGiven := offGiven || limitGiven
	windowConflict := func(where string) int {
		inv.setErr("usage", "window_with_line_target", "--offset/--limit 只对整件读有效")
		fmt.Fprintf(stderr, "%s: `--offset`/`--limit` 只给**整件读**（纯件名）用；%s ⇒ 退码 2\n", progName, where)
		// ★ D26：不只报退码 —— 按**他真敲的那一枚目标**现算等价正解，照抄即可
		//   （实测同一个形态错误连撞三遍：只给「用法：…」等于让人自己反推）。
		if fix := codeShowWindowFixLines(inv, off, limit, offGiven, limitGiven); len(fix) > 0 {
			fmt.Fprintf(stderr, "正解（照抄其中一条 · 三形态见 `%s code show --help`）：\n", progName)
			for _, ln := range fix {
				fmt.Fprintln(stderr, ln)
			}
		}
		fmt.Fprintf(stderr, "用法：zerg code show <件> --offset <N> --limit <M>（例：zerg code show core/go.mod --offset 100 --limit 11）\n")
		return exitUsage
	}
	ctx := codeShowDefaultCtx
	if s := strings.TrimSpace(inv.flagVal("--ctx")); s != "" {
		n, cerr := strconv.Atoi(s)
		if cerr != nil || n < 0 {
			inv.setErr("usage", "bad_ctx", "--ctx 不是非负整数")
			fmt.Fprintf(stderr, "%s: --ctx 要是非负整数（0 = 只看那一行）：%q ⇒ 退码 2\n", progName, s)
			return exitUsage
		}
		ctx = n
	}
	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 读不了码（不给结论 · 退码 8）\n", progName)
		fmt.Fprintf(stderr, "在仓内跑，或设 ZERG_REPO=<仓根>\n")
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	// ★ 本枚（允许根单点）：`--allow-sibling-repo` 与 `fs read`/`fs write` **同名同义同解析** ——
	//   旗标闭集走 `fsToolSibling`，根的判定走 `fsToolResolveAllowedPath`（✗ 本族不再自己判一遍）。
	//   不给旗标 ⇒ (`""`,`""`,exitOK) 且零输出 ⇒ 旧路径逐字不变。
	sibName, sibRoot, src := fsToolSibling(inv, stderr, root)
	if src != exitOK {
		return src
	}
	sc := codeShowScope{root: root, sibName: sibName, sibRoot: sibRoot}
	// ★ `--batch`（缺口 `GAP-20260927-233` · 2026-10-04）：一发取**多处** `件:行`（逗号分隔）。
	if inv.hasFlag("--batch") {
		if windowGiven {
			return windowConflict("--batch 的每一项自带行号")
		}
		return cmdCodeShowBatch(inv, stdout, stderr, sc, ctx)
	}
	// ★ 精确取行档（2026-11-20）：`--match <模式>` —— 扫仓里**每一行**，命中即带 ±ctx 上下文原文
	// （与 `code find` 走同一份 `codeScanFiles`、`--ctx`、允许根与退码族）。这是对话/执行者「一次拿到
	// 命中行 + 上下文原文」的正门：不再靠 4–5 轮试探，一次跑完。
	//
	// 口径（三铁律）：
	//
	//· 命中 ⇒ 逐命中输出 `path/line/text/match` 四条（`match=yes` 标命中行）。`--ctx 0` ⇒ 只命中行本身。
	//· 无命中 ⇒ rc=1（「没有」不是错，与 `code find` 零命中同族）+ 逐字点名那个模式：
	//     `zerg code show --match '<模式>' —— 扫仓零命中（没找到）。例：zerg code find '<模式>'
	//· 多命中 ⇒ 每处都列（`path` 列区分件），调用方自己挑。
	//
	// 红旗标：`--match` 与位置参数 / `--batch` 互斥（二选一）；与 `--ctx` 同轴（半径）。
	// 名字进 `valueFlagName`（main.go）才能被解析器收——见该处批。
	if inv.hasFlag("--match") {
		// 位置参数在这里是**目标件/目录**（不是 <件:行>），与 --match 天然合用。
		if inv.hasFlag("--batch") {
			inv.setErr("usage", "match_with_batch", "--match 与 --batch 不许同时给")
			fmt.Fprintf(stderr, "%s: `--match <模式>` 与 `--batch <件:行,…>` 不许同时给（二选一）⇒ 退码 2\n", progName)
			return exitUsage
		}
		return codeShowMatchRun(inv, stdout, stderr)
	}
	target := strings.TrimSpace(inv.args[0])
	// ★ 缺口 `GAP-20261001-59`（本枚 · P1）：**纯件名 = 整件读**（Hermes 侧 `read_file` 在 CLI 的正门）。
	// 判据：目标里**没有冒号** ⇒ 整件读；有冒号仍走 `<件:行 | 件:起-止>`（既有两档一字不动）。
	if !strings.Contains(target, ":") {
		return codeShowWholeFile(inv, stdout, stderr, sc, target, off, limit, windowGiven, hitCap)
	}
	if windowGiven {
		return windowConflict("<件:行>/<件:起-止> 自带行号")
	}
	rows, header, rc := codeShowResolveOne(inv, stderr, sc, target, ctx, inv.hasFlag("--ctx"))
	if rc != exitOK {
		return rc
	}
	fmt.Fprint(stderr, header)
	return listCmd(inv, stdout, stderr, []string{"line", "text"}, rows)
}

// codeShowWindowFixLines —— `--offset`/`--limit` 撞上「自带行号的目标」时，按调用方**真敲的那一枚目标**
// 现算可照抄的正解（缺口 D26：只报 rc=2 等于把人留在原地 —— 实测同一个形态错误连撞三遍）。
//
// 三形态与 `--help` 的 args 四行**同源**（改一处必须同改两处：命令表 args 是给人读的那一版）：
//
//	① 行号自带 ⇒ 删旗标（`<件>:<行>` / `<件>:<起-止>`）；
//	② 整件窗口 ⇒ 目标摘成**纯件名**，窗口印他真给的那几枚数（缺哪枚就不印哪枚）；
//	③ 等价区间 ⇒ `--offset N --limit M` ≡ `<件>:N-N+M-1`（两枚都给才印）。
func codeShowWindowFixLines(inv *invocation, off, limit int, offGiven, limitGiven bool) []string {
	// `--batch` 的每一项自带行号 ⇒ 正解只有一种：把 --offset/--limit 删掉。
	if inv.hasFlag("--batch") {
		return []string{fmt.Sprintf("  %s code show --batch <件:行,…>        # 每项自带行号 ⇒ 删掉 --offset/--limit", progName)}
	}
	if len(inv.args) == 0 {
		return nil
	}
	target := strings.TrimSpace(inv.args[0])
	colon := strings.LastIndex(target, ":")
	if colon <= 0 || colon == len(target)-1 {
		return nil // 目标没自带行号 ⇒ 不是本冲突，不猜
	}
	rel := target[:colon]
	out := []string{fmt.Sprintf("  %s code show %s        # ① 行号自带 ⇒ 删掉 --offset/--limit", progName, target)}
	flags := ""
	if offGiven {
		flags += fmt.Sprintf(" --offset %d", off)
	}
	if limitGiven {
		flags += fmt.Sprintf(" --limit %d", limit)
	}
	if flags != "" {
		out = append(out, fmt.Sprintf("  %s code show %s%s        # ② 整件读的行窗口（件名不带冒号）", progName, rel, flags))
	}
	if offGiven && limitGiven {
		out = append(out, fmt.Sprintf("  %s code show %s:%d-%d        # ③ 等价区间形态（与②同一段行）", progName, rel, off, off+limit-1))
	}
	return out
}

// codeShowWholeFile —— `zerg code show <件>`：**整件读**（缺口 `GAP-20261001-59` · 本枚 · P1）。
//
// 为什么：`code show` 此前**强制** `<件:行>`（不给行号退 2，`--full` 也同退 2）；`code find` 只管找、
// 不管读 ⇒ Hermes 侧 `read_file`（整件读）在虫族 CLI **无正门**，子代理读整件只能绕过 CLI，取证链
// 落在 CLI 之外。此举照「能走 CLI 就走」给它一条正门（不加新命令、不新开族）。
//
// 口径（**照本命令既有退码族**，不自造）：`0` 出整件 · `1` 件不在（**不是错**）· `2` 用法错（出仓 /
// 点的是目录 / `--offset` 越界）· `8` 读不动 / 不是文本（**不给结论**）。一页上限 `codeShowFileRowCap`
// （照 `read_file` 的 2000 行口径）⇒ 超限截断并**自报**（`truncated` + `warnings[]` + `meta.truncated_detail`）。
// `--ctx` 在整件档无意义（无被点的行）⇒ 忽略（不报错，避免与单行档两套判法）。
//
// ★ 行窗口（本枚）：`--offset N --limit M` 取**行号窗口** `[N, N+M-1]`（1 起 · `limit` 已在调用侧
// 钳到 `codeShowFileRowCap` 硬上限）。不给旗标 ⇒ `off=1/limit=cap` ⇒ 与改前**逐字同一段**（兼容）。
// 真裁了（`--limit` 超硬上限、钳后仍未到件尾）⇒ `truncated=true` + 人面明报 `truncated=true total_lines=N`
// （不静默截断；只取中间一段窗口不算裁，`total_lines` 已给足翻页信息）。
// codeShowScope —— `code show` 一趟解析出来的**根面**（主仓根 ＋ 兄弟仓正门）。
//
// ★ 只有这三个字段：`--allow-sibling-repo` 的闭集判定在 `fsToolSibling`、根的判定在
// `fsToolResolveAllowedPath` —— 本结构**不承载第二套判据**（✗ 只做搬运）。
type codeShowScope struct {
	root, sibName, sibRoot string
}

func codeShowWholeFile(inv *invocation, stdout, stderr io.Writer, sc codeShowScope, rel string, off, limit int, windowGiven, hitCap bool) int {
	// ★ 本枚（允许根单点）：路径一律交给 `fsToolResolveAllowedPath` 判（与 `fs read` 同一个函数 ·
	//   同一套允许根 · `--allow-sibling-repo` 同一枚旗标）。原来这里自己写的 `~` 展开 / `..` 逃逸 /
	//   `HasPrefix` 三条判据已删除 —— 那正是「允许根被实现三遍、各说一套」的病灶。
	//   只读面保留遗留口径 `readOnlyExplicitAbs`（`GAP-20260928-103`：绝对路径 = 显式指向）。
	abs, _, label, _, rrc := fsToolResolveAllowedPath(inv, stderr, sc.root, sc.sibName, sc.sibRoot, rel,
		fsResolveOpts{readOnlyExplicitAbs: true, face: "code show"})
	if rrc != exitOK {
		return rrc
	}
	nrel := label
	st, serr := os.Stat(abs)
	if serr != nil {
		inv.setErr("failed", "file_absent", "件不在")
		fmt.Fprintf(stderr, "%s: 件不在：%s —— **这不是错，是「没有」**（退码 1）；件要按**仓根相对路径写全**（带目录，如 core/internal/api/chat_turn_lease.go），只给文件名找不到 ⇒ 先用 `zerg code find <名>` 定位\n", progName, label)
		return exitFail
	}
	if st.IsDir() {
		inv.setErr("usage", "target_is_dir", "点的是目录")
		fmt.Fprintf(stderr, "%s: 点的是目录、不是件：%s（先 `code find` 定位到件 · 退码 2）\n", progName, rel)
		return exitUsage
	}
	b, rerr := os.ReadFile(abs)
	if rerr != nil {
		inv.setErr("blocked", "file_unreadable", "件读不动")
		fmt.Fprintf(stderr, "%s: 件读不动（%v）⇒ 不给结论（退码 8）\n", progName, rerr)
		fmt.Fprintf(stderr, "下一步：zerg code find <正则> --path <目录>（先定位到可读文本件与行号）\n")
		return exitBlocked
	}
	if !utf8.Valid(b) {
		inv.setErr("blocked", "not_text", "件不是文本")
		fmt.Fprintf(stderr, "%s: 件不是文本（非 UTF-8 ⇒ 不猜它的行号）⇒ 不给结论（退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：zerg code find <正则> --path <目录>（先定位到可读文本件与行号）\n")
		return exitBlocked
	}
	lines := strings.Split(string(b), "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	total := len(lines)
	// ★ 行窗口（本枚）：`start` 1 起；不给旗标 ⇒ start=1 / limit=cap ⇒ 与改前**同一段**。
	start := 1
	if windowGiven {
		start = off
	}
	if total > 0 && start > total {
		if !windowGiven {
			start = 1 // 兜底：不给旗标时改前是「0 行也照出」，本枚不新报错
		} else {
			inv.setErr("usage", "offset_out_of_range", "--offset 越界")
			fmt.Fprintf(stderr, "%s: --offset 越界：%s 共 %d 行，--offset=%d ⇒ 退码 2\n", progName, nrel, total, off)
			return exitUsage
		}
	}
	end := 0
	if total > 0 {
		end = start + limit - 1
		if end > total {
			end = total
		}
	}
	var shown []string
	if total > 0 {
		shown = lines[start-1 : end]
	}
	// 真裁 = **硬上限钳掉了调用方要的行**（`--limit > cap` 且钳后仍未到件尾）。
	// 只取一段 `[offset, offset+limit)` 而件尾还有行**不是**裁：调用方要的就是这一段（`total_lines`
	// 已给，翻页靠它自己算），这里不虚报 truncated。不给旗标 ⇒ 沿用改前口径 `total > cap`（逐字不变）。
	cut := end < total
	if windowGiven {
		cut = hitCap && end < total
	}
	if !windowGiven {
		fmt.Fprintf(stderr, "%s: %s 整件读（共 %d 行）\n", progName, nrel, total)
		// ★ GAP-20261210-26（2026-12-10）：大件整件读 ⇒ **多给一句定位建议**（走 stderr）。
		//   为什么走 stderr：本仓口径「stdout = 正文，元信息走 stderr」，写进 stdout 会污染管道与 `--json` 面。
		//   为什么要有它：模型读大件时不会自己想到 `code context`，提示词纪律靠不住 ⇒ 让程序说。
		if total > codeShowHintLines {
			// ★ 2026-12-14（Mr2109 点出：大文件该先看索引）：原来只提 `code context`（单符号），
			//   实测三条会话 126 次 code 调用里 `--outline` **0 次** —— 模型根本不知道有索引面，
			//   于是靠一次次 `find`/`show --symbol` 小步刨（单件被查 12 次）。索引必须是**第一建议**。
			fmt.Fprintf(stderr, "%s: 提示：本件 %d 行（> %d）。先看索引：`%s code show <件> --outline`（符号+签名+行号，本件一行一条），再按行段 `%s code show <件>:<起>-<止>` 取；单符号也可 `%s code context <符号>`。\n",
				progName, total, codeShowHintLines, progName, progName, progName)
		}
	} else {
		fmt.Fprintf(stderr, "%s: %s 第 %d-%d 行（共 %d 行 · 窗口 --offset %d --limit %d）\n",
			progName, nrel, start, end, total, off, limit)
	}
	// ★ 行尾被裁必须**明报 + 给可照抄的续读命令**（本枚 · edge-node 蛋实测 2026-11-06）：
	//   整件读的每一格仍过 `codeTextCell` 的 `codeShowCellWidth` 字上限 ⇒ 长行行尾静默换成 `…`，
	//   而抬头照旧说「整件读（共 101 行）」⇒ 蛋把残片当全件（实测 README 4 行断在半句）。
	//   续读旗标**不新造**：就是既有的 `--full`（`main.go:1745` 上户口 · 缺口 `GAP-20260927-09`
	//   「长行不截断」· `--help` 的 usage 已列 `[--full]`）⇒ 这里只补「说清裁了几行 + 两条照抄」，
	//   默认那一段输出（stdout 每格、stderr 抬头）**一个字不动**。
	if !inv.full {
		if clip := codeShowClippedLines(shown, start); len(clip) > 0 {
			nums := make([]string, len(clip))
			for i, n := range clip {
				nums[i] = strconv.Itoa(n)
			}
			joined := strings.Join(nums, ",")
			inv.warnf("已裁 %d 行行尾（一行最多 %d 字 · 第 %s 行）：要全宽给 `--full`", len(clip), codeShowCellWidth, joined)
			fmt.Fprintf(stderr, "%s: ⚠ 已裁 %d 行行尾（一行最多 %d 字 · 断在 `…` 的是第 %s 行）\n",
				progName, len(clip), codeShowCellWidth, joined)
			fmt.Fprintf(stderr, "%s: 续读照抄（整件不裁 · 行尾不再省略）：%s code show %s --full\n", progName, progName, nrel)
			fmt.Fprintf(stderr, "%s: 或只取该行全宽（照抄）：%s code show %s:%d --ctx 0 --full\n",
				progName, progName, nrel, clip[0])
		}
	}
	if cut {
		inv.markTruncated()
		if !windowGiven {
			inv.warnf("已裁 %d 行（code show 整件读一页 %d 行 / 全件 %d 行）", total-len(shown), len(shown), total)
			inv.metaAddJSON("truncated_detail", fmt.Sprintf(
				`{"cut_from":"tail","kept_items":%d,"dropped_items":%d,"total_items":%d}`,
				len(shown), total-len(shown), total))
		} else {
			inv.warnf("已裁 %d 行（窗口 %d-%d / 全件 %d 行）", total-end, start, end, total)
			inv.metaAddJSON("truncated_detail", fmt.Sprintf(
				`{"cut_from":"tail","kept_items":%d,"dropped_items":%d,"total_items":%d,"offset":%d,"limit":%d}`,
				end-start+1, total-end, total, start, limit))
			// ★ 真裁时**明报**（任务单逐字 `truncated=true total_lines=N`）：不许让调用方把一页当全件。
			fmt.Fprintf(stderr, "%s: truncated=true total_lines=%d（窗口只到第 %d 行 · 下一步照抄 `--offset=%d --limit=%d`）\n",
				progName, total, end, end+1, limit)
		}
	}
	rows := make([]map[string]string, 0, len(shown))
	for i, ln := range shown {
		rows = append(rows, map[string]string{
			"path":        nrel,
			"line":        strconv.Itoa(start + i),
			"text":        codeTextCell(inv, ln),
			"target":      "no",
			"offset":      strconv.Itoa(start),
			"limit":       strconv.Itoa(limit),
			"total_lines": strconv.Itoa(total),
			"truncated":   strconv.FormatBool(cut),
		})
	}
	return listCmd(inv, stdout, stderr, []string{"line", "text"}, rows)
}

// codeShowResolveOne —— 解析**一个** `<件:行 | 件:起-止>` 目标并取出它的邻域行（单目标路与
// `--batch` 路**共用这一份口径** —— 两处不许各判一遍 · 缺口 `GAP-20260927-233`）。
//
// 返回 `(rows, header, rc)`：`rc == exitOK` 时 `header` 是那行人面抬头
// （`<件> 第 N 行（共 M 行 · 窗口 ±ctx）`）、`rows` 是邻域逐行；`rc != exitOK` 时已写好 stderr
// 与 `inv.setErr`（退码族与单目标档**逐字同**：`1` 件不在 · `2` 用法错 · `8` 读不动/非文本）。
func codeShowResolveOne(inv *invocation, stderr io.Writer, sc codeShowScope, target string, ctx int, ctxGiven bool) ([]map[string]string, string, int) {
	colon := strings.LastIndex(target, ":")
	if colon <= 0 || colon == len(target)-1 {
		inv.setErr("usage", "bad_target", "目标不是 <件:行>")
		fmt.Fprintf(stderr, "%s: 目标要写成 <件:行>（没冒号或没给行号）：%s ⇒ 退码 2\n", progName, target)
		fmt.Fprintf(stderr, "例：zerg code show core/go.mod:12\n")
		return nil, "", exitUsage
	}
	rel, spec := target[:colon], target[colon+1:]
	// ★ 缺口 GAP-20261019-08（2026-10-19）：`件:起:止`（**双冒号**）必须具名纠形。
	// 改前：LastIndex 取最后一个冒号 ⇒ `:起` 被留在件名里 ⇒ 报「件不在」——**错归因**，
	// 调用方会去怀疑件名而不是写法。实测本地卵在同一个死循环里连烧三轮预算。
	// 现在：认出「两个数字段」这种双冒号形态 ⇒ 退码 2 ＋ **给出可照抄的正确命令**。
	if strings.Count(target, ":") >= 2 {
		if i := strings.LastIndex(target[:colon], ":"); i > 0 {
			a, b := target[i+1:colon], spec
			if _, e1 := strconv.Atoi(a); e1 == nil {
				if _, e2 := strconv.Atoi(b); e2 == nil {
					inv.setErr("usage", "bad_target_range_form", "区间形态应为 件:起-止")
					fmt.Fprintf(stderr, "%s: 区间形态是 `件:起-止`（连字符），你给的是 `件:起:止` ⇒ 照抄这条：\n"+
						"  zerg code show %s:%s-%s\n", progName, target[:i], a, b)
					return nil, "", exitUsage
				}
			}
		}
	}
	// ★ **区间档**（缺口 `GAP-20260928-53` 的 ① · 2026-09-28）：`件:起-止` 一发读出起止之间的**每一行**
	// （在册那条缺口的实测例逐字就是 `（:53-65 / :67-71）` 这一形态 —— 核一件的分区结构过去只能逐段读、
	// 或退回 read_file）。
	//
	// 旗标选型理由（为什么把区间写在**位置参数**里、而不新开一枚 `--lines <起-止>`）三条：
	//   ① **在册缺口自己把它写成了位置参数**：复现例就是 `:53-65`（同一个位置上从「一个行号」变成「一个行号区间」）；
	//   ② `--ctx` 本就是本命令的**窗口半径**（±N）—— 区间与它在语义上是同一条轴（改起止 vs 改半径），
	//     再开一枚取值旗标会让同一件事有**两个入口**；
	//   ③ 名表（`main.go` 的 `valueFlagName`）是**跨族共用**的一张（`--limit` 就与 `zerg find` 共用）
	//     ⇒ 少响一枚就少一处外溢。
	//
	// 单行（无 `-`）走**原来那一支、一行不动**（rc/输出逐字节不变）；区间走新支。
	lineNo, endNo, isRange := 0, 0, false
	if dash := strings.Index(spec, "-"); dash > 0 && dash < len(spec)-1 {
		if sn, s1 := strconv.Atoi(spec[:dash]); s1 == nil {
			if en, e1 := strconv.Atoi(spec[dash+1:]); e1 == nil && sn >= 1 && en >= 1 {
				isRange = true
				lineNo, endNo = sn, en
			}
		}
	}
	if !isRange {
		n, aerr := strconv.Atoi(spec)
		if aerr != nil || n < 1 {
			inv.setErr("usage", "bad_line", "行号不是正整数")
			fmt.Fprintf(stderr, "%s: 行号要是正整数：%q ⇒ 退码 2\n", progName, spec)
			return nil, "", exitUsage
		}
		lineNo = n
	} else if lineNo > endNo {
		inv.setErr("usage", "bad_range", "区间起点比终点大")
		fmt.Fprintf(stderr, "%s: 区间的起点比终点大：%s ⇒ 退码 2\n", progName, spec)
		return nil, "", exitUsage
	}
	// 区间档的窗口默认半径 0（区间本身就是**显式**的起止 ⇒ 不再自动外扩；
	// `--ctx` **给过**才向两端扩）—— 与 `--ttl`/`--prefix` 同一条口径：「给过旗标」与「没给」是两件事。
	if isRange && !ctxGiven {
		ctx = 0
	}
	// ★ 本枚（允许根单点）：与 `codeShowWholeFile` **同一个**解析函数、同一套根、同一枚旗标
	//   （原来这里自己写的 `..` 逃逸 / `HasPrefix(root)` 两条判据已删）。
	abs, _, label, _, rrc := fsToolResolveAllowedPath(inv, stderr, sc.root, sc.sibName, sc.sibRoot, rel,
		fsResolveOpts{readOnlyExplicitAbs: true, face: "code show"})
	if rrc != exitOK {
		return nil, "", rrc
	}
	nrel := label
	st, serr := os.Stat(abs)
	if serr != nil {
		inv.setErr("failed", "file_absent", "件不在")
		fmt.Fprintf(stderr, "%s: 件不在：%s —— **这不是错，是「没有」**（退码 1）\n", progName, rel)
		return nil, "", exitFail
	}
	if st.IsDir() {
		inv.setErr("usage", "target_is_dir", "点的是目录")
		fmt.Fprintf(stderr, "%s: 点的是目录、不是件：%s（先 `code find` 定位到件 · 退码 2）\n", progName, rel)
		return nil, "", exitUsage
	}
	b, rerr := os.ReadFile(abs)
	if rerr != nil {
		inv.setErr("blocked", "file_unreadable", "件读不动")
		fmt.Fprintf(stderr, "%s: 件读不动（%v）⇒ 不给结论（退码 8）\n", progName, rerr)
		return nil, "", exitBlocked
	}
	if !utf8.Valid(b) {
		inv.setErr("blocked", "not_text", "件不是文本")
		fmt.Fprintf(stderr, "%s: 件不是文本（非 UTF-8 ⇒ 不猜它的行号）⇒ 不给结论（退码 8）\n", progName)
		return nil, "", exitBlocked
	}
	// 行面口径与 `code find` 同一套（`strings.Split(…, "\n")` · 行号从 1 起）；
	// 另把**结尾那个空段**削掉（"a\nb\n" ⇒ 两行，不是三行）—— 只为人面「共 N 行」说得准。
	lines := strings.Split(string(b), "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if lineNo > len(lines) || (isRange && endNo > len(lines)) {
		inv.setErr("usage", "line_out_of_range", "行号越界")
		if isRange {
			hit := lineNo
			if endNo > len(lines) {
				hit = endNo
			}
			fmt.Fprintf(stderr, "%s: 区间越界：%s 共 %d 行，区间点到了第 %d 行 ⇒ 退码 2\n", progName, rel, len(lines), hit)
		} else {
			fmt.Fprintf(stderr, "%s: 行号越界：%s 共 %d 行，点了第 %d 行 ⇒ 退码 2\n", progName, rel, len(lines), lineNo)
		}
		fmt.Fprintf(stderr, "下一步：先 `zerg code find <正则>` 拿到真行号\n")
		return nil, "", exitUsage
	}
	lo, hi := lineNo-ctx, lineNo+ctx
	if isRange {
		hi = endNo + ctx
	}
	if lo < 1 {
		lo = 1
	}
	if hi > len(lines) {
		hi = len(lines)
	}
	rows := make([]map[string]string, 0, hi-lo+1)
	for i := lo; i <= hi; i++ {
		mark := "no"
		if isRange {
			if i >= lineNo && i <= endNo {
				mark = "yes"
			}
		} else if i == lineNo {
			mark = "yes"
		}
		rows = append(rows, map[string]string{
			"path":   nrel,
			"line":   strconv.Itoa(i),
			"text":   codeTextCell(inv, lines[i-1]),
			"target": mark,
			// ★ 四字段（本枚 · 与整件读的窗口面**同形**）：`<件:行>` 这一档 offset/limit 就是
			// 吐出来的那段（含 `--ctx` 外扩），`truncated` 恒 false（点得到 = 没裁）。
			"offset":      strconv.Itoa(lo),
			"limit":       strconv.Itoa(hi - lo + 1),
			"total_lines": strconv.Itoa(len(lines)),
			"truncated":   "false",
		})
	}
	var header string
	if isRange {
		header = fmt.Sprintf("%s: %s 第 %d-%d 行（共 %d 行 · 窗口 ±%d）\n", progName, nrel, lineNo, endNo, len(lines), ctx)
	} else {
		header = fmt.Sprintf("%s: %s 第 %d 行（共 %d 行 · 窗口 ±%d）\n", progName, nrel, lineNo, len(lines), ctx)
	}
	return rows, header, exitOK
}

// cmdCodeShowBatch —— `zerg code show --batch <件:行,…>`（缺口 `GAP-20260927-233` · 2026-10-04）：
// 一发取**多处** `件:行`（逗号分隔，每一项走与单目标路**同一份**口径 `codeShowResolveOne`）——
// 批量取证过去只能靠手搓多次 `sed`/`read_file`（见缺口症状：守卫把多行取件拦成单件正门）。
//
// 口径（照本命令既有的退码族，不自造）：
//
//	· 与**位置参数**二选一（同时给 ⇒ 退码 2）—— 两条路各有一条正门；
//	· 清单里的**空项**（连续逗号 / 收尾逗号）**不许静默跳过** ⇒ 退码 2 并逐字点名；
//	· 任一项目失败 ⇒ **整发不给结论**（返回那一项的退码：`1` 件不在 · `2` 用法错 · `8` 读不动）——
//	  不「部分成功假装成功」（与单目标档同一退码族）；
//	· 输出**带 `path` 列**（多件必须能分辨是哪个件）+ `line/text/target`；`--json <字段>` 照旧投影。
func cmdCodeShowBatch(inv *invocation, stdout, stderr io.Writer, sc codeShowScope, ctx int) int {
	raw := strings.TrimSpace(inv.flagVal("--batch"))
	if raw == "" {
		inv.setErr("usage", "bad_batch", "--batch 的值是空")
		fmt.Fprintf(stderr, "%s: `--batch` 要给一个逗号分隔的 <件:行> 清单（例：zerg code show --batch a.go:1,b.go:2）⇒ 退码 2\n", progName)
		return exitUsage
	}
	if len(inv.args) > 0 && strings.TrimSpace(inv.args[0]) != "" {
		inv.setErr("usage", "batch_with_target", "--batch 与位置参数不许同时给")
		fmt.Fprintf(stderr, "%s: `--batch` 与位置参数 <件:行> 不许同时给（二选一）⇒ 退码 2\n", progName)
		return exitUsage
	}
	items := strings.Split(raw, ",")
	for _, it := range items {
		if strings.TrimSpace(it) == "" {
			inv.setErr("usage", "bad_batch", "清单里有空项")
			fmt.Fprintf(stderr, "%s: `--batch` 清单里有空项（连续逗号 / 收尾逗号）⇒ 退码 2：%q\n", progName, raw)
			return exitUsage
		}
	}
	var all []map[string]string
	var headers []string
	for _, it := range items {
		one := strings.TrimSpace(it)
		rows, header, rc := codeShowResolveOne(inv, stderr, sc, one, ctx, inv.hasFlag("--ctx"))
		if rc != exitOK {
			fmt.Fprintf(stderr, "%s: `--batch` 里这一项失败（%s）⇒ 整发不给结论（退码 %d）\n", progName, one, rc)
			return rc
		}
		all = append(all, rows...)
		headers = append(headers, header)
	}
	for _, h := range headers {
		fmt.Fprint(stderr, h)
	}
	return listCmd(inv, stdout, stderr, []string{"path", "line", "text", "target"}, all)
}

// codeShowDefaultCtx —— `code show` 默认窗口半径（±25 行）。
//
// 为什么是 25 而不是 3（2026-11-07 实测）：默认 ±3 时，卵/对话读一个函数要来回爬十余次
// （每轮只拿 7 行，一轮 ~15 秒），实测 57 轮 / 184 次工具调用仍没读完、更没写出。
// 「读代码」的正确粒度是**一次给够上下文**，让模型不需要来回爬——这是构造上的防呆，
// 不靠提示词要求它「别一行行读」（试过，两轮都没克制住）。看单行仍可用 `--ctx 0`。
const codeShowDefaultCtx = 25

// codeShowFileRowCap —— `code show <件>`（整件读）一页最多多少行（缺口 `GAP-20261001-59` · 本枚）。
// 照 Hermes 侧 `read_file` 的 2000 行口径；超限**截断并自报**（不静默、不当全集）。
const codeShowFileRowCap = 2000

// codeShowCellWidth —— 一行文本格的**字**上限（`codeTextCell` 不给 `--full` 时截到它 · 缺口 `GAP-20260927-09`）。
// 单一真源：截断处（`codeTextCell`）与「裁了几行」（`codeShowClippedLines`）读同一枚 ⇒ 判据不会各说各话。
const codeShowCellWidth = 200

// codeShowHintLines —— 经验值（GAP-20261210-26）：超过它，整件读一次就吃掉半轮上下文。
// 命中时 `code show` 额外在 stderr 给一句「定位优先用 code context」——提示词纪律靠不住，让程序说。
const codeShowHintLines = 400

// codeTextCell —— `code find` / `code show` 的行文本格（缺口 `GAP-20260927-09` · 2026-09-27）。
//
// 病根（父代理现场实测）：`zerg code show gateway/fleet.yaml:115` 出到 `…mmproj: "/Users/<user>/zerg-models/O…`
// 就断了，而**这一格同时喂人面与机器面**（`listCmd` 同一份 rows）⇒ 长行尾巴在**两面上一起消失** ✗，
// 取证时只能退回手搓 `read_file` ✗ —— 「能走 CLI 就走」在长行上正好走不通。
//
// 口径：默认仍截断 200 字（人面好看的既有行为**不动** · `--full` 才不截断）；不截断是**显式**档，
// 不把默认面加长（既有面的字节数一个不动 · 契约矩阵的既有格逐字保留）。
func codeTextCell(inv *invocation, ln string) string {
	s := strings.TrimRight(ln, "\r")
	if inv.full {
		return s
	}
	return truncateDisplay(s, codeShowCellWidth)
}

// codeShowClippedLines —— 本页里**行尾被裁**的行号（1 起 · 与 `codeTextCell` 同一判据、同一常量）。
//
// 为什么要有它（edge-node 蛋实测 2026-11-06）：`zerg code show README.md` 整件读，抬头写「整件读（共 101 行）」，
// 可其中 4 行被 200 字上限**静默**换成 `…`（`go test ./core/cm…` 断在半句）⇒ 调用方把残片当全件。
// 行数没少、字少了 —— 这一档截断只有按字判才看得见。
func codeShowClippedLines(shown []string, start int) []int {
	var out []int
	for i, ln := range shown {
		if len([]rune(strings.TrimRight(ln, "\r"))) > codeShowCellWidth {
			out = append(out, start+i)
		}
	}
	return out
}

// codeFindCtxN —— 读 `--after` / `--before` 的**非负整数**上下文半径（缺口 `GAP-20260927-250` · 本枚）。
//
// 给过旗标但值为空 / 非非负整数 ⇒ 返回非空错误串（调用方退 2）；没给 ⇒ `(0, "")`。
// 与同族 `--limit`/`--ctx` 同一条口径：判在扫之前 ⇒ 零副作用；坏值逐字点名。
func codeFindCtxN(inv *invocation, name string) (int, string) {
	if !inv.hasFlag(name) {
		return 0, ""
	}
	v := strings.TrimSpace(inv.flagVal(name))
	if v == "" {
		return 0, name + " 要给非负整数（值空）"
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, name + " 要给非负整数（得到 " + strconv.Quote(v) + "）"
	}
	return n, ""
}

// codeLineKind —— 「代码 / 注释」分流面（缺口 `GAP-20260927-251` · 本枚）。
//
// 口径：**按行**判（本命令的命中是「行」级）—— 去掉行首空白后，若以常见注释起始符开头 ⇒ `comment`，
// 否则 `code`。覆盖 Go/C/C++/Rust/JS（`//`·`/*`·`*`·`*/`）· Python/shell/yaml（`#`）· HTML（`<!--`）·
// SQL/Lua/Haskell（`--`）· ini/lisp（`;`）· 纯文本分隔（`---`/`"""` 归 code，不猜块注释边界）。
// 已知边界（如实写）：**行内注释**（`x := 1 // …`）与跨行块注释的中间行判不出 ⇒ 这一格是**行级近似**，
// 不是词法分析；机器面拿它当「大概在代码还是注释」的第一刀，精确判定仍归人眼/编辑器。
func codeLineKind(ln string) string {
	t := strings.TrimSpace(ln)
	if t == "" {
		return "code"
	}
	for _, p := range []string{"//", "#", "/*", "*/", "*", "<!--", "--", ";"} {
		if strings.HasPrefix(t, p) {
			return "comment"
		}
	}
	return "code"
}

// codeFindRow —— `code find` 一行条目（缺口 `GAP-20260927-250/251` · 本枚）。
//
// `path`/`line`/`text` 与改前同形；另落 `kind`（代码/注释分流面 · 恒有）与 `match`（上下文档里
// `yes`=命中行 · `no`=邻域行 · **默认档不落此键**）。`listCmd` 只投影点名的格 ⇒ 不给这些格时
// 输出**逐字节不变**（含人面表格：人面按 `display` 投影）。
func (inv *invocation) codeFindRow(rel string, lineNo int, ln, match string) map[string]string {
	m := map[string]string{
		"path": rel,
		"line": strconv.Itoa(lineNo),
		"text": codeTextCell(inv, ln),
		"kind": codeLineKind(ln),
	}
	if match != "" {
		m["match"] = match
	}
	return m
}

// truncateDisplay 只为人面好看：超长行截断（**不改机器面已列出的原文之外的东西**）。
func truncateDisplay(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// foreignFlag —— 判「解析器收下来了、但本命令**不消费**」的旗标（一枚都没有 ⇒ 空串）。
// 缺口 `GAP-20260927-16`（未知/无用旗标被静默吞 · 同一个命令上两套命运）。
//
// 为什么要有它：同一个命令上过去并存**两套命运** —— 不在名表里的（例 `code find --max 5`）由
// dispatch 那条「未知旗标 2」**点名拒**；而在名表里（或全局布尔里）、却**不归本命令用**的
// （例 `code find --all`、`find --glob`）被**静默吞** ⇒ rc=0 且毫无可观察效果。于是「给了旗标」
// 与「没给旗标」被并成**同一个形状** —— 正是本仓判为 P0 的那一类病（用户以为收窄了，拿到的却是
// 未收窄的全集）。
//
// 口径：形状**照抄** dispatch 那条既有拒法（`未知旗标 %q` + `See '…--help'。` + 退码 2），
// 不新造退码、不新造词。判定面**只在本族自己的实现件里**（`inv.kv` 的取值旗标 + `--all`/`--full`
// 两枚全局布尔），**不碰解析器** —— `main.go` 明文：解析器不许给两条命令各开一个分叉。
func foreignFlag(inv *invocation, own ...string) string {
	ok := make(map[string]bool, len(own))
	for _, n := range own {
		ok[n] = true
	}
	names := make([]string, 0, len(inv.kv))
	for n := range inv.kv {
		if !ok[n] {
			names = append(names, n)
		}
	}
	if len(names) > 0 {
		sort.Strings(names) // 判词确定性：map 的乱序不许决定报哪一枚
		return names[0]
	}
	if inv.all && !ok["--all"] {
		return "--all"
	}
	if inv.full && !ok["--full"] {
		return "--full"
	}
	return ""
}

// -------- 「面」的机器格与两面断言（缺口 `GAP-20260929-29` + `GAP-20260927-55`）----------------

// codeFaceWorktree / codeFaceIndex —— 同仓两把「词在哪儿」的正门各自读的**面**（缺口 `GAP-20260929-29`）。
//
//	· 工作树面（`codeFaceWorktree`）：**tracked + 未跟踪**件的**工作树内容**（非快照），
//	  目录闸取 `codeScanSkipDirs` ∪ 点项规则、件级闸取 `codeScanSkipFile`、排 `>2MB` 与非 UTF-8。
//	  本命令 `code find` 与 `codeWorktreeFaceHits` 走这一面。
//	· 索引面（`codeFaceIndex`）：只有 **tracked** 件的**工作树内容**（`git grep` 的实义 ——
//	  不是 `--cached` 快照），未跟踪件不在面内。`impact` 的 ④a 走这一面。
//
// 「面」必须是**显式读数**：同一件、同一个词，两面的答案可以不同 ⇒ 零命中 ≠ 「没有」。二者与
// `codeScanSkipDirs` 同处一件，`GAP-20260927-55` 的 ⑤c『两处共用同一枚排除表、禁抄一份』由此落地。
const (
	codeFaceWorktree = "工作树(tracked+未跟踪)"
	codeFaceIndex    = "索引(tracked)"
)

// codeWorktreeFaceHits —— **工作树面**取「一个词」在仓内的命中行数（缺口 `GAP-20260927-55` 的 ④a 改法用）。
//
// 为什么它在本件里：统一口径要求『两处必须共用同一枚排除表、禁抄一份』⇒ 排除表 `codeScanSkipDirs` 与
// 件级闸 `codeScanSkipFile` 只有**一处**真源（就是本件）；`impact` ④a 要换到工作树面就调这一枚，
// **不再第二次实现**（也就不会漂出第二套口径）。
//
// 口径与 `cmdCodeFind` 的 walk **逐条同一**（目录闸 ∪ 件级闸 ∪ `>2MB` ∪ 非 UTF-8），只数**行命中数**、
// 不建行清单 ⇒ 不碰 `cmdCodeFind` 的任何既有行为（本函数纯增）。
func codeWorktreeFaceHits(root, word string) (int, error) {
	re, err := regexp.Compile(regexpQuote(word))
	if err != nil {
		return 0, err
	}
	hits := 0
	walkErr := filepath.Walk(root, func(p string, info os.FileInfo, werr error) error {
		if werr != nil {
			return nil // 只读面：读不动的子树跳过（与 `cmdCodeFind` 同一条判法）
		}
		if info.IsDir() {
			dotDir := strings.HasPrefix(info.Name(), ".") && !codeScanKeepDots[info.Name()]
			if codeScanSkipDirs[info.Name()] || dotDir {
				return filepath.SkipDir
			}
			return nil
		}
		if codeScanSkipFile(root, p) {
			return nil
		}
		if info.Size() > codeFindMaxFileBytes {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil || !utf8.Valid(b) {
			return nil
		}
		for _, ln := range strings.Split(string(b), "\n") {
			if re.MatchString(ln) {
				hits++
			}
		}
		return nil
	})
	if walkErr != nil {
		return 0, walkErr
	}
	return hits, nil
}

// codeFaceMismatchNote —— 「两面不一致必须点名」的断言（缺口 `GAP-20260927-55` 的第二半）。
//
// 判据：同一个词在**工作树面**与**索引面**的答案不一致时，必须**点名**说出「差因是面」，
// 而不是把一个 0 当「没有」。两面一致 ⇒ 回空串（不点名 ⇒ 调用方不产生任何输出）。
func codeFaceMismatchNote(word string, worktreeHits, indexHits int) string {
	if worktreeHits == indexHits {
		return ""
	}
	return fmt.Sprintf(
		"⚠ 两面不一致：词 %q 在**工作树面**(%d 条)与**索引面**(%d 条)答案不同 —— 差因是「面」，不是「有没有」；未跟踪件只在工作树面（%s）内 ⇒ 判影响请用 `zerg code find`",
		word, worktreeHits, indexHits, codeFaceWorktree)
}

// -------- E 族 R5 四枚新面（缺口 GAP-20260927-235/236/237 · GAP-20260928-30）----------------
//
// 本节把「码面」的**只读诊断/复算**四档落进实现件。★ 四枚只用**位置参数**与**已在册的全局
// 旗标**（`--path`/`--glob`/`--limit`/`--json`/`--full`），**不新开解析分叉、不动 main.go 的
// 名字表**；命令树登记（main.go 那张 `commands = []*command{…}` 表）由父代理**串行**落
// —— 本件只落实现件（登记片段见回执）。行为面须重编后可见。

// cmdCodeCallers —— `zerg code callers <函数名>`（缺口 `GAP-20260927-237` · P1 · 只读）。
//
// 病（缺口逐字）：包装函数到**全部调用点**的反查只能靠全仓搜加人工。
// 面：`path/line/role/text`，`role` ∈ {`call`（调用点）,`def`（定义行）}。
// 退码：`0` 有命中 · `1` 零命中（**不是错，是「没有」**）· `2` 用法错（缺名 / 出仓 / 坏 glob/limit）· `8` 仓根/面读不到。
//
// 旗标名 `--func`（缺口逐字点名）：与位置参数**两收**（给了 --func 优先）；`--func` 若要真能被
// 解析还须在 main.go 名字表登记（未登记时用位置参数形态即可 —— 与命令树一并落）。
func cmdCodeCallers(inv *invocation, stdout, stderr io.Writer) int {
	name := strings.TrimSpace(inv.flagVal("--func"))
	if name == "" && len(inv.args) > 0 {
		name = strings.TrimSpace(inv.args[0])
	}
	if name == "" {
		inv.setErr("usage", "missing_func", "缺函数名")
		fmt.Fprintf(stderr, "%s: `code callers` 要给函数名（例：%s code callers requireFields 或 %s code callers --func requireFields）⇒ 退码 2\n", progName, progName, progName)
		fmt.Fprintf(stderr, "用法：%s code callers <函数名> [--path <目录或单件>] [--glob <模式>] [--limit <N>] [--json <字段>]\n", progName)
		return exitUsage
	}
	if bad := foreignFlag(inv, "--func", "--path", "--glob", "--limit", "--full", "--timeout"); bad != "" {
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}
	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 查不了调用点（不给结论 · 退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	base := root
	if sub := strings.TrimSpace(inv.flagVal("--path")); sub != "" {
		if filepath.IsAbs(sub) {
			base = filepath.Clean(filepath.FromSlash(sub))
		} else {
			base = filepath.Join(root, filepath.FromSlash(sub))
			if !pathWithinDir(root, base) {
				inv.setErr("usage", "path_outside_repo", "--path 出仓")
				fmt.Fprintf(stderr, "%s: --path 出仓了（%s 不在 %s 下）⇒ 退码 2\n", progName, sub, root)
				return exitUsage
			}
		}
		if st, serr := os.Stat(base); serr != nil || (!st.IsDir() && !st.Mode().IsRegular()) {
			inv.setErr("usage", "path_not_dir", "--path 既不是件也不是目录")
			fmt.Fprintf(stderr, "%s: --path 指的既不是件也不是目录：%s ⇒ 退码 2\n", progName, sub)
			return exitUsage
		}
	}
	glob := strings.TrimSpace(inv.flagVal("--glob"))
	if glob != "" {
		if _, gerr := filepath.Match(glob, ""); gerr != nil {
			inv.setErr("usage", "bad_glob", "--glob 模式非法")
			fmt.Fprintf(stderr, "%s: --glob 模式非法（模式 %q）：%v ⇒ 退码 2\n", progName, glob, gerr)
			return exitUsage
		}
	}
	rowCap := codeFindRowCap
	if lim := strings.TrimSpace(inv.flagVal("--limit")); lim != "" {
		n, lerr := strconv.Atoi(lim)
		if lerr != nil || n <= 0 {
			inv.setErr("usage", "bad_limit", "--limit 非法")
			fmt.Fprintf(stderr, "%s: --limit 必须是正整数（得到 %q）⇒ 退码 2\n", progName, lim)
			return exitUsage
		}
		rowCap = n
	}
	// ★★ 2026-11-29（GAP-20261129-11）：**改走语法树**，不再用正则逐行猜。
	//
	// 旧实现是两条正则（`^\s*func (recv)? <名>(` 判定义、`\b<名>\s*\(` 判调用），
	// 于是三种东西全被算成「调用」：
	//	· 真调用        `m.CurrentModel()`          ⇒ 该算 ✓
	//	· 接口方法声明  `\tCurrentModel() string`    ⇒ 被算 ✗（`\b名(` 命中，又不是 func 开头）
	//	· 注释提及      `// …CurrentModel()…`       ⇒ 被算 ✗（同上）
	//  ⇒ 现在：Go 件走语法树（def/call）；非 Go 件只报 `mention`（不算调用点）。
	// 实测 `CurrentModel` 报 10 条，真调用只有 5 条 —— 一半是噪音，而「改签名前要拿全
	// 调用点」这件事上，噪音会让模型以为改完了、漏掉真调用就编译不过。
	//
	// 新判据（语法树天然正确）：
	//	role=def  ⇐ `*ast.FuncDecl` 且 `Name.Name == name`（method 的 Name 同名，覆盖 `func (m *T) X()`）
	//	role=call ⇐ `*ast.CallExpr` 且 `Fun` 是 `*ast.SelectorExpr`（`m.X()`）或 `*ast.Ident`（裸 `X()`）
	//	自动排除  ⇐ 注释（不进 AST 节点）、接口方法声明（`InterfaceType.Methods` 里的 Field，不是 CallExpr）
	//
	// 非 .go 件仍走文本扫（保守：别因为不是 Go 就整类丢掉）。
	defRe := regexp.MustCompile(`^\s*func\s*(\([^)]*\)\s*)?` + regexp.QuoteMeta(name) + `\s*\(`)
	callRe := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\s*\(`)
	rows := []map[string]string{}
	hits, scanned, skippedBig := 0, 0, 0
	walkErr := filepath.Walk(base, func(p string, info os.FileInfo, werr error) error {
		if werr != nil {
			return nil // 只读面：读不动的子树跳过（与 `cmdCodeFind` 同判）
		}
		if info.IsDir() {
			dotDir := strings.HasPrefix(info.Name(), ".") && !codeScanKeepDots[info.Name()]
			if codeScanSkipDirs[info.Name()] || dotDir {
				return filepath.SkipDir
			}
			return nil
		}
		if codeScanSkipFile(root, p) {
			return nil
		}
		if glob != "" {
			if ok, _ := filepath.Match(glob, filepath.Base(p)); !ok {
				return nil
			}
		}
		if info.Size() > codeFindMaxFileBytes {
			skippedBig++
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil || !utf8.Valid(b) {
			return nil
		}
		scanned++
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			rel = p
		}
		rel = filepath.ToSlash(rel)
		lines := strings.Split(string(b), "\n")
		addRow := func(lineNo int, role string) {
			hits++
			if len(rows) >= rowCap {
				return
			}
			txt := ""
			if lineNo-1 >= 0 && lineNo-1 < len(lines) {
				txt = codeTextCell(inv, lines[lineNo-1])
			}
			rows = append(rows, map[string]string{
				"path": rel,
				"line": strconv.Itoa(lineNo),
				"role": role,
				"text": txt,
			})
		}

		if !strings.HasSuffix(p, ".go") {
			// ★ 2026-11-29（Mr2109 定）：非 Go 件**不做调用点判定**，只报「提及」。
			//
			// 理由：`code callers` 问的是「这个 **Go 函数**被谁调了」。Rust/Python 里
			// 出现同名只可能是注释、字符串、或者另一个语言的同名函数 —— 都不是这个 Go 函数的调用。
			// 把它算成 `call` 会让调用点列表带噪音（实测 `ui/src/app.rs:1607` 一行注释被算成调用）。
			//
			// 但**也不能静默丢掉**（Mr2109：「涉及到 调用非 Go 报告就行」）⇒ 用 `role=mention`
			// 单独列出，读的人一眼能分清「真调用」与「别处提到这个名字」。
			for i, ln := range lines {
				if !callRe.MatchString(ln) {
					continue
				}
				addRow(i+1, "mention")
			}
			return nil
		}

		// Go 件：语法树判定（真调用 / 真定义，注释与声明天然不算）。
		fset := token.NewFileSet()
		af, perr := parser.ParseFile(fset, p, b, parser.ParseComments)
		if perr != nil {
			// 解析失败不静默丢：退回文本判据并记一行（否则「语法树化」会把坏件变成假阴性）。
			for i, ln := range lines {
				if !callRe.MatchString(ln) {
					continue
				}
				role := "call"
				if defRe.MatchString(ln) {
					role = "def"
				}
				addRow(i+1, role)
			}
			return nil
		}
		ast.Inspect(af, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.FuncDecl:
				if node.Name != nil && node.Name.Name == name {
					addRow(fset.Position(node.Name.Pos()).Line, "def")
				}
			case *ast.CallExpr:
				if codeCallFunIs(node.Fun, name) {
					addRow(fset.Position(node.Pos()).Line, "call")
				}
			}
			return true
		})
		return nil
	})
	if walkErr != nil {
		inv.setErr("blocked", "walk_failed", "扫不动")
		fmt.Fprintf(stderr, "%s: 扫不动（%v）⇒ 不给结论（退码 8）\n", progName, walkErr)
		fmt.Fprintf(stderr, "下一步：缩小范围重跑 zerg code find <正则> --path <子目录>\n")
		return exitBlocked
	}
	fmt.Fprintf(stderr, "%s: 扫了 %d 件 · 命中 %d 条", progName, scanned, hits)
	if hits > len(rows) {
		fmt.Fprintf(stderr, "（本页只列前 %d 条 —— 收窄：--path / --glob / --limit）", len(rows))
	}
	if skippedBig > 0 {
		fmt.Fprintf(stderr, " · 跳过 >%dMB 的件 %d 个", codeFindMaxFileBytes>>20, skippedBig)
	}
	fmt.Fprintln(stderr)
	if hits == 0 {
		inv.setErr("failed", "no_match", "没有调用点")
		fmt.Fprintf(stderr, "%s: 没找到 %q 的调用点 —— 这不是错，是「没有」（退码 1）\n", progName, name)
		return exitFail
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i]["path"] != rows[j]["path"] {
			return rows[i]["path"] < rows[j]["path"]
		}
		return atoiSafe(rows[i]["line"]) < atoiSafe(rows[j]["line"])
	})
	return listCmd(inv, stdout, stderr, []string{"path", "line", "role", "text"}, rows)
}

// codeDenomRecountParse —— 读一份「件清单」：一行一件（去空白；空行与 `#` 开头忽略）。
func codeDenomRecountParse(p string) ([]string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, ln := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// cmdCodeDenomRecount —— `zerg code denom-recount <左件> <右件>`（缺口 `GAP-20260927-236` · P1 · 只读）。
//
// 病（缺口逐字）：文件计数出现 873/874 差 1 时，无正门能**定点名**那 1 件。
// 面：两份件清单（一行一件）的**对称差** —— `path/side`，`side` ∈ {`只在左`,`只在右`}。
// 退码：`0` 两清单**同集**（差 0）· `1` 有差（已定点名差的件）· `2` 用法错 · `8` 清单读不到。
func cmdCodeDenomRecount(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) < 2 || strings.TrimSpace(inv.args[0]) == "" || strings.TrimSpace(inv.args[1]) == "" {
		inv.setErr("usage", "missing_lists", "缺两份件清单")
		fmt.Fprintf(stderr, "%s: `code denom-recount` 要给两份件清单（一行一件）：%s code denom-recount <左件> <右件> ⇒ 退码 2\n", progName, progName)
		return exitUsage
	}
	if bad := foreignFlag(inv, "--timeout"); bad != "" {
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}
	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	resolve := func(rel string) (string, bool) {
		clean := filepath.Clean(filepath.FromSlash(rel))
		if filepath.IsAbs(clean) {
			return clean, true // 显式绝对路径 = 另一根（例：仓外台账）
		}
		abs := filepath.Join(root, clean)
		return abs, pathWithinDir(root, abs)
	}
	la, ok := resolve(strings.TrimSpace(inv.args[0]))
	if !ok {
		inv.setErr("usage", "path_outside_repo", "左清单出仓")
		fmt.Fprintf(stderr, "%s: 左清单出仓了（%s）⇒ 退码 2\n", progName, inv.args[0])
		return exitUsage
	}
	ra, ok := resolve(strings.TrimSpace(inv.args[1]))
	if !ok {
		inv.setErr("usage", "path_outside_repo", "右清单出仓")
		fmt.Fprintf(stderr, "%s: 右清单出仓了（%s）⇒ 退码 2\n", progName, inv.args[1])
		return exitUsage
	}
	lLines, lerr := codeDenomRecountParse(la)
	if lerr != nil {
		inv.setErr("blocked", "list_unreadable", "左清单读不到")
		fmt.Fprintf(stderr, "%s: 左清单读不到（%v）⇒ 不给结论（退码 8）\n", progName, lerr)
		fmt.Fprintf(stderr, "下一步：zerg code denom-recount <左件> <右件>\n")
		return exitBlocked
	}
	rLines, rerr := codeDenomRecountParse(ra)
	if rerr != nil {
		inv.setErr("blocked", "list_unreadable", "右清单读不到")
		fmt.Fprintf(stderr, "%s: 右清单读不到（%v）⇒ 不给结论（退码 8）\n", progName, rerr)
		fmt.Fprintf(stderr, "下一步：zerg code denom-recount <左件> <右件>\n")
		return exitBlocked
	}
	ls := map[string]bool{}
	for _, x := range lLines {
		ls[x] = true
	}
	rs := map[string]bool{}
	for _, x := range rLines {
		rs[x] = true
	}
	onlyL, onlyR := []string{}, []string{}
	for x := range ls {
		if !rs[x] {
			onlyL = append(onlyL, x)
		}
	}
	for x := range rs {
		if !ls[x] {
			onlyR = append(onlyR, x)
		}
	}
	sort.Strings(onlyL)
	sort.Strings(onlyR)
	fmt.Fprintf(stderr, "%s: 左 %d 件 · 右 %d 件 · 只在左 %d · 只在右 %d\n", progName, len(lLines), len(rLines), len(onlyL), len(onlyR))
	equal := len(onlyL) == 0 && len(onlyR) == 0
	if equal {
		fmt.Fprintf(stderr, "%s: 两清单**同集**（差 0）—— 复算一致（退码 0）\n", progName)
	}
	rows := []map[string]string{}
	for _, x := range onlyL {
		rows = append(rows, map[string]string{"path": x, "side": "只在左"})
	}
	for _, x := range onlyR {
		rows = append(rows, map[string]string{"path": x, "side": "只在右"})
	}
	// ★ 2026-10-05（缺口 `GAP-20261005-63`）：equal 支**也走同一 `listCmd`**（`rows` 空集）——
	//   改前 equal 支在 `listCmd` 之前 `return exitOK` ⇒ `--json` 整支被吞（不校字段名、不出包封、
	//   stdout 0 字节，`--json bogus` 亦静默 rc=0），与「有差」支两套口径。现两支同源：字段名照
	//   `emitSelected` 登记面核（未知字段 ⇒ rc=2）· 合法字段 ⇒ 出包封（equal 支 `items:[]`）。
	rc := listCmd(inv, stdout, stderr, []string{"path", "side"}, rows)
	if rc == exitOK && !equal {
		rc = exitFail // 有差 ⇒ 1（形如 `diff`：相等才 0）
	}
	return rc
}

// codeGitRun —— 跑一次 git（`-C <root>` + args），返回逐行 stdout（去尾空行）。
func codeGitRun(root string, args []string) ([]string, error) {
	full := append([]string{"-C", root}, args...)
	cmd := exec.Command("git", full...)
	var out strings.Builder
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	s := strings.TrimRight(out.String(), "\n")
	if s == "" {
		return []string{}, nil
	}
	return strings.Split(s, "\n"), nil
}

// cmdCodeGitTwoWay —— `zerg code git-two-way <全局选项> -- <git 参数…>`（缺口 `GAP-20260927-235` · P1 · 只读）。
//
// 病（缺口逐字）：无正门做「同一 git 命令带或不带某全局选项两版对比」的诊断复算（现有 `code find`
// 是词法面复算、非此诊断）⇒ 每次都要手搓脚本直调 git。
//
// 口径：第一位置参数 = **全局选项**（`k=v` 走 `git -c k=v …`；以 `-` 开头的开关原样前置）；
// 其余 = **git 参数**（含 git 自身的旗标时，写在 `--` 之后以防被本仓解析器当 zerg 旗标）。
// 面：两跑（无选项 / 带选项）的**差行**：`side/text`，`side` ∈ {`只在无选项`,`只在带选项`}。
// 退码：`0` 两跑一致 · `1` 有差 · `2` 用法错（缺选项/缺 git 参数）· `8` git 不可用 / 仓根读不到。
func cmdCodeGitTwoWay(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) < 2 {
		inv.setErr("usage", "missing_git_args", "缺全局选项或 git 参数")
		fmt.Fprintf(stderr, "%s: `code git-two-way` 要给「全局选项」+「git 参数」（后者建议写在 `--` 之后）⇒ 退码 2\n", progName)
		fmt.Fprintf(stderr, "用法：%s code git-two-way <k=v 或 -开关> -- <git 参数…>（例：%s code git-two-way core.quotePath=false -- ls-files)\n", progName, progName)
		return exitUsage
	}
	if bad := foreignFlag(inv, "--timeout"); bad != "" {
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}
	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 不给结论（退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	opt := strings.TrimSpace(inv.args[0])
	gitArgs := inv.args[1:]
	withArgs := []string{}
	if strings.HasPrefix(opt, "-") {
		withArgs = append(withArgs, opt)
	} else {
		withArgs = append(withArgs, "-c", opt)
	}
	withArgs = append(withArgs, gitArgs...)
	plain, perr := codeGitRun(root, gitArgs)
	if perr != nil {
		inv.setErr("blocked", "git_unavailable", "git 跑不动")
		fmt.Fprintf(stderr, "%s: git 跑不动（%v）⇒ 不给结论（退码 8）\n", progName, perr)
		fmt.Fprintf(stderr, "下一步：zerg repo status（先看 git 面）\n")
		return exitBlocked
	}
	with, werr := codeGitRun(root, withArgs)
	if werr != nil {
		inv.setErr("blocked", "git_unavailable", "git 跑不动")
		fmt.Fprintf(stderr, "%s: 带选项(%s)那一跑跑不动（%v）⇒ 不给结论（退码 8）\n", progName, opt, werr)
		fmt.Fprintf(stderr, "下一步：zerg code find <正则>（先拿到真件与行号）\n")
		return exitBlocked
	}
	pset, wset := map[string]bool{}, map[string]bool{}
	for _, l := range plain {
		pset[l] = true
	}
	for _, l := range with {
		wset[l] = true
	}
	onlyP, onlyW := []string{}, []string{}
	for _, l := range plain {
		if !wset[l] {
			onlyP = append(onlyP, l)
		}
	}
	for _, l := range with {
		if !pset[l] {
			onlyW = append(onlyW, l)
		}
	}
	fmt.Fprintf(stderr, "%s: 无选项 %d 行 · 带选项(%s) %d 行 · 只在无选项 %d · 只在带选项 %d\n", progName, len(plain), opt, len(with), len(onlyP), len(onlyW))
	equal := len(onlyP) == 0 && len(onlyW) == 0
	if equal {
		fmt.Fprintf(stderr, "%s: 两跑**一致** —— 该选项对这一跑无差（退码 0）\n", progName)
	}
	rows := []map[string]string{}
	for _, l := range onlyP {
		rows = append(rows, map[string]string{"side": "只在无选项", "text": truncateDisplay(l, 200)})
	}
	for _, l := range onlyW {
		rows = append(rows, map[string]string{"side": "只在带选项", "text": truncateDisplay(l, 200)})
	}
	// ★ 2026-10-05（缺口 `GAP-20261005-63`）：同 `cmdCodeDenomRecount` —— equal 支也走同一 `listCmd`，
	//   `--json` 不因「两跑一致」被整支吞（校字段名 + 出包封，equal 支 `items:[]`）。
	rc := listCmd(inv, stdout, stderr, []string{"side", "text"}, rows)
	if rc == exitOK && !equal {
		rc = exitFail
	}
	return rc
}

// codeReadingHint —— 一条「注释读数 → 真源取法」提示（缺口 `GAP-20260928-30`）。
type codeReadingHint struct {
	Keyword string // 读数所在行的关键词（用于把读数与真源取法配上）
	Source  string // 该读数的真源取法（怎么现读复算）
}

// codeReadingNumberRe —— 注释里「读数」的形态：一个**独立**整数（前后不被字母/数字/`./:/_#§-`
// 邻接）⇒ 排掉日期 `2026-09-29`、版本 `v1.2`、行参 `:53`、`§十一`、`#2`、`0x1f` 一类假阳骨架。
var codeReadingNumberRe = regexp.MustCompile(`(?:^|[^0-9A-Za-z._:/#§-])([0-9]+)(?:[^0-9A-Za-z._:/#§-]|$)`)

// codeAuditReadingHints —— 通用「真源取法」提示表（family_h.go 那一份由 `familyHCodeReadingHints` 续）。
func codeAuditReadingHints() []codeReadingHint {
	return append([]codeReadingHint{
		{"件", "现跑 `zerg script ls --json path` 数 items（收件口径 scriptInvScan）"},
		{"处", "现跑 `zerg code find <关键词>` 数命中条数"},
		{"行", "现跑 `zerg code show <件>` 读整件行数"},
		{"门", "现跑 `zerg gate list` 数门数（真源 `scripts/gates/`）"},
		{"排除面", "现读 `family_script_inventory.go` 的 `scriptInvExcludeDirs` 键数"},
	}, familyHCodeReadingHints()...)
}

// cmdCodeAuditReadings —— `zerg code audit-readings --path <件或目录>`（缺口 `GAP-20260928-30` · P2 · 只读）。
//
// 病（缺口逐字）：「注释里的时点读数」在机器上完全不可见 —— 门看不见注释 ⇒ 静默腐；同形病已在
// `family_h.go`/`check-*.py` 等连烂 3 轮，每轮靠人肉扫描器才扫得出。
//
// ★ 口径（**只列候选 · 不下判断**）：本命令列出注释行里的**独立整数**（读数）+ 该读数的「真源取法」
// 提示（按关键词配），**绝不**判「烂了 / 没过期」—— 缺口明说「本类判据须先设计 —— 纯启发式扫描
// 会有假阳，别造恒绿/易误报的空转闸」；判断留给后续判据。
// 面：`path/line/reading/hint/text`（`reading` = 读数原文整串）。
// 退码：`0` 列完候选（含 0 条）· `1` 该面没有注释读数（**不是错，是「没有」**）· `2` 用法错（缺 --path / 坏 glob）· `8` 面读不到。
func cmdCodeAuditReadings(inv *invocation, stdout, stderr io.Writer) int {
	sub := strings.TrimSpace(inv.flagVal("--path"))
	if sub == "" {
		inv.setErr("usage", "missing_path", "缺 --path")
		fmt.Fprintf(stderr, "%s: `code audit-readings` 要给 --path <件或目录>（例：%s code audit-readings --path core/cmd/zerg/family_h.go）⇒ 退码 2\n", progName, progName)
		return exitUsage
	}
	if bad := foreignFlag(inv, "--path", "--glob", "--limit", "--full", "--timeout"); bad != "" {
		fmt.Fprintf(stderr, "%s: 未知旗标 %q\n", progName, bad)
		fmt.Fprintf(stderr, "See '%s --help'。\n", progName)
		return exitUsage
	}
	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 读不了码（不给结论 · 退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	base := root
	if filepath.IsAbs(sub) {
		base = filepath.Clean(filepath.FromSlash(sub))
	} else {
		base = filepath.Join(root, filepath.FromSlash(sub))
		if !pathWithinDir(root, base) {
			inv.setErr("usage", "path_outside_repo", "--path 出仓")
			fmt.Fprintf(stderr, "%s: --path 出仓了（%s 不在 %s 下）⇒ 退码 2\n", progName, sub, root)
			return exitUsage
		}
	}
	if st, serr := os.Stat(base); serr != nil || (!st.IsDir() && !st.Mode().IsRegular()) {
		inv.setErr("usage", "path_not_dir", "--path 既不是件也不是目录")
		fmt.Fprintf(stderr, "%s: --path 指的既不是件也不是目录：%s ⇒ 退码 2\n", progName, sub)
		return exitUsage
	}
	glob := strings.TrimSpace(inv.flagVal("--glob"))
	if glob != "" {
		if _, gerr := filepath.Match(glob, ""); gerr != nil {
			inv.setErr("usage", "bad_glob", "--glob 模式非法")
			fmt.Fprintf(stderr, "%s: --glob 模式非法（模式 %q）：%v ⇒ 退码 2\n", progName, glob, gerr)
			return exitUsage
		}
	}
	rowCap := codeFindRowCap
	if lim := strings.TrimSpace(inv.flagVal("--limit")); lim != "" {
		n, lerr := strconv.Atoi(lim)
		if lerr != nil || n <= 0 {
			inv.setErr("usage", "bad_limit", "--limit 非法")
			fmt.Fprintf(stderr, "%s: --limit 必须是正整数（得到 %q）⇒ 退码 2\n", progName, lim)
			return exitUsage
		}
		rowCap = n
	}
	hints := codeAuditReadingHints()
	rows := []map[string]string{}
	scanned, skippedBig, readings := 0, 0, 0
	walkErr := filepath.Walk(base, func(p string, info os.FileInfo, werr error) error {
		if werr != nil {
			return nil
		}
		if info.IsDir() {
			dotDir := strings.HasPrefix(info.Name(), ".") && !codeScanKeepDots[info.Name()]
			if codeScanSkipDirs[info.Name()] || dotDir {
				return filepath.SkipDir
			}
			return nil
		}
		if codeScanSkipFile(root, p) {
			return nil
		}
		if glob != "" {
			if ok, _ := filepath.Match(glob, filepath.Base(p)); !ok {
				return nil
			}
		}
		if info.Size() > codeFindMaxFileBytes {
			skippedBig++
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil || !utf8.Valid(b) {
			return nil
		}
		scanned++
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			rel = p
		}
		rel = filepath.ToSlash(rel)
		for i, ln := range strings.Split(string(b), "\n") {
			if codeLineKind(ln) != "comment" {
				continue
			}
			nums := codeReadingNumberRe.FindAllStringSubmatch(ln, -1)
			if len(nums) == 0 {
				continue
			}
			hint := ""
			for _, h := range hints {
				if strings.Contains(ln, h.Keyword) {
					hint = h.Keyword + " ⇒ " + h.Source
					break
				}
			}
			for _, m := range nums {
				readings++
				if len(rows) >= rowCap {
					continue
				}
				rows = append(rows, map[string]string{
					"path":    rel,
					"line":    strconv.Itoa(i + 1),
					"reading": m[1],
					"hint":    hint,
					"text":    codeTextCell(inv, ln),
				})
			}
		}
		return nil
	})
	if walkErr != nil {
		inv.setErr("blocked", "walk_failed", "扫不动")
		fmt.Fprintf(stderr, "%s: 扫不动（%v）⇒ 不给结论（退码 8）\n", progName, walkErr)
		fmt.Fprintf(stderr, "下一步：缩小范围重跑 zerg code find <正则> --path <子目录>\n")
		return exitBlocked
	}
	fmt.Fprintf(stderr, "%s: 扫了 %d 件 · 注释读数候选 %d 条", progName, scanned, readings)
	if readings > len(rows) {
		fmt.Fprintf(stderr, "（本页只列前 %d 条 —— 收窄：--path / --glob / --limit）", len(rows))
	}
	if skippedBig > 0 {
		fmt.Fprintf(stderr, " · 跳过 >%dMB 的件 %d 个", codeFindMaxFileBytes>>20, skippedBig)
	}
	fmt.Fprintln(stderr)
	fmt.Fprintf(stderr, "（只列候选 · **不下「烂了/没过期」的判断** —— 判断须先设计（缺口 GAP-20260928-30），防假阳）\n")
	if readings == 0 {
		inv.setErr("failed", "no_match", "没有注释读数")
		fmt.Fprintf(stderr, "%s: 该面没有注释读数 —— 这不是错，是「没有」（退码 1）\n", progName)
		return exitFail
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i]["path"] != rows[j]["path"] {
			return rows[i]["path"] < rows[j]["path"]
		}
		return atoiSafe(rows[i]["line"]) < atoiSafe(rows[j]["line"])
	})
	return listCmd(inv, stdout, stderr, []string{"path", "line", "reading", "hint", "text"}, rows)
}

// dev read 的闸门常量（设计稿口径：token 25000/次 · 字节 256KB · 缺省 800 行）。
const (
	devReadTokenCap = 25000
	devReadByteCap  = 256 << 10
)

// devReadDefaultLimit —— 缺省每次读多少行（行数只是提示，真正闸门是 token 与字节）。
const devReadDefaultLimit = 800

func cmdDevRead(inv *invocation, stdout, stderr io.Writer) int {
	rel := strings.TrimSpace(inv.flagVal("--path"))
	if rel == "" {
		inv.setErr("usage", "missing_path", "缺 --path")
		fmt.Fprintf(stderr, "%s: `dev read` 要给 `--path <仓内相对路径>`（例：zerg dev read --path core/cmd/zerg/main.go）⇒ 退码 2\n", progName)
		return exitUsage
	}
	// offset 解析：缺省 1；给了但空 / 非正整数 ⇒ 退 2。
	off := 1
	if inv.hasFlag("--offset") {
		v := strings.TrimSpace(inv.flagVal("--offset"))
		if v == "" {
			inv.setErr("usage", "bad_offset", "--offset 值是空")
			fmt.Fprintf(stderr, "%s: --offset 要给正整数（值空）⇒ 退码 2\n", progName)
			return exitUsage
		}
		n, aerr := strconv.Atoi(v)
		if aerr != nil || n < 1 {
			inv.setErr("usage", "bad_offset", "--offset 不是正整数")
			fmt.Fprintf(stderr, "%s: --offset 要正整数：%q ⇒ 退码 2\n", progName, v)
			return exitUsage
		}
		off = n
	}
	// limit 解析：缺省 800；给了但空 / 非正整数 ⇒ 退 2。
	limit := devReadDefaultLimit
	if inv.hasFlag("--limit") {
		v := strings.TrimSpace(inv.flagVal("--limit"))
		if v == "" {
			inv.setErr("usage", "bad_limit", "--limit 值是空")
			fmt.Fprintf(stderr, "%s: --limit 要给正整数（值空）⇒ 退码 2\n", progName)
			return exitUsage
		}
		n, aerr := strconv.Atoi(v)
		if aerr != nil || n < 1 {
			inv.setErr("usage", "bad_limit", "--limit 不是正整数")
			fmt.Fprintf(stderr, "%s: --limit 要正整数：%q ⇒ 退码 2\n", progName, v)
			return exitUsage
		}
		limit = n
	}
	// 取仓根（与 `code show` 同一口径：解析不到仓根 ⇒ 退 8）。
	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 读不了件（不给结论 · 退码 8）\n", progName)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	// 解析目标、取行、写抬头 + 截断记账 —— 一处总控，退码由它返回。
	rows, header, rc := devReadResolve(inv, stderr, root, rel, off, limit)
	if rc != exitOK {
		return rc
	}
	// 抬头印 stderr（与 `code show` 同形），正文走 listCmd。
	fmt.Fprint(stderr, header)
	return listCmd(inv, stdout, stderr, []string{"line", "text"}, rows)
}

// devReadResolve —— 按 <offset,limit> 取窗口行：校验 → 读盘 → 按 token/字节闸门截断 → 返回 (rows, header, rc)。
//
// 返回规约与 `codeShowResolveOne` 同形：`rc == exitOK` 时 `header` 是抬头、`rows` 是逐行；
// `rc != exitOK` 时已写好 stderr 与 `inv.setErr`（退码族与 `code show` 同：`1` 件不在 · `2` 用法错/出仓 · `8` 读不动/非文本）。
//
// ★ token/字节闸门：取到窗口后，若 token 超 25000 或字节超 256KB，则从尾部收缩窗口直到满足闸门，
// 并显式标记截断 + 给出下一跳配方（offset+1 行、下一跳 limit）；`inv.markTruncated()` 置 `envCut`。
func devReadResolve(inv *invocation, stderr io.Writer, root, rel string, offset, limit int) ([]map[string]string, string, int) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	// 绝对路径 = 显式指向仓外件（与 `code show` 同一口径 `filepath.IsAbs`）⇒ 只读放行；
	// 相对路径一律按既有口径（`..` 逃逸 / 出仓 ⇒ 退 2「件出仓了」）。✗ 不放行任何写面。
	abs := clean
	if !filepath.IsAbs(clean) {
		if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			inv.setErr("usage", "path_outside_repo", "件出仓")
			fmt.Fprintf(stderr, "%s: 件出仓了（%s 不在 %s 下）⇒ 退码 2\n", progName, rel, root)
			return nil, "", exitUsage
		}
		abs = filepath.Join(root, clean)
		if !strings.HasPrefix(abs, root) {
			inv.setErr("usage", "path_outside_repo", "件出仓")
			fmt.Fprintf(stderr, "%s: 件出仓了（%s 不在 %s 下）⇒ 退码 2\n", progName, rel, root)
			return nil, "", exitUsage
		}
	}
	st, serr := os.Stat(abs)
	if serr != nil {
		inv.setErr("failed", "file_absent", "件不在")
		fmt.Fprintf(stderr, "%s: 件不在：%s —— **这不是错，是「没有」**（退码 1）\n", progName, rel)
		return nil, "", exitFail
	}
	if st.IsDir() {
		inv.setErr("usage", "target_is_dir", "点的是目录")
		fmt.Fprintf(stderr, "%s: 点的是目录、不是件：%s（先 `code find` 定位到件 · 退码 2）\n", progName, rel)
		return nil, "", exitUsage
	}
	b, rerr := os.ReadFile(abs)
	if rerr != nil {
		inv.setErr("blocked", "file_unreadable", "件读不动")
		fmt.Fprintf(stderr, "%s: 件读不动（%v）⇒ 不给结论（退码 8）\n", progName, rerr)
		return nil, "", exitBlocked
	}
	if !utf8.Valid(b) {
		inv.setErr("blocked", "not_text", "件不是文本")
		fmt.Fprintf(stderr, "%s: 件不是文本（非 UTF-8 ⇒ 不猜它的行号）⇒ 不给结论（退码 8）\n", progName)
		return nil, "", exitBlocked
	}
	// 行面口径与 `code find` / `code show` 同一套（`strings.Split(…, "\n")` · 行号从 1 起）；
	// 另把**结尾那个空段**削掉（"a\nb\n" ⇒ 两行，不是三行）。
	lines := strings.Split(string(b), "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	total := len(lines)
	// 窗口起止（1-based，钳进 [1,total]）：offset 越界 ⇒ 退 2「行号越界」。
	start := offset
	if start < 1 {
		start = 1
	}
	if start > total {
		inv.setErr("usage", "line_out_of_range", "起点越界")
		fmt.Fprintf(stderr, "%s: 起点越界：%s 共 %d 行，--offset=%d ⇒ 退码 2\n", progName, rel, total, offset)
		return nil, "", exitUsage
	}
	end := offset + limit - 1
	if end > total {
		end = total
	}
	// ★ 取到窗口后按 token/字节闸门从尾部收缩：超 25000 token 或超 256KB ⇒ 缩 end 直到满足。
	// token 用「 rune 数」近似（本命令无 tokenizer 依赖，近似口径与 Hermes `read_file` 同源）。
	for {
		window := lines[start-1 : end]
		// 行内截断后的可见文本（与 `code show` 同一 `codeTextCell` 口径）喂 token 估算。
		var peek string
		for _, ln := range window {
			peek += devReadInlineCut(ln) + "\n"
		}
		tok := len([]rune(peek))
		if tok <= devReadTokenCap && len(peek) <= devReadByteCap {
			break
		}
		if end <= start {
			break // 单行就超闸门（极罕见）—— 不再缩，靠行内截断兜底
		}
		end--
	}
	// 若真从尾部裁了 ⇒ 显式截断记账（markTruncated 是 truncated=true 的唯一置位口）。
	cutFrom := ""
	if end < total {
		cutFrom = "tail"
	}
	// 抬头：人面「showing lines A-B of C total (T tokens, cap N)」。
	nrel := filepath.ToSlash(clean)
	curTok := 0
	for _, ln := range lines[start-1 : end] {
		curTok += len([]rune(devReadInlineCut(ln)))
	}
	header := fmt.Sprintf("showing lines %d-%d of %d total (%d tokens, cap %d)\n",
		start, end, total, curTok, devReadTokenCap)
	// 下一跳配方（设计稿形态）：offset=下一行、limit 按剩余自适应。
	if cutFrom != "" {
		nextOff := end + 1
		nextLimit := end + limit - start // 按「窗口同宽」给下一跳，避免越界
		if nextLimit < 1 {
			nextLimit = 1
		}
		header += fmt.Sprintf("Call with --offset=%d --limit=%d\n", nextOff, nextLimit)
		inv.markTruncated()
		inv.warnf("已裁 %d 行（dev read 按 token %d / 字节 %d 闸门截断）", total-end, devReadTokenCap, devReadByteCap)
		inv.metaAddJSON("truncated_detail", fmt.Sprintf(
			`{"cut_from":"tail","kept_items":%d,"dropped_items":%d,"total_items":%d,"token_cap":%d,"byte_cap":%d}`,
			end-start+1, total-end, total, devReadTokenCap, devReadByteCap))
	}
	// 组装逐行（行内截断 + 行号）。
	rows := make([]map[string]string, 0, end-start+1)
	for i := start; i <= end; i++ {
		rows = append(rows, map[string]string{
			"path":   nrel,
			"line":   strconv.Itoa(i),
			"text":   devReadInlineCut(lines[i-1]),
			"target": "no",
		})
	}
	return rows, header, exitOK
}

// devReadInlineCut —— 超长单行的行内截断（设计铁律：超长单行必须行内截断加标记，不让整次读取失败）。
//
// 口径：复用本文件既有的 `truncateDisplay`（:1248，`len([]rune(s)) <= n` 原样、否则截到 n 字 + `…`）；
// 行内截断阈值取 200 字（与 `code show` 的 `codeTextCell` 同一阈值，人面好看且机器面不损失结构）。
// 它**不会 panic / 不会返回空**（即使输入异常也至少原样返回）—— 这是「不许让整次读取失败」的兜底。
// ---- code blame（`<件>:<行>` 的「这行是谁改的」正门 · 只读 · 缺口：替手搓 `git blame`）----

// codeBlameFields —— `--json <字段>` 白名单（序即默认输出序）。
//
// 为什么本条**不走** `selectJSON`：那条路把行值一律当字符串 ⇒ `is_uncommitted` 会落成
// `"true"`/`"false"`。机器面要拿它直接分流（`if item.is_uncommitted`），而在多数语言里
// 非空字符串 `"false"` 是**真** —— 那是个坑。外层包封仍走 `emitEnvelopeWith`（六键不另立）。
var codeBlameFields = []string{"path", "line", "commit", "full_sha", "author", "at", "line_content", "is_uncommitted"}

// codeBlameHit —— 一行 blame 的取数结果（人面 / 机器面**同源**，不各算各的）。
type codeBlameHit struct {
	Path          string // 仓相对路径（斜杠分隔）
	Line          int
	Commit        string // 7 位短 sha（git 默认显示宽度）；未提交行 = ""
	FullSHA       string // 40 位 sha；未提交行 = ""
	Author        string // 作者名；未提交行 = ""
	At            string // RFC3339（作者时区）；未提交行 = ""
	LineContent   string // 该行原文（**不截断** —— 机器面不损失结构）
	IsUncommitted bool
}

// cmdCodeBlame —— `zerg code blame <件>:<行>`：这一行是谁改的（只读）。
//
// 退码三态（任务单逐字）：0 命中（已提交行 / 未提交行**都算命中**）· 2 用法错或行号越界 ·
// 8 件不存在 / 件不在仓内 / git 面读不动（**不给结论** —— 不当「没有」）。
func cmdCodeBlame(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 || strings.TrimSpace(inv.args[0]) == "" {
		if len(inv.args) == 0 {
			inv.setErr("usage", "missing_target", "缺 <件:行>")
			fmt.Fprintf(stderr, "%s: `code blame` 缺 <件:行> ⇒ 退码 %d\n", progName, exitUsage)
		} else {
			inv.setErr("usage", "bad_target", "`code blame` 只收一个 <件:行>")
			fmt.Fprintf(stderr, "%s: `code blame` 只收**一个** <件:行>，这发给了 %d 个位置参数 ⇒ 退码 %d\n", progName, len(inv.args), exitUsage)
		}
		fmt.Fprintf(stderr, "用法：zerg code blame <件>:<行> [--json <字段>]\n")
		return exitUsage
	}
	target := strings.TrimSpace(inv.args[0])
	colon := strings.LastIndex(target, ":")
	if colon <= 0 || colon == len(target)-1 {
		inv.setErr("usage", "bad_target", "目标不是 <件:行>")
		fmt.Fprintf(stderr, "%s: 目标要写成 <件>:<行>（冒号前是件、冒号后是行）：%q ⇒ 退码 %d\n", progName, target, exitUsage)
		fmt.Fprintf(stderr, "例：zerg code blame core/cmd/zerg/main.go:12\n")
		return exitUsage
	}
	rel, spec := target[:colon], strings.TrimSpace(target[colon+1:])
	n, aerr := strconv.Atoi(spec)
	if aerr != nil || n < 1 {
		inv.setErr("usage", "bad_line", "行号不是正整数")
		fmt.Fprintf(stderr, "%s: 行号要从 1 起的正整数，这发的是 %q ⇒ 退码 %d\n", progName, spec, exitUsage)
		return exitUsage
	}

	root := codeRepoRoot()
	if root == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ blame 不了（不给结论 · 退码 %d）\n", progName, exitBlocked)
		fmt.Fprintf(stderr, "下一步：cd <仓根> 再跑，或 export ZERG_REPO=<仓根>\n")
		return exitBlocked
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || clean == string(filepath.Separator) {
		inv.setErr("usage", "bad_target", "没给件")
		fmt.Fprintf(stderr, "%s: 没给件（%q）⇒ 退码 %d\n", progName, rel, exitUsage)
		return exitUsage
	}
	abs := clean
	if !filepath.IsAbs(clean) {
		if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			inv.setErr("usage", "path_outside_repo", "件出仓")
			fmt.Fprintf(stderr, "%s: 件出仓了（%s 跑到了 %s 外面）⇒ 退码 %d\n", progName, rel, root, exitUsage)
			return exitUsage
		}
		abs = filepath.Join(root, clean)
	}
	if !pathWithinDir(root, abs) {
		inv.setErr("blocked", "path_outside_repo", "件不在仓内")
		fmt.Fprintf(stderr, "%s: 件不在仓内（%s 不在 %s 下）⇒ git 面无从取证（不给结论 · 退码 %d）\n", progName, rel, root, exitBlocked)
		fmt.Fprintf(stderr, "下一步：zerg code find <正则> --path <目录>（先把件定位到仓内）\n")
		return exitBlocked
	}
	nrel, rerr := filepath.Rel(root, abs)
	if rerr != nil {
		inv.setErr("blocked", "path_outside_repo", "件不在仓内")
		fmt.Fprintf(stderr, "%s: 件路径解析不了（%s ⇒ %v）⇒ 不给结论（退码 %d）\n", progName, rel, rerr, exitBlocked)
		fmt.Fprintf(stderr, "下一步：zerg code find <正则>（先拿到真件与行号）\n")
		return exitBlocked
	}
	nrel = filepath.ToSlash(nrel)
	st, serr := os.Stat(abs)
	if serr != nil {
		inv.setErr("blocked", "file_absent", "件不在")
		fmt.Fprintf(stderr, "%s: 件不存在：%s（%v）⇒ 不给结论（退码 %d）\n", progName, nrel, serr, exitBlocked)
		fmt.Fprintf(stderr, "下一步：zerg code find <正则> --path <目录>（先定位到可读文本件与行号）\n")
		return exitBlocked
	}
	if st.IsDir() {
		inv.setErr("usage", "target_is_dir", "点的是目录")
		fmt.Fprintf(stderr, "%s: %s 是目录 —— blame 只认件 ⇒ 退码 %d\n", progName, nrel, exitUsage)
		return exitUsage
	}
	body, berr := os.ReadFile(abs)
	if berr != nil {
		inv.setErr("blocked", "file_unreadable", "件读不动")
		fmt.Fprintf(stderr, "%s: 件读不动：%s（%v）⇒ 不给结论（退码 %d）\n", progName, nrel, berr, exitBlocked)
		fmt.Fprintf(stderr, "下一步：zerg code find <正则> --path <目录>（先定位到可读文本件与行号）\n")
		return exitBlocked
	}
	if !utf8.Valid(body) {
		inv.setErr("blocked", "not_text", "件不是文本")
		fmt.Fprintf(stderr, "%s: 件不是 UTF-8 文本：%s ⇒ blame 不给结论（退码 %d）\n", progName, nrel, exitBlocked)
		fmt.Fprintf(stderr, "下一步：zerg code find <正则>（先拿到真件与行号）\n")
		return exitBlocked
	}
	text := strings.TrimSuffix(string(body), "\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	if n > len(lines) {
		inv.setErr("usage", "bad_line", "行号越界")
		fmt.Fprintf(stderr, "%s: 行号越界：%s 共 %d 行，点了第 %d 行 ⇒ 退码 %d\n", progName, nrel, len(lines), n, exitUsage)
		return exitUsage
	}

	hit := codeBlameHit{Path: nrel, Line: n, LineContent: strings.TrimSuffix(lines[n-1], "\r")}
	// ✗ 不加 `--cached`：默认读**工作树** —— 未提交行才会以全 0 sha / `Not Committed Yet`
	// 出现（要标的那一类正是它）。
	out, gitErrText, gerr := codeBlameGit(root, "blame", "--line-porcelain", "-L", fmt.Sprintf("%d,%d", n, n), "--", nrel)
	if gerr != nil {
		// 未跟踪件：`git blame` 会说 `no such path` —— 但整件确实**在盘上**且确实没提交。
		// 这不是「读不到」，是「还没有版本面」⇒ 按未提交行算（退 0），✗ 不许报错。
		tracked, terr := codeBlameTracked(root, nrel)
		if terr != nil {
			inv.setErr("blocked", "tracked_face_unreadable", "取不到跟踪面")
			fmt.Fprintf(stderr, "%s: 取不到 git 跟踪面（%v）⇒ 不给结论（退码 %d）\n", progName, terr, exitBlocked)
			fmt.Fprintf(stderr, "下一步：zerg repo status（先看 git 面）\n")
			return exitBlocked
		}
		if tracked {
			inv.setErr("blocked", "tracked_face_unreadable", "取不到跟踪面")
			fmt.Fprintf(stderr, "%s: git blame 跑不动（%v）%s ⇒ 不给结论（退码 %d）\n", progName, gerr, strings.TrimSpace(gitErrText), exitBlocked)
			fmt.Fprintf(stderr, "下一步：zerg repo status（先看 git 面）\n")
			return exitBlocked
		}
		hit.IsUncommitted = true
		inv.warnf("件 %s 没被 git 跟踪 ⇒ 第 %d 行按未提交行算（无 commit/author/time 可指）", nrel, n)
	} else {
		sha, author, at, ok := codeBlamePorcelain(out)
		if !ok {
			inv.setErr("blocked", "tracked_face_unreadable", "取不到跟踪面")
			fmt.Fprintf(stderr, "%s: git blame 的输出认不出（%s 第 %d 行）⇒ 不给结论（退码 %d）\n", progName, nrel, n, exitBlocked)
			fmt.Fprintf(stderr, "下一步：zerg repo status（先看 git 面）\n")
			return exitBlocked
		}
		if codeBlameZeroSHA(sha) || author == "Not Committed Yet" {
			// 工作树改动的那一行：git 给全 0 sha ＋ `Not Committed Yet`（不是真人名 ⇒ 不冒充作者）。
			hit.IsUncommitted = true
		} else {
			hit.FullSHA = sha
			hit.Commit = sha
			if len(hit.Commit) > 7 {
				hit.Commit = hit.Commit[:7]
			}
			hit.Author = author
			hit.At = at
		}
	}

	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		if rc := validateSelected(inv, stderr, inv.path, codeBlameFields); rc != exitOK {
			return rc
		}
		emitEnvelopeWith(stdout, find(inv.path), "["+codeBlameJSONObject(inv.fields, hit)+"]", 1, inv)
		return exitOK
	}

	row := map[string]string{
		"commit":       hit.Commit,
		"author":       hit.Author,
		"at":           hit.At,
		"line_content": codeTextCell(inv, hit.LineContent),
	}
	if hit.IsUncommitted {
		row["commit"] = "（未提交）"
		row["author"] = "-"
		row["at"] = "-"
		fmt.Fprintf(stderr, "%s: %s 第 %d 行 ← 未提交行（工作树改动 · 无 commit/author/time 可指）\n", progName, nrel, n)
	} else {
		fmt.Fprintf(stderr, "%s: %s 第 %d 行 ← %s · %s · %s\n", progName, nrel, n, hit.Commit, hit.Author, hit.At)
	}
	return listCmd(inv, stdout, stderr, []string{"commit", "author", "at", "line_content"}, []map[string]string{row})
}

// codeBlameGit —— 跑一条只读 git（`-C <root>` · argv 直投 · 不经 shell），回 stdout / stderr / err。
func codeBlameGit(root string, args ...string) (string, string, error) {
	argv := append([]string{"-C", root}, args...)
	cmd := exec.Command("git", argv...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// codeBlameTracked —— 件是否被 git 跟踪（`ls-files --error-unmatch`：退 1 = 不在索引里）。
func codeBlameTracked(root, rel string) (bool, error) {
	_, _, err := codeBlameGit(root, "ls-files", "--error-unmatch", "--", rel)
	if err == nil {
		return true, nil
	}
	if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

// codeBlamePorcelain —— 从 `git blame --line-porcelain -L n,n` 的单行块取 sha / 作者 / 时间。
//
// porcelain 块的形状：首行 `<40 位 sha> <orig> <final> <num>`，随后逐条 `author …` /
// `author-time <unix>` / `author-tz +0800`，以 TAB 开头的那行是**该行原文**（这里不用它 ——
// 原文直接从盘上读，两边同源但盘上那份才是人看到的）。
func codeBlamePorcelain(out string) (sha, author, at string, ok bool) {
	block := strings.Split(out, "\n")
	if len(block) == 0 || strings.TrimSpace(block[0]) == "" {
		return "", "", "", false
	}
	head := strings.Fields(block[0])
	if len(head) < 1 || len(head[0]) < 7 {
		return "", "", "", false
	}
	sha = head[0]
	var sec int64
	var tz string
	for _, ln := range block[1:] {
		if strings.HasPrefix(ln, "\t") {
			break
		}
		switch {
		case strings.HasPrefix(ln, "author "):
			author = strings.TrimPrefix(ln, "author ")
		case strings.HasPrefix(ln, "author-time "):
			sec, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(ln, "author-time ")), 10, 64)
		case strings.HasPrefix(ln, "author-tz "):
			tz = strings.TrimSpace(strings.TrimPrefix(ln, "author-tz "))
		}
	}
	if sec > 0 {
		at = time.Unix(sec, 0).In(codeBlameZone(tz)).Format(time.RFC3339)
	}
	return sha, author, at, true
}

// codeBlameZone —— `author-tz`（`+0800`）⇒ 时区；认不出就 UTC（**不猜**作者本地时间）。
func codeBlameZone(tz string) *time.Location {
	if len(tz) != 5 || (tz[0] != '+' && tz[0] != '-') {
		return time.UTC
	}
	h, e1 := strconv.Atoi(tz[1:3])
	m, e2 := strconv.Atoi(tz[3:5])
	if e1 != nil || e2 != nil || h > 23 || m > 59 {
		return time.UTC
	}
	off := h*3600 + m*60
	if tz[0] == '-' {
		off = -off
	}
	return time.FixedZone(tz, off)
}

// codeBlameZeroSHA —— 未提交行在 porcelain 里的记号：40 位全 0。
func codeBlameZeroSHA(sha string) bool {
	if len(sha) != 40 {
		return false
	}
	for _, c := range sha {
		if c != '0' {
			return false
		}
	}
	return true
}

// codeBlameJSONObject —— 按 `--json <字段>` 点名投影（`is_uncommitted` 落**真布尔**）。
func codeBlameJSONObject(fields []string, h codeBlameHit) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(jstr(f))
		b.WriteByte(':')
		switch f {
		case "path":
			b.WriteString(jstr(h.Path))
		case "line":
			// 行号按**字符串**出行：与同族 `code show` / `code find` 的 `--json` 同一口径
			// （那两条都出 `"line":"1"` —— 机器面横向消费时不该一会儿数字一会儿串）。
			b.WriteString(jstr(strconv.Itoa(h.Line)))
		case "commit":
			b.WriteString(jstr(h.Commit))
		case "full_sha":
			b.WriteString(jstr(h.FullSHA))
		case "author":
			b.WriteString(jstr(h.Author))
		case "at":
			b.WriteString(jstr(h.At))
		case "line_content":
			b.WriteString(jstr(h.LineContent))
		case "is_uncommitted":
			b.WriteString(strconv.FormatBool(h.IsUncommitted))
		default:
			b.WriteString("null")
		}
	}
	b.WriteByte('}')
	return b.String()
}

func devReadInlineCut(s string) string {
	s = strings.TrimRight(s, "")
	if s == "" {
		return s
	}
	return truncateDisplay(s, 200)
}

// codeFindShq —— 「继续：…」那句里一枚参数的单引号转义（✗ 不加引号会把正则里的 `|`/空格交给外壳拆分）。
// 只做「照抄能跑」这一件事：安全字符（`[A-Za-z0-9._/:-]`，覆盖 `--path .` 这类最常见写法）原样给，
// 其余整串套单引号；串内的单引号用反引号原生串表示（POSIX 唯一通吃）。
func codeFindShq(v string) string {
	safe := true
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			r == '.' || r == '_' || r == '/' || r == ':' || r == '-') {
			safe = false
			break
		}
	}
	if safe {
		return v
	}
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}

// codeFindResumeCmd —— 截断时「下一条命令」的**唯一真源**（人面末行与机器面 `meta.how_to_restore` 同一份）。
//
// 病（T19 实测）：命中 2751 条、本页 200 条时页脚只说「要收窄：--path / --glob / --limit」——
// 读者手里没有一个能直接跑的续查入口（`--limit` 只改页长、翻不到第二页）。
// 口径：**原样带上这一跑的全部收窄轴**（正则 / `--pat` / `--path` / `--glob` / `--kind` /
// `--after`/`--before` / `--no-tests` / `--tracked` / `--hidden` / `--include-runtime` / 聚合档 / `--full`）
// —— 少带一枚，下一页就是**另一份答案**（换轴 = 换面，不是翻页）；页长沿用本跑真给的那一档；
// 起点取「本页最后一条之后」。
func codeFindResumeCmd(inv *invocation, pats []string, nextOffset, limit int) string {
	args := []string{progName, "code", "find"}
	if len(pats) > 0 {
		args = append(args, codeFindShq(pats[0]))
		for _, p := range pats[1:] {
			args = append(args, "--pat", codeFindShq(p))
		}
	}
	if v := strings.TrimSpace(inv.flagVal("--path")); v != "" {
		args = append(args, "--path", codeFindShq(v))
	}
	if v := strings.TrimSpace(inv.flagVal("--glob")); v != "" {
		args = append(args, "--glob", codeFindShq(v))
	}
	if v := strings.TrimSpace(inv.flagVal("--kind")); v != "" {
		args = append(args, "--kind", v)
	}
	for _, f := range []string{"--after", "--before", "--timeout"} {
		if v := strings.TrimSpace(inv.flagVal(f)); v != "" {
			args = append(args, f, v)
		}
	}
	for _, f := range []string{"--no-tests", "--tracked", "--hidden", "--include-runtime", "--files-only", "--count", "--full", "--ignore-case"} {
		if inv.hasFlag(f) {
			args = append(args, f)
		}
	}
	args = append(args, "--limit", strconv.Itoa(limit), "--offset", strconv.Itoa(nextOffset))
	return strings.Join(args, " ")
}

// codeFindCutLine —— 截断页脚那句（人面**唯一**出处 · 两个出口共用：逐条面 `条` / 聚合面 `个件`）。
//
// 三件事必须同时在这句里（T19 验收）：
//
//	① `总命中 N 条`  —— 全集真值（走完整棵树数出来的，不是本页长度）；
//	② `已显示 …`     —— 未给 `--offset` 写「前 K 条」；给了就写「第 a–b 条」（否则「前 K 条」说反了）；
//	③ `继续：<命令>` —— 照着敲就能拿到下一页；已到末条时明写「已到末条」，✗ 不给一条空转命令。
func codeFindCutLine(inv *invocation, pats []string, offSkip, shown, total, limit int, unit string) string {
	seen := offSkip + shown
	shownTxt := fmt.Sprintf("前 %d %s", shown, unit)
	if offSkip > 0 {
		shownTxt = fmt.Sprintf("第 %d–%d %s", offSkip+1, seen, unit)
	}
	rest := fmt.Sprintf("本页外 %d %s", total-seen, unit)
	resume := "已到末条 · 无下一页"
	if seen < total {
		resume = codeFindResumeCmd(inv, pats, seen, limit)
	}
	return fmt.Sprintf("%s: ⚠ 总命中 %d %s · 已显示%s · %s —— **这不是全集**，别据此下「有/无」结论 · 继续：%s",
		progName, total, unit, shownTxt, rest, resume)
}

// codeShowMatchRun —— 精确取行档：`code show --match <正则> [--ctx N] [<件|目录>]`。
//
// 为什么加：执行者自评「最耗时是找精确行——4–5 次读、每次被截断、每次 10–30 秒才敢定下一步」。
// 本档一次命令给出「命中行 + 前后 N 行原文（带行号）」，把那条往返环压成一次调用。
// 退码：0 有命中 · 1 零命中（不是错，是「没有」，stderr 逐字点名模式）· 2 用法错。
func codeShowMatchRun(inv *invocation, stdout, stderr io.Writer) int {
	pattern := strings.TrimSpace(inv.flagVal("--match"))
	re, err := regexp.Compile(pattern)
	if err != nil {
		inv.setErr("usage", "bad_match_pattern", "正则不合法")
		fmt.Fprintf(stderr, "%s: --match 正则不合法（%s）：%v ⇒ 退码 2\n", progName, pattern, err)
		return exitUsage
	}
	radius := 2
	if s := strings.TrimSpace(inv.flagVal("--ctx")); s != "" {
		n, perr := strconv.Atoi(s)
		if perr != nil || n < 0 {
			inv.setErr("usage", "bad_ctx", "--ctx 不能为负")
			fmt.Fprintf(stderr, "%s: --ctx 要是非负整数（给的是 %q）⇒ 退码 2\n", progName, s)
			return exitUsage
		}
		radius = n
	}
	target := "."
	if len(inv.args) > 0 && strings.TrimSpace(inv.args[0]) != "" {
		target = strings.TrimSpace(inv.args[0])
	}
	// 相对路径两段解析：先在进程 cwd 找（人面交互就是 cwd），找不到再落到 ZERG_REPO
	//（判据面只设 ZERG_REPO+不切 cwd —— 见 cli_exec_test.go 的 execCase）。
	if !filepath.IsAbs(target) {
		if _, err := os.Stat(target); err != nil {
			if root := strings.TrimSpace(os.Getenv("ZERG_REPO")); root != "" {
				if cand := filepath.Join(root, target); cand != target {
					if _, err2 := os.Stat(cand); err2 == nil {
						target = cand
					}
				}
			}
		}
	}

	filesHit, linesOut := 0, 0
	scanOne := func(path string) {
		b, rerr := os.ReadFile(path)
		if rerr != nil || len(b) == 0 {
			return
		}
		lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		var idx []int
		for i, ln := range lines {
			if re.MatchString(ln) {
				idx = append(idx, i)
			}
		}
		if len(idx) == 0 {
			return
		}
		filesHit++
		from := idx[0] - radius
		if from < 0 {
			from = 0
		}
		to := idx[len(idx)-1] + radius
		if to > len(lines)-1 {
			to = len(lines) - 1
		}
		for i := from; i <= to; i++ {
			fmt.Fprintf(stdout, "%s:%d\t%s\n", path, i+1, lines[i])
			linesOut++
		}
	}

	if st, serr := os.Stat(target); serr == nil && !st.IsDir() {
		scanOne(target)
	} else {
		skip := map[string]bool{".git": true, ".hg": true, "node_modules": true, "vendor": true, "_build": true, "tmp": true}
		_ = filepath.Walk(target, func(path string, info os.FileInfo, werr error) error {
			if werr != nil || info == nil {
				return nil
			}
			if info.IsDir() {
				if skip[info.Name()] && path != target {
					return filepath.SkipDir
				}
				return nil
			}
			if info.Size() > 2<<20 {
				return nil
			}
			scanOne(path)
			return nil
		})
	}

	if filesHit == 0 {
		inv.setErr("blocked", "match_no_hit", "零命中")
		fmt.Fprintf(stderr, "%s: --match %q 零命中（扫的是 %s）⇒ 退码 1\n", progName, pattern, target)
		return 1
	}
	return 0
}

// codeFindBudgetSecs —— `code find` 的墙钟预算（秒）。缺省 20；`--budget 0` = 不限。
//
// 为什么要它（2026-11-26 现场）：`code find --path <volume-path>` 在 13TB 卷上跑 16 分钟未完，
// 对话工具 120s 就被杀 ⇒ 发出去了却拿不到任何结论。给预算后至少能**如实说「未扫完」**。
const codeFindDefaultBudgetSecs = 20

// 复用既有 `--timeout <秒>`（命令行原有旗标）当预算：`--timeout 0` = 不限。
func codeFindBudgetSecs(inv *invocation) int {
	if !inv.hasFlag("--timeout") {
		return codeFindDefaultBudgetSecs
	}
	n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--timeout")))
	if err != nil || n < 0 {
		return codeFindDefaultBudgetSecs
	}
	return n
}

// codeCallFunIs —— 判断 `CallExpr.Fun` 是否就是名为 name 的调用目标。
//
// 覆盖四种形态（其余一律不算）：
//
//	m.X()          ⇒ *ast.SelectorExpr（Sel.Name == name）
//	X()            ⇒ *ast.Ident（Name == name）
//	X[T]()         ⇒ *ast.IndexExpr / *ast.IndexListExpr（泛型实例化，递归看 X）
//	(X)()          ⇒ *ast.ParenExpr（递归看内层）
//
// ★ 为什么不认「裸名出现在别的表达式里」：`interface{ X() string }` 里的 X 是 Field，
// 根本不是 CallExpr ⇒ 天然排除；注释同理。这正是换成语法树要买的那笔账。
func codeCallFunIs(fun ast.Expr, name string) bool {
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		return f.Sel != nil && f.Sel.Name == name
	case *ast.Ident:
		return f.Name == name
	case *ast.IndexExpr:
		return codeCallFunIs(f.X, name)
	case *ast.IndexListExpr:
		return codeCallFunIs(f.X, name)
	case *ast.ParenExpr:
		return codeCallFunIs(f.X, name)
	}
	return false
}
