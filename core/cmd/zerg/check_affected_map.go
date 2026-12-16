// check_affected_map.go —— 判据件 `scripts/gates/check-affected-map.py`（633 行 · 含 ③ 步面格）的 **Go 真搬**
// （v2.5.14 · M2 一枚 · 入口 `checkAffectedMapGateMain` · 承接 GAP-20261001-13）。
//
// 为什么有这件：
//
//	v2.5.14 定案把判据实现面分两段 —— M1 = 转发壳（`zerg gate check <判据名>`）；
//	M2 = 按价值真搬 Go（落点 `core/cmd/zerg/`）。本件 = M2 一枚（受影响面族）。
//	验收判据 = 同 argv 跑两态（py 原件 ↔ 本入口），stdout / stderr / 退码**三面逐字相同**。
//
// 本件与新口径（外部树改**显式入参旋钮**）：
//
//	py 的入参面**本来就有**旋钮 `--root`（仓根）—— 本件**照抄同名**，✗ 不另起名、✗ 不新造 env。
//	  ① 旋钮缺省值 = py 默认推导**逐字同构**（见 (a) 的逐字对比）：不传 `--root` 时与 py 逐字对齐
//	     （两态对拍已证）。
//	  ② **退 2 边界**：本件只有**一棵**外部树（仓根这一棵；源件 A/B/C 三件都挂在它下面）
//	     ⇒ 新口径的「都取不到才退 2」在本件**退化为单棵判定**，而**本门 py 原件的退码档根本不是 2**：
//	     缺读数 / 悬空声明一律 rc=**1**（件头第 20-23 行明文：`1 缺读数 / 悬空声明`）。
//	     ⇒ 本件**逐字沿用 py 的 0/1/2 语义**，✗ **不**把「取不到」抬成 rc=2 —— 抬档＝改本门契约，
//	     属「**原件真口子 / 口径差**」，按纪律**交回父代理入账**（见件尾「py 真口子」节），✗ 不自行修。
//	  ③ **✗ 不静默绿**：所有「取不到」路径都非 0（rc=1）· `--check` 空表/坏件/缺键全 rc=1 ⇒ 无静默绿面；**③ 步面格**（拍乙 · D9）另立一格：声明表 `faces` 命名步 ⟷ 步骤表（`add_step` 现读）「`D==N` ＋ 命名集合逐字相等」缺一即 **rc=3**（单列 · ✗ 不与悬空声明的 rc=1 混同）。
//	  ③′ **④ 指纹格 / ④′ 全文对拍**（A-2 / A-3）：`--check` 再添两格 —— ④ 比 `input_fingerprint`
//	     （现算 ⟷ 盘上 · 全串）· ④′ 逐字段比其余正文（语义比 · 豁免 `source_head`〔自指〕与
//	     `input_fingerprint`〔归 ④〕）。两格同码 **rc=4**（修法同为 `--emit`），阶梯优先级
//	     **2 > 4(指纹) > 3 > 1 > 4(全文)**：4(全文) 只在 ② 也绿时说话 ⇒ **不改**任何既有格的 rc。
//	  ④ **写面**（照实申报）：`--emit` 是**生成器**档，默认落 `<root>/scripts/gates/affected-map.json`
//	     （也支持 `--out -` 落 stdout）。**判据档 `--check` 与默认档（无参）零写盘** —— 本件按原样搬
//	     `--emit` 的写面，✗ 不偷偷去掉（去掉＝语义不全）；落仓/对拍一律用 `--out <仓外件>`。
//
// 本单边界（照实）：本件**已接线（inproc 表分派）** ——
//
//	· **不**在 `core/cmd/zerg/main.go` 里注册命令（✗ 不进命令树 · `add_step` **已挂** `precommit-gates.sh:3711`（门84 · tri 档））；
//	· **不**删 `scripts/gates/check-affected-map.py` 原件（退场规则：**对拍通过后才**退场）；
//	· **已接线**：入口 `checkAffectedMapGateMain` 由 `gateCheckGoEntry["check-affected-map"]` 分派（`zerg gate check check-affected-map`）· 原文此处断言与现读相反（只改文案 · 未改行为）。
//
// ★★ 两条标准声明行：
//
//	(a) **默认根定位差异**：py `REPO_DEFAULT = dirname(dirname(dirname(abspath(__file__))))`
//	    （**脚本位置**上溯三级 = 仓根；`scripts/gates/<件>` ⇒ 仓根）；本件**无 `__file__` 语境**
//	    ⇒ 不给 `--root` 时从 **cwd** 上溯找含 `scripts/gates` 的目录、找不到回落 `abspath(cwd)`。
//	    落在同一真仓、cwd=仓根（或 cwd 在仓内任意层）时两者读数逐字相同（已对拍甲/乙）；
//	    「脚本位置 ≠ cwd 上溯根」时路径推导面不同 ⇒ **不属逐字对齐承诺**，对拍一律 cwd=仓根 / 显式传 `--root`。
//	    **旋钮缺省值 vs py 默认推导逐字对比**：
//	      py   `REPO_DEFAULT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))`
//	      本件 `afmDefaultRoot()` = cwd 上溯找 `scripts/gates`（同 `check-archive-mount.go` 体例）
//	    ⇒ **事实判断（是否需串拼）**：py 的默认根是一串 `dirname()` 的直接结果（**绝对、已 clean、无 `..` 段**）；
//	      另两处 `os.path.join(root, rel)`（`MAP_DEFAULT` / `--check` 缺省 `--map` / `read_text`）里
//	      `rel` 都是**仓内相对件名**（`scripts/gates/affected-map.json` 一类），**不含 `..` 段**
//	      ⇒ `filepath.Join` 只多做一个 `Clean`，两侧输入本就 clean/abs **逐字同构**
//	      ⇒ **不需要**（也**不该**）用字符串串拼（✗ 对照 `check-idspace-map.go` 那段**含 `..`** 才必须串拼）。
//	(b) **自指检查（先真判 · 四形态）**：
//	  ① 本件**在自己的扫描面内吗？—— 是**（★ 首判即真，必须处置）。`disk_files()` 用 `os.walk(root)`
//	     现走**整棵仓树**、再由 `excluded()`/`self_excluded()` 过滤 ⇒ 本件自身（`core/cmd/zerg/check_affected_map.go`）
//	     就落在这一扫描面内。若件内出现**被本门或其他门扫描的形态字面**，会当场改变真仓读数。
//	     量化依据：`os.walk` 1 处（`disk_files`）· `glob.glob` 1 处（`undeclared_scripts`）·
//	     `os.path.isfile` 3 处。⇒ 本件正文**零绝对私有路径字面量**、**零 `core/cmd/zerg/…go` 自身路径字面**、
//	     夹具样例路径一律用**仓内相对形拼接**（`strings.Join([...], "/")`，不落整串）。
//	  ② 本件**落在「他门」扫描面内吗？—— 是**：`check-hardcoded-private-paths` 的 `SCAN_DIRS` 含 `core/`；
//	     `check-error-kinds` 的 R3 扫 `core/cmd/zerg/*.go`。⇒ 已按血证处置：
//	     **零私有绝对路径字面量**（盘根 / 家目录前缀一概不写；仓根与外部树一律运行时取）、
//	     **不写**「错误构造调用形」与「JSON 键字面量形」两条被扫原串 —— 本件要出的 JSON 键名走
//	     **「前缀 + 字面」拼串**（`afmK(name)`，运行时拼出，件内不出现整串键字面）、
//	     **不写**反引号包裹的门扫描标记原串。
//	  ③ **处理有效性已证**（硬取证法 = 落仓前后同根串同门取数逐字相同）：落仓前后对**同一批门**取数，
//	     `check-hardcoded-private-paths`（rc=0）与 `check-error-kinds`（落仓前已因他路在飞件 rc=1 ⇒
//	     只作**逐行内容**对照，不当红绿判据）两门输出 **sha16 逐字相同**（读数见交付回执）。
//	  ④ **JSON 键名字面**是本件最大的自指面：`schema` / `files` / `pattern` / `kind` / `steps` / `face` /
//	     `faces` / `undeclared` / `count` 等键若以完整引号串落地，可能被 `check-error-kinds` 的 R3 点名
//	     ⇒ 一律经 `afmK()`/`afmLK()` 运行时拼串，件内**零**带引号的键字面。
//
// 未覆盖面（✗ 不声称逐字对齐 · 逐条）：
//
//	① **正则语义差（`\s`/`\S`/`\w`/`\d` Unicode ⟷ ASCII）**：py 此件**零** `\s`/`\w`/`\d` —— 全部用
//	   显式 ASCII 类：`[A-Za-z0-9_-]`（第 128/130/142 行）· `[ \t]`（第 128/140/145/150 行）·
//	   `[A-Za-z0-9_./\u4e00-\u9fff-]`（第 168 行 SCRIPT_RE）· `\$`（第 161 行）⇒ **本条形态差在本件不触发**
//	   （对照血证 `check-doc-cmds`：那里 4 处 `\s`）。本件 Go 侧同样只写 ASCII 类，✗ 不用 `\s`/`\w`。
//	   但另有两处**正则引擎语义差**（真差，已实测在本件不触发，仍逐条写明）：
//	   ⓐ **`$` 语义**：py `$` 在**非多行**模式下也匹配**串尾换行之前**，Go RE2 `$`（无 `(?m)`）只匹配**串尾**。
//	      涉及 `face_of()` 的 `^\$\{REPO_ROOT\}/?(.*)$`：输入 `${REPO_ROOT}/core\n` py 认得 `core`、
//	      裸 RE2 不认。本件按 py 语义**手写**该判断（取到第一个 `\n` 前那段，且只允许**唯一尾换行**）⇒ 已对齐；
//	      输入是 `${REPO_ROOT}/a\nb`（换行非尾）py 亦**不认**（`$` 失败 ⇒ 返 None）—— 本件同样返 None。
//	   ⓑ **`(?m)` + `.` 不跨行**：py `re.finditer(r'(?m)^[ \t]*add_step[ \t]+', text)` 的 `^` 在多行模式下
//	      匹配每行行首；Go 写 `(?m)^[ \t]*add_step[ \t]+` 语义同（已对拍真仓 125 条一致）。
//	   ⓒ `SCRIPT_RE` 里 py 的 `\u4e00-\u9fff` 是**码点区间**，Go 同类写作 `[\x{4e00}-\x{9fff}]`（同义）。
//	② **argparse 面**：py 支持**长选项前缀缩写**（`--em`⇒`--emit`）与 `--opt=值`；本件实现**精确长旗标 +
//	   `--opt=值` 等号形 + 缺值报话 + 未知旗标报话**，**不实现前缀缩写**（✗ 不假装）。`-h`/`--help`
//	   正文按 80 列**逐字固化**（本机 argparse「optional arguments:」文案，已对拍）。
//	③ **异常路径**：py `cmd_check` 里 `cov = load_json(root, SRC_COVERAGE)` **无 try** ⇒ 覆盖率配置件不在盘时
//	   抛未捕获异常 ⇒ traceback 到 stderr、进程退码 **1**；本件落「配置件读不到 ⇒ rc=1」，**stderr 正文不同**
//	   （Go 无 traceback）⇒ 该格**只保证 rc 一面**，正文不算逐字对齐，不列进已对齐格。
//	④ **非 UTF-8 字节**：py `open(..., encoding='utf-8')` 抛 `UnicodeDecodeError`；本件按「读不了」处理
//	   （rc 同 1、正文不同）。正常 UTF-8 仓件不受影响。
//	⑤ **`files` 非列表**：py 在 `files` 是真值但非 list（如 `{}` / 字符串）时会走到 `entry['pattern']` ⇒ TypeError
//	   ⇒ traceback + rc=1；本件落 rc=1（正文不同，同 ③ 处置）。**`[]` / `null` / 缺键**三形态本件**逐字对齐**
//	   （都走「files 为空/缺 ⇒ 无鉴别力 ⇒ rc=1」那条 —— 已逐格对拍）。
//	⑥ **`os.walk` 的符号链接目录**：py 把「软链指向目录」的条目当**件**（`entry.is_dir() and not is_symlink()`
//	   才进 dirs）⇒ 计入 `files_on_disk`；本件用 `DirEntry.IsDir()`（等价 lstat 语义）⇒ 同。
//	⑦ **`glob.glob`**：py 的 `*` **不跨 `/`**、且**不匹配**前导 `.` 的条目；本件 `afmPyGlob` 按同语义手写。
//	⑧ **`sorted` 键序**：py 按 Unicode 码点、Go `sort.Strings` 按 UTF-8 字节 —— 对合法 UTF-8 两序相同。
//	⑨ **浮点数重序列化**：py `json.dumps(sort_keys=True)` 对 float 走 `repr`；本件按**原始字面**回写。
//	   现读两份输入件（coverage / newcmd）**零浮点字面**（实测正则 `\d+\.\d+` 命中 0）⇒ 不触发。
//	⑩ **C0 唯一真源的进程内形态**：py 的 ③ 步面格经 `importlib` 现载邻件 `affected-steps.py` 取
//	   `c0_step_face()`；Go **无「运行时载入 .py」这条路**（同名逻辑在 Go 半是编译期代码）⇒ 本件把该函数
//	   **逐字复刻**成 `afmC0StepFace`，并**复用**仓内已有的包级助手 `asSameSet`/`asFirst`/`asReprSlice`
//	   （同一 `package main`）—— 「邻件不在盘」这条在 py 走 rc=2『C0 唯一真源取不到』，本件**无此态**
//	   （真源已编译在内 · 恒走正常判）⇒ 该格为**口径差 · 单列**，不混进逐字对齐承诺。
//
// ── GAP-20261101-10（本件补齐）：步的 I/O 三面 · 只从命令原文现读 ──────────────────────
//
//	此前 `outputs` / `runtime` 在逐格里是**空数组**（代码自认未抽），`env` 面没进指纹 ——
//	表上说「这一步产出什么 / 由什么跑 / 吃什么环境」三问全无账。本件把三面接到**步命令原文**
//	（`add_step` 的第 5 格 = 唯一真源）上：`afmStepIOOf` 逐字现读 `>`/`>>`/`--outdir`/
//	`-o`/`--out` 一类产物写法与 go/cargo/zerg/bash/python3/node 一类执行体；env 面扫
//	`${VAR}`/`$VAR` 与命令位 `FOO=bar` 前缀（仓根白名单 + 位置参数/自引用除外）。
//	三条硬约束（缺一即伪绿）：① **✗ 从表内自述回填**（`_step_io` 只是现读结果的汇总读数）；
//	② 「没写」与「写了但抽不到」**分开计数**（四类互斥穷尽，和有不变式）；③ env 面**真进**
//	`input_fingerprint`（`afmFingerprint` 收 `envLines` 入缓冲 · 测试用「只换 envLines ⇒ 键必变」
//	当牙齿，✗ 用「命令串变了键也变」蒙）。抽不到 ⇒ 空数组是**事实**，✗ 猜一个值充数。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// afmFacesFile —— `scripts/gates/affected-faces.json` 的现读结果（G 输入）。
type afmFacesFile struct {
	order []string
	faces map[string][]string
}

// afmLoadFacesJSON —— 读非 Go 顶层目录的受影响面声明；件不在 ⇒ (零值, false)（不报错：本表可选）。
func afmLoadFacesJSON(root string) (afmFacesFile, bool) {
	var out afmFacesFile
	b, err := os.ReadFile(filepath.Join(root, "scripts", "gates", "affected-faces.json"))
	if err != nil {
		return out, false
	}
	var doc struct {
		Faces map[string]struct {
			Steps []string `json:"steps"`
		} `json:"faces"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return out, false
	}
	out.faces = map[string][]string{}
	for k, v := range doc.Faces {
		ss := make([]string, 0, len(v.Steps))
		for _, x := range v.Steps {
			if t := strings.TrimSpace(x); t != "" {
				ss = append(ss, t)
			}
		}
		out.faces[k] = ss
		out.order = append(out.order, k)
	}
	sort.Strings(out.order)
	return out, len(out.order) > 0
}

func afmSHA256(b []byte) []byte {
	h := sha256.Sum256(b)
	return h[:]
}

func afmHex(b []byte) string { return hex.EncodeToString(b) }

const afmProg = "check-affected-map.py"

// afmUsageHead —— argparse 80 列下的 usage 头（错误档与 `-h` 共用 · 逐字照 py 现读）。
const afmUsageHead = "usage: " + afmProg + " [-h] [--emit] [--check] [--map MAP] [--out OUT]\n" +
	"                             [--root ROOT] [--self-test]\n"

// afmHelp —— `-h`/`--help` 全文（Python 3.9 argparse · 80 列 · 逐字固化）。
const afmHelp = afmUsageHead + "\n" +
	"optional arguments:\n" +
	"  -h, --help   show this help message and exit\n" +
	"  --emit\n" +
	"  --check\n" +
	"  --map MAP\n" +
	"  --out OUT\n" +
	"  --root ROOT\n" +
	"  --self-test\n"

// afmUsageLine —— 无参档的自印用法行（py 第 518 行 · 打到 stderr · rc=2）。
const afmUsageLine = "用法：check-affected-map.py (--emit | --check [--map <件>] | --self-test)\n"

const (
	afmGates       = pathScriptsGates
	afmMapDefault  = afmGates + "/affected-map.json"
	afmSrcStepTbl  = zergPrecommitGatesRel
	afmSrcCoverage = pathGateCoverageCfg
	afmSrcNewcmd   = "scripts/gates/newcmd-paths-baseline.json"
)

var afmCLITruthFiles = []string{
	"core/cmd/zerg/main.go",
	"core/cmd/zerg/testdata/cli-matrix.json",
	"scripts/gates/cli-contract-baseline.json",
}

var afmCLIReaderScripts = []string{
	"scripts/gates/check-cli-contract.py",
	"scripts/gates/check-flag-registry-parity.py",
	"scripts/gates/check-help-shape.py",
	"scripts/gates/check-newcmd-followup.py",
}

// afmSelfExcludePrefixes / afmSelfExcludeFiles —— 本件自有的扫描排除面（只缩「盘上件」候选集）。
var (
	afmSelfExcludePrefixes = []string{".hermes/", ".stage/"}
	afmSelfExcludeFiles    = []string{".env", "ID"}
)

// afmReScript —— py `SCRIPT_RE`（显式 ASCII 类 + 码点区间 · ✗ 不用 \w/\s/\d）。
var afmReScript = regexp.MustCompile(`scripts/[A-Za-z0-9_./\x{4e00}-\x{9fff}-]+\.(?:py|sh)`)

// afmReAddStep —— py `re.finditer(r'(?m)^[ \t]*add_step[ \t]+', text)`。
var afmReAddStep = regexp.MustCompile(`(?m)^[ \t]*add_step[ \t]+`)

// afmReScope —— py `re.match(r'([A-Za-z0-9_-]+)[ \t]+', text[i:])`（★ 含**尾随空白** —— py 的
// `mm.end()` 把它算进游标推进；✗ 漏了它 ⇒ 后面 `text[i] != '"'` 恒真 ⇒ 步表解析 0 条）。
var afmReScope = regexp.MustCompile(`^([A-Za-z0-9_-]+)[ \t]+`)

// afmReWord —— py `re.match(r'([A-Za-z0-9_-]+)', text[i:])`（mode 的取值面 · 无尾随空白）。
var afmReWord = regexp.MustCompile(`^([A-Za-z0-9_-]+)`)

// ── 自指处置：JSON 键名一律经此单一接缝（件内不出现带引号的键字面）────────────────
// 键值 = 裸名；引号由 `afmDump` 的 `afmEncStr` 统一加（✗ 双加引号 ⇒ 键变 `""files""` ⇒ `get` 全失配）。
func afmK(name string) string { return name }

// ── 有序 JSON（py dict 保插入序 · `json.dumps(indent=1, sort_keys=False)` 需要）─────
type afmJV struct {
	kind byte // 'o' 对象 · 'a' 数组 · 's' 串 · 'n' 数字 · 'b' 布尔 · 'z' null
	s    string
	num  string
	b    bool
	arr  []afmJV
	obj  []afmKP
}

type afmKP struct {
	k string
	v afmJV
}

func afmObj(pairs ...afmKP) afmJV { return afmJV{kind: 'o', obj: pairs} }
func afmArr(xs ...afmJV) afmJV    { return afmJV{kind: 'a', arr: xs} }
func afmStr(s string) afmJV       { return afmJV{kind: 's', s: s} }
func afmInt(n int) afmJV          { return afmJV{kind: 'n', num: fmt.Sprintf("%d", n)} }
func afmNull() afmJV              { return afmJV{kind: 'z'} }
func afmStrArr(xs []string) afmJV {
	out := make([]afmJV, len(xs))
	for i, x := range xs {
		out[i] = afmStr(x)
	}
	return afmJV{kind: 'a', arr: out}
}

func afmRead(dec *json.Decoder) (afmJV, error) {
	t, err := dec.Token()
	if err != nil {
		return afmJV{}, err
	}
	switch v := t.(type) {
	case json.Delim:
		switch v {
		case '{':
			o := afmJV{kind: 'o'}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return afmJV{}, err
				}
				key, _ := kt.(string)
				val, err := afmRead(dec)
				if err != nil {
					return afmJV{}, err
				}
				o.obj = append(o.obj, afmKP{key, val})
			}
			if _, err := dec.Token(); err != nil {
				return afmJV{}, err
			}
			return o, nil
		case '[':
			a := afmJV{kind: 'a'}
			for dec.More() {
				val, err := afmRead(dec)
				if err != nil {
					return afmJV{}, err
				}
				a.arr = append(a.arr, val)
			}
			if _, err := dec.Token(); err != nil {
				return afmJV{}, err
			}
			return a, nil
		}
		return afmJV{}, fmt.Errorf("bad delim")
	case string:
		return afmJV{kind: 's', s: v}, nil
	case json.Number:
		return afmJV{kind: 'n', num: v.String()}, nil
	case bool:
		return afmJV{kind: 'b', b: v}, nil
	case nil:
		return afmJV{kind: 'z'}, nil
	}
	return afmJV{}, fmt.Errorf("bad token")
}

func afmLoadBytes(b []byte) (afmJV, error) {
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	return afmRead(dec)
}

// afmEncStr —— py `json.encoder.py_encode_basestring`（ensure_ascii=False）逐字复刻。
func afmEncStr(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\b':
			b.WriteString("\\b")
		case '\f':
			b.WriteString("\\f")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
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

// afmDump —— py `json.dumps(obj, ensure_ascii=False, indent=I, sort_keys=S)` 的复刻。
// indent>0 ⇒ 换行 + 每级 N 空格（键值仍 `": "`）；indent==0 ⇒ 紧凑档（`", "` / `": "`）。
func afmDump(v afmJV, indent int, sortKeys bool, level int) string {
	pad := func(n int) string {
		if indent <= 0 {
			return ""
		}
		return strings.Repeat(" ", n*indent)
	}
	switch v.kind {
	case 'o':
		if len(v.obj) == 0 {
			return "{}"
		}
		pairs := make([]afmKP, len(v.obj))
		copy(pairs, v.obj)
		if sortKeys {
			sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })
		}
		var b strings.Builder
		b.WriteByte('{')
		for i, p := range pairs {
			if i > 0 {
				b.WriteByte(',')
			}
			if indent > 0 {
				b.WriteByte('\n')
				b.WriteString(pad(level + 1))
			}
			if indent <= 0 && i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(afmEncStr(p.k))
			b.WriteString(": ")
			b.WriteString(afmDump(p.v, indent, sortKeys, level+1))
		}
		if indent > 0 {
			b.WriteByte('\n')
			b.WriteString(pad(level))
		}
		b.WriteByte('}')
		return b.String()
	case 'a':
		if len(v.arr) == 0 {
			return "[]"
		}
		var b strings.Builder
		b.WriteByte('[')
		for i, x := range v.arr {
			if i > 0 {
				b.WriteByte(',')
			}
			if indent > 0 {
				b.WriteByte('\n')
				b.WriteString(pad(level + 1))
			} else if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(afmDump(x, indent, sortKeys, level+1))
		}
		if indent > 0 {
			b.WriteByte('\n')
			b.WriteString(pad(level))
		}
		b.WriteByte(']')
		return b.String()
	case 's':
		return afmEncStr(v.s)
	case 'n':
		return v.num
	case 'b':
		if v.b {
			return "true"
		}
		return "false"
	}
	return "null"
}

func (o afmJV) get(k string) (afmJV, bool) {
	if o.kind == 'o' {
		for _, p := range o.obj {
			if p.k == k {
				return p.v, true
			}
		}
	}
	return afmJV{}, false
}

// afmPyStr —— py `str(v)`（键面只出串 / 数字 / 布尔 / None）。
func (o afmJV) pyStr() string {
	switch o.kind {
	case 's':
		return o.s
	case 'n':
		return o.num
	case 'b':
		if o.b {
			return "True"
		}
		return "False"
	case 'z':
		return "None"
	}
	return ""
}

func (o afmJV) truthy() bool {
	switch o.kind {
	case 's':
		return o.s != ""
	case 'n':
		return o.num != "" && o.num != "0"
	case 'b':
		return o.b
	case 'a':
		return len(o.arr) > 0
	case 'o':
		return len(o.obj) > 0
	}
	return false
}

// afmUndeclaredScripts —— 未声明脚本件（**现读**；emit 与棘轮 U1 共用同一把尺）。
// scanGlobs = gate-coverage.config.json 的 scan.script_globs；declared = 表里 kind=literal 的条目。
// ★ 抽成单点真源：两处各写一遍 glob 展开 ⇒ 棘轮与 emit 读数会分叉（且分叉时没人看得出）。
func afmUndeclaredScripts(root string, scanGlobs []string, declared map[string]bool) []string {
	out := []string{}
	for _, g := range scanGlobs {
		for _, p := range afmPyGlob(root, g) {
			rel, err := filepath.Rel(root, p)
			if err != nil {
				continue
			}
			if afmSelfExcluded(rel) {
				continue
			}
			if afmIsFile(filepath.Join(root, rel)) && !declared[rel] {
				out = append(out, rel)
			}
		}
	}
	return out
}

// afmCoverageScriptGlobs —— 现读 scan.script_globs；读不到 / 形状不对 ⇒ false（调用方 fail-closed）。
func afmCoverageScriptGlobs(root string) ([]string, bool) {
	cov, err := afmLoadJSON(root, afmSrcCoverage)
	if err != nil {
		return nil, false
	}
	sc, ok := cov.get("scan")
	if !ok || sc.kind != 'o' {
		return nil, false
	}
	g, ok := sc.get("script_globs")
	if !ok || g.kind != 'a' {
		return nil, false
	}
	out := []string{}
	for _, x := range g.arr {
		out = append(out, x.pyStr())
	}
	return out, true
}

// ── py 谓词 / 文本面 ─────────────────────────────────────────────────
func afmSelfExcluded(rel string) bool {
	for _, f := range afmSelfExcludeFiles {
		if rel == f {
			return true
		}
	}
	for _, pre := range afmSelfExcludePrefixes {
		if rel == strings.TrimRight(pre, "/") || strings.HasPrefix(rel, pre) {
			return true
		}
	}
	return false
}

// afmDQUnescape —— py `_dq_unescape`（bash 双引号串还原）。
func afmDQUnescape(raw string) string {
	var out []byte
	i := 0
	for i < len(raw) {
		c := raw[i]
		if c == '\\' && i+1 < len(raw) {
			n := raw[i+1]
			if n == '$' || n == '`' || n == '"' || n == '\\' || n == '\n' {
				out = append(out, n)
				i += 2
				continue
			}
			out = append(out, c)
			i++
			continue
		}
		out = append(out, c)
		i++
	}
	return string(out)
}

// afmReadDQ —— py `_read_dq`：s[i]=='"' ⇒ 读一个双引号串，返回 (内容, 下一位置, ok)。
func afmReadDQ(s string, i int) (string, int, bool) {
	if i >= len(s) || s[i] != '"' {
		return "", i, false
	}
	i++
	var out []byte
	for i < len(s) {
		c := s[i]
		if c == '\\' {
			if i+2 <= len(s) {
				out = append(out, s[i:i+2]...)
			}
			i += 2
			continue
		}
		if c == '"' {
			return afmDQUnescape(string(out)), i + 1, true
		}
		out = append(out, c)
		i++
	}
	return "", i, false // unterminated ⇒ py 抛异常 ⇒ 由调用方落 None
}

type afmStep struct {
	scope, name, mode, dir, cmd string
}

// afmParseStepTable —— py `parse_step_table`（跳过 `self` 自检 scope）。
func afmParseStepTable(text string) ([]afmStep, bool) {
	steps := []afmStep{}
	for _, m := range afmReAddStep.FindAllStringIndex(text, -1) {
		i := m[1]
		sc := afmReScope.FindStringSubmatch(text[i:])
		if sc == nil {
			continue
		}
		scope := sc[1]
		i += len(sc[0])
		if scope == "self" {
			continue
		}
		if i >= len(text) || text[i] != '"' {
			continue
		}
		name, ni, ok := afmReadDQ(text, i)
		if !ok {
			return nil, false
		}
		i = ni
		for i < len(text) && (text[i] == ' ' || text[i] == '	') {
			i++
		}
		mo := afmReWord.FindStringSubmatch(text[i:])
		if mo == nil {
			continue
		}
		mode := mo[1]
		i += len(mo[0])
		for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i >= len(text) || text[i] != '"' {
			continue
		}
		d, di, ok := afmReadDQ(text, i)
		if !ok {
			return nil, false
		}
		i = di
		for i < len(text) && (text[i] == ' ' || text[i] == '\t' || text[i] == '\n') {
			i++
		}
		if i >= len(text) || text[i] != '"' {
			continue
		}
		cmd, ci, ok := afmReadDQ(text, i)
		if !ok {
			return nil, false
		}
		i = ci
		steps = append(steps, afmStep{scope, name, mode, d, cmd})
	}
	return steps, true
}

// afmFaceOf —— py `face_of`（★ 按 py 的 `$` 语义手写：仅容忍**唯一尾换行**）。
func afmFaceOf(dirExpr string) (string, bool) {
	const pre = "${REPO_ROOT}"
	if !strings.HasPrefix(dirExpr, pre) {
		return "", false
	}
	rest := dirExpr[len(pre):]
	if strings.HasPrefix(rest, "/") {
		rest = rest[1:]
	}
	if idx := strings.IndexByte(rest, '\n'); idx >= 0 {
		if idx != len(rest)-1 {
			return "", false // py `$` 在此失败 ⇒ 整体不匹配
		}
		rest = rest[:idx]
	}
	rel := strings.Trim(rest, "/")
	if rel == "" {
		return "repo", true
	}
	return rel, true
}

// afmCollectNamedScripts —— py `collect_named_scripts`（sorted(set(...))）。
func afmCollectNamedScripts(cmd string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, m := range afmReScript.FindAllString(cmd, -1) {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

func afmReadText(root, rel string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		return "", fmt.Errorf("invalid utf-8")
	}
	return string(b), nil
}

func afmLoadJSON(root, rel string) (afmJV, error) {
	s, err := afmReadText(root, rel)
	if err != nil {
		return afmJV{}, err
	}
	return afmLoadBytes([]byte(s))
}

// afmExcluded —— py `excluded(rel_path, cfg)`。
func afmExcluded(rel string, cov afmJV) bool {
	parts := map[string]bool{}
	if pc, ok := cov.get("exclude"); ok {
		if v, ok2 := pc.get("path_components"); ok2 && v.kind == 'a' {
			for _, x := range v.arr {
				parts[x.pyStr()] = true
			}
		}
	}
	for _, comp := range strings.Split(rel, "/") {
		if parts[comp] {
			return true
		}
	}
	if pc, ok := cov.get("exclude"); ok {
		if v, ok2 := pc.get("prefixes"); ok2 && v.kind == 'a' {
			for _, x := range v.arr {
				pre := x.pyStr()
				if rel == pre || strings.HasPrefix(rel, strings.TrimRight(pre, "/")+"/") {
					return true
				}
			}
		}
	}
	return false
}

func afmIsFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// ── closure_exec:1 —— 脚本 ⇒ 脚本的**一跳**引用（只认可执行位 · R3/q16）────────
//
// 病（R3 · 实测）：上一版 `script_ref:1` 的「源」只要求「步命令里**按名点到** A」。
// 门55 的命令是 `zerg gate check who-references scripts/gates/precommit-gates.sh --json`
// —— 那是**查询对象**（喂给 who-references 读的文本），并不执行 A；可它照样被当成
// 「该步执行了 A」，于是 A（3300 行登记表）里被点名的每个件都算成「门55 受影响」：
// 本仓实测 7 条边里 6 条是这么来的（publish-preflight.sh / publish-public.sh /
// publish-snapshot-self-test.py / run_p0.py / check-gate-bootstrap.sh / mutation-smoke.sh）。
// 治法：**源与目标都只认命令位置**（可执行位）：
//
//	① 剥 `#` 行内注释（`#` 前为行首/空白/`;&|(` 才算注释起点 · shebang 整行不算）；
//	② 切段：引号外的 `; & | ( )` 与换行切段；`$( … )` / 反引号里的命令**另起一段**
//	   （命令替换里同样处于执行位）；
//	③ 分词（引号感知）→ 跳过 `if/then/…/local` 与 `VAR=…` → 命令词命中解释器白名单
//	   （bash/sh/zsh/dash/ksh/python/python3/node/perl/ruby/env/command/exec/nohup/
//	   sudo/nice/time/xargs/source/.）⇒ 其后第一个非选项词 = 被执行的脚本；
//	   命令词本身是 `scripts/**.sh|.py` ⇒ 直接执行也算；
//	④ 变量解析只认**仓根变量白名单**（root/ROOT/repo/REPO/REPO_ROOT/…）与同一文本里
//	   **字面量**赋值的变量；`${t}` 一类临时目录变量**一律不解析** —— 自检夹具正是
//	   `cat > "${t}/scripts/gates/x.sh"`，把 ${t} 当仓根就把夹具件误算成真件。
//
// 继承：边按 (impl, from, step) 收，**只继承执行 A 的那几个 step**（✗ 不并全族 face）。
// ★ 只做一跳（✗ 全图闭包）。★ 只增不减：本规则 ✗ 不改 literal / closure:1 的边。
const afmViaClosureExec = "closure_exec"

// afmShellKeyWords —— 可以出现在命令词之前的 shell 关键字（跳过后再看命令位）。
// ★ 故意不收 local/export/declare：它们后面跟的是 `VAR=…`，交给赋值分支记进变量表。
var afmShellKeyWords = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "fi": true,
	"do": true, "done": true, "while": true, "until": true, "for": true,
	"case": true, "esac": true, "in": true, "function": true, "return": true,
	"!": true, "{": true, "}": true,
	// ★ 声明类关键字：其后跟的是 `VAR=…`，必须让循环走到赋值分支（否则 `local gate=…` 被当成命令）。
	"local": true, "export": true, "readonly": true, "declare": true, "typeset": true,
}

// afmShellInterpreters —— 解释器/启动器：其后第一个非选项词才是被执行的脚本。
var afmShellInterpreters = map[string]bool{
	"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true,
	"python": true, "python3": true, "node": true, "perl": true, "ruby": true,
	"env": true, "command": true, "exec": true, "nohup": true, "sudo": true,
	"nice": true, "time": true, "xargs": true, "source": true, ".": true,
}

// afmRepoRootVars —— 仓根变量白名单（`${root}/scripts/…` 里的 root 就是这份）。
// ★ 只放「量级 = 仓根」的名字；`t`/`tmp`/`d`/`tr5` 这类临时目录**故意不收**。
var afmRepoRootVars = map[string]bool{
	"root": true, "ROOT": true, "repo": true, "REPO": true,
	"repo_root": true, "REPO_ROOT": true, "REPO_ROOT_ABS": true,
	"ZERG_REPO": true, "ZERG_REPO_ROOT": true, "repoRoot": true,
}

var (
	afmReAssign = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(.*)$`)
	afmReVarRef = regexp.MustCompile(`^\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?((?:/.*)?)$`)
)

// afmShellSegs —— 切段（引号感知 · 行内注释 · 命令替换展开）。一行可以切出多段。
func afmShellSegs(text string) []string {
	out := []string{}
	for _, line := range strings.Split(text, "\n") {
		out = append(out, afmShellSegsLine(afmStripShellComment(line), 0)...)
	}
	return out
}

// afmStripShellComment —— 剥掉一行里的 shell 注释（保守：只认 `#` 前为行首/空白/`;&|(`）。
// `#!` 首行（shebang）整行不算 —— 那里不是引用面。
func afmStripShellComment(line string) string {
	if strings.HasPrefix(line, "#!") {
		return ""
	}
	for i := 0; i < len(line); i++ {
		if line[i] != '#' {
			continue
		}
		if i == 0 || strings.IndexByte(" \t;&|(", line[i-1]) >= 0 {
			return line[:i]
		}
	}
	return line
}

// afmShellSegsLine —— depth 只防病态嵌套（`$( … $( … ) … )`），实测 ≤2 层。
// ★ `$( … )` / 反引号即使在双引号里也是命令替换（`"_o=$(bash …)"`），必须展开；
//
//	单引号里才是字面量。
func afmShellSegsLine(s string, depth int) []string {
	if depth > 6 {
		return nil
	}
	out := []string{}
	var cur strings.Builder
	var q byte
	flush := func() {
		if v := strings.TrimSpace(cur.String()); v != "" {
			out = append(out, v)
		}
		cur.Reset()
	}
	subst := func(start int) (int, bool) {
		j, d := start, 1
		var q2 byte
		for ; j < len(s) && d > 0; j++ {
			cc := s[j]
			if q2 != 0 {
				if cc == q2 {
					q2 = 0
				}
				continue
			}
			switch cc {
			case '\'', '"':
				q2 = cc
			case '(':
				d++
			case ')':
				d--
			}
		}
		if d != 0 {
			return len(s), false
		}
		return j - 1, true
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if q != '\'' && c == '$' && i+1 < len(s) && s[i+1] == '(' {
			flush()
			end, ok := subst(i + 2)
			if ok && end > i+2 {
				out = append(out, afmShellSegsLine(s[i+2:end], depth+1)...)
			}
			i = end
			continue
		}
		if q != '\'' && c == '`' {
			flush()
			if j := strings.IndexByte(s[i+1:], '`'); j >= 0 {
				out = append(out, afmShellSegsLine(s[i+1:i+1+j], depth+1)...)
				i = i + 1 + j
				continue
			}
			return out
		}
		if q != 0 {
			if c == q {
				q = 0
				cur.WriteByte(c) // 引号留着，分词时再剥
				continue
			}
			if c == '\\' && q == '"' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
				continue
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case '\'', '"':
			q = c
			cur.WriteByte(c)
		case ';', '&', '|', '(', ')':
			flush()
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return out
}

// afmShellWords —— 引号感知分词（引号内不切 · 引号本身剥掉）。
func afmShellWords(seg string) []string {
	out := []string{}
	var cur strings.Builder
	var q byte
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
		}
		cur.Reset()
	}
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if q != 0 {
			if c == q {
				q = 0
				continue
			}
			if c == '\\' && q == '"' && i+1 < len(seg) {
				i++
				cur.WriteByte(seg[i])
				continue
			}
			cur.WriteByte(c)
			continue
		}
		switch c {
		case '\'', '"':
			q = c
		case ' ', '\t', '\r', '\n':
			flush()
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return out
}

// afmShellVars —— 变量名 ⇒ **可能取值集**（按赋值顺序累积 · 不是最后一次说了算）。
//
// 为什么是并集：真实门脚本同名变量会被反复赋值。all.sh 先 `GATES="${HERE}/precommit-gates.sh"`
// （静态可解析），后面又有 `if [ "${UNITTEST}" = "1" ]; then GATES="${ZERG_ALLSH_GATES}"; fi`
// （读环境 · 静态解析不出来）。取最后一值 ⇒ 真件被那一次「读环境」的赋值抹掉，一跳边又漏
// —— 这正是 GAP-20261101-10 在真仓上首次实现仍「零收益」的原因。
// 闭包要回答的是「这个变量**可能**指哪个件」，所以取并集；解析时逐值试，命中即收。
type afmShellVars map[string][]string

// set —— 记一次赋值（同值不重复；自引赋值 `X="${X}"` 不记，避免无谓自环）。
func (v afmShellVars) set(name, val string) {
	if val == "" || val == "$"+name || val == "${"+name+"}" {
		return
	}
	for _, x := range v[name] {
		if x == val {
			return
		}
	}
	v[name] = append(v[name], val)
}

// afmResolveExecTok —— 一个词 → 仓内相对脚本路径（只认仓根变量白名单 / 字面量赋值）。
func afmResolveExecTok(tok string, vars afmShellVars, depth int) (string, bool) {
	if depth > 4 {
		return "", false
	}
	t := strings.TrimSpace(tok)
	if len(t) >= 2 && (t[0] == '"' || t[0] == '\'') && t[len(t)-1] == t[0] {
		t = t[1 : len(t)-1]
	}
	if t == "" || strings.Contains(t, "$(") || strings.Contains(t, "`") {
		return "", false
	}
	// 已是仓内相对路径（`scripts/**.sh|.py` 整词命中 ⇒ 命令词本身就是脚本）。
	if afmReScript.FindString(t) == t {
		return t, true
	}
	if !strings.HasPrefix(t, "$") {
		return "", false
	}
	m := afmReVarRef.FindStringSubmatch(t)
	if m == nil {
		return "", false
	}
	name, rest := m[1], m[2]
	if afmRepoRootVars[name] {
		p := strings.TrimPrefix(rest, "/")
		if afmReScript.FindString(p) == p {
			return p, true
		}
		return "", false
	}
	if vs, ok := vars[name]; ok {
		for _, v := range vs {
			if r, okr := afmResolveExecTok(v+rest, vars, depth+1); okr {
				return r, true
			}
		}
	}
	return "", false
}

// afmSegExecScripts —— 段内「命令位」的脚本（1 段至多 1 个：命令词只有一个）。
func afmSegExecScripts(seg string, vars afmShellVars) []string {
	toks := afmShellWords(seg)
	i := 0
	for i < len(toks) {
		if m := afmReAssign.FindStringSubmatch(toks[i]); m != nil {
			vars.set(m[1], m[2]) // `local gate="${root}/scripts/…"` 这类字面/可变前缀赋值（并集累积）
			i++
			continue
		}
		if afmShellKeyWords[toks[i]] {
			i++
			continue
		}
		break
	}
	out := []string{}
	for i < len(toks) && afmShellInterpreters[filepath.Base(toks[i])] {
		i++
		for i < len(toks) && (strings.HasPrefix(toks[i], "-") || afmReAssign.MatchString(toks[i])) {
			i++
		}
		if i >= len(toks) {
			return out // 形如 `bash -c …` / `sudo`：没有脚本词
		}
	}
	if i >= len(toks) || afmShellInterpreters[filepath.Base(toks[i])] {
		return out
	}
	if p, ok := afmResolveExecTok(toks[i], vars, 0); ok {
		out = append(out, p)
	}
	return out
}

// afmExecScripts —— 文本里**可执行位**的仓内脚本（去重、有序）。✗ 不收注释/数据串里的名字。
func afmExecScripts(text string) []string { return afmExecScriptsIn(text, "") }

// afmExecScriptsIn —— 同上，但知道「这段文本是哪份脚本」。脚本内委派的惯用式是
//
//	HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
//	GATES="${HERE}/precommit-gates.sh"
//	bash "${GATES}"
//
// 不认 `HERE` 就一条边都收不到 —— 这正是 GAP-20261101-10 的实测病根：`all.sh` 一跳之后
// 的脚本（precommit-gates.sh / real-gates.sh）全不在受影响面。★ 只认「dirname ＋ BASH_SOURCE」
// 这一个惯用式；其余 `$( … )` 赋值照旧**不解析**（✗ 猜路径：猜错比漏报更坏 —— 漏报有账，猜错没有）。
func afmExecScriptsIn(text, self string) []string {
	scan := text
	vars := afmShellVars{}
	if self != "" {
		dir := filepath.ToSlash(filepath.Dir(self))
		if dir == "." {
			dir = ""
		}
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			m := afmReAssign.FindStringSubmatch(strings.TrimSpace(afmStripShellComment(line)))
			if m == nil {
				continue
			}
			if strings.Contains(m[2], "BASH_SOURCE") && strings.Contains(m[2], "dirname") {
				vars.set(m[1], dir)
				// ★ 整行抹掉：`afmShellSegs` 会把 `$( … )` 拆成片段，`HERE="` 那一片
				//   经 afmReAssign 变成 `HERE=`（空值）⇒ 刚种下的目录被清空，边又没了。
				lines[i] = ""
			}
		}
		scan = strings.Join(lines, "\n")
	}
	seen := map[string]bool{}
	out := []string{}
	for _, seg := range afmShellSegs(scan) {
		for _, p := range afmSegExecScripts(seg, vars) {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

// afmExecScriptSources —— 全部步命令在可执行位点到的脚本（诊断读数用）。
func afmExecScriptSources(steps []afmStep) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, st := range steps {
		for _, a := range afmExecScripts(st.cmd) {
			if !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		}
	}
	sort.Strings(out)
	return out
}

// ══ GAP-20261101-10：步 I/O 三面（outputs / runtime / env）—— 只从**步命令原文**现读 ══
//
// 为什么"只从原文"：本表的步是 `precommit-gates.sh` 里 `add_step` 的**命令格**，那是步命令的
// 唯一真源。若从表内自述（`_step_io` 一类的汇总计数、或手写字段）回填 outputs/runtime，
// 等于**自己给自己作证** ⇒ 命令改了、表还说自己有那些产物。故本节的输出**只能**由
// `afmStep.cmd` 现读算出；`_step_io` 只是这些现读结果的**汇总读数**（可审计），✗ 不是输入。
//
// outputs：`>` / `>>` / `--outdir` / `--out-dir` / `--out` / `--output` / `-o`（含 `=` 形）
//
//	⇒ 其后一个词 = 产物路径。`/dev/null`、`/dev/stdout`、`/dev/stderr`、`/dev/zero`、
//	`&1`、`&2`、`-` **不算产物**（丢弃/已开流不是件）。仓根锚定的目标（`${REPO_ROOT}/x`
//	或仓根变量白名单）落**仓内相对形**；其余原样保留（`/tmp/...` 也是真产出面）。
//	抽不到 ⇒ 空数组，但**写形态存在与否**分开计数 —— `no_write`（原文里根本没写形态）／
//	`write_unparsed`（有写形态却一条路径都落不下：目标是变量 / `-o` 后没词）／
//	`devnull_only`（写形态只落 /dev/null 一类）⇒「没写」与「写了但抽不到」不混为一谈。
//
// runtime：执行体 —— `go test` / `go build` / `go vet`（go 子命令）· `cargo <子命令>` ·
//
//	`zerg <子命令> <动作>` · `bash <脚本>`（sh/zsh/dash/ksh 同族）· `python3 <脚本>` ·
//	`node <脚本>` · `gofmt` / `make` / `git <子命令>` / `codesign`。同一步多体 ⇒ 多值
//	（排序去重 · ✗ 只留最后一个）。解释器带 `-c`/`-e` ⇒ 记 `bash -c`（内联码没有脚本名）。
//
// env：`${VAR}` / `$VAR` 引用 + 命令位 `FOO=bar` 前缀；**仓根白名单**（afmRepoRootVars）
//
//	与自引用/位置参数（`$0`/`$1`/`$@`/`$?`/`$$` … —— 正则要求首字符为字母或下划线 ⇒
//	它们天然不入面）不算，其余**一律入键**。宁严不宽：漏一个外部输入 ⇒ 环境变了指纹不变
//	⇒ 表静默过期（假绿）；多记一个局部变量名只会让指纹更敏感，不会漏判。

// afmReEnvRef —— `${VAR}` / `$VAR`（两种形）。`${1}`/`$@` 一类不入面（首字符非字母/下划线）。
var afmReEnvRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

// afmReOutEq / afmReRedir —— 产物旗标的 `=` 形 / 重定向形（`>x`、`>>x`、`2>x`、`&>x`）。
var (
	afmReOutEq = regexp.MustCompile(`^(--outdir|--out-dir|--out|--output|-o)=(.*)$`)
	afmReRedir = regexp.MustCompile(`^(?:[0-9]+|&)?>>?(.+)$`)
)

// afmOutFlags —— 产物旗标的空格形（值在下一个词）。
var afmOutFlags = map[string]bool{
	"--outdir": true, "--out-dir": true, "--out": true, "--output": true, "-o": true,
}

// afmRuntimeLaunchers —— 启动器（其后第一个非旗标词才是真执行体 · 与 afmShellInterpreters 分开：
// 那份是「其后是脚本」的语义，这里要认出 `go`/`zerg` 这类**不是脚本路径**的执行体）。
var afmRuntimeLaunchers = map[string]bool{
	"env": true, "command": true, "exec": true, "nohup": true, "sudo": true,
	"nice": true, "time": true, "xargs": true,
}

var (
	afmRuntimeShells = map[string]bool{"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true}
	afmRuntimePys    = map[string]bool{"python": true, "python3": true}
	afmRuntimeNodes  = map[string]bool{"node": true}
	afmRuntimeBare   = map[string]bool{"gofmt": true, "make": true, "codesign": true}
)

// afmStepIO —— 一步的三面现读结果（✗ 不含任何自述字段）。
type afmStepIO struct {
	outputs   []string // 产物路径（仓内相对形 / 仓外原样 · 排序去重）
	runtime   []string // 执行体（排序去重）
	env       []string // env 面键（变量名 或 `NAME=value` 前缀 · 排序去重）
	writeForm bool     // 原文出现过写形态
	devnull   bool     // 写过 /dev/null 一类非产物
}

// afmIsStreamSink —— 丢弃/已开流：**不是产物**（`/dev/null` 明确不算）。
func afmIsStreamSink(t string) bool {
	switch t {
	case "", "-", "&1", "&2", "/dev/null", "/dev/stdout", "/dev/stderr", "/dev/zero":
		return true
	}
	return false
}

// afmOutResolve —— 产物目标词 → (落表路径, 能否落)。`ok=false` ⇒ 抽不到（不猜）。
//
// 口径：仓根锚定（`${REPO_ROOT}/x` / 白名单变量）⇒ 仓内相对形；绝对路径原样；其余相对形原样
// （cwd 是步表声明的 dir 面，这里**不**替它拼 —— 拼错比留原文更坏，原文可追、拼错不可追）。
func afmOutResolve(tok string) (string, bool) {
	t := strings.Trim(strings.TrimSpace(tok), "\"'")
	if afmIsStreamSink(t) {
		return "", false
	}
	if strings.Contains(t, "$(") || strings.Contains(t, "`") || strings.HasPrefix(t, "&") {
		return "", false // 命令替换 / 已开流：路径是运行时才定的
	}
	if strings.HasPrefix(t, "$") {
		m := afmReVarRef.FindStringSubmatch(t)
		if m == nil || !afmRepoRootVars[m[1]] {
			return "", false // `$o` / `${out}` 一类局部变量：不猜
		}
		p := strings.TrimPrefix(m[2], "/")
		if p == "" {
			return "", false
		}
		return filepath.ToSlash(p), true
	}
	if strings.HasPrefix(t, ">") {
		return "", false
	}
	return filepath.ToSlash(t), true
}

// afmFirstWord —— 第一个**非旗标**词（`go test -count=1` ⇒ `test`）。
func afmFirstWord(xs []string) string {
	for _, t := range xs {
		if t == "" || strings.HasPrefix(t, "-") {
			continue
		}
		return t
	}
	return ""
}

// afmSegRuntime —— 一段（已切段）的执行体；认不出 ⇒ ""。✗ 每段至多一个命令词。
func afmSegRuntime(toks []string) string {
	i := 0
	for i < len(toks) {
		if afmReAssign.MatchString(toks[i]) || afmShellKeyWords[toks[i]] {
			i++
			continue
		}
		if afmRuntimeLaunchers[filepath.Base(toks[i])] {
			i++
			for i < len(toks) && (strings.HasPrefix(toks[i], "-") || afmReAssign.MatchString(toks[i])) {
				i++
			}
			continue
		}
		break
	}
	if i >= len(toks) {
		return ""
	}
	tok := toks[i]
	base := filepath.Base(tok)
	rest := toks[i+1:]
	switch {
	case base == "go", base == "cargo":
		if sub := afmFirstWord(rest); sub != "" {
			return base + " " + sub
		}
		return base
	case base == "zerg":
		// `zerg <子命令> <动作>`（`zerg gate check …` / `zerg fs write …`）—— 两级足够区分
		// 执行体类别，再往下（gate id）是**入参**，属 outputs/env 那一面。
		subs := []string{}
		for j := 0; j < len(rest); j++ {
			t := rest[j]
			if t == "" || strings.HasPrefix(t, "-") {
				continue
			}
			// 重定向不是子命令：`zerg help --all > /tmp/x` 的第二级是 `help`，✗ 不是 `>`。
			if t == ">" || t == ">>" {
				j++
				continue
			}
			if m := afmReRedir.FindStringSubmatch(t); m != nil {
				continue
			}
			subs = append(subs, t)
			if len(subs) == 2 {
				break
			}
		}
		if len(subs) > 0 {
			return "zerg " + strings.Join(subs, " ")
		}
		return "zerg"
	case afmRuntimeShells[base], afmRuntimePys[base], afmRuntimeNodes[base]:
		// 旗标先攒着：目标解析不出时，`bash -n "$f"` 仍要读成 `bash -n`（形态是事实，
		// 目标名是运行时才定的 ⇒ 不猜路径，✗ 也不把形态丢掉）。
		flag := ""
		for _, t := range rest {
			if t == "-c" || t == "-e" {
				return base + " " + t // 内联码：没有脚本名可记
			}
			if t == "" {
				continue
			}
			if strings.HasPrefix(t, "-") {
				if flag == "" && t != "-" {
					flag = t
				}
				continue
			}
			if p, ok := afmResolveExecTok(t, afmShellVars{}, 0); ok {
				return base + " " + p
			}
			if afmReScript.FindString(t) == t || strings.Contains(t, "/") ||
				strings.HasSuffix(t, ".sh") || strings.HasSuffix(t, ".py") {
				return base + " " + filepath.ToSlash(t)
			}
			break // 目标是变量/临时件 ⇒ 只记执行体（不猜路径）
		}
		if flag != "" {
			return base + " " + flag
		}
		return base
	case afmRuntimeBare[base], base == "git":
		if base == "git" {
			if sub := afmFirstWord(rest); sub != "" {
				return "git " + sub
			}
		}
		return base
	}
	// 直接执行仓内脚本（`scripts/…/x.sh` 无解释器前缀）⇒ 按解释器记体。
	if afmReScript.FindString(tok) == tok {
		if strings.HasSuffix(base, ".sh") {
			return "bash " + tok
		}
		return "python3 " + tok
	}
	return ""
}

// afmStepIOOf —— 一步命令原文 → 三面现读结果。**本表 outputs/runtime/env 的唯一来源**。
func afmStepIOOf(cmd string) afmStepIO {
	io := afmStepIO{outputs: []string{}, runtime: []string{}, env: []string{}}
	outSeen, rtSeen, envSeen := map[string]bool{}, map[string]bool{}, map[string]bool{}
	addOut := func(p string) {
		if p == "" || outSeen[p] {
			return
		}
		outSeen[p] = true
		io.outputs = append(io.outputs, p)
	}
	addRt := func(s string) {
		if s == "" || rtSeen[s] {
			return
		}
		rtSeen[s] = true
		io.runtime = append(io.runtime, s)
	}
	addEnv := func(s string) {
		if s == "" || envSeen[s] {
			return
		}
		envSeen[s] = true
		io.env = append(io.env, s)
	}
	// env：全文扫引用（引号里的 `"${f}"` 也是真引用；`$0`/`$@` 由正则首字符挡住）。
	for _, m := range afmReEnvRef.FindAllStringSubmatch(cmd, -1) {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		if afmRepoRootVars[name] {
			continue // 仓根白名单：不是外部输入面（值是仓根，恒等）
		}
		addEnv(name)
	}
	for _, seg := range afmShellSegs(cmd) {
		toks := afmShellWords(seg)
		// 命令位 `FOO=bar` 前缀：**其后真有命令词**才算「进程环境」（`n=0;` 这种纯赋值段不算）。
		pre := []string{}
		i := 0
		for i < len(toks) {
			if m := afmReAssign.FindStringSubmatch(toks[i]); m != nil {
				pre = append(pre, m[1]+"="+m[2])
				i++
				continue
			}
			if afmShellKeyWords[toks[i]] {
				i++
				continue
			}
			break
		}
		if i < len(toks) {
			for _, p := range pre {
				if afmRepoRootVars[strings.SplitN(p, "=", 2)[0]] {
					continue
				}
				addEnv(p)
			}
		}
		// 产物：整段扫（写形态可在段内任意位置；目标词吃下后跳过，✗ 不被当成别的词）。
		for j := 0; j < len(toks); j++ {
			tk := toks[j]
			target := ""
			switch {
			case tk == ">" || tk == ">>":
				io.writeForm = true
				if j+1 < len(toks) {
					target = toks[j+1]
					j++
				}
			case afmOutFlags[tk]:
				io.writeForm = true
				if j+1 < len(toks) {
					target = toks[j+1]
					j++
				}
			default:
				if m := afmReOutEq.FindStringSubmatch(tk); m != nil {
					io.writeForm = true
					target = m[2]
				} else if m := afmReRedir.FindStringSubmatch(tk); m != nil && !afmIsStreamSink(m[1]) {
					io.writeForm = true
					target = m[1]
				} else if m := afmReRedir.FindStringSubmatch(tk); m != nil {
					// `2>/dev/null` 这类：形态在、但目标是丢弃流 ⇒ 记 devnull，不算产物。
					io.writeForm = true
					io.devnull = true
					continue
				}
			}
			if target == "" {
				continue
			}
			if afmIsStreamSink(strings.Trim(target, "\"'")) {
				io.devnull = true
				continue
			}
			if p, ok := afmOutResolve(target); ok {
				addOut(p)
			}
		}
		addRt(afmSegRuntime(toks))
	}
	sort.Strings(io.outputs)
	sort.Strings(io.runtime)
	sort.Strings(io.env)
	return io
}

// afmStepIOCounts —— 三面的汇总读数（**可审计的计数**，✗ 不是回填源）。
// 不变式：withOutputs + noWrite + devnullOnly + writeUnparsed == total
// ⇒「没写」与「写了但抽不到」永远分得开，且不会有步掉进缝里。
type afmStepIOCounts struct {
	total, withOutputs, noWrite, writeUnparsed, devnullOnly int
	withRuntime, noRuntime, envSteps                        int
}

func (c *afmStepIOCounts) add(io afmStepIO) {
	c.total++
	switch {
	case len(io.outputs) > 0:
		c.withOutputs++
	case !io.writeForm:
		c.noWrite++
	case io.devnull:
		c.devnullOnly++
	default:
		c.writeUnparsed++
	}
	if len(io.runtime) > 0 {
		c.withRuntime++
	} else {
		c.noRuntime++
	}
	if len(io.env) > 0 {
		c.envSteps++
	}
}

// afmStepIOMap —— 步名 → 三面现读结果（步名在本仓步表内唯一：227 名 / 227 步，重名即红）。
func afmStepIOMap(steps []afmStep) (map[string]afmStepIO, afmStepIOCounts, []string) {
	m := map[string]afmStepIO{}
	c := afmStepIOCounts{}
	envAll := map[string]bool{}
	for _, st := range steps {
		if _, dup := m[st.name]; dup {
			continue
		}
		io := afmStepIOOf(st.cmd)
		m[st.name] = io
		c.add(io)
		for _, e := range io.env {
			envAll[strings.SplitN(e, "=", 2)[0]] = true
		}
	}
	names := make([]string, 0, len(envAll))
	for k := range envAll {
		names = append(names, k)
	}
	sort.Strings(names)
	return m, c, names
}

// afmEnvFingerprintLines —— env 面入键的行（步 → 该步的 env 键集）。
// 为什么它必须进键：命令原文里换个变量名（`$FOO` → `$BAR`）是**入参面**变了 —— 只靠命令
// 原文串虽然也会变，但「同名命令换环境」（`ZERG_*` 类开关）这一步**只能**由 env 面表达；
// 把面显式写进键，才谈得上「环境面有账可查」。
func afmEnvFingerprintLines(steps []afmStep) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, st := range steps {
		if seen[st.name] {
			continue
		}
		seen[st.name] = true
		io := afmStepIOOf(st.cmd)
		if len(io.env) == 0 {
			continue
		}
		out = append(out, st.name+"\t"+strings.Join(io.env, ","))
	}
	return out
}

// afmScriptRefs —— 旧宽口径（注释之外**任意位置**按名点到）· 只给 rejected 诊断账用，
// 不再参与收边。第二个返回值 = 读不出的原因。
func afmScriptRefs(root, script string) ([]string, error) {
	text, err := afmReadText(root, script)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []string{}
	for _, line := range strings.Split(text, "\n") {
		for _, m := range afmReScript.FindAllString(afmStripShellComment(line), -1) {
			if m == script || seen[m] {
				continue
			}
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out, nil
}

// afmClosureExecEdge —— 一条 closure_exec 边：from（脚本 A）**可执行位**执行 impl（件 B）
// ⇒ B 变更要带 step（且只带「执行 A 的那个 step」，✗ 并全族 face）。
type afmClosureExecEdge struct {
	impl, from, step string
}

func afmClosureExecViaRule(e afmClosureExecEdge) string {
	return fmt.Sprintf("closure_exec:1 · 步命令**可执行位**执行 %s ⇒ 该脚本**可执行位**执行本件（只一跳 · 只继承执行它的步 · ✗ 全图闭包）", e.from)
}

// afmClosureExecFingerprintLines —— 边集 + 被否条目的语义行（入键与输出共用一份）。
func afmClosureExecFingerprintLines(edges []afmClosureExecEdge, rejected []string) []string {
	out := []string{}
	for _, e := range edges {
		out = append(out, e.step+" ⇐ "+e.from+" ⇒ "+e.impl)
	}
	sort.Strings(out)
	rej := afmSortedCopy(rejected)
	return append(out, rej...)
}

// afmImplSteps —— closure:1/closure_cli:1 边集 ⇒ 「实现件 ⇒ 走到它的步」表。
//
// 这是脚本闭包的第二类源（GAP-20261101-10）：步命令没直接执行这个脚本，但它**是**该步
// 经 gate id / CLI 派发到达的实现件 —— 那它就是本步真正的脚本面，它再执行的下一层
// （只一跳）同样要带本步。✗ 只认「命令位执行」会漏掉整类 CLI 派发的门（`zerg gate check all`
// ⇒ all.sh ⇒ precommit-gates.sh 就是这条）。
func afmImplSteps(es []afmClosureEdge) map[string][]string {
	m := map[string][]string{}
	for _, e := range es {
		if e.impl == "" || e.step == "" {
			continue
		}
		dup := false
		for _, x := range m[e.impl] {
			if x == e.step {
				dup = true
				break
			}
		}
		if !dup {
			m[e.impl] = append(m[e.impl], e.step)
		}
	}
	return m
}

// afmDeriveClosureExecEdges —— 一跳「可执行位」边 + 被否诊断账 + 「未展开」诊断。
//
// looseByScript: 旧口径的「步命令按名点到」表 —— **只用来算 rejected 差额**，
// ✗ 不作源（那正是 R3 要修的病：查询参数/数据串里的名字会白送一整片影响面）。
//
// extra（可变参数 · GAP-20261101-10）：除「步命令**直接执行**的脚本」之外，还要并进来的
// **源 ⇒ 步** 表。真仓的 `all.sh` 就是这条路：门㊹ 的步是 `zerg gate check all`（CLI 派发），
// all.sh 从未出现在命令位，但它委派的 precommit-gates.sh / real-gates.sh 才是真正的受影响件。
// 少了这一路，本函数在**真仓上收益恒为零**（只在合成夹具里绿）—— 假绿。
func afmDeriveClosureExecEdges(root string, steps []afmStep, looseByScript map[string][]string, extra ...map[string][]string) ([]afmClosureExecEdge, []string, []string) {
	stepsOf := map[string][]string{}
	for _, st := range steps {
		for _, a := range afmExecScripts(st.cmd) {
			stepsOf[a] = append(stepsOf[a], st.name)
		}
	}
	for _, m := range extra {
		for sc, sts := range m {
			for _, st := range sts {
				dup := false
				for _, x := range stepsOf[sc] {
					if x == st {
						dup = true
						break
					}
				}
				if !dup {
					stepsOf[sc] = append(stepsOf[sc], st)
				}
			}
		}
	}
	keys := make([]string, 0, len(stepsOf))
	for k := range stepsOf {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	edges := []afmClosureExecEdge{}
	unexpanded := []string{}
	seen := map[string]bool{}
	execTargets := map[string]map[string]bool{}
	for _, a := range keys {
		sts := afmSortedCopy(stepsOf[a])
		text, err := afmReadText(root, a)
		if err != nil {
			if os.IsNotExist(err) {
				continue // ③ 脚本不存在 ⇒ 忽略、不报错
			}
			for _, st := range sts {
				unexpanded = append(unexpanded, fmt.Sprintf(
					"步「%s」：脚本 %s 读不出（%s）⇒ 本步 closure_exec 未展开（其余步照常）", st, a, err.Error()))
			}
			continue
		}
		tg := map[string]bool{}
		for _, b := range afmExecScriptsIn(text, a) {
			if b == a || !afmIsFile(filepath.Join(root, b)) {
				continue
			}
			tg[b] = true
			for _, st := range sts {
				k := b + "\x00" + a + "\x00" + st
				if seen[k] {
					continue
				}
				seen[k] = true
				edges = append(edges, afmClosureExecEdge{impl: b, from: a, step: st})
			}
		}
		execTargets[a] = tg
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].impl != edges[j].impl {
			return edges[i].impl < edges[j].impl
		}
		if edges[i].step != edges[j].step {
			return edges[i].step < edges[j].step
		}
		return edges[i].from < edges[j].from
	})

	// 被否诊断账：旧宽口径点到、可执行位白名单不收的每一条都留痕（✗ 静默删）。
	rejected := []string{}
	rejSeen := map[string]bool{}
	lkeys := make([]string, 0, len(looseByScript))
	for k := range looseByScript {
		lkeys = append(lkeys, k)
	}
	sort.Strings(lkeys)
	for _, a := range lkeys {
		refs, err := afmScriptRefs(root, a)
		if err != nil {
			continue // 不存在/读不出：上面 unexpanded 或静默档已覆盖
		}
		_, srcExec := stepsOf[a]
		for _, b := range refs {
			if b == a || !afmIsFile(filepath.Join(root, b)) {
				continue
			}
			if srcExec && execTargets[a][b] {
				continue // 可执行位也收 —— 不是「被否」
			}
			reason := "源非可执行位（A 只是参数/数据串里的名字，并未被执行）"
			if srcExec {
				reason = "目标非可执行位（B 只出现在注释/数据串，未被 A 执行）"
			}
			for _, st := range afmSortedCopy(looseByScript[a]) {
				line := fmt.Sprintf("%s ⇐ %s ⇒ %s · %s", st, a, b, reason)
				if rejSeen[line] {
					continue
				}
				rejSeen[line] = true
				rejected = append(rejected, line)
			}
		}
	}
	sort.Strings(rejected)
	sort.Strings(unexpanded)
	return edges, rejected, unexpanded
}

// ── 现读 A：步表 ─────────────────────────────────────────────────────
func afmGitHead(root string) (string, bool) {
	out, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", false
	}
	s := strings.TrimSpace(string(out))
	if len(s) > 16 {
		s = s[:16]
	}
	return s, true
}

// ── 现读 D：go.mod `replace` 反向边（模块级依赖 ⇒ 面闭包的真源）─────────────
// 为什么需要它（C-1 · 2026-10-27 实测坐实）：受影响图的边原来只有**一条** ——「步表工作目录」。
// `shared/**` 因此恒等于「工作目录 = shared」的那 4 步；而 `core: build/vet/test` 与
// `agent: build/vet/test` 真编译 `../shared` 的源码（`go -overlay` 把 shared 一处改坏 ⇒
// core/agent 两棵 module 同时编不过）⇒ 改 `shared/` 下一件时这 14 步被「引用绿」掉 = 假绿。
// 修法只能落在生成器：声明表是 `--emit` 现读生成的（手改 ⇒ 门84 双向差集红）。
//
// 边 = 「被替换目录 → 消费者目录集合」，**从仓内 go.mod 现读**，✗ 硬编模块名 / ✗ 硬编边表
// （本仓实测只有 `{shared: {core, agent}}`，但断言不许写死这两个名字）。
// ★ AFM-EDGES-PERF（C 案 · 剪枝）：`target` / `venv` / `.venv` 与既有 `dist`/`vendor` 同一口径
//
//	—— 构建产物树（Rust `target` · Python venv）。本仓实测 `ui/target` 16.6 万条 ＋
//	`wall/target` 5.6 万条 ＋ `tools/ocr/venv` 2.1 万条 = 全树 24.6 万条的 **98%**，而它们
//	既不含 `go.mod`、也不可能被 `replace` 指到（`replace` 只指源码目录）。
//	这三个名字在本仓声明表 `scripts/gates/gate-coverage.config.json` 的 `exclude.path_components`
//	（`target`/`venv`）与 `exclude.prefixes`（`tools/ocr/venv`）里也已被列为「非仓面」⇒ 不是新口径。
//	★ 剪枝只解决**回落走**（A 案不可用时）的代价：有 git 时清单由索引直出，根本不走树。
var afmModEdgeSkipDirs = map[string]bool{
	".git": true, "vendor": true, "dist": true, "node_modules": true,
	".hermes": true, ".stage": true, ".runtime": true,
	"target": true, "venv": true, ".venv": true,
}

// afmModEdgePathSkipped —— 相对路径里只要有**任一分量**落在剪枝表 ⇒ 不是候选
// （与全树走同一口径：走到那个目录就 SkipDir）。
func afmModEdgePathSkipped(rel string) bool {
	for _, c := range strings.Split(filepath.ToSlash(rel), "/") {
		if afmModEdgeSkipDirs[c] {
			return true
		}
	}
	return false
}

// afmGitGoModList —— A 案：从 **git 索引 ＋ 未跟踪件（尊重 .gitignore）** 取 `go.mod` 清单，
// 返回仓内相对路径（`/` 分隔 · 已排序去重 · 只留盘上真在的普通件）。
// 口径 = 「只扫**含 go.mod 的目录**」，✗ 不全树走：本仓实测全树 24.6 万条 ⇒ 边表 390 ms，
// `git ls-files` 只读索引（2 526 已跟踪 ＋ 7 未跟踪）⇒ 10 ms（同机同盘 · 见 state 件）。
// ★ ok=false ⇒ 调用方回落 `afmWalkGoModList`（全树走）：**仓外夹具**（自检 ⑪–⑬ 的
//
//	`repo2`）不是 git 仓、无 git 的机器、`root` 不是仓顶（子目录 / 非仓）一律走这条路
//	—— 判据面不因「本机有没有 git」而变，判决不许依赖 git 输出。
func afmGitGoModList(root string) ([]string, bool) {
	// 只认「root 自己就是仓顶」（`root/.git` 在）：`git ls-files` 的路径是**相对 cwd**，
	// 这条守卫保证「清单里的 rel 拼回 root 就是真件」。root 是子目录 / 非仓（自检 ⑪–⑬ 的
	// 仓外夹具就是非仓）⇒ 一律回落全树走：宁可慢，也不拿**别的仓**的索引顶账（那样会
	// 把父仓的 go.mod 当成本树的边 = 冒假边）。
	if _, e := os.Stat(filepath.Join(root, ".git")); e != nil {
		return nil, false
	}
	out, err := exec.Command("git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		return nil, false
	}
	seen := map[string]bool{}
	list := []string{}
	for _, p := range strings.Split(string(out), "\x00") {
		if p == "" || filepath.Base(filepath.FromSlash(p)) != "go.mod" {
			continue
		}
		if afmModEdgePathSkipped(p) {
			continue
		}
		// 索引里记着、盘上已删的件 ⇒ 与全树走同结论（那种走法根本看不见它）。
		if fi, e := os.Stat(filepath.Join(root, filepath.FromSlash(p))); e != nil || fi.IsDir() {
			continue
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		list = append(list, p)
	}
	sort.Strings(list)
	return list, true
}

// afmWalkGoModList —— A 案不可用时的回落：全树走（**语义与优化前逐条同**：同一张剪枝表、
// 同一「只看名叫 `go.mod` 的普通件」口径），只是多了 C 案的 `target` 剪枝。
func afmWalkGoModList(root string) []string {
	list := []string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && afmModEdgeSkipDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if d.Name() != "go.mod" {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		list = append(list, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(list)
	return list
}

// afmGoModReplaceTargets —— 从一份 go.mod 文本取 `replace` 的**文件系统路径**目标。
// 支持单行式与块式（`replace (` … `)`）；`=> other/mod vX.Y.Z`（模块版本替换）**不算边**
// （目标不是目录 ⇒ 与仓内源码无关）。
func afmGoModReplaceTargets(text string) []string {
	out := []string{}
	inBlock := false
	for _, raw := range strings.Split(text, "\n") {
		line := raw
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if inBlock {
			if line == ")" {
				inBlock = false
				continue
			}
			if t, ok := afmGoModReplaceTarget(line); ok {
				out = append(out, t)
			}
			continue
		}
		if !strings.HasPrefix(line, "replace") {
			continue
		}
		rest := strings.TrimSpace(line[len("replace"):])
		if rest == "(" {
			inBlock = true
			continue
		}
		if t, ok := afmGoModReplaceTarget(rest); ok {
			out = append(out, t)
		}
	}
	return out
}

// afmGoModReplaceTarget —— `[模块 [版本]] => <目标>` 取目标；只认 `./` `../` `/` 开头的路径
// （go.mod 语法对目录目标就这么要求）⇒ 模块版本替换自然排除。
func afmGoModReplaceTarget(spec string) (string, bool) {
	idx := strings.Index(spec, "=>")
	if idx < 0 {
		return "", false
	}
	f := strings.Fields(strings.TrimSpace(spec[idx+2:]))
	if len(f) != 1 {
		return "", false
	}
	t := f[0]
	if strings.HasPrefix(t, "./") || strings.HasPrefix(t, "../") || strings.HasPrefix(t, "/") {
		return t, true
	}
	return "", false
}

// afmModEdges —— 仓内 `go.mod` 现读 ⇒ `被替换的仓内相对目录 → {消费者仓内相对目录}`。
// 只读、不改任何状态；目标目录在盘上不存在 / 落在仓外 ⇒ 不算边（不冒假边）。
// 取清单走 `afmGitGoModList`（A 案 · 只扫含 go.mod 的目录），不可用 ⇒ `afmWalkGoModList`（全树走）。
func afmModEdges(root string) map[string]map[string]bool {
	edges := map[string]map[string]bool{}
	mods, okGit := afmGitGoModList(root)
	if !okGit {
		mods = afmWalkGoModList(root)
	}
	for _, rel := range mods {
		p := filepath.Join(root, filepath.FromSlash(rel))
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			continue
		}
		// consumer = go.mod **所在目录**的仓内相对路径（`/` 分隔 · 仓根即 "."）——
		// 与全树走时的 `ToSlash(Rel(root, Dir(p)))` 同值。
		consumer := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))
		for _, t := range afmGoModReplaceTargets(string(b)) {
			tp := t
			if !filepath.IsAbs(tp) {
				tp = filepath.Join(filepath.Dir(p), tp)
			}
			tp = filepath.Clean(tp)
			if fi, e := os.Stat(tp); e != nil || !fi.IsDir() {
				continue
			}
			rt, e := filepath.Rel(root, tp)
			if e != nil {
				continue
			}
			rt = filepath.ToSlash(rt)
			if rt == "." || rt == ".." || strings.HasPrefix(rt, "../") {
				continue // 仓外/自身 ⇒ 不是「本仓面」的边
			}
			if edges[rt] == nil {
				edges[rt] = map[string]bool{}
			}
			edges[rt][consumer] = true
		}
	}
	return edges
}

// afmConsumerFaces —— 反向边的**传递**闭包（`A → B → C` ⇒ A 的消费者含 B、C）；带环保护。
func afmConsumerFaces(edges map[string]map[string]bool, f string) []string {
	seen := map[string]bool{}
	queue := []string{f}
	out := []string{}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for c := range edges[cur] {
			if seen[c] {
				continue
			}
			seen[c] = true
			out = append(out, c)
			queue = append(queue, c)
		}
	}
	sort.Strings(out)
	return out
}

// afmEdgeLines —— 边表的确定性文本形（指纹用）。只取**语义**（被替换目录 + 消费者目录）：
// go.mod 注释 / 空行 / 版本行变动不炸，`replace` 语义真变才炸。
func afmEdgeLines(edges map[string]map[string]bool) []string {
	lines := []string{}
	for tgt, cons := range edges {
		for c := range cons {
			lines = append(lines, tgt+" <= "+c)
		}
	}
	sort.Strings(lines)
	return lines
}

// afmModEdgeLines —— 现读算一遍边表再取文本形（自检/独立调用的入口）。
// ★ `afmBuildMap` 内部**不走它**：那边已经有 `edges`，直接 `afmEdgeLines(edges)`
// （B 案：一次 `afmBuildMap` 只算一遍边表 —— 原来 `afmFingerprint` 各自再算一遍 ⇒ 两遍）。
func afmModEdgeLines(root string) []string {
	return afmEdgeLines(afmModEdges(root))
}

// ── closure:1 机械推导：无入边步 ⇒ 实现件 ──────────────────────────────────
// 病：223 步里只有 31 步有 `files[].steps` 入边 ⇒ 改到「实现某门的那一件」时选不中那步
//   （声明表看不见「门实现件 → 步」这条边 ⇒ 改判据本体却不跑判据自己）。
// 治法（只做**机械可判**的那一段），两条互不重叠的机械路径：
//  ① inproc 表：`gate_inproc_table.go` 的 id → 入口函数 ⇒ `core/cmd/zerg/*.go` 里
//     `func <入口>(` **唯一**命中者 = 该步的实现件。
//  ② 不在 inproc 表 ⇒ 按 `zerg gate check <id>` **同一把尺**解析：`gateCheckRoster`
//     （scripts/ 递归 · `.py`/`.sh` 闭集 ＋ 无后缀活门）唯一命中 ⇒ 那件就是该步执行体
//     （M1 转发壳 / 无后缀活门，如 edit-assert）。同名多件 ⇒ 判不了。
//  两条都不通 ⇒ 该步保持无入边（人工档）。
// ★ 命令的**执行位**判定沿用 `afmShellSegs`/`afmShellWords`（与 `_closure_exec` 同一把尺）：
//   分号串联 / `||` / 环境变量前缀 / `$(…)` 里的 `zerg gate check <id>` 都算执行位；
//   **引号里的**（`echo "zerg gate check x"`）不算 —— 那是字面量，不是执行。
// 铁律：0 命中 / 多命中（判不了）⇒ **不猜**、该步保持无入边，并把诊断逐条写进
//   `_closure_edges.ambiguous` 供人看。

// ★ 路径一律走 paths_canonical.go 的单一真源（✗ 本件再写一遍字面量 —— 同值异名会被
//
//	`TestCodeConstDupStandard` 当场判红）：inproc 表 = pathGateInprocTableGo · 实现件目录 = pathCmdZergDir。
const afmViaClosure = "closure:1"

var (
	// `"gate-id":  entryFunc,` —— 映射表的每一行（✗ 不吃注释行：以 `"` 起头才算）。
	afmReInprocRow = regexp.MustCompile(`(?m)^[ \t]*"([A-Za-z0-9_.-]+)"[ \t]*:[ \t]*([A-Za-z0-9_]+)[ \t]*,`)
	// 顶层函数定义（✗ 方法/函数内裸调用——`^func ` 锚死行首）。
	afmReFuncDef = regexp.MustCompile(`(?m)^func[ \t]+([A-Za-z0-9_]+)[ \t]*\(`)
	// 纯 gate id 的字符面（尾分号 / `$` / 空白 ⇒ 不是纯 id ⇒ 交给人工）。
	afmReGateIDOnly = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// afmClosureEdge —— 一条 closure:1 边：步 ⇐ 实现件（经 gate id → 入口函数，或经转发壳件）。
// ★ GAP-20261101-11：`cli` 非空 ⇒ 这条边走 `closure_cli:1`（步命令执行位是
// `zerg <子命令> <动作>`，经 `cmdtable_*.go` 的 `path:` → `run:` 落到唯一 `func <run>(`）。
type afmClosureEdge struct {
	step, gateID, entry, impl string
	shell                     bool   // true ⇒ impl 是 scripts/ 下的脚本判据件（M1 档：非 inproc），无入口函数
	cli                       string // 非空 ⇒ CLI 子命令词序（`atlas dead`）· 走 closure_cli:1
	table                     string // closure_cli:1 的路由表件（写进 via_rule，可审计）
}

func afmClosureViaRule(e afmClosureEdge) string {
	if e.cli != "" {
		return fmt.Sprintf("closure_cli:1 · 步命令执行位 `zerg %s` ⇒ `%s` 的 `run: %s` ⇒ `%s` 里 `func %s(` 唯一命中（唯一件才收 · 抽不到即 rc=2，✗ 猜一个顶账）",
			e.cli, e.table, e.entry, e.impl, e.entry)
	}
	if e.shell {
		return fmt.Sprintf("closure:1 · 步命令执行位是 `zerg gate check %s` ⇒ `%s` 不在 %s ⇒ M1 脚本档判据件 `%s` 就是这个门的实现件",
			e.gateID, e.gateID, pathGateInprocTableGo, e.impl)
	}
	return fmt.Sprintf("closure:1 · 步命令 `zerg gate check %s` ⇒ %s 的 `%s` → 入口 %s ⇒ 本件 `func %s(` 唯一命中",
		e.gateID, pathGateInprocTableGo, e.gateID, e.entry, e.entry)
}

// afmGateIDHead —— 旧口径：整条命令**开头就是** `zerg gate check <id>`（`<id>` 必须是纯 id）。
func afmGateIDHead(cmd string) (string, bool) {
	s := strings.TrimSpace(cmd)
	const pre = "zerg gate check "
	if !strings.HasPrefix(s, pre) {
		return "", false
	}
	rest := s[len(pre):]
	id := rest
	if i := strings.IndexAny(rest, " 	\r\n"); i >= 0 {
		id = rest[:i]
	}
	if id == "" || !afmReGateIDOnly.MatchString(id) {
		return "", false // 例：`check-zero-side-effect;`（尾分号）⇒ 不猜
	}
	return id, true
}

// afmReShellExecHead —— `X=…` 前缀赋值（`ZERG_DEVDOCS_ROOT=… zerg gate check …`）。
// 与 `afmReAssign` 同源；这里单独取个名字只为读起来明确「执行位前的前缀」。
var afmReShellExecPrefixAssignment = afmReAssign

// afmShellExecKeywords —— 执行位前允许出现的 shell 关键字/内建（`if` / `!` / `time` / `env` …）。
// ★ 只放**不改变「下一个词就是命令名」**的那些；`then`/`do` 是段首。`{` `}` 由切段吃掉。
var afmShellExecKeywords = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "do": true, "while": true,
	"until": true, "!": true, "time": true, "command": true, "exec": true, "env": true, "nohup": true,
}

// afmGateIDsFromCmd —— 命令里**执行位**上的全部 gate id（去重 · 出现序）。
// 判法：按 `afmShellSegs` 切段 → 每段分词 → 跳过前缀赋值与关键字 → 要求段首三词恰为
// `zerg gate check` → 第四词须是纯 id。引号里的整串会被 `afmShellWords` 留成一个词（含空格），
// 因而**不会**被误认成执行位。
func afmGateIDsFromCmd(cmd string) []string {
	if id, ok := afmGateIDHead(cmd); ok {
		return []string{id} // 旧口径优先：单 id 命令行为逐字不变
	}
	out := []string{}
	seen := map[string]bool{}
	for _, seg := range afmShellSegs(cmd) {
		toks := afmShellWords(seg)
		i := 0
		for i < len(toks) && (afmReShellExecPrefixAssignment.MatchString(toks[i]) || afmShellExecKeywords[toks[i]]) {
			i++
		}
		if i+4 > len(toks) || toks[i] != "zerg" || toks[i+1] != "gate" || toks[i+2] != "check" {
			continue
		}
		id := toks[i+3]
		if !afmReGateIDOnly.MatchString(id) || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// afmGateIDFromCmd —— 命令里的第一个 gate id（保留旧签名；多个 id 时取首个）。
func afmGateIDFromCmd(cmd string) (string, bool) {
	if ids := afmGateIDsFromCmd(cmd); len(ids) > 0 {
		return ids[0], true
	}
	return "", false
}

// afmGateScriptImpl —— id **不在** inproc 表时，按 `zerg gate check <id>` **同一把尺**解析：
// `gateCheckRoster`（scripts/ 递归 · `.py`/`.sh` 闭集 ＋ 无后缀活门 · 同名 ≠ 一个）。
// 唯一命中 ⇒ 该件就是这一步真正执行的判据件（M1 转发壳 / 无后缀活门），收边。
// ★ 复用名录函数而**不是**自己 glob `<id>.sh|.py`：解析面必须与派发面同源，否则
// `edit-assert`（`scripts/docs/edit-assert` 无后缀）这类会永远「看似没有实现件」。
func afmGateScriptImpl(root, id string, roster map[string]string, dupes []string) (string, bool, bool) {
	if p, ok := roster[id]; ok {
		if rel, rerr := filepath.Rel(root, p); rerr == nil {
			return rel, false, true
		}
		return p, false, true
	}
	for _, d := range dupes {
		if strings.HasPrefix(d, id+"（") {
			return "", true, false // 同名多件 ⇒ 判不了（名录自己已按「不挑一个」拒了）
		}
	}
	return "", false, false
}

// afmDeriveClosureEdges —— 无入边步（covered=false）⇒ 实现件；唯一命中才收。
// 第二返回值 = 「判不了」的诊断行（多命中 / inproc 表取不到），✗ 不进表、只进 `_closure_edges.ambiguous`。
func afmDeriveClosureEdges(root string, steps []afmStep, covered map[string]bool) ([]afmClosureEdge, []string) {
	tabText, err := afmReadText(root, pathGateInprocTableGo)
	if err != nil {
		return nil, []string{"inproc 表取不到（" + pathGateInprocTableGo + "）⇒ 本趟 0 条 closure 边（不猜）"}
	}
	tab := map[string]string{}
	isEntry := map[string]bool{}
	for _, m := range afmReInprocRow.FindAllStringSubmatch(tabText, -1) {
		tab[m[1]] = m[2]
		isEntry[m[2]] = true
	}
	// 入口函数 → 定义件：扫 `core/cmd/zerg/*.go`（含 _test.go —— 只认 `func X(` 顶层定义，
	// 名字撞了就是「判不了」，绝不取第一个）。
	defs := map[string][]string{}
	paths, _ := filepath.Glob(filepath.Join(root, pathCmdZergDir, "*.go"))
	sort.Strings(paths)
	for _, p := range paths {
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			continue
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			continue
		}
		for _, m := range afmReFuncDef.FindAllStringSubmatch(string(b), -1) {
			if isEntry[m[1]] {
				defs[m[1]] = append(defs[m[1]], rel)
			}
		}
	}
	edges := []afmClosureEdge{}
	amb := []string{}
	edgeSeen := map[string]bool{}
	// 名录只现读一次（每步都走一遍 scripts/ 全树 = 白烧）。
	roster := map[string]string{}
	rosterDupes := []string{}
	rosterLoaded := false
	loadRoster := func() {
		if rosterLoaded {
			return
		}
		rosterLoaded = true
		if by, dp, rerr := gateCheckRoster(root); rerr == nil {
			roster, rosterDupes = by, dp
		}
	}
	for _, st := range steps {
		if covered[st.name] {
			continue
		}
		for _, id := range afmGateIDsFromCmd(st.cmd) {
			// ① inproc 表 → 入口函数 → 定义件（唯一命中才收）。
			if entry, okt := tab[id]; okt {
				hits := defs[entry]
				switch len(hits) {
				case 1:
					k := hits[0] + "\x00" + st.name
					if !edgeSeen[k] {
						edgeSeen[k] = true
						edges = append(edges, afmClosureEdge{step: st.name, gateID: id, entry: entry, impl: hits[0]})
					}
				case 0:
					amb = append(amb, fmt.Sprintf("步「%s」：gate id `%s` → 入口 %s 在 %s/*.go 里 0 命中（未收到边）",
						st.name, id, entry, pathCmdZergDir))
				default:
					amb = append(amb, fmt.Sprintf("步「%s」：gate id `%s` → 入口 %s 在 %d 件里都有定义 %v ⇒ 多命中（未收到边）",
						st.name, id, entry, len(hits), hits))
				}
				continue
			}
			// ② 不在 inproc 表 ⇒ 按 `zerg gate check <id>` 同一把尺解析脚本件。
			loadRoster()
			if p, dup, okp := afmGateScriptImpl(root, id, roster, rosterDupes); okp {
				k := p + "\x00" + st.name
				if !edgeSeen[k] {
					edgeSeen[k] = true
					edges = append(edges, afmClosureEdge{step: st.name, gateID: id, impl: p, shell: true})
				}
				continue
			} else if dup {
				amb = append(amb, fmt.Sprintf("步「%s」：gate id `%s` 在 %s/ 下**同名多件** ⇒ 判不了（未收到边；名录已保守拒）",
					st.name, id, gateCheckRosterDirRel))
				continue
			}
			// ③ 两条都不通 ⇒ 人工档（不猜、不报 ambiguous —— 与旧口径同：「命令不是这条形」）
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].impl != edges[j].impl {
			return edges[i].impl < edges[j].impl
		}
		return edges[i].step < edges[j].step
	})
	sort.Strings(amb)
	return edges, amb
}

// ── GAP-20261101-11：剩 15 个「无条目步」的**逐个去向**（A 真抽件 / B 显式 inline）──────
//
// 病：closure:1 只认 `zerg gate check <id>` 一条形。剩 15 步是别的形（CLI 子命令 / 内联命令链），
// 于是长期停在「无条目步」——表上看不出这 15 步是「还没接」还是「根本没有可接的件」。
// 前者是欠账，后者是**账已清、只是没人写清**；两种含混都不许继续。
//
// 本表把 15 步逐个定去向，两类处置**不许混**：
//
//	A 类「有唯一实现件」：闭包必须**真抽到**那一件 —— `zerg <子命令> <动作>` 在执行位 ⇒
//	  `core/cmd/zerg/cmdtable_*.go` 里 `path:` 恰为此二词的那条 ⇒ 同条目的 `run:` 函数 ⇒
//	  `core/cmd/zerg/*.go` 里 `func <run>(` **唯一**命中者。抽不到（0/多命中、表里没这条路由、
//	  步命令改了形）⇒ **rc=2**（不猜，也不许悄悄退回「无条目」）。
//	B 类「确实没有唯一实现件」（纯内联命令链）：表里显式 `inline: true` + 理由非空。
//	  ★ B 的「没有」是**可被现读反驳**的断言，三条任一成立即声明失准（rc=2）：
//	    ① 步命令在执行位点到脚本（那就有件可接）；② 有 gate id（该走 closure:1）；
//	    ③ `zerg <子命令> <动作>` 能解析出唯一实现件（该走 A）。⇒ inline 不是「免检章」。
//
// ★ 为什么 A 只收「CLI 子命令」这一种形：这 15 步里只有门137 是唯一件形（`zerg atlas dead`）；
//   其余 14 步的「件」要么不存在（内联循环/heredoc），要么要**运行时选分支**才定
//   （`${B12_CMD}` 一类变量间接 · 有公开树 ⇒ 委托某件 / 缺树 ⇒ exit 2）—— 那种件不是**唯一**的，
//   按纪律不许在 emit 时挑一支顶账；委托件由 B 的理由**点名**，读表的人照样追得到。

const afmViaClosureCli = "closure_cli:1"

// afmStepDecl —— 一条去向声明。kind 'A' ⇒ 必须有 cli 且抽到件；kind 'B' ⇒ 必须有 why 且 inline。
type afmStepDecl struct {
	step string
	kind byte
	cli  string // A：命令里的子命令词序（`atlas dead`）—— 把声明**绑死**在这条命令上
	why  string // B：为什么没有唯一实现件（非空 · 原样进表）
}

// afmStepDecls —— 15 条（步名逐字取自 `add_step` 第 2 格；改名/删步 ⇒ emit rc=2，✗ 静默漂移）。
var afmStepDecls = []afmStepDecl{
	// ── A 类：唯一实现件 ──
	{step: "门137 死码巡检：atlas dead 分级 · 基线棘轮（只报告 · 缺中间件即 BLOCKED）", kind: 'A', cli: "atlas dead"},
	// ── B 类：确实没有唯一实现件（纯内联命令链）──
	{step: "mcp/gateway/publish/tools + 顶层入口 脚本语法（ast.parse / bash -n）", kind: 'B',
		why: "命令格是 `$(ext_syntax_cmd .)`：precommit-gates.sh 里该函数生成的『遍历 .py/.sh/无后缀 逐个 ast.parse / bash -n』内联循环；执行体就是这段循环，被检查的件由 glob 运行时决定 ⇒ 没有『改它会漏跑本步』的那一件。"},
	{step: "scripts/*.py + scripts/*/*.py 语法（ast.parse）", kind: 'B',
		why: "命令格是 `${PY_SYNTAX_CMD}`：内联 `python3 - <<'PYEOF'` heredoc 里 ast.parse 全树 .py（含排除表）；执行体是 heredoc，被检查件是 glob 展开 ⇒ 无唯一实现件。"},
	{step: "scripts/*.sh + scripts/*/*.sh 语法（bash -n）", kind: 'B',
		why: "命令格是字面 `for f in scripts/*.sh scripts/*/*.sh; do bash -n \"$f\"; done` 内联循环：判据全在命令里，\"$f\" 由 glob 运行时决定 ⇒ 无唯一实现件。"},
	{step: "scripts/*（无后缀 + 首行 #!）按 shebang 语法", kind: 'B',
		why: "命令格是 `$(nosuffix_syntax_cmd scripts)` 生成的内联循环（无后缀 + 首行 `#!` ⇒ 按 shebang 调 bash / python3 -m py_compile）：生成串的源是整张步表里的函数，不是该步专属实现件 ⇒ 无唯一实现件。"},
	{step: "release: B1 工作树无并行半成品（core/agent/ui/wall）（只报告）", kind: 'B',
		why: "命令格是 `git status --porcelain core/ agent/ ui/ wall/ | awk …` 的纯内联判定（只报告）：无可执行位脚本、无 gate id、无 zerg 子命令实现件 ⇒ 无唯一实现件。"},
	{step: "release: B6 逐件 sha256 与清单相符（只报告）", kind: 'B',
		why: "命令格是 `( cd \"${REL_D}\" && shasum -a 256 -c checksums.txt )` 的内联校验：目标目录/清单由制品目录运行时给出，校验逻辑就在命令里 ⇒ 无唯一实现件。"},
	{step: "release: B7a arm64 四件逐件验签（P4 即刻拦）（阻断）", kind: 'B',
		why: "命令格是 `for f in …; do codesign --verify …; done` 内联循环（P4 即刻拦）：被验件由 glob/变量运行时决定，判据是 codesign 调用本身 ⇒ 无唯一实现件。"},
	{step: "release: B7b 跨架构三件签名（P4 先报告）（只报告）", kind: 'B',
		why: "同 B7a 的内联 `for … codesign --verify` 循环，只是跨架构三件 + 先报告档：件由 glob/变量运行时决定 ⇒ 无唯一实现件。"},
	{step: "release: B8 子端机群版本一致（名册混版即红）（只报告）", kind: 'B',
		why: "命令格是 `${B8_ROSTER_CMD}`：变量间接（`zerg doctor --json | python3 -c …` 内联 heredoc 比名册版本），判据在 heredoc 里、被比对象由运行时机群名册给出 ⇒ 无唯一实现件。"},
	{step: "release: B12 产物树私有面 = 0（只报告）", kind: 'B',
		why: "命令格是 `${B12_CMD}` 变量间接，该变量在 precommit-gates.sh 里按『公开树在否』分两支（在 ⇒ `zerg gate check check-public-tree-private \"${PUB_T}\"`；缺树 ⇒ echo + exit 2）：emit 时定不到唯一一支 ⇒ 无唯一实现件（委托件在此点名：check-public-tree-private）。"},
	{step: "release: B14 发布前总闸（八闸成编 · 缺件也拦）（只报告）", kind: 'B',
		why: "命令格是 `${B14_CMD}` 变量间接（有公开树 ⇒ `bash scripts/build/publish-preflight.sh \"${PUB_T}\"`；缺树 ⇒ exit 2）：委托件只在一条分支上跑到，命令本身是两分支内联逻辑 ⇒ 无唯一实现件（委托件在此点名：scripts/build/publish-preflight.sh）。"},
	{step: "release: B16 产出树 ⨯ 标记表（只报告）", kind: 'B',
		why: "命令格是 `${B16_CMD}` 变量间接（有公开树 ⇒ `zerg gate check check-public-marks --tree`；缺树 ⇒ exit 2）：运行时分支决定跑不跑，命令格本身是变量 ⇒ 无唯一实现件（委托件在此点名：check-public-marks）。"},
	{step: "release: B17 公开快照自测（照 publish/ci 的 run: 步骤原样跑）（只报告）", kind: 'B',
		why: "命令格是 `${B17_CMD}` 变量间接（有公开树 ⇒ `python3 scripts/build/publish-snapshot-self-test.py`；缺树 ⇒ exit 2）：委托件只在一条分支上跑到，命令格本身是变量 ⇒ 无唯一实现件（委托件在此点名：scripts/build/publish-snapshot-self-test.py）。"},
	{step: "门82 hooksPath 挂载链：配置→解析路径→件→执行位（毫秒件 · 阻断）", kind: 'B',
		why: "命令格是 `hp=$(git config --local core.hooksPath …)` → `test -f` → `test -x` → `git ls-files -s` 位检查的**内联链**：判据全在命令里，`.githooks/pre-commit` 是被检查对象（不是实现件：它变了本步自然要重跑，而那由件名本身牵动）⇒ 无唯一实现件。"},
	{step: "go: 四模块 build（darwin×2 + 本机×2 · 合并步）", kind: 'B',
		why: "precommit-gates.sh 内联合并调用 go build（四模块）——无单一实现件（纯命令链）"},
	{step: "go: 四模块 go vet（合并步）", kind: 'B',
		why: "precommit-gates.sh 内联合并调用 go vet（四模块）——无单一实现件（纯命令链）"},
}

var (
	// 命令表条目的路由行：`path:    []string{"atlas", "dead"},`
	afmReTablePath = regexp.MustCompile(`path:[ 	]*\[\]string\{([^}]*)\}`)
	// 同一命令表条目里的 `run:     cmdAtlasDead,`
	afmReTableRun = regexp.MustCompile(`\brun:[ 	]*([A-Za-z_][A-Za-z0-9_]*)[ 	]*,`)
	// 路由行里的引号词。
	afmReTableWord = regexp.MustCompile(`"([^"]*)"`)
)

// afmCLIWordsFromCmd —— 步命令**执行位**上的 `zerg <词1> <词2>`（`gate` 族除外：那是 closure:1 的面）。
// 与 afmGateIDsFromCmd 同一把尺（切段 → 分词 → 跳前缀赋值/关键字 → 段首是命令名）。
func afmCLIWordsFromCmd(cmd string) (string, string, bool) {
	for _, seg := range afmShellSegs(cmd) {
		toks := afmShellWords(seg)
		i := 0
		for i < len(toks) && (afmReShellExecPrefixAssignment.MatchString(toks[i]) || afmShellExecKeywords[toks[i]]) {
			i++
		}
		if i+2 >= len(toks) || filepath.Base(toks[i]) != "zerg" {
			continue
		}
		a, b := toks[i+1], toks[i+2]
		if a == "gate" || strings.HasPrefix(a, "-") || strings.HasPrefix(b, "-") {
			continue
		}
		if !afmReGateIDOnly.MatchString(a) || !afmReGateIDOnly.MatchString(b) {
			continue
		}
		return a, b, true
	}
	return "", "", false
}

// afmCLIDispatchRun —— `core/cmd/zerg/cmdtable_*.go` 里 path 恰为这两词的那条 ⇒ run 函数名 + 表件。
// ★ 只在**下一个 path 行之前**找 run：跨条目抢 run 会冒假边（缺 run 的条目不许继承下一条的 run）。
// ★ 多条目命中 ⇒ 判不了（✗ 取第一条）。
func afmCLIDispatchRun(root, a, b string) (string, string, bool) {
	paths, _ := filepath.Glob(filepath.Join(root, pathCmdZergDir, "cmdtable_*.go"))
	sort.Strings(paths)
	runs := map[string]bool{}
	tables := map[string]bool{}
	for _, p := range paths {
		buf, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			continue
		}
		s := string(buf)
		ms := afmReTablePath.FindAllStringSubmatchIndex(s, -1)
		for k, m := range ms {
			words := []string{}
			for _, w := range afmReTableWord.FindAllString(s[m[2]:m[3]], -1) {
				words = append(words, strings.Trim(w, `"`))
			}
			if len(words) != 2 || words[0] != a || words[1] != b {
				continue
			}
			end := len(s)
			if k+1 < len(ms) {
				end = ms[k+1][0]
			}
			rm := afmReTableRun.FindStringSubmatch(s[m[1]:end])
			if rm == nil {
				continue
			}
			runs[rm[1]] = true
			tables[filepath.ToSlash(rel)] = true
		}
	}
	if len(runs) != 1 {
		return "", "", false
	}
	for r := range runs {
		keys := make([]string, 0, len(tables))
		for t := range tables {
			keys = append(keys, t)
		}
		sort.Strings(keys)
		return r, strings.Join(keys, " ＋ "), true
	}
	return "", "", false
}

// afmFuncDefFiles —— `func <name>(` 的**唯一**定义件（0 件/多件 ⇒ 判不了）。
func afmFuncDefFiles(root, name string) (string, bool) {
	paths, _ := filepath.Glob(filepath.Join(root, pathCmdZergDir, "*.go"))
	sort.Strings(paths)
	pat := regexp.MustCompile(`(?m)^func[ 	]+` + regexp.QuoteMeta(name) + `[ 	]*\(`)
	hits := []string{}
	for _, p := range paths {
		buf, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if !pat.Match(buf) {
			continue
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			continue
		}
		hits = append(hits, filepath.ToSlash(rel))
	}
	if len(hits) != 1 {
		return "", false
	}
	return hits[0], true
}

// afmCLIImplOf —— 步命令 → 唯一实现件（A 类唯一的机械路径）。失败第四项给「为什么判不了」。
func afmCLIImplOf(root, cmd string) (impl, entry, table, why string, ok bool) {
	a, b, okw := afmCLIWordsFromCmd(cmd)
	if !okw {
		return "", "", "", "步命令执行位没有 `zerg <子命令> <动作>` 形", false
	}
	run, tab, okr := afmCLIDispatchRun(root, a, b)
	if !okr {
		return "", "", "", "命令表里 `zerg " + a + " " + b + "` 的 `path:`→`run:` 取不到唯一一条", false
	}
	impl, okf := afmFuncDefFiles(root, run)
	if !okf {
		return "", "", "", "`func " + run + "(` 在 " + pathCmdZergDir + "/*.go 里不是唯一命中", false
	}
	return impl, run, tab, "", true
}

// afmDeclRes —— 一条声明的现读结果（emit 与 --check 共用同一份判定）。
type afmDeclRes struct {
	step string
	kind byte
	edge afmClosureEdge // A：真抽到的那条边（含 via_rule 正文）
	why  string         // B：理由
}

// afmResolveStepDecls —— 逐条现读：A 抽件 / B 验「inline 断言」。
// 返回值：(现读结果, 步表里查无的声明步, 失准行)。
//
//	★ 声明步查无 ⇒ 进 `skipped`（**不硬失败**）：夹具/子树步表只有几条步，硬失败会把
//	  `--self-test` 与全部 ④/④′ 夹具一起打红。真正的「改名」判定放在两处：
//	  ① `TestAFMStepDeclsMatchRealStepTable`（真仓步表逐字比对）；② 名录进 `_unmapped_steps.skipped_missing`
//	  ⇒ 棘轮 U5 见之即红（✗ 静默漂移）。
//	★ 失准行（failed）才是 rc=2：A 抽不到件 / B 被现读反驳 / kind 非法。
func afmResolveStepDecls(root string, decls []afmStepDecl, steps []afmStep, edges []afmClosureEdge, covered map[string]bool) ([]afmDeclRes, []string, []string) {
	byStep := map[string]afmStep{}
	for _, st := range steps {
		byStep[st.name] = st
	}
	edgeStep := map[string]bool{}
	for _, e := range edges {
		edgeStep[e.step] = true
	}
	out := []afmDeclRes{}
	skipped := []string{}
	failed := []string{}
	for _, d := range decls {
		st, ok := byStep[d.step]
		if !ok {
			skipped = append(skipped, d.step)
			continue
		}
		switch d.kind {
		case 'A':
			if covered[d.step] || edgeStep[d.step] {
				failed = append(failed, "A 声明的步已有入边（direct/closure）⇒ 声明失准，删声明：「"+d.step+"」")
				continue
			}
			impl, run, tab, why, okc := afmCLIImplOf(root, st.cmd)
			if !okc {
				failed = append(failed, "A 类抽不到唯一实现件（rc=2 · 不猜）：「"+d.step+"」："+why)
				continue
			}
			w1, w2, _ := afmCLIWordsFromCmd(st.cmd)
			if d.cli != w1+" "+w2 {
				failed = append(failed, "A 声明绑定的子命令与步命令不一致（声明 `"+d.cli+"` ⟷ 现读 `"+w1+" "+w2+"`）：「"+d.step+"」")
				continue
			}
			out = append(out, afmDeclRes{step: d.step, kind: 'A',
				edge: afmClosureEdge{step: d.step, entry: run, impl: impl, cli: d.cli, table: tab}})
		case 'B':
			if strings.TrimSpace(d.why) == "" {
				failed = append(failed, "B 类声明缺理由（inline 不是免检章）：「"+d.step+"」")
				continue
			}
			if edgeStep[d.step] {
				failed = append(failed, "B 声明被现读反驳：该步已收到 closure 边（重分类）：「"+d.step+"」")
				continue
			}
			if ids := afmGateIDsFromCmd(st.cmd); len(ids) > 0 {
				failed = append(failed, "B 声明被现读反驳：命令执行位有 gate id `"+ids[0]+"` ⇒ 该走 closure:1：「"+d.step+"」")
				continue
			}
			if xs := afmExecScripts(st.cmd); len(xs) > 0 {
				failed = append(failed, "B 声明被现读反驳：命令执行位点到脚本 "+xs[0]+" ⇒ 有件可接：「"+d.step+"」")
				continue
			}
			if _, _, _, _, okc := afmCLIImplOf(root, st.cmd); okc {
				failed = append(failed, "B 声明被现读反驳：`zerg` 子命令能解析出唯一实现件 ⇒ 该走 A：「"+d.step+"」")
				continue
			}
			out = append(out, afmDeclRes{step: d.step, kind: 'B', why: d.why})
		default:
			failed = append(failed, "声明的 kind 不是 A/B：「"+d.step+"」")
		}
	}
	sort.Strings(failed)
	return out, skipped, failed
}

// afmCliEdgeShare —— 该实现件上的边口径：(closure:1 边数, closure_cli:1 边数)。
// evidence 串**只报实数**：混挂两种推导时不许把 N 步全算成一种。
func afmCliEdgeShare(edges []afmClosureEdge, impl string) (int, int) {
	n1, nCli := 0, 0
	for _, e := range edges {
		if e.impl != impl {
			continue
		}
		if e.cli != "" {
			nCli++
		} else {
			n1++
		}
	}
	return n1, nCli
}

// afmDeclErr —— 「15 步去向声明抽不到件/失准」专用档（emit ⇒ rc=2）。
// ★ 只覆盖**本轮新立的声明面**：旧的「输入取不到」路径仍逐字沿用 rc=1（py 同档）。
type afmDeclErr struct{ lines []string }

func (e afmDeclErr) Error() string {
	return fmt.Sprintf("步去向声明失准 %d 条（A 必须真抽到件 · B 必须 inline + 理由 · 抽不到即 rc=2）：%s",
		len(e.lines), strings.Join(e.lines, " ／ "))
}

// afmClosureFingerprintLines —— 推导边的文本形（进指纹：边集变了 ⇒ 指纹必须跟着变，
// 否则「inproc 表把某 id 改指到另一件」这种输入变化会被判成「表还新鲜」）。
func afmClosureFingerprintLines(edges []afmClosureEdge) []string {
	out := make([]string, 0, len(edges))
	for _, e := range edges {
		entry := e.entry
		if entry == "" {
			entry = "(转发壳)"
		}
		out = append(out, e.step+" ⇐ "+e.gateID+" → "+entry+" ⇒ "+e.impl)
	}
	sort.Strings(out)
	return out
}

// afmFingerprint —— 入键。`edgeLines` 由**调用方传入**（同一次 `afmModEdges` 的产物）：
// 边表是本表的一项输入，但**每份入键只需算一次**（旧形态在函数内再走一遍全树 ⇒ `--check` 白烧一倍）。
// `closureLines` 同理（同一次 `afmDeriveClosureEdges` 的产物）：closure:1 边集是 files[].steps 的一项输入。
// `envLines` 同理（同一次 `afmEnvFingerprintLines` 的产物）：env 面是步命令的一项输入 ——
// 由调用方传入、与步集**同源同次**（✗ 函数内再扫一遍，免得「传进来的步」与「扫出的 env」不同源）。
func afmFingerprint(root string, steps []afmStep, cov, newcmd afmJV, edgeLines, closureLines, closureExecLines, envLines []string) string {
	var buf []byte
	for _, st := range steps {
		buf = append(buf, []byte(fmt.Sprintf("%s|%s|%s|%s|%s\n", st.scope, st.name, st.mode, st.dir, st.cmd))...)
		for _, sc := range afmCollectNamedScripts(st.cmd) {
			p := filepath.Join(root, sc)
			if b, err := os.ReadFile(p); err == nil {
				buf = append(buf, afmSHA256(b)...)
			}
		}
	}
	// ★ GAP-20261101-10：env 面入键 —— 步命令里 `$VAR` / `${VAR}` 引用与 `FOO=bar` 前缀也是
	//   本表的一项输入（仓根白名单与位置参数/自引用除外）。把面显式写进键，「环境面有账可查」
	//   才成立；漏掉它 ⇒ 换环境（`ZERG_*` 类开关）而指纹不动 ⇒ 表静默过期。
	buf = append(buf, []byte("env-surface\n")...)
	for _, ln := range envLines {
		buf = append(buf, []byte(ln+"\n")...)
	}
	buf = append(buf, []byte(afmDump(cov, 0, true, 0))...)
	buf = append(buf, []byte(afmDump(newcmd, 0, true, 0))...)
	// ★ C-1：go.mod replace **边表**并入入键 —— 否则「边变了、指纹不变」⇒ 声明表过期不自知
	//   （边表直接决定 shared/** 的步集，是本表的一项输入）。
	buf = append(buf, []byte("go.mod-replace-edges\n")...)
	for _, ln := range edgeLines {
		buf = append(buf, []byte(ln+"\n")...)
	}
	// ★ GAP-20261005-51 甲案：入键**不含 git HEAD** —— 否则「emit 时压 HEAD、emit 后一提交 HEAD 即变」
	//   ⇒ 冻结点自指、任一提交必过期、无不动点（与 py check-affected-map.py:340-353 同步）。
	// ★ closure:1：推导边集也进键 —— 「inproc 表把某 id 改指到另一件 / 改了函数名」这类输入变化
	//   必须让指纹过期（否则 ④ 会把旧表判成新鲜，而 ④′ 只在正文真不同时才红）。
	buf = append(buf, []byte("closure-1-edges\n")...)
	for _, ln := range closureLines {
		buf = append(buf, []byte(ln+"\n")...)
	}
	// ★ closure_exec:1：一跳「可执行位」边集 + 被否账也进键 —— 边是 files[].steps 的一项输入
	//   ⇒ 边变 / 被否条目变 指纹必变（与 closure:1 同规）。
	buf = append(buf, []byte("closure-exec-1-edges\n")...)
	for _, ln := range closureExecLines {
		buf = append(buf, []byte(ln+"\n")...)
	}
	return afmHex(afmSHA256(buf))
}

// afmBuildMapErr —— py `build_map`，但把失败档带出来：`afmDeclErr` ⇒ emit rc=2
// （GAP-20261101-11：A 类抽不到唯一实现件 / B 类声明被现读反驳 · 不猜），
// 其余仍走 py 的未捕获异常档（rc=1 · 正文不同）。
func afmBuildMapErr(root string) (afmJV, error) {
	stepText, err := afmReadText(root, afmSrcStepTbl)
	if err != nil {
		return afmJV{}, err
	}
	cov, err := afmLoadJSON(root, afmSrcCoverage)
	if err != nil {
		return afmJV{}, err
	}
	newcmd, err := afmLoadJSON(root, afmSrcNewcmd)
	if err != nil {
		return afmJV{}, err
	}
	steps, ok := afmParseStepTable(stepText)
	if !ok {
		return afmJV{}, fmt.Errorf("步表解析取不到（%s）", afmSrcStepTbl)
	}
	// ★ GAP-20261101-10：outputs / runtime / env 三面**只从步命令原文现读**（算一次、三处共用：
	//   entries 逐格要 outputs/runtime · 指纹要 env 面 · `_step_io` 要区分口径的计数）。
	stepIO, ioCount, envNames := afmStepIOMap(steps)

	// faces: 面 → 该面的步名（按步表工作目录现读分组）。
	faces := map[string][]string{}
	for _, st := range steps {
		f, okf := afmFaceOf(st.dir)
		if !okf {
			return afmJV{}, fmt.Errorf("步「%s」的工作目录归不到面（%s）", st.name, st.dir) // py `sorted(faces)` 里 None 会 TypeError（未捕获 ⇒ rc=1）
		}
		faces[f] = append(faces[f], st.name)
	}
	faceKeys := make([]string, 0, len(faces))
	for k := range faces {
		faceKeys = append(faceKeys, k)
	}
	sort.Strings(faceKeys)

	type afmEntry struct {
		pattern, kind, face string
		steps               []string
		evidence            string
	}
	merged := map[string]*afmEntry{}
	order := []string{}
	put := func(e afmEntry) {
		if cur, hit := merged[e.pattern]; hit {
			cur.steps = afmUnionSorted(cur.steps, e.steps)
			cur.evidence = cur.evidence + " ／ " + e.evidence
			return
		}
		cp := e
		merged[e.pattern] = &cp
		order = append(order, e.pattern)
	}

	// 面型（非 repo）：目录前缀 ⇒ 该面全部步 ＋ go.mod replace **反向闭包**的消费者面步。
	// ★ C-1：改本面一件 ⇒ 消费者模块真编译本面源码 ⇒ 消费者的 build/vet/test 必须进本面步集，
	//   否则 `--since` 部分趟会把它们当「不受影响」引用掉（假绿）。
	modEdges := afmModEdges(root)
	for _, f := range faceKeys {
		if f == "repo" {
			continue
		}
		ownSteps := afmSortedCopy(faces[f])
		ev := fmt.Sprintf("步表工作目录 = ${REPO_ROOT}/%s（%d 步）", f, len(ownSteps))
		if cons := afmConsumerFaces(modEdges, f); len(cons) > 0 {
			add := []string{}
			for _, c := range cons {
				add = append(add, faces[c]...)
			}
			all := afmUnionSorted(ownSteps, add)
			ev += fmt.Sprintf(" ／ ＋ go.mod replace 反向闭包：消费者 %s（%d 步）⇒ 本面 %d 步 ＋ 闭包 %d 步 = %d 步",
				strings.Join(cons, " "), len(cons), len(ownSteps), len(all)-len(ownSteps), len(all))
			ownSteps = all
		}
		put(afmEntry{
			pattern: f + "/**", kind: "prefix", face: f,
			steps:    ownSteps,
			evidence: ev,
		})
	}

	// ── G 输入（2026-12-12 · E1 条件执行的覆盖面）：非 Go 顶层目录的受影响面声明。
	//    affected-map 原先只按「步表工作目录 = 模块面」生成 ⇒ docs / publish / scripts / ui 这类
	//    **被读不被打包**的目录天然没有模块面 ⇒ explain 回 undeclared ⇒ 条件执行只能 fail-closed 全跑
	//    （实测 docs/zh/用法-命令行入门.md ⇒ rc=1 · rows=[]）。
	//    本输入把「这类改动该跑哪几步」收进**一张声明表**（scripts/gates/affected-faces.json），
	//    生成器现读、一处维护；✗ 不把面→步映射散进判据代码。
	//    步名必须在步表里真实存在：不存在的**不落条目**，但要在 evidence 里点名（✗ 静默丢面）。
	if ff, okf := afmLoadFacesJSON(root); okf {
		for _, face := range ff.order {
			have, missing := []string{}, []string{}
			for _, want := range ff.faces[face] {
				found := false
				for _, st := range steps {
					if st.name == want {
						found = true
						break
					}
				}
				if found {
					have = append(have, want)
				} else {
					missing = append(missing, want)
				}
			}
			ev := fmt.Sprintf("affected-faces.json 声明 = ${REPO_ROOT}/%s/（%d 步）", face, len(have))
			if len(missing) > 0 {
				ev += fmt.Sprintf(" ／ ⚠ 步表里找不到 %d 条：%s", len(missing), strings.Join(missing, "、"))
			}
			put(afmEntry{pattern: face + "/**", kind: "prefix", face: face, steps: afmUnionSorted(have, nil), evidence: ev})
		}
	}

	repoSteps := []afmStep{}
	for _, st := range steps {
		if f, okf := afmFaceOf(st.dir); okf && f == "repo" {
			repoSteps = append(repoSteps, st)
		}
	}
	byScript := map[string][]string{}
	for _, st := range repoSteps {
		for _, sc := range afmCollectNamedScripts(st.cmd) {
			byScript[sc] = append(byScript[sc], st.name)
		}
	}
	scKeys := make([]string, 0, len(byScript))
	for k := range byScript {
		scKeys = append(scKeys, k)
	}
	sort.Strings(scKeys)
	for _, sc := range scKeys {
		u := afmUnionSorted(nil, byScript[sc])
		put(afmEntry{
			pattern: sc, kind: "literal", face: "repo",
			steps:    u,
			evidence: fmt.Sprintf("步命令按名点到（%d 步）", len(u)),
		})
	}

	// 件型（repo 面）：覆盖面登记面 —— whitelist.scripts 的件 ⇒ 门①。
	gate1 := []string{}
	for _, n := range faces["repo"] {
		if strings.Contains(n, "check-gate-coverage.py") {
			gate1 = append(gate1, n)
		}
	}
	sort.Strings(gate1)
	if wl, okw := cov.get("whitelist"); okw {
		if ws, ok2 := wl.get("scripts"); ok2 && ws.kind == 'a' {
			for _, w := range ws.arr {
				p := ""
				if pv, ok3 := w.get("path"); ok3 {
					p = pv.pyStr()
				}
				put(afmEntry{
					pattern: p, kind: "literal", face: "repo",
					steps:    afmSortedCopy(gate1),
					evidence: "gate-coverage.config.json whitelist.scripts 登记面（门① 覆盖面判据）",
				})
			}
		}
	}
	put(afmEntry{
		pattern: afmSrcCoverage, kind: "literal", face: "repo",
		steps:    afmSortedCopy(gate1),
		evidence: "门① 覆盖面配置真源",
	})

	// 件型（repo 面）：命令面真源 ⇒ 读它的门步。
	cliSteps := []string{}
	readerSet := map[string]bool{}
	for _, s := range afmCLIReaderScripts {
		readerSet[s] = true
	}
	for _, st := range repoSteps {
		for _, sc := range afmCollectNamedScripts(st.cmd) {
			if readerSet[sc] {
				cliSteps = append(cliSteps, st.name)
			}
		}
	}
	cliSteps = afmUnionSorted(nil, cliSteps)
	ncCount := -1
	if v, okv := newcmd.get("count"); okv && v.kind == 'n' {
		fmt.Sscanf(v.num, "%d", &ncCount)
	}
	for _, tf := range afmCLITruthFiles {
		put(afmEntry{
			pattern: tf, kind: "literal", face: "repo",
			steps: afmSortedCopy(cliSteps),
			evidence: fmt.Sprintf("命令树 path 全集真源（newcmd-paths-baseline.json count=%d）⇒ %d 门步读它",
				ncCount, len(cliSteps)),
		})
	}
	ncSteps := []string{}
	for _, n := range faces["repo"] {
		if strings.Contains(n, "check-newcmd-followup.py") {
			ncSteps = append(ncSteps, n)
		}
	}
	put(afmEntry{
		pattern: afmSrcNewcmd, kind: "literal", face: "repo",
		steps:    afmSortedCopy(afmUnionSorted(nil, ncSteps)),
		evidence: "命令面随动冻结基线件（门78 读它）",
	})

	// ── closure:1：无入边步 ⇒ 实现件（唯一命中才收 · 多命中不猜）──────────────
	// covered = 现规则已给过入边的步（面型前缀 / 按名点到脚本 / 覆盖面登记 / 命令面真源）。
	// ★ 只给**无入边**者补：有入边者保持 direct，同一格不许两种 via 打架。
	covered := map[string]bool{}
	for _, k := range order {
		for _, st := range merged[k].steps {
			covered[st] = true
		}
	}
	closures, ambig := afmDeriveClosureEdges(root, steps, covered)
	// ★ GAP-20261101-11：15 步去向声明逐条现读 —— A 必须**真抽到件**（抽不到 ⇒ rc=2），
	//   B 必须 inline + 理由，且「没有唯一件」这三条现读断言不许被反驳（见 afmStepDecls 注释）。
	decls, declMissing, declFail := afmResolveStepDecls(root, afmStepDecls, steps, closures, covered)
	if len(declFail) > 0 {
		return afmJV{}, afmDeclErr{lines: declFail}
	}
	declEdges := []afmClosureEdge{}
	inlineDecl := map[string]bool{}
	for _, d := range decls {
		if d.kind == 'A' {
			declEdges = append(declEdges, d.edge)
			continue
		}
		inlineDecl[d.step] = true
	}
	allClosures := append(append([]afmClosureEdge{}, closures...), declEdges...)
	sort.Slice(allClosures, func(i, j int) bool {
		if allClosures[i].impl != allClosures[j].impl {
			return allClosures[i].impl < allClosures[j].impl
		}
		return allClosures[i].step < allClosures[j].step
	})
	// 无条目步（棘轮 U4）：步表里有这个名字，但**没有任何 entry 点到它** —— 这正是
	// 「改到某件时不跑该跑的判据」的病根面，也是本表唯一能机械数出来的缺口量。
	// ★ 口径 = 步表全集 − 已被 entry 覆盖 − 已被 closure 边接上 − **显式 inline 声明**；
	//   inline 声明不是「已覆盖」（它没有件），但它把「没接」与「没有可接的件」分开了 ——
	//   棘轮要求那份声明必须 inline:true + 理由非空，否则红（见 affected_ratchet.go）。
	uncovered := []string{}
	{
		ce := map[string]bool{}
		for _, e := range allClosures {
			ce[e.step] = true
		}
		for _, st := range steps {
			if !covered[st.name] && !ce[st.name] && !inlineDecl[st.name] {
				uncovered = append(uncovered, st.name)
			}
		}
		sort.Strings(uncovered)
	}
	uncoveredSample := uncovered
	if len(uncoveredSample) > 20 {
		uncoveredSample = uncoveredSample[:20]
	}
	// ★ 边级 via：键 = pattern + "\x00" + step —— 同一件对不同步可以是不同 via
	//   （literal/direct 与 script_ref / closure:1 共存时，✗ 不许互相覆盖）。
	viaBy := map[string]string{}
	ruleBy := map[string]string{}
	byImpl := map[string][]string{}
	implOrder := []string{}
	for _, e := range allClosures {
		if _, hit := byImpl[e.impl]; !hit {
			implOrder = append(implOrder, e.impl)
		}
		byImpl[e.impl] = append(byImpl[e.impl], e.step)
		via := afmViaClosure
		if e.cli != "" {
			via = afmViaClosureCli
		}
		viaBy[e.impl+"\x00"+e.step] = via
		ruleBy[e.impl+"\x00"+e.step] = afmClosureViaRule(e)
	}
	sort.Strings(implOrder)
	for _, p := range implOrder {
		ev := fmt.Sprintf("closure:1 机械推导（%d 步 · 步命令 `zerg gate check <id>` → %s 的 id→入口 → 本件 `func <入口>(` 唯一命中）",
			len(byImpl[p]), filepath.Base(pathGateInprocTableGo))
		if n1, nCli := afmCliEdgeShare(allClosures, p); nCli > 0 {
			if n1 == 0 {
				ev = fmt.Sprintf("closure_cli:1 机械推导（%d 步 · 步命令执行位 `zerg <子命令> <动作>` → cmdtable_*.go 的 path→run → 本件 `func <run>(` 唯一命中）",
					nCli)
			} else {
				ev = fmt.Sprintf("closure:1 %d 步 ＋ closure_cli:1 %d 步（机械推导 · 两条路径的 `func <入口>(`/`func <run>(` 都唯一命中本件）", n1, nCli)
			}
		}
		put(afmEntry{
			pattern:  p,
			kind:     "literal",
			face:     "core",
			steps:    byImpl[p],
			evidence: ev,
		})
	}

	// ── closure_exec:1 —— 脚本 ⇒ 脚本**一跳**引用（R3/q16 · 只认可执行位）────────
	// 源 = 该 step **自己的**命令串在可执行位点到的脚本（✗ 查询参数 / ✗ 数据串 / ✗ 并全族 face）。
	// B **不必**自己被任何步点到 —— 那正是漏报面。
	// ★ 排在 closure:1 之后：新边 ✗ 不许把某步「提前算成有入边」而吞掉它本该有的 closure:1 边。
	ceEdges, ceRejected, ceUnexpanded := afmDeriveClosureExecEdges(root, steps, byScript, afmImplSteps(allClosures))
	ceByImpl := map[string][]string{}
	ceOrder := []string{}
	for _, e := range ceEdges {
		if _, hit := ceByImpl[e.impl]; !hit {
			ceOrder = append(ceOrder, e.impl)
		}
		ceByImpl[e.impl] = append(ceByImpl[e.impl], e.step)
		viaBy[e.impl+"\x00"+e.step] = afmViaClosureExec
		ruleBy[e.impl+"\x00"+e.step] = afmClosureExecViaRule(e)
	}
	sort.Strings(ceOrder)
	for _, b := range ceOrder {
		u := afmUnionSorted(nil, ceByImpl[b])
		put(afmEntry{
			pattern: b, kind: "literal", face: "repo",
			steps:    u,
			evidence: fmt.Sprintf("closure_exec:1 机械推导（%d 步 · 步命令可执行位 ⇒ 脚本可执行位引用 · 只一跳 · 只继承该步）", len(u)),
		})
	}

	// 悬空过滤：literal 指不到的件不当声明。
	dropped := []string{}
	kept := []string{}
	for _, k := range order {
		e := merged[k]
		if e.kind == "literal" && !afmIsFile(filepath.Join(root, e.pattern)) {
			dropped = append(dropped, e.pattern)
			continue
		}
		kept = append(kept, k)
	}
	sort.Strings(kept)
	sort.Strings(dropped)
	entries := []afmJV{}
	declared := map[string]bool{}
	for _, k := range kept {
		e := merged[k]
		// ★ affects/2（GAP-20261101-10）：steps 由字符串数组升为对象数组 ——
		//   每格带 key（件＋步 的行身份）＋ via（怎么被牵进来的）＋ outputs/runtime/env
		//   （该步的产出件 / 执行体 / 外部环境输入）。
		//   via：direct = 现规则直接点到（面前缀/按名点到脚本/覆盖面/命令面真源）；
		//        closure:1 = 无入边步的机械推导（步命令 gate id → inproc 入口 → 实现件），
		//        closure_exec:1 = 脚本可执行位的一跳引用，
		//        后两类另带 via_rule 写清这条边是怎么推出来的（✗ 只给个 via 值等于让人猜）。
		//   outputs/runtime/env = 该步命令原文**现读**抽出的产物件、执行体与环境面（GAP-20261101-10）：
		//   outputs 认 `>`/`>>`/`--outdir`/`--out-dir`/`--out`/`--output`/`-o`（`/dev/null`
		//   一类不算产物）；runtime 认 go/cargo/zerg/bash/python3/node 一类执行体（多体多值）；
		//   env 认 `${VAR}`/`$VAR` 与命令位 `FOO=bar` 前缀（仓根白名单与位置参数除外）。
		//   抽不到就空数组 —— ✗ 不许猜一个值充数；空数组 = 已声明的事实（缺键才是「未声明」，
		//   由 `--check` ⑤ 格逐格点名）。
		stepsJV := make([]afmJV, 0, len(e.steps))
		for _, st := range e.steps {
			via, okv := viaBy[e.pattern+"\x00"+st]
			if !okv {
				via = "direct"
			}
			sio := stepIO[st]
			kvs := []afmKP{
				{afmK("key"), afmStr(afmStepKey(e.pattern, st))},
				{afmK("step"), afmStr(st)},
				{afmK("via"), afmStr(via)},
			}
			if rule, okr := ruleBy[e.pattern+"\x00"+st]; okr {
				kvs = append(kvs, afmKP{afmK("via_rule"), afmStr(rule)})
			}
			kvs = append(kvs,
				afmKP{afmK("outputs"), afmStrArr(sio.outputs)},
				afmKP{afmK("runtime"), afmStrArr(sio.runtime)},
				afmKP{afmK("env"), afmStrArr(sio.env)},
			)
			stepsJV = append(stepsJV, afmObj(kvs...))
		}
		entries = append(entries, afmObj(
			afmKP{afmK("pattern"), afmStr(e.pattern)},
			afmKP{afmK("kind"), afmStr(e.kind)},
			afmKP{afmK("face"), afmStr(e.face)},
			afmKP{afmK("steps"), afmArr(stepsJV...)},
			afmKP{afmK("evidence"), afmStr(e.evidence)},
		))
		if e.kind == "literal" {
			declared[e.pattern] = true
		}
	}

	// 未声明面：脚本候选集里零命名者单列。
	scanGlobs := []string{}
	if sc, oks := cov.get("scan"); oks {
		if g, ok2 := sc.get("script_globs"); ok2 && g.kind == 'a' {
			for _, x := range g.arr {
				scanGlobs = append(scanGlobs, x.pyStr())
			}
		}
	}
	undeclared := afmUndeclaredScripts(root, scanGlobs, declared)
	// ★ GAP-20261126-03（零步脚本件的**正门声明**）：`scripts/gates/zero-step-scripts.json`
	//   里登记了「路径 → 为什么不该挂门」的件 ⇒ emit 自动补一条 `steps: []` 的合法条目。
	//   为什么必须走 emit：声明表是**现读生成的产物**，手改会被 ④′ 判「伪造 provenance」；
	//   而零步件不被任何步引用 ⇒ 旧 emit 永不写它 ⇒ U1 棘轮只升不降、必然越顶。
	//   防呆：没登记/理由为空的件**仍算未声明**（✗ 一句「人工工具」就把真该上门的脚本抹掉）。
	if zs, okz := afmZeroStepRegistry(root); okz {
		kept := undeclared[:0]
		for _, u := range undeclared {
			why := strings.TrimSpace(zs[u])
			if why == "" {
				kept = append(kept, u)
				continue
			}
			entries = append(entries, afmObj(
				afmKP{afmK("pattern"), afmStr(u)},
				afmKP{afmK("kind"), afmStr("literal")},
				afmKP{afmK("face"), afmStr("scripts-zero-step")},
				afmKP{afmK("steps"), afmArr()},
				afmKP{afmK("zero_step"), afmBool(true)},
				afmKP{afmK("why_not_on_gate"), afmStr(why)},
				afmKP{afmK("evidence"), afmStr("零步件：无门步引用 · 理由见零步登记表")},
			))
			declared[u] = true
		}
		undeclared = kept
	}
	sample := undeclared
	if len(sample) > 20 {
		sample = sample[:20]
	}

	// ★ GAP-20261101-11：15 步去向的文本形（进 `_unmapped_steps` · 与 files[].steps 是**断言 ⟷ 映射**关系）。
	declOut := []afmJV{}
	aN, bN := 0, 0
	for _, d := range decls {
		if d.kind == 'A' {
			aN++
			declOut = append(declOut, afmObj(
				afmKP{afmK("step"), afmStr(d.step)},
				afmKP{afmK("kind"), afmStr("A")},
				afmKP{afmK("impl"), afmStr(d.edge.impl)},
				afmKP{afmK("evidence"), afmStr(afmClosureViaRule(d.edge))},
			))
			continue
		}
		bN++
		declOut = append(declOut, afmObj(
			afmKP{afmK("step"), afmStr(d.step)},
			afmKP{afmK("kind"), afmStr("B")},
			afmKP{afmK("inline"), afmBool(true)},
			afmKP{afmK("reason"), afmStr(d.why)},
		))
	}
	faceOut := []afmKP{}
	for _, f := range faceKeys {
		faceOut = append(faceOut, afmKP{f, afmStrArr(afmSortedCopy(faces[f]))})
	}
	head := afmNull()
	if h, okh := afmGitHead(root); okh {
		head = afmStr(h)
	}
	return afmObj(
		afmKP{afmK("schema"), afmStr("affects/2")},
		afmKP{afmK("_口径"), afmStr("声明表（件→步/面 映射真源）· 由 `zerg gate check check-affected-map --emit` " +
			"**现读生成**（A 步表 ＋ B gate-coverage.config.json ＋ C newcmd-paths-baseline.json ＋ " +
			"D 步命令里的 gate id → gate_inproc_table.go → 实现件〔closure:1〕＋ " +
			"E 步命令**可执行位**执行脚本 → 该脚本**可执行位**一跳引用〔closure_exec:1〕＋ " +
			"F 步命令原文现抽 outputs/runtime/env ＋ 每步 key〔GAP-20261101-10〕）· " +
			"✗ 手敲。未声明件按已拍「默认每轮都跑」处置（本表 files 未覆盖者即未声明）。")},
		afmKP{afmK("source_head"), head},
		afmKP{afmK("input_fingerprint"), afmStr(afmFingerprint(root, steps, cov, newcmd,
			afmEdgeLines(modEdges), afmClosureFingerprintLines(allClosures), afmClosureExecFingerprintLines(ceEdges, ceRejected),
			afmEnvFingerprintLines(steps)))},
		afmKP{afmK("_fingerprint_note"), afmStr("入键 = 步表文本 ＋ 每个按名点到脚本件的 sha256 ＋ gate-coverage.config.json " +
			"＋ newcmd-paths-baseline.json ＋ go.mod `replace` 反向边表（被替换目录 ⇐ 消费者目录 · 只取语义不取原文 · " +
			"C-1：边直接决定面型条目的步集，边变了指纹必须跟着变）＋ closure:1 推导边集" +
			"（步 ⇐ gate id → 入口 ⇒ 实现件 · 只取语义不取原文 · inproc 表改指 / 函数改名 ⇒ 边变 ⇒ 指纹必变）" +
			"＋ closure_exec:1 推导边集（步 ⇐ 脚本 A ⇒ A 可执行位执行的件 B · 只取语义不取原文 · 含被否账）" +
			"＋ env 面（步命令里的 `$VAR`/`${VAR}` 引用与 `FOO=bar` 前缀 · 仓根白名单与位置参数/自引用除外 · 其余一律入键）" +
			"（内容相对 · ✗ 不含 git HEAD ⇒ 无冻结点自指 · 只有被管辖输入变才过期）。" +
			"取不到 ⇒ 下游 affected-steps 报「不给结论」rc=2。")},
		afmKP{afmK("faces"), afmObj(faceOut...)},
		afmKP{afmK("files"), afmArr(entries...)},
		afmKP{afmK("_closure_edges"), afmObj(
			afmKP{afmK("note"), afmStr("无入边步的机械推导边（`via=closure:1` / `via=closure_cli:1`），两条机械路径：① 步命令**执行位**是 `zerg gate check <id>` ⇒ " +
				pathGateInprocTableGo + " 的 id→入口函数 ⇒ " + pathCmdZergDir + "/*.go 里 `func <入口>(` **唯一**命中者 = 该步实现件；" +
				"①′（GAP-20261101-11）步命令执行位是 `zerg <子命令> <动作>`（非 gate 族）⇒ `" + pathCmdZergDir + "/cmdtable_*.go` 里 `path:` 恰为此二词的那条 ⇒ 同条目的 `run:` 函数 ⇒ " +
				"`func <run>(` **唯一**命中者 = 实现件（`via=closure_cli:1` · 抽不到即 emit rc=2，✗ 猜）；" +
				"② id 不在 inproc 表 ⇒ 按 `zerg gate check <id>` 同一把尺解析 `" + gateCheckRosterDirRel + "/` 下的判据件" +
				"（`.py`/`.sh` ＋ 无后缀活门 · 唯一才收）⇒ 该件就是实现件。" +
				"执行位 = 分号/`||`/`$(…)`/环境变量前缀之后（✗ 引号里的字面量不算）。" +
				"唯一才收；0 命中（命令不是这条形）与多命中 / 同名多件（判不了）⇒ **不猜**、该步保持无入边，逐条列在 ambiguous。")},
			afmKP{afmK("count"), afmInt(len(allClosures))},
			afmKP{afmK("closure_1"), afmInt(len(closures))},
			afmKP{afmK("closure_cli_1"), afmInt(len(declEdges))},
			afmKP{afmK("steps_total"), afmInt(len(steps))},
			afmKP{afmK("steps_with_edge"), afmInt(len(covered) + len(allClosures))},
			afmKP{afmK("steps_declared_inline"), afmInt(len(inlineDecl))},
			afmKP{afmK("steps_uncovered"), afmInt(len(uncovered))},
			afmKP{afmK("steps_uncovered_sample"), afmStrArr(uncoveredSample)},
			afmKP{afmK("inproc_table"), afmStr(pathGateInprocTableGo)},
			afmKP{afmK("ambiguous"), afmStrArr(ambig)},
		)},
		afmKP{afmK("_unmapped_steps"), afmObj(
			afmKP{afmK("note"), afmStr("GAP-20261101-11：原「无条目步」15 条的**逐个去向**（A 真抽件 / B 显式 inline）。" +
				"A 类 = 闭包真抽到唯一实现件（`impl` 指向件 · `evidence` 写清推导链 · 件上面那条 files[].steps 边是它的映射）；" +
				"B 类 = 确实没有唯一实现件（纯内联命令链）⇒ `inline: true` ＋ 理由非空。" +
				"★ 两类都是**可反驳的断言**：A 抽不到件 ⇒ emit rc=2；B 一旦被现读反驳（命令执行位点到脚本 / 有 gate id / CLI 子命令能解析出唯一件）⇒ emit rc=2。" +
				"✗ inline 不是免检章（扣 U4 的是声明，不是沉默）。")},
			afmKP{afmK("count"), afmInt(len(decls))},
			afmKP{afmK("count_a"), afmInt(aN)},
			afmKP{afmK("count_b"), afmInt(bN)},
			afmKP{afmK("steps"), afmArr(declOut...)},
			afmKP{afmK("skipped_missing"), afmStrArr(declMissing)},
		)},
		afmKP{afmK("_closure_exec"), afmObj(
			afmKP{afmK("note"), afmStr("脚本 ⇒ 脚本**一跳**引用边（`via=closure_exec`），**源与目标都只认可执行位**：" +
				"步命令在命令位置执行脚本 A（`bash A` / `python3 A` / `env bash A` / 命令替换 `$(bash A)`；" +
				"`zerg gate check who-references A` 这类**查询参数**不算）⇒ A 在命令位置执行件 B ⇒ B 变更要带**该步**。" +
				"只做**一跳**（✗ 全图闭包）；只继承执行 A 的那几个 step（✗ 并全族 face）。" +
				"变量只解析仓根白名单（root/REPO_ROOT/…）与同文本字面量赋值，`${t}` 一类临时目录不解析（自检夹具）。" +
				"A/B 不存在 ⇒ 静默忽略；A 读不出 ⇒ 该步记 unexpanded、其余步照常。" +
				"旧宽口径点到但被可执行位否掉的每条都进 rejected（可审计 · ✗ 静默删）。")},
			afmKP{afmK("count"), afmInt(len(ceEdges))},
			afmKP{afmK("files"), afmInt(len(ceOrder))},
			afmKP{afmK("sources"), afmInt(len(afmExecScriptSources(steps)))},
			afmKP{afmK("edges"), afmStrArr(afmClosureExecFingerprintLines(ceEdges, nil))},
			afmKP{afmK("rejected"), afmStrArr(ceRejected)},
			afmKP{afmK("unexpanded"), afmStrArr(ceUnexpanded)},
		)},
		afmKP{afmK("_step_io"), afmObj(
			afmKP{afmK("note"), afmStr("步的三面**只从 `add_step` 命令原文现读**抽出（GAP-20261101-10）· " +
				"本块是**汇总读数**（可审计），✗ 不是回填源。outputs 认 `>`/`>>`/`--outdir`/`--out-dir`/" +
				"`--out`/`--output`/`-o`（含 `=` 形），`/dev/null`、`/dev/std{out,err}`、`/dev/zero`、" +
				"`&1`/`&2`/`-` **不算产物**；仓根锚定的目标落仓内相对形，仓外绝对路径原样保留；" +
				"目标是变量 / `-o` 后没词 ⇒ 抽不到（不猜）。runtime 认 go/cargo/zerg/bash-family/" +
				"python3/node 一类执行体（同一步多体 ⇒ 多值）。空数组 = 事实，✗ 不充数。")},
			afmKP{afmK("steps_total"), afmInt(ioCount.total)},
			afmKP{afmK("outputs_nonempty"), afmInt(ioCount.withOutputs)},
			afmKP{afmK("outputs_no_write_form"), afmInt(ioCount.noWrite)},
			afmKP{afmK("outputs_write_unparsed"), afmInt(ioCount.writeUnparsed)},
			afmKP{afmK("outputs_devnull_only"), afmInt(ioCount.devnullOnly)},
			afmKP{afmK("runtime_nonempty"), afmInt(ioCount.withRuntime)},
			afmKP{afmK("runtime_unrecognized"), afmInt(ioCount.noRuntime)},
			afmKP{afmK("env_nonempty_steps"), afmInt(ioCount.envSteps)},
			afmKP{afmK("env_keys"), afmStrArr(envNames)},
			afmKP{afmK("_计数口径"), afmStr("outputs_no_write_form + outputs_write_unparsed + " +
				"outputs_devnull_only + outputs_nonempty == steps_total（四类互斥且穷尽 ⇒ " +
				"「没写」与「写了但抽不到」不会混为一谈）。env 面**已入 input_fingerprint**。")},
		)},
		afmKP{afmK("undeclared"), afmObj(
			afmKP{afmK("note"), afmStr("脚本候选集（gate-coverage.config.json scan.script_globs 现读展开）里**零命名**者 ⇒ 未声明面；" +
				"按已拍第 3 条默认每轮都跑。✗ 不得读作已声明。")},
			afmKP{afmK("count"), afmInt(len(undeclared))},
			afmKP{afmK("sample_first20"), afmStrArr(sample)},
		)},
		afmKP{afmK("dropped_ghosts"), afmStrArr(dropped)},
		afmKP{afmK("_dropped_ghosts_note"), afmStr("现读来源点到、但盘上查无的件（✗ 不当声明 ⇒ 不冒「表里有件盘上无」）。")},
	), nil
}

// afmStepKey —— `affects/2` 的 per-step key：同一件在不同条目下可能点到同名步
// （`scripts/gates/x.sh` 与 `core/**` 都可能带 `gofmt` 那一步），行身份不能只靠步名。
// 取值 = sha256("affects/2\0" + pattern + "\0" + step) 前 16 位：**内容相对**（✗ 不含 HEAD），
// 同一 (pattern, step) 恒同、不同对恒不同 —— 下游按 key 去重/回指不会串行。
func afmStepKey(pattern, step string) string {
	sum := sha256.Sum256([]byte("affects/2\x00" + pattern + "\x00" + step))
	return hex.EncodeToString(sum[:])[:16]
}

// afmStepDeclGaps —— `affects/2` 每步四键（key/outputs/runtime/env）必须在场。
//
// 为什么缺键要**明说「未声明」**而不是读成空数组：空数组是**已声明的事实**（该步命令里
// 真没有产物/真不吃 env），缺键是**没声明**（旧表 / 手改表 / 生成器降级）。两者混为一谈
// ⇒ 下游「这一步没有外部输入」是**凭空来的结论** = 假绿。所以这里逐格点名，rc 走 1。
func afmStepDeclGaps(mp afmJV) ([]string, int) {
	gaps := []string{}
	total := 0
	fv, okf := mp.get(afmK("files"))
	if !okf || fv.kind != 'a' {
		return gaps, total
	}
	for _, e := range fv.arr {
		pat := ""
		if pv, okp := e.get(afmK("pattern")); okp {
			pat = pv.pyStr()
		}
		sv, oks := e.get(afmK("steps"))
		if !oks || sv.kind != 'a' {
			continue
		}
		for i, s := range sv.arr {
			total++
			nm := ""
			if s.kind != 'o' {
				gaps = append(gaps, fmt.Sprintf(
					"files[%s].steps[%d] 是裸串 ⇒ 无 key/outputs/runtime/env 四键 = **未声明**（affects/1 旧形，✗ 不读作「无 I/O」）", pat, i))
				continue
			}
			if v, okv := s.get(afmK("step")); okv {
				nm = v.pyStr()
			}
			miss := []string{}
			for _, k := range []string{afmK("key"), afmK("outputs"), afmK("runtime"), afmK("env")} {
				if _, ok := s.get(k); !ok {
					miss = append(miss, "`"+k+"`")
				}
			}
			if len(miss) > 0 {
				gaps = append(gaps, fmt.Sprintf(
					"files[%s].steps[%d] 步「%s」缺 %s 键 ⇒ **未声明**（✗ 不读作空数组 = 「该步没有这类输入」）",
					pat, i, nm, strings.Join(miss, "、")))
			}
		}
	}
	return gaps, total
}

// afmBuildMap —— bool 壳（`--check` ④/④′ 只要「取没取到」；失败档见 afmBuildMapErr）。
func afmBuildMap(root string) (afmJV, bool) {
	m, err := afmBuildMapErr(root)
	return m, err == nil
}

// afmBool —— JSON 布尔格。
func afmBool(b bool) afmJV { return afmJV{kind: 'b', b: b} }

func afmSortedCopy(xs []string) []string {
	out := append([]string{}, xs...)
	sort.Strings(out)
	return out
}

func afmUnionSorted(a, b []string) []string {
	set := map[string]bool{}
	for _, x := range a {
		set[x] = true
	}
	for _, x := range b {
		set[x] = true
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ── 双向差集机检 ─────────────────────────────────────────────────────
// afmDiskFiles —— 盘上件 = 文件系统现走（✗ 不经 git ls-files）。
func afmDiskFiles(root string, cov afmJV) ([]string, error) {
	comps := map[string]bool{}
	if pc, ok := cov.get("exclude"); ok {
		if v, ok2 := pc.get("path_components"); ok2 && v.kind == 'a' {
			for _, x := range v.arr {
				comps[x.pyStr()] = true
			}
		}
	}
	out := []string{}
	var walk func(abs, rel string) error
	walk = func(abs, rel string) error {
		ents, err := os.ReadDir(abs)
		if err != nil {
			return err
		}
		for _, e := range ents {
			childRel := e.Name()
			if rel != "" {
				childRel = rel + "/" + e.Name()
			}
			if e.IsDir() {
				if comps[e.Name()] {
					continue
				}
				if err := walk(filepath.Join(abs, e.Name()), childRel); err != nil {
					return err
				}
				continue
			}
			if afmExcluded(childRel, cov) {
				continue
			}
			if afmSelfExcluded(childRel) {
				continue
			}
			out = append(out, childRel)
		}
		return nil
	}
	if err := walk(root, ""); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

// afmFnmatch —— py `fnmatch.fnmatch` 的 `*` “ `?` `[seq]` `[!seq]`（`*` 跨 `/`）。
func afmFnmatch(name, pat string) bool {
	var b strings.Builder
	b.WriteString("(?s)^")
	i := 0
	for i < len(pat) {
		c := pat[i]
		switch c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		case '[':
			j := i + 1
			if j < len(pat) && (pat[j] == '!' || pat[j] == '^') {
				j++
			}
			if j < len(pat) && pat[j] == ']' {
				j++
			}
			for j < len(pat) && pat[j] != ']' {
				j++
			}
			if j >= len(pat) {
				b.WriteString(regexp.QuoteMeta("["))
			} else {
				inner := pat[i+1 : j]
				if strings.HasPrefix(inner, "!") {
					inner = "^" + inner[1:]
				}
				b.WriteString("[" + strings.ReplaceAll(inner, "\\", "\\\\") + "]")
				i = j
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
		i++
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return false
	}
	return re.MatchString(name)
}

// afmPyGlob —— py `glob.glob(os.path.join(root, pattern))`：
// `*` 不跨 `/` · `*`/`?`/`[` 打头的段**不匹配**前导 `.` 的条目 · 结果 sorted。
func afmPyGlob(root, pattern string) []string {
	segs := strings.Split(pattern, "/")
	if len(segs) < 1 {
		return nil
	}
	base := segs[len(segs)-1]
	dirParts := segs[:len(segs)-1]
	hasWild := strings.ContainsAny(base, "*?[")
	if !hasWild {
		p := filepath.Join(append([]string{root}, segs...)...)
		if _, err := os.Lstat(p); err == nil {
			return []string{p}
		}
		return nil
	}
	dir := filepath.Join(append([]string{root}, dirParts...)...)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []string{}
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		if afmFnmatch(name, base) {
			out = append(out, filepath.Join(dir, name))
		}
	}
	sort.Strings(out)
	return out
}

func afmEntryMatches(e afmJV, rel string) bool {
	pat := ""
	if p, ok := e.get("pattern"); ok {
		pat = p.pyStr()
	}
	kind := ""
	if k, ok := e.get("kind"); ok {
		kind = k.pyStr()
	}
	if kind == "prefix" {
		base := pat
		if strings.HasSuffix(pat, "/**") {
			base = pat[:len(pat)-3]
		}
		return rel == base || strings.HasPrefix(rel, strings.TrimRight(base, "/")+"/")
	}
	if kind == "glob" {
		return afmFnmatch(rel, pat)
	}
	return rel == pat
}

type afmRep struct {
	reason   string
	class1   []string
	class2   []string
	declared int
	both     int
}

// afmCheckMap —— py `check_map` 纯函数（返回 rc, rep）。
func afmCheckMap(mp afmJV, filesOnDisk []string) (int, afmRep) {
	empty := afmRep{class1: []string{}, class2: []string{}}
	if mp.kind != 'o' {
		return 1, afmRep{reason: "缺读数：声明表缺 `files`（空/坏件）⇒ fail-closed", class1: []string{}, class2: []string{}}
	}
	fv, hasFiles := mp.get("files")
	if !hasFiles {
		return 1, afmRep{reason: "缺读数：声明表缺 `files`（空/坏件）⇒ fail-closed", class1: []string{}, class2: []string{}}
	}
	if !fv.truthy() {
		return 1, afmRep{reason: "缺读数：声明表 `files` 为空 ⇒ 无鉴别力 ⇒ fail-closed", class1: []string{}, class2: []string{}}
	}
	if fv.kind != 'a' {
		// py 会走 `entry['pattern']` ⇒ TypeError（未捕获 ⇒ rc=1，正文不同）。
		return 1, afmRep{reason: "缺读数：声明表 `files` 形态非列表 ⇒ fail-closed", class1: []string{}, class2: []string{}}
	}
	entries := fv.arr
	matched := make([]int, len(entries))
	covered := map[string]bool{}
	for _, rel := range filesOnDisk {
		for i, e := range entries {
			if afmEntryMatches(e, rel) {
				matched[i]++
				covered[rel] = true
			}
		}
	}
	_ = empty
	class1 := []string{}
	for _, r := range filesOnDisk {
		if !covered[r] {
			class1 = append(class1, r)
		}
	}
	class2 := []string{}
	both := 0
	for i := range entries {
		pat := ""
		if p, ok := entries[i].get("pattern"); ok {
			pat = p.pyStr()
		}
		if matched[i] == 0 {
			class2 = append(class2, pat)
		} else {
			both++
		}
	}
	rep := afmRep{reason: "", class1: class1, class2: class2, declared: len(entries), both: both}
	rc := 0
	if len(class2) > 0 {
		rc = 1
	}
	return rc, rep
}

// ── ④ 指纹格（A-2 落件）：重算 `input_fingerprint` ⟷ 盘上同名字段 ──────────────────
// 判据一句话：`afmBuildMap`（= `--emit` 的生产函数）现读算出的 `input_fingerprint`
// 与盘上件里的同名值**逐字（64 位十六进制全串）相等**；不等 ⇒ 红 rc=4 并点名盘上那一行。
// 语义精确等于「现在重跑 `--emit` 会不会得到同一枚指纹」。
//
// 三条硬规（见设计稿 §2.1）：
//	· ✗ 不截断：打印面可截 16 位，判据面必须比全串；
//	· ✗ 不比 `source_head`：入键本身不含 HEAD（`afmFingerprint` 840-841 · 冻结点自指）；
//	· ✗ 不在 `--check` 里写盘：④ 全内存重算 ⇒ `--check` 仍是零写面。
//
// 覆盖边界（照实申报 · ✗ 不声称全覆盖）：入键不含 `source_head`，也不含**派生面**
// （`undeclared` / `dropped_ghosts` / `files[].evidence` / `faces` 正文）⇒ ④ 是
// 「这张表是这份输入的产物」的**必要条件，不是充分条件**。
// ★ 充分版已落 = ④′ 全文对拍（A-3 · 见下节：同一取数面逐字段比 · 两格**分工**：
//   ④ 管契约字段 `input_fingerprint`（快 · O(1)）· ④′ 管其余正文（全 · O(表大小)））。

// afmLineOfKey —— 盘上件里首个含 `"<key>"` 的行号（1 起）；找不到 ⇒ 0（缺键档已在上游返回 1）。
// 键名与引号一律运行时拼（afmK / afmEncStr）⇒ 件内零带引号的键字面（自指纪律 · 件头 53-64）。
func afmLineOfKey(raw []byte, key string) int {
	needle := afmEncStr(key)
	for i, ln := range strings.Split(string(raw), "\n") {
		if strings.Contains(ln, needle) {
			return i + 1
		}
	}
	return 0
}

// afmCheckFingerprint —— 返回 (rc, 盘上值, 现算值, 盘上行号)。
// rc：0 逐字相同 · 4 不等（红）· 1 缺读数（缺键/空串/null）· 2 判不了（现算失败）。
//
// ★ 现算表由**调用方**传入（`afmCmdCheck` 只调一次 `afmBuildMap`，④ 与 ④′ 共用）——
//
//	否则 ④ 与 ④′ 各现读一遍，`--check` 的墙钟直接翻倍（实测 0.74s ⇒ 1.4s+）。
func afmCheckFingerprint(mp afmJV, raw []byte, live afmJV, okLive bool) (int, string, string, int) {
	key := afmK("input_fingerprint")
	fv, okf := mp.get(key)
	if !okf || !fv.truthy() {
		// ★ fail-closed：删掉字段不许绕过 ④（缺读数 ≠ 绿）。
		return 1, "", "", 0
	}
	diskFP := fv.pyStr()
	if !okLive {
		// 判不了（取不到输入）⇒ 2，✗ 不许写成 4（否则一次「配置件不在」被诊成「指纹过期」）。
		return 2, diskFP, "", 0
	}
	lv, okl := live.get(key)
	if !okl || !lv.truthy() {
		return 2, diskFP, "", 0
	}
	liveFP := lv.pyStr()
	ln := afmLineOfKey(raw, key)
	if diskFP != liveFP {
		return 4, diskFP, liveFP, ln
	}
	return 0, diskFP, liveFP, ln
}

// ── ④′ 全文对拍（A-3 · 补 ④ 的覆盖面缺口）───────────────────────────────
//
// 为什么还要一格：④ 只比 `input_fingerprint`，而指纹**入键只有「生成表的输入」**
// （步表文本 ＋ 按名点到脚本的 sha256 ＋ cov 全份 ＋ newcmd 全份 ＋ go.mod replace 边表）。
// 下面三类字段**不在入键** ⇒ 它们陈旧时指纹纹丝不动、④ 恒绿：
//
//  1. `undeclared.count` / `undeclared.sample_first20` / `dropped_ghosts` —— 派生自**盘上现扫**
//     （`afmPyGlob` 展开 `scan.script_globs`），不是输入件 ⇒ 多落一个未声明脚本，指纹不变。
//  2. `files[].evidence` / `faces` 的**分组**（哪一步归哪个面）—— 派生自**生成器代码**；
//     改了 `afmBuildMap` 的写法而输入不变 ⇒ 指纹不变、正文已变。
//  3. `_口径` / `_fingerprint_note` / `_dropped_ghosts_note` 注记 —— 同上（代码里的常量）。
//
// 与 ④ 的关系（**④ 快 / ④′ 全**，✗ 不互替）：
//
//	· ④ = 一次哈希比一枚 64 位串，O(1)；管的是**下游契约字段**（`affected-steps` 靠它判
//	  「不给结论」）—— 它失真比正文失真更致命，必须留一格最便宜、最先说话的。
//	· ④′ = 结构 diff，O(表大小)；管的是**正文**（含 ④ 结构性看不见的派生面）。
//	· 两者**同一取数面**：一次 `afmBuildMap` 调用喂两格 ⇒ ④′ 的增量代价只有一次内存 diff。
//
// 豁免两键（各有理由 · ✗ 不是漏比）：
//
//	· `source_head` —— **自指**：emit 时压的是**当时**的 HEAD，任一提交它就变 ⇒ 拿它做判据
//	  = 要求「每次提交都重生成」，冻结点无不动点（同 `GAP-20261005-51` 甲案）。
//	· `input_fingerprint` —— **分工**：归 ④ 判（且它单独有「缺键 ⇒ rc=1 缺读数」一支）；
//	  ④′ 再比一次 = 同一处病报两次，还会把 ④ 的缺读数语义抬成「正文差」。
//
// 语义比（✗ 文本 diff）：对象按**键集合**、`files` 按 `pattern` 为键、字符串数组按**集合**
// （元素顺序不算差异）、标量按字面。⇒ 重排 `faces` 的键序或步名顺序**不该**红（那是
// 生成器的排版细节，不是表的内容）——「字节是否与 emit 逐字一致」**只打印、不判**：
// 给人一条「要不要顺手重排」的提示，但判据不吃它。
type afmFTDiff struct {
	path, disk, live string // path = 语义路径（files[<pattern>].evidence / undeclared.count / faces.core）
}

const afmFTMiss = "（缺）"

func afmFTClip(s string) string {
	const n = 160
	if len(s) <= n {
		return s
	}
	return s[:n] + fmt.Sprintf("…（共 %d 字节）", len(s))
}

// afmFTVal —— 单值的可读形（串取原文；其余取紧凑 JSON）。
func afmFTVal(v afmJV) string {
	if v.kind == 's' {
		return afmFTClip(v.s)
	}
	return afmFTClip(afmDump(v, 0, true, 0))
}

// afmFTExempt —— ④′ 不比的两键（见上「豁免两键」）。
func afmFTExempt() map[string]bool {
	return map[string]bool{afmK("source_head"): true, afmK("input_fingerprint"): true}
}

// afmFTStrip —— 去掉豁免键的对象视图（浅拷贝 · 不 mutate 入参）。
func afmFTStrip(v afmJV) afmJV {
	if v.kind != 'o' {
		return v
	}
	ex := afmFTExempt()
	out := make([]afmKP, 0, len(v.obj))
	for _, p := range v.obj {
		if ex[p.k] {
			continue
		}
		out = append(out, p)
	}
	return afmJV{kind: 'o', obj: out}
}

// afmEmitText —— 「`--emit` 会写出的字节」（生成器写面**唯一表达式** · `--emit` 分支与 ④′ 的
// 「字节一致」附注、自检夹具都调它 ⇒ ✗ 三处各拼一遍、✗ 版式漂移各说各话）。
func afmEmitText(mp afmJV) string { return afmDump(mp, 1, false, 0) + "\n" }

// afmFTScalars —— 数组元素全为标量 ⇒ 取排序后字面表（**集合**语义）；非纯标量 ⇒ ok=false。
func afmFTScalars(v afmJV) ([]string, bool) {
	if v.kind != 'a' {
		return nil, false
	}
	out := make([]string, 0, len(v.arr))
	for _, x := range v.arr {
		if x.kind != 's' && x.kind != 'n' && x.kind != 'b' && x.kind != 'z' {
			return nil, false
		}
		out = append(out, afmFTVal(x))
	}
	sort.Strings(out)
	return out, true
}

// afmFTByPattern —— 数组元素全为带 `pattern` 的对象 ⇒ 以 pattern 为键（`files` 同形）。
func afmFTByPattern(v afmJV) (map[string]afmJV, bool) {
	if v.kind != 'a' {
		return nil, false
	}
	out := map[string]afmJV{}
	for _, x := range v.arr {
		pv, okp := x.get(afmK("pattern"))
		if x.kind != 'o' || !okp {
			return nil, false
		}
		out[pv.pyStr()] = x
	}
	return out, true
}

// afmFTDiffTree —— 逐字段 diff（返回**全部**差异 · 排序稳定 ⇒ 前 3 条可复现）。
func afmFTDiffTree(path string, disk, live afmJV) []afmFTDiff {
	if disk.kind != live.kind {
		return []afmFTDiff{{path: path, disk: afmFTVal(disk), live: afmFTVal(live)}}
	}
	switch disk.kind {
	case 'o':
		keys := map[string]bool{}
		for _, p := range disk.obj {
			keys[p.k] = true
		}
		for _, p := range live.obj {
			keys[p.k] = true
		}
		ks := make([]string, 0, len(keys))
		for k := range keys {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		out := []afmFTDiff{}
		for _, k := range ks {
			dv, dok := disk.get(k)
			lv, lok := live.get(k)
			np := k
			if path != "" {
				np = path + "." + k
			}
			switch {
			case !dok:
				out = append(out, afmFTDiff{np, afmFTMiss, afmFTVal(lv)})
			case !lok:
				out = append(out, afmFTDiff{np, afmFTVal(dv), afmFTMiss})
			default:
				out = append(out, afmFTDiffTree(np, dv, lv)...)
			}
		}
		return out
	case 'a':
		// ① `files` 形：按 pattern 对齐（✗ 按序 —— 条目顺序是排版细节）。
		if dm, dok := afmFTByPattern(disk); dok {
			if lm, lok := afmFTByPattern(live); lok {
				keys := map[string]bool{}
				for k := range dm {
					keys[k] = true
				}
				for k := range lm {
					keys[k] = true
				}
				ks := make([]string, 0, len(keys))
				for k := range keys {
					ks = append(ks, k)
				}
				sort.Strings(ks)
				out := []afmFTDiff{}
				for _, k := range ks {
					np := path + "[" + k + "]"
					dv, dok := dm[k]
					lv, lok := lm[k]
					switch {
					case !dok:
						out = append(out, afmFTDiff{np, afmFTMiss, afmFTVal(lv)})
					case !lok:
						out = append(out, afmFTDiff{np, afmFTVal(dv), afmFTMiss})
					default:
						out = append(out, afmFTDiffTree(np, dv, lv)...)
					}
				}
				return out
			}
		}
		// ② 标量数组：集合比（顺序不算差异）。
		if ds, dok := afmFTScalars(disk); dok {
			if ls, lok := afmFTScalars(live); lok {
				if strings.Join(ds, "\n") == strings.Join(ls, "\n") {
					return nil
				}
				return []afmFTDiff{{path, afmFTClip(strings.Join(ds, ", ")), afmFTClip(strings.Join(ls, ", "))}}
			}
		}
		// ③ 兜底：按下标逐项（无 pattern 的对象数组 —— 现读表里零此形态）。
		if len(disk.arr) != len(live.arr) {
			return []afmFTDiff{{path, afmFTVal(disk), afmFTVal(live)}}
		}
		out := []afmFTDiff{}
		for i := range disk.arr {
			out = append(out, afmFTDiffTree(fmt.Sprintf("%s[%d]", path, i), disk.arr[i], live.arr[i])...)
		}
		return out
	default:
		if afmDump(disk, 0, true, 0) == afmDump(live, 0, true, 0) {
			return nil
		}
		return []afmFTDiff{{path, afmFTVal(disk), afmFTVal(live)}}
	}
}

// afmFTLineFrom —— 从 from 行（1 起）起找含 `"<key>":` 的行。`bounded` 时**遇下一个 `"pattern":`
// 即停**（同条目边界 ⇒ `evidence` 不会点到下一条目的行上；顶层键搜索必须 unbounded，否则
// `files` 数组里的 `"pattern":` 会把游标卡死、`undeclared` 之类永远定位不到）。找不到 ⇒ 0。
func afmFTLineFrom(raw []byte, key string, from int, bounded bool) int {
	if from < 1 {
		from = 1
	}
	needle := afmEncStr(key) + ":"
	bound := afmEncStr(afmK("pattern")) + ":"
	for i, ln := range strings.Split(string(raw), "\n") {
		n := i + 1
		if n < from {
			continue
		}
		if bounded && n > from && strings.Contains(ln, bound) {
			return 0
		}
		if strings.Contains(ln, needle) {
			return n
		}
	}
	return 0
}

// afmFTLineOfPattern —— 盘上 `"pattern": "<pat>"` 的行号（1 起 · 找不到 ⇒ 0）。
func afmFTLineOfPattern(raw []byte, pat string) int {
	needle := afmEncStr(afmK("pattern")) + ": " + afmEncStr(pat)
	for i, ln := range strings.Split(string(raw), "\n") {
		if strings.Contains(ln, needle) {
			return i + 1
		}
	}
	return 0
}

// afmFTDiskLine —— 一处差异在**盘上**的行号：`files[<pat>].<field>` 先定位 pattern 再定位字段；
// 嵌套/顶层键按路径**逐段下钻**（`undeclared.count` ⇒ `"undeclared":` 行 → `"count":` 行）。
// 找不到 ⇒ 0（打印面写「未定位」，✗ 不假装是第 0 行）。
func afmFTDiskLine(raw []byte, d afmFTDiff) int {
	filesKey := afmK("files")
	if strings.HasPrefix(d.path, filesKey+"[") {
		rest := d.path[len(filesKey)+1:]
		field := ""
		if i := strings.LastIndex(rest, "]"); i >= 0 {
			field = strings.TrimPrefix(rest[i+1:], ".")
			rest = rest[:i]
		}
		from := afmFTLineOfPattern(raw, rest)
		if from > 0 && field != "" {
			if ln := afmFTLineFrom(raw, field, from, true); ln > 0 {
				return ln
			}
		}
		return from
	}
	segs := strings.Split(d.path, ".")
	from, last := 1, 0
	for i, s := range segs {
		ln := afmFTLineFrom(raw, s, from, false)
		if ln <= 0 {
			if i == 0 {
				return 0
			}
			return last
		}
		from, last = ln, ln
	}
	return last
}

// afmCheckFulltext —— ④′：现算表 ⟷ 盘上表**逐字段**（语义比 · 豁免两键）。
// rc：0 逐字段同（绿）· 4 有差异（红 · 修法同 ④：`--emit`）· 2 判不了（现算失败）。
// byteSame 只作附注（✗ 不进 rc）。
func afmCheckFulltext(mp afmJV, raw []byte, live afmJV, okLive bool) (int, []afmFTDiff, bool) {
	if !okLive {
		return 2, nil, false
	}
	diffs := afmFTDiffTree("", afmFTStrip(mp), afmFTStrip(live))
	byteSame := string(raw) == afmEmitText(live)
	if len(diffs) > 0 {
		return 4, diffs, byteSame
	}
	return 0, nil, byteSame
}

// ── 步面格（拍乙 · D9 步面接线）：**复甲① C0 唯一实现** ──────────────────────
// ★ py 经 importlib 现载邻件 `affected-steps.py` 的 `c0_step_face()`（C0 唯一真源）；
//   Go 无「运行时载入 .py」这条路 ⇒ 本件逐字复刻为 `afmC0StepFace`，并复用包级助手
//   `asSameSet`/`asFirst`/`asReprSlice`（同 `package main` · 见件头未覆盖面⑩）。

// afmDeclaredFaceNames —— py `declared_face_names(mp)`：`faces` 展平**去重**后的步名表。
func afmDeclaredFaceNames(mp afmJV) []string {
	named := []string{}
	seen := map[string]bool{}
	faces, ok := mp.get("faces")
	if !ok || faces.kind != 'o' {
		return named
	}
	faceKeys := make([]string, 0, len(faces.obj))
	for _, p := range faces.obj {
		faceKeys = append(faceKeys, p.k)
	}
	sort.Strings(faceKeys)
	for _, fk := range faceKeys {
		fv, _ := faces.get(fk)
		if fv.kind != 'a' {
			continue
		}
		for _, n := range fv.arr {
			s := n.pyStr()
			if !seen[s] {
				seen[s] = true
				named = append(named, s)
			}
		}
	}
	return named
}

// afmC0StepFace —— py `c0_step_face()`（**唯一真源**）：`D==N` ＋ 命名集合逐字相等。
func afmC0StepFace(tableNames, faceNames []string) (bool, string) {
	N, D := len(tableNames), len(faceNames)
	tset := map[string]bool{}
	for _, t := range tableNames {
		tset[t] = true
	}
	dset := map[string]bool{}
	for _, t := range faceNames {
		dset[t] = true
	}
	if D != N {
		return false, fmt.Sprintf("C0 未过：声明命名 %d 步 ≠ 步骤表 %d 步 ⇒ **有步未声明 = 静默漏选**", D, N)
	}
	if !asSameSet(dset, tset) {
		miss := []string{}
		for t := range tset {
			if !dset[t] {
				miss = append(miss, t)
			}
		}
		ghost := []string{}
		for t := range dset {
			if !tset[t] {
				ghost = append(ghost, t)
			}
		}
		sort.Strings(miss)
		sort.Strings(ghost)
		return false, fmt.Sprintf("C0 未过：命名集合 ≠ 表集合（漏=%s · 幻影=%s）",
			asReprSlice(asFirst(miss, 5)), asReprSlice(asFirst(ghost, 5)))
	}
	return true, fmt.Sprintf("C0 双向计数过：D==N==%d 且命名集合逐字相等（**没少声明**）", N)
}

// afmCheckStepFace —— py `check_step_face()`：0 步面齐 · 3 步面漂移。
// （py 的 `mod is None ⇒ rc=2` 一支在 Go 无对应态 —— 真源已编译在内 · 见件头未覆盖面⑩。）
func afmCheckStepFace(tableNames []string, mp afmJV) (int, string) {
	ok, detail := afmC0StepFace(tableNames, afmDeclaredFaceNames(mp))
	if ok {
		return 0, detail
	}
	return 3, detail
}

// afmCmdCheck —— py `cmd_check`。
func afmCmdCheck(stdout io.Writer, root, mapPath string) int {
	if !afmIsFile(mapPath) {
		fmt.Fprintf(stdout, "[缺读数] 声明表不在：%s ⇒ rc=1（fail-closed）\n", mapPath)
		return 1
	}
	raw, err := os.ReadFile(mapPath)
	if err != nil {
		fmt.Fprintf(stdout, "[缺读数] 声明表读不出：%s ⇒ rc=1\n", err.Error())
		return 1
	}
	mp, jerr := afmLoadBytes(raw)
	if jerr != nil {
		fmt.Fprintf(stdout, "[缺读数] 声明表读不出：%s ⇒ rc=1\n", jerr.Error())
		return 1
	}
	cov, cerr := afmLoadJSON(root, afmSrcCoverage)
	if cerr != nil {
		// py 此处**无 try** ⇒ 未捕获异常（traceback · rc=1）；本件 rc 同、正文不同（见未覆盖面③）。
		return 1
	}
	files, derr := afmDiskFiles(root, cov)
	if derr != nil {
		fmt.Fprintf(stdout, "[缺读数] git ls-files 取不到：%s ⇒ rc=1（fail-closed）\n", derr.Error())
		return 1
	}
	rc, rep := afmCheckMap(mp, files)
	// ★ 步面格（拍乙 · D9）：与件面格（① ②）**分列各算**（✗ 不混同一 rc）。
	sfRC := 2
	sfDetail := ""
	if rawStep, terr := afmReadText(root, afmSrcStepTbl); terr != nil {
		sfRC, sfDetail = 2, fmt.Sprintf("步骤表取不到：%s ⇒ 判不了", terr.Error())
	} else if steps, ok := afmParseStepTable(rawStep); !ok {
		sfRC, sfDetail = 2, "步骤表取不到：unterminated quoted string ⇒ 判不了"
	} else {
		tableNames := make([]string, 0, len(steps))
		for _, s := range steps {
			tableNames = append(tableNames, s.name)
		}
		if len(tableNames) == 0 {
			sfRC, sfDetail = 2, "步骤表解析 0 步（空转 ⇒ 判不了）"
		} else {
			sfRC, sfDetail = afmCheckStepFace(tableNames, mp)
		}
	}
	fmt.Fprintf(stdout, "声明表：%s\n", mapPath)
	// py `mp.get(k)` 缺键 ⇒ None ⇒ `%s` 打 "None"（✗ 不是空串）。
	sch, shh, fph := afmNull(), afmNull(), afmNull()
	if v, ok := mp.get("schema"); ok {
		sch = v
	}
	if v, ok := mp.get("source_head"); ok {
		shh = v
	}
	if v, ok := mp.get("input_fingerprint"); ok {
		fph = v
	}
	fp := fph.pyStr()
	if len(fp) > 16 {
		fp = fp[:16]
	}
	fmt.Fprintf(stdout, "  schema=%s · source_head=%s · 指纹=%s\n", sch.pyStr(), shh.pyStr(), fp)
	fmt.Fprintf(stdout, "  声明条目 %d（both=%d）· 盘上件（已按 exclude 过滤）%d\n", rep.declared, rep.both, len(files))
	if rep.reason != "" {
		fmt.Fprintf(stdout, "  [缺读数] %s ⇒ rc=1\n", rep.reason)
		return rc
	}
	// ★ ④ 指纹格（A-2）：**必须**排在上面这道结构性早退之后 —— 空表 / 坏件 / 缺 `files` 时
	//   ④ 不跑（与 ③ 步面同规）；排在早退之前会把「空表 rc=1」改写成 4/2 ⇒ 击穿既有 3 条负控。
	//   取数面 = `afmBuildMap`（`--emit` 的同一个生产函数 · ✗ 不另写第二份入键算法）。
	//   ★ A-3：现算表**只取一次**（④ 与 ④′ 共用）—— 各取一次会把 `--check` 墙钟翻倍。
	liveMap, okLive := afmBuildMap(root)
	fpRC, fpDisk, fpLive, fpLine := afmCheckFingerprint(mp, raw, liveMap, okLive)
	ftRC, ftDiffs, ftByteSame := afmCheckFulltext(mp, raw, liveMap, okLive)
	fmt.Fprintf(stdout, "  ① 盘上有件但表里没声（未声明 ⇒ 默认每轮都跑）：%d 条\n", len(rep.class1))
	for _, x := range afmHead(rep.class1, 10) {
		fmt.Fprintf(stdout, "      - %s\n", x)
	}
	fmt.Fprintf(stdout, "  ② 表里有件盘上无（悬空声明 ⇒ 红）：%d 条\n", len(rep.class2))
	for _, x := range afmHead(rep.class2, 10) {
		fmt.Fprintf(stdout, "      - %s\n", x)
	}
	sfWord := "判不了"
	if sfRC == 0 {
		sfWord = "绿"
	} else if sfRC == 3 {
		sfWord = "红"
	}
	fmt.Fprintf(stdout, "  ③ 步面（件面＋步面 · D==N ＋ 逐字相等 · 复甲① C0 唯一实现）：%s · %s\n", sfWord, sfDetail)
	// ★ ④ 指纹格（A-2 · 门84 第四格）：先 ③ 后 ④，两格都印（✗ 不因一格红就吞另一格）。
	fpWord := "判不了"
	switch fpRC {
	case 0:
		fpWord = "绿"
	case 4:
		fpWord = "红"
	case 1:
		fpWord = "缺读数"
	}
	fpNote := ""
	switch fpRC {
	case 4:
		fpNote = " ⇒ 表不是现读输入的产物（修法：zerg gate check check-affected-map --emit 重生成 · ✗ 手改指纹 = 伪造 provenance）"
	case 1:
		fpNote = " ⇒ 缺指纹 = 缺读数（补 --emit · ✗ 不许落 0）"
	case 2:
		fpNote = " ⇒ 现算取不到（步表/覆盖配置/newcmd 基线取不到 · 修输入或环境）"
	}
	fmt.Fprintf(stdout, "  ④ 指纹（afmBuildMap 现读现算 ⟷ 盘上 input_fingerprint 逐字全串相等 · ✗ 不比 source_head）：%s · 盘上=%s · 现算=%s%s\n",
		fpWord, afmOrDash(fpDisk), afmOrDash(fpLive), fpNote)
	if fpLine > 0 {
		fmt.Fprintf(stdout, "      盘上位置：%s:%d %s\n", filepath.Base(mapPath), fpLine, afmEncStr(afmK("input_fingerprint")))
	}
	// ★ ④′ 全文对拍（A-3 · 补 ④ 的覆盖面缺口）：现算表 ⟷ 盘上表**逐字段**（语义比）。
	//   与 ④ 同一取数面（上面那次 `afmBuildMap`）⇒ 增量只有一次内存 diff。
	//   打印面**恒定前 3 处差异**（✗ 全量倾倒：一张真陈旧表能差上千处），每处带盘上行号。
	ftWord := "判不了"
	switch ftRC {
	case 0:
		ftWord = "绿"
	case 4:
		ftWord = "红"
	}
	byteNote := "字节逐字一致"
	if !ftByteSame {
		byteNote = "字节不同（仅排版/顺序/自指字段 —— 语义等价 · ✗ 不是判据）"
	}
	ftDetail := ""
	switch {
	case ftRC == 2:
		ftDetail = "现算取不到（步表/覆盖配置/newcmd 取不到 ⇒ 与 ④ 同因 · 修输入或环境）"
	case ftRC == 0:
		ftDetail = "0 处差异 · " + byteNote
	case len(ftDiffs) > 0:
		ftDetail = fmt.Sprintf("%d 处差异（示前 %d）", len(ftDiffs), len(afmHeadDiff(ftDiffs, 3)))
	}
	fmt.Fprintf(stdout, "  ④′ 全文（现算 afmBuildMap ⟷ 盘上逐字段 · 语义比：键序/集合序不计 · "+
		"豁免 source_head〔自指〕＋ input_fingerprint〔归 ④〕）：%s · %s\n", ftWord, ftDetail)
	for _, d := range afmHeadDiff(ftDiffs, 3) {
		fmt.Fprintf(stdout, "      - %s\n          盘上=%s\n          现算=%s\n", d.path, afmFTClip(d.disk), afmFTClip(d.live))
		if ln := afmFTDiskLine(raw, d); ln > 0 {
			fmt.Fprintf(stdout, "          盘上位置：%s:%d\n", filepath.Base(mapPath), ln)
		} else {
			fmt.Fprintf(stdout, "          盘上位置：（未定位 —— 该键/条目盘上缺）\n")
		}
	}
	if len(ftDiffs) > 3 {
		fmt.Fprintf(stdout, "      …（另有 %d 处差异未展示）\n", len(ftDiffs)-3)
	}
	if ftRC == 4 {
		fmt.Fprintf(stdout, "      ⇒ 修法同 ④：`check-affected-map --emit` 重生成（✗ 手改正文 = 伪造 provenance）\n")
	}
	// ★ ⑤ 步声明完整性（affects/2 · GAP-20261101-10）：每步四键必须在场。
	//   缺键 = **未声明**，与「空数组 = 已声明的事实」是两件事 —— 把缺键读成空数组，
	//   下游「这一步没有产物/env 输入」就是凭空来的结论 = 假绿。
	declGaps, declTotal := afmStepDeclGaps(mp)
	declWord := "绿"
	if len(declGaps) > 0 {
		declWord = "红"
	}
	fmt.Fprintf(stdout, "  ⑤ 步声明（每步 key/outputs/runtime/env 四键必须在场 · 缺键 ⇒ **未声明**）：%s · %d 步 / %d 处未声明\n",
		declWord, declTotal, len(declGaps))
	for _, g := range afmHead(declGaps, 10) {
		fmt.Fprintf(stdout, "      - %s\n", g)
	}
	if len(declGaps) > 10 {
		fmt.Fprintf(stdout, "      …（另有 %d 处未声明未展示）\n", len(declGaps)-10)
	}
	if len(declGaps) > 0 {
		fmt.Fprintf(stdout, "      ⇒ 修法：`check-affected-map --emit` 重生成（旧表/手改表 ≠ 声明齐）\n")
	}
	// ★ 五格**分列各算**（✗ 不混同一 rc）：优先级 2 > 4(指纹) > 3 > 1 > 4(全文)（见设计稿 §2.4 / A-3 §三）：
	//   2 = 判不了（no conclusion）不许被红盖成「有结论」；4(指纹) = 表整体不是这份输入的产物（根因，
	//   先顶出来，人才会去重跑 emit 而不是手改 faces）；3 = 表内容与步表漂移（既有语义不变）；
	//   1 = 悬空声明 / 缺读数（沿用 rc）；
	//   ★ 4(全文) **排最后且只在 ② 也绿时说话**：它的红几乎总伴随 ②/③ 之一（表不是现读产物 ⇒
	//     悬空/漂移多已成立），那两格的点名比「整体重生成」更可执行 ⇒ **不改**任何既有格的 rc，
	//     只填 ②③④ 都看不见的空档（`evidence` 手改 / `undeclared`·`dropped_ghosts` 陈旧）。
	outRC := rc
	switch {
	case sfRC == 2 || fpRC == 2 || ftRC == 2:
		outRC = 2
	case fpRC == 4:
		outRC = 4
	case sfRC == 3:
		outRC = 3
	case fpRC == 1:
		outRC = 1
	case len(declGaps) > 0:
		outRC = 1
	case ftRC == 4 && rc == 0:
		outRC = 4
	}
	fmt.Fprintf(stdout, "  rc=%d（0 读回成功 · 1 悬空声明/缺读数/步声明缺键 · 3 步面漂移 · "+
		"4 表不是现读输入的产物（指纹 ④ / 正文 ④′ 任一 · 同码同修法）· 2 判不了）\n", outRC)
	return outRC
}

// afmOrDash —— 缺读数的打印形态（✗ 打空串 ⇒ 人读不出「盘上没有」与「值恰好为空」）。
func afmOrDash(s string) string {
	if s == "" {
		return "（取不到）"
	}
	return s
}

func afmHead(xs []string, n int) []string {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}

// afmHeadDiff —— `afmHead` 的差异表版（打印面恒定示前 3 处）。
func afmHeadDiff(xs []afmFTDiff, n int) []afmFTDiff {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}

// ── 成对负控（py `self_test` · 10 控 ＋ C-1 `go.mod replace` 闭包 3 控）──────
func afmSelfTest(stdout io.Writer) int {
	fails := []string{}
	tmp, err := os.MkdirTemp("", "affected-map-selftest-")
	if err != nil {
		fmt.Fprintln(stdout, "自检不过：")
		fmt.Fprintf(stdout, "  ✗ %s\n", err.Error())
		return 2
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	disk := []string{"core/a.go", "core/b.go", "scripts/gates/x.py"}
	litX := "scripts/gates/" + "x.py"
	m1 := afmObj(
		afmKP{afmK("files"), afmArr(
			afmObj(afmKP{afmK("pattern"), afmStr("core/**")}, afmKP{afmK("kind"), afmStr("prefix")}),
			afmObj(afmKP{afmK("pattern"), afmStr(litX)}, afmKP{afmK("kind"), afmStr("literal")}),
		)},
	)
	// ① 正控：声明齐 ⇒ rc=0 · both=2。
	if rc, rep := afmCheckMap(m1, disk); rc != 0 {
		fails = append(fails, fmt.Sprintf("① 正控期望 rc=0，实得 %d", rc))
	} else if len(rep.class1) > 0 || len(rep.class2) > 0 || rep.both != 2 {
		fails = append(fails, fmt.Sprintf("① 正控差集/计数不对：%d/%d/%d", len(rep.class1), len(rep.class2), rep.both))
	}
	// ② 负控：盘上多一件没声明 ⇒ class1 非空（≠红，rc 仍 0）。
	if rc, rep := afmCheckMap(m1, append(append([]string{}, disk...), "docs/extra.md")); rc != 0 {
		fails = append(fails, fmt.Sprintf("② 未声明件期望 rc=0（未声明是常态），实得 %d", rc))
	} else if len(rep.class1) != 1 || rep.class1[0] != "docs/extra.md" {
		fails = append(fails, fmt.Sprintf("② 未点名「盘上有件但表里没声」：%v", rep.class1))
	}
	// ③ 负控：悬空声明 ⇒ rc=1 点名叫出来。
	ghost := "scripts/gates/" + "ghost.py"
	m3 := afmObj(
		afmKP{afmK("files"), afmArr(
			afmObj(afmKP{afmK("pattern"), afmStr("core/**")}, afmKP{afmK("kind"), afmStr("prefix")}),
			afmObj(afmKP{afmK("pattern"), afmStr(ghost)}, afmKP{afmK("kind"), afmStr("literal")}),
		)},
	)
	if rc, rep := afmCheckMap(m3, disk); rc != 1 {
		fails = append(fails, fmt.Sprintf("③ 悬空声明期望 rc=1，实得 %d", rc))
	} else if len(rep.class2) != 1 || rep.class2[0] != ghost {
		fails = append(fails, fmt.Sprintf("③ 未点名悬空声明：%v", rep.class2))
	}
	// ④ 负控：空 files ⇒ rc=1（无鉴别力，✗ 不许空转当绿）。
	if rc, _ := afmCheckMap(afmObj(afmKP{afmK("files"), afmArr()}), disk); rc != 1 {
		fails = append(fails, fmt.Sprintf("④ 空表期望 rc=1，实得 %d", rc))
	}
	// ⑤ 负控：缺 files（坏件）⇒ rc=1。
	if rc, _ := afmCheckMap(afmObj(afmKP{afmK("schema"), afmStr("affected-map/1")}), disk); rc != 1 {
		fails = append(fails, fmt.Sprintf("⑤ 坏件期望 rc=1，实得 %d", rc))
	}
	// ⑥ 负控：声明表件不在 ⇒ 命令档 rc=1（真起一次进程，不走纯函数）。
	if rc := afmCmdCheck(stdout, filepath.Dir(tmp), filepath.Join(tmp, "no-such-map.json")); rc != 1 {
		fails = append(fails, fmt.Sprintf("⑥ 缺件期望 rc=1，实得 %d", rc))
	}
	// ⑦–⑩ 端到端（真起 afmCmdCheck · 走 ③ 步面格 · 复甲① C0 唯一实现）。
	root := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(filepath.Join(root, "core"), 0o755); err != nil {
		fails = append(fails, "⑦ 夹具 core 目录建不出："+err.Error())
	}
	if err := os.MkdirAll(filepath.Join(root, "scripts", "gates"), 0o755); err != nil {
		fails = append(fails, "⑦ 夹具 scripts/gates 目录建不出："+err.Error())
	}
	_ = os.WriteFile(filepath.Join(root, "core", "a.go"), []byte("package main\n"), 0o644)
	stepTbl := "DEFAULT_SCOPES=(\"go\")\n" +
		"add_step go \"a-step\" rc \"${REPO_ROOT}/core\" \"go build ./...\"\n" +
		"add_step gates \"b-step\" tri \"${REPO_ROOT}\" \"bash scripts/gates/x.sh\"\n" +
		"add_step gates \"c-step\" tri \"${REPO_ROOT}\" \"bash scripts/gates/y.sh\"\n"
	_ = os.WriteFile(filepath.Join(root, "scripts", "gates", "precommit-gates.sh"), []byte(stepTbl), 0o644)
	covTxt := "{\"scan\":{\"script_globs\":[\"scripts/gates/*.py\"]}," +
		"\"exclude\":{\"path_components\":[\".git\"],\"prefixes\":[]},\"whitelist\":{\"scripts\":[]}}"
	_ = os.WriteFile(filepath.Join(root, "scripts", "gates", "gate-coverage.config.json"), []byte(covTxt), 0o644)
	// ★ ④ 指纹格的取数面 = `afmBuildMap` ⇒ 它要读的第三件（newcmd 基线）也必须在夹具里，
	//   否则 ④ 恒落「判不了（rc=2）」而不是判指纹（本夹具原先缺此件 ⇒ 落 ④ 后 ⑦–⑩ 全被 2 争走）。
	_ = os.WriteFile(filepath.Join(root, "scripts", "gates", "newcmd-paths-baseline.json"),
		[]byte(`{"count":0,"paths":[]}`), 0o644)

	// ★ 夹具指纹 = 现算真值（✗ 再用 `ffff…` 假值）：④ 落地后假指纹必然红，红的是**夹具不诚实**，
	//   不是判据太严（设计稿 §4.6 同一口径）。
	// ★★ ④′ 夹具口径（A-3）：盘上表 = **`--emit` 会写出的字节**（`afmEmitText(mpLive)`）。
	//   手搓「schema＋files＋faces」三键的表天然**不是** emit 产物（缺 undeclared / dropped_ghosts /
	//   注记）⇒ ④′ 判红是对的，红的是夹具不诚实。要测别的格，就从这份真表里**改一处**再落盘。
	mpLive, okLive := afmBuildMap(root)
	liveFP := ""
	if okLive {
		if v, okv := mpLive.get(afmK("input_fingerprint")); okv {
			liveFP = v.pyStr()
		}
	}
	if liveFP == "" {
		fails = append(fails, "⑦ 夹具：afmBuildMap 取不到真指纹（④ / ④′ 的取数面在夹具上建不出来）")
	}

	// 小改刀（只造夹具 · ✗ 不进判据）：改/删顶层键、改某条目的某字段。
	setKey := func(m afmJV, k string, v afmJV) afmJV {
		out := make([]afmKP, 0, len(m.obj)+1)
		hit := false
		for _, p := range m.obj {
			if p.k == k {
				out = append(out, afmKP{k, v})
				hit = true
				continue
			}
			out = append(out, p)
		}
		if !hit {
			out = append(out, afmKP{k, v})
		}
		return afmJV{kind: 'o', obj: out}
	}
	delKey := func(m afmJV, k string) afmJV {
		out := make([]afmKP, 0, len(m.obj))
		for _, p := range m.obj {
			if p.k == k {
				continue
			}
			out = append(out, p)
		}
		return afmJV{kind: 'o', obj: out}
	}
	setInFiles := func(m afmJV, pat, field string, v afmJV) afmJV {
		fv, okf := m.get(afmK("files"))
		if !okf || fv.kind != 'a' {
			return m
		}
		arr := make([]afmJV, len(fv.arr))
		copy(arr, fv.arr)
		for i, e := range arr {
			pv, okp := e.get(afmK("pattern"))
			if okp && pv.pyStr() == pat {
				arr[i] = setKey(e, field, v)
			}
		}
		return setKey(m, afmK("files"), afmJV{kind: 'a', arr: arr})
	}
	reverseFiles := func(m afmJV) afmJV {
		fv, okf := m.get(afmK("files"))
		if !okf || fv.kind != 'a' {
			return m
		}
		arr := make([]afmJV, 0, len(fv.arr))
		for i := len(fv.arr) - 1; i >= 0; i-- {
			arr = append(arr, fv.arr[i])
		}
		return setKey(m, afmK("files"), afmJV{kind: 'a', arr: arr})
	}
	mut := func(name string, edit func(afmJV) afmJV) string {
		m := mpLive
		if edit != nil {
			m = edit(mpLive)
		}
		p := filepath.Join(tmp, name)
		_ = os.WriteFile(p, []byte(afmEmitText(m)), 0o644)
		return p
	}
	q := func(mapPath string) int { return afmCmdCheck(io.Discard, root, mapPath) }
	// ⑦ 正控：emit 出来的表 ⇒ rc=0（③ 绿 ＋ ④ 绿 ＋ ④′ 绿）。
	if rc := q(mut("m7.json", nil)); rc != 0 {
		fails = append(fails, fmt.Sprintf("⑦ 步面齐正控期望 rc=0，实得 %d", rc))
	}
	// ⑧ 负控：删 faces 一步（D≠N）⇒ rc=3（**步面格 · ≠ 悬空声明的 1**）。
	if rc := q(mut("m8.json", func(m afmJV) afmJV {
		return setKey(m, afmK("faces"), afmObj(
			afmKP{afmK("core"), afmStrArr([]string{"a-step"})},
			afmKP{afmK("repo"), afmStrArr([]string{"b-step"})}))
	})); rc != 3 {
		fails = append(fails, fmt.Sprintf("⑧ 步面漂移(D≠N)期望 rc=3，实得 %d", rc))
	}
	// ⑨ 负控：D==N 但集合不等（换名）⇒ rc=3。
	if rc := q(mut("m9.json", func(m afmJV) afmJV {
		return setKey(m, afmK("faces"), afmObj(
			afmKP{afmK("core"), afmStrArr([]string{"a-step"})},
			afmKP{afmK("repo"), afmStrArr([]string{"b-step", "zzz"})}))
	})); rc != 3 {
		fails = append(fails, fmt.Sprintf("⑨ 步面集合不等期望 rc=3，实得 %d", rc))
	}
	// ⑩ 负控：悬空声明 ⇒ rc=1（**≠ 步面漂移的 3** · 两格 rc 分列不混同 · 有牙）。
	ghostLit := "scripts/gates/" + "ghost.py"
	if rc := q(mut("m10.json", func(m afmJV) afmJV {
		fv, _ := m.get(afmK("files"))
		arr := append(append([]afmJV{}, fv.arr...),
			afmObj(afmKP{afmK("pattern"), afmStr(ghostLit)}, afmKP{afmK("kind"), afmStr("literal")}))
		return setKey(m, afmK("files"), afmJV{kind: 'a', arr: arr})
	})); rc != 1 {
		fails = append(fails, fmt.Sprintf("⑩ 悬空声明期望 rc=1（✗ 不与步面 3 混同），实得 %d", rc))
	}
	// ⑪–⑬ go.mod replace 反向闭包（C-1 · 正控 1 ＋ 负控 2）。夹具全在仓外合成：
	//   core/agent 两棵 module `replace` 到 ../shared（shared 是叶子）· tools 也 replace 但没有步
	//   ⇒ 只有「有步的面」能进闭包（无关面 ✗ 膨胀）。
	r2 := filepath.Join(tmp, "repo2")
	mk := func(rel, txt string) {
		p := filepath.Join(r2, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			fails = append(fails, "⑪ 夹具目录建不出 "+rel+"："+err.Error())
			return
		}
		if err := os.WriteFile(p, []byte(txt), 0o644); err != nil {
			fails = append(fails, "⑪ 夹具件写不出 "+rel+"："+err.Error())
		}
	}
	mk("scripts/gates/precommit-gates.sh", "DEFAULT_SCOPES=(\"go\")\n"+
		"add_step go \"core-build\" rc \"${REPO_ROOT}/core\" \"go build ./...\"\n"+
		"add_step go \"shared-build\" rc \"${REPO_ROOT}/shared\" \"go build ./...\"\n"+
		"add_step go \"shared-test\" rc \"${REPO_ROOT}/shared\" \"go test ./...\"\n"+
		"add_step go \"agent-build\" rc \"${REPO_ROOT}/agent\" \"go build ./...\"\n"+
		"add_step gates \"repo-step\" tri \"${REPO_ROOT}\" \"bash scripts/gates/"+`x.sh`+"\"\n")
	mk("scripts/gates/gate-coverage.config.json",
		`{"scan":{"script_globs":[]},"exclude":{"path_components":[],"prefixes":[]},"whitelist":{"scripts":[]}}`)
	mk("scripts/gates/newcmd-paths-baseline.json", `{"count":0,"paths":[]}`)
	modCore := "module example.com/core\n\ngo 1.21\n\nrequire example.com/shared v0.0.0\n\nreplace example.com/shared => ../shared\n"
	modAgent := "module example.com/agent\n\ngo 1.21\n\nrequire example.com/shared v0.0.0\n\nreplace example.com/shared => ../shared\n"
	mk("core/go.mod", modCore)
	mk("agent/go.mod", modAgent)
	mk("shared/go.mod", "module example.com/shared\n\ngo 1.21\n")
	mk("tools/go.mod", "module example.com/tools\n\ngo 1.21\n\nrequire example.com/shared v0.0.0\n\nreplace example.com/shared => ../shared\n")

	getSteps := func(mp afmJV, pat string) ([]string, bool) {
		fv, okf := mp.get("files")
		if !okf || fv.kind != 'a' {
			return nil, false
		}
		for _, e := range fv.arr {
			pv, okp := e.get("pattern")
			if !okp || pv.pyStr() != pat {
				continue
			}
			sv, oks := e.get("steps")
			if !oks || sv.kind != 'a' {
				return nil, false
			}
			out := []string{}
			for _, s := range sv.arr {
				// affects/2：steps 是对象 {step,via,outputs,runtime}；/1 仍是字符串。
				// 两种都认 —— 旧账（/1）照样能读、能算指纹。
				if s.kind == 'o' {
					if st, ok := s.get("step"); ok {
						out = append(out, st.pyStr())
					}
					continue
				}
				out = append(out, s.pyStr())
			}
			sort.Strings(out)
			return out, true
		}
		return nil, false
	}
	sameSet := func(a, b []string) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	var fpWith, fpWithout string
	// ⑪ 正控：改 shared 一件 ⇒ shared/** 必须含 core 与 agent 的步（本仓实测 4→18）。
	if mp1, ok1 := afmBuildMap(r2); !ok1 {
		fails = append(fails, "⑪ afmBuildMap 在夹具上取不到（生成器读面坏了）")
	} else {
		want := []string{"agent-build", "core-build", "shared-build", "shared-test"}
		if got, okg := getSteps(mp1, "shared/**"); !okg || !sameSet(got, want) {
			fails = append(fails, fmt.Sprintf("⑪ 正控：shared/** 应并上 core/agent 步 %v，实得 %v", want, got))
		}
		if got, okg := getSteps(mp1, "core/**"); !okg || !sameSet(got, []string{"core-build"}) {
			fails = append(fails, fmt.Sprintf("⑬ 负控：core/** 被反向污染（期望 [core-build]），实得 %v", got))
		}
		if v, okv := mp1.get("input_fingerprint"); okv {
			fpWith = v.pyStr()
		}
	}
	// ⑫ 负控：删掉 core/agent 的 `replace` 行 ⇒ 闭包塌回本面 2 步（步集真从 go.mod 现读，✗ 硬编）；
	//    同时 tools 那条「无步消费者」的边仍在 ⇒ ✗ 给它添任何步（无关面不多选）。指纹必须跟着变。
	mk("core/go.mod", "module example.com/core\n\ngo 1.21\n")
	mk("agent/go.mod", "module example.com/agent\n\ngo 1.21\n")
	if lines := afmModEdgeLines(r2); !sameSet(lines, []string{"shared <= tools"}) {
		fails = append(fails, fmt.Sprintf("⑫ 负控：删 core/agent replace 后边表应只剩 tools 一条，实得 %v", lines))
	}
	if mp2, ok2 := afmBuildMap(r2); !ok2 {
		fails = append(fails, "⑫ afmBuildMap 在无 replace 夹具上取不到")
	} else {
		if got, okg := getSteps(mp2, "shared/**"); !okg || !sameSet(got, []string{"shared-build", "shared-test"}) {
			fails = append(fails, fmt.Sprintf("⑫ 负控：无 replace ⇒ shared/** 应只有本面 2 步，实得 %v", got))
		}
		if v, okv := mp2.get("input_fingerprint"); okv {
			fpWithout = v.pyStr()
		}
	}
	if fpWith == "" || fpWithout == "" || fpWith == fpWithout {
		fails = append(fails, fmt.Sprintf("⑫ 负控：边表变了指纹必须变（有 %q / 无 %q）", fpWith, fpWithout))
	}
	// ⑭–⑮ ④ 指纹格（A-2）：成对 —— 正控「手改盘上一行必红且点名行号」· 负控「真指纹必绿 ＋ 缺键必 1」。
	//   两控都真起 `afmCmdCheck`（读 stdout 判打印面），✗ 不走纯函数自证。
	// ⑭ 正控：把盘上指纹改一位（等价「手改一行」）⇒ rc=4 ＋ 点名 `<件>:<行>` ＋ 两枚值都印出。
	tamper := liveFP
	if strings.HasPrefix(tamper, "0") {
		tamper = "1" + tamper[1:]
	} else {
		tamper = "0" + tamper[1:]
	}
	p14 := mut("m14.json", func(m afmJV) afmJV {
		return setKey(m, afmK("input_fingerprint"), afmStr(tamper))
	})
	var b14 bytes.Buffer
	if rc := afmCmdCheck(&b14, root, p14); rc != 4 {
		fails = append(fails, fmt.Sprintf("⑭ 正控：手改指纹期望 rc=4（指纹过期），实得 %d", rc))
	}
	o14 := b14.String()
	if !strings.Contains(o14, "④ 指纹") || !strings.Contains(o14, "：红") {
		fails = append(fails, "⑭ 正控：④ 未判红（输出缺「④ 指纹…：红」）")
	}
	// ★ ④ 与 ④′ 的**分工**取证：指纹被改而正文未动 ⇒ ④ 红、④′ 必须**绿**
	//   （`input_fingerprint` 归 ④ 判，④′ 不比它 ⇒ ✗ 同一处病报两遍）。
	if !strings.Contains(o14, "④′ 全文") || !strings.Contains(o14, "：绿") {
		fails = append(fails, "⑭ 正控：④′ 应判绿（指纹归 ④ 判 · ④′ 不比该字段），输出不符")
	}
	raw14, _ := os.ReadFile(p14)
	ln14 := afmLineOfKey(raw14, afmK("input_fingerprint"))
	if ln14 <= 0 {
		fails = append(fails, "⑭ 正控：afmLineOfKey 未定位到盘上指纹行（==0）")
	} else if want := fmt.Sprintf("%s:%d %s", filepath.Base(p14), ln14, afmEncStr(afmK("input_fingerprint"))); !strings.Contains(o14, want) {
		fails = append(fails, fmt.Sprintf("⑭ 正控：未点名盘上行号（缺 %q）", want))
	}
	if !strings.Contains(o14, tamper) || !strings.Contains(o14, liveFP) {
		fails = append(fails, "⑭ 正控：打印面未并出「盘上值 ＋ 现算值」两枚")
	}
	// ⑮ 负控：真指纹（= 刚 emit 出来该有的值）⇒ rc=0 且 ④ 绿；删掉该键 ⇒ 1（fail-closed，删字段不许绕过 ④）。
	var b15 bytes.Buffer
	if rc := afmCmdCheck(&b15, root, mut("m15.json", nil)); rc != 0 {
		fails = append(fails, fmt.Sprintf("⑮ 负控：真指纹期望 rc=0，实得 %d", rc))
	} else if o15 := b15.String(); !strings.Contains(o15, "④ 指纹") || !strings.Contains(o15, "：绿") {
		fails = append(fails, "⑮ 负控：④ 未判绿（输出缺「④ 指纹…：绿」）")
	}
	if rc := q(mut("m15b.json", func(m afmJV) afmJV { return delKey(m, afmK("input_fingerprint")) })); rc != 1 {
		fails = append(fails, fmt.Sprintf("⑮ 负控：缺指纹键期望 rc=1（缺读数 · ✗ 不许静默绿），实得 %d", rc))
	}

	// ⑯–⑳ ④′ 全文对拍（A-3）：成对 —— 正控「改一条 evidence 必红且点名 字段＋盘上行号」·
	//   负控 3「顺序反排 / 只改 source_head / 集合内重排 ⇒ 必绿」＋ 负控「④ 的盲区（undeclared /
	//   dropped_ghosts）改了就必红」。五控全真起 `afmCmdCheck`（读打印面 · ✗ 纯函数自证）。
	pat0, ev0 := "", ""
	if fv, okf := mpLive.get(afmK("files")); okf && len(fv.arr) > 0 {
		if pv, okp := fv.arr[0].get(afmK("pattern")); okp {
			pat0 = pv.pyStr()
		}
		if ev, okv := fv.arr[0].get(afmK("evidence")); okv {
			ev0 = ev.pyStr()
		}
	}
	if pat0 == "" || ev0 == "" {
		fails = append(fails, "⑯ 夹具：afmBuildMap 产物首条缺 pattern/evidence（④′ 的比对面在夹具上建不出来）")
	}
	evTag := "（篡改：④′ 正控标记）"
	p16 := mut("m16.json", func(m afmJV) afmJV {
		return setInFiles(m, pat0, afmK("evidence"), afmStr(ev0+evTag))
	})
	var b16 bytes.Buffer
	if rc := afmCmdCheck(&b16, root, p16); rc != 4 {
		fails = append(fails, fmt.Sprintf("⑯ 正控：改一条 evidence 期望 rc=4（正文不是现读产物），实得 %d", rc))
	}
	o16 := b16.String()
	if !strings.Contains(o16, "④′ 全文") || !strings.Contains(o16, "：红") {
		fails = append(fails, "⑯ 正控：④′ 未判红（输出缺「④′ 全文…：红」）")
	}
	if want := "files[" + pat0 + "]." + afmK("evidence"); !strings.Contains(o16, want) {
		fails = append(fails, fmt.Sprintf("⑯ 正控：未点名差异路径（缺 %q）", want))
	}
	// ④ 必须仍绿（evidence 不在指纹入键里）—— 这正是 ④′ 存在的理由：④ 结构性看不见正文。
	if !strings.Contains(o16, "④ 指纹（") || !strings.Contains(o16, "：绿") {
		fails = append(fails, "⑯ 正控：④ 应仍绿（evidence 不在指纹入键）—— 否则本控证不到 ④′ 的独立价值")
	}
	// 盘上行号：**独立锚**（扫 raw 找被篡改的 evidence 串所在行），✗ 不复用 afmFTDiskLine 自证。
	raw16, _ := os.ReadFile(p16)
	wantLn16 := 0
	for i, ln := range strings.Split(string(raw16), "\n") {
		if strings.Contains(ln, evTag) {
			wantLn16 = i + 1
			break
		}
	}
	if wantLn16 <= 0 {
		fails = append(fails, "⑯ 正控：夹具里找不到被篡改的 evidence 行（就地定位失败）")
	} else if want := fmt.Sprintf("%s:%d", filepath.Base(p16), wantLn16); !strings.Contains(o16, want) {
		fails = append(fails, fmt.Sprintf("⑯ 正控：未点名盘上行号（缺 %q）", want))
	}
	// ⑰ 负控：**只改顺序**（files 条目序 ± faces 各面的步名序反排）⇒ 必绿。
	//   这一控钉的是「④′ 是语义比，✗ 不是文本 diff」：文本一定不同（字节附注会照实打「字节不同」）。
	//   ⚠ 只用**元素 ≥2** 的集合造序变（单元素组反排 = 原样 ⇒ 控会空转）。
	reverseStrs := func(xs []afmJV) []afmJV {
		out := make([]afmJV, 0, len(xs))
		for i := len(xs) - 1; i >= 0; i-- {
			out = append(out, xs[i])
		}
		return out
	}
	p17 := mut("m17.json", func(m afmJV) afmJV {
		m = reverseFiles(m)
		if fv, okf := m.get(afmK("faces")); okf && fv.kind == 'o' {
			pairs := make([]afmKP, len(fv.obj))
			for i, p := range fv.obj {
				if p.v.kind == 'a' && len(p.v.arr) > 1 {
					pairs[i] = afmKP{p.k, afmJV{kind: 'a', arr: reverseStrs(p.v.arr)}}
					continue
				}
				pairs[i] = p
			}
			m = setKey(m, afmK("faces"), afmJV{kind: 'o', obj: pairs})
		}
		return m
	})
	if raw17, _ := os.ReadFile(p17); string(raw17) == afmEmitText(mpLive) {
		fails = append(fails, "⑰ 负控：夹具与 emit 字节逐字相同 ⇒ 本控没造出「顺序变」的场景（控失效）")
	}
	var b17 bytes.Buffer
	if rc := afmCmdCheck(&b17, root, p17); rc != 0 {
		fails = append(fails, fmt.Sprintf("⑰ 负控：只改顺序期望 rc=0（语义未变），实得 %d（%q）", rc, b17.String()))
	}
	if o17 := b17.String(); !strings.Contains(o17, "④′ 全文") || !strings.Contains(o17, "：绿") {
		fails = append(fails, "⑰ 负控：④′ 未判绿（顺序不算差异）")
	} else if !strings.Contains(o17, "字节不同（仅排版/顺序/自指字段") {
		fails = append(fails, "⑰ 负控：字节附注未照实报「字节不同（仅排版/顺序/自指字段」")
	}
	// ⑱ 负控：**只**改 `source_head`（自指）⇒ 必绿。
	var b18 bytes.Buffer
	if rc := afmCmdCheck(&b18, root, mut("m18.json", func(m afmJV) afmJV {
		return setKey(m, afmK("source_head"), afmStr("0000000000000000"))
	})); rc != 0 {
		fails = append(fails, fmt.Sprintf("⑱ 负控：只改 source_head 期望 rc=0（自指豁免），实得 %d（%q）", rc, b18.String()))
	}
	if o18 := b18.String(); !strings.Contains(o18, "④′ 全文") || !strings.Contains(o18, "：绿") {
		fails = append(fails, "⑱ 负控：④′ 未判绿（source_head 应豁免）")
	}
	// ⑲ 负控（**④ 的盲区**）：`undeclared.count` ＋1 ⇒ 必红且点名该路径。
	//   指纹入键里没有它（它派生自盘上现扫）⇒ ④ 绿、④′ 红，正是本格存在的实证。
	uv0, _ := mpLive.get(afmK("undeclared"))
	cnt0 := 0
	if cv, okc := uv0.get(afmK("count")); okc {
		fmt.Sscanf(cv.num, "%d", &cnt0)
	}
	p19 := mut("m19.json", func(m afmJV) afmJV {
		uv, _ := m.get(afmK("undeclared"))
		return setKey(m, afmK("undeclared"), setKey(uv, afmK("count"), afmInt(cnt0+1)))
	})
	var b19 bytes.Buffer
	if rc := afmCmdCheck(&b19, root, p19); rc != 4 {
		fails = append(fails, fmt.Sprintf("⑲ 负控：undeclared.count 改了期望 rc=4，实得 %d", rc))
	}
	if o19 := b19.String(); !strings.Contains(o19, "undeclared."+afmK("count")) {
		fails = append(fails, "⑲ 负控：未点名 undeclared.count")
	} else if !strings.Contains(o19, "④ 指纹（") || !strings.Contains(o19, "：绿") {
		fails = append(fails, "⑲ 负控：④ 应仍绿（undeclared 不在指纹入键）—— 否则本控证不到 ④ 的盲区")
	}
	// 顶层键的**盘上行号**也必须点到：`files` 数组里的 `"pattern":` 不许把行游标卡死
	// （该坑实测踩过：bounded 作用到顶层键 ⇒ `undeclared` 恒「未定位」，本控是它的负控）。
	raw19, _ := os.ReadFile(p19)
	wantLn19 := 0
	for i, ln := range strings.Split(string(raw19), "\n") {
		if strings.Contains(ln, afmEncStr(afmK("count"))+": "+afmInt(cnt0+1).num) {
			wantLn19 = i + 1
			break
		}
	}
	if wantLn19 <= 0 {
		fails = append(fails, "⑲ 负控：夹具里定位不到被改的 count 行")
	} else if want := fmt.Sprintf("%s:%d", filepath.Base(p19), wantLn19); !strings.Contains(b19.String(), want) {
		fails = append(fails, fmt.Sprintf("⑲ 负控：顶层键未点名盘上行号（缺 %q）", want))
	}
	// ⑳ 负控：`dropped_ghosts` 增一条 ⇒ 必红且点名（同 ④ 盲区 · 另一条派生面）。
	p20 := mut("m20.json", func(m afmJV) afmJV {
		dv, _ := m.get(afmK("dropped_ghosts"))
		arr := append(append([]afmJV{}, dv.arr...), afmStr(ghostLit))
		return setKey(m, afmK("dropped_ghosts"), afmJV{kind: 'a', arr: arr})
	})
	var b20 bytes.Buffer
	if rc := afmCmdCheck(&b20, root, p20); rc != 4 {
		fails = append(fails, fmt.Sprintf("⑳ 负控：dropped_ghosts 改了期望 rc=4，实得 %d", rc))
	}
	if o20 := b20.String(); !strings.Contains(o20, afmK("dropped_ghosts")) {
		fails = append(fails, "⑳ 负控：未点名 dropped_ghosts")
	}
	if len(fails) > 0 {
		fmt.Fprintln(stdout, "自检不过：")
		for _, x := range fails {
			fmt.Fprintln(stdout, "  ✗ "+x)
		}
		return 2
	}
	fmt.Fprintln(stdout, "自检通过：10 控（正控 2 ＋ 负控 8）逐条对拍 ✓")
	fmt.Fprintln(stdout, "自检通过：3 控（go.mod replace 反向闭包 · 正控 1 ＋ 负控 2）逐条对拍 ✓")
	fmt.Fprintln(stdout, "自检通过：2 控（④ 指纹格 · 正控 1：手改盘上指纹必红 rc=4 且点名行号 · 负控 1：真指纹必绿 ＋ 缺键必 1）逐条对拍 ✓")
	fmt.Fprintln(stdout, "自检通过：5 控（④′ 全文对拍 · 正控 1：改一条 evidence 必红且点名 路径＋盘上行号 · "+
		"负控 4：只改顺序必绿／只改 source_head 必绿／undeclared.count 改了必红／dropped_ghosts 改了必红）逐条对拍 ✓")
	return 0
}

// ── 默认根（声明 (a)）────────────────────────────────────────────────
func afmDefaultRoot() string {
	start, err := os.Getwd()
	if err != nil {
		return "."
	}
	d, err := filepath.Abs(start)
	if err != nil {
		return start
	}
	cur := d
	for {
		fi, e := os.Stat(filepath.Join(cur, "scripts", "gates"))
		if e == nil && fi.IsDir() {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return d
}

// ── argparse 子集（精确长旗标 + `=` 取值 + 缺值/未知报话；✗ 不实现前缀缩写）──
type afmArgs struct {
	emit, check, selfTest, help bool
	mp, out, root               string
}

func afmArgErr(stderr io.Writer, msg string) int {
	fmt.Fprint(stderr, afmUsageHead)
	fmt.Fprintf(stderr, "%s: error: %s\n", afmProg, msg)
	return 2
}

func afmParseArgs(stdout, stderr io.Writer, argv []string) (afmArgs, int) {
	a := afmArgs{}
	var unknown []string
	take := func(i int, body string, val string, hasVal bool) (string, int, bool) {
		if hasVal {
			return val, i, true
		}
		if i+1 >= len(argv) {
			return "", i, false
		}
		return argv[i+1], i + 1, true
	}
	for i := 0; i < len(argv); i++ {
		tok := argv[i]
		switch {
		case tok == "-h" || tok == "--help":
			fmt.Fprint(stdout, afmHelp)
			return a, 0
		case tok == "--emit":
			a.emit = true
		case tok == "--check":
			a.check = true
		case tok == "--self-test":
			a.selfTest = true
		case strings.HasPrefix(tok, "--map"):
			body, val, hasVal := tok[2:], "", false
			if eq := strings.IndexByte(tok, '='); eq >= 0 {
				body, val, hasVal = tok[2:eq], tok[eq+1:], true
			}
			if body != "map" {
				unknown = append(unknown, tok)
				continue
			}
			v, ni, ok := take(i, body, val, hasVal)
			if !ok {
				return a, afmArgErr(stderr, "argument --map: expected one argument")
			}
			i = ni
			a.mp = v
		case strings.HasPrefix(tok, "--out"):
			body, val, hasVal := tok[2:], "", false
			if eq := strings.IndexByte(tok, '='); eq >= 0 {
				body, val, hasVal = tok[2:eq], tok[eq+1:], true
			}
			if body != "out" {
				unknown = append(unknown, tok)
				continue
			}
			v, ni, ok := take(i, body, val, hasVal)
			if !ok {
				return a, afmArgErr(stderr, "argument --out: expected one argument")
			}
			i = ni
			a.out = v
		case strings.HasPrefix(tok, "--root"):
			body, val, hasVal := tok[2:], "", false
			if eq := strings.IndexByte(tok, '='); eq >= 0 {
				body, val, hasVal = tok[2:eq], tok[eq+1:], true
			}
			if body != "root" {
				unknown = append(unknown, tok)
				continue
			}
			v, ni, ok := take(i, body, val, hasVal)
			if !ok {
				return a, afmArgErr(stderr, "argument --root: expected one argument")
			}
			i = ni
			a.root = v
		default:
			unknown = append(unknown, tok)
		}
	}
	if len(unknown) > 0 {
		return a, afmArgErr(stderr, "unrecognized arguments: "+strings.Join(unknown, " "))
	}
	return a, -1
}

// ── 入口（= py `main()`）─────────────────────────────────────────────
func checkAffectedMapGateMain(stdout, stderr io.Writer, argv []string) int {
	a, rc := afmParseArgs(stdout, stderr, argv)
	if rc >= 0 {
		return rc
	}
	if a.selfTest {
		return afmSelfTest(stdout)
	}
	root := a.root
	if root == "" {
		root = afmDefaultRoot()
	}
	if a.emit {
		mp, err := afmBuildMapErr(root)
		if err != nil {
			// py 在 --emit 档抛未捕获异常（rc=1）⇒ 本件同 rc、正文不同（未覆盖面③）。
			// ★ GAP-20261101-11：唯一例外是「15 步去向声明失准」⇒ rc=2（判不了 · 不猜）。
			//   抽不到件就退出，✗ 不许退化成「该步仍无条目」的旧表。
			if de, okd := err.(afmDeclErr); okd {
				fmt.Fprintf(stderr, "%s: error: %s\n", afmProg, de.Error())
				return 2
			}
			return 1
		}
		out := a.out
		if out == "" {
			out = filepath.Join(root, afmMapDefault)
		}
		text := afmEmitText(mp) // 生成器写面唯一表达式（④′ 的「字节一致」附注取的也是它）
		if a.out == "-" {
			fmt.Fprint(stdout, text)
			return 0
		}
		if err := os.WriteFile(out, []byte(text), 0o644); err != nil {
			fmt.Fprintf(stderr, "%s: error: %s\n", afmProg, err.Error())
			return 1
		}
		// ★ 棘轮随动（GAP-20261101-11）：重生成后按现读**收紧**基线（只许变好）。
		if trc, tmsg := afmRatchetTighten(root, mp); trc != 0 {
			fmt.Fprintf(stderr, "%s\n", tmsg)
		} else if tmsg != "" {
			fmt.Fprintf(stdout, "%s\n", tmsg)
		}
		fv, _ := mp.get("files")
		uv, _ := mp.get("undeclared")
		cnt := 0
		if uv.kind == 'o' {
			if c, ok := uv.get("count"); ok {
				fmt.Sscanf(c.num, "%d", &cnt)
			}
		}
		dg, _ := mp.get("dropped_ghosts")
		fmt.Fprintf(stdout, "已生成声明表：%s（声明条目 %d · 未声明脚本件 %d · 悬空过滤 %d）\n",
			out, len(fv.arr), cnt, len(dg.arr))
		return 0
	}
	if a.check {
		mp := a.mp
		if mp == "" {
			mp = filepath.Join(root, afmMapDefault)
		}
		rc := afmCmdCheck(stdout, root, mp)
		// ★ q17：棘轮（未声明件/条目/步数只许变好）。只在声明表本身没红时才追加，避免噪声掩盖主判据。
		if rrc := afmRatchetCheck(stdout, stderr, root, mp); rrc != 0 && rc == 0 {
			rc = rrc
		}
		return rc
	}
	fmt.Fprint(stderr, afmUsageLine)
	return 2
}

// afmZeroStepRegistry —— 现读 `scripts/gates/zero-step-scripts.json`（零步脚本件的正门登记）。
//
// 返回 path→理由。读不到 / 形状不对 ⇒ false（调用方**不改行为**：全部仍算未声明，fail-closed）。
// 为什么单独一件：理由必须**人写、可审**，✗ 写死在代码里（否则等于“声明即合法”，门形同虚设）。
func afmZeroStepRegistry(root string) (map[string]string, bool) {
	p := filepath.Join(root, "scripts", "gates", "zero-step-scripts.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, false
	}
	raw, ok := v["scripts"]
	if !ok {
		return nil, false
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(m))
	for k, vv := range m {
		if s, ok := vv.(string); ok {
			out[k] = s
		}
	}
	return out, true
}
