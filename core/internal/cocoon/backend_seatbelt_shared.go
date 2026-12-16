// backend_seatbelt_shared.go — macOS seatbelt 后端的**平台无关**部分：类型、常量、
// profile 拼装（纯函数）、结果拼装、env 口径。
//
// ★ 为什么与 backend_seatbelt.go 分开（与 backend_nsjail_shared.go 同一条理由）：
// 「拼出来的 profile 对不对」在任何平台都能判（纯字符串），而「sandbox-exec 真跑」只有
// darwin 能判。分开后 ① profile 的形状能被单测逐字钉住；② 交叉编到非 darwin 不炸
// （类型照样存在、五动作一律 ErrBackendUnsupported，见 backend_seatbelt_other.go）。
//
// ★ 隔离面的**真实强度**（照实写，不许读成比这更强）：
//
//	① 只读根 —— `(allow file-read*)`：全根可读、写一律拒。所以它是「**只读**」，
//	   ✗ 不是「最小读面」：茧里读得到 ~/.ssh。要收窄得逐目录列白名单（本件未做，见 README 的 [X]）。
//	② 禁网 —— `(deny network*)` 落在 `(deny default)` 之上。★ 实测：把这条删掉网络照样被拒，
//	   真正兜底的是 `(deny default)`；这行是**给审计看的**，不是唯一闸（负控 N2 就是测这个）。
//	③ 退出码 —— sandbox-exec **原地 exec**（不起包装进程）⇒ 子进程真退出码原样透传（实测 7）；
//	   进程拉不起来时是 sandbox-exec 自己的 71（EX_OSERR）。
//	④ 无内核隔离 —— 没有 namespace / cgroup / 镜像根：这是**进程级沙箱**，不是容器。
//	   所以 cgroup 限额、pidns 整树回收、overlay 可写层在这条路上全部 [X]。
package cocoon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// seatbeltBackendName — 写进 Instance.Backend 的后端名（诊断/审计用）。
	seatbeltBackendName = "seatbelt"
	// seatbeltBinaryDefault — 系统自带的 sandbox-exec（macOS 上恒有这个路径）。
	seatbeltBinaryDefault = "/usr/bin/sandbox-exec"
	// seatbeltDefaultKillGrace — 超时先 SIGTERM，宽限这么久再 SIGKILL。
	// ★ 比 nsjail 的 10s 短：这条路上没有 cgroup，SIGKILL 是最后一手，
	//   等 10s 才补刀只会让「超时」这件事看起来比实际更慢。
	seatbeltDefaultKillGrace = 2 * time.Second
	// seatbeltRootMode — 茧根目录权限（只给本用户）。
	seatbeltRootMode = 0o700
	// seatbeltScratchDirName — 茧内唯一的可写面（`<茧根>/tmp`）。
	// ★ 名字是**契约的一部分**（Destroy/测试按它找可写面），改名等于改语义。
	seatbeltScratchDirName = "tmp"
)

// seatbeltDefaultExecDirs — process-exec 白名单的缺省目录面。
//
// ★ 这是**平台面**，不是契约面：契约的 `[[命令]]` 白名单在控制面（cocoonExecWhitelist）。
// 本层负责的是「茧里能 exec 的东西不出这几个目录」—— 实测（严格档）把白名单收成
// `(literal "/bin/sh")` 后连 `/bin/ls` 都拒（rc=126 Operation not permitted），
// 说明这一条**真有牙**；缺省的目录面只是为了「能跑起来」，要更窄就改 ExecDirs。
var seatbeltDefaultExecDirs = []string{
	"/bin", "/sbin", "/usr/bin", "/usr/sbin", "/usr/local/bin", "/usr/libexec", "/opt/homebrew/bin",
}

// seatbeltDefaultDevWrites — 缺省可写的**设备白名**（宿主侧固定的那两颗）。
//
// ★ 为什么必须给：`(deny default)` 下 `> /dev/null` 都会被拒（实测 rc=1
// `Operation not permitted`），任何正经服务第一行日志就会死在这里 ——
// 那不是隔离，是「起不来」。这两颗是写不坏的东西（/dev/dtracehelper 是 dlopen 探针用的），
// 所以照实放行，其余一概不放。
var seatbeltDefaultDevWrites = []string{"/dev/null", "/dev/dtracehelper"}

// SeatbeltBackend — macOS 上的真后端：**拼 SBPL profile + 管进程/目录**，
// 隔离本体由内核的 seatbelt（sandboxd）提供，本层不重新实现。
//
// 非 darwin 平台上这份类型照样存在（见 backend_seatbelt_other.go）：五个动作一律
// ErrBackendUnsupported —— 有类型、没能力，比「类型不存在所以调用方要自己判平台」诚实。
type SeatbeltBackend struct {
	// ExecPath — sandbox-exec 路径（空 = /usr/bin/sandbox-exec）。
	ExecPath string
	// BaseDir — 宿主侧茧根父目录（空 = 不落盘，Instance.Root 为空）。
	// 由 CocoonDirSetter.SetCocoonDir 接线（命令面已接；语义与 nsjail 同源）。
	BaseDir string
	// KillGrace — 超时后 SIGTERM → 宽限 → SIGKILL 的宽限（0 = 直接 SIGKILL）。
	KillGrace time.Duration
	// ExecDirs — process-exec 白名单目录（空 = seatbeltDefaultExecDirs）。
	// 语义是 `(subpath <目录>)`：该目录**之下**的可执行文件都放行。
	ExecDirs []string
	// WritableDirs — 额外的可写面（宿主绝对路径，语义 `(subpath ...)`）。
	// 空 = 只有 `<茧根>/tmp` 与设备白名可写。★ 给宿主目录等于把只读根那一条打开一个口子，
	// 调用方自己负责（本层只校验「绝对路径 + 存在」由调用方保证）。
	WritableDirs []string

	mu     sync.Mutex
	nextID int
	insts  map[string]*seatbeltInstance
	// detached — 后台档（ExecOpts.Detach）签出的进程：pid → 退出观测点。
	detached map[int]*seatbeltDetach
}

// seatbeltInstance — 一个茧的后端记账（不落契约副本：spec 由调用方持有）。
type seatbeltInstance struct {
	id   string
	root string
	spec *Spec
	// cmdPaths — 契约 `[[命令]]` 登记过的 argv[0]（绝对路径，见 seatbeltContractCommandPaths）。
	//
	// ★ 它只做一件事：进 `(allow process-exec (literal …))` 那一行。服务进程要跑契约里
	//   登记的命令（不是自己的 entry 也不是 ExecDirs 里的公共工具）时，缺这一格就是
	//   rc=126「Operation not permitted」—— 实测那一格。
	// ★ 未登记的 argv[0] 不进这张表 ⇒ 白名单**没有**变成「茧内可随便 exec」。
	cmdPaths []string
	mounts   map[string]seatbeltMount
	gone     bool
	pid      int
	// pids — 当前还在跑的各次 exec 主进程（宿主 pid 集合）。
	pids map[int]struct{}
	// starts — 上面那些 pid 的**起时刻**（pid → `ps -o lstart=` 原文，空白归一）。
	//
	// ★ 只在本进程里有效：它是 open 那一刻从自己拉起的进程上读的（防复用那一维）。
	//   跨进程的载体是 `meta.backend_pid_starts`（见 PIDStartReporter / HandleReaperVerified）。
	//   本表与 pid 表同生共死（dropPID 一并摘），不许留一格「pid 没了、起时刻还在」。
	starts map[int]string
}

// seatbeltMount — 一次挂载登记（本后端**不实现**真挂载，见 Mount）。
type seatbeltMount struct {
	Host  string
	Inner string
	RO    bool
}

// seatbeltDetach — 一次后台档 exec 的观测点。
//
// ★ res 只在 close(done) 之前写、之后读（有 happens-before，不必再加锁）。
type seatbeltDetach struct {
	done chan struct{}
	res  ExecResult
}

// NewSeatbeltBackend — 造一个 seatbelt 后端（不落盘；白名单/可写面走缺省）。
//
// 落盘面由**字段**给（BaseDir 是部署参数，不是后端身份）：构造器保持无参，
// 免得每个调用点都要先想清楚路径才能造出一个「空后端」。
func NewSeatbeltBackend() *SeatbeltBackend {
	return &SeatbeltBackend{
		ExecPath:  seatbeltBinaryDefault,
		KillGrace: seatbeltDefaultKillGrace,
		insts:     make(map[string]*seatbeltInstance),
	}
}

// Name — 后端名（Instance.Backend 同字面量；与 NsjailBackend.Name / FakeBackend.Name 对称）。
func (b *SeatbeltBackend) Name() string { return seatbeltBackendName }

// SetCocoonDir — 实现 CocoonDirSetter：把「茧目录」设成后端落点的父目录。
//
// 口径与 NsjailBackend.SetCocoonDir **逐条相同**（① 必须已存在；② 绝对化 + Clean；
// ③ 拒空串/相对/非目录/读不到），只是错误文案换成本后端名。★ 不许在这里「空串当没给」：
// 命令面跨进程收尾要靠它算茧根，静默吞掉等于让 close 收不掉。
func (b *SeatbeltBackend) SetCocoonDir(dir string) error {
	d := strings.TrimSpace(dir)
	if d == "" {
		return fmt.Errorf("cocoon: 茧目录为空（调用方必须在 Provision 之前给出 <真源根>/<id>/）")
	}
	if !filepath.IsAbs(d) {
		return fmt.Errorf("cocoon: 茧目录 %q 不是绝对路径（相对路径会让实例根跟着 cwd 漂）", dir)
	}
	d = filepath.Clean(d)
	fi, err := os.Stat(d)
	if err != nil {
		return fmt.Errorf("cocoon: 茧目录 %s 读不到: %w —— 先建目录再把目录交给后端（本方法只校验不建盘）", d, err)
	}
	if !fi.IsDir() {
		return fmt.Errorf("cocoon: 茧目录 %s 不是目录", d)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.BaseDir = d
	return nil
}

// ── profile 拼装（纯函数：第①格测试的对象）────────────────────────────

// seatbeltProfileOptions — 一次 profile 拼装的入参（全部是宿主侧事实）。
type seatbeltProfileOptions struct {
	// AllowNetwork — true ⇒ `(allow network*)`；false（缺省）⇒ `(deny network*)`。
	//
	// ★ 这一位是**唯一**的网络闸，且它不是「后端开关」：Exec 按契约 `[茧].net` 取值
	//   （HostNet() ⇒ true）。所以「去掉禁网」这件事在行为上就等于「契约写 net = "host"」——
	//   负控就是拿这一位做对照（README 的 N2/N3）。
	AllowNetwork bool
	// ExecDirs — process-exec 白名单目录（`(subpath ...)`）。
	ExecDirs []string
	// ExecPaths — 额外按 `(literal ...)` 放行的具体文件（argv[0] 的绝对路径）。
	ExecPaths []string
	// WritableDirs — 额外可写目录（`(subpath ...)`）。
	WritableDirs []string
	// WritableFiles — 设备/白名文件（`(literal ...)`）；nil ⇒ seatbeltDefaultDevWrites。
	WritableFiles []string
	// AISockets — 允许 `network-outbound` 连的 unix socket（**只有 broker 的 ai.sock 一个**）。
	//
	// ★ 为什么不是「放行全部 unix socket」：net=none 档里唯一该通的就是 AI 面那一个文件
	//   （`<状态目录>/broker/ai.sock`，见 broker_ai_unix.go）。整类放行等于把「茧内进程能
	//   连宿主任意守护进程的 socket」也一起放进来 —— 那不是这一档要的东西。
	// ★ 值必须是**宿主侧真实路径**（内核按解析后的路径匹配；见 seatbeltNormPaths）。
	AISockets []string
}

// seatbeltProfile — 拼 SBPL profile（**纯函数**：同一入参恒等输出，顺序固定）。
//
// 形状（缺省档，逐行都有理由）：
//
//	(version 1)                        —— 语法版本；缺它 sandbox-exec 退 65（实测）
//	(deny default)                     —— ★ 真正的闸：没显式放行的一律拒
//	(deny network*)                    —— 审计可读的禁网行（兜底仍是上面那条）
//	(allow file-read*)                 —— 只读根：全根可读（**不是**最小读面）
//	(allow process-fork)               —— sh/服务要 fork（不给就连 `ls | wc -l` 都跑不了）
//	(allow process-exec (subpath …))   —— exec 白名单（实测有牙：收窄后 /bin/ls → rc=126）
//	(allow sysctl-read)                —— 运行时/浏览器进程要读 sysctl
//	(allow mach-lookup)                —— 没有它连 libSystem 的基本服务都握不上手
//	(allow file-write* (literal …))    —— 只给 /dev/null、/dev/dtracehelper 与茧内 tmp
//
// ★ 有意**不写**的几条（写了就是谎报隔离）：
//   - `(allow ipc-posix-shm)` / `(allow network-bind)`：本件不给共享内存与监听面；
//   - `(allow file-write*)` 的全放行档：那会把「只读根」整条删掉。
func seatbeltProfile(o seatbeltProfileOptions) (string, error) {
	var b strings.Builder
	b.WriteString("(version 1)\n")
	b.WriteString("(deny default)\n")
	if o.AllowNetwork {
		b.WriteString("(allow network*)\n")
	} else {
		b.WriteString("(deny network*)\n")
		// ★ 窄口子：只给 AI broker 那**一个** socket 一条 `network-outbound`。
		//   规则顺序有意义（SBPL 后者覆盖前者）⇒ 必须写在 `(deny network*)` 之后。
		//   同一台上其余 unix socket / TCP 一律仍被上面那条拒（IT 里有反负控）。
		socks := seatbeltNormPaths(o.AISockets)
		sort.Strings(socks)
		for _, s := range socks {
			q, err := seatbeltQuote(s)
			if err != nil {
				return "", err
			}
			if q == "" {
				continue
			}
			b.WriteString("(allow network-outbound (remote unix-socket (path " + q + ")))\n")
		}
	}
	b.WriteString("(allow file-read*)\n")
	b.WriteString("(allow process-fork)\n")

	execClause, err := seatbeltClause("subpath", seatbeltNormPaths(o.ExecDirs), "literal", seatbeltNormPaths(o.ExecPaths))
	if err != nil {
		return "", err
	}
	// ★ 没有一条 exec 白名单 ⇒ 茧里什么都起不来。这不是「更安全」，是「配错了」⇒ 报错。
	if execClause == "" {
		return "", fmt.Errorf("cocoon: seatbelt profile 缺 process-exec 白名单（ExecDirs 与 ExecPaths 都为空 ⇒ 茧内什么都起不来）")
	}
	b.WriteString("(allow process-exec " + execClause + ")\n")
	b.WriteString("(allow sysctl-read)\n")
	b.WriteString("(allow mach-lookup)\n")

	files := o.WritableFiles
	if files == nil {
		files = seatbeltDefaultDevWrites
	}
	writeClause, err := seatbeltClause("subpath", seatbeltNormPaths(o.WritableDirs), "literal", seatbeltNormPaths(files))
	if err != nil {
		return "", err
	}
	if writeClause != "" {
		b.WriteString("(allow file-write* " + writeClause + ")\n")
	}
	return b.String(), nil
}

// seatbeltNormPaths —— 每条路径同时给「原样」与「解析符号链接后」两份。
//
// 沙箱的 subpath/literal 是**按内核看到的真实路径**匹配的；而调用方拿到的茧根
// 常常在某层符号链接下（本机 /var → /private/var、macOS 临时目录即如此）。
// 只给原样 ⇒ 内核解析后匹配不上 ⇒ 本该可写的面被拒（实测：茧内 tmp 写不进，rc=1）。
// 与 CAS 的 assertNotCAS 是同一类错：**路径策略必须两边同口径**。
func seatbeltNormPaths(in []string) []string {
	if len(in) == 0 {
		return in
	}
	out := make([]string, 0, len(in)*2)
	seen := make(map[string]bool, len(in)*2)
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, p := range in {
		c := filepath.Clean(p)
		add(c)
		if r, err := filepath.EvalSymlinks(c); err == nil {
			add(filepath.Clean(r))
		}
	}
	return out
}

// seatbeltClause — 拼一段 `(subpath "...") (literal "...")`（去重 + 排序 ⇒ 输出稳定）。
//
// ★ 排序不是为了好看：profile 是审计面（`cocoon inspect` 会打），同一份配置在两台机器上
// 拼出不同顺序就等于每次都「变了」，diff 没有意义。
func seatbeltClause(subFlag string, subPaths []string, litFlag string, litPaths []string) (string, error) {
	var parts []string
	seen := make(map[string]bool, len(subPaths)+len(litPaths))
	for _, p := range subPaths {
		q, err := seatbeltQuote(p)
		if err != nil {
			return "", err
		}
		if q == "" || seen[subFlag+q] {
			continue
		}
		seen[subFlag+q] = true
		parts = append(parts, "("+subFlag+" "+q+")")
	}
	for _, p := range litPaths {
		q, err := seatbeltQuote(p)
		if err != nil {
			return "", err
		}
		if q == "" || seen[litFlag+q] {
			continue
		}
		seen[litFlag+q] = true
		parts = append(parts, "("+litFlag+" "+q+")")
	}
	sort.Strings(parts)
	return strings.Join(parts, " "), nil
}

// seatbeltQuote — 路径 → profile 里的带引号字面量；不合规就报错（✗ 不许「拼进去再说」）。
//
// 三条硬要求：绝对路径（相对路径在 profile 里没有意义）、无控制字符、无 `"` 与 `\`
// （SBPL 的字符串转义面很窄，自己转义比赌它对更危险）。空串一律当「没给」返回 ""。
func seatbeltQuote(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", nil
	}
	if strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("cocoon: seatbelt profile 路径含 NUL：%q", p)
	}
	if strings.ContainsAny(p, "\"\\\n\r\t") {
		return "", fmt.Errorf("cocoon: seatbelt profile 路径含引号/反斜杠/控制字符：%q（SBPL 转义面太窄，本层拒拼）", p)
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("cocoon: seatbelt profile 路径必须是绝对路径：%q", p)
	}
	return "\"" + filepath.Clean(p) + "\"", nil
}

// ── 结果拼装（纯函数：第③格测试的对象）───────────────────────────────

// seatbeltResult — 把「退出码 / 信号号 / 是否超时」三位事实拼成 ExecResult，**返回前过 Validate**。
//
// 归一规则与 backend.go 的契约一致（超时压过退出码/信号；信号杀 128+n）：
//
//	超时       ⇒ TimedOut=true, RC=124(RCTimeout), Signal=""
//	被信号杀   ⇒ Signal=SIGxxx, RC=128+信号号
//	正常退出   ⇒ RC=真实退出码（含 sandbox-exec 自己的 65/71 —— 那是**真观测**，不许改写成 1）
//
// ★ 与 nsjailResult 的差别只有错误文案里的后端名：两份各自成立，不共享一个函数体
//
//	（共享会让「哪个后端的哪一格红了」在报错里看不出来）。
func seatbeltResult(exitCode, signum int, timedOut bool, stdout, stderr []byte, ms int64) (ExecResult, error) {
	res := ExecResult{
		Stdout: append([]byte(nil), stdout...),
		Stderr: append([]byte(nil), stderr...),
		MS:     ms,
	}
	switch {
	case timedOut:
		res.RC, res.Signal, res.TimedOut = RCTimeout, "", true
	case signum > 0:
		res.Signal = nsjailSignalName(signum) // 同一份「号 → SIG* 名」口径（平台无关的纯映射）
		res.RC = RCSignaled(signum)
	default:
		res.RC = exitCode
	}
	if err := res.Validate(); err != nil {
		return ExecResult{}, fmt.Errorf("cocoon: seatbelt 后端拼出的结果自检失败: %w", err)
	}
	return res, nil
}

// seatbeltEnv — 交给子进程的环境：**不继承宿主环境**（宿主可能带密钥），
// 只由「最小 PATH + 契约 [环境] + 调用方 env」合成，键序固定。
//
// ★ 直接复用 nsjailEnv：这是**同一份口径**（最小 PATH=/usr/local/bin:/usr/bin:/bin，
// 键排序），复制一遍只会让两个后端在「PATH 给什么」上慢慢分家。名字不同的原因是
// 调用点要能看出「这一行是 seatbelt 在要 env」，不是两份实现。
func seatbeltEnv(spec *Spec, extra map[string]string) []string { return nsjailEnv(spec, extra) }

// seatbeltAbsArgv0 — argv[0] 的 profile 放行形态：绝对路径原样（Clean），
// 裸命令名/相对路径返回 nil（此时只靠 ExecDirs 那一面放行 —— 裸名由 execvp 的 PATH 解析，
// 我们在这里不去「替它猜」一个宿主路径出来）。
func seatbeltAbsArgv0(arg0 string) []string {
	if arg0 == "" || !filepath.IsAbs(arg0) {
		return nil
	}
	return []string{filepath.Clean(arg0)}
}

// seatbeltContractCommandPaths — 契约 `[[命令]]` 登记过的 argv[0]（只收绝对路径，去重排序）。
//
// ★ 为什么这是「收窄」而不是「放宽」：`[[命令]]` 段在契约里的定义本来就是
//
//	「茧内**可被 exec 调用**的一次性命令白名单」（见 spec.go 的 Commands 注释）。
//	这一段此前只被命令面（`cocoon exec --name`）用来查 argv，没进过 process-exec 那一行 ⇒
//	契约写着能跑、真跑却是 rc=126。这里补的是「同一条判据的落地面」，不是新判据。
//
// ★ 裸命令名（非绝对路径）不进来：profile 是按路径匹配的，裸名由 execvp 的 PATH 解析，
//
//	这里替它猜一个宿主路径出来才是错的（与 seatbeltAbsArgv0 同口径）。这类命令仍可走
//	ExecDirs（/bin、/usr/bin 等）。
func seatbeltContractCommandPaths(spec *Spec) []string {
	if spec == nil || len(spec.Commands) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(spec.Commands))
	out := make([]string, 0, len(spec.Commands))
	for _, c := range spec.Commands {
		if len(c.Entry) == 0 {
			continue
		}
		for _, p := range seatbeltAbsArgv0(c.Entry[0]) {
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// seatbeltAIAllowedSockets — 本次 Exec 要放行的 unix socket（0 或 1 个）。
//
// 只认**控制面注入**的那一份 `ZERG_AI_SOCKET`（opts.Env，来自 AIPlan.Environ）；契约
// `[环境]` 里手写的同名键不算 —— 那条路是「茧作者自己写的」，不该能替沙箱开网络口子。
func seatbeltAIAllowedSockets(env map[string]string) []string {
	if s := seatbeltAISocketFromEnv(env); s != "" {
		return []string{s}
	}
	return nil
}

// seatbeltAISocketFromEnv — 从交给茧内进程的 env 里取「可以连的那一个 AI socket」。
//
// 只认 broker 的落点：绝对路径 + 文件名恒为 `ai.sock`（AISocketHostFileName，与
// broker_ai_unix.go 的 bind 同一个常量）。
//
// ★ 为什么按 env 取而不是按契约开一位：socket 的宿主路径由控制面在 open 时算出
//
//	（`<状态目录>/broker/ai.sock`，见 cocoonAISocketHostPath），随 AIPlan 的
//	`ZERG_AI_SOCKET` 注入到**每个服务**的 env；后端只看「实际要交给这个进程的 env」，
//	就不必把这条路径的算法再抄一遍（两处各算一次迟早分家）。
//
// ★ 窄在哪：文件名不是 ai.sock 一律不认 ⇒ 谁也没法靠设一个 env 就把任意 unix socket
//
//	放行；空串 = 没有 AI 面 = 不放行（net=none 的其余面原样拒）。
func seatbeltAISocketFromEnv(env map[string]string) string {
	s := strings.TrimSpace(env[EnvAISocket])
	if s == "" || !filepath.IsAbs(s) || filepath.Base(s) != AISocketHostFileName {
		return ""
	}
	if strings.ContainsAny(s, "\x00\n\r\t") {
		return ""
	}
	return filepath.Clean(s)
}

// ── 实例表落盘（跨进程）──────────────────────────────────────────────
//
// 为什么必须有这一段（实测，见 cocoon-probe-5-20261027.md §5）：`cocoon open` / `exec` /
// `close` 是**三个进程**，而上面那张 `insts map[string]*seatbeltInstance` 是**进程内内存**。
// 不落盘时 exec 在新进程里查 `seatbelt-1` 必然 miss ⇒ ErrInstanceNotFound ⇒ 退 1，
// 「seatbelt 能拿真 rc」这件事在 CLI 上就永远走不到（这正是 fake 后端已经踩过的坑：
// 它落了 `fake-instances.json` 才让 lookup 跨得过进程）。
//
// 三条边界（改这段前先读一遍）：
//
//	① 落的是**实例表**（谁被签发过、谁已销毁、茧根在哪、网络档是什么），不是「茧活着」的证据。
//	   本后端不起包装进程（sandbox-exec 原地 exec），所以盘上没有 pid —— 判活要走 meta 里的 pid
//	   ＋ DetachedStatus，✗ 不许拿这张表当存活凭据。
//	② exec **只读不写**：诊断计数不落盘（它们不是契约面，落盘只会引入无谓的 RMW 竞争）。
//	   写盘只在 Provision / Destroy。
//	③ 件在**每座茧自己的目录**里（`close --purge` 随目录删，无额外清账）。

// seatbeltStateName — 实例表在茧目录里的件名。
const seatbeltStateName = "seatbelt-instances.json"

// seatbeltStateSchema — 件头版本。读不懂就报错，✗ 不猜（猜错等于把别人的表当自己的用）。
const seatbeltStateSchema = 1

// seatbeltState — 盘上那份实例表。
type seatbeltState struct {
	Schema    int                `json:"schema"`
	NextID    int                `json:"next_id"`
	Instances []seatbeltStateRec `json:"instances"`
}

// seatbeltStateRec — 一条实例记录（只有这四样是跨进程有意义的）。
//
// ★ HostNet 必须落：新进程拼 profile 时要用它决定「禁网还是放开」——
//
//	拿不到就等于每次 exec 都偷偷退回缺省档（写的是 host 契约、跑的是 none 沙箱，
//	或反过来把该关的网放开），两边都是静默错。
type seatbeltStateRec struct {
	ID      string `json:"id"`
	Gone    bool   `json:"gone"`
	Root    string `json:"root,omitempty"`
	HostNet bool   `json:"host_net,omitempty"`
	// CommandPaths — 契约 `[[命令]]` 登记过的 argv[0]（绝对路径）。
	//
	// ★ 必须落盘的理由与 HostNet 同一条：`cocoon exec` 是**另一个进程**，它拼 profile 时
	//   内存里没有契约；不落这一格，登记过的命令在 exec 那条路上仍是 rc=126。
	// ★ omitempty：老茧（本段之前开的）读进来就是空表 ⇒ 行为与从前逐字相同。
	CommandPaths []string `json:"command_paths,omitempty"`
}

// loadSeatbeltState — 读盘上的实例表。
//
// ★ 件不存在 ⇒ (nil, nil)：旧茧（接这段之前开的）与首次 open 都走这一支。
func loadSeatbeltState(p string) (*seatbeltState, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("cocoon: 读 seatbelt 实例表 %s 失败: %w", p, err)
	}
	var st seatbeltState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("cocoon: 解析 seatbelt 实例表 %s 失败: %w", p, err)
	}
	if st.Schema != seatbeltStateSchema {
		return nil, fmt.Errorf("cocoon: seatbelt 实例表 %s 的 schema=%d（本版只认 %d）",
			p, st.Schema, seatbeltStateSchema)
	}
	return &st, nil
}

// saveSeatbeltState — 原子落盘：同目录临时件 → chmod → rename。
//
// ★ 必须 tmp+rename：两个 CLI 同时 open 时读到的必须是**整件**旧态或**整件**新态，
// ✗ 不能是半截 JSON（截断的表会被读成解析错，等于把一座好茧判死）。
func saveSeatbeltState(p string, st *seatbeltState) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("cocoon: 序列化 seatbelt 实例表失败: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cocoon: 建 seatbelt 实例表父目录 %s 失败: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".seatbelt-instances-*.tmp")
	if err != nil {
		return fmt.Errorf("cocoon: 造 seatbelt 实例表临时件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename 成功后是空操作；失败时把残留收掉
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("cocoon: 写 seatbelt 实例表临时件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cocoon: 关 seatbelt 实例表临时件失败: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return fmt.Errorf("cocoon: seatbelt 实例表改权限失败: %w", err)
	}
	if err := os.Rename(tmpName, p); err != nil {
		return fmt.Errorf("cocoon: seatbelt 实例表落位失败（%s）: %w", p, err)
	}
	return nil
}

// statePathLocked — 盘上实例表路径（没接线 ⇒ 空串 = 不走盘）。
func (b *SeatbeltBackend) statePathLocked() string {
	if b.BaseDir == "" {
		return ""
	}
	return filepath.Join(b.BaseDir, seatbeltStateName)
}

// mergePersistLocked — 把若干条记录并进盘上那张表（read-modify-write；调用方持 b.mu）。
//
// ★ 必须**合并**而不是整表覆盖：盘上表里可能有别的进程签发的号（本进程内存里没有），
// 整表覆盖会把它们抹掉 —— 那是「两个 CLI 交错」时最安静的一种坏法。
func (b *SeatbeltBackend) mergePersistLocked(recs ...seatbeltStateRec) error {
	p := b.statePathLocked()
	if p == "" {
		return nil // 没接线（单测 / 不落盘的用法）：不落盘
	}
	st, err := loadSeatbeltState(p)
	if err != nil {
		return err
	}
	if st == nil {
		st = &seatbeltState{Schema: seatbeltStateSchema}
	}
	for _, rec := range recs {
		replaced := false
		for i := range st.Instances {
			if st.Instances[i].ID == rec.ID {
				st.Instances[i] = rec
				replaced = true
				break
			}
		}
		if !replaced {
			st.Instances = append(st.Instances, rec)
		}
	}
	if b.nextID > st.NextID {
		st.NextID = b.nextID
	}
	sort.Slice(st.Instances, func(i, j int) bool { return st.Instances[i].ID < st.Instances[j].ID })
	return saveSeatbeltState(p, st)
}

// seatbeltRecOf — 内存实例 → 盘上一条记录。
func seatbeltRecOf(st *seatbeltInstance) seatbeltStateRec {
	rec := seatbeltStateRec{ID: st.id, Gone: st.gone, Root: st.root, CommandPaths: st.cmdPaths}
	if st.spec != nil {
		rec.HostNet = st.spec.HostNet()
		if len(rec.CommandPaths) == 0 {
			rec.CommandPaths = seatbeltContractCommandPaths(st.spec)
		}
	}
	return rec
}
