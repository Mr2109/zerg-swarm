// hatch_path.go —— 批 2：把孵化器接进 backend 的孵化 / 收卵流程（开关 ZERG_HATCH，**默认关**）。
//
// 设计真源：《设计-子端隔离化-20260914》（仓库内该文档标题含旧词，按既有先例以「隔离化」指代）
//
//	§6.1 孵化形态（bwrap 管封闭空间 + systemd-run --user 管归属）
//	§6.5 生命周期（收卵 = 停单元；卵不活过子端重启）
//	§6.9 静默失效不得当凭据（孵化后必须运行时核，不以单元状态为凭）
//	§7.4 就绪两层（沿用既有 waitForReady + 功能预检，不新造就绪判据）
//	§8.4 准入闸门（双闸门 GTT 账 + 内存账，fail-closed）
//
// 开关语义（写死）：
//
//	未设 / 空 / "0"         ⇒ **关（缺省）**：doStart / Stop / ReapIdle 走原有句柄路径，
//	                          一行代码路径都不变（node-a 未验证前不得改变现有行为）；
//	"1" / "true" / "yes" / "on" ⇒ 开：doStart 先判实测档案与两账（不过 ⇒ 507 拒孵，不起任何单元）
//	                          → hatch.Hatcher.Hatch 起单元 → 既有就绪判据 → 核封闭性
//	                          （三态：实读不符 ⇒ 收卵 + 拒孵；读不到 ⇒ 告警 + 观测面标记，不拒服务）；
//	                          收卵改走 Hatcher.Collect（幂等）。
//
// 开关关时如何保证「一行不变」：只有开关开的路径才会写 subproc.Unit；收卵一律以「Unit 非空」
// 为判据（开关关 ⇒ 恒空 ⇒ 走既有句柄路径）。开关**中途被关掉**也不会漏收已孵的卵——收卵看的
// 是 sp.Unit，不是当前开关值。
package backend

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/agent/internal/enclosure"
	"github.com/Mr2109/zerg-swarm/agent/internal/hatch"
	"github.com/Mr2109/zerg-swarm/agent/internal/monitor"
	"github.com/Mr2109/zerg-swarm/agent/internal/registry"
	"github.com/Mr2109/zerg-swarm/shared/eggpkg"
)

// EnvHatch 孵化路径的开关（**默认关**；见文件头语义）。
const EnvHatch = "ZERG_HATCH"

// EnvGttBudgetGb 全局 GTT 预算（GB）——§8.4：gtt_free = gtt_budget − gtt_used（− reserve_gb）。
//
// 数值**待 P3 实测标定**（设计 Q10：预算项需一组默认值，必须由标定流程实测得出）⇒
// 未配置即视为「账读不到」：闸门 fail-closed 拒孵，**绝不**拿估值 / 卵声明值当预算（标定铁律 §8.4）。
const EnvGttBudgetGb = "ZERG_MACHINE_GTT_BUDGET_GB"

// hatchEnabledFromEnv 开关判据（纯函式，便于单测注入 getenv）：只有显式的「真值」才开。
// 读不到 / 空 / 其它值一律视为**关**——默认关是硬要求（改了它就是改了现有行为）。
func hatchEnabledFromEnv(getenv func(string) string) bool {
	if getenv == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(getenv(EnvHatch))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// hatchEnabled 读环境得到本进程的开关值。
func hatchEnabled() bool { return hatchEnabledFromEnv(os.Getenv) }

// hatcher 孵化器的小接口（只列本接线用到的五件事）。
//
// 存在理由只有一个：让「开关开」的行为可被单测——注入假孵化器即可验证「单元名记进 subproc /
// 收卵走 Collect / 无档案不起任何单元 / 拿不到 pid 记为未核验」，而不必在开发机上拉起真实
// systemd（真 systemd 依赖只在 node-a 上存在）。
type hatcher interface {
	Hatch(ctx context.Context, spec hatch.Spec) (string, error)
	Collect(ctx context.Context, unit string) error
	Active(ctx context.Context, unit string) (bool, error)
	MainPID(ctx context.Context, unit string) (int, error)
	VerifyEnclosure(pid int) (hatch.EnclosureReport, error)
	// VerifyEnclosureDeclared 带**卵声明的权重文件清单**的核验（2026-09-15 接线）：
	// 判据从「结构形态」收紧到「正好是这几个声明文件各自一条只读挂载」——
	// 否则「挂了别的文件」在核验里看不见（§6.9：看得见的才算凭据）。
	VerifyEnclosureDeclared(pid int, declaredWeightFiles []string) (hatch.EnclosureReport, error)
}

// 编译期断言：真孵化器（Linux 真实现 / 非 Linux 明确拒绝桩）必须满足该接口。
var _ hatcher = hatch.Hatcher{}

// hatcherImpl 取本次要用的孵化器（测试注入的优先；生产恒为 hatch.Hatcher{}）。
func (m *Manager) hatcherImpl() hatcher {
	if m != nil && m.hatcher != nil {
		return m.hatcher
	}
	return hatch.Hatcher{}
}

// hatchSpecBuild —— 「展开蛋 ＋ 把声明映射成孵化声明」这一步的**间接层**（GAP-20261018-15）。
//
// 生产恒指向 hatchSpecForWithProgress。单测把它换成可控的桩，用来证明「展开那一段 m.mu 是空的」——
// 不去手动构造一枚真蛋（那要么太大、要么太慢，测不出锁的形态）。
var hatchSpecBuild = hatchSpecForWithProgress

// hatchRegLockedHook —— 单测用：在「重新取回锁、准备登记/起单元」那一刻被调用（生产恒 nil）。
// 它的唯一用途是让测试在**持锁窗口**里跑一次 `TryLock`（必须失败）⇒ 与上面展开窗口（必须成功）
// 合成「锁剖分两态」的证据。
var hatchRegLockedHook func()

// noteExpandProgress 把一帧展开进度记到该卵的条目上（GAP-20261018-15）。
//
// ★ 只在「展开窗口」里被调（那时 m.mu 已被让出）⇒ 本函数自己取锁、只更新那几个字段（极短）。
// 期间该卵若已被收走（Stop / 淘汰 / 同名冲突），静默跳过 —— 进度是**观测**，不给装载路径添新失败面。
func (m *Manager) noteExpandProgress(modelName string, sp *subproc, p eggpkg.ExpandProgress) {
	if m == nil || sp == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.procs[modelName]; !ok || cur != sp {
		return
	}
	sp.expandPhase = p.State
	sp.expandDone = p.BytesDone
	sp.expandTotal = p.BytesTotal
	sp.expandSegsDone = p.SegmentsDone
	sp.expandSegsTotal = p.SegmentsTotal
	if sp.expandStartedAt.IsZero() {
		sp.expandStartedAt = time.Now()
	}
}

// clearExpandProgress 展开窗口结束（成功 / 失败 / 中止）⇒ 进度面回到「不在展开」（如实缺席）。
// ★ 调用方必须已持 m.mu（它改的是 m.procs 里的同一枚 sp）。
func clearExpandProgress(sp *subproc) {
	if sp == nil {
		return
	}
	sp.expandPhase = ""
	sp.expandDone = 0
	sp.expandTotal = 0
	sp.expandSegsDone = 0
	sp.expandSegsTotal = 0
	sp.expandStartedAt = time.Time{}
}

// ── 双闸门与实测档案（§8.4 / §6.8.4「先判格式，再算账」）──────────────────────

var (
	hatchVitalsOnce sync.Once
	hatchVitalsRec  *monitor.VitalsRecorder
)

// hatchVitalsSnapshot 后端自用的虫须**只读快照**（不启 goroutine、不落盘、不入环，§5.4 口径）。
//
// 为什么是后端自起一台：server.NewAgent 那台 *monitor.VitalsRecorder 只给观测面用，backend
// 拿不到实例（Manager 无该字段）⇒ 若要接 OnHatch/OnCollect 钩子，需要 server 侧把实例交给
// backend（见文件末 TODO）。闸门只是「读一次数」，自起一台只读实例即可（读数不依赖实例共享）。
func hatchVitalsSnapshot() monitor.Vitals {
	hatchVitalsOnce.Do(func() { hatchVitalsRec = monitor.NewVitalsRecorder() })
	return hatchVitalsRec.Snapshot()
}

// gttBudgetGbFromEnv 读全局 GTT 预算（GB）：未配置 / 非法 ⇒ ok=false（**不拿估值凑**）。
func gttBudgetGbFromEnv(getenv func(string) string) (float64, bool) {
	if getenv == nil {
		return 0, false
	}
	raw := strings.TrimSpace(getenv(EnvGttBudgetGb))
	if raw == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		log.Printf("[backend] %s=%q 非法（须为正数 GB）——按「未标定」处理（闸门 fail-closed）", EnvGttBudgetGb, raw)
		return 0, false
	}
	return v, true
}

// hatchGateRead 读双闸门的两侧可用（GTT 可用 GB / 内存可用 GB）。读不到 ⇒ 报错（调用方拒孵）。
//
// 抽成变量是为了可测：单测注入确定的一对数，就不必依赖开发机的 sysfs / 真实内存。
var hatchGateRead = func() (float64, float64, error) {
	budget, ok := gttBudgetGbFromEnv(os.Getenv)
	if !ok {
		return 0, 0, fmt.Errorf("GTT 预算未标定（%s 未配置）——标定铁律：闸门预算必须实测得出（§8.4 / Q10）",
			EnvGttBudgetGb)
	}
	v := hatchVitalsSnapshot()
	if !v.Mem.Ok {
		return 0, 0, fmt.Errorf("本机读不到内存账（MemAvailable）——账读不到就不放行")
	}
	// ★ GPU 账真源（2026-12-07 pc02 实测）：独显机器上权重落在 **VRAM**（Radeon VII 实测
	// 峰值 27.05 GiB），而全局 GTT 恒 ~0.05 GiB ⇒ 只读 GTT 会让闸门对真正的 GPU 占用全盲，
	// 还按一条与本机无关的账拒装（真机形态：「GTT 账不够 30.9 < 31.6」，而 VRAM 只用 84%）。
	// 口径改成「真显存（含 GTT 折叠）与全局 GTT 取较大者」；预算沿用
	// ZERG_MACHINE_GTT_BUDGET_GB，各机标定成自己的 GPU 上限（NVIDIA 分支早就这么用）。
	vramUsed, vramOk := hatchVramUsed()
	used, acct := gpuUsedGbForGate(v.Gtt, vramUsed, vramOk)
	if acct == "" {
		// ★ 2026-12-04 pc01 真机（双 RTX 2060S · Ubuntu 6.8）：NVIDIA 宿主没有 amdgpu 的
		// GTT 账（没有 /sys/module/ttm），但 CUDA 蛋照样要孵。此时把「标定预算」当上限、剩余按
		// 全额算，并在日志里写明走了哪条账 —— 不许静默放行，也不许把能干活的机器挡死。
		if _, nvErr := os.Stat("/dev/nvidiactl"); nvErr == nil {
			log.Printf("[backend] 本机读不到 GPU 账（NVIDIA 宿主）⇒ 以标定预算 %.1f GB 为显存上限", budget)
			return budget, v.Mem.AvailGb, nil
		}
		return 0, 0, fmt.Errorf("本机读不到全局 GTT / 显存账（非 Linux 或 sysfs 不可读）——账读不到就不放行")
	}
	log.Printf("[backend] GPU 账口径=%s 已用 %.1f GB / 预算 %.1f GB（内存可用 %.1f GB）",
		acct, used, budget, v.Mem.AvailGb)
	return budget - used, v.Mem.AvailGb, nil
}

// hatchVramUsed 真实显存占用的只读快照（GB；ROCm/NVIDIA 下已含 GTT 折叠）。
// 抽成变量是为了可测：单测注入确定的读数，不必依赖开发机的 GPU。
var hatchVramUsed = func() (float64, bool) {
	usedGb, _, ok := monitor.VramSnapshot()
	return usedGb, ok
}

// gpuUsedGbForGate 选 GPU 账的「已用」：真显存与全局 GTT **取较大者**（保守口径，绝不少报）。
// acct 为空串 ⇒ 两样都读不到（调用方必须 fail-closed，✗ 按 0 已用放行）。
func gpuUsedGbForGate(gtt monitor.GttSample, vramUsedGb float64, vramOk bool) (float64, string) {
	best, acct := 0.0, ""
	if gtt.Ok {
		best, acct = gtt.UsedGb(), "全局GTT"
	}
	if vramOk && vramUsedGb > best {
		best, acct = vramUsedGb, "真显存(VRAM+GTT)"
	}
	return best, acct
}

// hatchGateLocked 孵化前的双闸门 + 实测档案（调用方需持锁；与既有内存预检同一处判）。
//
// 返回 (实测档案, nil) = 放行；(零值, 507 响应) = 拒孵。三条 fail-closed：
//   - 实测档案读不出 / 校验不过 ⇒ 无实测档案，拒孵（§8.4 标定铁律）；
//   - 两账读不到（预算未标定 / 本机读不到 GTT） ⇒ 拒孵（算不出就不装）；
//   - 两账不够 ⇒ 507 + 列明「谁挡着 / 差多少」。
//
// **拒孵一律不起任何单元**（本函数只读账、只读档案，没有任何动作）。
// profileGateLocked **实测档案闸门**（§8.4）—— **不分路径**：裸 exec 与孵化都必须过。
//
// 甲（Mr2109 2026-09-16 拍）：此前这半被包在 `if hatchMode` 里 ⇒ 未开 ZERG_HATCH 的机器
// （本机 node-local）会在**没有实测档案**的情况下把引擎拉起来（探针实证：挪走档案后 /load 仍 200、
// 且日志里连一行闸门记录都没有）。闸门就是闸门，不该因为走哪条路而松。
func (m *Manager) profileGateLocked(modelName string, entry *registry.ModelEntry) (monitor.EggProfile, map[string]interface{}) {
	eggID := strings.TrimSpace(entry.EggName())
	profilePath := monitor.EggProfilePath(eggID)
	var (
		prof       monitor.EggProfile
		profileErr error
	)
	// ①（2026-09-19）：**现读盘上档案**（唯一读入口：eggProfileFreshLocked —— 读成功才回写缓存）。
	// 为什么必须是现读而不是读缓存：档案是盘上的**事实**，而重标定/人工修正都发生在盘上；
	// 拿一份内存里的旧副本放行，就是「闸门按旧 peak 放行」（真机现象的形态）。
	if profilePath == "" {
		profileErr = fmt.Errorf("卵名拿不到，实测档案路径算不出来")
	} else {
		prof, profileErr = m.eggProfileFreshLocked(eggID)
	}
	if profileErr == nil {
		return prof, nil
	}
	// 纯函式裁决：档案无效 ⇒ 一律不放行（理由以它为准，口径与 P4 闸门同源）
	dec := monitor.CanHatchWithProfile(false, 0, 0, monitor.EggProfile{})
	detail := fmt.Sprintf("%s（档案=%s：%v）", dec.Reason, profilePath, profileErr)
	log.Printf("[backend] ✗ 拒孵 %s（实测档案闸门）：%s", modelName, detail)
	return monitor.EggProfile{}, errResponse(507, "no measured profile", detail)
}

func (m *Manager) hatchGateLocked(modelName string, entry *registry.ModelEntry) (monitor.EggProfile, map[string]interface{}) {
	prof, reject := m.profileGateLocked(modelName, entry)
	if reject != nil {
		return prof, reject
	}
	gttAvail, memAvail, acctErr := hatchGateRead()
	if acctErr != nil {
		detail := fmt.Sprintf("闸门两账读不到，拒孵（fail-closed：算不出就不装）：%v", acctErr)
		log.Printf("[backend] ✗ 拒孵 %s（孵化闸门）：%s", modelName, detail)
		return monitor.EggProfile{}, errResponse(507, "hatch gate unreadable", detail)
	}

	if res := monitor.CanHatchWithProfile(true, gttAvail, memAvail, prof); !res.Ok {
		detail := fmt.Sprintf("%s（GTT 可用 %.1f GB / 内存可用 %.1f GB；实测档案 peak_gtt=%.1f GB peak_mem=%.1f GB）",
			res.Reason, gttAvail, memAvail, prof.PeakGttGb, prof.PeakMemGb)
		log.Printf("[backend] ✗ 拒孵 %s（双闸门未过）：%s", modelName, detail)
		return monitor.EggProfile{}, errResponse(507, "insufficient memory", detail)
	}
	log.Printf("[backend] 双闸门通过: %s（GTT 可用 %.1f GB / 内存可用 %.1f GB；档案 peak_gtt=%.1f GB peak_mem=%.1f GB）",
		modelName, gttAvail, memAvail, prof.PeakGttGb, prof.PeakMemGb)
	return prof, nil
}

// ── 孵化路径（开关开时 doStart 走这里）──────────────────────────────────────

// hatchStartLocked 孵化一枚卵：映射声明 → 起单元 → 既有就绪判据 → 核封闭性。
// 与裸 exec 路径的分工：本函数只负责「起 / 等 / 核」，**收卵**在 stopSubproc / stopVictimProcess
// （按 sp.Unit 分派）。调用方需持锁（端口与子进程状态都在同一临界区里定，与裸 exec 路径一致）。
//
// ★ GAP-20261018-15：**长耗时那一段（蛋展开 ＋ 声明映射）在锁外执行**。
//
//	首次展开一枚 113 GB 的蛋在 edge-node 实测 471 s；此前这一段整个跑在 m.mu 里 ⇒ 那 471 s 内
//	`/eggs`、`/status`、心跳全部拿不到锁，主控的装载判据「探不到就按超时判红」——而模型其实
//	是起得来的（复孵 38 s 那次就判绿）。现在的分工：
//
//	  ① 锁内：登记占位（sp / port / loading）—— 在 doStart 里，本函数进入前已完成；
//	  ② 锁外：展开（逐段进度写进 sp.expand*，观测面读得到 expanding ＋ 字节数）＋ 声明映射；
//	  ③ 锁内：核占位仍在（防装载期间被 Stop/淘汰收走）→ 校验 → 起单元 → 就绪判据 → 封闭性核验。
//
//	锁只包「登记 / 原子换入」那两小段 ⇒ 展开多慢都不会让只读面僵住。
func (m *Manager) hatchStartLocked(modelName string, entry *registry.ModelEntry, sp *subproc, port int, profile monitor.EggProfile) (map[string]interface{}, error) {
	// ── ② 锁外：展开 ＋ 声明映射（本函数唯一的长耗时段）──────────────────────────
	// 展开进度逐段回来 ⇒ 记到 sp 上（自己的锁，极短），/eggs 的 `expand` 因此有真读数。
	m.mu.Unlock()
	spec, err := hatchSpecBuild(entry, EngineImplOf(entry), port, profile, func(p eggpkg.ExpandProgress) {
		m.noteExpandProgress(modelName, sp, p)
	})
	m.mu.Lock()
	if hatchRegLockedHook != nil {
		hatchRegLockedHook() // 单测用：证明「登记/起单元这一段是持锁的」（生产恒 nil）
	}
	// 占位核验（缺陷 19 的同一精神）：展开那几百秒里，Stop / 五档淘汰 / 同名冲突都可能把这枚
	// 占位收走；此时**绝不能**继续起单元 —— 否则又造一个没人记账的孤儿单元。
	if cur, ok := m.procs[modelName]; !ok || cur != sp {
		clearExpandProgress(sp)
		log.Printf("[backend] 装载中止 %s：展开期间占位条目已被收走（stop/淘汰/同名冲突）⇒ 不起单元", modelName)
		return errResponse(503, "load cancelled", "装载期间该卵的占位条目被收走（stop / 淘汰 / 同名冲突）—— 未起任何单元"), nil
	}
	clearExpandProgress(sp)
	if err != nil {
		log.Printf("[backend] ✗ 拒孵 %s：孵化声明映射不出来：%v", modelName, err)
		sp.state = StateCrashed
		delete(m.procs, modelName)
		return errResponse(502, "hatch spec unavailable", err.Error()), nil
	}
	// 声明校验（schema_version / 引擎路径 / 权重 / 档案）——认不得就报错，**不回退**裸 exec（§6.8.4）
	if err := spec.Validate(); err != nil {
		log.Printf("[backend] ✗ 拒孵 %s：孵化声明校验不过：%v", modelName, err)
		sp.state = StateCrashed
		delete(m.procs, modelName)
		return errResponse(502, "hatch spec rejected", err.Error()), nil
	}
	// GAP-20260926-01：孵化路径的真 argv（空间内引擎可执行 + 参数）也记到卵上，供 /eggs 机读。
	sp.engineArgv = engineArgvOf(spec.EnginePathInSpace, spec.EngineArgs)

	h := m.hatcherImpl()
	unit, err := h.Hatch(context.Background(), spec)
	if err != nil {
		log.Printf("[backend] 孵化失败: model=%s unit=%s: %v", modelName, unit, err)
		sp.state = StateCrashed
		// 缺陷 19（2026-09-15）：孵化失败**不得**把占位条目留在账本里。
		// 原来只置 crashed 不删 ⇒ 幻影条目（Unit 空）留在 m.procs 里；下一次同名 /load 更会
		// 用幻影覆盖真卵条目 ⇒ 真单元失去记账成孤儿（占显存、/eggs 失真）。
		delete(m.procs, modelName)
		return errResponse(500, "failed to start backend", err.Error()), nil
	}
	sp.Unit = unit
	sp.eggMounted = spec.EggMountMode // v3 直挂：收卵时要卸挂载
	log.Printf("[backend] 孵化单元已建: model=%s unit=%s port=%d 权重=%s 引擎=%s 工作目录=%s（空间内）可写绑定=%v",
		modelName, unit, port, spec.WeightPath, spec.EnginePathInSpace, spec.WorkDir, spec.ExtraRWBinds)

	// 就绪：沿用既有判据（§7.4 两层——端口/健康检查 + 一次真实生成的功能预检），不新造一套
	if err := m.waitForReady(sp); err != nil {
		log.Printf("[backend] 孵化后健康检查失败: %v", err)
		m.stopSubproc(sp)
		sp.state = StateCrashed
		return errResponse(500, "health check failed", err.Error()), nil
	}
	// ★ 2026-11-05（fail-closed）：孵化单元在 ready 之前回读「端口监听者」并做归属核对。
	//   孵化单元的引擎命令来自蛋内声明，真 argv 不一定带 `-m`（MLX / 包装脚本），
	//   所以这一面核对的是「端口归属本单元的那一枚进程」；拿不到证据 ⇒ 收卵、不置 ready。
	if owner, verr := verifyListenerOwner(modelName, port); verr != nil {
		log.Printf("[backend] ✗ 端口归属核对未通过（孵化）: %v", verr)
		m.stopSubproc(sp)
		sp.state = StateCrashed
		delete(m.procs, modelName)
		return errResponse(502, "weight identity mismatch", verr.Error()), nil
	} else {
		log.Printf("[backend] ✓ 孵化单元端口归属核对通过: model=%s port=%d pid=%d", modelName, port, owner)
	}
	if probeErr := probeReadyFor(entry, modelName, port, ""); probeErr != nil {
		log.Printf("[backend] 功能预检未通过（孵化）: model=%s port=%d unit=%s: %v", modelName, port, unit, probeErr)
		m.stopSubproc(sp)
		sp.state = StateCrashed
		delete(m.procs, modelName)
		return errResponse(502, "model unusable after load (functional probe failed)", probeErr.Error()), nil
	}

	// §6.9：孵化后**运行时核验**封闭性（读 /proc/<pid>/mountinfo，不以单元状态为凭）。
	// **三态分级**（Mr2109 2026-09-15 拍）：
	//   - 实读且不符 ⇒ 立刻**收卵 + 拒孵**（下面这一段），绝不继续对外服务；
	//   - 读不到     ⇒ 告警 + 在观测面标出（enclosure_verified=false + note），**不拒服务**；
	//   - 通过       ⇒ enclosure_verified=true。
	est, note, enginePID := m.verifyEnclosure(sp, spec.WeightFiles)
	sp.enclosureVerified = est == enclosureVerified
	sp.enclosureNote = note
	// 茧壁批 1（§4.2 等级 / §六 判据 8）：同一次核验同时产出**两字段等级声明**。
	// expected 取**卵档案的申报**（同一枚卵的档案里那一格；v1/未申报 ⇒ 如实留空，不回落成实测值），
	// observed 取本次实读；放行清单在批 1 尚无来源 ⇒ 如实缺席（不编一份出来）。
	sp.enclosure = enclosureVerdictOf(profile.EnclosureExpected(), est, note, time.Now())
	// 缺陷 14：孵化路径的观测面要用这个 pid（给 unit/gtt、并把自己孵的卵从「外部占用」里排除）
	if sp != nil && enginePID > 0 {
		sp.enginePID = enginePID
	}
	if est == enclosureMismatch {
		log.Printf("[backend] ✗ 收卵 + 拒孵 %s（封闭性核验不符）: unit=%s %s", modelName, unit, note)
		m.stopSubproc(sp) // 收卵（sp.Unit 非空 ⇒ 走 Hatcher.Collect，幂等）
		sp.state = StateCrashed
		delete(m.procs, modelName)
		return errResponse(502, "enclosure verification failed",
			fmt.Sprintf("封闭空间核验不符，已收卵、不对外服务：%s", note)), nil
	}

	sp.failCnt = 0
	sp.state = StateReady
	log.Printf("[backend] 后端就绪（孵化路径）: unit=%s port=%d model=%s 封闭性=%s", unit, port, modelName, sp.enclosureNote)
	return okResponse(modelName, entry.Backend, port), nil
}

// enclosureState 封闭性核验的三种结局（**三态，不许压成一个布尔**）。
//
// 为什么必须分开（§6.9「静默失效不得当凭据」）：「没读到证据」与「读到反证」是两回事 ——
// 前者只能说「不知道」，后者是「确知没生效」。把两者混成一个 false 会得出「都在告警，大概没事」，
// 而把「没读到」当「通过」则是本项目明令禁止的静默失效。
type enclosureState int

const (
	// enclosureVerified 实读 mountinfo 且判定通过。
	enclosureVerified enclosureState = iota
	// enclosureUnreadable 拿不到 pid / 读不到 mountinfo / 解析不了 ⇒ 告警 + 观测面标出，
	// **不拒服务**（卵照常对外服务，但它那条「已核验」的宣称不成立）。
	enclosureUnreadable
	// enclosureMismatch 实读且判定不符 ⇒ **收卵 + 拒孵**（对外不服务）。
	enclosureMismatch
)

// enclosureVerdictOf 把「三态核验结局」升成茧壁的等级声明（§4.2 四级 / §六 判据 8）。
//
// 证据口径（Judge 的输入必须是**外部实读**的证据，不许拿单元状态或声明当证据）：
//
//	① 读不到 mountinfo（enclosureUnreadable）⇒ Read=false ⇒ observed=`unverified`
//	   —— 独立一级：**既不作拒绝，也不作 `enclosed.*`**；
//	② 实读通过（enclosureVerified，七项判据全过）⇒ MountIsolated=true ⇒ observed=`enclosed.kernel`
//	   （视图级：宿主权重树 / 数据目录在空间内看不见 + /proc 是新的 ⇒ 判据 2 的形态）；
//	③ 实读不符（enclosureMismatch）⇒ Read=true 但没有任何封闭项成立 ⇒ observed=`none`
//	   （该卵正常已被收卵 + 拒孵，不会出现在观测面里；这里仍如实给结论，不留给"没结论"的缝）。
//
// expected 取自**卵档案的申报**（调用方传 profile.EnclosureExpected()）：v1 旧档案 / 未申报 ⇒ 空串
// ⇒ 如实呈现「未申报」，**不许**回落到实测值。放行清单（allowlist）在批 1 还没有可信来源
// （配方声明里尚无这一项）⇒ 传 nil 如实缺席，等批 2' 的茧壁外壳产出，**不在这里编一份**。
//
// 留痕（note）以核验现场那句话为准（含七项实测值）：Judge 的判词只在有话说时**前置**——
// 现场证据不可被一句结论替换掉（§6.9：留痕要能复盘）。
func enclosureVerdictOf(expected enclosure.Level, est enclosureState, note string, at time.Time) *enclosure.Verdict {
	ev := enclosure.Evidence{Read: est != enclosureUnreadable}
	if est == enclosureVerified {
		// 只有实读通过才算得上"视图级证据"；读不到与不符都不许走到这里（无证据永不给 enclosed.*）。
		ev.MountIsolated = true
	}
	v := enclosure.Judge(expected, ev, nil, at)
	switch {
	case note == "":
	case v.Note == "":
		v.Note = note
	default:
		v.Note = v.Note + "；" + note
	}
	return &v
}

// verifyEnclosure 孵化后的封闭性核验（§6.9 硬要求）。
//
// 三种结局都如实记账，绝不混为一谈（§6.9 第 3 条：配置「被接受」与「生效」是两件事）：
//  1. **实读且不符**（拿到 mountinfo，判定不满足：/models 不是只读、宿主路径在空间内可见、
//     /work 或 /kvdisk 不是 rw…）⇒ enclosureMismatch：由调用方**收卵 + 拒孵**；
//  2. **读不到**（拿不到 pid / pid 已死 / 读不到或解析不了 mountinfo）⇒ enclosureUnreadable：
//     **不拒服务**，但必须**在观测面标出来**（enclosure_verified=false + enclosure_note）；
//  3. **通过** ⇒ enclosureVerified（观测面 enclosure_verified=true）。
//
// 为什么「读不到」也要上观测面、而不只是打日志：本项目硬要求「静默失效不得当凭据」（§6.9）——
// 声称隔离生效却读不到证据，必须是一个**看得见**的状态；日志会被冲掉、也没人翻。
//
// 返回 (状态, 一句话留痕)：留痕原样进观测面的 enclosure_note（错误信息里也会带上同一句话）。
// verifyEnclosure 孵化后运行时核验封闭性（§6.9，三态）。
//
// 第三个返回值 = **实读到的空间内引擎进程 pid**（0 = 没读到）。孵化路径 sp.proc 恒 nil，
// 观测面要靠它给 unit/gtt 与「排除本端自己孵的卵」（缺陷 14，真机实测：不加这一支，
// external_occupancy[] 会把本端自己孵的卵误报成外部占用者）。
func (m *Manager) verifyEnclosure(sp *subproc, declaredWeightFiles []string) (enclosureState, string, int) {
	unit := ""
	if sp != nil {
		unit = sp.Unit
	}
	h := m.hatcherImpl()
	pid, err := h.MainPID(context.Background(), unit)
	if err != nil || pid <= 0 {
		note := fmt.Sprintf("未核验：拿不到引擎 pid（unit=%s）：%v", unit, err)
		log.Printf("[backend] ⚠ 封闭性核验未执行: %s —— §6.9：未核验不等于通过（本卵照常服务，但「已核验」不成立）", note)
		return enclosureUnreadable, note, 0
	}
	rep, err := h.VerifyEnclosureDeclared(pid, declaredWeightFiles)
	if err != nil {
		note := fmt.Sprintf("未核验：读不到 pid=%d 的 mountinfo：%v", pid, err)
		log.Printf("[backend] ⚠ 封闭性核验未执行: unit=%s %s —— §6.9：未核验不等于通过（本卵照常服务，但「已核验」不成立）",
			unit, note)
		return enclosureUnreadable, note, 0
	}
	if rep.Enclosed() {
		note := rep.String()
		log.Printf("[backend] 封闭性核验通过: unit=%s pid=%d %s", unit, pid, note)
		return enclosureVerified, note, rep.PID
	}
	note := fmt.Sprintf("核验不符：%s（%s）", strings.Join(rep.Failures(), "；"), rep)
	log.Printf("[backend] ✗ 封闭性核验**未通过**（§6.9 静默失效形态）: unit=%s pid=%d %s —— 收卵 + 拒孵", unit, pid, note)
	return enclosureMismatch, note, rep.PID
}

// ── 收卵（开关开时走孵化器 Collect；开关关时 sp.Unit 恒空 ⇒ 走既有句柄路径）──────

// collectUnit 收卵：停单元（幂等；systemctl --user stop）。
// 幂等语义在 hatch 包（二次停视为成功）；这里只如实记日志——收不掉必须留痕。
//
// 收完**再问一次**单元是否真在跑（单元状态不是凭据、退出码也不是，§6.9 同一精神：
// 「命令成功返回」只说明命令跑完了）——它还在跑就必须留痕，不许把「停命令成功」当「收干净了」。
func (m *Manager) collectUnit(unit string) {
	if strings.TrimSpace(unit) == "" {
		return
	}
	h := m.hatcherImpl()
	ctx := context.Background()
	if err := h.Collect(ctx, unit); err != nil {
		log.Printf("[backend] 收卵失败: unit=%s: %v", unit, err)
		return
	}
	if active, err := h.Active(ctx, unit); err == nil && active {
		log.Printf("[backend] ⚠ 收卵后单元仍在跑: unit=%s —— §6.9：Collect 报成功不等于收干净了", unit)
		return
	}
	log.Printf("[backend] 收卵完成: unit=%s", unit)
}

// TODO（批 2 未接，如实记）：
//   - 虫须钩子（OnHatch / OnCollect / MaybeCollect）未接：backend 拿不到 server.NewAgent 持有的
//     *monitor.VitalsRecorder（Manager 无该字段）⇒ 需要 server 侧把实例交给 backend（如 SetVitals）
//     才能接「孵化前后各取一次体征」；本批不擅自加一个没人调用的 setter。
//   - 收卵后的 GTT 归零校验（§8.5）同理：需要虫须实例 + 逐进程归因，归 P4 观测面接线。
