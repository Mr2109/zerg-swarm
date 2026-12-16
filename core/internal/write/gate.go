// gate.go —— 写内核的**闸**：落盘前逐条判「准不准写」，不过就返回一枚带改法/换门的错。
//
// 分工（与 plan.go 的边界，✗ 别糊）：
//   - BuildPlan 只算（字节、摘要、权限），一条判据都不下；
//   - Gate 只判（读盘只读**元数据**：Lstat / EvalSymlinks，✗ 不读正文）；
//   - 执行层才写盘。⇒ 同一枚 Plan 可以先被审计、被拒执，再被落盘。
//
// 判据顺序（**从上到下第一条不过即返回**；后面几条不再看，判词只点先撞上的那一条）：
//
//	① 系统目录闭集：`/etc` `/usr` `/System` `/bin` `/sbin` `/var/root`（含 macOS 的 `/private/*`
//	   真身形态）—— 未解析与解析后两形都判；哪怕 Root 就指在那里也一律拒（Root 不给例外）。
//	② 允许根**双形**：未解析形态 `p.Abs` 与解析后形态 `realpath(p.Abs)` **都要**落在
//	   `p.Root` 或状态目录（`~/.zerg/state`，`ZERG_STATE_DIR` 可覆盖）之内，且**同一棵根**上
//	   两形都成立。⇒ 仓内 `sub -> /etc` 这类符号链接目录**出根即拒**（沙箱旁路）。
//	③ 目标件本身是符号链接（`Lstat` 是 link）：拒。写链 = 写链后面那个真身，落点不可控。
//	④ OpWrite / OpAppend 的 `len(After) > 256 KiB`：拒，并在 Fields 里回报实际字节数与上限。
//	⑤ 落盘字节含 NUL 或非法 UTF-8：拒（回报首个坏字节的偏移）。
//	⑥ 身份来源 `meta.ActorSource` 必须 ∈ {parent, env, token}：空与其它值都拒。
//
// ★ ①→② 的顺序不能倒：Root 若被配到 `/etc`，倒过来会先报「不在根内」——而人要看的是
//
//	「这是系统目录，根配错了」，两条判词的改法完全不同。
//
// 本闸**故意不判**的（写清楚免得后来人当漏项补上）：
//   - `p.Op.ExpectSHA` / `p.BeforeSHA` 与盘上现状是否一致 —— 乐观并发比对归执行层
//     （落盘前那一瞬才是权威时点，闸里比完到真写之间还有窗口）；
//   - 权限位、属主、磁盘余量、只读挂载 —— 那是落盘时内核/OS 报的错，闸里预判只会误拒；
//   - 目标是目录 —— `BuildPlan` 已拦（`os.Stat` 见 `IsDir` 即返错），此处不重复；
//   - `OpPatch` 的体积上限 —— 判据只点名 Write/Append（patch 是定点替换，体量由 Old/New 决定）；
//   - `OpRead` 的字节内容 —— 不写盘就不该被写的判据拦（读二进制件是另一条面的事）。
//
// ★ 身份一条的铁律：`env` 可被**任意进程**伪造（`ZERG_ACTOR_SOURCE=token` 一设就自称 token）。
//
//	所以 Gate 对三者**同等待遇**：只校验「填了且在闭集内」，不据此放行任何一条路径判据，
//	也不把 env 降级成拒 —— 本层是**记录**来源，验真归上层（令牌签名 / 父进程握手）。
package write

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// gateMaxWriteBytes —— 单次整件写/追加的字节上限（256 KiB）。
//
// 卡在「整件内容」而不是「本次增量」：OpAppend 的 After 已是 Before+Content，
// 判 After ⇒ 追加把件撑爆也会被拦（与 Write 同一把尺，✗ 给追加开后门）。
const gateMaxWriteBytes = 256 * 1024

// gateActorSources —— 身份来源闭集（✗ 不要自造第四类：新增来源必须同步改这里与审计侧的口径）。
var gateActorSources = []string{"parent", "env", "token"}

// gateSystemDirs —— 系统目录闭集。
//
// 半数是 macOS 上 `/etc` `/usr` … 的**真身**（`/etc -> /private/etc`）：未解析形态与解析后
// 形态各判一次 ⇒ 两套都列，否则「用 realpath 形态绕过」就是一行的洞。
var gateSystemDirs = []string{
	"/etc", "/private/etc",
	"/usr", "/private/usr",
	"/System", "/private/System",
	"/bin", "/private/bin",
	"/sbin", "/private/sbin",
	"/var/root", "/private/var/root",
}

// Gate —— 写前判据闸：p 是**已算好的**计划，meta 是来源面。
//
// 返回 nil = 六条全过（可以落盘），否则返回 *Error：Kind 表明调用方该做什么
// （改参数 / 换门 / 稍后重试），Fields 带 path、字节数、偏移等结构化事实。
// 本函数**零副作用**：不建目录、不写盘、不改 p。
func Gate(p Plan, meta Meta) error {
	// ① 系统目录（闭集 · 先于一切根判据）。
	if err := gateCheckSystemDir(p); err != nil {
		return err
	}
	// ② 允许根双形（未解析 ∧ 解析后，同一棵根）。
	if err := gateCheckRoots(p); err != nil {
		return err
	}
	// ③ 目标件是符号链接。
	if err := gateCheckSymlink(p); err != nil {
		return err
	}
	// ④ 体积（Write/Append）。
	if err := gateCheckSize(p); err != nil {
		return err
	}
	// ⑤ 二进制 / 非法 UTF-8。
	if err := gateCheckContent(p); err != nil {
		return err
	}
	// ⑥ 工作目录：必须在任务工作树内（主干仓根拒；hotfix 通道留审计）。
	if err := gateCheckWorktree(p, meta); err != nil {
		return err
	}
	// ⑦ 身份来源。
	return gateCheckActorSource(meta)
}

// gateCheckSystemDir —— ①：Abs 与其解析后形态都不得落在系统目录闭集里。
func gateCheckSystemDir(p Plan) error {
	abs := filepath.Clean(p.Abs)
	real := gateRealPath(abs)
	if d := gateSystemDenied(abs, real); d != "" {
		return NewModifyErr(
			"gate_system_dir",
			"目标落在系统目录，一律拒写（读/写同一条 · 根配到那里也不放宽）",
			map[string]string{
				"path": gateDisplay(p),
				"系统目录": d,
				"字段":   "Op.Path / Plan.Root",
				"收到":   abs,
				"期望":   "允许根（仓根 / 状态目录）之内的普通件",
			},
			[]string{
				"把落点改到仓根或 ~/.zerg/state 之内（✗ 别改系统目录的权限来硬写）",
				"若 Plan.Root 指到了系统目录：先修根，再重算 BuildPlan",
			},
		)
	}
	return nil
}

// gateCheckRoots —— ②：Abs（未解析）与 realpath(Abs)（解析后）**同一棵根**上都要在根内。
//
// ★ 为什么是「与」不是「或」：仓内若有 `sub -> /etc` 这类链接目录，只看未解析形态会把
// `sub/x` 判成「在仓内」，真落点却在仓外 —— 那是沙箱旁路。两形同判 ⇒ 链接出根必拒。
// 判据按**路径段**（`filepath.Rel`）而不是字符串前缀：`…/Zerg-docs` 不是 `…/Zerg` 的子目录。
func gateCheckRoots(p Plan) error {
	root := strings.TrimSpace(p.Root)
	if root == "" {
		return NewModifyErr(
			"gate_root_missing",
			"Plan.Root 未给：没有根就无从判「准不准写」",
			map[string]string{"path": gateDisplay(p), "字段": "Plan.Root", "收到": "空", "期望": "绝对路径（仓根）"},
			[]string{"用 BuildPlan(op, root) 重新算一份 Plan（根由调用方显式给）"},
		)
	}
	if !filepath.IsAbs(root) {
		return NewModifyErr(
			"gate_root_missing",
			"Plan.Root 不是绝对路径：相对根会随 cwd 漂移，判据不可复算",
			map[string]string{"path": gateDisplay(p), "字段": "Plan.Root", "收到": root, "期望": "绝对路径"},
			[]string{"把根解析成绝对路径后重算 BuildPlan"},
		)
	}
	abs := filepath.Clean(p.Abs)
	if strings.TrimSpace(p.Abs) == "" {
		// 手搓的 Plan（未经 BuildPlan）：没有落点就无从谈「在不在根内」，先点名缺字段，
		// ✗ 别让它掉进下面「不在根内」——那条判词会把人往改根上带，改错地方。
		return NewModifyErr(
			"gate_path_missing",
			"Plan.Abs 未给：没有落点就无从判根",
			map[string]string{"path": gateDisplay(p), "字段": "Plan.Abs", "收到": "空", "期望": "解析后的绝对路径"},
			[]string{"用 BuildPlan 算一份 Plan（Abs 由它填），✗ 别手搓"},
		)
	}
	real := gateRealPath(abs)

	// 候选根：仓根 ＋ 状态目录（~/.zerg/state 的口径与 statepath.Dir() 一致）。
	roots := []string{filepath.Clean(root)}
	if st := gateStateDir(); st != "" {
		roots = append(roots, st)
	}

	outsideUnresolved := true // 未解析形态是否一棵根都不在（用于区分两种拒因）
	for _, r := range roots {
		if !gateWithin(r, abs) {
			continue
		}
		outsideUnresolved = false
		// 同一棵根上再判解析后形态：链出根 ⇒ 落到下一个根试（通常没有下一个）。
		if gateWithin(gateRealPath(r), real) {
			return nil
		}
	}
	if !outsideUnresolved {
		// 未解析在根内、解析后出根 ⇒ 符号链接逃逸（判词要与人看到的「在仓内」冲突着说清）。
		return NewModifyErr(
			"gate_symlink_escape",
			"目标经符号链接逃出允许根，拒写（未解析形态在根内不算数）",
			map[string]string{
				"path": gateDisplay(p),
				"解析后":  real,
				"允许根":  strings.Join(roots, " · "),
				"字段":   "Op.Path",
				"期望":   "未解析与解析后两形都落在同一棵允许根内",
			},
			[]string{
				"把落点换成根内真实目录下的件（✗ 别经链接目录抄近路）",
				"若这条链接本就该在根内：改链接目标，而不是放宽闸",
			},
		)
	}
	return NewModifyErr(
		"gate_outside_root",
		"目标不在允许根内，拒写",
		map[string]string{
			"path": gateDisplay(p),
			"abs":  abs,
			"允许根":  strings.Join(roots, " · "),
			"字段":   "Op.Path",
			"收到":   abs,
			"期望":   "根内路径（仓根相对 / 状态目录之内）",
		},
		[]string{
			"把 Op.Path 改成根内路径（相对路径按 Plan.Root 解析）",
			"要写状态类文件：落 ~/.zerg/state（ZERG_STATE_DIR 指向的目录同论）",
		},
	)
}

// gateCheckSymlink —— ③：目标件本身是符号链接 ⇒ 拒。
//
// ★ 与 ② 不同：② 抓「路径**经过**链接目录逃出根」，本条抓「落点**自己**是链接」——
// 后者即便链接指向根内也拒：一次 write 会把链接换成普通件（或顺着写穿到另一个件），
// 两种结果都不是调用方嘴上说的「写这个路径」。要换目标请显式删链或在链接目标上写。
func gateCheckSymlink(p Plan) error {
	info, err := os.Lstat(p.Abs)
	switch {
	case err == nil && info.Mode()&os.ModeSymlink != 0:
		return NewModifyErr(
			"gate_symlink_target",
			"目标件是符号链接，拒写（写链 ≠ 写你看到的那个路径）",
			map[string]string{
				"path": gateDisplay(p),
				"字段":   "Op.Path",
				"收到":   "符号链接",
				"期望":   "普通件（不存在 = 新建，允许）",
			},
			[]string{
				"改写成链接**指向**的那个真实路径（自己先 reslove 一遍再传）",
				"或先显式删掉这条链接，再在同行新建普通件",
			},
		)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		// 探测不了就不放行：宁可不写，也不在「不知道那儿是什么」的情况下写。
		return NewRetryErr(
			"gate_stat_failed",
			"探测目标失败，未放行（可能是权限 / IO 抖动）",
			map[string]string{"path": gateDisplay(p), "err": err.Error()},
			[]string{"稍后原样重试；持续失败则先确认该路径可读（父目录执行位 / 挂载状态）"},
		)
	}
	return nil
}

// gateCheckSize —— ④：Write/Append 的 After 不得超 256 KiB（回报实际字节数与上限）。
func gateCheckSize(p Plan) error {
	switch p.Op.Kind {
	case OpWrite, OpAppend:
	default:
		return nil // Patch / Read 不在本条口径内（见文件头「故意不判」）。
	}
	n := len(p.After)
	if n <= gateMaxWriteBytes {
		return nil
	}
	return NewModifyErr(
		"gate_too_large",
		"写后体积超上限，拒写（整件写/追加同一把尺）",
		map[string]string{
			"path": gateDisplay(p),
			"字节":   strconv.Itoa(n),
			"上限":   strconv.Itoa(gateMaxWriteBytes),
			"字段":   "Op.Content",
			"收到":   strconv.Itoa(n) + " 字节",
			"期望":   "≤ " + strconv.Itoa(gateMaxWriteBytes) + " 字节",
		},
		[]string{
			"拆成多次小写（OpAppend 分批追加，每批后 After 仍须 ≤ 上限）",
			"或用 OpPatch 只换需要改的那一段（patch 不受本上限约束）",
		},
	)
}

// gateCheckContent —— ⑤：落盘字节含 NUL 或非法 UTF-8 ⇒ 拒（回报首个坏字节偏移）。
//
// 口径：判 **After**（真正要落盘的那份），OpRead 除外（不写盘，不受写判据管）。
// 为什么 NUL 也拒：文本件里混进 NUL 后，grep/diff/编辑器会静默截断 ——
// 看着写成功、读回来少半截，比直接报错贵得多。
func gateCheckContent(p Plan) error {
	if p.Op.Kind == OpRead {
		return nil
	}
	if i := bytes.IndexByte(p.After, 0); i >= 0 {
		return NewModifyErr(
			"gate_binary_content",
			"内容含 NUL 字节，拒写（看起来是二进制 / 正文里混进了 \\x00）",
			map[string]string{
				"path": gateDisplay(p),
				"偏移":   strconv.Itoa(i),
				"字节":   strconv.Itoa(len(p.After)),
				"字段":   "Op.Content",
				"收到":   "含 NUL 的字节串",
				"期望":   "纯文本（无 NUL · UTF-8）",
			},
			[]string{
				"确认 Op.Content 是文本；二进制件请走专门的门（✗ 用 write 硬塞）",
				"若正文真有 \\x00：先转义/剔除，再重算 BuildPlan",
			},
		)
	}
	if i := gateFirstBadUTF8(p.After); i >= 0 {
		return NewModifyErr(
			"gate_bad_utf8",
			"内容不是合法 UTF-8，拒写",
			map[string]string{
				"path": gateDisplay(p),
				"偏移":   strconv.Itoa(i),
				"字节":   strconv.Itoa(len(p.After)),
				"字段":   "Op.Content",
				"收到":   "非法 UTF-8 字节序列",
				"期望":   "合法 UTF-8 文本",
			},
			[]string{
				"确认编码（GBK / Latin-1 等须先转 UTF-8）再重写",
				"只改一段时用 OpPatch 带上准确 Old，避免整件重编",
			},
		)
	}
	return nil
}

// gateCheckActorSource —— ⑥：身份来源必须落在闭集内（空也拒）。
//
// ★ env 可被任意进程伪造（自己 export 一下就自称 token）：本闸只**记录**来源，
// 不据此放宽/收紧任何路径判据；验真归上层（令牌签名 / 父进程握手）。✗ 别在这里加
// 「env 一律拒」——那会把唯一能跑通的无令牌路径掐死，而伪造者照样自称 token。
func gateCheckActorSource(meta Meta) error {
	src := strings.TrimSpace(meta.ActorSource)
	if src == "" {
		return NewModifyErr(
			"gate_actor_source",
			"未给身份来源，拒写（回执与审计要能回答「谁发起的」）",
			map[string]string{
				"字段": "Meta.ActorSource",
				"收到": "空",
				"期望": strings.Join(gateActorSources, " / "),
			},
			[]string{
				"调用方填 Meta.ActorSource：parent（父进程派发）/ env（环境声明）/ token（带令牌）",
				"同时填 Meta.Actor，便于回执里点名人",
			},
		)
	}
	for _, ok := range gateActorSources {
		if src == ok {
			return nil
		}
	}
	return NewModifyErr(
		"gate_actor_source",
		"身份来源不在闭集内，拒写（✗ 自造第四类）",
		map[string]string{
			"字段": "Meta.ActorSource",
			"收到": src,
			"期望": strings.Join(gateActorSources, " / "),
		},
		[]string{"改成闭集里的值之一；新增来源须同时改审计侧口径，别只在这一处加字符串"},
	)
}

// gateStateDir —— 状态目录（与 statepath.Dir() 同口径：ZERG_STATE_DIR > ~/.zerg/state）。
//
// 不 import statepath：本包是叶子包（只依赖标准库），而 statepath 拖 yaml。
// 取不到（无家目录 / 环境变量给了相对路径）⇒ 返回空串，候选根里就不算它（✗ 不当根用）。
func gateStateDir() string {
	if d := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR")); d != "" {
		if filepath.IsAbs(d) {
			return filepath.Clean(d)
		}
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Clean(filepath.Join(home, ".zerg", "state"))
}

// gateRealPath —— 已解析形态：沿父链找到最深的已存在祖先做 EvalSymlinks，再拼回未创建的尾段
// （⇒ 目标父目录还不存在时也能判「解析后落在哪」）。解析不出来 ⇒ 原样返回（调用方用未解析形态再判）。
func gateRealPath(abs string) string {
	if strings.TrimSpace(abs) == "" {
		return ""
	}
	p := filepath.Clean(abs)
	var tail []string
	for {
		if _, err := os.Lstat(p); err == nil {
			r, eerr := filepath.EvalSymlinks(p)
			if eerr != nil {
				return abs
			}
			for i := len(tail) - 1; i >= 0; i-- {
				r = filepath.Join(r, tail[i])
			}
			return r
		}
		parent := filepath.Dir(p)
		if parent == p {
			return abs
		}
		tail = append(tail, filepath.Base(p))
		p = parent
	}
}

// gateWithin —— 按**路径段**判包含（`filepath.Rel` 口径）：`.` 或以 `..` 段开头都不算在内。
// ✗ 不用字符串前缀：`…/Zerg-docs` 会被误判成 `…/Zerg` 的子目录。
func gateWithin(dir, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(p))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// gateSystemDenied —— 是否落在系统目录闭集（含 `/` 本身）；命中返回那一格，否则空串。
// 多参 = 「未解析与解析后两形都过一遍」，任一中招即命中。
func gateSystemDenied(paths ...string) string {
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		c := filepath.Clean(p)
		if c == string(filepath.Separator) {
			return "/"
		}
		for _, d := range gateSystemDirs {
			if c == d || strings.HasPrefix(c, d+"/") {
				return d
			}
		}
	}
	return ""
}

// gateFirstBadUTF8 —— 首个非法 UTF-8 字节的下标；全合法返回 -1。
// 逐 rune 解码（`utf8.Valid` 只给结论、不给位置，判词要能指到偏移）。
func gateFirstBadUTF8(b []byte) int {
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size <= 1 {
			return i
		}
		i += size
	}
	return -1
}

// gateDisplay —— 判词里给人看的那条路径：优先 Rel（调用方给的相对面），退回 Abs。
// 两者都空（手搓的 Plan）⇒ 落一个显式占位，✗ 不留空字段让人猜。
func gateDisplay(p Plan) string {
	if s := strings.TrimSpace(p.Rel); s != "" {
		return s
	}
	if s := strings.TrimSpace(p.Abs); s != "" {
		return s
	}
	return "（未给路径）"
}
