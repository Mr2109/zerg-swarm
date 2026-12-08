// Package backend 提供后端进程生命周期管理。
//
// 职责：
//   - 根据模型类型启动 llama-server 或 ds4-server
//   - 动态端口分配（9000-9999）
//   - 健康检查（交替探测 /health 和 /v1/models）
//   - 崩溃自愈（重试 3 次后熔断）
//   - 多模型驻留 + 五档裁决淘汰（§八 Q1 默认单槽 / Q2 五档；裁决逻辑在共享包 shared/resources，
//     本包只负责"把状态翻译成入参 + 执行裁决"——见 residency.go）
//   - 请求合并（同模型共享加载槽）
//   - 内存预算检查 + 只卸够腾空间（fail-closed：腾不出缺口就 507 拒装）
//   - 优雅停止（SIGTERM → 等 5s → SIGKILL）
package backend

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"encoding/json"
	"errors"
	"github.com/Mr2109/zerg-swarm/agent/internal/enclosure"
	"github.com/Mr2109/zerg-swarm/agent/internal/modeladapter"
	"github.com/Mr2109/zerg-swarm/agent/internal/monitor"
	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
	"io"
)

// 状态机常量
const (
	StateIdle     = "idle"
	StateLoading  = "loading"
	StateReady    = "ready"
	StateCrashed  = "crashed"
	StateSleeping = "sleeping"
	// P2（设计 §7.7 修补 1）：显式状态「空窗计时中」与「draining」——定义在 p2_lifecycle.go。
	// 状态串：ready → 空窗计时中 → draining → stopped。
)

// subproc 单个模型的后端进程状态。
type subproc struct {
	proc  *exec.Cmd
	port  int
	model string
	entry *registry.ModelEntry
	// exited 引擎退出通道：spawn 后的**回收者** goroutine 独占 cmd.Wait()，结果投这里。
	// nil = 本端没有本进程句柄（孵化路径）。★ 为什么必须有它：没人 Wait() 的子进程死后是
	// 僵尸，而僵尸的 kill(pid,0) 仍然成功 ⇒ pidAlive 判「活着」⇒ 复用判定永远命中
	// ⇒ `egg run` 回「已驻留」却不重起、对话 503（GAP-20261109-07 实机）。
	exited  chan error
	state   string // ready / loading / crashed / sleeping / idle_armed(空窗计时中) / draining
	failCnt int    // 连续健康检查失败次数
	// staleKills 判卡（重连）已用次数 —— 封顶 `max_stale_kills`（J5「有界」那一牙）。
	staleKills int
	// abandoned 重连封顶用尽 ⇒ **放弃**：不自动重置熔断、不重连（`ensureReady` 直接拒）。
	abandoned bool
	lastUsed  time.Time // 最近使用时间（LRU）；P2 起兼作「最后一次活动时间戳」（§7.7 修补 2）
	reqCount  int       // 活跃请求数（旧口径：InferForward 延迟减计数的观测面）
	// Unit 孵化单元的归属名（批 2，开关 ZERG_HATCH 开时由孵化器返回；开关关时**恒空**）。
	// 收卵判据就是它：非空 ⇒ 调 Hatcher.Collect（幂等），空 ⇒ 走既有进程句柄路径。
	// 它与 proc 是两种互斥形态：孵化路径没有本端进程句柄（proc 恒 nil），裸 exec 路径没有单元名。
	Unit string
	// epoch 就绪代：每次「等就绪」自增；停机/替换时也自增 ⇒ 旧观测作废。
	// ★ 2026-11-22（判据级缺陷）：原先没有代的概念，旧实例的 health 会短路新实例的
	// warmup ⇒ 回执「已加载」但新单元还没起来（假已加载）。
	epoch atomic.Uint64
	// readyEpoch 最后一次确认 ready 时的代（观测面用：ready_epoch < epoch ⇒ 正在重起）。
	readyEpoch atomic.Uint64
	// eggMounted v3 直挂（`egg_mode: mount`）的卵：收卵时必须卸挂载。
	// ★ 2026-11-22（判据级缺陷）：原先收卵只 collectUnit 不卸挂载 ⇒ 挂载永久泄漏
	// （`UnmountEggV3` 在生产代码零调用，实测确认）。
	eggMounted bool
	// enclosureVerified 孵化后的封闭性**实读核验**是否通过（§6.9 三态里的「通过」）。
	//
	// 只有拿到 /proc/<pid>/mountinfo 且判定通过才是 true；**「读不到」与「读到不符」都是 false**
	// ——两者靠 enclosureNote 区分，绝不把「没核到」当「核过了」。
	// 裸 exec 路径（孵化开关关）恒 false 且 note 空 = 本端从未声称过隔离。
	enclosureVerified bool
	// enclosureNote 核验留痕（一句话，进观测面 enclosure_note）：
	// 通过 = 结论 + 各项实测值；读不到 = 「未核验：<原因>」；不符 = 「核验不符：<哪几项>」。
	enclosureNote string
	// enclosure 茧壁本次产出的**等级声明**（§4.2 四级 / §六 判据 8；形状与卵档案同一份）。
	// nil = 本端从未声称过隔离（裸 exec 路径）。别把「未申报 expected」与「nil」混了：
	// 前者是 Verdict 里一个空字段，后者是「这条路根本不声称隔离」。
	enclosure *enclosure.Verdict
	// enginePID 孵化路径下**空间内引擎进程**的 pid（核验时实读到的那个；2026-09-15 缺陷 14）。
	//
	// 为什么需要它：孵化路径 sp.proc 恒 nil（引擎不是本端的子进程）⇒ 观测面原先拿不到 pid
	// ⇒ /eggs 缺 unit/gtt_gb，且 external_occupancy[] 把**本端自己孵的卵**误列为「外部占用者」。
	// 裸 exec 路径恒 0（那时用 sp.proc.Process.Pid）。
	enginePID int
	// engineArgv 本卵**实际执行**的引擎命令行（可执行 + 参数，逐字来自 buildEngineArgv）。
	// 缺口 GAP-20260926-01：真 argv 原先只进 stderr.log 的 spawn 行 ⇒ 命令面机读不到。
	// 两条起法都在 spawn 前赋值（裸 exec / 孵化各一处）；未起成 / 未赋值 ⇒ 空 = 如实缺席（不编）。
	engineArgv []string
	// expand* —— 蛋展开的**中间态进度**（GAP-20261018-15）。
	//
	// 为什么挂在 subproc 上：`/eggs` 的状态快照只从 m.procs 出（同一把 m.mu）⇒ 进度与卵条目
	// 天然同源同锁，不必再养一套「影子账本」。只在 `hatchStartLocked` 的**展开窗口**里非空，
	// 展开结束（成功或失败）当刻清掉 —— 空 = 此刻不在展开（如实缺席，不报 0/0）。
	//
	// ★ 它只做观测：`state` 仍是 `loading`（状态机的词表不动），展开中间态另走 `expand.state`。
	expandPhase     string
	expandDone      int64
	expandTotal     int64
	expandSegsDone  int
	expandSegsTotal int
	expandStartedAt time.Time
	// inflight 在飞引用计数（P2，设计 §7.7 修补 3）——「在飞」的唯一真源：
	// 请求进入生成中 +1（acquireInflight）、完成/失败 −1（releaseInflight）。
	// 卸载/切换判据一律取它；引擎 /slots 只作交叉校验，不作为条件。
	inflight int
	// watchdog 最近一次活性看门狗的判词/理由/窗口/工时增量（观测面用；nil = 本卵还没被看过）。
	watchdog *WatchdogObservation
	// pinUntil Q5：显式 pin 的到期时刻（零值 = 未 pin）。无 TTL 的 pin 不允许——见 Manager.Pin。
	pinUntil time.Time
	// pinStart 标记当前 pinUntil 是「显式 start 后的短保护」（见 ArmStartPin）。
	// 只影响日志措辞（`⏸ 收卵推迟…在 start-pin 窗口内`）与观测口径，不改变驱不驱逐的判定。
	pinStart bool
	// unitProgress 引擎输出行进度源的小状态（2.5.15「D 进度源」· 见 `engine_progress.go`）：
	// 缓存「这一枚引擎没有 /slots」＋ 3 s 节流。挂在 sp 上是因为孵化路径 `sp.proc` 恒 nil。
	// 零值即可用（无需在构造点初始化）；读写都在它自带的互斥下（同一枚卵的并发请求共享它）。
	unitProgress engineProgressState
}

// loadWaiter 请求合并：同模型并发请求共享一个加载槽
type loadWaiter struct {
	done   chan struct{}
	result map[string]interface{}
	err    error
}

// Manager 后端管理器，线程安全。多模型驻留 + 五档裁决淘汰（Q1/Q2）。
type Manager struct {
	mu      sync.Mutex
	procs   map[string]*subproc    // model → subproc（多模型驻留）
	loading map[string]*loadWaiter // model → 正在加载的等待组（请求合并）
	// exitCodes —— 06-01（2026-12-07）：回收者拿到的**真实退出码**，等巡检写驻留账本时取走。
	// 为什么放内存而不直接写账本：账本行由巡检（pid 不在活）时写，两处不在一起；
	// 没有这一格，rc=0 正常退出与崩溃都只能记成 process_vanished（无法区分）。
	exitCodes map[string]int
	// exitLoadingFail —— 该模型是**在 loading 阶段**退出的（2026-12-08 · 对抗复核 S24X 指出）：
	//   引擎起不来时也可能 exit(0)，若只看退码就会把「起不来」洗成「正常让出」（released）。
	//   这里单独留一格，巡检写账时据此把 loading 期退出一律挡在 released 之外。
	exitLoadingFail map[string]bool
	registry        *registry.Registry
	machine         string
	maxResident     int // 驻留上限（<=0 视为默认单槽；见 EnvMaxResident / SetMaxResident）
	// idleTTL 空闲 TTL（《设计-资源管理器》§3.3(c) 触发①）：某驻留模型空闲（无在飞请求、
	// 非加载中、pin 未生效）持续超过它即卸载。缺省 = DefaultIdleTTL = **0（不启用）**
	// —— Mr2109 2026-11-29 定（本注释按代码为准回填，2026-12-05：原「300 秒」是 2026-09-13 拍板，
	// 已被 11-29 的定覆盖；缺省 0 ⇒ 永不由空闲触发卸载，显存让位由加载新蛋时的内存驱逐负责）。
	// ZERG_MODEL_TTL_S 覆盖（显式设秒数才启用），设 0 = 关闭；<=0 一律视为未启用。
	idleTTL time.Duration
	// reaperStop 后台 TTL 回收循环的停止信号（nil = 未启动）。读写都在 m.mu 下。
	reaperStop chan struct{}
	// stopHook（P2，测试注入）：stopSubproc 执行真正停进程动作前回调（nil = 无回调）。
	// 用途：验收「锁内置 draining ⇒ 出锁后才停进程」（§7.7 修补 3 的可观测面）。
	// 回调里如需读状态须自行加锁（回调发生在锁外）。
	stopHook func(sp *subproc)
	// watchdogCPUFor（批 B，测试注入）：活性看门狗的证据源（nil = 生产：读本单元 cgroup 累计 CPU 工时）。
	watchdogCPUFor      func(*subproc) func() (uint64, error)
	watchdogProgressFor func(*subproc) func() (uint64, error) // 进度证据测试缝
	// waitQ 等待队列（P7：切换期到达的请求挂起在此，出队须重校验当前卵）。
	// ⚠ 锁序：任何持 m.mu 的路径都不得调用 WaitQ* 方法（见 waitqueue.go 文件头不变式）。
	waitQ *p2Queue
	// hatcher 孵化器实现（批 2：开关 ZERG_HATCH 开时用；nil ⇒ 默认 hatch.Hatcher{}）。
	// 抽成小接口只为测试注入假孵化器（见 hatch_path.go）——生产恒 nil，不改变任何现有行为。
	hatcher hatcher
	// profileCache 卵实测档案缓存（2026-09-19 ①，见 egg_profile_cache.go）：eggID → 已校验档案。
	// 唯一写入点是 eggProfileFreshLocked（**现读盘上**后才回写）；整体刷新走 RefreshEggProfiles
	// （/infer/reload 调它）。孵化判据一律现读，**不许**拿这份缓存当放行依据。
	profileCache map[string]eggProfileCacheEntry
	// eggMaxOverride 单卵时限的**逐枚覆盖**（GAP-20260926-201 全通路）：model → 该卵的墙钟上界。
	// 来源 = `/load` 体里的 `egg_max_s`（`SetEggMaxOverride`），读点 = `InferForward` 每次调用
	// （⇒ 逐请求生效）；缺省空 ⇒ 回落 env `ZERG_EGG_MAX_S` ⇒ 再回落 0。在 m.mu 下读写。
	eggMaxOverride map[string]time.Duration
	// ── 驻留账本（缺口 `GAP-20261018-13` · 见 residency_ledger.go）───────────────────────
	//
	// ★ 为什么它必须在 `Manager` 上而不在某个请求里：本缺口的病是「证据随进程蒸发」——
	// 账本要活到**进程退出之后**（落盘），且要在**每次观测**时被巡检（不是请求触发）。
	//
	// ⚠ 锁序：`resMu` **只允许**在 m.mu 之外拿，或在其内层拿（顺序恒为 `m.mu → resMu`）——
	// `PatrolResidency` 先摘 m.mu 快照再拿 resMu；`markResidencyReleased` 由持 m.mu 的
	// `evictSubprocLocked` 调用 ⇒ 同序，不构成环。
	resMu               sync.Mutex
	residency           map[string]*ResidencyRecord
	residencyLoaded     bool      // 账本已从盘上读过（一次）
	residencyQuietUntil time.Time // 巡检节流（最短间隔见 residencyPatrolMin）
	residencyLoadWarned bool      // 读失败/坏件只记一次日志
	residencySaveWarned bool      // 写失败只记一次日志
}

// defaultReapInterval 是后台 TTL 回收循环的扫描间隔（只决定"多久查一次"，不是 TTL 本身）。
const defaultReapInterval = 30 * time.Second

// NewManager 创建后端管理器。驻留上限取自 ZERG_MAX_RESIDENT（默认单槽，Q1）；
// 空闲 TTL 取自 ZERG_MODEL_TTL_S（缺省 = DefaultIdleTTL = 0（不启用），Mr2109 2026-11-29 定；显式设秒数才启用，设 0 关闭）。TTL 启用时同时启动后台回收循环。
func NewManager(reg *registry.Registry, machine string) *Manager {
	m := &Manager{
		procs:          make(map[string]*subproc),
		loading:        make(map[string]*loadWaiter),
		registry:       reg,
		machine:        machine,
		maxResident:    resolveMaxResident(),
		idleTTL:        resolveIdleTTL(),
		eggMaxOverride: make(map[string]time.Duration),
	}
	// TTL 未启用（idleTTL<=0，例如显式设成 0）→ StartIdleReaper 直接返回，不产生后台 goroutine。
	m.StartIdleReaper(defaultReapInterval)
	// 启动 GC（§6.5「任何启动先把遗留卵清干净」）：上一轮子端留下的 zerg-* 卵单元不被 KillMode
	// 带走 ⇒ 会一直占着 GTT 且没有任何账本认领它们；启动时清掉（只清本子端名下的卵单元）。
	// 只在孵化开关开时执行（见 egg_gc.go 的两条口径：范围铁律 / 清不掉必须留痕）。
	gcLeftoverEggsAtStartup()
	return m
}

// SetEggMaxOverride 记下「这一枚卵」的单卵时限（来自 `/load` 的 `egg_max_s` · GAP-20260926-201）。
//
// d <= 0 ⇒ **清除覆盖**（回落 env 兜底）—— 与「没给」同义。逐 `InferForward` 读一次 ⇒ 逐请求生效。
func (m *Manager) SetEggMaxOverride(model string, d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.eggMaxOverride == nil {
		m.eggMaxOverride = make(map[string]time.Duration)
	}
	if d <= 0 {
		delete(m.eggMaxOverride, model)
		return
	}
	m.eggMaxOverride[model] = d
}

// eggMaxOverrideFor 读该模型的单卵时限覆盖（无 ⇒ 0）。只在 m.mu 下读；nil map 读安全。
func (m *Manager) eggMaxOverrideFor(model string) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.eggMaxOverride[model]
}

// Start 启动/复用模型对应的后端进程（多模型驻留）。
// - 模型已在驻留列表（ready）→ 直接复用（更新 lastUsed）
// - 模型正在加载（其他请求已触发）→ 等待同一加载槽（请求合并）
// - 不在驻留列表 → 加载新进程；驻留数超上限 → LRU 卸载
func (m *Manager) Start(modelName string) (map[string]interface{}, error) {
	// ★ 2026-11-23（Mr2109 定）：**机器级默认模型已删除**。
	//   原先这里有 ① defaultPinConflict（会驱逐「钉住的默认模型」就拒装）与 ② ensureDefaultPin
	//   （装载成功即上钉 + 2s 巡查续期）两件；它们让每台机器各有一个"默认模型"，
	//   与"全系统只有一个对话默认模型（core 侧 chat-default-model.json）"冲突 ⇒ 整件移除。
	//   装载一律按调用方请求来；要"钉住某模型"请走对话会话的 model 字段（人类可见、可改）。

	// ⚠ 这里**不许**持 m.mu（2026-09-15 第一枚卵真机实测缺陷 1：自锁死）：
	// 本函数第一件事就是 m.RequestModel，而它自己会 m.mu.Lock()（p2_lifecycle.go RequestModel）
	// ——sync.Mutex 不可重入 ⇒ 持锁再调它 = 当场死锁：第一次 /load 就卡死，且同一把锁被
	// /status、心跳、巡检、事件循环争用 ⇒ 整个子端僵死（真机：/load 290s 无返回，
	// goroutine dump 停在 RequestModel:279）。
	// 锁改在下面「进入正常加载路径」处取（那条路径上的每条 return 都已配对解锁）。
	if needUnload, blocked := m.RequestModel(modelName); needUnload || blocked {
		// 异模型请求与当前卵冲突（§7.7 末条）：
		//   - needUnload=true：已锁内赢权置 draining——先停掉旧卵，再走正常孵化装新模型；
		//   - blocked=true：旧卵有在飞/pin/外部——不打断在飞，请求进等待队列（挂起，Q5）。
		if needUnload {
			// 本段自己取锁/放锁（Start 未持锁，见函数头注释）：只把「找出受害者」与
			// 「从账本摘掉」放在锁内，停进程在锁外（§7.7 修补 3 的锁序不变）。
			m.mu.Lock()
			var victimName string
			var victimSP *subproc
			for name, sp := range m.procs {
				if sp.state == StateDraining {
					victimName, victimSP = name, sp
					break
				}
			}
			var victimProc *exec.Cmd
			if victimSP != nil {
				victimProc = victimSP.proc
			}
			m.mu.Unlock()
			if victimSP != nil {
				// 真机缺陷 18（2026-09-15 复现于生产事故后半段 + 沙箱）：**先判能不能孵，再收卵**。
				// 原本顺序是「先收卵 → 再在 hatchGateLocked 里判声明/档案/资源」⇒ 一个注定被 507
				// 的异模型请求会白白把正在服务的卵收走、然后自己失败 ⇒ 服务归零。
				if rej := m.hatchPrecheck(modelName); rej != nil {
					m.restoreVictimLocked(victimName)
					log.Printf("[backend] ✗ 拒孵 %s（收卵前静态预检未过：卵未收、服务不受影响）: %v",
						modelName, rej["code"])
					return rej, nil
				}
				m.stopVictimProcess(victimProc, victimSP)
				m.mu.Lock()
				if cur, ok := m.procs[victimName]; ok && cur == victimSP {
					delete(m.procs, victimName)
				}
				m.mu.Unlock()
				log.Printf("[backend] 提前收卵完成: %s（异模型请求 %s 可孵化）", victimName, modelName)
				// 真机缺陷 17 附带：收卵后**有界等内存真正归还**再进内存闸门。
				// 症状：收掉一枚卵后立刻采样还是旧的（~35 GB 尚未归还/被观测到）⇒ 闸门判「不足」
				// ⇒ 卸了却没装上：卵没了、新模型 507、服务归零。
				waitMemoryReturn(10 * time.Second)
			}
			// 落到下方正常 Start（孵化）路径
		} else {
			// blocked：等待当前卵在飞清零（低频轮询重校验——禁 sleep 定时器直接动手；
			// 这里只等「可孵化」信号，收卵由巡检/后续请求完成）。上限 = 上行超时。
			deadline := time.Now().Add(120 * time.Second)
			for time.Now().Before(deadline) {
				time.Sleep(500 * time.Millisecond)
				if needU, blk := m.RequestModel(modelName); !blk {
					if needU {
						// 赢权成功——跳出去走孵化（递归一次，收卵段同上）
						// ⚠ 此处不得 Unlock：本函数**未**持 m.mu（自锁死修法见函数头注释）。
						return m.Start(modelName)
					}
					break
				}
			}
			// 等不到就继续往下走正常 Start（内部按红线拒装/拒孵，明确报错不硬来）
		}
	}

	// ── 进入正常加载路径：**此处**才取锁（本次改动前它在函数头上，见函数头注释）──────
	// 下面到 return 之间的每条路径都已配对解锁（unknown model / 已驻留复用 / 合并等待 /
	// 出锁后 doStart）。
	m.mu.Lock()

	// 查找模型配置
	entry, ok := m.registry.Get(modelName)
	if !ok {
		m.mu.Unlock()
		return errResponse(404, "unknown model", modelName), nil
	}

	// 已驻留且可用 → 直接复用（**不加载**）。
	//
	// 真机缺陷 17（2026-09-15 切生产后抓到）：
	//   ① 判据原本只认 StateReady，**不认 idle_armed**（空窗计时中的卵是活的、仍能服务）
	//      ⇒ 空窗中的卵被点名会掉进完整加载路径 ⇒ 内存闸门必然拒（内存正被它自己占着）
	//      ⇒ 507「insufficient memory」+ 可能触发收卵；
	//   ② 原本在这里 sp.inflight++（把「加载」记成「在飞」），而唯一的 releaseInflight 在
	//      InferForward 尾部（推理完成）⇒ 计数两头错位：加载 +1、推理 −1。
	//   现在：复用**不动** inflight —— inflight 的语义只有一种=正在被服务的推理请求数，
	//   获取/释放全在 InferForward（acquire 转发前、release 响应体读完时）。
	if sp, ok := m.procs[modelName]; ok && (sp.state == StateReady || sp.state == StateIdleArmed) {
		// ★ 2026-11-09（GAP-20261109-09 同一现场，竞态窗口）：
		//   进程刚被杀、回收者还没跑完的这几毫秒里，复用分支照样把「已经死了」报成
		//   「已驻留，直接复用」⇒ egg run 假成功、引擎永不重起（实测 12:08:12 这一秒内）。
		//   ⇒ 复用前做一次**最短端口拨号**（200ms，本机）；不通就按未驻留处理，落到真加载。
		//   代价：/load 是低频动作，一次本机握手可忽略。
		// ★ 2026-11-22 真机（第三次同一族缺陷）：探活原条件 `sp.proc != nil` 只覆盖**裸起**路径；
		// **孵化路径** `sp.proc` 恒 nil（引擎是 systemd 单元里的进程）⇒ 探活被整个跳过 ⇒
		// 单元早没了也回「已驻留，直接复用」，`egg run` 假成功、引擎永不重起。
		// 实测：CLI 回 `load 已加载` 2.1s，同时 `systemctl status zerg-qwen2-5-3b` = Unit could not be found。
		// ⇒ 判据改成**只看端口**（两条路径的 port 都在 sp 上，语义一致）。
		probeAlive := (sp.proc != nil || sp.Unit != "") && sp.port > 0
		if probeAlive && !portReachable(sp.port, 200*time.Millisecond) {
			log.Printf("[backend] 复用判据未过：端口 %d 不通 ⇒ 按未驻留处理（✗ 不报已驻留）: model=%s", sp.port, modelName)
			delete(m.procs, modelName)
			sp.state = StateCrashed
		} else {
			if sp.state == StateIdleArmed {
				log.Printf("[backend] 空窗取消（同模型 /load 复用）: model=%s 回 ready", modelName)
			}
			sp.lastUsed = time.Now()
			sp.reqCount++
			sp.state = StateReady
			m.mu.Unlock()
			log.Printf("[backend] 模型 %s 已驻留，直接复用 (port=%d)", modelName, sp.port)
			return okResponse(modelName, entry.Backend, sp.port), nil
		}
	}

	// 请求合并：该模型正在加载 → 等待同一加载槽
	if w, ok := m.loading[modelName]; ok {
		m.mu.Unlock()
		log.Printf("[backend] 模型 %s 正在加载，等待共享加载槽 (请求合并)", modelName)
		<-w.done
		if w.err != nil {
			return nil, w.err
		}
		return w.result, nil
	}

	// 无驻留且无加载中 → 自己触发加载
	w := &loadWaiter{done: make(chan struct{})}
	m.loading[modelName] = w
	m.mu.Unlock()

	result, err := m.doStart(modelName, entry)

	m.mu.Lock()
	delete(m.loading, modelName)
	// ⚠ 顺序有讲究：**先写结果、再 close**。close 是等待方的 happens-before 边（<-w.done 之后才读
	// w.err/w.result）；原来的「先 close 后写」会让并发等待的请求与这两行写入竞争——真机并发
	// /load 时会读到半截结果，-race 也必报（本次并发 /load 用例抓到）。本改动不改变任何语义。
	w.result = result
	w.err = err
	close(w.done)
	m.mu.Unlock()
	return result, err
}

// StartExplicit 是「显式启动」入口（`model start` / `agent load` / 控制面 POST /load 共用
// handleLoad 这一条 HTTP 路）：成功装载后给该模型上一段**短保护 pin**（默认 60s，
// `ZERG_MODEL_START_PIN_S` 可调、=0 关闭），挡住「刚起好就被下一条异模型请求一秒内收走」。
//
// 为什么不在 Start 里直接上 pin：Start 同时被 /infer 自动装载、队列重校验复用 —— 那是「普通加载」，
// 给它上 pin 会让每次模型切换都白等一个窗口（多模型轮转直接卡死）。⇒ 显式与自动必须在入口处分家。
//
// 语义细节：
//   - 与已有 pin 取**更晚者**：默认模型的 30 分钟长 pin 不会被这段 60s 覆盖（✗ 不缩短）；
//   - 不动 lastUsed / state：空闲 TTL 卸载的判据不因上 pin 而延长 → 生效保护期
//     = max(pinUntil, lastUsed+TTL)（两者叠加，取更晚的那个）；
//   - 装载失败（err、ok=false）不设 pin。
func (m *Manager) StartExplicit(modelName string) (map[string]interface{}, error) {
	result, err := m.Start(modelName)
	if err != nil || result == nil || result["ok"] == false {
		return result, err
	}
	m.ArmStartPin(modelName)
	return result, err
}

// doStart 实际执行加载流程（调用方需已持有加载槽）。
func (m *Manager) doStart(modelName string, entry *registry.ModelEntry) (map[string]interface{}, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// ══════════════════════════════════════════════════════════════════════════
	// ★ 2026-11-29 重排（GAP-20261129-01）：判据顺序改成
	//     ① 引擎声明（cmd: 必带） → ② 卵声明格式 → ③ 占位冲突处置 → ④ 内存预检
	//   病：原顺序是「内存预检(428) → 占位冲突(451) → 引擎声明(471) → 卵声明(500)」，
	//   而这三块的注释**逐字都写着**「放在一切裁决之前」：
	//     · 428 「放在**任何**资源判据/淘汰/收卵之前」—— 它自己是资源判据，却排在最前
	//     · 451 「必须在**任何**资源判据/淘汰之前做」—— 被 428 拦住 ⇒ draining 复用永远走不到
	//     · 491 「卵声明校验排在一切算账与裁决之前」—— 被 428/451 拦住
	//   后果：卵声明写错（缺 cmd: / schema_version 不对）、或 draining 卡死该复用，
	//   用户看到的都是「内存不够」⇒ 被引到完全错误的方向。
	//   4 条测试恒红：TestEggDeclaration_FormatJudgedBeforeAccounts /
	//   TestDefect19_PlaceholderMustNotOverwriteEntry / TestNonMainline_MissingCmdRejected。
	//   ★ 内存预检的判据本身一个字没动（entry.MemGB > avail*0.9），只挪位置。
	// ══════════════════════════════════════════════════════════════════════════

	// 批 2 开关（纯环境读，无状态、无锁）：本函数里所有「孵化专属」动作都看它。
	// 开关**关** ⇒ 下面每一段孵化专属代码都跳过，doStart 的代码路径与孵化器落地前逐字一致。
	hatchMode := hatchEnabled()

	// ① P1 接线（最先做）：适配器声明「本架构必须由非主线引擎承载」⇒ 卵声明必须带 cmd:
	// （专用 fork + 包装脚本含 env 处理），缺失即拒孵（502 语义），绝不静默退回主线
	// llama-server。放在一切裁决之前：声明校验属于「孵化前校验」（设计 §6.8.4），
	// 不该被内存采样/端口等因素抢先返回别的错误码。
	// 依据：设计-子端沙箱化-20260914 §1.2 / §4.7 / 附录 C·C1（fleet.yaml 无 cmd: 时第二台
	// 设备孵 K2 会静默退回主线 llama-server ⇒ 起不来或误链且不报错）。
	adpEarly := modeladapter.Dispatch(modelName)
	if nonMainline, ok := adpEarly.(modeladapter.NonMainlineEngine); ok && nonMainline.RequiresNonMainlineEngine() && entry.Cmd == "" {
		log.Printf("[backend] ✗ 拒孵 %s：该架构必须由非主线引擎承载（专用 fork + 包装脚本），卵声明缺少 cmd: 字段", modelName)
		return errResponse(502, "engine implementation missing",
			fmt.Sprintf("model %s requires a non-mainline engine (cmd: field in the egg manifest); refusing to silently fall back to the mainline llama-server", modelName)), nil
	}

	// ② P1 接线（§6.8.4「先判格式，再算账」）：**卵声明校验排在一切算账与裁决之前** ——
	// 先判格式（认不认得这枚卵的声明），再算账（淘汰、内存预检、双闸门 GTT/内存账）。
	// 与上面「非主线引擎必须带 cmd:」同一处口径：声明类错误不该被内存采样 / 端口 / 账读不到
	// 抢先返回别的错误码（拒因必须可归因），也不该为了一枚格式就不对的卵去驱逐在孵的卵。
	//
	// 接线理由（2026-09-15 第一枚卵真机实测缺陷 8）：registry.ValidateEggDeclaration /
	// ValidateEgg 此前**在生产路径无任何调用点**（全仓只有定义）⇒ schema_version / env_req
	// 必填项校验实际不生效（env_req 缺 lib_paths（设计上是 Fatal）也照孵）。
	// 开关关时不执行：本子端不孵任何卵，卵声明的孵化语义无从生效（且离线路径承诺逐字不变）。
	if hatchMode {
		dec := registry.ValidateEggDeclaration(modelName, entry)
		if !dec.OK() {
			detail := dec.ErrorString()
			log.Printf("[backend] ✗ 拒孵 %s：卵声明校验不过（§6.8.4 先判格式、再算账）：%s", modelName, detail)
			return errResponse(502, "egg declaration rejected", detail), nil
		}
		// Warnings 照孵，但**必须报出去**（绝不静默按缺省值跑，§6.9 第 3 条）。
		if w := dec.WarningString(); w != "" {
			log.Printf("[backend] ⚠ 卵声明告警（照孵，但必须报出去）%s：%s", modelName, w)
		}
	}

	// ③ 占位冲突处置（缺陷 19）：必须在**任何资源判据/淘汰之前**做 ——
	// 否则「draining 卡死但卵还活着」这种该复用的情况会先被内存判据拒掉。
	if old, exists := m.procs[modelName]; exists {
		// ① 卡死的 draining 自愈：卵还活着（Unit 非空）⇒ **放回复用**，不打断服务。
		//    真机形态就是它：赢了权的那个请求被挡/失败，没人接手收卵 ⇒ 状态卡在 draining、
		//    /load 再点名时既不复用也不收，最后被同名孵化搞成孤儿。
		if old.state == StateDraining && old.Unit != "" {
			old.state = StateReady
			old.lastUsed = time.Now()
			old.reqCount++
			log.Printf("[backend] 卡死 draining 自愈（%s）：卵还活着 ⇒ 放回 ready 并发复用 (port=%d)（缺陷 19）",
				modelName, old.port)
			return okResponse(modelName, entry.Backend, old.port), nil
		}
		// ② 其它在途状态（loading/crashed 等）⇒ 先收干净再孵，账本里绝不出现两个同名卵。
		log.Printf("[backend] 同名占位冲突（%s，旧条目 state=%s unit=%q）⇒ 先收干净再孵（缺陷 19）",
			modelName, old.state, old.Unit)
		m.stopSubproc(old)
		delete(m.procs, modelName)
	}

	// ④ ── 加载前内存预算预判（Mr2109 定）：注册表 mem_gb 直接判断，起进程前 fail-closed ──
	// 放在**任何**淘汰/收卵之前（缺陷 19 同处）——绝不先动状态再拒。
	//   - 注册表没申报 mem_gb（拿不到预算）⇒ 跳过错判，只记一行 warn（没有预算信息不拦）；
	//   - 需要 > 可用 × 0.9 ⇒ 拒起：不启进程、不改任何状态，指明可用出路。
	// ★ 判据本身未改（GAP-20261129-01 只挪位置）：entry.MemGB > avail*0.9。
	if entry.MemGB > 0 {
		avail := monitor.DefaultSampler.MemAvailableGb()
		// ★ 2026-12-05 G1 治本：卸载/收卵刚发生的那几秒，MemAvailable 还停在旧值
		// （页缓存与匿名页回收有延迟）⇒ 断言一次就拒，真机形态是「unload 后立刻 load
		// 被 507 拒掉，模型再也起不来，主控只能退到别的机器」。这里给 3 次 × 800ms 的重估
		// 窗口；判据本身不变（entry.MemGB > avail*0.9），只是不在瞬时读数上做终审。
		// ★ 2026-12-05：阻塞式等待已撤回。原写法在**持锁**状态下 sleep（60×1s）重估内存，
		// 会把并发 /load 全部堵死（TestStart_ConcurrentLoads_NoSelfDeadlock 当场 30s 超时），
		// 真机上同样会冻结整个装载面。正确做法在调用侧（异步装载任务）重试，这里只做一次判定。
		// 真因是「unload 后账本仍报在驻留」（G3）⇒ 那条修好后，这条滞留窗口基本不再出现。

		if entry.MemGB > avail*0.9 {
			gap := entry.MemGB - avail
			var suggest string
			if victims := m.evictVictimsLocked(entry.MemGB - avail); len(victims) > 0 {
				suggest = fmt.Sprintf("可先卸 %s 腾内存（或换更大内存的机）", strings.Join(victims, "、"))
			} else {
				suggest = "无可卸载驻留，需换更大内存的机"
			}
			log.Printf("[backend] ✗ 拒起 %s：内存预算不足（%s）", modelName, suggest)
			return errResponse(507, "insufficient memory",
				fmt.Sprintf("需要 %.1f GB · 可用 %.1f GB · 缺口 %.1f GB（%s）",
					entry.MemGB, avail, gap, suggest)), nil
		}
	} else {
		log.Printf("[backend] ⚠ 未申报内存预算（entry.MemGB=0）⇒ 跳过加载前预判: model=%s", modelName)
	}

	// 静态预检（缺陷 18 的**通用**形态，2026-09-15 生产复验补）：**任何**为腾地方而收卵
	// （五档淘汰 / 类型互斥 / 内存腾退）之前，先判「这枚新卵到底能不能孵」——
	// 否则注定被拒的请求会先把正在服务的卵收掉（生产复验实测：五档淘汰收了 Qwen、GLM 随后 507）。
	if hatchMode {
		if rej := m.hatchPrecheckLocked(modelName, entry); rej != nil {
			log.Printf("[backend] ✗ 拒孵 %s（腾退前静态预检未过：未动任何驻留）: %v", modelName, rej["code"])
			return rej, nil
		}
	}

	// 驻留超限 → 五档裁决淘汰（Q1 默认单槽 / Q2 五档）
	m.evictIfNeededLocked()

	// P1：跨服务类型强制清场（llama xor ds4）——受管侧保证「同一时间只有一种服务在跑」
	// （设计 §7 S2）。异类且可动作 ⇒ 卸下；异类被红线挡住（在飞/pin/加载中）⇒ 拒装，
	// 绝不硬来。未托管的手工服务不在此列（走 baseline/借用机制，见设计 §9）。
	kind := serviceKind(entry)
	if ev, blocked := m.evictOtherKindsLocked(modelName, kind); len(ev) > 0 || len(blocked) > 0 {
		log.Printf("[backend] 服务类型互斥(%s): 卸下=%v 红线挡住=%v", kind, ev, blocked)
		if len(blocked) > 0 {
			return errResponse(507, "service-kind conflict",
				fmt.Sprintf("另一类服务(%s)仍有受保护驻留: %v；本机同一时间只允许一种推理服务在跑",
					kind, blocked)), nil
		}
	}

	// 腾退之后：有界等可用内存真正归还再进内存闸门（2026-09-15 生产复验：曾出现
	// 「五档淘汰收了 35 GB，闸门却读到 18.4 GB」⇒ 卸了却没装上）。连续两次采样不再上升即稳定。
	if hatchMode {
		waitMemoryReturn(3 * time.Second)
	}

	// 内存预算检查（T3 预检，借鉴 llama_cpp_router willModelFit）——fail-closed
	//
	// ★ 2026-10-18（蛋成默认 第 10 步）：需求值**先读实测档案**。§8.4 的口径逐字是「闸门与预算
	//   一律读实测档案的数字；卵声明里的估值（entry.MemGB）只作填不出档案时的提醒」。此前这里
	//   只读 entry.MemGB ⇒ 名册的 gate-val 故意报大（edge-node Qwen3.8-Flash-Next 写 105 GB ⇒
	//   need = 105×1.1 = 115.5 GB），而该机 MemAvailable 只有 115.3 GB ⇒ 实测峰值 77.325 GB
	//   （含 GTT）的卵在**双闸门本来能过**的情况下被这道预检挡死（逐字 507
	//   「available: 115.3 GB, required: 115.5 GB」· edge-node 现读 2026-10-18）。
	// 两支都 fail-closed：档案读得出（且 PeakMemGb>0）就用实测值；读不出才退回声明值。
	memRequired, memNeedSrc := entry.MemGB, "声明 mem_gb"
	if prof, perr := monitor.LoadEggProfile(monitor.EggProfilePath(strings.TrimSpace(entry.EggName()))); perr == nil && prof.PeakMemGb > 0 {
		memRequired, memNeedSrc = prof.PeakMemGb, "实测档案 peak_mem_gb"
	}
	if memRequired > 0 {
		avail := monitor.DefaultSampler.MemAvailableGb()
		ok, have, need := m.ensureMemoryForLocked(memRequired, avail)
		if !ok {
			// 腾不出缺口 → 拒装（507 语义不变）：不许赌"应该能跑"。
			return m.rejectInsufficientMemory(have, need), nil
		}
		log.Printf("[backend] 内存预算检查通过: avail=%.1fGB, required=%.1fGB（需求源=%s）", have, need, memNeedSrc)
	}

	// ── 批 2：开关开 ⇒ 先判实测档案、再过双闸门（§8.4 / §6.8.4「先判格式，再算账」）─────────
	// 声明校验（格式侧）已在函数开头接好；此处是**算账侧**（实测档案 + 两账）。
	// 开关**关** ⇒ 这一段整体不执行（hatchMode=false），doStart 的代码路径与孵化器落地前逐字一致。
	// 拒孵一律在**建 subproc / 分配端口之前**返回：不起任何单元、不登记任何驻留（账本干净）。
	var hatchProfile monitor.EggProfile
	// 甲（Mr2109 2026-09-16 拍）：**实测档案闸门不分路径** —— 裸 exec 也必须过。
	// 缺口现场（探针 + 日志双证）：此前闸门被包在 `if hatchMode` 内 ⇒ 未开 ZERG_HATCH 的机器
	// （本机 node-local）会在没有实测档案的情况下把引擎拉起来（挪走档案后 /load 仍 200，且日志无闸门记录）。
	if _, reject := m.profileGateLocked(modelName, entry); reject != nil {
		return reject, nil
	}
	if hatchMode {
		prof, reject := m.hatchGateLocked(modelName, entry)
		if reject != nil {
			return reject, nil
		}
		hatchProfile = prof
	}

	// 缺陷 19（2026-09-15 沙箱复现）：同名占位**不得覆盖**在途条目。
	//
	// 真机形态：卵卡在 draining（上一个异模型请求赢了权、收卵动作却没执行）⇒ 同名 /load
	// 走到这里把 m.procs[model] 覆盖成新条目（Unit 空）⇒ **真卵的 Unit/账本被顶掉** ⇒
	// 之后任何路径都无法再停掉那个真单元 ⇒ 成孤儿（占显存、/eggs 失真、同名孵化永久失败：
	// systemd-run 报 "Unit ... was already loaded"）。
	// 处置：先把它**停干净**（collectUnit 幂等）再登记新条目 —— 账本里绝不出现两个同名卵。
	// 设置 loading 状态
	sp := &subproc{
		model:    modelName,
		entry:    entry,
		state:    StateLoading,
		lastUsed: time.Now(),
	}
	m.procs[modelName] = sp

	// 动态端口分配
	port := m.findFreePort()
	if port == 0 {
		sp.state = StateCrashed
		return errResponse(500, "no free port", ""), nil
	}
	sp.port = port

	// 批 2：开关开 ⇒ 走孵化器（起单元 + 既有就绪判据 + 封闭性核验）；开关关 ⇒ 走下方既有裸 exec
	// 路径（一行不变）。两者共用同一份参数构造（buildEngineArgv）。
	if hatchMode {
		return m.hatchStartLocked(modelName, entry, sp, port, hatchProfile)
	}

	// 构建启动命令（模型适配层：按模型名选适配器，管理启动参数/工具风格/重提示）
	// （P1 的「非主线引擎必须带 cmd:」守卫在 doStart 最前面，见函数开头。
	//  批 1：构造整段抽成 buildEngineArgv —— 孵化路径（hatch_spec.go）要用**同一份**参数，
	//  两处各写一遍必然漂移；此处逐字保持原逻辑，行为不变。）
	// ★ 2026-10-30「只认 egg」· 装配③-c：声明了蛋的模型 ⇒ **展开 + 选主权重**，✗ 不走裸权重。
	//   选权重规则是确定性的（见 pickMainWeight）：排除 mmproj/mtp ⇒ 分片取首个 ⇒ 唯一取之 ⇒ 否则拒。
	//   ✗ 不许"挑最大的 gguf"这种猜法；✗ 不许静默回落到 entry.File。
	// ★ 2026-11-05（名字必须决定权重）：整段解析收进 resolveStartWeight —— 启动前**唯一**的
	//   「模型名 → 蛋 → 主权重」解析点；解析不出 / 不唯一 / 读不到 ⇒ 具名拒起（不 spawn、不写 ready）。
	weightPath, eggDirNow, wcode, werr := resolveStartWeight(modelName, entry)
	if werr != nil {
		log.Printf("[backend] ✗ 拒起 %s：%v", modelName, werr)
		return errResponse(500, wcode, werr.Error()), nil
	}
	entryCopy := *entry
	entryCopy.File = weightPath
	entry = &entryCopy
	// `cmd-only` 档必须写 cmd（没有 cmd 就没有引擎可起）—— fail-closed，✗ 不猜。
	if entry.Backend == "cmd-only" && strings.TrimSpace(string(entry.Cmd)) == "" {
		return errResponse(500, "cmd_only_without_cmd",
			fmt.Sprintf("模型 %s 声明 backend=cmd-only 却没写 cmd —— 拒起（没有命令就没有引擎）", modelName)), nil
	}
	cmdPath, execArgs := buildEngineArgv(modelName, entry, port, eggDirNow)
	// ★ 2026-10-31：引擎驱动层解析失败时会返回空入口 —— 这里必须明确报错，
	//   而不是让 exec.Command("") 去撞一个 "exec: no command"（那条错误完全不指向真因）。
	if strings.TrimSpace(cmdPath) == "" {
		return errResponse(500, "engine_argv_empty",
			fmt.Sprintf("模型 %s 的引擎声明解析不出可执行入口 —— 拒起（看主控日志的 [backend] 引擎 argv 解析失败行）", modelName)), nil
	}
	// GAP-20260926-01：把这一份真 argv 记到卵上 ⇒ 观测面 /eggs 的 argv 由此机读（不再靠扒 stderr.log）。
	sp.engineArgv = engineArgvOf(cmdPath, execArgs)

	cmd := exec.Command(cmdPath, execArgs...)
	sp.proc = cmd
	log.Printf("[backend] spawn 命令: %s %v", cmdPath, execArgs)

	stderrPipe, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		sp.state = StateCrashed
		return errResponse(500, "failed to start backend", err.Error()), nil
	}
	if stderrPipe != nil {
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := stderrPipe.Read(buf)
				if n > 0 {
					log.Printf("[backend] 后端stderr: %s", string(buf[:n]))
				}
				if err != nil {
					break
				}
			}
		}()
	}

	pid := cmd.Process.Pid
	log.Printf("[backend] 启动 %s: pid=%d, port=%d, model=%s", entry.Backend, pid, port, modelName)

	// ★ 2026-11-09（GAP-20261109-07）：spawn 之后**必须有人 Wait()**。
	//   没人回收 ⇒ 引擎一死就成僵尸，而僵尸的 kill(pid,0) 仍然成功 ⇒ pidAlive 判「活着」
	//   ⇒ /load 的复用分支永远命中（「已驻留，直接复用」）⇒ egg run 不重起、对话 503。
	//   这里起**唯一一个**回收者，独占 cmd.Wait()；stopSubproc 改等这条通道（✗ 不再二次 Wait）。
	sp.exited = make(chan error, 1)
	go func() {
		werr := cmd.Wait()
		select {
		case sp.exited <- werr:
		default:
		}
		m.onEngineExit(modelName, sp, pid, werr)
	}()

	// 等待健康检查通过
	if err := m.waitForReady(sp); err != nil {
		log.Printf("[backend] 健康检查失败: %v", err)
		m.stopSubproc(sp)
		sp.state = StateCrashed
		return errResponse(500, "health check failed", err.Error()), nil
	}

	// ★ 2026-11-05（名字必须决定权重 · fail-closed）：健康检查只能证明「端口活」，
	//   证明不了「端口上是本端这一枚、加载的是本次名字解析出的那份权重」。
	//   ⇒ 起后回读真进程 argv 与监听该端口的 pid 做身份对账；不符即停进程、**不写 ready**。
	if verr := verifyWeightIdentity(modelName, strings.TrimSpace(entry.Egg), weightPath, eggDirNow, pid, port); verr != nil {
		log.Printf("[backend] ✗ 权重身份对账未通过: %v", verr)
		m.stopSubproc(sp)
		sp.state = StateCrashed
		delete(m.procs, modelName)
		return errResponse(502, "weight identity mismatch", verr.Error()), nil
	}
	log.Printf("[backend] ✓ 权重身份对账通过: model=%s pid=%d port=%d weight=%s", modelName, pid, port, weightPath)

	// M3：**功能预检** —— "加载成功 ≠ 可用"（今天 502 的直接成因）。
	// 引擎自己还有守卫：`rocm prefill failed` 正是在"装好了"之后才发生。
	// 判据必须是一次**真实生成**（max_tokens=1）：只看 /health 只能证明端口活。
	if probeErr := probeReadyFor(entry, modelName, port, eggDirNow); probeErr != nil {
		log.Printf("[backend] 功能预检未通过: model=%s port=%d: %v", modelName, port, probeErr)
		// ★ G12（§38.8）：资源不足类失败 ⇒ **降一档重起一次**（M3 ②，此前只留了纯函数没有钩子）。
		if isResourceShortage(probeErr) && m.retryDowngraded(sp, modelName, entry, port, eggDirNow, cmdPath, execArgs) {
			log.Printf("[backend] ✓ 降档重试后可用: model=%s port=%d", modelName, port)
			sp.failCnt = 0
			sp.state = StateReady
			return okResponse(modelName, entry.Backend, port), nil
		}
		// 设计 §11 M3 ③：明确报错 + **归还**（停掉本端起的进程），绝不对外声称已就绪。
		m.stopSubproc(sp)
		sp.state = StateCrashed
		delete(m.procs, modelName)
		return errResponse(502, "model unusable after load (functional probe failed)", probeErr.Error()), nil
	}
	log.Printf("[backend] 功能预检通过: model=%s port=%d", modelName, port)

	// 就绪
	sp.failCnt = 0
	sp.state = StateReady
	log.Printf("[backend] 后端就绪: port=%d, model=%s", port, modelName)
	return okResponse(modelName, entry.Backend, port), nil
}

// Stop 停止所有后端进程。
func (m *Manager) Stop() map[string]interface{} {
	m.mu.Lock()
	defer m.mu.Unlock()

	for name, sp := range m.procs {
		log.Printf("[backend] 停止进程: model=%s", name)
		// ★ 缺口 GAP-20261019-01：全卸（agent 退出）以前只 stop+delete —— 驻留账本里那条
		//   还挂着 loaded ⇒ 下一次巡检把它误判成 vanished「进程静默消失」。
		//   走唯一的收口 evictSubprocLocked：停进程 + 摘账 + **记 released（why 带 requester）**。
		//   ★ 这里**不**跳 pin：Stop() 是 agent 退出的最后一手（不放手会漏引擎占卡）。
		//   运维面「/unload 不带 models」走的是 Manager.Unload（那条路会跳 pin）。
		m.evictSubprocLocked(name, sp, "全卸（Stop() · requester=agentd 退出）")
	}
	return okResponse("", "", 0)
}

// State 返回主状态（有 ready 进程即 ready；loading 次之；idle_armed 再次；否则 idle）。
//
// ★ GAP-20261127-06（P0）：idle_armed（空窗计时中）**也是活的、能服务**，必须显式上报。
// 历史：2026-09-15 修过 IsHealthy()（见该函数注释「漏掉它会出现卵在空窗里 ⇒ health=false」），
// 但同一个口径没同步到 State()，它继续把 idle_armed 塌成 idle，导致：
//   - 心跳 backend_state 恒为 "idle"，主控面板看不出「引擎在卡上待命」
//   - 与 IsHealthy()（把 idle_armed 算健康）口径相反，同一台机器"健康但不 ready"
//   - 三台机器静置一个空窗周期后全部从 ready 掉成 idle（生产实测）
//
// 修法：显式返回 StateIdleArmed，不改变既有优先级（ready 立即返回，最高）。
func (m *Manager) State() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 优先级数值：ready(3) > loading(2) > idle_armed(1) > 其余(0→落 idle)。
	// 必须用数值比较而不是「只在 best==idle 时才更新」——后者在 map 随机遍历下
	// 会让先遇到的 idle_armed 挡住后来的 loading（单测 TestStateSemantics_LoadingBeatsIdleArmed 抓到的）。
	rank := func(s string) int {
		switch s {
		case StateReady:
			return 3
		case StateLoading:
			return 2
		case StateIdleArmed:
			return 1
		default: // idle / crashed / draining / sleeping：都不提升主状态投影
			return 0
		}
	}
	best := StateIdle
	bestRank := 0
	for _, sp := range m.procs {
		r := rank(sp.state)
		if r > bestRank {
			bestRank = r
			best = sp.state
		}
	}
	return best
}

// CurrentModel 返回当前加载的模型名（驻留列表中最新的）。
//
// ★ 2026-11-29（GAP-20261127-06 的残留）：原来只认 `StateReady`，而同一个文件上面
// `State()`（758 行）在 11-27 就修成「idle_armed 也是活的、能服务」了 —— **同一个口径漏了这里**。
// 现象：Mr2109 上 llama-server 在跑、吃 28 GB、agentd 自己起的，状态 idle_armed ⇒
// 本函数返回空串 ⇒ 心跳 model 为空 ⇒ UI 上那台机显示「模型: （空）」，看着像空机。
// 口径照 `resume_snapshot.go:25`：ready / idle_armed / sleeping 且 port>0 —— 都算在跑。
func (m *Manager) CurrentModel() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var newest string
	var newestTime time.Time
	for _, sp := range m.procs {
		if sp.state == StateReady || sp.state == StateIdleArmed || sp.state == StateSleeping {
			if newest == "" || sp.lastUsed.After(newestTime) {
				newest = sp.model
				newestTime = sp.lastUsed
			}
		}
	}
	return newest
}

// CurrentBackend 返回主后端的类型。
func (m *Manager) CurrentBackend() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sp := range m.procs {
		// 口径同 CurrentModel()/CurrentPort()（GAP-20261202-01 残留）：ready / idle_armed /
		// sleeping 且 entry 在 —— 都算在跑；只认 StateReady 会让空窗期引擎漏报后端名。
		if (sp.state == StateReady || sp.state == StateIdleArmed || sp.state == StateSleeping) && sp.entry != nil {
			if sp.entry.Backend != "" {
				return sp.entry.Backend
			}
			// 退路：名册无显式 `backend:` 时，从 engine_impl 取后端类型段
			// （如 "homebrew/llama-server" → "llama-server"）—— 与 HeartbeatRequest
			// 的「后端名称（如 llama-server）」契约对齐。两者皆空 ⇒ 如实缺席。
			if sp.entry.EngineImpl != "" {
				if i := strings.LastIndex(sp.entry.EngineImpl, "/"); i >= 0 {
					return sp.entry.EngineImpl[i+1:]
				}
				return sp.entry.EngineImpl
			}
		}
	}
	return ""
}

// CurrentPort 返回主后端的端口。
func (m *Manager) CurrentPort() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, sp := range m.procs {
		// 口径照 resume_snapshot.go:25 / CurrentModel()（GAP-20261202-01 残留）：
		// ready / idle_armed / sleeping 且 port>0 —— 都算在跑。只认 StateReady 会让
		// 空窗期的引擎漏报端口（/status port 变 None，与 GAP-20261127-06 同类口径漏）。
		if (sp.state == StateReady || sp.state == StateIdleArmed || sp.state == StateSleeping) && sp.port > 0 {
			return sp.port
		}
	}
	return 0
}

// IsHealthy 检查后端是否健康（任一驻留模型健康即可）。
func (m *Manager) IsHealthy() bool {
	m.mu.Lock()
	var candidates []*subproc
	total := 0
	for _, sp := range m.procs {
		total++
		// idle_armed（空窗计时中）**也是活的、能服务** —— 只是"暂时没人用"（§7.1 补记）。
		// 漏掉它会出现「卵好好地在空窗里 ⇒ health=false」（2026-09-15 生产实测抓到）：
		// 主控看板在每次空窗窗口内把该机记成不健康 ⇒ 又回到"空着/闲着=不健康"的失真。
		if (sp.state == StateReady || sp.state == StateIdleArmed) && sp.port > 0 {
			candidates = append(candidates, sp)
		}
	}
	m.mu.Unlock()

	// 口径修正（Mr2109 2026-09-15 拍板「空着也算健康」）：
	//   - 无驻留（空着）= 正常态：能孵/能加载就是可用（§1.1「卵默认空着」）⇒ healthy。
	//   - 有驻留：任何一枚 ready 且自检通过即 healthy。
	//   - 有驻留但**全部** crashed / 自检不过 ⇒ unhealthy（真信号保留）。
	// 旧口径是「至少一个 ready 驻留且 /health 通过」⇒ 空着恒 false ⇒ 主控 healthy_count 恒 0，
	// 而 master_scheduler 的「等待任务重派」双条件里含机器 healthy ⇒ 空着的机器永远接不到重派。
	if total == 0 {
		return true
	}
	for _, sp := range candidates {
		if m.healthCheck(sp) {
			return true
		}
	}
	return false
}

// IsModelHealthy 检查指定模型是否健康。
func (m *Manager) IsModelHealthy(model string) bool {
	m.mu.Lock()
	sp, ok := m.procs[model]
	m.mu.Unlock()
	if !ok || sp.state != StateReady {
		return false
	}
	return m.healthCheck(sp)
}

// InferForward 转发推理请求到指定模型的后端。
// 若后端处于 crashed 状态，自动重置熔断，由上层 Load 流程重新启动。
// v2.5.6 治本（2026-08-28——node-a 幽灵请求）: ctx 参数——客户端断开时取消后端请求——释放单槽
func (m *Manager) InferForward(ctx context.Context, model string, path string, body []byte) (*http.Response, error) {
	m.mu.Lock()
	sp, ok := m.procs[model]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("模型 %s 未驻留", model)
	}
	// ★ 重连封顶用尽的卵：**放弃**（✗ 不自动重置熔断、✗ 不重连）—— J5「有界」那一牙的落地。
	if sp.abandoned {
		m.mu.Unlock()
		return nil, fmt.Errorf("后端已放弃（重连封顶 max_stale_kills 用尽 · stale_kills=%d）⇒ 不再重连", sp.staleKills)
	}
	if sp.state == StateCrashed {
		log.Printf("[backend] 检测到 crashed，自动重置熔断，准备重启后端")
		sp.failCnt = 0
		sp.state = StateLoading
	}
	// idle_armed（空窗计时中）也是活的、能服务——只是"没人用"而已（§7.1 补记）。
	if (sp.state != StateReady && sp.state != StateIdleArmed) || sp.port == 0 {
		state := sp.state
		m.mu.Unlock()
		return nil, fmt.Errorf("后端未就绪 (state=%s)", state)
	}
	port := sp.port
	m.mu.Unlock()

	// ── 在飞记账（真机缺陷 17 核心修复，2026-09-15）─────────────────────────
	// 语义（唯一一种）：inflight = 「正在被服务的推理请求数」。
	//   acquire：转发**之前**；release：响应体**读完并 Close** 时（转发返回 ≠ 推理完成，
	//   流式尤其如此——所以把 release 挂在 body.Close 上）。
	// 为什么必须补：本函数原来只在尾部 releaseInflight（−1），而 acquire 侧**零调用点**
	//   ⇒ 生成进行中 inflight==0 ⇒ RequestModel 的「异模型请求：有在飞就先等生成跑完」
	//   判据永不成立 ⇒ 异模型 /load 会当场收卵，把正在出字的请求砍断（客户端 500 EOF）。
	if !m.acquireInflight(model) {
		return nil, fmt.Errorf("后端不可服务 (state=%s)", sp.state)
	}
	// relOnce：释放恰好一次（defer 兜底 + body.Close 两条路都走这个幂等闭包）。
	// 请求 ctx 的取消：**由 body 的 Close（成功路径）或未交出去时的 defer（失败路径）调**——
	// 故意不在函数返回时无条件取消：转发返回只是"头回来了"，body 还没读（流式边读边写），
	// 一取消 body 当场死（2026-09-15 单测抓到，会在生产直接坏掉流式）。兜 nil 在此一并做。
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancelReq := context.WithCancel(ctx)

	var relOnce sync.Once
	release := func() { relOnce.Do(func() { m.releaseInflight(model) }) }
	handedOff := false
	defer func() {
		if !handedOff {
			cancelReq() // 没交出去：掐掉后台请求（判死路径已自行 cancel，幂等无害）
			release()   // 并释放计数，绝不留悬挂
		}
	}()

	// 请求前健康检查
	if !m.healthCheck(sp) {
		m.mu.Lock()
		sp.failCnt++
		if sp.failCnt >= 3 {
			log.Printf("[backend] 熔断触发 (连续失败 %d 次)", sp.failCnt)
			m.stopSubproc(sp)
			sp.state = StateCrashed
			m.mu.Unlock()
			return nil, fmt.Errorf("后端已熔断 (连续失败 %d 次)", sp.failCnt)
		}
		log.Printf("[backend] 健康检查失败 (%d/3)，重试中...", sp.failCnt)
		m.mu.Unlock()
		time.Sleep(500 * time.Millisecond)
		if !m.healthCheck(sp) {
			return nil, fmt.Errorf("健康检查重试仍失败")
		}
		m.mu.Lock()
		sp.failCnt = 0
		m.mu.Unlock()
	}

	// ★ 2026-10-31：引擎**自报的服务名**可能与名册名不同（flint-int4-egg → flint）。
	//   转发前把 body 里的 model 字段换成引擎认的那个名字 —— 不换，引擎回 400
	//   「The served model is flint」，对话在蛋模型上根本跑不起来（今天实测卡在这里）。
	//   只在真不同时改；body 解析不了就原样发（✗ 不吞请求、不另造一份）。
	if served := servedModelOf(sp.entry, model); served != "" && served != model {
		var m map[string]any
		if json.Unmarshal(body, &m) == nil {
			if cur, _ := m["model"].(string); cur != served {
				m["model"] = served
				if nb, merr := json.Marshal(m); merr == nil {
					body = nb
				}
			}
		}
	}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", port, path)
	// v2.5.6 治本: 用客户端 context 构造请求——断开自动取消（不再等 llama-server 生成完——释放单槽）
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(string(body)))
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	// 首字节超时**按请求形态**选（2026-09-15 生产复验修）：
	//   · 流式：llama-server 立刻回响应头 ⇒ 90s 无头 = 真卡死（看门狗语义保留，失败即释放槽位）；
	//   · 非流式：llama-server 要**等整个生成完**才回响应头 ⇒ 90s 会误杀所有长生成
	//     （生产实测：1500 token ≈ 130s > 90s ⇒ 请求被掐成「timeout awaiting response headers」）。
	//     故非流式放宽到 15 分钟，并让 client 总超时随之放宽到 20 分钟。
	streaming := bodyStreams(body)
	firstByteTO := 90 * time.Second
	clientTimeout := 5 * time.Minute
	if !streaming {
		firstByteTO = 15 * time.Minute
		clientTimeout = 20 * time.Minute
	}
	// 活性看门狗（批 B 接线）：开着时**不设固定首字节超时**，由证据判活
	// （长 prefill / 非流式长文不再被误杀）；关闭或降级时按旧口径兜底。
	wdCfg := watchdogConfigFromEnv(watchdogEnv)
	// 单卵时限全通路（GAP-20260926-201）：CLI `--timeout` ⇒ /load 体 `egg_max_s` ⇒ 主控透传
	// ⇒ 本处**逐请求**覆盖 env 兜底。优先级：逐枚覆盖 > env `ZERG_EGG_MAX_S` > 现默认 0。
	wdCfg = resolveEggMax(wdCfg, m.eggMaxOverrideFor(model))
	headerTO := firstByteTO
	if wdCfg.Enabled {
		headerTO = 0
		// T13（Mr2109 2026-09-15 晚拍板：**尽量不用时间限制**）：看门狗开着时连**总超时也撤掉**。
		// 依据：A8 实测——30 万 token 的预填充跑了 5 分多，正好被子端「流式 5 分钟总超时」掐断，
		// 客户端只拿到 200 + 9 条 SSE 保活注释（既非答案也非报错）。
		// 撤掉后请求生命周期的两端 = 「客户端断连」（ctx 取消，既有机制）+「看门狗判死」（证据制）。
		// 关着看门狗 ⇒ 保留旧口径（一键回退 = 精确回到旧世界）。
		clientTimeout = 0
	}
	client := &http.Client{
		Timeout: clientTimeout,
		// 治本（2026-08-12）：禁 keep-alive——llama-server 连接空闲被关，
		// agent 复用断连接 → 长响应读断（IncompleteRead——网关 EOF 根因链）
		Transport: &http.Transport{
			DisableKeepAlives: true,
			// v2.5.4.9 首 token 超时（llama-server 卡死检测——active 释放）
			// 知识库经验: 大请求(含tools)→example-35b-v2 38-60s 推理(正常)——60s 误杀——调 90s
			// 真卡死: 无响应头到点 → 返回错误 → active 释放 → 主控 failover
			ResponseHeaderTimeout: headerTO,
		},
	}
	req = req.WithContext(reqCtx)

	cpuFn := m.eggCPUUsecFunc(sp)
	if m.watchdogCPUFor != nil {
		cpuFn = m.watchdogCPUFor(sp) // 单测注入（与 stopHook 同一风格）
	}
	// ★ progress 源（真实 chunk 计数 · 引擎侧已处理 token 计数差分）：与阶段二**同一个**证据源。
	// `GAP-20261014-61`：判卡只看 progress ⇒ 阶段一也必须拿到它，否则"算得慢"与"真卡死"分不开。
	progFn := m.eggProgressFunc(sp)
	if m.watchdogProgressFor != nil {
		progFn = m.watchdogProgressFor(sp)
	}
	wd := newRealWatchdog(wdCfg, cpuFn, nil, progFn)
	done := make(chan struct{})
	var resp *http.Response
	var derr error
	go func() {
		defer close(done)
		resp, derr = client.Do(req)
	}()

	verdict, reason := wd.Wait(done)
	// 观测面：无论什么判词都留痕（含 ok/degraded），供 /eggs 与复盘读
	m.setEggWatchdog(sp, wd.Observation())
	switch verdict {
	case WatchdogStuckCPUStalled, WatchdogStuckNoProgress:
		// ★ 判卡后的**两级**落地（J5）：先请求优雅退 ⇒ grace 到期仍无进展才**硬断**。
		// ★ 有界：每次判卡计一次重连，封顶 `max_stale_kills`（超了 abandoned，✗ 不无上限重置）。
		n, over := m.recordStaleKill(sp, wdCfg.MaxStaleKills)
		if over {
			cancelReq()
			<-done
			obs := wd.Observation()
			obs.Action = WatchdogAbandoned
			obs.StaleKills = n
			m.setEggWatchdog(sp, obs)
			return nil, &BackendBusyError{Verdict: WatchdogAbandoned,
				Reason: reason + "；重连封顶用尽（max_stale_kills）⇒ 放弃，不再重置/重连", Obs: obs}
		}
		wd.SetStaleKills(n)
		stage, sreason := wd.EscalateStall(StallPlan{
			Graceful: cancelReq,                        // 第一级：请求优雅退（让引擎自己收尾）
			Hard:     func() { m.hardStopStalled(sp) }, // 第二级：硬断（SIGKILL 语义）
			Grace:    wdCfg.Grace,
			Exited:   done,
		})
		<-done
		obs := wd.Observation()
		obs.Action = stage
		m.setEggWatchdog(sp, obs)
		m.noteWatchdogStuck(sp, verdict, reason+"；两级动作="+string(stage)+"："+sreason)
		return nil, &BackendBusyError{Verdict: verdict, Reason: reason, Obs: obs}
	case WatchdogDegraded:
		// 读不到证据 ⇒ 回落固定超时（与旧口径一致；绝不因缺读数误杀）
		select {
		case <-done:
		case <-time.After(firstByteTO):
			cancelReq()
			<-done
			return nil, fmt.Errorf("转发到后端失败: %w",
				fmt.Errorf("timeout awaiting response headers（看门狗降级⇒固定超时 %s）", firstByteTO))
		}
	}

	err = derr
	if err != nil {
		if !m.healthCheck(sp) {
			m.mu.Lock()
			sp.failCnt++
			if sp.failCnt >= 3 {
				m.stopSubproc(sp)
				sp.state = StateCrashed
			}
			m.mu.Unlock()
		}
		return nil, fmt.Errorf("转发到后端失败: %w", err)
	}

	// 请求成功，更新 lastUsed + 重置失败计数
	m.mu.Lock()
	sp.failCnt = 0
	sp.lastUsed = time.Now()
	sp.reqCount++
	m.mu.Unlock()
	// 在飞 −1 不在这里：交给响应体 Close（见函数头注释）——转发返回只是"头回来了"，
	// 客户端把 body 读干净才算本次推理结束；归零时 releaseInflight 转「空窗计时中」。
	// Close 时**先取消请求 ctx**（释放 transport），再释放在飞计数。
	inner := &releaseOnCloseBody{ReadCloser: resp.Body, release: func() { cancelReq(); release() }}
	resp.Body = inner
	// T14 阶段二：**头到了 ≠ 出字了** —— 看门狗不在"头到了"退场，挂到响应体上继续守到"有推进"。
	// （A8 根因：流式下引擎立刻回头 + 预填充期只发保活注释 ⇒ 原先只剩固定总超时那一堵墙。）
	if wdCfg.Enabled {
		prog := m.eggProgressFunc(sp)
		if m.watchdogProgressFor != nil {
			prog = m.watchdogProgressFor(sp)
		}
		resp.Body = newProgressGuard(inner, wdCfg, prog, cpuFn, func(v WatchdogVerdict, reason string) {
			// ★ 两级（J5）：第一阶段判卡 ⇒ **请求优雅退**（掐请求，让引擎自己收尾）；
			// grace 到期仍无进展 ⇒ 第二阶段 ⇒ **硬断**（SIGKILL 语义）。
			if v == WatchdogStalledHard {
				m.hardStopStalled(sp)
			} else {
				cancelReq() // 掐掉请求：正文流随即中断（头已发出⇒改不了状态码，但判词会落日志+观测面）
				m.recordStaleKill(sp, wdCfg.MaxStaleKills)
			}
			m.noteWatchdogStuck(sp, v, reason)
			m.setEggWatchdog(sp, WatchdogObservation{Verdict: v, Reason: reason})
		})
	}
	handedOff = true
	return resp, nil
}

// hatchPrecheck 孵前静态预检（**只读**：不淘汰、不收卵、不改任何状态）。
//
// 真机缺陷 18（2026-09-15，生产事故后半段与沙箱各复现一次）：`Start` 原本先把当前卵收掉，
// 之后才在 hatchGateLocked 里判「新模型有没有档案 / 资源够不够」⇒ 一个注定被 507 的请求
// 会白白把正在服务的卵收走、然后自己失败 ⇒ 净结果服务归零。
// 现在：动手收卵**之前**先跑同一套静态判据（声明 → 档案 → 资源 dry-run），不过就原样退回。
//
// 资源 dry-run 口径：把「将被收掉的那枚卵」的占用**算作可用**（模拟收掉之后），
// 这样正常的「换卵」流程不受影响；只有「收了也不够 / 不合规」才会在这里被挡下。
func (m *Manager) hatchPrecheck(modelName string) map[string]interface{} {
	if !hatchEnabled() {
		return nil // 未开孵化：这条静态判据不适用（行为与开关关时逐字一致）
	}
	// 调用方（Start 的「动手收卵之前」）**不持锁** ⇒ 这里取锁并转持锁版。
	// ⚠ 反向注意：doStart 已持锁 ⇒ 那里必须直接调 hatchPrecheckLocked，否则自锁死。
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.registry == nil {
		return nil
	}
	entry, ok := m.registry.Get(modelName)
	if !ok {
		return errResponse(404, "unknown model", modelName)
	}
	return m.hatchPrecheckLocked(modelName, entry)
}

// hatchPrecheckLocked 同上，但**调用方必须已持锁**（doStart 里腾退之前调用）。
func (m *Manager) hatchPrecheckLocked(modelName string, entry *registry.ModelEntry) map[string]interface{} {
	if !hatchEnabled() || entry == nil {
		return nil
	}
	// ★ 2026-11-22：v3 直挂蛋先过**宿主预检**（内核/fsoffset、GTT 旋钮、kfd 拓扑）。
	// 目的：把「装不上/挂了也跑不动」变成**孵之前**的可读拒绝，而不是起引擎后崩。
	if strings.EqualFold(strings.TrimSpace(eggCustomString(entry, "egg_mode")), "mount") {
		if iss := checkHostReqs(true); len(iss) > 0 {
			log.Printf("[backend] ✗ 宿主预检不通过（拒孵 %s）：%s", modelName, HostReqSummary(iss))
			return errResponse(507, "host requirement unmet", HostReqSummary(iss))
		}
		log.Printf("[backend] ✓ 宿主预检通过: %s", modelName)
	}
	if dec := registry.ValidateEggDeclaration(modelName, entry); !dec.OK() {
		return errResponse(502, "egg declaration rejected", dec.ErrorString())
	}
	profilePath := monitor.EggProfilePath(strings.TrimSpace(entry.EggName()))
	if profilePath == "" {
		return errResponse(507, "no measured profile", "卵名拿不到，实测档案路径算不出来")
	}
	// ①（2026-09-19）：同 profileGateLocked —— **现读**盘上档案（静态预检也不许拿缓存里的旧副本
	// 判"能不能孵"；重标定后第一次 /load 就该按新值判）。
	prof, err := m.eggProfileFreshLocked(strings.TrimSpace(entry.EggName()))
	if err != nil {
		return errResponse(507, "no measured profile",
			fmt.Sprintf("无有效实测档案，拒孵（标定铁律 §8.4：闸门与预算只读实测档案，卵声明里的估值不参与）（档案=%s：%v）", profilePath, err))
	}
	gttAvail, memAvail, acctErr := hatchGateRead()
	if acctErr != nil {
		return errResponse(507, "hatch gate unreadable",
			fmt.Sprintf("闸门两账读不到，拒孵（fail-closed：算不出就不装）：%v", acctErr))
	}
	// dry-run 口径（2026-09-15 生产复验修正）：把**所有别的驻留**都算作已释放。
	// 理由：单槽机器上换卵必然释放旧卵；预检问的是「**空机也装不下吗**」，
	// 不是「此刻腾不出吗」——后者由收卵之后的真闸门去判（那里有 waitMemoryReturn 兜采样延迟）。
	// （本函数要求调用方已持锁 ⇒ 下面直接读 m.procs。）
	for name, sp := range m.procs {
		if name == modelName || sp.entry == nil {
			continue
		}
		if vp, verr := monitor.LoadEggProfile(monitor.EggProfilePath(strings.TrimSpace(sp.entry.EggName()))); verr == nil {
			gttAvail += vp.PeakGttGb
			memAvail += vp.PeakMemGb
		} else if sp.entry.MemGB > 0 {
			gttAvail += sp.entry.MemGB
			memAvail += sp.entry.MemGB
		}
	}
	if res := monitor.CanHatchWithProfile(true, gttAvail, memAvail, prof); !res.Ok {
		return errResponse(507, "insufficient memory",
			fmt.Sprintf("%s（dry-run：把待收卵的占用算作可用后，GTT 可用 %.1f GB / 内存可用 %.1f GB；档案 peak_gtt=%.1f GB peak_mem=%.1f GB）",
				res.Reason, gttAvail, memAvail, prof.PeakGttGb, prof.PeakMemGb))
	}
	return nil
}

// restoreVictimLocked 静态预检挡下时，把「已置 draining 但尚未动手」的卵放回 ready——
// 没停进程、没清账本 ⇒ 服务不受影响（只是白点了一次名，指针回零）。
func (m *Manager) restoreVictimLocked(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sp, ok := m.procs[name]; ok && sp.state == StateDraining {
		sp.state = StateReady
		sp.lastUsed = time.Now()
		log.Printf("[backend] 卵已放回（收卵前预检未过）: %s 回 ready", name)
	}
}

// releaseOnCloseBody 把「在飞 −1」挂在响应体 Close 上。
//
// 非流式：调用方 io.ReadAll 后 Close ⇒ 读干净即释放；流式：边读边写客户端，Close 即释放。
// ⚠ release 自身必须是幂等的（本类型**不**再套一层 Once——否则同一把 Once 嵌套自锁：
// 首版就踩了，见缺陷 17 的用例 TestDefect17_InferForwardMaintainsInflight）。
type releaseOnCloseBody struct {
	io.ReadCloser
	release func()
}

func (b *releaseOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.release()
	return err
}

// bodyStreams 从请求体判断是否流式（只看 "stream" 字段，宽松解析：解析不了按非流式处理，
// 宁可给宽超时也不误杀长生成）。
func bodyStreams(body []byte) bool {
	var probe struct {
		Stream bool `json:"stream"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return false
	}
	return probe.Stream
}

// IsBackendBusy 判断转发失败是否属于「后端忙/在忙别的」这一类（真机缺陷 17 附带）。
//
// 语义：单槽引擎被占、响应头超时、连接被引擎主动断开 ⇒ 应当**稍后重试**，
// 而不是「后端坏了」。调用方据此回 503 + retry_after（而不是 500/502 让上游当故障换机）。
func IsBackendBusy(err error) bool {
	if err == nil {
		return false
	}
	// 看门狗判死：同属"可重试的忙"（服务端回 503 + Retry-After + watchdog 详情）
	var bbe *BackendBusyError
	if errors.As(err, &bbe) {
		return true
	}
	var nerr net.Error
	if errors.As(err, &nerr) && nerr.Timeout() {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "timeout awaiting response headers") ||
		strings.Contains(s, "connection reset by peer") ||
		strings.HasSuffix(s, ": EOF")
}

// waitMemoryReturn 收卵后**有界**等可用内存真正归还（判据：连续两次采样不再上升即稳定）。
// 上限 max；调用方不应持锁（本函数会 sleep）。
func waitMemoryReturn(max time.Duration) {
	prev := monitor.DefaultSampler.MemAvailableGb()
	flat := 0
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		time.Sleep(300 * time.Millisecond)
		cur := monitor.DefaultSampler.MemAvailableGb()
		if cur > prev+0.05 {
			flat = 0
			prev = cur
			continue
		}
		flat++
		if flat >= 2 {
			return
		}
	}
}

// RegistryNames 返回注册表模型名列表（心跳上报用）。
func (m *Manager) RegistryNames() []string {
	return m.registry.Names()
}

// BackendRssGb 返回后端进程总内存占用（GB，心跳上报用）。
func (m *Manager) BackendRssGb() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	var total float64
	for _, sp := range m.procs {
		if sp.proc != nil && sp.proc.Process != nil {
			total += readProcessRssGb(sp.proc.Process.Pid)
		}
	}
	return total
}

// ensureMemoryForLocked 内存预检（fail-closed，调用方需持锁）。
//
// 口径：新模型需要 memRequiredGb*1.1；实测可用 availGb 不够时，先按五档裁决**只卸够**
// 缺口（avail - need），仍不够就返回 ok=false（调用方回 507 —— 估不出/腾不出就不装）。
// 返回 (ok, 腾退后的可用量, 需求量)。
//
// availGb 由调用方传入（doStart 传 monitor 实测值）——这样"够不够"的判定可被测试注入，
// 不必去动真机内存。
func (m *Manager) ensureMemoryForLocked(memRequiredGb, availGb float64) (bool, float64, float64) {
	need := memRequiredGb * 1.1
	if availGb >= need {
		return true, availGb, need
	}
	// 只卸够：缺口 = need - avail（不是模型总需求——旧实现传总量，等于多卸）
	freed := m.evictForMemoryLocked(need - availGb)
	have := availGb + freed
	if have < need {
		// ★ 2026-11-09（GAP-20261109-09）：这里的 availGb 可能**早于本次腾退**（腾退或刚被杀的
		//   大引擎，页缓存回收都要一点时间），而后台采样是 5 秒一次的快照。
		//   ⇒ 拒装前强制重采（有界：最多 3 秒），再判 —— 否则「刚关掉又说内存不够」。
		for i := 0; i < 4 && have < need; i++ {
			time.Sleep(750 * time.Millisecond)
			monitor.DefaultSampler.SampleNow()
			have = monitor.DefaultSampler.MemAvailableGb()
		}
	}
	return have >= need, have, need
}

// rejectInsufficientMemory 内存不足的拒装响应（507 insufficient memory——语义与既有实现一致）。
func (m *Manager) rejectInsufficientMemory(have, need float64) map[string]interface{} {
	detail := fmt.Sprintf("available: %.1f GB, required: %.1f GB", have, need)
	// ★ 2026-11-09（GAP-20261109-09）：缺口不大时，绝大多数是**刚停过引擎、页缓存还没回收**。
	//   原样只回 available/required，使用者体感是「我刚关掉它，怎么又说内存不够」。
	if have > 0 && have >= need*0.75 {
		detail += "（缺口不大：多半是刚停过引擎、页暂未回收 —— 等 10–30 秒原样重试通常就够）"
	}
	return errResponse(507, "insufficient memory", detail)
}

// evictIfNeededLocked 驻留超限时按五档裁决淘汰（调用方需持锁）。
//
// 上限 = maxResident（默认 1，Q1；配置项 ZERG_MAX_RESIDENT）。淘汰顺序不再只是 LRU，
// 而是共享裁决的五档：① 崩溃/僵尸（本端 procs 里只有我们自己起的进程，未托管者根本不在其中）
// → ③ 空闲中 LRU 最旧、同档权重更大者先（腾得多）→ ⑤ 被别处等待/加载中者最后；
// 在飞请求者（红线①）与 pin 未到期者（红线③）绝不进入列表。
func (m *Manager) evictIfNeededLocked() {
	limit := m.residentLimitLocked()
	if len(m.procs) < limit {
		return
	}
	// 要腾出的槽位数：让新模型进来后不超过上限
	needSlots := len(m.procs) - limit + 1
	// 准入过滤后的可动作清单（在飞/未托管/pin 未到期/加载中已被拦住）
	plan := m.rankActionableLocked()
	if len(plan) == 0 {
		// 无可驱逐项（全在飞 / 全 pin 未到期 / 全加载中）：宁可超限也不杀正在用的模型——
		// 内存预检与 507 兜底（fail-closed），并如实记日志。
		log.Printf("[backend] 驻留超限但无可驱逐项（在飞/pin/加载中受保护）: resident=%d limit=%d", len(m.procs), limit)
		return
	}
	if len(plan) < needSlots {
		log.Printf("[backend] 可驱逐 %d 项 < 需腾 %d 槽：只腾能腾的（受保护项不动）", len(plan), needSlots)
		needSlots = len(plan)
	}
	for _, e := range plan[:needSlots] {
		sp, ok := m.procs[e.Alias]
		if !ok {
			continue
		}
		m.evictSubprocLocked(e.Alias, sp, fmt.Sprintf("五档淘汰(tier=%d,%s)", e.Tier, e.Reason))
	}
}

// evictForMemoryLocked 只卸够：按五档裁决腾出缺口 needGB，返回实际腾出的 GB。
//
// needGB 语义 = "还差多少内存"（不是模型总需求）——调用方传 need - 当前可用，
// 这样"卸一个就够"才成立（旧实现传总量，等于多卸）。
// 在飞请求者、pin 未到期者、加载中者、未托管进程一律不进计划（红线①②③）。
func (m *Manager) evictForMemoryLocked(needGB float64) float64 {
	if needGB <= 0 {
		return 0
	}
	victims := m.evictVictimsLocked(needGB)
	var freed float64
	for _, name := range victims {
		sp, ok := m.procs[name]
		if !ok {
			continue
		}
		freed += m.evictSubprocLocked(name, sp, "内存腾退(只卸够)")
	}
	return freed
}

// 内部：停止进程（SIGTERM → 等 5s → SIGKILL）
func (m *Manager) stopSubproc(sp *subproc) {
	if sp == nil {
		return
	}
	// ★ 2026-11-22：停机即作废「在飞的就绪判定」（epoch++），避免旧探活把新实例判成 ready。
	sp.epoch.Add(1)
	// P2（§7.7 修补 3）：真正动手前的观测钩子——此刻调用方应已在锁内置 draining 并出锁。
	if m.stopHook != nil {
		m.stopHook(sp)
	}
	// 批 2：孵化路径收卵 —— sp.Unit 非空 ⇒ 改调孵化器 Collect（幂等，systemctl --user stop），
	// 没有本端进程句柄可发信号。开关关时 sp.Unit 恒空 ⇒ 这段与既有句柄路径互不干扰。
	if sp.Unit != "" {
		m.collectUnit(sp.Unit)
		// ★ 2026-11-22：先收单元再卸挂载。挂载是内核对象，单元停了它还在，
		// 不卸就会一直占着挂载点与页缓存（L4 可卸载 / L5 无残留）。
		if sp.eggMounted {
			if uerr := unmountEggMount(sp.model); uerr != nil {
				log.Printf("[backend] ⚠ 收卵后卸载蛋挂载失败: model=%s mnt=%s: %v", sp.model, eggMountDir(sp.model), uerr)
			} else {
				log.Printf("[backend] 收卵后已卸载蛋挂载: model=%s mnt=%s", sp.model, eggMountDir(sp.model))
			}
			sp.eggMounted = false
		}
		sp.proc = nil
		sp.port = 0
		return
	}
	if sp.proc == nil || sp.proc.Process == nil {
		// ★ 2026-11-05：账本接管项没有 exec.Cmd 句柄，只有 enginePID —— 停机走这条。
		if sp.enginePID > 0 && pidAlive(sp.enginePID) {
			m.stopByPID(sp.enginePID, sp.entry)
		}
		sp.enginePID = 0
		sp.port = 0
		return
	}

	// ★ 2026-10-31（T-7）：停机方式由**引擎定义**给 —— 信号名 / 优雅期 / 引擎自己的停机命令。
	//   没声明引擎的模型拿到的是同一套缺省（TERM + 10s），与旧行为逐字一致。
	plan := stopPlanFor(sp.entry)
	if len(plan.Cmd) > 0 {
		if out, cerr := exec.Command(plan.Cmd[0], plan.Cmd[1:]...).CombinedOutput(); cerr != nil {
			log.Printf("[backend] 引擎停机命令失败（回落信号 %v）：%v（输出：%s）", plan.Signal, cerr, strings.TrimSpace(string(out)))
		}
	}
	if err := sp.proc.Process.Signal(plan.Signal); err != nil {
		log.Printf("[backend] 信号 %v 发送失败: %v", plan.Signal, err)
	}

	// 回收者（spawn 后那个 goroutine）已独占 cmd.Wait()：有它就等它，✗ 再 Wait 一次会立刻回
	// "wait: no child processes"（GAP-20261109-07）。
	var done chan error
	if sp.exited != nil {
		done = sp.exited
	} else {
		done = make(chan error, 1)
		go func() {
			done <- sp.proc.Wait()
		}()
	}

	select {
	case err := <-done:
		if err != nil {
			log.Printf("[backend] 进程退出: %v", err)
		} else {
			log.Printf("[backend] 进程已优雅退出")
		}
	case <-time.After(plan.Grace):
		log.Printf("[backend] 等待退出超时 (grace=%s)，发送 SIGKILL", plan.Grace)
		sp.proc.Process.Kill()
		// ★ GAP-20261208-03（2026-12-08）：SIGKILL 之后**必须有界等待**。
		//   旧写法 `<-sp.exited` / `sp.proc.Wait()` 无超时 —— 进程卡在 D 状态、或子进程仍占着
		//   管道让 Wait 收不齐时，这里**永不返回**，而控制面早已回了 unload ⇒ 表现为
		//   「egg stop 说停成功、进程却还在」。判据：等 10s 仍未回收就如实报 pid，不阻塞调用方。
		done2 := make(chan struct{}, 1)
		go func() {
			if sp.exited != nil {
				<-sp.exited
			} else {
				sp.proc.Wait()
			}
			done2 <- struct{}{}
		}()
		select {
		case <-done2:
		case <-time.After(10 * time.Second):
			log.Printf("[backend] SIGKILL 后 10s 仍未回收（pid=%d）—— 不阻塞调用方，需人工核查该进程", sp.proc.Process.Pid)
		}
	}

	sp.proc = nil
	sp.port = 0
}

// portReachable 本机端口能否握手（复用判据用）。
//
// ★ 为什么必须拨号：进程刚被杀、回收者还没跑完的几毫秒里，pid 还在、state 还是 ready，
// 复用分支会把死的当活的回报「已驻留」⇒ egg run 假成功。拨号是这段时间里唯一可信的判据。
func portReachable(port int, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), timeout)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// onEngineExit —— 引擎进程退出后的收尾（**只**由 spawn 后的回收者 goroutine 调用）。
//
// ★ 2026-11-09（GAP-20261109-07）这条方法的全部意义：让「进程死了」立刻反映到驻留表上。
// 之前没人 Wait() ⇒ 僵尸留在进程表里 ⇒ pidAlive 判活 ⇒ /load 回「已驻留，直接复用」
// ⇒ egg run 不重起、对话 503 直到人工改 egg-residency.json。
// 现在：回收 ⇒ 进程表干净 ⇒ pid 不再活 ⇒ adoptLedgerResidentLocked 的 pidAlive 判死
// ⇒ 下一次 /load 走真加载；/eggs 的 PIDAlive + 端口双证也会立刻报 stale。
func (m *Manager) onEngineExit(modelName string, sp *subproc, pid int, err error) {
	// ★★ 2026-11-29（GAP-20261129-12）：先解析**死因**再动状态。
	//
	// 病：此前这里只把 `cmd.Wait()` 的 error 原样 `err=%v` 打出来，于是现场看到的是
	//   `err=waitid: no child processes` —— 那句话只说明「回收时子进程已经不在了」，
	//   对「它是自己退的、还是被谁杀的、退出码多少」**一个字都没有**。
	//   pc01 2026-11-29 12:46 就是这样：引擎打了完整收尾统计（说明收到 SIGTERM/SIGINT
	//   走的是规范退出），agentd 只记 `process_vanished`，事后完全无法定位信号来源。
	//
	// 现在补两样（都是**只读、不改变行为**）：
	//   ① 退出码 / 信号名 —— 从 `*exec.ExitError` 的 `WaitStatus` 取（Go 侧唯一可靠的死因证据）
	//   ② 一条结构化日志 —— `exit=<code|signal>` 可直接 grep，配合时间戳缩小嫌疑范围
	//
	// 拿不到更上游的「谁发的信号」是 Go 的固有限制（`cmd.Wait()` 会吃掉 sender）；
	// 要拿发送方 PID 得改用 `unix.Waitid` 原生循环 —— 那是独立任务（风险大），不在本次。
	exitDesc, exitCode, exitSignal := engineExitCause(err)

	m.mu.Lock()
	if cur, ok := m.procs[modelName]; ok && cur == sp {
		delete(m.procs, modelName)
	}
	// 只把「本该活着」的态改判为 crashed；停机/收卵流程自己会把态写清楚（✗ 覆盖它们的结论）。
	wasLoading := sp.state == StateLoading
	switch sp.state {
	case StateReady, StateIdleArmed, StateLoading:
		sp.state = StateCrashed
	}
	sp.proc = nil
	sp.port = 0
	// 06-01：把真实退码留给巡检写账本时取走（model 维度；被下一次回收覆盖前有效）。
	if m.exitCodes == nil {
		m.exitCodes = map[string]int{}
	}
	m.exitCodes[modelName] = exitCode
	// ★ 2026-12-08：loading 期退出单列一格 —— 引擎「起不来」也可能 exit(0)，
	//   只看退码会把它洗成 released（对抗复核反例：spawn 后端口未就绪即 exit(0)）。
	if wasLoading {
		if m.exitLoadingFail == nil {
			m.exitLoadingFail = map[string]bool{}
		}
		m.exitLoadingFail[modelName] = true
	}
	m.mu.Unlock()
	log.Printf("[backend] ⚠ 引擎进程已退出并回收（不再报 ready）: model=%s pid=%d cause=%s exit=%d signal=%q err=%v",
		modelName, pid, exitDesc, exitCode, exitSignal, err)
}

// engineExitCause —— 把 `cmd.Wait()` 的 error 翻成可读死因 + 退出码 + 信号名。
//
// 三种情形：
//
//	err == nil                ⇒ 自己正常退出（退出码 0）
//	*exec.ExitError + 有信号   ⇒ 被信号终止（signal="killed"/"terminated"/…）
//	*exec.ExitError + 无信号   ⇒ 正常退出但码非 0
//	其它（含 waitid: no child processes）⇒ 无法判定，原样保留错误串
//
// 为什么值得单独抽函数：它只做**解释**，不做决策 —— 调用方拿它只写日志/账本，
// 所以跨平台差异（darwin/linux 的 WaitStatus 同形）不影响既有行为。
func engineExitCause(err error) (desc string, code int, signal string) {
	if err == nil {
		return "exited(0)", 0, ""
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				return "signaled", -1, ws.Signal().String()
			}
			return "exited", ws.ExitStatus(), ""
		}
		return "exited", ee.ExitCode(), ""
	}
	return "unknown", -1, ""
}

// ReapAdoptedDead —— 清理「账本接管但进程已经死了」的驻留条目。
//
// ★ 2026-11-29（GAP-20261129-06）这条方法的全部意义：
//
//	`onEngineExit` 只由 spawn 后的回收者 goroutine 调用（见上一条注释）。而 agentd 重启后
//	从账本接管的引擎 `proc == nil` ⇒ **没有 Wait() goroutine** ⇒ 进程死了没人知道 ⇒
//	`state` 一直停在 ready ⇒ `ResidentEngines()` 照写进快照 ⇒ UI/CLI 报假 ready。
//
//	pc01 实测：02:10:08 agentd 重启（引擎同 cgroup 被杀），直到 03:16:39 才被回收 ——
//	**假 ready 持续 66 分钟**，期间 `egg ls` 报「已加载」、`agent ls` 报 ready。
//
// 判据只认**拨号**（`portReachable`）：账本接管时手上没有可 Wait 的句柄，拨号是唯一可信的事实。
// 只处理 `proc == nil` 的条目 —— 有 proc 的由 Wait 回收者负责，这里不越界抢它的活。
func (m *Manager) ReapAdoptedDead(timeout time.Duration) int {
	if m == nil {
		return 0
	}
	type cand struct {
		name string
		port int
	}
	// ① 锁内只收集候选（别在锁里做网络 IO，拨号可能耗到 timeout）
	m.mu.Lock()
	cands := make([]cand, 0, len(m.procs))
	for name, sp := range m.procs {
		if sp == nil || sp.port <= 0 || sp.proc != nil {
			continue
		}
		switch sp.state {
		case StateReady, StateIdleArmed, StateSleeping:
			cands = append(cands, cand{name: name, port: sp.port})
		}
	}
	m.mu.Unlock()
	if len(cands) == 0 {
		return 0
	}
	// ② 锁外拨号
	dead := make(map[string]int, len(cands))
	for _, c := range cands {
		if !portReachable(c.port, timeout) {
			dead[c.name] = c.port
		}
	}
	if len(dead) == 0 {
		return 0
	}
	// ③ 回锁改判（逐项复核：期间可能已被别处换过，端口也须仍是探测时那个）
	m.mu.Lock()
	for name, port := range dead {
		sp, ok := m.procs[name]
		if !ok || sp == nil || sp.proc != nil || sp.port != port {
			continue
		}
		switch sp.state {
		case StateReady, StateIdleArmed, StateSleeping, StateLoading:
			sp.state = StateCrashed
		}
		sp.port = 0
		sp.enginePID = 0
	}
	m.mu.Unlock()
	for name := range dead {
		log.Printf("[backend] ⚠ 账本接管条目拨号不通 ⇒ 改判 crashed（不再报 ready）: model=%s", name)
	}
	return len(dead)
}

// 内部：健康检查（交替探测 /health 和 /v1/models）
func (m *Manager) healthCheck(sp *subproc) bool {
	if sp == nil || sp.port == 0 {
		return false
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/health", sp.port)
	resp, err := http.Get(url)
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode == 200 {
			return true
		}
	}

	url = fmt.Sprintf("http://127.0.0.1:%d/v1/models", sp.port)
	resp, err = http.Get(url)
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode == 200 {
			return true
		}
	}
	return false
}

// 内部：等待后端就绪（最多 120 秒）
//
// 三条出口（**不许**把 120s 硬等改成更短的硬等——那只是把「慢」当「死」，慢启动的正确卵会被误杀）：
//
//	① 健康检查通过 ⇒ 就绪；
//	② 裸 exec 路径：本端进程已退出（sp.proc 有句柄）⇒ 明确报错；
//	③ 孵化路径：单元已不在运行 ⇒ 读 systemd 的 ActiveState/SubState/Result/ExecMainStatus
//	   给明确报错。③ 是 2026-09-15 第一枚卵真机实测缺陷 9 的修法：孵化路径下 sp.proc 恒 nil
//	   （引擎不是子端的子进程）⇒ 原先两条出口都不成立，单元 1 秒死也只能**干等满 120s**
//	   （真机实测 120.16s）才回「等待后端就绪超时」，失败原因不可归因。
//	   探不到单元状态（非 Linux / systemctl 不在）⇒ **不下结论**，继续按 ① 等（与既有行为一致）。
func (m *Manager) waitForReady(sp *subproc) error {
	// 本轮判定的「代」：只要代变了（停机/被替换/重起），本轮的观测一律作废。
	myEpoch := sp.epoch.Add(1)
	timeout := hatchReadyTimeout(os.Getenv)
	deadline := time.Now().Add(timeout)
	interval := 2 * time.Second
	probeLogged := false

	for time.Now().Before(deadline) {
		if sp.epoch.Load() != myEpoch {
			return fmt.Errorf("实例已被替换（epoch %d→%d），本轮就绪判定作废", myEpoch, sp.epoch.Load())
		}
		if m.healthCheck(sp) {
			// 探活期间可能已被替换：只有代没变，才认这次 ready。
			if sp.epoch.Load() != myEpoch {
				return fmt.Errorf("实例已被替换（epoch %d→%d），本轮就绪判定作废", myEpoch, sp.epoch.Load())
			}
			sp.readyEpoch.Store(myEpoch)
			return nil
		}
		if sp.proc != nil && sp.proc.ProcessState != nil {
			return fmt.Errorf("后端进程已退出")
		}
		if sp.Unit != "" {
			st, err := unitStateProbe(sp.Unit)
			switch {
			case err != nil:
				// §6.9 同一精神：读不到就不下结论（既不说「死了」，也不说「好了」）。
				if !probeLogged {
					log.Printf("[backend] ⚠ 单元状态探不到，按「还没就绪」继续等: unit=%s: %v", sp.Unit, err)
					probeLogged = true
				}
			default:
				if dead, why := st.dead(); dead {
					detail := why
					if st.JournalTail != "" {
						detail += "；单元日志尾部：" + st.JournalTail
					}
					return fmt.Errorf("孵化单元已退出（%s）", detail)
				}
			}
		}
		time.Sleep(interval)
	}
	return fmt.Errorf("等待后端就绪超时 (%s)", timeout)
}

// EnvHatchReadyTimeout 就绪等待上限（秒）。缺省 120s 不变；大蛋（90G 级权重读盘就超两分钟）须显式放宽。
//
// 为什么不是「按模型大小自动算」：权重字节数推不出真机加载时间（盘速、page cache、引擎初始化都参与），
// 自动推算只会把「慢」换成「猜」。给一个显式出口、默认值不动，谁遇到大模型谁把它调大。
const EnvHatchReadyTimeout = "ZERG_HATCH_READY_TIMEOUT_S"

// hatchReadyTimeout 解析就绪等待上限：未设置 / 空 / 非法 / ≤0 ⇒ 缺省 120s（配置错误一律不放宽判据）；
// 合法值夹在 [10s, 3600s]。
func hatchReadyTimeout(getenv func(string) string) time.Duration {
	// ★ 2026-11-23（GAP-20261122-05）：默认 120s → 600s。
	//   90G 级大蛋读权重就要几分钟，120s 必死（实测回「等待后端就绪超时 (2m0s)」，权重还没读完就被杀）。
	//   ✗ 不缩短：注释里那条「慢不等于死」仍然成立，这只是把「慢」的上限放到不误杀大蛋的位置。
	//   运维仍可用 ZERG_HATCH_READY_TIMEOUT（秒）覆盖，闭区间 10s–3600s 不变。
	const def = 600 * time.Second
	if getenv == nil {
		return def
	}
	raw := strings.TrimSpace(getenv(EnvHatchReadyTimeout))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	d := time.Duration(n) * time.Second
	if d < 10*time.Second {
		return 10 * time.Second
	}
	if d > 3600*time.Second {
		return 3600 * time.Second
	}
	return d
}

// EnvPortPool 子端专用端口区间（如 "9400-9999"）。未设置时用默认 9000-9999。
const EnvPortPool = "ZERG_PORT_POOL"

// portPoolBounds 返回本端可分配端口区间（`ZERG_PORT_POOL`，缺省 9000-9999）。
//
// 分配（findFreePort）与「按权重身份找回在跑的那一枚」（adoptForgottenResidentLocked）
// 必须看**同一个区间**：两处各解析一遍必然漂移，找回面就会去错地方找。
func portPoolBounds() (lo, hi int) {
	lo, hi = 9000, 9999
	if v := strings.TrimSpace(os.Getenv(EnvPortPool)); v != "" {
		if a, b, ok := strings.Cut(v, "-"); ok {
			if n1, err1 := strconv.Atoi(strings.TrimSpace(a)); err1 == nil {
				if n2, err2 := strconv.Atoi(strings.TrimSpace(b)); err2 == nil && n1 > 0 && n2 <= 65535 && n1 <= n2 {
					lo, hi = n1, n2
				}
			}
		}
	}
	return lo, hi
}

// findFreePort 分配空闲端口。
//
// 可用 ZERG_PORT_POOL="9400-9999" 把子端完全隔离到专用区间。
// （baseline 声明端口的那道排除已随 P4 退场清理删除——卵之外无引擎后不存在
// "手工服务的坑"，附录 C·C8。）
func (m *Manager) findFreePort() int {
	lo, hi := portPoolBounds()
	for port := lo; port <= hi; port++ {
		// 跳过已被本管理器其他模型占用的端口
		taken := false
		for _, sp := range m.procs {
			if sp.port == port {
				taken = true
				break
			}
		}
		if taken {
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			continue
		}
		ln.Close()
		return port
	}
	return 0
}

// 内部：设置状态（旧接口保留，用于兼容）
func (m *Manager) setState(s string) {
	// no-op：状态现在由各 subproc 管理
}

// detectLlamaServerPath 探测 llama-server 可执行文件路径。
func detectLlamaServerPath() string {
	if path, err := exec.LookPath("llama-server"); err == nil {
		return path
	}
	candidates := []string{
		"/opt/homebrew/bin/llama-server", // macOS homebrew
		"/usr/local/bin/llama-server",    // Linux
		// node-a——2026-08-30 统一单一库（build-hip-flash：支持 qwen4exp/PLE——旧 build-hip 已退役）
		"/home/<user>/llama.cpp-src/build-hip-flash/bin/llama-server",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "llama-server"
}

// 内部：构造响应
func okResponse(model, backend string, port int) map[string]interface{} {
	return map[string]interface{}{
		"ok":      true,
		"model":   model,
		"backend": backend,
		"port":    port,
	}
}

// pickMainWeight —— 从**蛋展开落点**里选出唯一的**主权重**文件（装配③-c 的确定性规则）。
//
//	① 收集 *.gguf（递归）
//	② 排除附件：基名含 mmproj / mtp（视觉投影器与多 token 预测头 —— 它们不是主权重）
//	③ 有分片（-0000N-of-0000M）⇒ 取 00001 那一片（llama-server 只认首片，其余它自己找）
//	④ 剩余恰一个 ⇒ 就是它
//	⑤ 零个 / 多个 ⇒ **报错**（✗ 不许"挑最大的"猜 —— 猜错就是静默加载了错的权重）
//
// ★ 为什么不用 mediaType：ZEGG 的 mediaType 只有 OCI 三档（manifest/config/layer），权重与引擎段同属 layer ⇒ 分不出来。要让蛋自述主权重，得改 pack 写 runtime 清单（另单）。
func pickMainWeight(dir string) (string, error) {
	var cands []string
	werr := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := strings.ToLower(d.Name())
		if !strings.HasSuffix(name, ".gguf") {
			return nil
		}
		if strings.Contains(name, "mmproj") || strings.Contains(name, "mtp") {
			return nil
		}
		cands = append(cands, p)
		return nil
	})
	if werr != nil {
		return "", fmt.Errorf("遍历展开落点失败：%w", werr)
	}
	// ③ 分片：取首片
	for _, p := range cands {
		if strings.Contains(strings.ToLower(filepath.Base(p)), "-00001-of-") {
			return p, nil
		}
	}
	switch len(cands) {
	case 1:
		return cands[0], nil
	case 0:
		return "", fmt.Errorf("%s 下没有可用权重（*.gguf，已排除 mmproj/mtp）", dir)
	default:
		return "", fmt.Errorf("%s 下有 %d 个候选主权重（无分片命名、无法判定唯一）：%v", dir, len(cands), cands)
	}
}

func errResponse(status int, code, msg string) map[string]interface{} {
	return map[string]interface{}{
		"ok":     false,
		"status": status,
		"code":   code,
		"error":  msg,
	}
}

// 兼容旧接口：readMacOSRss 用 ps -o rss=<pid> 读 RSS（kB）转 GB。
func readMacOSRss(pid int) float64 {
	out, err := exec.Command("/bin/ps", "-o", "rss=", "-p", fmt.Sprintf("%d", pid)).Output()
	if err != nil {
		return 0
	}
	kb, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0
	}
	return kb / 1024 / 1024
}

// retryDowngraded —— M3 ②：资源不足时把上下文/专家缓存各降一档，**重起一次**并重跑就绪+功能预检。
// 返回 true 表示第二次可用（调用方按就绪返回）；false 表示已放弃（调用方走原失败路径）。
func (m *Manager) retryDowngraded(sp *subproc, modelName string, entry *registry.ModelEntry, port int, eggDir, cmdPath string, args []string) bool {
	na, ok := downgradeArgs(args)
	if !ok {
		log.Printf("[backend] 降档不可行（参数里没有可降项）: model=%s", modelName)
		return false
	}
	log.Printf("[backend] ⚠ 降档重试一次: model=%s args=%v", modelName, na)
	m.stopSubproc(sp)
	cmd := exec.Command(cmdPath, na...)
	sp.proc = cmd
	sp.exited = make(chan error, 1)
	if err := cmd.Start(); err != nil {
		log.Printf("[backend] ✗ 降档重起失败: %v", err)
		return false
	}
	pid := cmd.Process.Pid
	go func() {
		werr := cmd.Wait()
		select {
		case sp.exited <- werr:
		default:
		}
		m.onEngineExit(modelName, sp, pid, werr)
	}()
	sp.engineArgv = engineArgvOf(cmdPath, na)
	if err := m.waitForReady(sp); err != nil {
		log.Printf("[backend] ✗ 降档后就绪检查失败: %v", err)
		m.stopSubproc(sp)
		return false
	}
	if err := probeReadyFor(entry, modelName, port, eggDir); err != nil {
		log.Printf("[backend] ✗ 降档后功能预检仍失败: %v", err)
		m.stopSubproc(sp)
		return false
	}
	return true
}
