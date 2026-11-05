package cocoon

// 假后端：**不落盘、不起进程**，只用内存记账。
//
// 两个用途：
//  1. 编排层（起服务的顺序、readiness、级联停、RC 判定）在没有真后端时能整链跑通；
//  2. 测试要造「超时」「被信号杀」「非零退出」这些真跑很难稳定复现的情形。
//
// ★ 它**不许**顺手把不合契约的结果改好：结果照预设原样返回，返回前过一遍
// ExecResult.Validate；预设本身违反契约（如 TimedOut=true 且 RC=0）就报错——
// 这样「超时不许伪装成 0」这条规则是被测试打住的，不是靠注释自觉。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// fakeBackendName — 假后端写进 Instance.Backend 的名字。
const fakeBackendName = "fake"

// FakeFirstHostPort — 假后端从 20000 起分配宿主端口（与设计稿 §D 的样例量级一致）。
const FakeFirstHostPort = 20000

// FakeBackend — 内存假后端（实现 Backend）。并发安全。
type FakeBackend struct {
	mu sync.Mutex

	nextID   int
	nextPort int

	insts map[string]*fakeInstance
	// provisioned — provision 顺序（诊断用；不等于存活集合）。
	provisioned []string
	// calls — 五动作流水（"provision fake-1"、"expose fake-1 8000->20000" …）。
	calls []string
	// script — argv 键 → 待回放的结果队列（FIFO，用尽后落 fallback）。
	script map[string][]ExecResult
	// fallback — 没预设时用的结果（零值 = RC=0 正常退出）。
	fallback ExecResult
	// usedPorts — 已发出去的宿主端口（destroy 时回收）。
	usedPorts map[int]bool
	// freePorts — 回收来的端口（升序；分配时优先复用最小的，模拟「端口随实例归还」）。
	freePorts []int
	// cocoonDir — 「茧目录」接线口（`CocoonDirSetter`）：非空时实例表落盘到
	// <cocoonDir>/fake-instances.json，**别的进程**（exec / close）才查得到 open 签发的那一号。
	// ★ 空串 = 纯内存：单测与编排测试换掉了工厂、从不接线 ⇒ 零盘面，行为与接线前逐字相同。
	// ★ 落点必须是**每座茧自己的目录**（见 SetCocoonDir 的注释）：`fake-1` 是 per-dir 命名空间。
	cocoonDir string
}

type fakeInstance struct {
	id   string
	spec *Spec
	root string

	mounts     map[string]FakeMount // innerPath → 挂载
	mountOrder []string
	ports      map[string]int // "inner/bind" → 宿主端口
	execs      int
	last       *FakeExec
	gone       bool
}

// FakeMount — 假后端记下的一次挂载。
type FakeMount struct {
	Host  string
	Inner string
	RO    bool
}

// FakeExec — 假后端记下的一次 exec 入参（供断言「确实透传了」）。
type FakeExec struct {
	Instance Instance
	Argv     []string
	Opts     ExecOpts
}

// ── 实例表落盘（跨进程）────────────────────────────────────────────────
//
// 为什么要有这一段：`cocoon open` / `exec` / `close` 是**三个进程**，而上面那张
// `insts map[string]*fakeInstance` 是**进程内内存**。不落盘时 exec 在新进程里查
// `fake-1` 必然 miss ⇒ ErrInstanceNotFound ⇒ 退 1（这是病根，不是 exec 的 bug）。
//
// 三条边界（改这段前先读一遍）：
//
//	① 落的是**实例表**（谁被签发过、谁已销毁、占了哪些端口），不是「茧活着」的证据 ——
//	   假后端不起进程、PID 恒 0；`status` 的 alive 仍为 false 是设计后果，不是没修干净。
//	② exec **只读不写**：回放本身不改盘（诊断计数 execs/last/calls 也不落盘 —— 它们
//	   不是契约面，落盘只会引入无谓的 RMW 竞争）。写盘只在 Provision / Expose / Destroy。
//	③ 件在**每座茧自己的目录**里（`close --purge` 随目录删，无额外清账），且 `fake-1` 是
//	   per-dir 命名空间 ⇒ ✗ 别把这个件挪到「全局状态根」：那样两座茧会串号。

// fakeStateName — 实例表在茧目录里的件名。
const fakeStateName = "fake-instances.json"

// fakeStateSchema — 件头版本。读不懂就报错，✗ 不猜（猜错等于把别人的表当自己的用）。
const fakeStateSchema = 1

// fakeState — 盘上那份实例表。
type fakeState struct {
	Schema    int            `json:"schema"`
	NextID    int            `json:"next_id"`
	Instances []fakeStateRec `json:"instances"`
}

// fakeStateRec — 一条实例记录（只有这三样是跨进程有意义的）。
type fakeStateRec struct {
	ID    string         `json:"id"`
	Gone  bool           `json:"gone"`
	Ports map[string]int `json:"ports,omitempty"`
}

// loadFakeState — 读盘上的实例表。
//
// ★ 件不存在 ⇒ (nil, nil)：旧茧（接线前开的）与首次 open 都走这一支，调用方按
// 「没有这张表」处理 ⇒ 与接线前的行为逐字相同（exec 照旧报实例不存在）。
func loadFakeState(p string) (*fakeState, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("cocoon: 读假后端实例表 %s 失败: %w", p, err)
	}
	var st fakeState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("cocoon: 解析假后端实例表 %s 失败: %w", p, err)
	}
	if st.Schema != fakeStateSchema {
		return nil, fmt.Errorf("cocoon: 假后端实例表 %s 的 schema=%d（本版只认 %d）",
			p, st.Schema, fakeStateSchema)
	}
	return &st, nil
}

// saveFakeState — 原子落盘：同目录临时件 → chmod → rename。
//
// ★ 为什么必须 tmp+rename：两个 CLI 同时 open 时各写一次，读到的必须是**整件**旧态
// 或**整件**新态，✗ 不能是半截 JSON（截断的表会被 loadFakeState 读成解析错，等于把
// 一座好茧判死）。
func saveFakeState(p string, st *fakeState) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("cocoon: 序列化假后端实例表失败: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cocoon: 建假后端实例表父目录 %s 失败: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".fake-instances-*.tmp")
	if err != nil {
		return fmt.Errorf("cocoon: 造假后端实例表临时件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename 成功后本条是空操作；失败时把残留收掉
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("cocoon: 写假后端实例表临时件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cocoon: 关假后端实例表临时件失败: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return fmt.Errorf("cocoon: 假后端实例表改权限失败: %w", err)
	}
	if err := os.Rename(tmpName, p); err != nil {
		return fmt.Errorf("cocoon: 假后端实例表落位失败（%s）: %w", p, err)
	}
	return nil
}

// NewFakeBackend — 造一个空的假后端（端口从 FakeFirstHostPort 起）。
func NewFakeBackend() *FakeBackend {
	return &FakeBackend{
		nextPort:  FakeFirstHostPort,
		insts:     make(map[string]*fakeInstance),
		script:    make(map[string][]ExecResult),
		usedPorts: make(map[int]bool),
	}
}

// 编译期钉住：假后端必须满足接口（接口一改，这里立刻红）。
var (
	_ Backend            = (*FakeBackend)(nil)
	_ CapabilityReporter = (*FakeBackend)(nil)
	// ★ 接线后假后端也吃茧目录（实例表要落在茧目录里才跨得过进程）；
	//   不接线（cocoonDir 空串）时它仍是纯内存 —— 单测与编排测试走的就是那一支。
	_ CocoonDirSetter = (*FakeBackend)(nil)
)

// Name — 后端名（Instance.Backend 同字面量；与 NsjailBackend.Name 对称）。
func (b *FakeBackend) Name() string { return fakeBackendName }

// Capabilities — 假后端的能力面：**没有隔离、没有对端身份、不起进程**。
//
// ★ 这里照实写 none/false，✗ 不借用平台表（`LinuxCapabilities()` 说的是「真 nsjail 能给
// 什么」，与本节的后端不是一件事）。Expose 是唯一一个 true：它真会分配一个宿主端口号
// ——但只是记账（不转发），所以 ExposeMechanism 必须把话说明白。
func (b *FakeBackend) Capabilities() (Capabilities, error) {
	c := Capabilities{
		Platform:            HostPlatform(),
		Isolation:           "fake（脚手架 · 无隔离）",
		PeerIdentity:        PeerIdentityNone,
		PeerMechanism:       "无（假后端不签发对端身份）",
		ProcessTreeKill:     false,
		KillMechanism:       "无内核级回收（假后端不起进程）",
		SymlinkNoFollow:     false,
		SymlinkMechanism:    "待接真后端",
		CrossMountGuard:     false,
		CrossMountMechanism: "待接真后端",
		Expose:              true,
		ExposeMechanism:     "仅记账（假后端分配宿主端口号，不做真转发）",
		Overlay:             false,
		OverlayMechanism:    "无（假后端不起进程、不碰文件系统：没有镜像根可叠）",
		// ── 契约面：脚手架后端的口径 = 记账。
		// ★ Mount 会校验路径形态、按 inner 去重并**如实记进挂载表**（FakeBackend.Mounts 可查），
		//   所以这几位声明 true 是「它按自己的契约把这件事记下来了」，不是「它真挂了」。
		//   人面已经写明「脚手架 · 无隔离 / 不起进程」（见 Isolation），不存在冒充隔离；
		//   若哪天要给假后端加「拒绝未实现面」的判据，改这里一处即可（门只读 Capabilities）。
		Stub:       true,
		StubHow:    "仅记账（脚手架不起进程：替身文件不落盘、挂载表照记一条 RO 项）",
		ROMount:    true,
		ROMountHow: "仅记账（登记 host/inner/ro，不调用任何 mount(2)）",
		UDS:        true,
		UDSHow:     "仅记账（ZERG_AI_SOCKET 照发；脚手架不起进程 ⇒ 没有进程会去连，也没有连接可失败）",
		Farm:       true,
		FarmHow:    "仅记账（硬链农场按 PlanFarm 切分，需要挂时记一条 RO 项；不起进程、不碰真实 /data）",
	}
	if err := c.Validate(); err != nil {
		return Capabilities{}, err
	}
	return c, nil
}

// ExecKey — argv 的脚本键（用 NUL 拼，避免 "a b" 与 "a"+"b" 撞在一起）。
func ExecKey(argv []string) string { return strings.Join(argv, "\x00") }

// ── 预设（测试/编排用）────────────────────────────────────────────────

// Script — 给某条 argv 排一串结果：第 n 次调用回放第 n 个，用尽后落 fallback。
func (b *FakeBackend) Script(argv []string, results ...ExecResult) *FakeBackend {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := ExecKey(argv)
	b.script[key] = append(b.script[key], results...)
	return b
}

// SetFallback — 没预设时返回什么（零值 = 成功、空输出、0ms）。
func (b *FakeBackend) SetFallback(r ExecResult) *FakeBackend {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fallback = r
	return b
}

// ── 观测（测试/编排用）────────────────────────────────────────────────

// Calls — 五动作流水副本（按发生顺序）。
func (b *FakeBackend) Calls() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.calls...)
}

// Alive — 实例还在（provision 成功且未 destroy）。
func (b *FakeBackend) Alive(inst Instance) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	fi, ok := b.insts[inst.ID]
	return ok && !fi.gone
}

// LiveIDs — 当前存活实例（按 id 排序，便于稳定断言）。
func (b *FakeBackend) LiveIDs() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for id, fi := range b.insts {
		if !fi.gone {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// LastExec — 该实例最近一次 exec 的入参。
func (b *FakeBackend) LastExec(inst Instance) (FakeExec, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fi, ok := b.insts[inst.ID]
	if !ok || fi.last == nil {
		return FakeExec{}, false
	}
	out := *fi.last
	out.Argv = append([]string(nil), fi.last.Argv...)
	return out, true
}

// Mounts — 该实例的挂载（按挂载顺序）。
func (b *FakeBackend) Mounts(inst Instance) []FakeMount {
	b.mu.Lock()
	defer b.mu.Unlock()
	fi, ok := b.insts[inst.ID]
	if !ok {
		return nil
	}
	out := make([]FakeMount, 0, len(fi.mountOrder))
	for _, inner := range fi.mountOrder {
		out = append(out, fi.mounts[inner])
	}
	return out
}

// HostPorts — 该实例的端口映射副本（茧内端口 → 宿主端口）。
func (b *FakeBackend) HostPorts(inst Instance) map[int]int {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := map[int]int{}
	fi, ok := b.insts[inst.ID]
	if !ok {
		return out
	}
	for key, host := range fi.ports {
		var inner int
		var bind string
		if _, err := fmt.Sscanf(key, "%d/%s", &inner, &bind); err != nil {
			continue
		}
		out[inner] = host
	}
	return out
}

// ProvisionedSpec — 该实例的契约（编排层用）。
func (b *FakeBackend) ProvisionedSpec(inst Instance) (*Spec, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	fi, ok := b.insts[inst.ID]
	if !ok {
		return nil, false
	}
	return fi.spec, true
}

// ── 五动作 ────────────────────────────────────────────────────────────

// Provision — 分配 id（fake-1、fake-2…）与一个不落盘的根记号。
// ★ 假后端不起进程 ⇒ PID 恒 0；编排层不许把 PID>0 当「活着」的判据。
func (b *FakeBackend) Provision(ctx context.Context, spec *Spec) (Instance, error) {
	if err := ctx.Err(); err != nil {
		return Instance{}, err
	}
	if spec == nil {
		return Instance{}, ErrNilSpec
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	// ★ 跨进程：新进程的 nextID 从 0 起 —— 不看盘就会把 fake-1 再签发一遍，把上一个进程
	//   那号覆盖掉（同一座茧里两代实例同 id ⇒ exec 打到错的那本账）。
	statePath := b.fakeStatePathLocked()
	if statePath != "" {
		st, lerr := loadFakeState(statePath)
		if lerr != nil {
			return Instance{}, lerr
		}
		if st != nil && st.NextID > b.nextID {
			b.nextID = st.NextID
		}
	}

	b.nextID++
	id := fmt.Sprintf("%s-%d", fakeBackendName, b.nextID)
	fi := &fakeInstance{
		id:     id,
		spec:   spec,
		root:   path.Join("/"+fakeBackendName, id),
		mounts: make(map[string]FakeMount),
		ports:  make(map[string]int),
	}
	b.insts[id] = fi
	b.provisioned = append(b.provisioned, id)
	b.calls = append(b.calls, "provision "+id)

	// ★ 签发即落盘：exec / close 是**另两个进程**，不落盘就等于「签了个只有我自己知道的号」。
	//   写不进盘 ⇒ 撤回内存条目并报错（宁红不假绿：留着它会让本进程 exec 通、下一个进程
	//   查不到 —— 那种「像成了」最难查）。
	if perr := b.mergePersistLocked(fakeStateRecOf(fi)); perr != nil {
		delete(b.insts, id)
		b.provisioned = b.provisioned[:len(b.provisioned)-1]
		b.calls = b.calls[:len(b.calls)-1]
		return Instance{}, perr
	}

	return Instance{ID: id, Backend: fakeBackendName, Root: fi.root}, nil
}

// Exec — 回放预设脚本；没有预设就是成功空跑。
//
// 返回前过 ExecResult.Validate：预设若把「超时」写成 RC=0，这里直接报
// ErrBadExecResult，而不是照抄给上层（那样上层会当成功）。
func (b *FakeBackend) Exec(ctx context.Context, inst Instance, argv []string, opts ExecOpts) (ExecResult, error) {
	if err := ctx.Err(); err != nil {
		return ExecResult{}, err
	}
	if len(argv) == 0 || argv[0] == "" {
		return ExecResult{}, fmt.Errorf("%w: %q", ErrBadArgv, argv)
	}
	if err := opts.Validate(); err != nil {
		return ExecResult{}, err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	fi, err := b.lookupLocked(inst)
	if err != nil {
		// ★ 跨进程（本方案要拔的病根就在这一支）：open 签发的号在**上一个进程**的内存表里，
		//   本进程必然 miss ⇒ 从本茧目录的盘上表按 id 查。
		//   盘上也没有 ⇒ 原样报（旧茧 / 真没这号：与接线前逐字相同）。
		if !errors.Is(err, ErrInstanceNotFound) {
			return ExecResult{}, err
		}
		dfi, derr := b.loadInstanceLocked(inst)
		if derr != nil {
			return ExecResult{}, derr
		}
		if dfi == nil {
			return ExecResult{}, err
		}
		fi = dfi
	}

	key := ExecKey(argv)
	// ★ 严格档（可选补丁）：跨进程查到的实例 spec 恒 nil（内存路径里 spec 由 Provision 给），
	//   据此判「这一号是从盘上查来的」。假后端只会**回放**预设，而跨进程没有任何预设来源
	//   ⇒ 与其回 0 空跑（上层会当成功 —— 静默假绿），不如明报「这一档回放不了」。
	//   要真跑请换真后端（nsjail / 本机 seatbelt 那一类）。
	if fi.spec == nil && len(b.script[key]) == 0 {
		return ExecResult{}, fmt.Errorf("%s: 跨进程查到了 %s，但没有可回放的预设（fake 只回放，"+
			"跨进程没有预设来源）—— 要真跑请换真后端", fakeBackendName, inst.ID)
	}

	res := b.fallback
	if q := b.script[key]; len(q) > 0 {
		res = q[0]
		if len(q) == 1 {
			delete(b.script, key)
		} else {
			b.script[key] = q[1:]
		}
	}

	fi.execs++
	fi.last = &FakeExec{Instance: inst, Argv: append([]string(nil), argv...), Opts: cloneExecOpts(opts)}
	b.calls = append(b.calls, fmt.Sprintf("exec %s %s", inst.ID, strings.Join(argv, " ")))

	if verr := res.Validate(); verr != nil {
		return ExecResult{}, fmt.Errorf("%s: %w", fakeBackendName, verr)
	}
	return res.clone(), nil
}

// Mount — 记账；同一 innerPath 重复挂同一源是 no-op，挂不同源报 ErrMountConflict。
func (b *FakeBackend) Mount(ctx context.Context, inst Instance, hostPath, innerPath string, ro bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if hostPath == "" || !path.IsAbs(hostPath) {
		return fmt.Errorf("%w: 宿主路径必须是绝对路径，得到 %q", ErrBadMount, hostPath)
	}
	if innerPath == "" || !path.IsAbs(innerPath) {
		return fmt.Errorf("%w: 茧内路径必须是绝对路径，得到 %q", ErrBadMount, innerPath)
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	fi, err := b.lookupLocked(inst)
	if err != nil {
		return err
	}
	if old, ok := fi.mounts[innerPath]; ok {
		if old.Host == hostPath && old.RO == ro {
			return nil // 幂等
		}
		return fmt.Errorf("%w: %s 已挂 %s(ro=%v)，拒再挂 %s(ro=%v)",
			ErrMountConflict, innerPath, old.Host, old.RO, hostPath, ro)
	}
	fi.mounts[innerPath] = FakeMount{Host: hostPath, Inner: innerPath, RO: ro}
	fi.mountOrder = append(fi.mountOrder, innerPath)
	b.calls = append(b.calls, fmt.Sprintf("mount %s %s->%s ro=%v", inst.ID, hostPath, innerPath, ro))
	return nil
}

// Expose — 从 FakeFirstHostPort 起递增分配，不重复；同一 (innerPort,bind) 再来是
// 幂等（返回同一宿主端口，真后端也是这个语义）。
func (b *FakeBackend) Expose(ctx context.Context, inst Instance, innerPort int, bind string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if innerPort < 1 || innerPort > 65535 {
		return 0, fmt.Errorf("%w: 茧内端口 %d 越界（1..65535）", ErrBadPort, innerPort)
	}
	if bind == "" {
		bind = DefaultBind
	}
	if !isLoopbackBind(bind) {
		return 0, fmt.Errorf("%w: %q（默认/唯一允许 %s）", ErrBindNotLoopback, bind, DefaultBind)
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	fi, err := b.lookupLocked(inst)
	if err != nil {
		return 0, err
	}
	key := fmt.Sprintf("%d/%s", innerPort, bind)
	if host, ok := fi.ports[key]; ok {
		return host, nil
	}
	host, err := b.allocPortLocked()
	if err != nil {
		return 0, err
	}
	fi.ports[key] = host
	// ★ 端口也落盘：否则下一个进程看到的这张表缺一格（`HostPorts` 与端口回收都按它算）。
	//   写不进 ⇒ 端口也不认（回滚本进程的记账，别让盘上与本进程说法不一）。
	if perr := b.mergePersistLocked(fakeStateRecOf(fi)); perr != nil {
		delete(fi.ports, key)
		delete(b.usedPorts, host)
		b.freePorts = append(b.freePorts, host)
		sort.Ints(b.freePorts)
		return 0, perr
	}
	b.calls = append(b.calls, fmt.Sprintf("expose %s %d->%d on %s", inst.ID, innerPort, host, bind))
	return host, nil
}

// Destroy — 标记销毁并回收端口。**幂等**：已销毁的再调返回 nil；
// 但 id 从没 provision 过是 ErrInstanceNotFound（「幂等」不等于「什么都收」）。
func (b *FakeBackend) Destroy(ctx context.Context, inst Instance) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if inst.ID == "" {
		return fmt.Errorf("%w: 空 id", ErrInstanceNotFound)
	}
	if inst.Backend != "" && inst.Backend != fakeBackendName {
		return fmt.Errorf("%w: %s 不属于 %s 后端", ErrInstanceNotFound, inst.ID, fakeBackendName)
	}
	fi, ok := b.insts[inst.ID]
	if !ok {
		// ★ 跨进程：`close` 在另一个进程里，内存表必然 miss ⇒ 盘上那一号置 gone 并落盘。
		//   盘上也没有 ⇒ 仍报 ErrInstanceNotFound（语义一字不动：`close` 那边本来就有一条
		//   「已经不在了不算失败」的收尾支，见 family_cocoon_lifecycle.go）。
		return b.destroyOnDiskLocked(inst)
	}
	if fi.gone {
		b.calls = append(b.calls, "destroy "+inst.ID+" (noop)")
		return nil
	}
	fi.gone = true
	for _, host := range fi.ports {
		delete(b.usedPorts, host)
		b.freePorts = append(b.freePorts, host)
	}
	sort.Ints(b.freePorts)
	// ★ 「已收过」也要落盘：否则这条只活在本进程里，下一个进程的 exec 还会把这一号当活的
	//   —— 「已销毁」那条判据就永远测不到。
	if perr := b.mergePersistLocked(fakeStateRecOf(fi)); perr != nil {
		return perr
	}
	b.calls = append(b.calls, "destroy "+inst.ID)
	return nil
}

// ── 内部 ──────────────────────────────────────────────────────────────

func (b *FakeBackend) lookupLocked(inst Instance) (*fakeInstance, error) {
	if inst.ID == "" {
		return nil, fmt.Errorf("%w: 空 id", ErrInstanceNotFound)
	}
	if inst.Backend != "" && inst.Backend != fakeBackendName {
		return nil, fmt.Errorf("%w: %s 不属于 %s 后端", ErrInstanceNotFound, inst.ID, fakeBackendName)
	}
	fi, ok := b.insts[inst.ID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrInstanceNotFound, inst.ID)
	}
	if fi.gone {
		return nil, fmt.Errorf("%w: %s", ErrInstanceGone, inst.ID)
	}
	return fi, nil
}

// destroyOnDiskLocked — Destroy 的内存 miss 支：盘上表里有这一号就置 gone + 落盘。
//
// ★ 两个 ErrInstanceNotFound 出口与内存路径同码同义（没有这张表 / 没这一号），✗ 别在这里
// 改成「成功」—— 「收了个不存在的号」必须与「真收掉了」在退码上分得开。
func (b *FakeBackend) destroyOnDiskLocked(inst Instance) error {
	p := b.fakeStatePathLocked()
	if p == "" {
		return fmt.Errorf("%w: %s", ErrInstanceNotFound, inst.ID)
	}
	st, err := loadFakeState(p)
	if err != nil {
		return err
	}
	if st == nil {
		return fmt.Errorf("%w: %s", ErrInstanceNotFound, inst.ID)
	}
	for i := range st.Instances {
		if st.Instances[i].ID != inst.ID {
			continue
		}
		if st.Instances[i].Gone {
			b.calls = append(b.calls, "destroy "+inst.ID+" (noop)")
			return nil
		}
		// 端口回收只在**本进程**有意义（usedPorts/freePorts 都是进程内记账）。
		for _, host := range st.Instances[i].Ports {
			delete(b.usedPorts, host)
			b.freePorts = append(b.freePorts, host)
		}
		sort.Ints(b.freePorts)
		st.Instances[i].Gone = true
		if serr := saveFakeState(p, st); serr != nil {
			return serr
		}
		b.calls = append(b.calls, "destroy "+inst.ID)
		return nil
	}
	return fmt.Errorf("%w: %s", ErrInstanceNotFound, inst.ID)
}

// fakeStatePathLocked — 盘上实例表路径（没接线 ⇒ 空串 = 不走盘）。
func (b *FakeBackend) fakeStatePathLocked() string {
	if b.cocoonDir == "" {
		return ""
	}
	return filepath.Join(b.cocoonDir, fakeStateName)
}

// fakeStateRecOf — 内存实例 → 盘上一条记录。
func fakeStateRecOf(fi *fakeInstance) fakeStateRec {
	rec := fakeStateRec{ID: fi.id, Gone: fi.gone}
	if len(fi.ports) > 0 {
		rec.Ports = make(map[string]int, len(fi.ports))
		for k, v := range fi.ports {
			rec.Ports[k] = v
		}
	}
	return rec
}

// mergePersistLocked — 把若干条记录并进盘上那张表（read-modify-write；调用方持 b.mu）。
//
// ★ 必须**合并**而不是整表覆盖：盘上表里可能有别的进程签发的号（本进程内存里没有），
// 整表覆盖会把它们抹掉 —— 那正是「两个 CLI 交错」时最安静的一种坏法。
func (b *FakeBackend) mergePersistLocked(recs ...fakeStateRec) error {
	p := b.fakeStatePathLocked()
	if p == "" {
		return nil // 没接线（单测 / 编排测试）：不落盘，行为与接线前逐字相同
	}
	st, err := loadFakeState(p)
	if err != nil {
		return err
	}
	if st == nil {
		st = &fakeState{Schema: fakeStateSchema}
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
	return saveFakeState(p, st)
}

// loadInstanceLocked — 内存 miss 时按 id 读盘上表，造一个**不登记**的 fakeInstance。
//
// ★ 返回 (nil, nil) = 盘上也没有这一号（调用方原样报 ErrInstanceNotFound）；
// gone 的那一号报 ErrInstanceGone（与内存路径同码，✗ 别在这里改成 not-found）。
// ★ spec 为 nil 是照实说「跨进程拿不到契约」：exec 只用 argv 键与端口，用不到 spec。
func (b *FakeBackend) loadInstanceLocked(inst Instance) (*fakeInstance, error) {
	p := b.fakeStatePathLocked()
	if p == "" {
		return nil, nil
	}
	st, err := loadFakeState(p)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, nil
	}
	for _, rec := range st.Instances {
		if rec.ID != inst.ID {
			continue
		}
		if rec.Gone {
			return nil, fmt.Errorf("%w: %s", ErrInstanceGone, inst.ID)
		}
		fi := &fakeInstance{
			id:     rec.ID,
			root:   path.Join("/"+fakeBackendName, rec.ID),
			mounts: make(map[string]FakeMount),
			ports:  make(map[string]int, len(rec.Ports)),
		}
		for k, v := range rec.Ports {
			fi.ports[k] = v
		}
		return fi, nil
	}
	return nil, nil
}

// SetCocoonDir — 实现 CocoonDirSetter：把这个目录当实例表的落点父目录。
//
// 口径与 NsjailBackend.SetCocoonDir 同源（① 目录必须已存在：命令面先建目录再交过来；
// ② 绝对化 + Clean；③ 拒非目录 / 拒读不到），只差一条：**空串在这里是合法缺省**
// （= 纯内存，接线前的现状）。
//
// ★★ 落点必须留在**每座茧自己的目录**里：`fake-1` 是 per-dir 命名空间（每个进程、每座茧
// 都从 fake-1 起）。把这个件挪到「全局状态根」⇒ 两座茧同号串账。✗ 别当成优化去改。
// ★ 一个后端实例只有**一个**落点：本版命令面一次进程只动一座茧（open/exec/close 各一次
// 进程调用），所以不按 id 建映射；要支持「一进程多茧落盘」得先把它改成 map[id]dir。
func (b *FakeBackend) SetCocoonDir(dir string) error {
	d := strings.TrimSpace(dir)
	if d == "" {
		b.mu.Lock()
		b.cocoonDir = ""
		b.mu.Unlock()
		return nil
	}
	if !filepath.IsAbs(d) {
		return fmt.Errorf("cocoon: 茧目录 %q 不是绝对路径（相对路径会让实例表落点跟着 cwd 漂）", dir)
	}
	d = filepath.Clean(d)
	st, err := os.Stat(d)
	if err != nil {
		return fmt.Errorf("cocoon: 茧目录 %s 读不到: %w —— 先建目录再把目录交给后端（本方法只校验不建盘）", d, err)
	}
	if !st.IsDir() {
		return fmt.Errorf("cocoon: 茧目录 %s 不是目录", d)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cocoonDir = d
	return nil
}

func (b *FakeBackend) allocPortLocked() (int, error) {
	// 先还回来的（最小的优先），再往后递增。
	for len(b.freePorts) > 0 {
		p := b.freePorts[0]
		b.freePorts = b.freePorts[1:]
		if b.usedPorts[p] {
			continue
		}
		b.usedPorts[p] = true
		return p, nil
	}
	for b.nextPort <= 65535 {
		p := b.nextPort
		b.nextPort++
		if b.usedPorts[p] {
			continue
		}
		b.usedPorts[p] = true
		return p, nil
	}
	return 0, ErrPortExhausted
}

func cloneExecOpts(o ExecOpts) ExecOpts {
	out := o
	out.Stdin = append([]byte(nil), o.Stdin...)
	if o.Env != nil {
		out.Env = make(map[string]string, len(o.Env))
		for k, v := range o.Env {
			out.Env[k] = v
		}
	}
	return out
}
