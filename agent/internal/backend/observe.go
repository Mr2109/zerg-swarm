// observe.go —— P7 批 1：观测面只读装配（/eggs、/services 共用的真源出口）。
//
// 设计真源：设计稿 §5.4（观测面）——「权威状态只放一处：状态机在子端，观测面只读」。
//
// 红线（本文件自我约束）：
//   - 只读：不写任何 Manager 状态，不改 P2 判定逻辑
//     （acquireInflight / releaseInflight / ReapIdle 语义原样，p2_lifecycle.go 未动）；
//   - 如实：字段取不到就缺席（零值 + omitempty），不编造；
//   - 排序：按 egg_id 排序，输出可复现。
package backend

import (
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/enclosure"
	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
)

// EngineImplOf 实际会执行的引擎实现名（设计 §1.2：引擎实现/变体是卵的必需字段）。
//
// 判据与 serviceKind 同源（residency.go），按「实际会执行什么」给真值：
//  1. 卵声明了 engine_impl → 原样采用（声明即事实；与实际执行的相符性由孵化映射校验）；
//  2. cmd: → 取首词的可执行「可辨识短名」（见 shortEngineName）；
//  3. backend 声明且非 llama 家族（如 "ds4-server"）→ 原样返回（那是引擎家族名）；
//  4. 其余（llama 家族 / 未声明）→ **按实际探测到的可执行文件给真值**：
//     例：node-a 上是 `build-hip-flash/llama-server` —— 这正是「卵要体现出用的是什么引擎」：
//     只取基名会把 hip-flash 与主线 llama-server 混成一个名字，两枚不同的卵看起来一样。
//     探测不到任何可执行文件时退回 "llama-server"。
func EngineImplOf(entry *registry.ModelEntry) string {
	if entry == nil {
		return shortEngineName(detectLlamaServerPath())
	}
	if v := strings.TrimSpace(entry.EngineImpl); v != "" {
		return v
	}
	if cmd := strings.TrimSpace(string(entry.Cmd)); cmd != "" {
		if f := strings.Fields(cmd); len(f) > 0 {
			return shortEngineName(f[0])
		}
	}
	if b := strings.TrimSpace(entry.Backend); b != "" && b != "llama-server" {
		return b
	}
	return shortEngineName(detectLlamaServerPath())
}

// engineImplGenericDirs 命名时跳过的通用可执行目录：这些目录名不携带「哪个引擎实现」的信息。
var engineImplGenericDirs = map[string]bool{
	"bin": true, "sbin": true, "lib": true, "libexec": true,
	"usr": true, "local": true, "opt": true, "homebrew": true, ".brew": true,
}

// shortEngineName 把引擎可执行路径压成「可辨识短名」：跳过通用目录，
// 取最近的一个非通用目录名 + 基名 ⇒ **不同的 build / fork 彼此可区分**。
//
//	/home/<user>/llama.cpp-src/build-hip-flash/bin/llama-server → build-hip-flash/llama-server
//	/home/<user>/llama-k2/build-k2/bin/llama-server             → build-k2/llama-server
//	/home/<user>/agent/run-k2.sh                                → agent/run-k2.sh
//	/opt/homebrew/bin/llama-server                           → llama-server
//	llama-server                                             → llama-server
func shortEngineName(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	base := filepath.Base(clean)
	dir := filepath.Dir(clean)
	for i := 0; i < 8; i++ { // 有界上溯：最多看 8 层，避免病态路径下空转
		d := filepath.Base(dir)
		if d == "" || d == "." || d == string(filepath.Separator) {
			return base
		}
		if !engineImplGenericDirs[d] {
			return d + "/" + base
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return base
		}
		dir = parent
	}
	return base
}

// EggObservation 观测面单枚卵的只读事实卡（server 层 /eggs 与 /services 的装配输入）。
//
// 字段缺席 = 本端真没有（零值缺席，不编造）：
//   - IdleArmedRemainS nil = 不在空窗计时中（或已到期待巡检收走）；
//   - SchemaVersion 0 = 卵声明未声明格式版本号（遗留条目，如实标出）；
//   - Unit 空 = 孵化器（P1 单元化）尚未落地，无单元归属可报；
//   - RssGb 是进程实测 RSS——逐进程 GTT 归因按 pid 匹配由 server 层接线（§8.7）；
//   - EnclosureVerified=false 且 EnclosureNote 非空 = 孵化后**没核到**隔离证据（读不到）；
//     Note 空 + false = 本端从未声称过隔离（裸 exec 路径），两者不是一回事（§6.9）；
//   - Enclosure nil = 本端从未声称过隔离（裸 exec 路径）；非 nil = 本次核验的等级声明（见下）。
type EggObservation struct {
	EggID      string // 注册表卵名（=驻留键，真 egg_id）
	Model      string
	EngineImpl string // 实际会执行的引擎实现名（EngineImplOf）
	// SlotsKind 该引擎的**槽位面**（openai / llama / none）：来自引擎定义的 caps.slots_kind。
	// ★ 2026-10-31（T-9）：有的引擎根本不提供 /slots（rec 就是），
	//   此时「判不了」与「不支持」是两件事 —— 前者是故障，后者是能力边界。
	SlotsKind string
	Unit      string // 孵化器单元归属（P1 单元化落地前恒空）
	State     string // ready / loading / idle_armed / draining / crashed / sleeping
	Port      int
	PID       int // 引擎进程 pid（0 = 无进程句柄）；逐进程 GTT 归因与排除的键
	Inflight  int // P2 在飞引用计数（唯一真源）
	// Watchdog 最近一次活性看门狗判词（设计-活性看门狗 §6）；nil = 本卵还没被看过。
	Watchdog *WatchdogObservation
	// IdleArmedRemainS 空窗计时剩余秒数；nil = 不在空窗计时中。
	// 与 IdleArmedRemainingS 同口径（同一把锁内的状态 + 每卵阈值），只是随快照一次读出。
	IdleArmedRemainS *float64
	SchemaVersion    int     // 卵声明格式版本号；0 = 未声明（如实标出）
	RssGb            float64 // 进程实测 RSS（GB）；GTT 逐进程口径由 server 层按 PID 接线
	// EnclosureVerified 封闭性是否**实读核验通过**（§6.9：静默失效不得当凭据）。
	//
	// false 有且只有两种含义，靠 EnclosureNote 区分：
	//   - 「未核验 / 读不到」（拿不到 pid、读不到 mountinfo）—— 卵**照常服务**，但「已核验」不成立；
	//   - 「实读核验不符」—— 该卵已被**收卵 + 拒孵**，正常情况下不会出现在快照里。
	// 裸 exec 路径（孵化开关关）恒 false 且 Note 空 = 本端从未声称过隔离，不是「核验失败」。
	EnclosureVerified bool
	// EnclosureNote 核验留痕（一句话）：通过 = 结论 + 各项实测值；未核验 = 「未核验：<原因>」。
	EnclosureNote string
	// Enclosure 茧壁的**等级声明**（§4.2 四级 / §六 判据 8）：expected 与 observed 两个字段都在里面、
	// 可不等（v1 旧档案未申报期望时 expected 如实留空）；形状与卵档案同一份（`enclosure.Verdict`），
	// 不许在这里另造一套字段名。
	//
	// 与上面两个字段的关系（**兼容演进，不是平行真相**）：
	//   - EnclosureVerified/EnclosureNote 是旧口径的布尔摘要（保留给既有消费侧，标 deprecated）；
	//   - Enclosure 是同一个事实的完整形态（含 expected/observed/allowlist/checked_at）。
	//   - Enclosure == nil ⇔ 本端从未声称过隔离（裸 exec 路径），此时旧两字段也恒为 false/空。
	Enclosure *enclosure.Verdict
	// Argv 本卵实际执行的引擎命令行（可执行 + 参数，逐字来自 buildEngineArgv · GAP-20260926-01）。
	// 缺席（nil）＝ 本端从未为此卵记下 argv（未起成 / 未赋值）⇒ 如实缺席，**不编**一个空数组。
	Argv []string
	// Cmd 本卵的**声明启动命令**（注册表 `cmd:` 逐字 · GAP-20261006-02 远程机取数面）：
	// 与 Argv（实际执行）不同 —— Cmd 是名册声明、可含 {file}/{port}/{dir} 占位符，
	// 是「四方不一致命令面」（GAP-20260926-04）**远程 side** 要读的子端本地真源。
	// 缺席（空）= 本端从未为此卵声明 cmd（走默认命令）⇒ 如实缺席，不编。
	Cmd string
	// Expand 蛋展开的**中间态**（GAP-20261018-15）：nil = 此刻不在展开（如实缺席）。
	//
	// 为什么单独一格而不动 State：State 是状态机的词表（ready/loading/...），装载期的状态
	// 仍是 loading；「展开到哪一步」是**装载内部的阶段**，另开一格既不搅状态机，又让只读面
	// 在首次展开那几百秒里有真读数（而不是只看到 loading、然后被超时判红）。
	Expand *ExpandObservation
}

// ExpandObservation 蛋展开的中间态读数（`/eggs` 的 `expand` 子对象 · GAP-20261018-15）。
//
// 真源 = `eggpkg.ExpandProgress`（`.expanding` 那枚件的正文）。字段名逐字对齐它，
// ✗ 不在这里另造一套词（两套词必然漂移）。
type ExpandObservation struct {
	State         string `json:"state"` // 恒 `expanding`
	BytesDone     int64  `json:"bytes_done"`
	BytesTotal    int64  `json:"bytes_total"`
	SegmentsDone  int    `json:"segments_done"`
	SegmentsTotal int    `json:"segments_total"`
	// StartedAt 展开开始时刻（RFC3339；拿不到 ⇒ 缺席，不编一个当前时刻）。
	StartedAt string `json:"started_at,omitempty"`
}

// enginePIDOf 取一枚托管卵的引擎进程 pid（只读）：
//   - 孵化路径（sp.proc == nil）：核验时实读到的空间内引擎 pid（sp.enginePID）；
//   - 裸 exec 路径：本端子进程 pid。
//
// 两条路径都要能给 pid，否则观测面会把本端自己孵的卵当成「外部占用者」（缺陷 14，真机实测）。
// 拿不到就如实返回 0（不编造）。
func enginePIDOf(sp *subproc) int {
	if sp == nil {
		return 0
	}
	if sp.enginePID > 0 {
		return sp.enginePID
	}
	if sp.proc != nil && sp.proc.Process != nil {
		return sp.proc.Process.Pid
	}
	return 0
}

// PIDSet 当前托管卵的引擎进程 pid 集合（只读快照；§8.7 排除本端托管项用）。
func (m *Manager) PIDSet() map[int]struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[int]struct{}, len(m.procs))
	for _, sp := range m.procs {
		// 孵化路径（sp.proc == nil）：用核验时实读到的**空间内引擎 pid**——
		// 不加这一支，本端自己孵的卵会被 external_occupancy[] 误报成「外部占用者」（缺陷 14，真机实测）。
		if pid := enginePIDOf(sp); pid > 0 {
			out[pid] = struct{}{}
		}
	}
	return out
}

// EggObservations 当前托管卵的只读快照（按 egg_id 排序，可复现）。
// 单次持锁出一份自洽快照；空窗剩余秒数在同一临界区内按同一 now 计算（与状态一致）。
func (m *Manager) EggObservations() []EggObservation {
	// ★ 缺口 `GAP-20261018-13`：观测面是**唯一**被周期驱动的地方（`server/events_endpoint.go`
	// 的 1s 只读巡检 → 本函数；主控也定期拉 `/eggs`）⇒ 存在性巡检挂在这里，**不另起 goroutine**。
	// 节流在 `PatrolResidency` 内（最短 2s）⇒ 本行不会把 `/eggs` 拖慢。
	//
	// ★ 顺序：先巡检（它自己按 `m.mu → resMu` 序拿锁），**再**进本函数的 `m.mu` —— 不嵌套。
	m.PatrolResidency()
	m.mu.Lock()
	now := time.Now()
	out := make([]EggObservation, 0, len(m.procs))
	for name, sp := range m.procs {
		if sp == nil || name == "" {
			continue
		}
		o := EggObservation{
			EggID:             name,
			Model:             name,
			EngineImpl:        EngineImplOf(sp.entry),
			SlotsKind:         slotsKindOf(sp.entry),
			State:             sp.state,
			Port:              sp.port,
			Inflight:          sp.inflight,
			Watchdog:          sp.watchdog,
			EnclosureVerified: sp.enclosureVerified,
			EnclosureNote:     sp.enclosureNote,
			Enclosure:         sp.enclosure,
			Argv:              sp.engineArgv,
		}
		if sp.entry != nil {
			o.SchemaVersion = sp.entry.SchemaVersion
			// 声明 cmd:（注册表逐字 · 远程机取数面 GAP-20261006-02）——与 Argv（实际执行）分开。
			o.Cmd = strings.TrimSpace(string(sp.entry.Cmd))
		}
		if pid := enginePIDOf(sp); pid > 0 {
			o.PID = pid
			o.RssGb = readProcessRssGb(pid)
		}
		// 单元名（孵化路径才有；裸 exec 路径如实空 —— 那是本端进程，不属任何单元）
		o.Unit = sp.Unit
		// 蛋展开中间态（GAP-20261018-15）：只有展开窗口里非空；空 ⇒ 缺席（不造 0/0 进度）。
		if sp.expandPhase != "" {
			eo := &ExpandObservation{
				State:         sp.expandPhase,
				BytesDone:     sp.expandDone,
				BytesTotal:    sp.expandTotal,
				SegmentsDone:  sp.expandSegsDone,
				SegmentsTotal: sp.expandSegsTotal,
			}
			if !sp.expandStartedAt.IsZero() {
				eo.StartedAt = sp.expandStartedAt.UTC().Format(time.RFC3339)
			}
			o.Expand = eo
		}
		if sp.state == StateIdleArmed {
			// 与 IdleArmedRemainingS 同口径：阈值 − 距最后活动；已到期如实给 0
			//（到期但巡检尚未收走的短暂窗口，不谎报为正值）。
			remain := eggIdleUnloadThreshold(sp.entry) - now.Sub(sp.lastUsed)
			if remain < 0 {
				remain = 0
			}
			r := remain.Seconds()
			o.IdleArmedRemainS = &r
		}
		out = append(out, o)
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].EggID < out[j].EggID })
	return out
}
