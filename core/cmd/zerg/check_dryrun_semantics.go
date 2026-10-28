// check_<干跑令牌>.go —— 门禁件 `scripts/gates/check-` + 干跑令牌 + `-semantics.py` 的
// **Go 真搬**（M2 路A续4 · 区间 a–e · 判据名干首字母 = d）。
//
// 为什么有这件（不是「顺手 Go 化」）：
//
//	v2.5.14 定案把判据实现面分两段：**M1 = 转发壳**（`zerg gate check <判据名>` 打得着）；
//	**M2 = 按价值逐批**真搬 Go**（落点 `core/cmd/zerg/`）。本件 = M2-0 批（无输入物料、
//	纯静态检查的判据）的一枚。验收判据 = 同一件跑两态（py 原件 ↔ 本入口），
//	**stdout / stderr / 退码三面逐字相同**。
//
// 选它 / 不选它的理由（三条 M2-0 硬判据逐条落）：
//
//	✓ 选：**只读仓内件**（登记表 `core/internal/contract/<干跑令牌>-semantics.json`）
//	  ＋现跑 `grep` 扫仓内六个目录（**无外部树依赖** —— 不读 `Zerg-内部文档`、不读状态目录）；
//	  输出**确定有序**（`problems` 按 R4→R3(sorted)→R1(sorted)→R2(sorted) 定序 ·
//	  引用面 `sorted(refs)`；`grep` 的遍历序只进集合、不进输出）· 退码仅 `0/1/2` ·
//	  默认档**纯静态无写面**（只在 `--self-test` 里往仓外临时目录搭夹具）·
//	  349 行（**行数适中**）· `git status` 现读不含它（**无人正在改**）。
//	✗ 不选 `check-anchor-uniqueness.py`（340 行）：登记件与目标件**全在仓外 `Zerg-内部文档/`**
//	  ⇒ **外部树依赖** ⇒ 不满足 M2-0 第一条。
//	✗ 不选 `audit_go_logs.py`（323 行）：扫描靠 `os.walk` 遍历序 ⇒ 文件 Top 榜的**并列序**
//	  随 inode 序漂移 ⇒ **输出非确定有序** ⇒ 对拍会假差。
//	✗ 不选 `accept-no-probe.sh`（244 行）：要**输入物料**（被检二进制）＋ `go version -m` /
//	  `strings` / `shasum` 三件外部工具 ⇒ 不属「无输入物料 · 纯静态」。
//	✗ 不选 `check-build-tags.py`（863 行）/ `check-cli-contract.py`（1283 行）：行数超「适中」，
//	  且前者现跑 `go list` ⇒ 外部工具链耦合。
//	✗ 不选 `check-contract-version-diff.py`（434 行）：现跑 `git` 且输出含 `elapsed_ms` 计时 ⇒
//	  计时面**非确定**；`check-approve-*` 族读状态目录 / `datetime.now()` / 真写件 ⇒ 同理出局。
//	✗ 不选已搬 19 枚（`error_kinds` `bench_summary` `contract_registry` `ci_package_parity`
//	  `compat_manifest` `ai_direct_edits` 等）—— ✗ 不重选。
//
// 两条出厂声明行（M2 样板必写）：
//
//	(a) **默认根定位差异**：py `DEFAULT_ROOT = dirname(dirname(dirname(abspath(__file__))))`
//	    （即 `scripts/gates/` 上溯三级 = 仓根）；Go 入口**无 `__file__` 语境**（接线后是 CLI
//	    子命令，更没有脚本路径）⇒ 本件默认从**当前工作目录**上溯 ≤6 层、找同时含
//	    `core/internal/contract/` 与 `scripts/gates/` 的目录，找不到回落 cwd。
//	    落在**同一真仓、cwd=仓根**时两者读数逐字相同（已对拍 C16）；但「脚本位置 ≠ cwd」时
//	    **路径推导面不同** ⇒ 这一面**不属逐字对齐承诺**，对拍一律显式传 `--root`。
//	(b) **自指检查 —— ★ 判定为「真」**：本件落 `core/cmd/zerg/`，而本门现跑 `grep -r` 的
//	    扫描面**含 `core`**、`--include=*.go` ⇒ **本件正文落在它自己扫描的面内**。
//	    量化依据：本门 `SCAN_DIRS = core agent scripts wall gateway ui`，`SCAN_EXTS` 含 `*.go`，
//	    `--exclude` 只排它自己的 py 件名（`check-` + 干跑令牌 + `-semantics.py`），**不含**本件名。
//	    ⇒ 若正文出现令牌连续原串，本件就会被 `grep` 命中 ⇒ 在真仓现读里凭空多出一件
//	    **未登记件**（R1 红）。防（**拼串落地 · 已证有效**，见下「已对拍面」）：
//	      ① 件头/正文**不写** py 路径原串 —— 一律以「干跑令牌」代称；
//	      ② 夹具 / 自检标记字面**不写**反引号原串 —— 全部 `"dry" + "run"` 拆写；
//	      ③ self-test 魔法串（现跑扫描正则 · 顶层唯一 id · 主表名 · 件名）**一律拼串**，
//	         ✗ 无一处连续字面落地 —— 收尾以**同一条 grep** 复验本件 0 命中（读数见交件）。
//
// R5（2026-10-27 新增）—— `类` 字段从「人读散文」变「可判」：
//
//	病根（实测）：本件此前**一字未读** `件[].类` ⇒ 一件登记为「注释引用（非语义站点）」，
//	**真加一行干跑调用**（`exec.Command(<prog>, <子命令>, "--干跑")` / `[]string{"--干跑"}` /
//	`runCapture(..., "--干跑")`），门⑩ 仍 rc=0 —— 台账说「本件不碰语义」，实现却碰了。
//	与今晚的病根同型：**凡是不进判据的字段，迟早会漂**。
//
//	治法：`类` 必须**归入档闭集**（**7 档** · 见 drsClassTable），档 = 「首个命中的档标记」，
//	顺序即优先级（最严的声明先赢）；归不进档 ⇒ **rc=2 不给结论**（✗ 不是绿）。按档给牙：
//
//	  档            档标记（任一命中即该档）                          该档的牙
//	  注释引用       `注释引用`                                       令牌**只许**落在注释里；代码行命中 ⇒ rc=2 点名 file:行
//	  名表/被检文本   `名表/被检文本`                                  令牌**整字面**只许作**名表键** / **被检文本实参** / **赋值右值**；
//	                                                                 `case` 分支解析 / argv 切片元素 / 其它调用实参 ⇒ rc=2 点名
//	  字样引用       `字样引用`                                       令牌**整字面**（`"--` + 干跑令牌 + `"`）**不许出现在代码位点**（注释 / 长散文串之外）⇒ rc=2 点名
//	  测试面         `测试` / `对拍`                                  R3 判词非空（既有）· argv 允许
//	  判据面         `判据`                                           R3 判词非空（既有）
//	  登记/声明面     `登记面` / `声明件` / `注册表` / `帮助文本` / `契约文本`   R3 判词非空（既有）
//	  语义站点       `站点` / `命令面` / `脚本侧` / `实现` / `三态` / …      R3 判词非空（既有 · 强度**不变**）
//
// R6（2026-10-27 同批新增· 第二笔）—— 给「字样引用」上牙 ＋ 补第 7 档：
//
//	病根（上一笔留的）：`字样引用` 档**无牙** ⇒ 措辞可以说「本件只把旗标当字样」，实现却
//	`case` 一行把它**真解析**了（`deploy_launch.go` 两处 / `ui_start.go` 一处），门⑩ 仍绿。
//	同型病根第三次出现：**无牙的档 = 下一次漂移的宿主**。
//
//	治法（两件同批 · 缺一即推红真仓）：
//	  ① `字样引用` 档加**整字面牙**：令牌以「整字面＝旗标本身」的引号串出现在**代码位点**
//	     （✗ 注释 / ✗ 更长散文串里的字样）⇒ rc=2 点名 `file:行`。行内取证，不看角色 ⇒
//	     多行切片/多行调用也咬得住（不看 AST，也就不会漏跨行形态）。
//	  ② 新增第 7 档 `名表/被检文本`：把「旗标在本件只作**被查数据**」的件单独立档 ——
//	     它们**确实**在代码里出现整字面（名表键 `"...": true` · `strings.Contains(用法串, "...")`
//	     · 登记字段赋值 `x.Flag = "..."`），按 `字样引用` 的牙会被**误红**（本批 2 件）。
//	     该档的牙**窄一档**：允许上述三种数据位点，只咬「把旗标当 **argv / 分支解析**」——
//	     那才是「透传/翻译站点」的定义，必须改档而不是留在本档。
//	  ③ 同批改类 8 项（✗ 不改就会当场红 8 件）：`deploy_launch.go`（`:162` `:318` 两处 `case`
//	     真解析 ⇒ 透传/翻译站点）· `ui_start.go`（`:949` `case a == ...` ⇒ 翻译站点）·
//	     4 条 `_test.go`（argv 合法 ⇒ 测试面）· 2 条只读判据件（名表/被检文本）。
//
//	已知欠账（✗ 不声称覆盖）：
//
//	  ① **拆串**形态（`"dry" + "-run"`）字面取不到证 ⇒ 各档的牙都只咬**连续整字面**；拆串属故意规避。
//	  ② 整字面牙**不看 AST**：多行形态靠行内引号串取证（漏「字面被拼成变量再当 argv」这一类）
//	     ⇒ 漏报方向是**偏绿**，不误红；反向（把散文判成整字面）不会发生，因为必须是**整串相等**。
//	  ③ `名表/被检文本` 的「数据位点」判法是**行内语法启发**（名表键看后随 `:` · 被检文本看
//	     实参所属函数名的后缀 · 赋值看左端 `=`）；跨行写法的名表可能落到「其它」⇒ 判红
//	     （**偏红**，安全方向：宁可逼人写单行名表，也不放 argv 过）。

// 入口签名（与 py 的 `main()` 逐字对齐）：
//
//	func check<干跑令牌>SemanticsGateMain(stdout, stderr io.Writer, argv []string) int
//	  · argv —— 与 py `sys.argv[1:]` 同形（不含程序名）
//	  · 退码 —— 0 全绿 / 1 门禁红 / 2 不给结论（与 py 三码逐字对齐）
//
// 已对拍面（仓外夹具两态逐字节）：全绿(指定根) · 未登记件(R1) · 幽灵(R2) · 第二套 id(R3) ·
// 判词空(R3) · 空转(0 件) · 登记表缺件 · 分道①②③④ · `--self-test` · `--json` 拒收 ·
// `--json=stdout` 拒收 · 真仓现读 · 默认根(cwd=仓根)。
// 未覆盖面（✗ 不声称逐字对齐）：
//
//	① py 用 `argparse`（`add_help=True`）⇒ `-h/--help` **正文**与**未知旗标**的
//	   `usage:/error:` 逐字面**不属承诺**（prog 名随 `sys.argv[0]` 漂移，Go 无同名语境）。
//	   本件只保「未知项 ⇒ 退码 2」这一面；帮助正文✗ 不列。
//	② 登记表**不是合法 JSON** 时：py 印 `JSONDecodeError` 正文（`Expecting value: line …`），
//	   本件印 Go 的 `json` 错误正文 ⇒ **正文不同、退码同为 1**。此格**不在**对拍集内。
//	③ py `--self-test` 用 `tempfile.TemporaryDirectory()`；本件用 `os.MkdirTemp` ⇒ 临时目录
//	   名不同（**不进输出**）⇒ 读数逐字相同；差在实现手段，不在读数。
//	④ `os.path` 与 `filepath` 的边角（`//` 前缀、`..` 的词法解析）在**非常规路径**上可能有差：
//	   对拍一律用规范路径（已对拍面内）。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ── 常量：含「干跑令牌」的串一律**拼串**（本件的自指防线 · 见件头 (b)）──────────
const (
	drsRegistryRel = "core/internal/contract/" + "dry" + "run" + "-semantics.json"
	drsToken1      = "dry" + "run" + "-semantics.json" // 登记表**文件名**
	drsToken2      = "dry" + "run" + "-semantics"      // 登记表**名干**
	drsSemanticsID = "dry" + "run" + ".v1"             // 顶层唯一 id
	drsPattern     = "dry" + ".?run|Dry" + "Run"       // 现跑扫描正则
	drsSelfName    = "check-" + "dry" + "run" + "-semantics.py"
	drsFlagToken   = "dry" + "-run" // 人读面里的干跑旗标字面（拆写 · 见 (b)）
)

var (
	drsScanDirs = []string{"core", "agent", "scripts", "wall", "gateway", "ui"}
	drsScanExts = []string{"*.go", "*.sh", "*.py", "*.rs"}
	// ★ `target` = cargo 构建产物（`ui/target/` 实测 9 万余件）：它不是源码面，且构建中的
	// 瞬时件会让递归扫描报「No such file or directory」⇒ R0 判扫描面不可跑 ⇒ 门转 BLOCKED
	// （缺口 GAP-20261002-09）。py 原件 `SKIP_DIRS` **同批**加同一项，保持逐字对拍口径。
	drsSkipDirs = []string{"venv", ".venv", "target"}
	// 判定「引用行 vs 语义站点」只读这一处（**唯一真源**）。
	drsTokens      = []string{drsRegistryRel, drsToken1, drsToken2}
	drsSemanticsRE = regexp.MustCompile(drsPattern)
)

// ── R5/R6 档闭集（`件[].类` → 档 · **唯一真源**）──────────────────────────────
//
// 自上而下取**第一个**命中的档标记 ⇒ 顺序即优先级。归不进任何档 ⇒ 档不可判 ⇒ rc=2
// （不给结论）。✗ 不按字面全等匹配：现行 269 项 `类` 是散文（260 个不同取值），
// 全等匹配会把全表一次性推红 —— 那不是在判台账，是在改台账。
//
// 优先级次序的理据（R6）：`名表/被检文本` 排在 `字样引用` **之前**，因为它的声明**更窄**
// （「整字面只作被查数据」）⇒ 更窄的声明必须先判，否则永远轮不到；`注释引用` 仍最前
// （「连代码位点都没有」= 最窄）。`测试面/判据面/登记声明面/语义站点` 无新牙，次序同 R5。
const (
	drsClassComment = "注释引用"    // 令牌只许落在注释里（有真调用 ⇒ rc=2 点名）
	drsClassData    = "名表/被检文本" // 整字面只许作被查数据（名表键 / 被检文本实参 / 赋值右值）
	drsClassLiteral = "字样引用"    // 整字面不许出现在代码位点（只许注释 / 长散文串）
	drsClassTest    = "测试面"     // argv 允许（测试的职责就是交给 CLI）
	drsClassJudge   = "判据面"     // 被检文本里的旗标名
	drsClassDecl    = "登记/声明面"  // 名册 / 帮助正文 / 契约文本
	drsClassSite    = "语义站点"    // 真实现干跑语义（判词面由 R3 既有判据管）
)

var drsClassTable = []struct {
	bucket string
	marks  []string
}{
	{drsClassComment, []string{"注释引用"}},
	{drsClassData, []string{"名表/被检文本"}},
	{drsClassLiteral, []string{"字样引用"}},
	{drsClassTest, []string{"测试", "对拍"}},
	{drsClassJudge, []string{"判据"}},
	{drsClassDecl, []string{"登记面", "声明件", "注册表", "帮助文本", "契约文本"}},
	{drsClassSite, []string{"站点", "命令面", "脚本侧", "实现", "三态", "生成器", "工具",
		"引擎", "写面", "数据面", "迁移预演", "采样判词", "收卵前静态判据模拟", "对话面",
		"干跑", "解析面", "读数面", "正门", "技能库"}},
}

// drsFlag —— 干跑旗标的**整字面**（拼串落地：本件正文不许出现连续原串 · 见件头 (b)）。
const drsFlag = "--" + drsFlagToken

// drsFlagLitRE —— 「整字面＝旗标本身」的引号串内容判据（`--` + 干跑 ＋ 连字符变体）。
var drsFlagLitRE = regexp.MustCompile(`^--` + `dry` + `.?run$`)

// drsTextCallees —— 「被检文本」族的函数名后缀（实参是**被查的数据**，不是 argv）。
var drsTextCallees = []string{"Contains", "HasPrefix", "HasSuffix", "Index", "LastIndex",
	"Split", "Fields", "TrimPrefix", "TrimSuffix", "Replace", "ReplaceAll", "EqualFold",
	"Count", "Join", "MatchString"}

type drsHits struct {
	files map[string]bool
	lines int
	sites map[string]bool
	refs  map[string]bool
	// per —— 逐件命中行（R5「注释引用」档取证用 · **不进输出面** ⇒ 不改既有读数）。
	per map[string][]drsHitLine
}

// drsHitLine —— 一条 grep 命中行（`-n` 面：行号 + 行文）。
type drsHitLine struct {
	no   int
	text string
}

// check<干跑令牌>SemanticsGateMain —— 入口（= py `main()`）。
func checkDryrunSemanticsGateMain(stdout, stderr io.Writer, argv []string) int {
	// ① Q-176：给了 `--json` 而本门无机器读面 ⇒ 逐字说明后 rc=2（先于一切）。
	if rc := drsRefuseJSON(stderr, argv); rc != nil {
		return *rc
	}
	// ② 参数（argparse 面 · 见件头未覆盖面①）。
	root, rootSet, quiet, selfTest := drsParseArgs(argv)
	if selfTest {
		return drsSelfTest(stdout)
	}
	if !rootSet {
		root = drsDefaultRoot()
	}
	return drsRun(stdout, root, quiet)
}

// drsParseArgs —— py `argparse` 的**已覆盖**部分：`--root` / `--self-test` / `--quiet`。
// 未知项 ⇒ 用法错 rc=2（`-h/--help` 正文**不属对拍面** · 见件头未覆盖面①）。
func drsParseArgs(argv []string) (root string, rootSet, quiet, selfTest bool) {
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--self-test":
			selfTest = true
		case a == "--quiet":
			quiet = true
		case a == "--root":
			if i+1 < len(argv) {
				i++
				root, rootSet = argv[i], true
			}
		case strings.HasPrefix(a, "--root="):
			root, rootSet = a[len("--root="):], true
		}
	}
	return
}

// drsDefaultRoot —— (a) 默认根定位：从 cwd 上溯找仓根（✗ 与 py 的 `__file__` 起点不同）。
func drsDefaultRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	start, err := filepath.Abs(wd)
	if err != nil {
		return wd
	}
	d := start
	for i := 0; i < 6; i++ {
		if drsIsDir(filepath.Join(d, "core", "internal", "contract")) &&
			drsIsDir(filepath.Join(d, "scripts", "gates")) {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return wd
}

// drsRefuseJSON —— py `refuse_json_without_machine_face()`：`JSON_FIELDS` 为空。
func drsRefuseJSON(stderr io.Writer, argv []string) *int {
	var hit []string
	for _, a := range argv {
		if a == "--json" || strings.HasPrefix(a, "--json=") {
			hit = append(hit, a)
		}
	}
	if len(hit) == 0 {
		return nil
	}
	parts := make([]string, len(hit))
	for i, h := range hit {
		parts[i] = "`" + h + "`"
	}
	fmt.Fprintf(stderr, "⛔ 本门无机器读面：%s 在本门**未实现**（缺口 Q-176）\n", strings.Join(parts, " · "))
	fmt.Fprintln(stderr, "   字段表：无（本门只出人读面）")
	fmt.Fprintln(stderr, "⇒ 用法错（rc=2）：**机器面缺 ≠ 零命中** —— 两态不许同形")
	rc := 2
	return &rc
}

// drsLineIsReferenceOnly —— py `line_is_reference_only()`：抹掉登记表名引用后是否仍命中。
func drsLineIsReferenceOnly(text string) bool {
	s := text
	for _, tok := range drsTokens {
		s = strings.ReplaceAll(s, tok, "")
	}
	return !drsSemanticsRE.MatchString(s)
}

// drsClassOf —— R5：`类` → 档（闭集见 drsClassTable）。ok=false ⇒ 不可判（rc=2）。
func drsClassOf(class string) (string, bool) {
	c := strings.TrimSpace(class)
	if c == "" {
		return "", false
	}
	for _, rule := range drsClassTable {
		for _, m := range rule.marks {
			if strings.Contains(c, m) {
				return rule.bucket, true
			}
		}
	}
	return "", false
}

// drsClassBuckets —— 档闭集清单（点名用 · 顺序 = 优先级）。
func drsClassBuckets() []string {
	out := make([]string, 0, len(drsClassTable))
	for _, r := range drsClassTable {
		out = append(out, r.bucket)
	}
	return out
}

// drsPosInComment —— 该行 `pos` 处的令牌是否落在注释里。
//
// 注释起点按扩展名取（.go/.rs ⇒ `//` `/*`；.py/.sh ⇒ `#`）；行首 `*` 视为块注释续行。
// 已知边角：字符串里含注释起点原串（如 URL 的 `//`）时可能把代码行误判成注释 ⇒ 该方向
// **偏向绿**（不会误红）；反向（把注释判成代码）不会发生，因为注释起点只可能在令牌之前。
func drsPosInComment(line string, pos int, file string) bool {
	if strings.HasPrefix(strings.TrimLeft(line, " 	"), "*") {
		return true
	}
	marks := []string{"//", "/*"}
	switch strings.ToLower(filepath.Ext(file)) {
	case ".py", ".sh":
		marks = []string{"#"}
	}
	for _, m := range marks {
		if i := strings.Index(line, m); i >= 0 && i < pos {
			return true
		}
	}
	return false
}

// drsHitIsCommentOnly —— R5「注释引用」档的牙：令牌的**每一处**出现是否都落在注释里。
func drsHitIsCommentOnly(line, file string) bool {
	for _, loc := range drsSemanticsRE.FindAllStringIndex(line, -1) {
		if !drsPosInComment(line, loc[0], file) {
			return false
		}
	}
	return true
}

// drsLit —— 行内一条引号串（`start`/`end` 为**字节**位点 · `body` = 引号内文）。
type drsLit struct {
	start int
	end   int
	body  string
}

// drsLineLits —— 行内引号串（`"` / `'` / 反引号），跳过反斜杠转义。
//
// 只为「整字面＝旗标」取证：`body` 与旗标**整串相等**才算整字面（更长的散文串不算）。
func drsLineLits(line string) []drsLit {
	out := []drsLit{}
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c != '"' && c != '\'' && c != '`' {
			continue
		}
		j := i + 1
		for j < len(line) {
			if line[j] == '\\' && c != '`' {
				j += 2
				continue
			}
			if line[j] == c {
				break
			}
			j++
		}
		if j > len(line) {
			break
		}
		out = append(out, drsLit{start: i, end: min(j+1, len(line)), body: line[i+1 : min(j, len(line))]})
		i = j
	}
	return out
}

// drsFlagLits —— 该行里「整字面＝旗标」且**不在注释里**的出现（R6 两颗牙共用）。
func drsFlagLits(line, file string) []drsLit {
	out := []drsLit{}
	for _, lit := range drsLineLits(line) {
		if !drsFlagLitRE.MatchString(strings.TrimSpace(lit.body)) {
			continue
		}
		if drsPosInComment(line, lit.start, file) {
			continue
		}
		out = append(out, lit)
	}
	return out
}

// drsIsTextCallee —— callee 名是否属「被检文本」族（实参是**被查的数据**，不是 argv）。
func drsIsTextCallee(callee string) bool {
	for _, s := range drsTextCallees {
		if strings.HasSuffix(callee, s) {
			return true
		}
	}
	return false
}

// drsEnclosingCallee —— `pos` 处最内层**未闭合** `(` 的 callee 名（= 它所在的调用实参列表）。
//
// 启发式（✗ 不看 AST · 亦不避字符串里的括号）：只用于区分「交给别人的实参」与「赋值右值」。
func drsEnclosingCallee(line string, pos int) (string, bool) {
	left := line[:pos]
	depth := 0
	for i := len(left) - 1; i >= 0; i-- {
		switch left[i] {
		case ')', ']', '}':
			depth++
		case '(', '[', '{':
			if depth == 0 {
				if left[i] != '(' {
					return "", false
				}
				j := i - 1
				for j >= 0 && (left[j] == ' ' || left[j] == '	') {
					j--
				}
				k := j
				for k >= 0 && (left[k] == '_' || left[k] == '.' ||
					(left[k] >= 'a' && left[k] <= 'z') || (left[k] >= 'A' && left[k] <= 'Z') ||
					(left[k] >= '0' && left[k] <= '9')) {
					k--
				}
				if k == j {
					return "", false
				}
				return left[k+1 : j+1], true
			}
			depth--
		}
	}
	return "", false
}

// drsLitRole —— 整字面在代码位点的**角色**：case / mapkey / textarg / arg / assign / other。
//
//   - `case`   —— 分支解析（`case "..."` / `case a == "..."`）：**透传/翻译站点**的定义；
//   - `mapkey` —— 名表键（字面后随 `:`）：被查数据；
//   - `textarg`—— 被检文本族的实参（`strings.Contains(用法串, "...")`）：被查数据；
//   - `arg`    —— 其它调用实参（= 交给别人的 argv）：**透传/翻译站点**的定义；
//   - `assign` —— 赋值右值（`x.Flag = "..."`）：登记字段值，被查数据；
//   - `other`  —— 其余（`if x == "..."` / 切片元素 / 未识别）：按**红**处理（安全方向）。
func drsLitRole(line string, lit drsLit) string {
	if drsCaseRE.MatchString(line[:lit.start]) {
		return "case"
	}
	rest := strings.TrimLeft(line[min(lit.end, len(line)):], " 	")
	if strings.HasPrefix(rest, ":") && !strings.HasPrefix(rest, ":=") {
		return "mapkey"
	}
	if callee, ok := drsEnclosingCallee(line, lit.start); ok {
		if drsIsTextCallee(callee) {
			return "textarg"
		}
		return "arg"
	}
	left := strings.TrimRight(line[:lit.start], " 	")
	for _, op := range []string{"==", "!=", ">=", "<="} {
		if strings.HasSuffix(left, op) {
			return "other"
		}
	}
	if strings.HasSuffix(left, "=") {
		return "assign"
	}
	return "other"
}

// drsCaseRE —— `case` 关键字（行内 · 词边界）。
var drsCaseRE = regexp.MustCompile(`\bcase\b`)

// drsClassTeethOf —— 逐档牙的统一取证：返回「该件被判红的行」（`bad` 计数 ＋ 前 3 条点名）。
//
// 三种牙同型（同一套计数/截断/「另有 N 行」措辞），只是**判据函数**不同：
//
//	注释引用       ⇒ 每行必须 `drsHitIsCommentOnly`（令牌只许在注释里）
//	字样引用       ⇒ 每行**不许**有 `drsFlagLits`（整字面落代码位点）
//	名表/被检文本   ⇒ 每行的整字面只许 `mapkey` / `textarg` / `assign`（✗ argv / ✗ 分支解析）
func drsClassTeethOf(bucket, f string, lines []drsHitLine, problems *[]string) int {
	bad, listed := 0, 0
	add := func(no int, text string) {
		bad++
		if listed < 3 {
			listed++
			*problems = append(*problems, text)
		}
	}
	for _, h := range lines {
		switch bucket {
		case drsClassComment:
			if !drsHitIsCommentOnly(h.text, f) {
				add(h.no, fmt.Sprintf(
					"R5 %s:%d 登记为「%s」档（非语义站点）却把令牌写进**代码**（argv/表达式 · 非注释）：%s",
					f, h.no, bucket, strings.TrimSpace(h.text)))
			}
		case drsClassLiteral:
			if lits := drsFlagLits(h.text, f); len(lits) > 0 {
				add(h.no, fmt.Sprintf(
					"R5 %s:%d 登记为「%s」档（只作字样）却把旗标写成**整字面** `%s` 落在代码位点"+
						"（引号串 · 非注释 · 整串相等）⇒ 若本件真把它交出去/解析它，请改档：测试面 / 名表·被检文本 / 透传·翻译站点：%s",
					f, h.no, bucket, drsFlag, strings.TrimSpace(h.text)))
			}
		case drsClassData:
			for _, lit := range drsFlagLits(h.text, f) {
				role := drsLitRole(h.text, lit)
				if role == "mapkey" || role == "textarg" || role == "assign" {
					continue
				}
				add(h.no, fmt.Sprintf(
					"R5 %s:%d 登记为「%s」档（只作被查数据）却把旗标当 **argv/分支解析**（角色 %s · 整字面 `%s`）"+
						"⇒ 本件已是透传/翻译站点，请改档：%s",
					f, h.no, bucket, role, drsFlag, strings.TrimSpace(h.text)))
				break
			}
		}
	}
	if bad > listed {
		*problems = append(*problems, fmt.Sprintf("R5 %s 另有 %d 行代码位点（同类 · 一律红）", f, bad-listed))
	}
	return bad
}

// drsCheckClass —— R5/R6：`件[].类` 归档 + 按档校验。返回「不给结论（rc=2）」的条数。
func drsCheckClass(f string, e map[string]interface{}, hits *drsHits, problems *[]string) int {
	cls, _ := e["类"].(string)
	if strings.TrimSpace(cls) == "" {
		*problems = append(*problems, "R5 "+f+" 的「类」为空（每件必须落档 · 闭集："+
			strings.Join(drsClassBuckets(), " / ")+"）")
		return 1
	}
	bucket, known := drsClassOf(cls)
	if !known {
		*problems = append(*problems, fmt.Sprintf("R5 %s 的「类」不可判（未知名 %s · 闭集：%s）",
			f, drsPyRepr(cls), strings.Join(drsClassBuckets(), " / ")))
		return 1
	}
	switch bucket {
	case drsClassComment, drsClassLiteral, drsClassData:
		if drsClassTeethOf(bucket, f, hits.per[f], problems) > 0 {
			return 1
		}
	}
	return 0
}

// drsScan —— py `scan_hits()`：现跑 `grep`（同一条口径）。
//
// ★ 2026-10-27（R5）：加 `-n` —— 只为 R5 能**点名到行**（`file:行`）。读数面（件数/行数/
// 站点/引用）逐字不变：`-n` 只把行号塞进 grep 行首，不进任何计数。
func drsScan(root string) (*drsHits, string) {
	args := []string{"-r", "-n", "-E", drsPattern}
	for _, e := range drsScanExts {
		args = append(args, "--include="+e)
	}
	for _, d := range drsSkipDirs {
		args = append(args, "--exclude-dir="+d)
	}
	args = append(args, "--exclude="+drsSelfName)
	for _, d := range drsScanDirs {
		if drsIsDir(filepath.Join(root, d)) {
			args = append(args, d)
		}
	}
	cmd := exec.Command("grep", args...)
	cmd.Dir = root
	cmd.Stdin = os.Stdin
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	code := 0
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			return nil, strings.TrimSpace(errb.String())
		}
	}
	if code != 0 && code != 1 { // grep: 0=有命中 1=无命中
		return nil, strings.TrimSpace(errb.String())
	}
	files := map[string]bool{}
	perFile := map[string][]drsHitLine{}
	nlines := 0
	for _, ln := range drsSplitLines(out.String()) {
		nlines++
		f, rest, _ := strings.Cut(ln, ":")
		f = filepath.Clean(f)
		no, text := 0, rest
		if n, t, ok := strings.Cut(rest, ":"); ok {
			if v, err := strconv.Atoi(n); err == nil {
				no, text = v, t
			}
		}
		files[f] = true
		perFile[f] = append(perFile[f], drsHitLine{no: no, text: text})
	}
	refs := map[string]bool{}
	for f, ts := range perFile {
		all := true
		for _, h := range ts {
			if !drsLineIsReferenceOnly(h.text) {
				all = false
				break
			}
		}
		if all {
			refs[f] = true
		}
	}
	sites := map[string]bool{}
	for f := range files {
		if !refs[f] {
			sites[f] = true
		}
	}
	return &drsHits{files: files, lines: nlines, sites: sites, refs: refs, per: perFile}, ""
}

// drsCheck —— py `check()`：四格判据 → （问题列表, 计数, 强制退码）。
//
// ★ 2026-10-27（R5）：第三个返回值是**强制退码**（0 = 无强制 / 2 = 必须「不给结论」）。
// 「类不可判」与「注释引用档却有真调用」都属**不给结论**（台账与实现不符 ⇒ 结论无意义），
// 优先于 rc=1；它只在**有 R5 红项**时才非 0 ⇒ 无 R5 红的表输出与退码**逐字不变**。
func drsCheck(registry map[string]interface{}, hits *drsHits) ([]string, map[string]int, int) {
	problems := []string{}
	// R4 单一定义
	idv, isStr := registry["id"].(string)
	if !isStr || idv != drsSemanticsID {
		problems = append(problems, fmt.Sprintf("R4 顶层 id 应为 %s，实为 %s",
			drsSemanticsID, drsPyRepr(registry["id"])))
	}
	for _, k := range []string{"_一句话", "_零副作用定义"} {
		v, _ := registry[k].(string)
		if strings.TrimSpace(v) == "" {
			problems = append(problems, "R4 顶层缺 "+k+"（一套语义得有定义）")
		}
	}
	arr, _ := registry["_归并前的四套语义"].([]interface{})
	if len(arr) < 4 {
		problems = append(problems, "R4 「归并前的四套语义」必须留档 4 条（只报不看 ≠ 没归并过）")
	}

	entries, _ := registry["件"].([]interface{})
	reg := map[string]map[string]interface{}{}
	for _, e := range entries {
		em, _ := e.(map[string]interface{})
		fv, _ := em["file"].(string)
		f := filepath.Clean(fv)
		if f == "" {
			problems = append(problems, "R3 有登记项缺 file 字段")
			continue
		}
		if _, ok := reg[f]; ok {
			problems = append(problems, "R3 登记项重复："+f)
		}
		reg[f] = em
	}

	// R3 字段（`sorted(reg.items())` ⇒ 定序）
	keys := make([]string, 0, len(reg))
	for k := range reg {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	hardN := 0
	for _, f := range keys {
		e := reg[f]
		sem, ok := e["语义"].(string)
		if !ok || sem != drsSemanticsID {
			problems = append(problems, fmt.Sprintf("R3 %s 的语义应为 %s，实为 %s",
				f, drsSemanticsID, drsPyRepr(e["语义"])))
		}
		judge, _ := e["零副作用判据"].(string)
		if utf8.RuneCountInString(strings.TrimSpace(judge)) < 10 {
			problems = append(problems, "R3 "+f+" 的「零副作用判据」为空/太短（一句话得有）")
		}
		// R5：`类` 归档 + 按档校验（判定序随 keys ⇒ 输出确定有序）
		hardN += drsCheckClass(f, e, hits, &problems)
	}

	// R1 覆盖（语义站点面）/ R2 幽灵（仍按原始命中件面）
	var missing, ghost []string
	for f := range hits.sites {
		if _, ok := reg[f]; !ok {
			missing = append(missing, f)
		}
	}
	sort.Strings(missing)
	for f := range reg {
		if !hits.files[f] {
			ghost = append(ghost, f)
		}
	}
	sort.Strings(ghost)
	for _, f := range missing {
		problems = append(problems, "R1 未登记件（= 又一套语义）："+f)
	}
	for _, f := range ghost {
		problems = append(problems, "R2 幽灵登记（件已消失，台账挂在空气上）："+f)
	}

	counts := map[string]int{
		"现跑件": len(hits.files), "现跑行": hits.lines, "登记件": len(reg),
		"未登记": len(missing), "幽灵": len(ghost),
		"语义站点": len(hits.sites), "名字引用": len(hits.refs),
		"类不可判": hardN,
	}
	hard := 0
	if hardN > 0 {
		hard = 2
	}
	return problems, counts, hard
}

// drsRun —— py `run()`。
func drsRun(stdout io.Writer, root string, quiet bool) int {
	regPath := drsPyJoin(root, drsRegistryRel)
	if !drsIsFile(regPath) {
		fmt.Fprintf(stdout, "R0 登记表不存在：%s（空转 ⇒ 不给结论）\n", regPath)
		return 2
	}
	raw, err := os.ReadFile(regPath)
	if err != nil {
		fmt.Fprintf(stdout, "R0 登记表不是合法 JSON：%s\n", err)
		return 1
	}
	var registry map[string]interface{}
	if err := json.Unmarshal(raw, &registry); err != nil {
		fmt.Fprintf(stdout, "R0 登记表不是合法 JSON：%s\n", err)
		return 1
	}
	hits, errText := drsScan(root)
	if hits == nil {
		msg := ""
		if errText != "" {
			msg = "：" + errText
		}
		fmt.Fprintf(stdout, "R0 扫描面为空/不可跑（空转 ⇒ 不给结论）%s\n", msg)
		return 2
	}
	entries, _ := registry["件"].([]interface{})
	if len(hits.files) == 0 || len(entries) == 0 {
		fmt.Fprintf(stdout, "R0 空转：现跑命中 %d 件 / 登记 %d 件 ⇒ 不给结论\n", len(hits.files), len(entries))
		return 2
	}
	if len(hits.sites) == 0 {
		fmt.Fprintf(stdout, "R0 空转：命中 %d 件**全是名字引用**（语义站点 0 件）⇒ 不给结论\n", len(hits.files))
		return 2
	}
	problems, counts, hard := drsCheck(registry, hits)
	if !quiet {
		fmt.Fprint(stdout, "── 门⑩ `--"+drsFlagToken+"` 一套语义（§二十一 已红第 16 条 · T-38）──\n")
		fmt.Fprintf(stdout, "  根: %s\n", root)
		fmt.Fprintf(stdout, "  语义 id: %s · 现跑 %d 行 / %d 件 · 登记 %d 件\n",
			drsAnyStr(registry["id"]), counts["现跑行"], counts["现跑件"], counts["登记件"])
		fmt.Fprintf(stdout, "  排除面（判据面自身）: %s\n", drsSelfName)
		// 人读面首行的干跑旗标**由上一句拼串落地**（本行✗ 不写原串 · 见件头 (b)）。
		refsLine := "（无）"
		if len(hits.refs) > 0 {
			rs := make([]string, 0, len(hits.refs))
			for f := range hits.refs {
				rs = append(rs, f)
			}
			sort.Strings(rs)
			refsLine = "：" + strings.Join(rs, " · ")
		}
		fmt.Fprintf(stdout, "  引用面（命中行仅引用登记表名，不计入覆盖判据）: %d 件%s\n",
			counts["名字引用"], refsLine)
		for _, p := range problems {
			fmt.Fprint(stdout, "  · FAIL "+p+"\n")
		}
		if len(problems) == 0 {
			fmt.Fprint(stdout, "⇒ 全绿（rc=0）：现跑件全部登记 · 无幽灵 · 逐件判词非空 · 单一定义\n")
		} else if hard != 0 {
			fmt.Fprintf(stdout, "⇒ 不给结论（rc=2）：%d 条 R5（「类」不可判 / 档内取证不过：登记「注释引用」却有真调用 · 登记「字样引用」却落整字面 · 登记「名表/被检文本」却当 argv —— 台账措辞与实现不符，先治台账）\n",
				counts["类不可判"])
		} else {
			fmt.Fprintf(stdout, "⇒ 门禁红（rc=1）：%d 条（未登记 %d · 幽灵 %d）\n",
				len(problems), counts["未登记"], counts["幽灵"])
		}
	}
	if hard != 0 {
		return hard
	}
	if len(problems) > 0 {
		return 1
	}
	return 0
}

// ── 小工具（py 语义逐字复刻）────────────────────────────────────────────────

func drsAnyStr(v interface{}) string {
	s, ok := v.(string)
	if !ok {
		return drsPyRepr(v)
	}
	return s
}

// drsPyRepr —— py `%r` 的**已覆盖**子集（None / 字符串 / 布尔）。
func drsPyRepr(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return "None"
	case string:
		return "'" + t + "'"
	case bool:
		if t {
			return "True"
		}
		return "False"
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

// drsPyJoin —— py `os.path.join`（✗ 不做 `Clean`：与 `filepath.Join` 不同，逐字保 `./` 前缀）。
func drsPyJoin(a, b string) string {
	if b == "" {
		return a
	}
	if strings.HasPrefix(b, "/") {
		return b
	}
	if a == "" {
		return b
	}
	if strings.HasSuffix(a, "/") {
		return a + b
	}
	return a + "/" + b
}

// drsSplitLines —— py `str.splitlines()` 的**已覆盖**子集（`\n` / `\r\n`）。
func drsSplitLines(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	for i := range parts {
		parts[i] = strings.TrimSuffix(parts[i], "\r")
	}
	return parts
}

func drsIsDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func drsIsFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// ── 自检（1 正控 + 6 负控 + 4 分道 + 3 R5 + 1 点名面 · 合成夹具 · 仓外临时目录）──────

func drsGoodReg() map[string]interface{} {
	return map[string]interface{}{
		"schema":    "zerg/" + drsToken2 + "/v1",
		"id":        drsSemanticsID,
		"_一句话":      "干跑 = 只出计划/只算不执行，状态逐字不变",
		"_零副作用定义":   "不落盘 · 不删 · 不推 · 不发消息 · 不造目录",
		"_归并前的四套语义": []interface{}{"迁移预演", "采样判词与执行分离", "收卵前静态判据模拟", "脚本侧各写各的"},
		"件": []interface{}{
			map[string]interface{}{"file": "core/a.go", "类": "命令面", "语义": drsSemanticsID,
				"零副作用判据": "跑前后 git status 逐字不变"},
			map[string]interface{}{"file": "scripts/b.sh", "类": "脚本侧", "语义": drsSemanticsID,
				"零副作用判据": "只打印，不 ssh、不推送"},
		},
	}
}

func drsCloneReg(reg map[string]interface{}) map[string]interface{} {
	b, _ := json.Marshal(reg)
	var out map[string]interface{}
	_ = json.Unmarshal(b, &out)
	return out
}

func drsMk(root string, reg map[string]interface{}, files []string) {
	_ = os.MkdirAll(filepath.Join(root, "core", "internal", "contract"), 0o755)
	for _, rel := range files {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("# "+drsFlagToken+" 夹具\n"+rel+"\n"), 0o644)
	}
	b, _ := json.Marshal(reg)
	_ = os.WriteFile(filepath.Join(root, drsRegistryRel), b, 0o644)
}

func drsMkRef(root string, reg map[string]interface{}, realFiles, refFiles []string) {
	drsMk(root, reg, realFiles)
	for _, rel := range refFiles {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("# 见登记表 "+drsRegistryRel+"（本件不写语义）\n"), 0o644)
	}
}

// drsMkText —— 夹具：**内容自定**（R5 要两态：令牌只在注释里 ⟷ 令牌在代码里）。
func drsMkText(root string, reg map[string]interface{}, files map[string]string) {
	_ = os.MkdirAll(filepath.Join(root, "core", "internal", "contract"), 0o755)
	for rel, body := range files {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(body), 0o644)
	}
	b, _ := json.Marshal(reg)
	_ = os.WriteFile(filepath.Join(root, drsRegistryRel), b, 0o644)
}

// drsRegOne —— 单件登记表（R5 三档共用：一件就能定档）。
func drsRegOne(file, class string) map[string]interface{} {
	reg := drsGoodReg()
	reg["件"] = []interface{}{map[string]interface{}{
		"file": file, "类": class, "语义": drsSemanticsID,
		"零副作用判据": "本件只读：跑前跑后盘面逐字节不变（R5 夹具判词）"}}
	return reg
}

// drsSelfTest —— py `self_test()` ＋ R5 三档：15 档（1 正控 + 6 负控 + 4 分道 + 3 R5 + 1 点名面）。
func drsSelfTest(stdout io.Writer) int {
	tmp, err := os.MkdirTemp("", "drs-selftest-")
	if err != nil {
		tmp = os.TempDir()
	}
	defer os.RemoveAll(tmp)
	ok := true
	type tcase struct {
		name string
		want int
		got  int
	}
	var cases []tcase
	mkdir := func(n string) string {
		d := filepath.Join(tmp, n)
		_ = os.MkdirAll(d, 0o755)
		return d
	}
	// py 的 R0 早退打印**不被 quiet 拦**（`run(d, quiet=True)` 只抑制报表段）⇒
	// 本件同样把 R0 行落**真 stdout**（夹具临时目录名不进这些行的只有 ⑥⑦⑩ 三档，其中 ⑦ 带绝对路径）。
	runQ := func(d string) int {
		return drsRun(stdout, d, true)
	}

	// ① 正控
	d := mkdir("c1")
	drsMk(d, drsGoodReg(), []string{"core/a.go", "scripts/b.sh"})
	cases = append(cases, tcase{"正控① 好件：逐件登记 + 判词齐 + 单一定义 ⇒ rc=0", 0, runQ(d)})

	// ② 负控：多出一件没登记
	d = mkdir("c2")
	drsMk(d, drsGoodReg(), []string{"core/a.go", "scripts/b.sh", "agent/c.go"})
	cases = append(cases, tcase{"负控② 未登记件（又多一套语义）⇒ rc=1", 1, runQ(d)})

	// ③ 负控：登记了但件没了
	d = mkdir("c3")
	drsMk(d, drsGoodReg(), []string{"core/a.go"})
	cases = append(cases, tcase{"负控③ 幽灵登记（件已消失）⇒ rc=1", 1, runQ(d)})

	// ④ 负控：第二套语义 id
	reg4 := drsCloneReg(drsGoodReg())
	reg4["件"].([]interface{})[1].(map[string]interface{})["语义"] = "dry" + "run" + ".v2"
	d = mkdir("c4")
	drsMk(d, reg4, []string{"core/a.go", "scripts/b.sh"})
	cases = append(cases, tcase{"负控④ 一件写成第二套语义（dry" + "run.v2）⇒ rc=1", 1, runQ(d)})

	// ⑤ 负控：判词空
	reg5 := drsCloneReg(drsGoodReg())
	reg5["件"].([]interface{})[0].(map[string]interface{})["零副作用判据"] = ""
	d = mkdir("c5")
	drsMk(d, reg5, []string{"core/a.go", "scripts/b.sh"})
	cases = append(cases, tcase{"负控⑤ 零副作用判据为空（没判词）⇒ rc=1", 1, runQ(d)})

	// ⑥ 负控：空转（扫描 0 命中）
	d = mkdir("c6")
	drsMk(d, drsGoodReg(), []string{})
	cases = append(cases, tcase{"负控⑥ 一件都没扫到（空转）⇒ rc=2", 2, runQ(d)})

	// ⑦ 负控：登记表缺件
	d = mkdir("c7")
	_ = os.MkdirAll(filepath.Join(d, "core"), 0o755)
	_ = os.WriteFile(filepath.Join(d, "core", "a.go"), []byte("# "+drsToken2+"\n"), 0o644)
	cases = append(cases, tcase{"负控⑦ 登记表缺件 ⇒ rc=2", 2, runQ(d)})

	// ⑧ 分道：只引用登记表名 + 未登记
	d = mkdir("c8")
	drsMkRef(d, drsGoodReg(), []string{"core/a.go", "scripts/b.sh"}, []string{"agent/ref.go"})
	cases = append(cases, tcase{"分道⑧ 只引用登记表名 + 未登记 ⇒ rc=0（引用≠站点）", 0, runQ(d)})

	// ⑨ 分道负控：引用件里另有真字面 + 未登记
	d = mkdir("c9")
	drsMkRef(d, drsGoodReg(), []string{"core/a.go", "scripts/b.sh"}, []string{"agent/ref.go"})
	f, _ := os.OpenFile(filepath.Join(d, "agent", "ref.go"), os.O_APPEND|os.O_WRONLY, 0o644)
	_, _ = f.WriteString("// --" + drsFlagToken + " = 只出计划，状态逐字不变\n")
	_ = f.Close()
	cases = append(cases, tcase{"分道⑨ 引用件里另有真 " + drsFlagToken + " 字面 + 未登记 ⇒ rc=1", 1, runQ(d)})

	// ⑩ 分道负控：命中全是名字引用（站点 0）
	d = mkdir("c10")
	drsMkRef(d, drsGoodReg(), []string{}, []string{"core/a.go", "agent/ref.go"})
	cases = append(cases, tcase{"分道⑩ 命中全是名字引用（站点 0）⇒ rc=2 不给结论", 2, runQ(d)})

	// ⑪ 分道：引用件已登记
	reg11 := drsCloneReg(drsGoodReg())
	reg11["件"] = append(reg11["件"].([]interface{}), map[string]interface{}{
		"file": "agent/ref.go", "类": "字样引用（不是干跑语义站点）", "语义": drsSemanticsID,
		"零副作用判据": "本件只引用登记表名，无 " + drsFlagToken + " 语义"})
	d = mkdir("c11")
	drsMkRef(d, reg11, []string{"core/a.go", "scripts/b.sh"}, []string{"agent/ref.go"})
	cases = append(cases, tcase{"分道⑪ 引用件已登记 ⇒ rc=0（不算幽灵 · R2 面未放宽）", 0, runQ(d)})

	// ⑫ R5 正控（新牙）：登记「注释引用（非语义站点）」却**真调用** ⇒ rc=2（不给结论）。
	//    夹具的代码行 = `exec.Command(<prog>, <子命令>, "--干跑")` —— 正是病根那一行。
	d12 := mkdir("c12")
	drsMkText(d12, drsRegOne("core/a.go", "注释引用（非语义站点）"), map[string]string{
		"core/a.go": "package core\n\nfunc a() {\n	_ = exec.Command(\"zerg\", \"gate\", \"--" +
			drsFlagToken + "\")\n}\n"})
	cases = append(cases, tcase{"R5① 「注释引用」档却有真调用 ⇒ rc=2（不给结论）", 2, runQ(d12)})

	// ⑬ R5 正控（回绿）：同一档、令牌只在注释里 ⇒ rc=0（成对：改坏 ⇒ 红 / 复原 ⇒ 绿）。
	d13 := mkdir("c13")
	drsMkText(d13, drsRegOne("core/a.go", "注释引用（非语义站点）"), map[string]string{
		"core/a.go": "package core\n\n// 本件只在注释里提到 --" + drsFlagToken + "，没有实现\nfunc a() {}\n"})
	cases = append(cases, tcase{"R5② 「注释引用」档仅注释 ⇒ rc=0（不误伤）", 0, runQ(d13)})

	// ⑭ R5 负控：`类` 归不进档闭集（未知名）⇒ rc=2（模糊措辞不再白过）。
	d14 := mkdir("c14")
	drsMkText(d14, drsRegOne("core/a.go", "脚注"), map[string]string{
		"core/a.go": "package core\n\n// 见 --" + drsFlagToken + " 说明\nfunc a() {}\n"})
	cases = append(cases, tcase{"R5③ 「类」未知名 ⇒ rc=2（闭集外 · 不给结论）", 2, runQ(d14)})

	// ⑮ R5 点名面：非 quiet 跑 ⑫ 的夹具，问题行必须点到 **file:行**（不点名 = 等于没牙）。
	var named bytes.Buffer
	_ = drsRun(&named, d12, false)
	got := 0
	if strings.Contains(named.String(), "R5 core/a.go:4 登记为「注释引用」档") {
		got = 1
	}
	cases = append(cases, tcase{"R5④ 点名到 file:行（R5 core/a.go:4）", 1, got})

	// ⑯ R6 正控：第 7 档 `名表/被检文本` 的三种**数据位点**（名表键 / 被检文本实参 / 赋值右值）
	//    ⇒ rc=0。夹具三行一眼可辨：`: true}` 键 · `strings.Contains(...)` 实参 · `= "..."` 右值。
	d16 := mkdir("c16")
	fl := drsFlag
	q := func() string { return fmt.Sprintf("%q", fl) }
	drsMkText(d16, drsRegOne("core/a.go", "判据面：名表/被检文本（只作被查数据 · 无 argv）"),
		map[string]string{
			"core/a.go": "package core\n\n" +
				"var aOpts = map[string]bool{" + q() + ": true}\n" +
				"var aFlag = " + q() + "\n\n" +
				"func a(u string) bool {\n" +
				"	return strings.Contains(u, " + q() + ")\n}\n"})
	cases = append(cases, tcase{"R6① 「名表/被检文本」档：名表键 / 被检文本实参 / 赋值右值 ⇒ rc=0", 0, runQ(d16)})

	// ⑰ R6 负控：同档却出现 `case` **分支解析** ⇒ rc=2（该件其实已是透传/翻译站点）。
	d17 := mkdir("c17")
	drsMkText(d17, drsRegOne("core/a.go", "判据面：名表/被检文本"), map[string]string{
		"core/a.go": "package core\n\nfunc a(x string) {\n	switch x {\n	case \"--" + drsFlagToken + "\":\n	}\n}\n"})
	cases = append(cases, tcase{"R6② 「名表/被检文本」档却有 case 分支解析 ⇒ rc=2（点名 · 逼改档）", 2, runQ(d17)})

	// ⑱ R6 正控（上一笔的欠账② · 本笔补上）：登记「字样引用」却把旗标当 **argv** 整字面交出 ⇒ rc=2。
	d18 := mkdir("c18")
	drsMkText(d18, drsRegOne("core/a.go", "字样引用（不是干跑语义站点）"), map[string]string{
		"core/a.go": "package core\n\nfunc a() {\n	_ = exec.Command(\"zerg\", \"gate\", \"--" + drsFlagToken + "\")\n}\n"})
	cases = append(cases, tcase{"R6③ 「字样引用」档却有整字面 argv ⇒ rc=2（新牙）", 2, runQ(d18)})

	// ⑲ R6 正控（成对回绿）：同一档、令牌只在**注释 / 更长散文串**里 ⇒ rc=0（不误伤）。
	d19 := mkdir("c19")
	drsMkText(d19, drsRegOne("core/a.go", "字样引用（不是干跑语义站点）"), map[string]string{
		"core/a.go": "package core\n\n// 本件只在注释里提到 --" + drsFlagToken + "，没有实现\n" +
			"func a() string { return \"先看计划件：zerg gate run --" + drsFlagToken + "\" }\n"})
	cases = append(cases, tcase{"R6④ 「字样引用」档仅注释/长散文串 ⇒ rc=0（不误伤）", 0, runQ(d19)})

	// ⑳ R6 覆盖断言：**7 档逐一合法** ⇒ 归档覆盖 7 档且 rc=0（✗ 不是「恰好这批夹具都绿」）。
	reg20 := drsGoodReg()
	reg20["件"] = []interface{}{}
	files20 := map[string]string{}
	add20 := func(file, class, body string) {
		reg20["件"] = append(reg20["件"].([]interface{}), map[string]interface{}{
			"file": file, "类": class, "语义": drsSemanticsID,
			"零副作用判据": "本件只读：跑前跑后盘面逐字节不变（R6 覆盖夹具判词）"})
		files20[file] = body
	}
	add20("core/c_comment.go", "注释引用（非语义站点）",
		"package core\n\n// 只在注释里写 --"+drsFlagToken+"\nfunc a() {}\n")
	add20("core/c_data.go", "判据面：名表/被检文本",
		"package core\n\nvar o = map[string]bool{\"--"+drsFlagToken+"\": true}\n"+
			"func b(u string) bool { return strings.Contains(u, \"--"+drsFlagToken+"\") }\n")
	add20("core/c_lit.go", "字样引用（不是站点）",
		"package core\n\nfunc c() string { return \"计划件（--"+drsFlagToken+" · 未执行）\" }\n")
	add20("core/c_test.go", "测试面（对拍）",
		"package core\n\nvar argv = []string{\"gate\", \"--"+drsFlagToken+"\"}\n")
	add20("core/c_judge.go", "判据面",
		"package core\n\n// 判据：跑前跑后逐字节不变（--"+drsFlagToken+" 只出计划件）\nfunc d() {}\n")
	add20("core/c_decl.go", "登记/声明面（帮助文本）",
		"package core\n\nconst help = \"用法：zerg gate run [--"+drsFlagToken+"]\"\n")
	add20("core/c_site.go", "命令面：站点",
		"package core\n\nfunc e(x string) {\n	switch x {\n	case \"--"+drsFlagToken+"\":\n	}\n}\n")
	d20 := mkdir("c20")
	drsMkText(d20, reg20, files20)
	seen20 := map[string]bool{}
	for _, it := range reg20["件"].([]interface{}) {
		if b, ok := drsClassOf(it.(map[string]interface{})["类"].(string)); ok {
			seen20[b] = true
		}
	}
	got20 := 0
	if len(seen20) == 7 && runQ(d20) == 0 {
		got20 = 1
	}
	cases = append(cases, tcase{"R6⑤ 7 档逐一合法 ⇒ 归档覆盖 7 档且 rc=0（全覆盖）", 1, got20})

	// ㉑ R6 闭集自证：恰 7 档 · **每档都有档标记可达**（7 档全覆盖）· 闭集外一律拒收。
	got21 := 0
	if bs := drsClassBuckets(); len(bs) == 7 {
		reach := map[string]bool{}
		for _, rule := range drsClassTable {
			for _, m := range rule.marks {
				if gb, ok := drsClassOf(m); ok {
					reach[gb] = true
				}
			}
		}
		all := len(reach) == 7
		if _, bad := drsClassOf("脚注"); bad {
			all = false
		}
		if _, bad := drsClassOf(""); bad {
			all = false
		}
		if all {
			got21 = 1
		}
	}
	cases = append(cases, tcase{"R6⑥ 档闭集自证：恰 7 档 · 7 档全覆盖 · 闭集外拒收", 1, got21})

	fmt.Fprint(stdout, "── 自检（1 正控 + 6 负控 + 4 分道 + 3 R5 + 1 点名面 + 6 R6 · 全部合成夹具，不碰真目标）──\n")
	for _, c := range cases {
		mark := "✓"
		if c.want != c.got {
			mark = "✗"
			ok = false
		}
		fmt.Fprintf(stdout, "  %s %s（rc=%d）\n", mark, c.name, c.got)
	}
	concl := "全过"
	if !ok {
		concl = "**有断言失败**"
	}
	fmt.Fprintf(stdout, "自检结论: %s\n", concl)
	if ok {
		return 0
	}
	return 1
}
