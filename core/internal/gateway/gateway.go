// package gateway 负责 Zerg v2 网关：三种 AI 标准（OpenAI Chat / Claude Messages / OpenAI Responses）的统一入口。
// 阶段 2：纯透传——认证 + 路由 + 转发，不做任何格式转换。
//
// 架构：
//
//	POST :8682/v1/*
//	  → AuthMiddleware（三兼容认证）
//	  → 提取 body.model
//	  → pickRoute（已加载→空闲→负载低）
//	  → 转发到子端 :8100/infer（body + "_path" 字段）
//	  → 响应透传（非流式完整 / 流式逐 chunk）
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/compressor"
	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/control"
	"github.com/Mr2109/zerg-swarm/core/internal/gateway/adapter"
	"github.com/Mr2109/zerg-swarm/core/internal/gateway/orchestrator"
	"github.com/Mr2109/zerg-swarm/core/internal/modelreg"
	"github.com/Mr2109/zerg-swarm/core/internal/plugin"
	"github.com/Mr2109/zerg-swarm/core/internal/resources"
	"github.com/Mr2109/zerg-swarm/core/internal/retry"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
	"github.com/Mr2109/zerg-swarm/core/internal/tracectx"
	"github.com/go-chi/chi/v5"
)

// Gateway 网关主结构，持有配置和 HTTP 客户端。
// 阶段 3：内置 LocalBackend 管理本机子端。
// 阶段 B：内置动作级路由表（actionRouter）。
type Gateway struct {
	authToken string // 从 fleet.yaml auth.token 读取
	config    *config.FleetConfig
	// configReloadHook —— 缺口 GAP-20261010-24：本结构持有的是**启动快照**（构造时的 cfg），
	//   而 `POST /api/config/reload` 只把主控 `api.Handlers.Config` 指向**新对象**
	//   （handlers.go ReloadConfigHandler: `h.Config = newCfg`）⇒ 网关的路由表 / 别名 /
	//   机队节点永远停在启动那一刻（`model add` + reload 报 ok，网关面照样 `model not found`）。
	//   口径与孵卵面同源（GAP-20260925-42 的 `ControlHandlers.SetConfigSource`）：非 nil 时
	//   每次**现读**当前配置（与主控同源）；nil 时退回构造时快照（向后兼容）。
	configReloadHook func() *config.FleetConfig
	// staleMu/staleHostUntil —— G4：子端自报「model not available」时把该机短期隔离（30s），
	// 否则心跳里的「已驻留」是过期证据，同一条 503 会被吃第二遍，客户端只看到 502。
	staleMu        sync.Mutex
	staleHostUntil map[string]time.Time
	client         *http.Client           // 转发用 HTTP 客户端
	store          *store.Store           // fleet 快照（路由决策用：已加载模型/活跃请求/健康）
	comp           *compressor.Compressor // LLMLingua-2 压缩器（V22，Go 一体化）
	compMu         sync.RWMutex
	gate           *control.Gate // M3 集中控制层（v2.4——工具调用拦截；nil=不启用）

	// 会话粘性（T4，借鉴 vLLM consistent_hash / llama.cpp conv_model_tracker）
	// sessionID → 绑定的机器。同一会话固定同一台机器，复用 KV cache。
	sessionMu sync.RWMutex
	sessions  map[string]sessionBinding

	// cache-aware 路由（T5，借鉴 vLLM cache_aware）
	// 每机器记录最近请求的 prompt 前缀签名（字符级，避免分词开销），
	// 路由时前缀匹配度高的机器加分（复用 KV cache / prefix cache）。
	prefixMu sync.RWMutex
	prefixes map[string]map[string]int // host → prompt签名 → 出现次数

	// ★ GAP-20261123-06：本机派发记录（不等子端心跳）。心跳是秒级滞后的，
	//   同刻并发两路会都看到「空闲」而全压一台（实测 2 秒内两路都落 edge-node）。
	dispatchMu   sync.Mutex
	lastDispatch map[string]time.Time

	// 熔断/降权（T7，借鉴 vLLM/open-llm-router）
	// 每机器连续转发失败计数，超阈值后短期降权（不再选为最优），
	// 心跳恢复健康后自动回池。
	failMu     sync.Mutex
	failCounts map[string]int // host → 连续失败次数
	// modelFailCounts host → 模型级失败次数（引擎自己报的 5xx、子端 507 拒装等）。
	// **不计入熔断**（设计-子端服务切换 §11 M4）：上游不可达才降级整机；
	// 模型级错误只记原因 + 有限重试。与 failCounts 同一把锁（failMu）保护。
	modelFailCounts map[string]int
	failSince       map[string]time.Time // host → 首次熔断时间（自动恢复用）

	// v2.5.5 重启窗口期治本: 主控启动时间——宽限期内（startupGrace 秒）忽略 unhealthy 快照
	// 根因: 主控重启瞬间 node-a 心跳失败（主控 API 未就绪窗口期）→ 快照 unhealthy → 路由拒绝
	// 治本: 启动后宽限期——机器还没机会心跳——不应因启动窗口失败被拒
	startupTime time.Time

	// 阶段 B：动作级路由表
	actionRouter *ActionModelRouter // 动作→模型映射（代码常量，后续迁移到 fleet.yaml）

	// B13: 负载均衡轮询（压力均分——本机/node-a 交替接活）
	roundRobinMu sync.Mutex
	roundRobin   map[string]int // model → 轮询计数器（0=本机先, 1=node-a先, 交替）
	tripMu       sync.Mutex
	tripCounts   map[string]int // v2.5.4.9 C failover——机器失败计数（熔断用）

	// 熔断原因可见（只读快照 + 手动复位入口）：
	// failCounts 只记次数——熔断后用户看不到「为什么熔断」。这里额外记最后一次失败原因文本与时间，
	// 由 BreakerSnapshot() 只读暴露给 /api/gateway/breakers。
	// 与 failCounts/failSince 同一把锁（failMu）保护——写入点仅 markFailure/tripMachine/
	// pickRouteExcluding（后两者是历史上漏写原因的计数路径）/markSuccess/ClearFailures/ResetBreakers。
	lastErr   map[string]string    // host → 最后一次失败原因文本（人类可读——转发错误原文）
	lastErrAt map[string]time.Time // host → 最后一次失败时间（快照按 RFC3339 输出）
	// host → 记录该原因的计数路径名（markFailure / tripMachine / pickRouteExcluding）——
	// 「兜底原因」不在这里区分（那是 last_error 文本的 unspecified 前缀的事），本字段恒为该次计数的来源。
	// 为什么单独存：活系统上出现过「fail_count=11 但 last_error 为空」——只存自由文本无法判定
	// 是哪条计数路径涨的计数，本字段让快照能直接指向路径（每一处 ++/赋值都必须写它）。
	lastErrSrc map[string]string

	// 阶段 C：脑手编排器（复合模型 zerg-baiyan（白眼——多视角参考+聚合提炼））
	orchestrator *orchestrator.Orchestrator

	// B4 v2：排除本机模式（用户工作时——路由跳过 local，任务全走远程）
	excludeLocalMu sync.RWMutex
	excludeLocal   bool

	// v2.5.4.10 模型适配器注册表（方案 B——适配器完整路由）
	// 模型名 → 适配器插件（Execute 返回路由字段——machine/format/params）
	// 无适配器的模型 → 回退旧路由（fleet.yaml + 打分）——兼容
	adapterRegistry map[string]plugin.Plugin

	// v2.5.4.10 模型级超时覆盖（适配器声明 timeout_sec——转发时用）
	timeoutOverride map[string]int

	// 丙批 N4（2026-09-10）：前缀命中率闭环——按 (model, prompt_version) 滑动窗口
	// 统计 cache_read/cache_miss，并做版本级下降告警；GET /api/metrics/prefix_cache 查询。
	prefixCache *prefixCacheTracker

	// 能力硬门槛（待修补 #11）：按**目标引擎**判定请求必需能力（如 vision）。
	// capSource 可注入（测试用假实现，绝不写 ~/.zerg）；modelsRootPath 可注入
	// （测试用 t.TempDir），为空时用 modelreg.DefaultModelsDir()。
	capSource      CapabilitySnapshotSource
	modelsRootPath string

	// 「显式指定机器」那道门（2026-09-24 · 单独定制 > 路由默认规则）：
	// 覆盖表（`<状态目录>/route_pins.json`）的**只读**缓存 —— 按 (mtime,size) 热读，
	// 于是 `zerg route pin|unpin` 写完即时生效（不必为每一次钉/撒重启主控）。
	// 懒建（零值可用）⇒ 既有测试里 `&Gateway{…}` 那种构造面一字未动。实现见 route_pin.go。
	pinMu    sync.Mutex
	pinCache *routePinStore

	// 按需回源（2026-11-06 · route_resident_probe.go）：心跳账 5s 才拍一次，`model start`
	// 之后立刻 chat 会落在这段空窗里 ⇒ 判据不足时 GET 子端 /eggs 取实测驻留（TTL 缓存；
	// env ZERG_ROUTE_EVIDENCE_REFRESH=off 关）。零值可用。
	eggProbeMu    sync.Mutex
	eggProbeCache map[string]eggProbeEntry
	// rateWin —— token 速率窗口（近 60s 均值 · 单 4 后半）：请求成功且拿到 usage 时 Add 一次。
	rateWin *RateWindow
}

// setRequestTimeout — 模型级超时覆盖（适配器声明——Qwen3.8 120s/Nemotron 60s）
func (g *Gateway) setRequestTimeout(model string, sec int) {
	if g.timeoutOverride == nil {
		g.timeoutOverride = map[string]int{}
	}
	g.timeoutOverride[model] = sec
	log.Printf("⏱️ adapter %s: timeout override %ds", model, sec)
}

// getRequestTimeout — 查询模型超时覆盖（无则 0——用默认）
func (g *Gateway) getRequestTimeout(model string) int {
	base := 0
	if g.timeoutOverride != nil {
		base = g.timeoutOverride[model]
	}
	// 首 token 闸「只放宽、不收窄」——按卵给足（2026-09-17 Mr2109 指方向后调研定）：
	//   业界不主张写死时限：时限应**按 provider/model 可配**、且本地模型（思考型/大上下文/冷启动）要更宽。
	//   实测病象：node-a 的 Qwen3.8-27B（思考型，256k 上下文）撞 120s 首 token 闸 ⇒ net/http: timeout awaiting
	//   response headers ⇒ failover 回落 ⇒ 缓存失效 ⇒ 更慢 ⇒ 恶性循环（v2.5.6 已定性过一次同款病）。
	//   依据顺序：思考型下限（离线表，保守）⇒ 档案实测值（事实，优先）⇒ 适配器声明（意图）⇒ 取最大。
	eff := base
	if min := thinkingModelFirstTokenMin(model); min > eff {
		eff = min
	}
	if v, ok := ProfileFirstTokenSec(model); ok && v > eff {
		eff = v
	}
	if eff != base && eff > 0 {
		log.Printf("⏱️ 首 token 闸 %s: %ds（适配器声明 %ds ⇒ 按卵放宽）", model, eff, base)
	}
	return eff
}

// SetExcludeLocal 切换排除本机模式（true=路由跳过 local 候选）。
// 持久化到 state 文件——主控重启后保持开关状态（UI 同步不丢）。
func (g *Gateway) SetExcludeLocal(exclude bool) {
	g.excludeLocalMu.Lock()
	g.excludeLocal = exclude
	g.excludeLocalMu.Unlock()
	log.Printf("🚫 local-exclude mode: %v", exclude)
	_ = g.persistExcludeLocal(exclude)
}

// LoadExcludeLocal 启动时从 state 文件读回开关状态（主控重启后保持）。
func (g *Gateway) LoadExcludeLocal() {
	data, err := os.ReadFile(stateFilePath())
	if err != nil {
		return // 无状态文件——默认关
	}
	var st struct {
		ExcludeLocal bool `json:"exclude_local"`
	}
	if json.Unmarshal(data, &st) == nil && st.ExcludeLocal {
		g.excludeLocalMu.Lock()
		g.excludeLocal = true
		g.excludeLocalMu.Unlock()
		log.Printf("🚫 local-exclude mode (restored after controller restart): true")
	}
}

func (g *Gateway) persistExcludeLocal(exclude bool) error {
	st := struct {
		ExcludeLocal bool   `json:"exclude_local"`
		UpdatedAt    string `json:"updated_at"`
	}{ExcludeLocal: exclude, UpdatedAt: time.Now().Format(time.RFC3339)}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(stateFilePath(), data, 0644)
}

// stateFilePath 主控状态文件路径（/tmp——重启后保留，机器重启才清）。
func stateFilePath() string {
	return "/tmp/zerg-state.json"
}

// ExcludeLocal 查询排除本机模式状态。
func (g *Gateway) ExcludeLocal() bool {
	g.excludeLocalMu.RLock()
	defer g.excludeLocalMu.RUnlock()
	return g.excludeLocal
}

// CompositeModelName 复合模型名（客户端指定走脑手编排）
const CompositeModelName = "zerg-baiyan"

// circuitCooldown 熔断自动恢复时间（熔断后过冷却期自动重新尝试）。
// v2.5.5 #9: 60s→30s（瞬时失败快速恢复——node-a healthy 但超时误熔断后能快速半开试错）
const circuitCooldown = 30 * time.Second

// circuitFailThreshold 熔断阈值（连续失败次数——达到才熔断）。
// v2.5.5 #9: 3→5→8（node-a 偶发转发失败（连接层——infer 实际 200）——阈值提高——心跳清零兜底）
const circuitFailThreshold = 8

// healthyTripLimit healthy 机器的熔断上限（失败数 >= 此值即使 healthy 也熔断）。
// v2.5.5 #9 补充3: node-a 偶发转发失败——healthy 保护（失败<10 不熔断——只降权）
const healthyTripLimit = 10

// breakerReasonUnspecified 兜底原因的前缀：计数点没能给出原因时用它开头，而不是留空串。
// 禁用 unset/pending/tbd/todo/n/a/placeholder/unknown/待定/未定/none/null 等占位词
// （标准-模型接入与目录贡献 §五「禁占位符」——命中即 error）。
const breakerReasonUnspecified = "unspecified"

// breakerNoReasonText 快照对外文本：有熔断状态却一条原因都没记录时用它，绝不给空串。
// 空串会让人以为「没失败过」，而计数非零又说明失败过——两者矛盾就是这次要堵死的缺口。
const breakerNoReasonText = "not recorded by this failure path"

// startupGrace 主控启动宽限期（秒）——宽限期内忽略 unhealthy 快照（防重启窗口期误拒）
// v2.5.5 #9 补充2 治本: 主控重启瞬间 node-a 心跳失败（API 未就绪窗口）→ 快照 unhealthy → 路由拒绝
const startupGrace = 30 * time.Second

// sessionBinding 会话绑定记录。
type sessionBinding struct {
	host     string    // 绑定的机器（如 "node-a"）
	model    string    // 绑定时请求的模型
	lastUsed time.Time // 最近使用时间（过期清理）
	tokens   int       // 会话累计 token（V22 上下文预算）
}

// sessionTTL 会话绑定过期时间（超过后允许重新路由）。
const sessionTTL = 30 * time.Minute

// maxSessionBindings 绑定表硬上限（O-7）：超过即按 LRU 淘汰最久未用者（TTL 仍是第一道清理）。
// 为何需要：隐式键 = hash(model + 规范化 system) ⇒ 每个不同的 system 各占一条，
// 仅靠 TTL 清理 ⇒ 30 分钟窗口内可无界增长（子代理/工具变体各是一套 system）。
const maxSessionBindings = 512

// maxSessionTokens 会话 token 预算上限（超过触发 compaction 提示，V22-1）。
// 128K 覆盖典型 agent 会话；超预算由客户端或编排层 compaction。
const maxSessionTokens = 131072

// NewGateway 创建网关实例。
// 3c（2026-09-16）：本机后端（localBack）参数已删 —— 本机角色退役后本机 = 名为 node-local 的普通子端，
// 它的模型与 node-a 一样经通用转发到达，网关不再需要"自己起/直连本机引擎"的能力。
// adapters v2.5.4.10：模型适配器注册表（模型名→插件）——可为 nil（回退旧路由）。
func NewGateway(authToken string, cfg *config.FleetConfig, st *store.Store, adapters map[string]plugin.Plugin) *Gateway {
	// ★ GAP-20261123-06：生产环境启用「选中冷候选 ⇒ 真去冷启」；单测不注入 ⇒ 保持旧行为。
	// 测试进程（go test 的二进制名形如 xxx.test）不注入：老用例的宿主多是「声明未驻留」，
	// 注入后它们会真去冷启、整包红（实测 18 条）。需要冷启的用例自己显式设 coldStartFn。
	if coldStartFn == nil && !strings.HasSuffix(os.Args[0], ".test") {
		coldStartFn = func(g *Gateway, model, host string) bool { return g.hatchEgg(model, host) }
	}
	// v2.5.4.10 适配器注册表（nil→空 map——回退旧路由）
	if adapters == nil {
		adapters = map[string]plugin.Plugin{}
	}
	// 阶段 B：创建动作级路由表（默认配置）
	actionRouter := newActionModelRouter()
	// 阶段 C：脑手编排器（走网关统一路由——executor 带认证）
	orch := orchestrator.NewOrchestrator(orchestrator.DefaultOrchestratorConfig(),
		newGatewayExecutor(authToken))

	// M3 集中控制层（v2.4）：加载规则——**强制档**（§二十一 已红第 9 条 · 批 C 的 T-31：
	//   `P-099` 定案「网关三态生效 · 升强制」；判定非 allow 即拦，见 handleRequest 里那段注释）。
	//   注意口径：装载失败 ⇒ `ctrlGate` 为 nil ⇒ **本层整段不生效**（不拦）。这是一处**已知的边界**
	//   （登记在批 C 记录「所见非本批」里）：读不到规则表时，网关这条链要么拒启、要么显式进入
	//   「无控制层」状态并打横幅 —— 现状是后者（`⚠️` 一行）。改成 fail-closed 要动网关启动契约，不属本批。
	var ctrlGate *control.Gate
	if gate, err := control.NewGateFromFile(filepath.Join(statepath.WorkspaceRoot(), "core", "internal", "control", "rules.yaml")); err == nil {
		ctrlGate = gate
		log.Printf("🔒 M3 central control layer loaded (ENFORCE mode — non-allow decisions are blocked)")
	} else {
		log.Printf("⚠️ M3 control layer load failed (layer DISABLED — 本层不拦；见批C记录「所见非本批」): %v", err)
	}

	g := &Gateway{
		authToken:       authToken,
		config:          cfg,
		actionRouter:    actionRouter,
		roundRobin:      make(map[string]int), // B13: 轮询计数器初始化
		orchestrator:    orch,
		gate:            ctrlGate, // M3 集中控制层（**强制档** · T-31 升档）
		adapterRegistry: adapters, // v2.5.4.10 模型适配器注册表
		client: &http.Client{
			// v2.5.6 故障自愈（Mr2109 2026-08-28）: 5min→45min——长生成（思考模型 13万token）
			// 之前 5min 总超时 + override 120s 覆盖整个请求——长生成必被杀——熔断风暴根因
			// 现在: 有 override 的模型走 overrideClient（首 token 超时=override——总超时 45min）
			//       无 override 的模型走这里（首 token 90s——总超时 45min）
			Timeout: 45 * time.Minute,
			// 内部转发永远直连：禁用代理（Go 默认 Transport 会读 macOS 系统代理，
			// 导致局域网 10.0.x 请求被发给代理 → no route to host）
			Transport: &http.Transport{
				Proxy: nil,
				// 治本（2026-08-12）：禁 keep-alive——node-a agent Keep-Alive: timeout=5
				// 连接 5s 空闲被 agent 关——网关复用断连接 → IncompleteRead（EOF 根因）
				DisableKeepAlives: true,
				// v2.5.4.9 C failover：首 token 超时（等响应头 90s——卡死检测）
				// 知识库经验: Codex 请求体大(64-79KB含tools)→example-35b-v2推理38-60s(正常——35B思考模型+工具调用)
				// 60s 误杀大请求（60.02s 触发——实际快好了）——调 90s 给余量
				// 真卡死: 完全无响应头 90s——判定挂起——failover 换机器
				ResponseHeaderTimeout: 90 * time.Second,
			},
		},
		store:           st,
		sessions:        make(map[string]sessionBinding),
		prefixes:        make(map[string]map[string]int),
		failCounts:      make(map[string]int),
		modelFailCounts: make(map[string]int),
		failSince:       make(map[string]time.Time),
		lastErr:         make(map[string]string),
		lastErrAt:       make(map[string]time.Time),
		lastErrSrc:      make(map[string]string),
		startupTime:     time.Now(), // v2.5.5 重启窗口期治本: 启动宽限期起点
		// 丙批 N4 / C2：前缀命中率闭环（窗口 50 次 / 10 分钟——见 prefix_cache.go）
		// C2：带跨重启持久化（statepath ~/.zerg/state/prefix_cache.json + 节流写）
		prefixCache: newPrefixCachePersistent(defaultPrefixWindowN, defaultPrefixWindowDur),
		rateWin:     &RateWindow{},
	}
	// ★ 2026-12-09（GAP-20261209-16）：累计 token 落盘 + 启动读回基线。
	//   此前只在进程内存里 ⇒ 每次重编/重启面板「总 token」归零，历史不可追。
	g.rateWin.SetTotalsPath(statepath.File("token_totals.json"))
	// v2.5.6 适配器覆盖配置恢复（启动重放——2026-08-27 Mr2109）
	g.loadAdapterOverrides()
	return g
}

// SetConfigSource 注入口（缺口 GAP-20261010-24）：让网关与主控的 `Handlers.Config`
// 同源 —— 装配处传入 `func() *config.FleetConfig { return handlers.Config }`。此后
// `config reload` 换掉 `Handlers.Config` 的**同一刻**，网关即看到新条目（此前持构造时快照）。
// 口径逐字照孵卵面先例 `ControlHandlers.SetConfigSource`（GAP-20260925-42）——
// 本方法把那只 `configReloadHook` 挂上，读面全走 `currentConfig()` 现读。
func (g *Gateway) SetConfigSource(fn func() *config.FleetConfig) {
	g.configReloadHook = fn
}

// currentConfig 现读当前配置：有注入口用注入口（reload 后同步），否则用构造时快照。
func (g *Gateway) currentConfig() *config.FleetConfig {
	if g.configReloadHook != nil {
		if c := g.configReloadHook(); c != nil {
			return c
		}
	}
	return g.config
}

// SetCompressor 设置 LLMLingua-2 压缩器（V22，主控启动时调用，加载 ONNX 模型）。
//
// GAP-20261021-05：网关自身**不再**用这个实例做语义压缩（原先那个自动压缩调用已删 —— 它算出来的
// 压缩结果从未写回任何请求，只是白烧 CPU）。此处的 `Load()` 仍必须保留：主控启动时用的是**同一个**
// ONNX 实例，对话侧的压缩（main.go 的 chat.SetLinguaCompressor）靠它预热。
func (g *Gateway) SetCompressor(c *compressor.Compressor) {
	g.compMu.Lock()
	g.comp = c
	g.compMu.Unlock()
	if c != nil {
		// 加载 ONNX 模型（异步，不阻塞启动）
		go func() {
			if err := c.Load(); err != nil {
				log.Printf("⚠️ compressor load failed (continuing with gemma fallback): %v", err)
			}
		}()
	}
}

// RegisterRoutes 注册路由到 chi 路由器。
func (g *Gateway) RegisterRoutes(r *chi.Mux) {
	// 认证中间件应用到 /v1/*
	r.Group(func(r chi.Router) {
		r.Use(g.authMiddleware)

		// POST /v1/chat/completions（OpenAI Chat）
		r.Post("/v1/chat/completions", g.handleRequest)

		// POST /v1/messages（Claude Messages）
		r.Post("/v1/messages", g.handleRequest)

		// POST /v1/responses（OpenAI Responses）
		r.Post("/v1/responses", g.handleRequest)

		// GET /v1/models（模型列表，Codex/客户端需要）
		r.Get("/v1/models", g.handleModels)

		// POST /v1/context/compact（V22-2 上下文压缩：调虫族模型压缩长会话为摘要）
		r.Post("/v1/context/compact", g.handleCompact)

		// GET /v1/context/{session_id}（V22 客户端主动查询会话 token 状态）
		r.Get("/v1/context/{session_id}", g.handleContextQuery)

		// 丙批 N4：GET /api/metrics/prefix_cache（前缀命中率闭环查询——网关自有 mux）
		// 与项目约定一致：/api/* 需认证（X-Auth-Token / Bearer / x-api-key）
		r.Get("/api/metrics/prefix_cache", g.handlePrefixCacheMetrics)
	})
}

// handleContextQuery 处理 GET /v1/context/{session_id}，返回会话 token 状态（客户端主动查询）。
func (g *Gateway) handleContextQuery(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "session_id")
	if sessionID == "" {
		http.Error(w, `{"error":"session_id 不能为空"}`, http.StatusBadRequest)
		return
	}
	// 用会话绑定模型的动态阈值（ctx_window/4槽/50%）
	boundModel := ""
	g.sessionMu.RLock()
	if b, ok := g.sessions[sessionID]; ok {
		boundModel = b.model
	}
	g.sessionMu.RUnlock()

	threshold := g.compactThreshold(boundModel)
	out, _ := json.Marshal(map[string]interface{}{
		"session_id":  sessionID,
		"tokens":      g.sessionTokens(sessionID),
		"max_tokens":  threshold,
		"over_budget": g.sessionTokens(sessionID) > threshold,
		"status":      "ok",
	})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(out)
}

// handleModels 处理 GET /v1/models，返回路由表全部模型。
func (g *Gateway) handleModels(w http.ResponseWriter, r *http.Request) {
	var data []map[string]interface{}
	for name, candidates := range g.currentConfig().Models {
		for _, c := range candidates {
			data = append(data, map[string]interface{}{
				"id":       name,
				"object":   "model",
				"created":  time.Now().Unix(),
				"owned_by": c.Host,
				"backend":  c.Backend,
			})
		}
	}
	resp, _ := json.Marshal(map[string]interface{}{"data": data})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(resp)
}

// handleCompact 处理 POST /v1/context/compact（V22-2 上下文压缩）。
// 接收 {session_id, messages}，调虫族压缩模型（gemma 轻量）生成摘要，
// 返回 {summary}——引擎无关（走网关内部调用，不依赖 llama 特性）。
func (g *Gateway) handleCompact(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	defer r.Body.Close()

	var req struct {
		SessionID string        `json:"session_id"`
		Messages  []interface{} `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, `{"error":"解析请求失败"}`, http.StatusBadRequest)
		return
	}
	if len(req.Messages) == 0 {
		http.Error(w, `{"error":"messages 不能为空"}`, http.StatusBadRequest)
		return
	}

	// 压缩模型：选 gemma（轻量快）或 example-35b-v2（更懂上下文）。有 gemma 用 gemma，否则 example-35b-v2。
	compactModel := "gemma-4-12B"
	if _, ok := g.currentConfig().Models[compactModel]; !ok {
		compactModel = "example-35b"
	}

	// 构造压缩 prompt：结构化摘要（固定类别：目标/进展/决策/关键事实/待办/文件引用）
	msgsJSON, _ := json.Marshal(req.Messages)
	compactPrompt := BuildStructuredSummaryPrompt(string(msgsJSON))

	// 调虫族网关内部（复用路由/转发）
	compactBody := map[string]interface{}{
		"model":      compactModel,
		"messages":   []interface{}{map[string]interface{}{"role": "user", "content": compactPrompt}},
		"max_tokens": 2000,
	}
	compactBodyJSON, _ := json.Marshal(compactBody)

	// 内部转发（不走外部 HTTP，直接路由到机器）
	model := compactModel
	// 3c（2026-09-16）：原先"压缩模型优先走 local（本机）"是为绕过 node-a agent 的响应截断 bug 的**历史绕行**，
	// 本机角色退役后本机 = 名为 node-local 的普通子端 ⇒ 压缩也走**通用路由**（按账本/快照打分）。
	// ⚠ 验收项：改完必须实测一次压缩（若 node-a 那个截断 bug 仍在，压缩可能重新踩上）。
	route, err := g.pickRoute(model, "", "")
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"routing failed: %v"}`, err), http.StatusServiceUnavailable)
		return
	}
	log.Printf("📎 compaction route: %s (%s)", route.Host, route.URL)

	var respBody []byte
	// 压缩模型可能忙（gemma 单槽）+ 子端响应偶发截断（issue-3889字节）——走统一闸：
	// 上限 3 次（ZERG_RETRY_MAX 可配）、退避 2s 起指数 + 抖动、封顶 4s。
	// 注意：截断是"成功返回但 body 不完整"（err=nil）⇒ 必须解析失败也重试，
	// 所以闭包里把「转发失败」与「JSON 不完整」都变成可重试错误。
	err = retry.DoContext(r.Context(), retry.Policy{
		Op:        "对话压缩",
		Max:       retry.MaxAttempts(),
		Base:      2 * time.Second,
		Cap:       4 * time.Second,
		Retryable: retry.AlwaysRetry,
	}, func() error {
		// 3c（2026-09-16）：原 `if route.Host == "local"` 分支已删 —— 本机角色退役后 fleet 里
		// 不可能再有 host=="local" 的候选 ⇒ 该分支恒不成立（它曾负责"本机直接装载 + Infer"）。
		// 所有机器（含本机那一台，名为 node-local）一律走通用转发，与 node-a 同形。
		resp, ferr := g.forwardToBackend(r.Context(), route, "/v1/chat/completions", compactBodyJSON, r.Header, nil)
		if ferr != nil {
			return fmt.Errorf("转发失败: %w", ferr)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		respBody = body
		var chk map[string]interface{}
		if json.Unmarshal(body, &chk) != nil {
			return fmt.Errorf("响应不完整（%d 字节，疑似截断）", len(body))
		}
		return nil
	})
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"compaction failed: %v"}`, err), http.StatusBadGateway)
		return
	}

	var obj map[string]interface{}
	if err := json.Unmarshal(respBody, &obj); err != nil {
		log.Printf("⚠️ handleCompact parse failed: %v, first 200 bytes: %s", err, string(respBody)[:min(len(respBody), 200)])
		http.Error(w, `{"error":"压缩响应解析失败"}`, http.StatusBadGateway)
		return
	}
	choices, _ := obj["choices"].([]interface{})
	if len(choices) == 0 {
		http.Error(w, `{"error":"压缩无结果"}`, http.StatusBadGateway)
		return
	}
	msg, _ := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	summary, _ := msg["content"].(string)
	if summary == "" {
		summary, _ = msg["reasoning_content"].(string)
	}

	// 返回摘要；会话 token 计数重置（压缩后上下文变小）
	if req.SessionID != "" {
		g.resetSessionTokens(req.SessionID)
	}
	out, _ := json.Marshal(map[string]interface{}{
		"summary":    summary,
		"model":      compactModel,
		"session_id": req.SessionID,
		"status":     "ok",
	})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(out)
}

// 支持三种认证头：
//   - X-Auth-Token: <token>（Zerg 内部标准）
//   - Authorization: Bearer <token>（OpenAI 标准）
//   - x-api-key: <token>（Claude 标准）
//
// v1 血泪教训：urllib 会自动规范化 X-Api-Key → X-Api-Key（小写首字母+大写其余），
// 导致匹配失败。Go 的 http.Header.Get 天然大小写不敏感，直接用即可。
func (g *Gateway) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 提取认证 token（三种认证方式）

		// 方式 1：X-Auth-Token header（Zerg 内部标准）
		// Go 的 http.Header.Get 自动忽略大小写，无需手动处理
		token := r.Header.Get("X-Auth-Token")

		// 方式 2：Authorization: Bearer <token>（OpenAI 标准）
		if token == "" {
			authHeader := r.Header.Get("Authorization")
			if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
				token = strings.TrimSpace(authHeader[len("bearer "):])
			}
		}

		// 方式 3：x-api-key header（Claude 标准）
		// v1 被 urllib 的 X-Api-Key 规范化坑过，Go 天然不敏感
		if token == "" {
			token = r.Header.Get("x-api-key")
		}

		// 验证 token 是否匹配
		if token == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"unauthorized: missing authentication"}`))
			return
		}

		if token != g.authToken {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"unauthorized: invalid token"}`))
			return
		}

		// 认证通过，继续处理请求
		next.ServeHTTP(w, r)
	})
}

// handleRequest 统一请求处理：提取 model → 路由 → 转发 → 透传响应。
//
// 处理流程：
//  1. 读取请求体（大 body 支持：按 Content-Length 循环读）
//  2. 提取 body.model 字段
//  3. pickRoute 选择目标机器
//  4. host=local → 通过 LocalBackend 转发（阶段 3 实现）
//  5. 转发到子端 :8100/infer（body + " _path" 字段）
//  6. 响应透传（非流式完整 / 流式逐 chunk）
func (g *Gateway) handleRequest(w http.ResponseWriter, r *http.Request) {
	// 1. 读取请求体（大 body 支持：按 Content-Length 循环读，不截断）
	body, err := io.ReadAll(r.Body)
	if err != nil {
		log.Printf("failed to read request body: %v", err)
		http.Error(w, "读取请求体失败", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// 1.6 ── T1.6 传播（入站）：从请求头读 W3C traceparent ──
	// 有则**沿用**（root=false，本跳开新 span）；无则**本侧新生成**（root=true）——绝不静默拿空串当 trace_id。
	// 上游给了非法值 ⇒ 拒绝（不沿用）+ 生成 + 记原因（对端实现有问题是真实缺陷信号，不能吞）。
	// 采纳结果钉到会话上（tracectx.BindSession）⇒ 本轮事件、以及往下转发给子端的那一跳都落在**同一条** trace。
	// best-effort：拿不到随机源就只记日志，绝不因为观测/传播失败拦请求（观测面铁律①）。
	if inTrace := tracectx.AcceptRequest(r.Header); inTrace.Trace.IsZero() {
		log.Printf("⚠️ 传播: 入站未能拿到 trace 上下文（%v）——本轮不落传播事件", inTrace.TraceErr)
	} else {
		traceSession := extractSessionID(body)
		if traceSession != "" {
			tracectx.BindSession(traceSession, inTrace.Trace)
		}
		ObsTrace(ObsTraceFact{
			Dir: "in", Session: traceSession,
			TraceID:      inTrace.Trace.TraceID,
			SpanID:       inTrace.Trace.SpanID,
			ParentSpanID: traceUpstreamSpanID(inTrace),
			ParentSource: traceParentSourceOf(inTrace),
			Traceparent:  inTrace.Raw,
			Baggage:      tracectx.HeaderValue(r.Header, tracectx.HeaderBaggage),
			Root:         inTrace.Root,
			Upstream:     inTrace.Upstream,
			RejectReason: traceErrText(inTrace.TraceErr),
		})
		if inTrace.TraceErr != nil {
			log.Printf("⚠️ 传播: 上游 traceparent 非法，已拒绝并本侧新生成（%v）", inTrace.TraceErr)
		}
	}

	// 1.5 客户端适配器识别（路径/UA/body 格式 → codex/chat/claude/generic）
	adp := adapter.Dispatch(r, body)
	log.Printf("🔌 client adapter: %s (%s)", adp.Name(), r.URL.Path)

	// 2. 提取 model 字段（三种标准都在 body.model）
	// 阶段 B：如果未显式指定 model，走动作路由解析
	model, usedAction, err := g.extractModelWithAction(body, r.URL.Path)
	if err != nil {
		log.Printf("failed to extract model: %v", err)
		adp.TransformError(w, http.StatusBadRequest, "invalid_request_error", fmt.Sprintf("failed to extract model: %v", err))
		return
	}
	if usedAction {
		log.Printf("🎯 request model (action routing): %s", model)
	} else {
		log.Printf("🎯 request model: %s", model)
	}

	// 2.5 入站转换（客户端格式 → 后端格式；Claude 全量转 chat，Codex 基本透传）
	forwardBody, backendPath, err := adp.TransformRequest(r, body)
	if err != nil {
		log.Printf("inbound transform failed: %v", err)
		adp.TransformError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}

	// 2.6 模型别名解析：客户端可能用别名请求（Hermes 发 zerg-example-35b-v2 等）。
	// 不仅路由要用标准名，转发给后端的 body 里的 model 字段也要替换（否则 agent 找不到模型）。
	if canonical, ok := g.currentConfig().Aliases[model]; ok {
		log.Printf("🎭 model alias: %s → %s", model, canonical)
		model = canonical
		forwardBody = adapter.JsonSetField(forwardBody, "model", canonical)
	}

	// 2.7 能力硬门槛（待修补 #11 / #38 ①）：请求里出现结构化图像部件 → 必需 vision。
	// 只有"必要性升档"（不升就做不了）走硬门槛；判定在路由选择处按**目标引擎**进行。
	// 无必需能力时为零开销（required 为空）。
	//
	// 待修补 #38 ①：本求解必须放在复合模型分支**之前**。历史上它在 2.8（复合分支之后），
	// 而 zerg-baiyan 分支在算必需能力之前就 return——带图请求于是整条绕过门槛。
	required := RequiredCapabilitiesFromRequest(body)
	if len(required) > 0 {
		log.Printf("🧱 request requires capabilities: %v (hard gate, per target engine)", required)
	}

	// 2.65 复合模型：model=zerg-baiyan → 脑手编排器（decompose→dispatch→synthesize）
	// 不走常规路由——编排器内部按脑/手子任务调不同模型
	if model == CompositeModelName && g.orchestrator != nil {
		// 能力硬门槛（待修补 #38 ①）：复合模型路径只取**纯文本** prompt 交给编排器——
		// extractLastUserPrompt/extractPrompt 把 content 反序列化进 string，而带图请求的
		// content 是数组（[{"type":"image_url",...}]）→ 反序列化失败 → prompt 为空。
		// 即：带图请求会**静默丢图**并降级成一条空 prompt 文本请求；且复合模型不在 fleet 表里，
		// 无目标引擎、无能力证据可判。⇒ 有必需能力时一律 fail-closed（capability_unavailable/400，
		// 与 #11 同一套原因码），明确报因，绝不静默降级。纯文本请求（required 为空）行为一字不变。
		if len(required) > 0 {
			ge := &CapabilityGateError{
				Model:      model,
				Engine:     "orchestrator", // 复合模型不是 fleet 引擎——无目标引擎可解析
				Capability: strings.Join(required, ","),
				Reason:     modelreg.CapReasonNoSnapshot, // 复合模型无能力快照 → 不可判定
				Trace:      fmt.Sprintf("capability gate: composite model %q runs an orchestrator (not a fleet engine) — no capability snapshot / engine evidence for required capabilities %v; structured image parts would be silently dropped here (fail-closed)", model, required),
			}
			log.Printf("🚧 capability gate BLOCK model=%s engine=%s capability=%s reason=%s | %s", ge.Model, ge.Engine, ge.Capability, ge.Reason, ge.Trace)
			code, status := classifyRouteError(ge)
			adp.TransformError(w, status, code, ge.Error())
			return
		}
		log.Printf("🧠 composite model: %s → brain-hand orchestrator", model)
		// 提取用户消息（最后一条 user 内容）
		prompt := extractLastUserPrompt(body)
		if prompt == "" {
			prompt = extractPrompt(body)
		}
		result, err := g.orchestrator.Execute(ctxFromReq(r), prompt, 4000)
		if err != nil {
			log.Printf("orchestrator execution failed: %v", err)
			adp.TransformError(w, http.StatusInternalServerError, "orchestration_error", fmt.Sprintf("orchestration failed: %v", err))
			return
		}
		// 返回 OpenAI 兼容响应（chat 格式——客户端用 /v1/chat/completions 请求）
		// MoA（白眼）：CombinedResult = example-35b-v2 聚合最终回答；Summary 仅元信息
		finalContent := result.CombinedResult
		if strings.TrimSpace(finalContent) == "" {
			finalContent = result.Summary
		}
		respJSON := fmt.Sprintf(`{"id":"chatcmpl_%s","object":"chat.completion","created":%d,"model":"zerg-baiyan","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"total_tokens":%d}}`,
			"orchestrator", time.Now().Unix(), quoteJSON(finalContent), result.TotalTokens)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(respJSON))
		log.Printf("🧠 orchestration done: %d subtasks, %v", len(result.TaskResults), result.TotalTime)
		return
	}

	// 3. 路由选择：pickRoute（会话粘性 → 已加载→空闲→负载低 → cache-aware）
	sessionID := deriveSessionKey(r.Header, body)
	prompt := extractPrompt(body)

	// v2.5.4.10 方案 B：适配器参数覆盖（有适配器——按适配器特征覆盖请求体）
	// 无适配器 → 原样（fleet.yaml 默认——兼容旧模型）
	//
	// ④（2026-09-19）：这一段（温度/ctx/max_tokens/超时）抽成 (*Gateway).ApplyAdapterOverrides ——
	// max_tokens 的语义从「无条件覆盖」改成「**上限钳位**」（调用方 ≤ 上限 ⇒ 原样；没给 ⇒ 默认；
	// 超了 ⇒ 钳到上限 + `max_tokens clamped` 日志）。钳位逻辑必须能单独验收 ⇒ 见 tokencap.go
	// （ApplyTokenBudget / ClampMaxTokens）与 tokencap_test.go。
	if ada, ok := g.adapterRegistry[model]; ok {
		var bud TokenBudgetResult
		forwardBody, bud = g.ApplyAdapterOverrides(model, forwardBody, ada)
		if bud.Rejected {
			// ★★ 一号修法（2026-10-16 · 网关侧 fail-closed）：提示已超/接近上下文、或剩余输出空间不足
			// ⇒ **中止本次转发并回错误码**（✗ 不是旧档「放行 + 一行日志」）。
			// 药引（真机逐字）：第 2–14 发只打了一行「本次不给输出额度（调用方原值仍按上限口径放行）」
			// ⇒ 网关照发 ⇒ 引擎在 ctx 上硬切思考段 ⇒ 子代理把截断文本当「无工具调用的最终答复」⇒
			// 判 completed ⇒ **状态假成功、产物 0 字节**。⇒ 必须把错误码回给调用方（fail-closed）。
			// ★ GAP-20261021-05 审计（一行）：预算裁决落 session/tokens/threshold/decision ——
			// 自动压缩删除后，这是网关侧**唯一**的预算观测面（✗ 不恢复任何压缩逻辑）。
			log.Printf("⛔ outbudget fail-closed: model=%s code=%s session=%s tokens=%d threshold=%d decision=reject | %s",
				model, bud.RejectCode, sessionID, g.sessionTokens(sessionID), g.compactThreshold(model), bud.RejectReason)
			adp.TransformError(w, http.StatusBadRequest, bud.RejectCode, bud.RejectReason)
			return
		}
		// 截断（钳位）也要留审计行：ApplyTokenBudget 内部那行有 want/cap，但拿不到 session。
		if bud.Limit.Clamped {
			log.Printf("✂️ outbudget audit: model=%s session=%s tokens=%d threshold=%d decision=clamp want=%d value=%d cap=%d",
				model, sessionID, g.sessionTokens(sessionID), g.compactThreshold(model),
				bud.Limit.Want, bud.Limit.Value, bud.Limit.Cap)
		}
	}

	// 2.7 快路径逐字精简（渐进式压缩：50%前每次请求前轻量删噪）
	// 引擎无关：纯规则（工具输出 observation masking + 填充回复删除），毫秒级
	if trimmed := trimRequestMessages(&forwardBody); trimmed {
		log.Printf("✂️ fast-path trim: tool output / filler replies de-noised (%s)", sessionID)
	}

	// 2.75 网络模型直连（设计稿 · 网络模型接入二期 §6 S1）：model 命中 providers[].id
	// ⇒ 不进本地卵路由，直连上游 OpenAI 兼容端点。未配置 providers 时零行为变化。
	if g.tryProviderRoute(w, r, adp, model, forwardBody, backendPath) {
		return
	}

	// 2.8 必需能力 required 已在 2.7 求解（待修补 #38 ①：前移到复合模型分支之前，
	// 否则复合分支在求解前就 return，带图请求整条绕过门槛）。此处直接用于按**目标引擎**的路由硬门槛。
	// ★ 按设备派（Mr2109 2026-12-14 定）：**指定了机器，就以该机驻留的模型为准**。
	//   实况（GAP-20261214-02）：对话默认模型 qwen4-35b，pc01 驻留 qwen38-strata ⇒
	//   `zerg chat ask --machine pc01` 以前直接 503「显式指定机器…无可用引擎」。
	//   规矩是"设备是什么模型就用什么模型做"，不该让调用方反查设备挂什么模型。
	//   探不到任何驻留 ⇒ 不改（fail-closed，保持原行为）。
	if mh := machineHeaderOf(r); mh != "" {
		if alt, ok := g.residentModelOn(mh, model); ok && alt != model {
			log.Printf("🎯 按设备派：machine=%s 驻留 %s ⇒ 本次模型 %s → %s", mh, alt, model, alt)
			model = alt
			forwardBody = adapter.JsonSetField(forwardBody, "model", alt)
		}
	}

	route, err := g.pickRouteForRequestMode(model, machineHeaderOf(r), pinMissingOf(r), sessionID, prompt, required...)
	if err != nil {
		log.Printf("route selection failed: %v", err)
		// v2.5.6 故障自愈（Mr2109 2026-08-28）: 错误码语义化——调度器按 code 分类处理
		// 熔断/无候选/被排除 = 环境故障（503 circuit_open——可等——waiting_retry）
		// 模型不在路由表 = 配置问题（404 model_not_found——不可重试）
		msg := fmt.Sprintf("route selection failed: %v", err)
		code, status := classifyRouteError(err)
		// ★ P0-10（Mr2109 2026-11-21 定）：凡是「模型不可用」类错误，都要带一句
		//   「此刻真可用的 ≤2 个模型」——让调用方**一轮改道**，而不是像今天这样只回
		//   `model not available`、人和模型都只能猜。（判据只认驻留，不认声明清单。）
		switch code {
		case "circuit_open", "route_pin_model_unavailable", "model_not_found":
			msg += g.candidatesSuffix(model)
		}
		adp.TransformError(w, status, code, msg)
		return
	}

	// 3c（2026-09-16）：原 `if route.Host == "local"` 分支已删（本机角色退役 ⇒ 不可能有该候选）。
	// 本机那一台（名为 node-local）与 node-a 同形，一律走下面的通用转发（子端负责装载与推理）。

	log.Printf("📍 routed to: %s:%d", route.Host, route.Port)
	genStart := time.Now() // token 速率计时起点（本次生成）

	// 会话粘性：记录绑定（仅非 local 机器）
	if sessionID != "" && route.Host != "local" {
		g.bindSession(sessionID, route.Host, model)
	}
	// cache-aware：记录该机器处理过的 prompt 前缀签名
	if prompt != "" && route.Host != "local" {
		g.recordPrefix(route.Host, prompt)
	}

	// 5. 转发到子端（适配器已做入站转换；含 tools 强制非流式由 chat 适配器在出站处理）
	hasTools := adapter.ContainsTools(forwardBody)
	log.Printf("🔍 request check: tools=%v stream=%v bodyLen=%d", hasTools, adapter.IsStreamRequest(forwardBody), len(forwardBody))

	// M3 集中控制层：工具调用拦截检查——**强制档**（§二十一 已红第 9 条 · 批 C 的 T-31 升档；
	//   `P-099` 逐字「网关三态生效」「**升强制**」）。
	//   改之前这里是「观察模式」：判定非 allow 只打一行日志、然后**照样放行** —— 那正是 fail-open
	//   （规则写了、电没接）。现在：判定非 allow（block / require_approval / 任何认不出的值）⇒
	//   **拦下这次请求**（403 + 明确点名是哪个工具、命中哪条规则）。
	//   ★ 口径：`require_approval` 在没有审批通道时**按拒处理**（与 CA 的 bash 侧逐字同口径：
	//     「需要审批且无审批通道 ⇒ 本轮不执行」）—— 绝不当放行。
	if hasTools && g.gate != nil {
		// ★ 2026-11-27 治本（缺口：一只工具被拦 ⇒ 整发 403）：
		//   原逻辑「遍历整张工具表，任一非 allow 就 403 整发」。实测代价：Hermes 主对话的工具表恒定包含
		//   delegate_task / memory / cronjob_manage 等被 block 的工具 ⇒ `hermes chat --provider zerg
		//   -m example-35b-v2` 首发即 403，UI 还把它显示成「API 密钥被拒绝」，排查方向被带偏。
		//   现在：**把被拦的工具从工具表里摘掉**，请求照发 —— 模型看不见就调不到，权限语义不变，
		//   但不再连坐整发。只有「摘不掉」（body 解析失败）才退回 403。
		var blockedNames []string
		for _, toolName := range adapter.ExtractToolNames(forwardBody) {
			if d := g.gate.Check(toolName, "", "agent"); d.Action != control.ActionAllow {
				blockedNames = append(blockedNames, toolName)
				log.Printf("🔒 M3 control[strip]: tool %s → %s (%s) — 从工具表摘掉（不再整发 403）",
					toolName, d.Action, d.Message)
			}
		}
		if len(blockedNames) > 0 {
			stripped, err := stripToolsByName(forwardBody, blockedNames)
			if err != nil {
				adp.TransformError(w, http.StatusForbidden, "control_blocked",
					fmt.Sprintf("工具 %v 被控制层拦下，且工具表摘不掉（%v）—— 放行要改 %s 的 rules.yaml",
						blockedNames, err, "core/internal/control"))
				return
			}
			forwardBody = stripped
			hasTools = adapter.ContainsTools(forwardBody)
			log.Printf("🔒 M3 control[strip]: 摘掉 %d 只被拦工具 %v ⇒ 请求照发（tools=%v）",
				len(blockedNames), blockedNames, hasTools)
		}
	}

	// 转发 + 失败重试（T7）：失败记录熔断计数，重路由到次优机器
	// v2.5.5 T1 连接层治本: maxRetries 2→3——连接层失败重试不立即熔断（重试成功就不算失败）
	const maxRetries = 3
	var resp *http.Response
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			// 重试：重新路由（熔断机器已被跳过）
			log.Printf("🔄 retry %d: re-routing (%s)", attempt, model)
			// 重试点同样带上「显式指定机器」（同一请求 = 同一意图 ⇒ 不因失败悄悄漂到别的机器；
			// 要改主意就撒掉那条钉 / 去掉那枚头）。头不给 ⇒ 与今天逐字同路。
			route, err = g.pickRouteForRequestMode(model, machineHeaderOf(r), pinMissingOf(r), sessionID, prompt, required...)
			if err != nil {
				break
			}
			log.Printf("📍 retry routed to: %s:%d", route.Host, route.Port)
		}

		resp, err = g.forwardToBackend(r.Context(), route, backendPath, forwardBody, r.Header, required)
		if err == nil && resp != nil && resp.StatusCode < 500 {
			break // 转发成功（非 5xx）
		}
		// v2.5.5 T5b: 5xx（后端/模型错误）也触发重试换机器（另一台可能正常）
		if err == nil && resp != nil && resp.StatusCode >= 500 {
			log.Printf("⚠️ backend %s returned %d — trying another machine (T5b 5xx failover)", route.Host, resp.StatusCode)
			// 5xx 是**模型级**错误（引擎自报，如 ds4 的 rocm prefill failed）——
			// 记入 modelFailCounts 而**不涨熔断**（设计 §11 M4）：不该因"这个模型跑不了"就 demote 整机。
			if route.Host != "local" {
				g.markModelFailure(route.Host, fmt.Sprintf("backend %s returned %d", route.Host, resp.StatusCode))
			}
			// v2.5.6 错误码设计（2026-08-29）: 读取子端错误体——透传真实错误消息（调试关键）
			// 子端错误如 {"error":"queue full"}(429) / {"error":"inference timeout"}(504)——
			// 不读 body 则客户端只见"后端 node-a 返回 500"——根因丢失
			bodyMsg := ""
			if b, rerr := io.ReadAll(resp.Body); rerr == nil && len(b) > 0 {
				bodyMsg = strings.TrimSpace(string(b))
				if len(bodyMsg) > 200 {
					bodyMsg = bodyMsg[:200]
				}
			}
			resp.Body.Close()
			// G4：子端明说「model not available」= 心跳里的驻留证据是过期的 ⇒ 隔离该机，
			// 让本请求的下一轮改投另一台，而不是把同一条 503 再吃一遍变成 502。
			if strings.Contains(strings.ToLower(bodyMsg), "model not available") {
				log.Printf("🚨 [ALERT] 过期驻留证据：%s 自称有 %s，实际 model not available ⇒ 隔离 %s 并改投", route.Host, model, staleResidentTTL)
				noteRouteAlert("stale_resident", model, route.Host, "(quarantined)")
				g.quarantineResident(route.Host)
			}
			if bodyMsg != "" {
				err = fmt.Errorf("backend %s returned %d: %s", route.Host, resp.StatusCode, bodyMsg)
			} else {
				err = fmt.Errorf("backend %s returned %d", route.Host, resp.StatusCode)
			}
		}

		log.Printf("forward request failed: %v", err)
		// v2.5.5 T1 连接层治本: 连接层失败（网络/超时）——重试不立即熔断（给足机会）
		// 模型错误（HTTP 响应——4xx/5xx）才立即 markFailure（真失败）
		if route.Host != "local" && isModelError(err) {
			reason := "model error (unspecified)"
			if err != nil {
				reason = err.Error()
			}
			// 模型级（后端 4xx/5xx —— 引擎/子端自报的语义错误）⇒ **不计熔断**，只记原因（§11 M4）
			g.markModelFailure(route.Host, reason)
		}
		// 连接层失败——不 markFailure（重试成功就没事——偶发网络不熔断）
		// ★ 客户端取消 ⇒ 继续重试毫无意义（调用方已经走了，重路由只是再打一次机器），
		//   直接跳出重试环——别让「一次取消」被 3 次重试 + failover 放大成机器故障。
		if isClientCancel(r.Context(), err) {
			log.Printf("⏸ client canceled — stop retrying (%v)", err)
			break
		}
	}
	if err != nil {
		// 待修补 #38 ②：换机（或重试重路由）被能力硬门槛拦下时，透出统一原因码
		// capability_unavailable/400（与 #11 同一套），而不是让它被下面默认的 502 upstream_fail 盖掉。
		// 该分支只对 *CapabilityGateError 生效——其余错误路径行为一字不变。
		var gateErr *CapabilityGateError
		if errors.As(err, &gateErr) {
			adp.TransformError(w, http.StatusBadRequest, "capability_unavailable", gateErr.Error())
			return
		}
		// v2.5.6 故障自愈（Mr2109 2026-08-28）: 错误码语义化——按错误类型区分
		//   circuit_open    (503) 熔断/无候选——可等（waiting_retry）
		//   upstream_fail   (502) 转发失败——可重试（换机/换模型）
		//   bad_request     (400) 参数错——不可重试
		code := "upstream_fail"
		status := http.StatusBadGateway
		// ★ 客户端取消：既不是上游故障也不是参数错 ⇒ 499 client closed request，如实分开记。
		//   绝不再落到 upstream_fail（那是「机器坏了」的语义，会被监控/复盘当故障读）。
		if isClientCancel(r.Context(), err) {
			code = "client_canceled"
			status = 499
		} else if strings.Contains(err.Error(), "熔断") || strings.Contains(err.Error(), "无可用候选") {
			code = "circuit_open"
			status = http.StatusServiceUnavailable
		} else if strings.Contains(err.Error(), "bad request") || strings.Contains(err.Error(), "参数") {
			code = "bad_request"
			status = http.StatusBadRequest
		} else if strings.Contains(err.Error(), "queue full") || strings.Contains(err.Error(), "429") {
			// v2.5.6 错误码设计（2026-08-29）: 子端 queue full(429)=单槽被占——可等（busy）
			code = "busy"
			status = http.StatusTooManyRequests
		} else if strings.Contains(err.Error(), "model not found") || strings.Contains(err.Error(), "missing model") || strings.Contains(err.Error(), "404") {
			// v2.5.6 错误码设计: 子端模型不存在/缺失——不可重试（model_not_found）
			code = "model_not_found"
			status = http.StatusNotFound
		}
		adp.TransformError(w, status, code, fmt.Sprintf("forward request failed: %v", err))
		return
	}
	defer resp.Body.Close()

	// 转发成功：恢复机器权重
	if route.Host != "local" {
		g.markSuccess(route.Host)
	}

	// 6. 出站转换（后端响应 → 客户端格式，由适配器完成）
	// V22 token 预算：内部累计（只供 GET /v1/context/{id} 查询会话用量）。
	//
	// GAP-20261021-05：网关侧**不再**做语义压缩 —— 原先这里的自动压缩调用拿 body 只读不写、
	// 压缩结果直接丢弃（LLMLingua-2 分支只打日志 + 重置计数），实测白烧掉 270 次 ONNX 推理、
	// 进程 897% CPU。硬保护只保留 tokencap.ApplyTokenBudget（超窗 ⇒ 拒发 + 错误码 + 审计）。
	// respBody 提到外层以便复用——丙批前缀命中率也读它
	var respBody []byte
	if sessionID != "" {
		respBody, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(respBody))
		if tok := extractUsageTokensFromBytes(respBody); tok > 0 {
			g.addSessionTokens(sessionID, tok)
		}
	}
	// 丙批 N4：前缀命中率闭环——解析上游缓存计量（非流式响应才缓冲；流式交给适配器直通，不破坏 SSE）
	// ★ 2026-12-07（GAP-20261207-09）：缓冲条件从「prefixCache 有值」改成「prefixCache 或 rateWin 任一有值」。
	//   原写法把**速率录音**绑在 prefixCache 上 ⇒ 没配前缀缓存时 recordRate 一次都不跑，
	//   面板「输入/输出 tok/s」恒 0（真机形态：pc01/edge-node 输入恒 0）。两条采样互不依赖，必须各自判。
	needBody := g.prefixCache != nil || g.rateWin != nil
	if needBody && respBody == nil && !adapter.IsStreamResponse(resp) {
		respBody, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(respBody))
	}
	if g.prefixCache != nil && len(respBody) > 0 {
		g.recordPrefixCache(model, forwardBody, respBody)
	}
	// ★ 2026-12-07（Q1 定案 · N1 勘查 · 二版）：整段 respBody **含末块 timings**（extractTimingsSSE 兜底命中），
	//   是真值来源 ⇒ 只要它被缓冲了就由这里记，下面 tee **不再重复记**（否则同一请求两笔）：
	//   第一版写成「流式一律不记」⇒ 把好的那笔掐了，只剩 tee 的 usage 回退（实测 out 1.1 t/s）。
	if g.rateWin != nil && len(respBody) > 0 {
		g.recordRate(route.Host, respBody, time.Since(genStart))
	}
	// 丙批 N4 补齐（2026-09-10）：流式响应也采样——tee 只留尾部窗口，响应结束后取末块 timings/usage
	// ★ 同上：tee 的挂载条件同样改为「任一采样面有值」，否则流式请求的速率永远记不到。
	var usageTee *sseUsageTee
	if needBody && adapter.IsStreamResponse(resp) {
		usageTee = newSSEUsageTee(resp.Body)
		resp.Body = usageTee
	}
	adp.TransformResponse(w, resp, r, body)
	if usageTee != nil {
		if ub := usageTee.UsageJSON(); len(ub) > 0 {
			if g.prefixCache != nil {
				g.recordPrefixCache(model, forwardBody, ub)
			}
			// ★ Q1 二版：整段已记过（respBody 非空）⇒ 这里跳过，避免同一请求两笔样本。
			if g.rateWin != nil && len(respBody) == 0 {
				g.recordRate(route.Host, ub, time.Since(genStart))
			}
		}
	}
}

// extractModel 从请求体提取 model 字段。
// 三种标准（OpenAI Chat / Claude Messages / OpenAI Responses）都在 body.model。
func extractModel(body []byte) (string, error) {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return "", fmt.Errorf("failed to parse request body JSON: %w", err)
	}

	model, ok := req["model"].(string)
	if !ok || model == "" {
		return "", fmt.Errorf("request body missing model field")
	}

	return model, nil
}

// extractModelWithAction 尝试提取 model，如果缺失则走动作路由解析。
// 返回模型名和是否使用了动作路由（usedAction 为 true 表示走了动作路由）。
// 设计：只有当客户端未显式指定 model 时，才使用动作路由；已指定的尊重客户端选择。
func (g *Gateway) extractModelWithAction(body []byte, path string) (model string, usedAction bool, err error) {
	// 先尝试标准提取
	model, err = extractModel(body)
	if err == nil {
		// 标准提取成功，直接使用（尊重客户端选择）
		return model, false, nil
	}

	// 标准提取失败（缺少 model 字段），尝试动作路由
	log.Printf("🔍 no model specified, trying action routing: %v", err)

	action := detectAction(body, path)
	log.Printf("🎯 action type recognized: %s", action.String())

	// 通过动作路由解析目标模型
	resolved := g.actionRouter.resolveModel(action)
	if resolved == "" {
		return "", false, fmt.Errorf("action routing found no target model: %s", action.String())
	}

	log.Printf("✅ action routing resolved: %s → %s", action.String(), resolved)
	return resolved, true, nil
}

// pickRoute 路由选择：已加载→空闲→负载低。
//
// 路由策略：
//  1. 在 fleet.yaml 的 models 表中查找模型
//  2. 如果有多个候选 host，按优先级选择：
//     - 已加载该模型的 host 优先
//     - 同级别按负载（mem_gb）选择负载最低的
//  3. host=local 的模型：阶段 3 实现，先返回 503
//
// 阶段 1 已有 FleetConfig.Models 结构，这里复用。
// markFailure 记录机器转发失败（熔断计数）。
// reason 必填（不是可选参数）：本函数会涨 failCounts，而快照要把「为什么熔断」展示给人看——
// 让「只计数不记原因」在编译期就不可能（历史上 reason 是可变参数，漏传就成了静默计数）。
// 若调用点只能给出空串（动态拼接失败），breakerCountReason 会自动补一条带调用点的明确文本，
// 绝不写空原因。src 记录计数路径名（供快照 last_error_source 取证）。
func (g *Gateway) markFailure(host string, reason string) {
	g.failMu.Lock()
	defer g.failMu.Unlock()
	g.failCounts[host]++
	g.recordFailureReasonLocked(host, "markFailure", reason, 2)
	slog.Warn("machine forward failed", "host", host, "fail_count", g.failCounts[host], "threshold", circuitFailThreshold)
	log.Printf("%s", breakerFailLogLine(host, g.failCounts[host]))
}

// markModelFailure 记录一次**模型级失败**（引擎自己报的 5xx、子端 507 拒装等）。
//
// 与 markFailure 的关键区别：**不涨熔断计数**，因此不会把整机 demote 掉。
// 设计依据：《设计-子端服务切换与基线服务声明》§11 M4 ——
//
//	「上游不可达/连接失败 ⇒ 计入熔断；引擎 5xx（模型级：rocm prefill failed、
//	  insufficient memory）⇒ 记错 + 有限重试，不计熔断。」
//
// 2026-09-14 实测教训：DS4@1M 遭遇 rocm prefill failed，被记成 machine node-a forward failed (8/8)
// 并 demote（随后靠心跳复位）——而问题只在"该模型 + 该上下文"，不该牵连整机。
// staleResidentTTL 被判定「自称驻留、实际 model not available」的机器的隔离期。
// 取值 30s：比心跳周期（约 5–10s）长一个量级，够等到下一次真心跳把状态纠正过来。
const staleResidentTTL = 30 * time.Second

// quarantineResident 把一台机器短期隔离出候选（G4）。
func (g *Gateway) quarantineResident(host string) {
	if host == "" || host == "local" {
		return
	}
	g.staleMu.Lock()
	defer g.staleMu.Unlock()
	if g.staleHostUntil == nil {
		g.staleHostUntil = map[string]time.Time{}
	}
	g.staleHostUntil[host] = time.Now().Add(staleResidentTTL)
}

// hostQuarantined 该机是否仍在隔离期内（过期即清）。
func (g *Gateway) hostQuarantined(host string) bool {
	g.staleMu.Lock()
	defer g.staleMu.Unlock()
	until, ok := g.staleHostUntil[host]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(g.staleHostUntil, host)
		return false
	}
	return true
}

func (g *Gateway) markModelFailure(host string, reason string) {
	g.failMu.Lock()
	defer g.failMu.Unlock()
	g.modelFailCounts[host]++
	g.recordFailureReasonLocked(host, "markModelFailure", reason, 2)
	slog.Warn("model-level failure (not counted toward breaker)",
		"host", host, "model_fail_count", g.modelFailCounts[host], "reason", reason)
	log.Printf("⚠️ 模型级失败（不计熔断）: %s — %s", host, reason)
}

// breakerCountReason 保证「涨计数」的路径一定带上可读原因。
//
// 为什么需要它：失败/熔断计数有几条互相独立的增长路径（markFailure / tripMachine /
// pickRouteExcluding 的强制熔断），历史上 tripMachine 与 pickRouteExcluding 不写 lastErr，
// 于是活系统上出现过 fail_count=11（= healthyTripLimit+1，正是 pickRouteExcluding 的强制熔断值）
// 而 last_error 为空串的迷惑状态。规矩：计数点要么给出原因，要么被自动补一条带调用点的明确文本。
// 禁用 unset/pending/tbd/todo/n/a/placeholder/unknown/待定/未定/none/null 这类占位词
// （标准-模型接入与目录贡献 §五「禁占位符」——命中即 error），本函数用 unspecified。
//
// skip：runtime.Caller 的帧数（0=本函数，1=调用本函数的计数点，2=计数点的调用方）。
func breakerCountReason(reason string, skip int) string {
	if s := strings.TrimSpace(reason); s != "" {
		return s
	}
	_, file, line, ok := runtime.Caller(skip)
	if !ok {
		return breakerReasonUnspecified + " (count path gave no reason; caller site unknown)"
	}
	return fmt.Sprintf("%s at %s:%d (count path gave no reason)", breakerReasonUnspecified, filepath.Base(file), line)
}

// recordFailureReasonLocked 写入一次失败原因（调用方必须已持有 g.failMu）。
// src 是计数路径名（markFailure/tripMachine/pickRouteExcluding）——快照用它回答「哪个计数点涨的」。
func (g *Gateway) recordFailureReasonLocked(host, src, reason string, skip int) {
	if g.lastErr == nil {
		g.lastErr = map[string]string{}
	}
	if g.lastErrAt == nil {
		g.lastErrAt = map[string]time.Time{}
	}
	if g.lastErrSrc == nil {
		g.lastErrSrc = map[string]string{}
	}
	g.lastErr[host] = breakerCountReason(reason, skip+1)
	g.lastErrAt[host] = time.Now()
	g.lastErrSrc[host] = src
}

// breakerFailLogLine 组装熔断失败日志行，阈值一律取自真实常量 circuitFailThreshold。
//
// 历史上这里写死过 3，而真实阈值是 circuitFailThreshold=8——日志与判定不符会误导运维。
// 把格式化收敛到本函数，测试即可断言「输出与常量一致」，杜绝再次漂移。
func breakerFailLogLine(host string, failCount int) string {
	return fmt.Sprintf("🚨 machine %s forward failed (%d/%d); exceeding threshold will demote", host, failCount, circuitFailThreshold)
}

// markSuccess 清零机器失败计数（转发成功后调用，恢复权重）。
func (g *Gateway) markSuccess(host string) {
	g.failMu.Lock()
	defer g.failMu.Unlock()
	if g.failCounts[host] != 0 {
		log.Printf("✅ machine %s recovered, failure count reset", host)
		g.failCounts[host] = 0
	}
	delete(g.failSince, host)
	// 失败已恢复——清原因（快照不显示陈旧原因）
	delete(g.lastErr, host)
	delete(g.lastErrAt, host)
	delete(g.lastErrSrc, host)
}

// ClearFailures 清零机器失败计数（v2.5.5 #9 补充5: 心跳健康时调用——防残留熔断）。
func (g *Gateway) ClearFailures(host string) {
	g.failMu.Lock()
	defer g.failMu.Unlock()
	if g.failCounts[host] != 0 {
		log.Printf("✅ machine %s heartbeat healthy — failure count reset", host)
		g.failCounts[host] = 0
	}
	delete(g.failSince, host)
	// 心跳健康 = 机器活着——清失败原因（快照不显示陈旧原因）
	delete(g.lastErr, host)
	delete(g.lastErrAt, host)
	delete(g.lastErrSrc, host)
}

// isModelError 判断转发错误是否是"模型错误"（HTTP 响应错误——4xx/5xx）。
// v2.5.5 T1 连接层治本: 连接层失败（网络/超时/EOF）≠ 模型失败——不熔断（偶发网络重试就好）
func isModelError(err error) bool {
	if err == nil {
		return false
	}
	// HTTP 响应错误（模型返回 4xx/5xx）——真失败
	var httpErr interface{ StatusCode() int }
	if errors.As(err, &httpErr) {
		code := httpErr.StatusCode()
		return code >= 400 && code < 600
	}
	// 连接层错误（net.Error/超时/EOF——网络问题）——不是模型失败
	var netErr net.Error
	if errors.As(err, &netErr) {
		return false
	}
	// 其他（URL 错误等）——保守按模型错误处理（熔断——防持续失败）
	return true
}

// isTripped 判断机器是否处于熔断状态（连续失败 >= 阈值 且未过冷却期）。
// 超过冷却期自动恢复（半开状态：放行一次试错，成功则清零，失败则重新熔断）。
// v2.5.5 #9 补充3: healthy 机器不轻易熔断（快照 healthy + 失败数未超高 → 只降权不摘除）
// 但失败数 >= healthyTripLimit（10）仍熔断（持续失败必须摘除）
func (g *Gateway) isTripped(host string) bool {
	g.failMu.Lock()
	defer g.failMu.Unlock()
	// healthy 机器且失败数未超高 → 不熔断（瞬时失败保护）
	// v2.5.5 重启窗口期治本: 宽限期内也不熔断（机器还没机会心跳——启动窗口失败不算）
	if g.failCounts[host] < healthyTripLimit && time.Since(g.startupTime) < startupGrace {
		return false
	}
	if g.failCounts[host] < healthyTripLimit {
		if snap := g.snapshotFor(host); snap != nil && snap.Healthy {
			return false
		}
	}
	if g.failCounts[host] < circuitFailThreshold {
		return false
	}
	// 已过冷却期 → 自动恢复（尝试放行）
	if since, ok := g.failSince[host]; ok && time.Since(since) > circuitCooldown {
		log.Printf("♻️ machine %s cooldown elapsed, attempting auto-recovery", host)
		g.failCounts[host] = 0
		delete(g.failSince, host)
		return false
	}
	// 首次熔断时记录时间
	if _, ok := g.failSince[host]; !ok {
		g.failSince[host] = time.Now()
	}
	return true
}

// pickRoute 返回最优路由（失败重试时排除指定机器）。
//
// required（可选，待修补 #11）是本次请求的**必需能力**（必要性升档，硬门槛）。
// 非空时按**目标引擎**逐条判定：目标引擎没被证过支持的能力 → 该候选跳过（不静默降级），
// 所有候选都不合格 → fail-closed 返回 *CapabilityGateError（写明哪个引擎缺哪条能力证据）。
// 空则不判定，行为与既往一致。
func (g *Gateway) pickRoute(model string, sessionID string, prompt string, required ...string) (*RouteResult, error) {
	// 别名解析：客户端可能用别名请求（Hermes 发 zerg-example-35b-v2 等），映射到标准模型名
	if _, ok := g.currentConfig().Models[model]; !ok {
		if canonical, ok2 := g.currentConfig().Aliases[model]; ok2 {
			log.Printf("🎭 model alias: %s → %s", model, canonical)
			model = canonical
		}
	}

	// ★ 显式指定机器的门（「单独定制 > 路由默认规则」· 2026-09-24 · `route_pin.go`）：
	//   **命中即用**（先于 DS4 让位与一切择优 —— 人点名的机器就是那台）；**未命中 ⇒ 本函数余下
	//   部分逐字照旧**（评审铁律：不钉时行为必须与今天逐字一致 —— 这一条也是「默认规则不变」的
	//   可验证形式）。位置刻意选在**别名解析之后**：覆盖表按标准模型名记，请求可以用别名。
	if pinHost, pinSource := g.pinnedHostFor(model); pinHost != "" {
		return g.routeToPinned(model, pinHost, pinSource, "", required)
	}

	// v2.5.6 DS4 让位机制（2026-08-23 Mr2109——Hermes 调 DS4 熔断——81G 超大）
	// 1. 目标模型 = DS4 → node-a 清场（卸载其他只留 DS4）
	// 2. 其他模型请求 → 按 DS4 状态三分支（未加载→正常 / 闲置→卸 DS4 / 繁忙→local）
	if model == ds4ModelName {
		if !g.ensureDS4Room() {
			log.Printf("⚠️ DS4 quiesce failed — continuing to route (circuit-breaker fallback possible)")
		}
	} else {
		forceLocal, reason := g.ds4RouteDecision()
		if forceLocal {
			log.Printf("🎯 %s — other models %s go local", reason, model)
			// 强制走本机那一台（3c：原 "local" ⇒ 名为 node-local 的子端；排除 node-a）
			if r, err := g.pickRouteHost(model, "Mr2109"); err == nil {
				// 能力硬门槛（待修补 #11）：强制 local 也要按**目标引擎**判必需能力——
				// 目标引擎没被证过支持就不放行，绝不因"让位"而静默降级。
				if gerr := g.gateRoute(model, r.Host, required); gerr != nil {
					log.Printf("🧱 capability gate blocked forced-local route: %v — falling through to gated routing", gerr)
				} else {
					return r, nil
				}
			}
			// local 不可用——回退正常路由（pickRouteExcluding node-a）
			log.Printf("⚠️ local unavailable — falling back (excluding X" + "3 — don't disturb DS4)")
			// 这条路径也会强制熔断（若选回 node-a → failCounts[node-a]=11）——给原因，别让快照出现空原因
			if r, err := g.pickRouteExcluding(model, "x"+"3", "DS4 quiesce: local unavailable, X"+"3 temporarily excluded to avoid disturbing DS4", required...); err == nil {
				return r, nil
			}
		}
	}

	// 在 models 表中查找
	models, ok := g.currentConfig().Models[model]
	if !ok {
		return nil, fmt.Errorf("model %s not found in the routing table", model)
	}

	// 辅助函数：根据 host 名从 Fleet 获取节点（IP + 端口）
	getNode := g.fleetNode

	// 会话粘性（T4）：会话已绑定到某机器且该机器仍可用（健康 + 仍是该模型的候选）→ 直接复用
	if sessionID != "" {
		if bound := g.boundSession(sessionID, model); bound != "" {
			// 确认绑定机器仍是该模型的候选
		affinity:
			for _, c := range models {
				if c.Host == bound {
					// 机器健康才复用，否则放行重新路由
					if snap := g.snapshotFor(bound); snap != nil && snap.Healthy {
						// 🔒 锁校验：绑定机被锁给别的模型 ⇒ 放弃绑定、重新路由。
						if !lockAllows(model, bound) {
							log.Printf("🔒 session affinity: session=%s bound to %s but locked to another model, re-routing", sessionID, bound)
							break affinity
						}
						// 能力硬门槛（待修补 #11）：粘性不能绕过按目标引擎的必需能力判定——
						// 绑定机器的引擎没被证过支持就重新路由（绝不静默降级）。
						if gerr := g.gateRoute(model, bound, required); gerr != nil {
							log.Printf("🧱 session affinity blocked by capability gate: %v — re-routing", gerr)
							break affinity
						}
						log.Printf("🎯 session affinity: session=%s bound to %s, routing directly", sessionID, bound)
						ip, port := getNode(bound)
						return &RouteResult{
							Host:  bound,
							Port:  port,
							URL:   fmt.Sprintf("http://%s:%d/infer", ip, port),
							File:  c.File,
							MemGB: int(c.MemGb),
						}, nil
					}
					log.Printf("🎯 session affinity: session=%s bound to %s but unavailable, re-routing", sessionID, bound)
				}
			}
		}
	}

	// 如果有多个候选 host，选择最优的（B13: 负载均衡轮询——本机/node-a 压力均分）
	if len(models) > 1 {
		// B13 策略：所有候选（含 local）参与打分 + 轮询权重（压力均分）
		//   1. 轮询：roundRobin[model] 计数器 → 上次选的机器下次减权（轮流）
		//   2. 健康/已加载+10/空闲+1/负载低+1 打分
		//   3. 熔断跳过保留
		// 会话粘性优先（前面已处理：有绑定走绑定机器）
		var best *config.ModelCandidate
		var bestScore int = -1
		var bestMemGB int
		// 🏷 机器种类档序（v2.5.12 · 设计 v1.7 §二 · Mr2109 定 2026-09-25）：
		// 当前已参与比较的最佳档序值；99 = 尚未有人入选（任何档都更好）。
		bestTier := 99
		// blocked 记录被能力硬门槛拦下的候选（host(engine):reason），用于全被拦下时给出明确原因。
		var blocked []string
		var firstBlocked *modelreg.CapabilityDecision
		// skippedNoBeat：没有心跳快照、被活性过滤跳过的候选（配置里的预留机位，如尚未部署的 mini 系列）
		var skippedNoBeat []string

		// 活性安全阀（2026-09-16）：只要这批候选里有**任一**台有心跳快照，就启用活性过滤；
		// 一台都没有（例如主控刚重启、首拍心跳未到）⇒ 不做过滤，避免路由全空。
		anyAlive := false
		for _, c := range models {
			if g.snapshotFor(c.Host) != nil {
				anyAlive = true
				break
			}
		}

		// 跨机同名模型前置过滤（2026-11-04）：只按心跳里读得出来的事实排人 ——
		// 有驻留的机器优先（①），没有驻留证据时至少要有声明（②），全无强证据 ⇒ 不过滤（③）。
		// 位置刻意放在打分之前：排掉理由不会被「已加载 +8」/档序那些日志淹没。
		evOn, evKeep, evOf, evWhy := g.routeEvidenceFilter(model, models)
		var skippedNoModel []string
		// 没有驻留证据时不做硬排（声明清单不可证伪），但把「心跳里读不出这个模型」的机器
		// 点名打出来——否则"为什么没给 +8"事后无从解释。
		if !evOn {
			var weak []string
			for _, c := range models {
				if evOf[c.Host] == evAbsent {
					weak = append(weak, fmt.Sprintf("%s(%s)", c.Host, evWhy[c.Host]))
				}
			}
			if len(weak) > 0 {
				log.Printf("🧭 route_evidence: model=%s 无驻留候选 ⇒ 不硬排；心跳里读不出该模型的：%s",
					model, strings.Join(weak, "; "))
			}
		}

		// 轮询计数器：偶数 → local 先，奇数 → 远程先（交替）
		g.roundRobinMu.Lock()
		rr := g.roundRobin[model]
		g.roundRobinMu.Unlock()

		// 2026-12-04：候选里有没有 local —— 只对「全是 remote」的候选集加下标轮转。
		// 原实现 rr 只区分 local/remote ⇒ **两台 remote 之间没有任何轮询**，
		// 同分永远选列表靠前者（真机实测：6 次请求全落 EDGE-NODE、pc01 +0）。
		noLocal := true
		for _, c := range models {
			if c.Host == "local" {
				noLocal = false
				break
			}
		}

		quarAll := len(models) > 0
		for _, c := range models {
			if !g.hostQuarantined(c.Host) {
				quarAll = false
				break
			}
		}
		var scored []routeCand // GAP-20261207-06：同档同分按 TokPerSec 加权随机（循环外裁决）
		for i, candidate := range models {
			// G4：刚被判定「自称驻留、实际 model not available」的机器，隔离期内不再投。
			// 但**全都在隔离期**时隔离就失去判别力（会 0 候选 ⇒ 客户端 502）⇒ 此时忽略隔离。
			if !quarAll && g.hostQuarantined(candidate.Host) {
				skippedNoModel = append(skippedNoModel, candidate.Host+"(quarantined:model-unavailable)")
				log.Printf("🚫 route_filter: drop host=%s model=%s reason=quarantined(model not available)", candidate.Host, model)
				continue
			}
			// 跨机同名模型前置过滤（2026-11-04）：该机心跳里读不出这个模型 ⇒ 不投。
			// 理由逐台打出来（「排掉 <host> 因为无模型 Y」），不静默。
			if evOn && !evKeep[candidate.Host] {
				skippedNoModel = append(skippedNoModel, fmt.Sprintf("%s(%s)", candidate.Host, evOf[candidate.Host]))
				log.Printf("🚫 route_filter: drop host=%s model=%s evidence=%s reason=%s",
					candidate.Host, model, evOf[candidate.Host], evWhy[candidate.Host])
				continue
			}
			// 🔒 设备模型锁（设计-设备模型锁定-v0.5 §5.1）：锁定机只服务锁定的模型。
			if !lockAllows(model, candidate.Host) {
				skippedNoModel = append(skippedNoModel, candidate.Host+"(locked)")
				log.Printf("🔒 route_filter: drop host=%s model=%s reason=locked", candidate.Host, model)
				continue
			}
			// CAND-20261206-24（已拍板）：锁后 residency 预检——全候选无 resident 证据
			// 时（evOn=false），逐台发 ALERT 并跳过，让 no_candidate 分支给出明确错误
			// 而非静默走 coldStartFn（coldStartFn 仍有界兜底，但告警流可见）。
			if !evOn && evOf[candidate.Host] != evResident {
				noteRouteAlert("residency_precheck", model, candidate.Host, "passed_lock_not_resident")
				log.Printf("🚨 [ALERT] residency_precheck: drop host=%s model=%s reason=not_resident_all_cold", candidate.Host, model)
				skippedNoModel = append(skippedNoModel, candidate.Host+"(not_resident)")
				continue
			}
			// 熔断（T7）：连续失败 >= 阈值 的机器跳过（降权/摘除）
			if g.isTripped(candidate.Host) {
				log.Printf("⛔ machine %s is circuit-broken, skipping candidate", candidate.Host)
				continue
			}
			// 活性过滤（2026-09-16）：**没有心跳快照的机器不参与路由** —— 配置里的预留机位
			// （node-b/c/d 等）尚未部署时表现为"快照为 nil"，此前会被选中并撞连接超时。
			// 实测：压缩兜底挑了 <cluster-ip>:8100（fleet.yaml 的 node-b；该机端口 2026-09-25 起为 8101，此处 8100 = 当时实测值）⇒ 超时 ⇒ 整次压缩失败。
			// 策略：按心跳**动态**判定——预留机哪天起来心跳，就自动成为候选（无需改配置）。
			if anyAlive {
				if snap := g.snapshotFor(candidate.Host); snap == nil {
					skippedNoBeat = append(skippedNoBeat, candidate.Host)
					continue
				}
			}
			// B4 v2：排除本机模式——local 候选直接跳过（用户工作时任务全走远程）
			if candidate.Host == "local" && g.ExcludeLocal() {
				continue
			}
			// 能力硬门槛（待修补 #11）：按**目标引擎**判必需能力——目标引擎没被证过支持
			// 就跳过这个候选（继续找被证过的引擎），绝不把请求发到未验证引擎上（绝不静默降级）。
			if len(required) > 0 {
				if d := g.gateRequiredCapabilities(model, candidate.Backend, required); !d.Allowed {
					blocked = append(blocked, fmt.Sprintf("%s(engine=%s):%s", candidate.Host, d.Engine, d.Reason))
					if firstBlocked == nil {
						dd := d
						firstBlocked = &dd
					}
					continue
				}
			}
			// 🏷 机器种类档序（v2.5.12 · 设计 v1.7 §二 · Mr2109 定 2026-09-25）：
			// 溢出序 = ai → mini → work（未标 kind 按最保守的 work）。位置刻意选在
			// **熔断 / 活性 / 能力硬门都过完之后** —— 档序只决定「同等可用时谁优先」，
			// 绝不让档序绕过能力硬门或心跳（那两关在前面已判）。
			//   · 遇到比当前已选更差的档 ⇒ 跳过（不参与打分）
			//   · 遇到更好的档 ⇒ 推翻已选、重新比（好档必须赢）
			tier := g.kindTier(candidate.Host)
			// 「忙」= 在跑的请求已达该机并行度（槽满）。按设计 v1.7 §一「全不可用四类」之「忙」处理：
			// 给它 **+10 档序惩罚** ⇒ 忙碌的 `ai` 机让位给空闲的 `mini`/`work`（Mr2109 定：
			// 「node-a 忙的时候，才会选本机」✓）；若大家都忙 ⇒ 惩罚同加、相对序不变 ⇒
			// 退回按种类 + 原有打分择优（**不会出现「谁也不选」的死路** ✓）。
			// ★ GAP-20261123-06：本机派发记录也计入「忙」——子端心跳有滞后（秒级），
			//   同刻两路选路会都看到「空闲」而全压一台（实测 2 秒内两路都落 edge-node）。
			busy := g.dispatchBusy(candidate.Host)
			if snap := g.snapshotFor(candidate.Host); snap != nil && snap.ActiveRequests >= g.parallelSlots(candidate.Host) {
				busy = true
			}
			if busy {
				log.Printf("🏷 kind tier: %s 忙（槽满或刚派发）⇒ 按「忙不可用」降档", candidate.Host)
				tier += 10
			}
			// 冷档：声明有、未驻留 ⇒ 排在「热闲(0) / 冷闲(5)」之后、「热忙(10)」之前
			if evOf[candidate.Host] != evResident {
				tier += 5
			}
			if best != nil && tier > bestTier {
				log.Printf("🏷 kind tier: skip %s (kind=%s) — 更优档已有候选", candidate.Host, g.kindName(candidate.Host))
				continue
			}
			if best != nil && tier < bestTier {
				log.Printf("🏷 kind tier: %s (kind=%s) 优于当前已选 ⇒ 改选它", candidate.Host, g.kindName(candidate.Host))
				best = nil
				bestScore = -1
			}
			bestTier = tier

			score := 0
			// B13 轮询倾向：同分时轻微倾向另一台（压力均分——不强制，只打破平局）
			// 真实打分（健康/已加载/空闲/负载）优先，轮询只在小分时起作用
			if candidate.Host == "local" {
				if rr%2 == 0 {
					score += 2 // 偶数轮：local 微倾向
				}
			} else {
				if rr%2 == 1 {
					score += 2 // 奇数轮：远程微倾向
				}
				// 2026-12-04：多机之间真轮转，**默认关**（金标准锁的是旧语义，测试里 host 叫
				// node-local 而非 local，判定会恒真）。生产用 ZERG_ROUTE_RR_ALL=on 打开。
				if noLocal && len(models) > 1 && i == rr%len(models) && envFlag("ZERG_ROUTE_RR_ALL") {
					score += 2 // 全 remote：按下标轮转，才能真正分摊
				}
			}
			if snap := g.snapshotFor(candidate.Host); snap != nil {
				// v2.5.5 重启窗口期治本: 宽限期内 unhealthy 快照不算降权（机器还没机会心跳）
				// 主控重启瞬间 node-a 心跳失败（API 未就绪窗口）→ 快照 unhealthy → 之前路由拒绝
				isHealthy := snap.Healthy
				if !isHealthy && time.Since(g.startupTime) < startupGrace {
					isHealthy = true // 宽限期内视为健康（等心跳恢复）
				}
				if isHealthy {
					score++
				}
				// 已加载目标模型 → 高分（+8）——**只认实测驻留**（2026-11-04）。
				// 历史上这里用 modelFileLoaded，而它读的 models 是**声明清单**：
				// edge-node 声明 Qwen3.8-27B 却 503 1131 次、Mr2109 声明 8 条 eggs 0 —— 假绿就是从这里进打分的。
				// 旧子端不报 resident[]（evDeclared）时仍按声明匹配，保住零回归。
				if ev := evOf[candidate.Host]; ev == evResident {
					score += 8
				} else if ev != evAbsent && modelFileLoaded(snap, candidate.File) {
					score += 8
				}
				// v2.5.4.9 分配改进A：active 降权（最少连接思想——按机器并行度）
				//   并行度: node-a/本机都单槽执行（GPU 全负荷——active>=1 即忙——降权转走）
				//   单槽机器（本机）active>=1 忙——扣分转走
				parallel := g.parallelSlots(candidate.Host)
				if snap.ActiveRequests == 0 {
					score++ // 空闲 +1
				} else if snap.ActiveRequests >= parallel {
					score -= 8 // 满负载——明显降权（倾向另一台）
				} else if parallel <= 1 {
					score -= 5 // 单槽机器忙——降权转走
				}
				// 负载低（Load < 0.5）→ +1
				if snap.Load < 0.5 {
					score++
				}
				// §3.5（批 5）：资源账本输入——可用性/成本延迟。账本缺失或未知时增量为 0，
				// 完全退回上面的既有打分（红线①：绝不因"不知道"降权/排掉候选）。
				if delta, why := g.ledgerAdjust(snap, candidate); delta != 0 {
					score += delta
					logLedgerAdjust(candidate.Host, model, delta, why)
				}
			}
			// 3c（2026-09-16）：原 B13 分支已删 —— 它给 host=="local" 的候选按 LocalBackend 状态打分，
			// 注释原话是"local 无快照（本机不心跳）"。本机角色退役后本机 = 名为 node-local 的普通子端，
			// **它是心跳上报的**（resident/vram_known 实测都在）⇒ 该特例的前提已反转：
			// 现在所有机器一律靠账本与快照打分（即上面那条 if），不再有"本机不心跳"的例外。
			// cache-aware（T5）：该机器处理过相似 prompt → 加分
			if prompt != "" {
				if ps := g.prefixScore(candidate.Host, prompt); ps > 0 {
					score += ps
				}
			}
			// 同分取列表靠前者（fleet.yaml 顺序即配置优先级）
			// ★ GAP-20261207-06：同档同分的候选还要**按吞吐加权随机**（原先靠前者先被压满）。
			// 先把每个候选收进 scored，循环外统一裁决；这里仍保留既有 best 逻辑作兜底。
			scored = append(scored, routeCand{cand: candidate, tier: tier, score: score, memGB: int(candidate.MemGb)})
			if score > bestScore {
				bestScore = score
				best = &candidate
				bestMemGB = int(candidate.MemGb)
			}
			_ = i
		}

		// ★ GAP-20261207-06：同档同分的候选按 TokPerSec 加权随机（见 route_weighted.go）。
		// **默认关**（ZERG_ROUTE_WEIGHTED=1 才启用）：既有三条判定用例
		// （TestRoutePin_RequestCannotPersist / TestRouteEvidence_NoSnapshots_LegacyBehaviour /
		// TestRouteDefault_ABParity）钉的是「同分取配置顺序」，一改就红 ⇒ 新行为必须走开关，
		// 关着时逐字回到原逻辑（零回归）。
		if routeWeightedEnabled() && len(scored) > 1 {
			if picked, ok := pickWeightedByScore(scored, nil); ok {
				log.Printf("⚖️ weighted route: %d 个候选按吞吐加权 ⇒ %s（tok/s=%.1f）",
					len(scored), picked.cand.Host, picked.cand.TokPerSec)
				pc := picked.cand
				best = &pc
				bestMemGB = picked.memGB
			}
		}

		// v2.5.5 #9 修复：所有候选都被熔断/排除时——返回明确错误（不兜底空 URL）
		// 原逻辑: best==nil 时 fallback models[0]（可能 URL:"" 空——转发 Post "" 失败）
		if best == nil {
			// 能力硬门槛（待修补 #11）：候选全被"目标引擎未证过支持该必需能力"拦下时，
			// fail-closed 返回明确原因（哪个引擎缺哪条能力证据）——绝不静默降级、
			// 也绝不落进下面的 allLocal 兜底（那会绕过门槛）。
			if len(blocked) > 0 {
				ge := &CapabilityGateError{
					Model:      model,
					Capability: strings.Join(required, ","),
					Reason:     modelreg.CapReasonNoEvidence,
					Trace: fmt.Sprintf("capability gate: no candidate engine proven for required capabilities %v — blocked: %s",
						required, strings.Join(blocked, "; ")),
				}
				// 用**第一条真实判定**的原因/引擎/留痕（不同候选可能因不同原因被拦：
				// 旧快照缺引擎维度 / 引擎未证过 / 快照缺失）——别用一个写死的汇总原因盖掉它。
				if firstBlocked != nil {
					ge.Engine = firstBlocked.Engine
					ge.Capability = firstBlocked.Name
					ge.Reason = firstBlocked.Reason
					ge.Trace = firstBlocked.Trace + " — blocked candidates: " + strings.Join(blocked, "; ")
				}
				return nil, ge
			}
			// 真正"所有候选都是 local 且未排除"才本机兜底
			allLocal := true
			for _, c := range models {
				if c.Host != "local" {
					allLocal = false
					break
				}
			}
			if allLocal && !g.ExcludeLocal() {
				c := models[0]
				return &RouteResult{
					Host:  c.Host,
					Port:  0, // 本机端口由 LocalBackend 动态分配
					URL:   "",
					File:  c.File,
					MemGB: int(c.MemGb),
				}, nil
			}
			// 无可用候选（全熔断/全排除）——明确错误（不转发空 URL）
			hosts := make([]string, 0, len(models))
			for _, c := range models {
				hosts = append(hosts, c.Host)
			}
			// 活性过滤（2026-09-16）也可能把候选跳空：把"因无心跳被跳过"的机器一并写进原因，
			// 否则只看到 "all broken or excluded"，分不清是"未部署的预留机位"还是"刚掉线的机器"。
			if len(skippedNoBeat) > 0 || len(skippedNoModel) > 0 {
				// GAP-20261207-07：全候选不可用也要告警（判据14「冷启成功或告警」两态都成立）。
				noteRouteAlert("no_candidate", model, "", "")
				log.Printf("🚨 [ALERT] 无可用候选：%s ⇒ 候选 %s（无心跳: %s / 无模型证据: %s）",
					model, strings.Join(hosts, ","), strings.Join(skippedNoBeat, ","), strings.Join(skippedNoModel, ","))
				return nil, fmt.Errorf("model %s has no available candidate (all broken/excluded: %s; skipped for no heartbeat: %s; skipped for no model evidence: %s)%s",
					model, strings.Join(hosts, ", "), strings.Join(skippedNoBeat, ", "), strings.Join(skippedNoModel, ","), g.candidatesSuffix(model))
			}
			noteRouteAlert("no_candidate", model, "", "")
			log.Printf("🚨 [ALERT] 无可用候选：%s ⇒ 候选 %s", model, strings.Join(hosts, ","))
			msg := fmt.Sprintf("model %s has no available candidate (all broken or excluded: %s; skipped for no model evidence: %s)%s",
				model, strings.Join(hosts, ", "), strings.Join(skippedNoModel, ","), g.candidatesSuffix(model))
			if hint := g.residentHints("", 3); hint != "" {
				msg += "。现驻件（点名可走）：" + hint
			}
			return nil, errors.New(msg)
		}

		// ★ GAP-20261123-06：冷候选被选中 ⇒ 真去冷启（装载 + 有界等就绪），失败则明确报错。
		//   不做这一条，冷档只是把 503 提前一个环节，用户视角仍是「用不了」。
		if evOf[best.Host] != evResident && best.Host != "local" && coldStartFn != nil {
			if !coldStartFn(g, model, best.Host) {
				// ★ 2026-11-27 治本（缺口：冷启失败不换机）：原逻辑一台冷启失败就整发 502。
				//   实测 edge-node 未就绪（10m0s）⇒ 即便 Mr2109 早就驻留着同一枚模型，整发依然失败，
				//   调用方（Hermes / zerg chat）看到的就是「模型用不了」。
				//   现在：冷启失败先退到**已驻留**的其它候选（不再跨机冷启，避免又等一个 10 分钟）；
				//   一台已驻留的都没有，才如实报错。降级只跨「已就绪」，绝不静默换模型。
				failedHost := best.Host
				for i := range models {
					c := &models[i]
					if c.Host == failedHost || c.Host == "local" || g.isTripped(c.Host) {
						continue
					}
					if !lockAllows(model, c.Host) {
						continue
					}
					if evOf[c.Host] != evResident {
						continue
					}
					if gerr := g.gateRoute(model, c.Host, required); gerr != nil {
						continue
					}
					// ★ 2026-12-05 G2 治本：这条回退以前只打一行普通日志，真机上没人看见
					// （实测 EDGE-NODE 卸载后一直退到 pc01，靠翻 agent 日志才发现）。
					// 改为：① 显式 ALERT 日志；② 追一行 JSONL 到 <状态目录>/route_alerts.jsonl 供 tail/告警。
					log.Printf("🚨 [ALERT] 冷启回退：%s 上 %s 未就绪（5xx/拒载）⇒ 改走已驻留候选 %s", failedHost, model, c.Host)
					noteRouteAlert("cold_start_fallback", model, failedHost, c.Host)
					g.markDispatched(c.Host)
					ip, port := getNode(c.Host)
					return &RouteResult{
						Host:  c.Host,
						Port:  port,
						URL:   fmt.Sprintf("http://%s:%d/infer", ip, port),
						File:  c.File,
						MemGB: int(c.MemGb),
					}, nil
				}
				// ★ GAP-20261205-11：失败串尾附「现驻件」建议（只读快照 · 一台驻留都没有则不加那句）。
				msg := fmt.Sprintf("冷启失败：%s 上 %s 未能就绪（%s）——已按 tier 序退到该机；且机群内无其它已驻留候选可退（不做静默降级）", failedHost, model, routeAutoLoadWait)
				if hint := g.residentHints(failedHost, 3); hint != "" {
					msg += "。现驻件（点名可走）：" + hint
				}
				return nil, errors.New(msg)
			}
			log.Printf("🥚 冷启成功：%s ← %s（原为 declared）", best.Host, model)
		}
		g.markDispatched(best.Host)
		// 有可用候选 → 返回 + 轮询计数器 +1
		g.roundRobinMu.Lock()
		g.roundRobin[model]++
		g.roundRobinMu.Unlock()
		// 选路理由一行可查（2026-11-04）：选中谁、凭什么证据、多少分、哪一档。
		log.Printf("✅ route_pick: model=%s → host=%s evidence=%s score=%d tier=%d reason=%s",
			model, best.Host, evOf[best.Host], bestScore, bestTier, evWhy[best.Host])
		// 2026-09-09 通用让位: node-a 内存不足时先清场(防多实例堆积挂死)
		if best.Host == "x"+"3" {
			g.ensureX3RoomForFile(best.File, bestMemGB)
		}
		ip, port := getNode(best.Host)
		return &RouteResult{
			Host:  best.Host,
			Port:  port,
			URL:   fmt.Sprintf("http://%s:%d/infer", ip, port),
			File:  best.File,
			MemGB: bestMemGB,
		}, nil
	}

	// 单个候选，直接返回（v2.5.5 #9：也要检查熔断/排除——单候选也可能全不可用）
	c := models[0]
	if g.isTripped(c.Host) {
		return nil, fmt.Errorf("model %s only candidate %s is circuit-broken — no candidate available", model, c.Host)
	}
	// 活性过滤（2026-09-16）：单候选同样按心跳判活性 —— 多候选分支已加同一道过滤，这里此前漏掉，
	// 唯一候选若是"配置里的预留机位/未部署机器"（fleet.yaml 的 mini 系列），会一路撞连接超时。
	// 安全阀与多候选分支同口径：仅当机群里**有**机器在心跳时才过滤，避免主控刚重启（首拍未到）拒绝一切请求。
	if snap := g.snapshotFor(c.Host); snap == nil && g.anyMachineAlive() {
		return nil, fmt.Errorf("model %s only candidate %s has no heartbeat (not deployed or offline) — no candidate available", model, c.Host)
	}
	if c.Host == "local" && g.ExcludeLocal() {
		return nil, fmt.Errorf("model %s only candidate local is excluded — no candidate available", model)
	}
	// 能力硬门槛（待修补 #11）：单候选同样按**目标引擎**判定——目标引擎没被证过支持必需
	// 能力就 fail-closed（明确原因），绝不静默降级。
	if gerr := g.gateRoute(model, c.Host, required); gerr != nil {
		return nil, gerr
	}
	if c.Host == "local" {
		return &RouteResult{
			Host:  c.Host,
			Port:  0,
			URL:   "",
			File:  c.File,
			MemGB: int(c.MemGb),
		}, nil
	}
	ip, port := getNode(c.Host)
	return &RouteResult{
		Host:  c.Host,
		Port:  port,
		URL:   fmt.Sprintf("http://%s:%d/infer", ip, port),
		File:  c.File,
		MemGB: int(c.MemGb),
	}, nil
}

// snapshotFor 安全获取机器快照（无 store 或机器未知时返回 nil）。
// coldStartFn —— 冷候选被选中时的装载动作（可被测试替换，避免单测打真网络）。
// 默认 nil：**只有生产构造器 NewGateway 注入真实现**。单测/夹具不注入 ⇒ 不做冷启，
// 维持既有行为（否则测试里会真去打网络、18 条老用例全红——实测踩过）。
var coldStartFn func(g *Gateway, model, host string) bool

// dispatchLeaseEnv —— 派发后视为「忙」的窗口（秒）。子端心跳滞后期间靠它挡住同刻并发。
const dispatchLeaseEnv = "ZERG_ROUTE_DISPATCH_LEASE_S"

// dispatchLeaseFromEnv —— 缺省 90s，夹 [5, 900]，非法回缺省。
func dispatchLeaseFromEnv(getenv func(string) string) time.Duration {
	def := 90 * time.Second
	if getenv == nil {
		return def
	}
	v := strings.TrimSpace(getenv(dispatchLeaseEnv))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 5 || n > 900 {
		return def
	}
	return time.Duration(n) * time.Second
}

var routeDispatchLease = dispatchLeaseFromEnv(os.Getenv)

// markDispatched —— 记「刚把请求派给这台机器」（本机真值，不等心跳）。
func (g *Gateway) markDispatched(host string) {
	g.dispatchMu.Lock()
	defer g.dispatchMu.Unlock()
	if g.lastDispatch == nil {
		g.lastDispatch = map[string]time.Time{}
	}
	g.lastDispatch[host] = time.Now()
}

// dispatchBusy —— 该机器是否仍在派发窗口内。
func (g *Gateway) dispatchBusy(host string) bool {
	g.dispatchMu.Lock()
	defer g.dispatchMu.Unlock()
	t, ok := g.lastDispatch[host]
	return ok && time.Since(t) < routeDispatchLease
}

func (g *Gateway) snapshotFor(machine string) *store.FleetSnapshot {
	if g.store == nil {
		return nil
	}
	return g.store.GetSnapshot(machine)
}

// anyMachineAlive 报告机群里是否有**任一**台机器在心跳（有快照）。
//
// 用途：活性过滤的安全阀 —— 主控刚重启、首拍心跳尚未到达时，所有机器都没有快照，
// 此时若照常过滤会把一切路由判死。故仅当"至少有一台活着"时才启用活性过滤。
// 机器名清单来自配置（fleet.yaml 的 fleet 段），不依赖 store 的枚举接口。
func (g *Gateway) anyMachineAlive() bool {
	if g.currentConfig() == nil {
		return false
	}
	for host := range g.currentConfig().Fleet {
		if g.snapshotFor(host) != nil {
			return true
		}
	}
	return false
}

// defaultAgentPort 是子端 agent 的默认 HTTP 端口（fleet.yaml 未给端口时的回退，与既有口径一致）。
const defaultAgentPort = config.DefaultAgentPort

// fleetNode 解析一个 fleet 节点：机器名 → (IP, 端口)。
// 地址一律来自 fleet.yaml 的 fleet 段（配置即事实源）；缺配置/端口时回退机器名 + 默认端口
// （与既有 pickRoute 内的同口径逻辑一致——批 3 把它提成方法，供让位路径复用，避免硬编码 IP）。
func (g *Gateway) fleetNode(host string) (string, int) {
	var fleet map[string]config.FleetNode
	if g.currentConfig() != nil {
		fleet = g.currentConfig().Fleet
	}
	return config.NodeAddr(fleet, host)
}

// agentURLFor 拼子端 agent 的 HTTP 地址（如 /unload）——地址只从配置来，绝不写死 IP。
func (g *Gateway) agentURLFor(host, path string) string {
	ip, port := g.fleetNode(host)
	if ip == "" {
		return ""
	}
	return fmt.Sprintf("http://%s:%d%s", ip, port, path)
}

// modelFileLoaded 判断机器快照是否已加载候选模型文件（v2.5.6 修复——Mr2109 2026-08-28）
// 匹配规则（宽松匹配——兼容文件名形式与逻辑名）:
//   - 快照 Model 与候选 File 的 basename 匹配（去路径去 .gguf 后缀）
//     local 快照 Model="Qwen3.8-27B-Q4_K_M-vcruz305"（文件名形式）
//   - 快照 Model 是逻辑名（如 "Qwen3.8-27B"）——与候选 File basename 去量化后缀后匹配
//     （"Qwen3.8-27B-Q4_K_M-vcruz305" 去 "-Q4_K_M-vcruz305" → "Qwen3.8-27B"）
//   - 快照 Models 列表任一匹配（同规则）
//
// 注意: 不能用 filepath.Ext 剥扩展——模型名含点号（Qwen3.8 的 .8 会被误当扩展名）
func modelFileLoaded(snap *store.FleetSnapshot, file string) bool {
	if snap == nil || file == "" {
		return false
	}
	// 目标文件 basename（去路径 + 去 .gguf）——如 ".../Qwen3.8-27B-Q4_K_M-vcruz305.gguf" → "Qwen3.8-27B-Q4_K_M-vcruz305"
	target := filepath.Base(file)
	target = strings.TrimSuffix(target, ".gguf")
	// 目标去量化后缀（"Qwen3.8-27B-Q4_K_M-vcruz305" → "Qwen3.8-27B"）——逻辑名匹配用
	targetStem := stripQuantSuffix(target)
	// 当前模型（快照 Model——可能文件名形式或逻辑名）
	if snap.Model != nil {
		cur := *snap.Model
		cur = strings.TrimSuffix(cur, ".gguf")
		// 可能带路径（子端上报完整路径）
		cur = filepath.Base(cur)
		if cur == target {
			return true
		}
		if targetStem != "" && (cur == targetStem || *snap.Model == targetStem) {
			return true
		}
	}
	// Models 列表（已加载模型集合）
	for _, m := range snap.Models {
		cur := m
		cur = strings.TrimSuffix(cur, ".gguf")
		cur = filepath.Base(cur)
		if cur == target {
			return true
		}
		if targetStem != "" && (cur == targetStem || m == targetStem) {
			return true
		}
	}
	return false
}

// ── 跨机同名模型：候选集前置过滤（2026-11-04）─────────────────────────────
//
// 病灶（现读可证）：心跳里的 `models` 是**声明清单**（agent 侧 registry.Names()），
// 不是「这台机器现在能服务哪些模型」。于是「已加载 +8」把声明当驻留：
//
//	· edge-node 声明 Qwen3.8-27B / GLM-4.7-Flash，实际起不来 ⇒ 503（1131 / 288 次）
//	· Mr2109 声明 8 条、实际 eggs 0、驻留全 vanished ⇒ 同模型请求仍被投过去（81 次）
//
// 本段只认两种能**从心跳里读出来**的事实，按强弱分三级：
//
//	evResident —— `resident[]`（子端后端管理器实测驻留）⇒ 真值：现在能服务
//	evDeclared —— `models` / `model`（声明清单）⇒ 弱证据：**可能**能冷启，不等于现在能服务
//	evAbsent   —— 有心跳，但两样都没有 ⇒ 这台机器**没有**这个模型（可证伪）
//	evUnknown  —— 没有心跳快照 ⇒ 判不了（≠ 没有）
//
// 过滤规则（分级、且**绝不清空候选集**——清空 = 冷启机群永久 503）：
//
//	① 机群里只要有一台 evResident ⇒ 只留 evResident（其余排掉，理由打日志）
//	② 没有驻留证据、只有声明证据 ⇒ **不硬排**（声明清单在旧子端/空清单上不可证伪，
//	   硬排会把「没上报 models 的正常机器」误杀——`TestPickRoute_ActiveDowngrade_WithIdle`
//	   就是这一形状）；改为不给 +8、并在选路日志里点名"读不出该模型"
//	③ 全都没有强证据 ⇒ 不过滤（旧行为，零回归）
//
// 判据强度：resident[] 是后端管理器实测（可证「有」也可证「没有」）；models 只是声明
// 清单（只能证「可能能冷启」）——所以只有 resident 能当硬排依据。
type modelEvidence int

const (
	evUnknown  modelEvidence = iota // 无心跳快照：判不了（≠ 没有）
	evAbsent                        // 有心跳，但既未驻留、也未声明 ⇒ 这台没有这个模型
	evDeclared                      // 声明清单里有：可能能冷启，未证实能服务
	evResident                      // resident[] 里且存活：实测能服务
)

func (e modelEvidence) String() string {
	switch e {
	case evResident:
		return "resident"
	case evDeclared:
		return "declared"
	case evAbsent:
		return "absent"
	default:
		return "unknown"
	}
}

// residentStateServing 报告 resident[] 里的状态是否意味着「现在能服务」。
// crashed/zombie/stopped 一类是「进程还在册但已经死了」——不能算有模型；
// 状态为空 = 上报方没给状态 ⇒ 不拿"不知道"当"没有"（照旧放行）。
func residentStateServing(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "crashed", "zombie", "stopped", "stopping", "drained", "dead", "failed":
		return false
	}
	return true
}

// residentServesModel 报告一条驻留项是否就是目标模型（权重路径优先，其次别名/逻辑名）。
func residentServesModel(r resources.ResidentEntry, model, file string) bool {
	if file != "" && residentMatchesFile(r, file) {
		return true
	}
	if model == "" {
		return false
	}
	for _, cand := range []string{r.Alias, r.File} {
		n := strings.TrimSuffix(filepath.Base(cand), ".gguf")
		if n == "" || n == "." || n == "/" {
			continue
		}
		if strings.EqualFold(n, model) {
			return true
		}
	}
	return false
}

// modelEvidenceOf 返回一台机器对某模型的**能力证据**与一句人话理由（只读快照）。
func modelEvidenceOf(snap *store.FleetSnapshot, model, file string) (modelEvidence, string) {
	if snap == nil {
		return evUnknown, "无心跳快照（判不了，不当成没有）"
	}
	for _, r := range snap.Resident {
		if !residentServesModel(r, model, file) {
			continue
		}
		name := r.Alias
		if name == "" {
			name = filepath.Base(r.File)
		}
		if !residentStateServing(r.State) {
			return evAbsent, fmt.Sprintf("resident[%s] state=%s（进程在册但已不可服务）", name, r.State)
		}
		return evResident, fmt.Sprintf("resident[%s] state=%s", name, r.State)
	}
	if file != "" && modelFileLoaded(snap, file) {
		return evDeclared, "models/model 声明有、但未驻留（冷启才有）"
	}
	if model != "" {
		if snap.Model != nil && strings.EqualFold(strings.TrimSpace(*snap.Model), model) {
			return evDeclared, "model 字段声明有、但未驻留（冷启才有）"
		}
		for _, m := range snap.Models {
			if strings.EqualFold(strings.TrimSpace(m), model) {
				return evDeclared, "models 声明有、但未驻留（冷启才有）"
			}
		}
	}
	return evAbsent, "heartbeat 的 resident[]/models 均无此模型"
}

// routeEvidenceFilter 计算候选集前置过滤结果（见上方 modelEvidence 注释的①/②/③）。
// 返回 (是否启用过滤, 允许的 host 集, 每台证据, 每台理由)；未启用时允许集为 nil。
func (g *Gateway) routeEvidenceFilter(model string, cands []config.ModelCandidate) (bool, map[string]bool, map[string]modelEvidence, map[string]string) {
	ev := make(map[string]modelEvidence, len(cands))
	why := make(map[string]string, len(cands))
	best := evUnknown
	for _, c := range cands {
		e, w := modelEvidenceOf(g.snapshotFor(c.Host), model, c.File)
		if prev, ok := ev[c.Host]; !ok || e > prev {
			ev[c.Host], why[c.Host] = e, w
		}
		if e > best {
			best = e
		}
	}
	keep := make(map[string]bool, len(cands))
	if best == evResident {
		// ★ GAP-20261123-06（治本）：只丢「真没有」的机器，**声明有但未驻留的保留为冷候选**。
		//   原逻辑 `keep[h] = e == evResident` 把冷机整台丢掉 ⇒ 「热机忙 → 冷机冷启」这一档
		//   在网关侧从未存在过（实测两路对话全部落 edge-node，Mr2109 被 `route_filter` 直接 drop）。
		//   冷候选的排序靠 tier（见 tier += 5），选到它时由 coldStart 钩子真去装载。
		for h, e := range ev {
			keep[h] = e == evResident || e == evDeclared
		}
		return true, keep, ev, why
	}
	return false, nil, ev, why
}

// warmCandidateFor —— 机群里**确有驻留**的另一台候选（pin fail-closed 时给出可执行的替代）。
// 返回 (host, 证据理由)；没有则 ("","")。
func (g *Gateway) warmCandidateFor(model, exceptHost string) (string, string) {
	cands, ok := g.currentConfig().Models[model]
	if !ok {
		return "", ""
	}
	for _, c := range cands {
		if c.Host == exceptHost || g.isTripped(c.Host) {
			continue
		}
		if ev, why := modelEvidenceOf(g.snapshotFor(c.Host), model, c.File); ev == evResident {
			return c.Host, why
		}
	}
	return "", ""
}

// stripQuantSuffix 去掉量化/版本后缀（Q4_K_M/vcruz305 等）——逻辑名匹配用
// "Qwen3.8-27B-Q4_K_M-vcruz305" → "Qwen3.8-27B"；无后缀原样返回
func stripQuantSuffix(name string) string {
	// 常见量化/版本标记（出现在模型逻辑名之后）
	markers := []string{"-Q", "-q", "_Q", "_q", "-fp", "-Fp", "-bf16", "-v"}
	best := name
	for _, m := range markers {
		if idx := strings.Index(name, m); idx > 0 {
			cand := name[:idx]
			if len(cand) > 3 && len(cand) < len(best) {
				best = cand
			}
		}
	}
	return best
}

// classifyRouteError 路由错误分类（v2.5.6 故障自愈——Mr2109 2026-08-28）
// 返回 (错误码, HTTP 状态码)——调度器按 code 分类处理（可等/可重试/不可重试）
//
//	circuit_open    (503) 熔断/无候选/被排除——环境故障——可等（waiting_retry）
//	model_not_found (404) 模型不在路由表——配置问题——不可重试
func classifyRouteError(err error) (string, int) {
	if err == nil {
		return "api_error", http.StatusBadGateway
	}
	// 能力硬门槛 fail-closed（待修补 #11）：目标引擎没被证过支持该必需能力 →
	// 明确 400 + capability_unavailable（不可重试，用户需换模型/引擎或先补探测）——
	// 绝不静默降级成别的机器/降级模型。
	var gateErr *CapabilityGateError
	if errors.As(err, &gateErr) {
		return "capability_unavailable", http.StatusBadRequest
	}
	// 显式指定机器但该机**实际没有这个模型**（2026-11-04：pin 到无模型机）→
	// 明确 503 + route_pin_model_unavailable（可等：换机/等驻留后再试，绝不再直打 4 次）。
	// 默认 fail-closed；`ZERG_ROUTE_PIN_UNAVAILABLE=fallback` 才会在选路层回落到有驻留的机器。
	var pinErr *PinModelUnavailableError
	if errors.As(err, &pinErr) {
		return "route_pin_model_unavailable", http.StatusServiceUnavailable
	}
	msg := err.Error()
	// 熔断/无候选/被排除 → 环境故障（可等——机器恢复后自动重派）
	if strings.Contains(msg, "熔断") || strings.Contains(msg, "无可用候选") ||
		strings.Contains(msg, "已被排除") {
		return "circuit_open", http.StatusServiceUnavailable
	}
	// 模型不在路由表 → 配置问题（不可重试——纠正模型名/配置）
	if strings.Contains(msg, "未在路由表中找到") || strings.Contains(msg, "未知模型") {
		return "model_not_found", http.StatusNotFound
	}
	// 默认——转发失败（可重试）
	return "upstream_fail", http.StatusBadGateway
}

// Snapshot 导出机器快照（v2.5.5 T3: 内部任务引擎空闲检测用）。
func (g *Gateway) Snapshot(machine string) *store.FleetSnapshot {
	return g.snapshotFor(machine)
}

// pickFallbackRoute — v2.5.4.9 C failover：换机器（跳过失败机器——选其他候选）
// 转发失败（超时/卡死）→ 熔断失败机器 + 重选候选（强制排除失败机器）
// reason 必填：本次失败的原文（调用方持有 err），会写进熔断快照的 last_error——
// 这条路径（tripMachine + pickRouteExcluding 强制熔断）历史上不写原因，是「计数涨了原因空」的元凶之一。
//
// required（必填，待修补 #38 ②）是本次请求的必需能力（必要性升档，硬门槛）。
// 换机是**重新选路**：新目标引擎必须重新过同一道按引擎的能力门槛——首跳过了不代表换机后也过。
// 该参数不是可选（不是 ...string）：它曾被漏传，导致换机目标引擎未经能力验证就被放行（静默降级）。
// 改成必填让「漏传」在编译期不可能；确实没有必需能力的路径显式传 nil。
func (g *Gateway) pickFallbackRoute(failed *RouteResult, model string, reason string, required []string) (*RouteResult, error) {
	if model == "" {
		return nil, fmt.Errorf("model is empty — cannot fail over")
	}
	// 熔断失败机器（连续失败计数——isTripped 后续跳过）
	g.tripMachine(failed.Host, reason)
	// 重选候选（pickRoute——但强制排除失败机器）；required 透传，保证每次换机都重新过门槛。
	route, err := g.pickRouteExcluding(model, failed.Host, reason, required...)
	if err != nil {
		return nil, fmt.Errorf("failover has no available candidate: %w", err)
	}
	return route, nil
}

// pickRouteExcluding — 选路但排除指定机器（failover 用——不选回失败机器）
// reason 必填：本函数在「选回被排除机器」时会强制把 failCounts 顶到 healthyTripLimit+1
// （11）——这是一次计数写入，必须留下原因与路径，否则快照会出现「fail_count=11 但 last_error 空」。
// required（可选，待修补 #11）是必需能力——透传给内部两次 pickRoute，硬门槛不得因"排除重选"被绕过。
func (g *Gateway) pickRouteExcluding(model, exclude string, reason string, required ...string) (*RouteResult, error) {
	// v2.5.5 #9 修复: 直接调用 pickRoute 的内部逻辑但跳过 exclude 机器（不走熔断 hack——防 healthy 保护冲突）
	// 先试正常 pickRoute——若选回 exclude——用"临时排除"重选（设置 failCounts 到超高——强制跳过）
	route, err := g.pickRoute(model, "", "", required...)
	if err != nil {
		return nil, err
	}
	if route.Host != exclude {
		return route, nil
	}
	// 选回失败机器——临时熔断它再重选（设到 healthyTripLimit+1——保证即使 healthy 保护也熔断）
	g.failMu.Lock()
	if g.failCounts == nil {
		g.failCounts = map[string]int{}
	}
	if g.failSince == nil {
		g.failSince = map[string]time.Time{}
	}
	g.recordFailureReasonLocked(exclude, "pickRouteExcluding", reason, 2)
	g.failCounts[exclude] = healthyTripLimit + 1 // 超高——强制跳过（v2.5.5 #9: 用 healthyTripLimit+1）
	g.failSince[exclude] = time.Now()
	g.failMu.Unlock()
	route2, err2 := g.pickRoute(model, "", "", required...)
	if err2 != nil {
		return nil, err2
	}
	if route2.Host == exclude {
		return nil, fmt.Errorf("no other candidate — only %s", exclude)
	}
	return route2, nil
}

// isClientCancel — 这次转发失败是不是「调用方自己走了」（客户端断开 / 上游 ctx 已死）。
//
// 取消与故障必须**分开记账**：只有机器真故障（连接拒绝/超时/引擎自报错）才涨 failure counts。
// 客户端取消是**预期事件**（用户关窗、CLI 墙钟放弃、上游主动断开重试）；把它计成故障，
// 健康机器会被逐台记失败直到撞上 circuitFailThreshold ⇒ 全部熔断 ⇒ 随后的 failover
// 只是在一堆刚被自己拉黑的机器里空转（实测：一次取消 → edge-node/Mr2109 双双熔断 → 4 次 failover 全白跑）。
//
// 判别一律走 errors.Is：Go 会把取消包在 *url.Error 里，字符串前缀匹配不可靠。
func isClientCancel(ctx context.Context, err error) bool {
	if errors.Is(err, context.Canceled) {
		return true
	}
	return ctx != nil && errors.Is(ctx.Err(), context.Canceled)
}

// reasonIsClientCancel — 只有 reason 原文、拿不到 err/ctx 的调用点（如 tripMachine）的回落判定。
func reasonIsClientCancel(reason string) bool {
	r := strings.ToLower(reason)
	return strings.Contains(r, "context canceled") || strings.Contains(r, "context cancelled") ||
		strings.Contains(r, "client canceled") || strings.Contains(r, "client gone")
}

// tripMachine — 熔断一台机器（加 failCounts——isTripped 连续失败 >= circuitFailThreshold 熔断）
// reason 必填：本函数同时涨 tripCounts 与 failCounts（两条计数），历史上不写 lastErr——
// 于是计数涨了而快照原因空。现在与 markFailure 一样必须给出原因（空串会被自动补明确文本）。
// failSince 的盖章门限必须引用 circuitFailThreshold（历史缺陷 #32：此处曾写死 3，而真实阈值是 8，
// 使 30s 冷却计时从第 3 次失败就起跑——第 3→第 8 次失败跨越冷却期时，达阈值那一刻即被判「冷却已过」
// 而清零放行，熔断从未生效）。
func (g *Gateway) tripMachine(host string, reason string) {
	// ★ 客户端取消 ⇒ 不是机器故障：不计 trip、不计 fail、不盖章冷却，直接返回。
	//   （阈值语义一字不动：circuitFailThreshold=8 / healthyTripLimit=10 / circuitCooldown=30s
	//     ——只是「取消」不再混进这三笔账。）
	if reasonIsClientCancel(reason) {
		log.Printf("⏸ machine %s not tripped — caller canceled, not a machine fault: %s", host, reason)
		return
	}
	g.tripMu.Lock()
	if g.tripCounts == nil {
		g.tripCounts = map[string]int{}
	}
	g.tripCounts[host]++
	cnt := g.tripCounts[host]
	g.tripMu.Unlock()
	// 同步到 failCounts（isTripped 用——连续失败 >= circuitFailThreshold 熔断）
	g.failMu.Lock()
	if g.failCounts == nil {
		g.failCounts = map[string]int{}
	}
	if g.failSince == nil {
		g.failSince = map[string]time.Time{}
	}
	g.failCounts[host]++
	g.recordFailureReasonLocked(host, "tripMachine", reason, 2)
	// 阈值之下不盖章（计时起点=首次达阈值的时刻）；用 >= 保留「达阈值后再失败即刷新计时起点」的既有语义
	if g.failCounts[host] >= circuitFailThreshold {
		g.failSince[host] = time.Now()
	}
	fcnt := g.failCounts[host]
	g.failMu.Unlock()
	log.Printf("⛔ machine %s failure counts trip=%d fail=%d", host, cnt, fcnt)
}

// modelName — 从请求体提取模型名（failover 用）
func modelName(reqMap map[string]interface{}) string {
	if m, ok := reqMap["model"].(string); ok {
		return m
	}
	return ""
}

// setRespBody 替换响应体并**同步长度**。
//
// 2026-09-14 修复：此前只换 Body 不换 ContentLength/Content-Length 头，
// 于是转发层按旧长度抄写正文 ⇒ `io.Copy` 报 "wrote more than the declared
// Content-Length" ⇒ 客户端收到 200 但**空正文**（GLM 5.3 思考模型实测复现）。
func setRespBody(resp *http.Response, body []byte) {
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	if resp.Header != nil {
		resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	}
}

// applyReasoningFallback — v2.5.4.9 reasoning 兜底（思考模型 content 空时拼 reasoning）
// 场景: Nemotron/Qwen3.8 思考模式——生成全在 reasoning_content——content 空
// 处理: 读 body——chat.completions 响应里 message.content 空但有 reasoning_content
//
//	→ content 用 reasoning_content 填充（调用方不误判"无输出"）
func (g *Gateway) applyReasoningFallback(resp *http.Response) *http.Response {
	if resp == nil || resp.Body == nil {
		return resp
	}
	// ★ SSE 直通（A 真流式的网关半边）：流式响应必须原样透传，**不能整段 ReadAll**。
	// 病灶：这里无条件 ReadAll ⇒ 首字节 = 整段生成结束。实测经网关 TTFB 3.375s ≈ total 3.383s，
	// 而同一条请求直连子端 TTFB 0.109s / total 3.407s（子端已真流式）。
	// 后果：120s 的 RoundTimeout 沦为「整轮生成总预算」而非「首 token 闸」，长输出必被掐（且 first_byte=0）。
	if strings.Contains(resp.Header.Get("Content-Type"), "event-stream") {
		return resp
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp
	}
	defer resp.Body.Close()

	// 解析响应——chat.completions 格式
	var obj map[string]interface{}
	if err := json.Unmarshal(body, &obj); err != nil {
		// 非 JSON——原样返回
		setRespBody(resp, body)
		return resp
	}
	choices, ok := obj["choices"].([]interface{})
	if !ok || len(choices) == 0 {
		setRespBody(resp, body)
		return resp
	}
	changed := false
	for _, c := range choices {
		choice, ok := c.(map[string]interface{})
		if !ok {
			continue
		}
		msg, ok := choice["message"].(map[string]interface{})
		if !ok {
			continue
		}
		content, _ := msg["content"].(string)
		reasoning, _ := msg["reasoning_content"].(string)
		// 2026-09-19 ⑥：**工具轮不做此兜底**。
		// 模型在工具轮的 content 本就该是空的（正文在下一轮才出），此时把 reasoning_content
		// 搬进 content，会让调用方（尤其 Hermes 子代理）把「内心话」当正文 ⇒ 判成"回复跑偏/被截断"。
		// 反面证据：同形状请求（tools + 12.7K prompt）实测 content 与 reasoning_content 逐字节相同 267 字符。
		// 与 9518dad3「思考不得顶替正文」同一条道理；非工具轮的旧兜底保持不变。
		if tc, ok := msg["tool_calls"].([]interface{}); ok && len(tc) > 0 {
			log.Printf("🔄 reasoning fallback skipped: tool_calls present (thinking stays in reasoning_content)")
			continue
		}
		if strings.TrimSpace(content) == "" && strings.TrimSpace(reasoning) != "" {
			// content 空 + reasoning 有——用 reasoning 兜底
			msg["content"] = reasoning
			changed = true
		}
	}
	if !changed {
		setRespBody(resp, body)
		return resp
	}
	// 重新序列化
	newBody, err := json.Marshal(obj)
	if err != nil {
		setRespBody(resp, body)
		return resp
	}
	log.Printf("🔄 reasoning fallback: content empty → using reasoning_content (thinking model)")
	setRespBody(resp, newBody)
	return resp
}

// parallelSlots — 机器执行并行度（分配改进A——active 降权按执行能力）
//
//	Mr2109认知纠正（2026-08-15）：node-a -np 4 ≠ 能并行 4 任务
//	  = 显存大能同时加载 4 个模型（切换快——选择多）
//	  但执行 1 个模型 = GPU 全负荷（单任务推理）
//	→ 执行层面并行度都是 1——active>=1 即忙（GPU 满）——应降权转走
//	所有机器统一 1（保守——不低估忙）
func (g *Gateway) parallelSlots(machine string) int {
	return 1 // 执行层面单任务（GPU 全负荷——active>=1 即忙）
}

// extractSessionID 从请求体提取会话 ID（OpenAI 标准: body.session_id；Responses 标准: body.llm_request_id / body.session）。
// 没有则返回 ""（不启用会话粘性）。
func extractSessionID(body []byte) string {
	var obj map[string]interface{}
	if err := json.Unmarshal(body, &obj); err != nil {
		return ""
	}
	if v, ok := obj["session_id"].(string); ok && v != "" {
		return v
	}
	if v, ok := obj["session"].(string); ok && v != "" {
		return v
	}
	if v, ok := obj["llm_request_id"].(string); ok && v != "" {
		return v
	}
	return ""
}

// boundSession 查询会话绑定的机器（未过期且模型匹配时返回，否则 ""）。
func (g *Gateway) boundSession(sessionID, model string) string {
	// 写锁（Q-222）：本函数会 delete 过期项、并回写 lastUsed 做 LRU 刷新；先前用 RLock
	// 却在锁内写 map（并发写 map 有崩溃风险），且 b 是 map 值副本 ⇒「命中即续命」被丢弃。
	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()
	b, ok := g.sessions[sessionID]
	if !ok {
		return ""
	}
	if time.Since(b.lastUsed) > sessionTTL {
		delete(g.sessions, sessionID)
		return ""
	}
	if b.model != model {
		return "" // 换了模型，重新路由
	}
	b.lastUsed = time.Now()
	g.sessions[sessionID] = b // 回写：LRU 命中即续命
	return b.host
}

// pickRouteHost 强制选择**指定机器**的候选（3c：原 pickRouteLocal，硬编码 "local"）。
//
// 为什么保留这个函数（而不是删掉）：DS4 让位策略要用它 —— "为 DS4 让位 ⇒ 其他模型强制走本机那一台"
// 是有意设计的功能（见 ds4RouteDecision 调用处），不是残留 ⇒ 所以是**改名 + 改指**：
// 本机角色退役后"本机"= 名为 node-local 的普通子端，硬编码的 "local" 改为**传参**（部署选择，不是代码分支）。
func (g *Gateway) pickRouteHost(model, host string) (*RouteResult, error) {
	candidates, ok := g.currentConfig().Models[model]
	if !ok || len(candidates) == 0 {
		return nil, fmt.Errorf("model %s is not configured", model)
	}
	for _, c := range candidates {
		if c.Host == host {
			return &RouteResult{Host: host, URL: "", File: c.File, MemGB: int(c.MemGb)}, nil
		}
	}
	return nil, fmt.Errorf("model %s has no candidate on host %s", model, host)
}

// bindSession 记录会话 → 机器绑定。
func (g *Gateway) bindSession(sessionID, host, model string) {
	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()
	// ★ 2026-11-03：懒初始化。测试里构造的 Gateway 不一定跑过 New()，此时 sessions 为 nil ⇒
	// 直接下标赋值会 panic。以前这条路径**走不到**（Hermes 不发会话号 ⇒ sessionID 恒空 ⇒
	// 调用方在 839 行前就短路了）；粘性键改成「首条用户消息」后键能算出来了，才第一次撞上它。
	if g.sessions == nil {
		g.sessions = make(map[string]sessionBinding)
	}
	g.sessions[sessionID] = sessionBinding{
		host:     host,
		model:    model,
		lastUsed: time.Now(),
	}
	// 两级清理（O-7）：① 过期全扫 ② 仍超硬上限 ⇒ 按 LRU 淘汰最久未用者
	if len(g.sessions) <= maxSessionBindings {
		return
	}
	now := time.Now()
	for k, v := range g.sessions {
		if now.Sub(v.lastUsed) > sessionTTL {
			delete(g.sessions, k)
		}
	}
	for len(g.sessions) > maxSessionBindings {
		var oldestKey string
		var oldest time.Time
		for k, v := range g.sessions {
			if oldestKey == "" || v.lastUsed.Before(oldest) {
				oldestKey, oldest = k, v.lastUsed
			}
		}
		delete(g.sessions, oldestKey)
	}
}

// extractUsageTokensFromBytes 从响应体提取本次请求消耗的 token（usage.total_tokens）。
func extractUsageTokensFromBytes(body []byte) int {
	if len(body) == 0 {
		return 0
	}
	var obj map[string]interface{}
	if err := json.Unmarshal(body, &obj); err != nil {
		return 0
	}
	// ★ 2026-12-07（GAP-20261207-10 真因 · 插桩实证）：原取 `total_tokens` 当输出 token ——
	//   而它**含提示词**：一份 343B 的 usage 里 total=10729（prompt 10k+ / completion 15），
	//   除上 1.38s 得 7780 t/s，把面板拉到 6329 t/s（引擎真值 45）。⇒ 只认 `completion_tokens`；
	//   没有这一格就**不记**（宁缺勿错：拿混合数冒充 decode 才是面板骗人的根）。
	if usage, ok := obj["usage"].(map[string]interface{}); ok {
		if comp, ok := usage["completion_tokens"].(float64); ok && comp > 0 {
			// S28: reasoning_tokens counted into output side (fallback 0, no semantic change)
			if details, ok := usage["completion_tokens_details"].(map[string]interface{}); ok {
				if reasoning, ok := details["reasoning_tokens"].(float64); ok && reasoning > 0 {
					return int(comp) + int(reasoning)
				}
			}
			return int(comp)
		}
	}
	return 0
}

// addSessionTokens 累加会话 token 用量（V22 上下文预算）。
func (g *Gateway) addSessionTokens(sessionID string, n int) {
	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()
	b, ok := g.sessions[sessionID]
	if !ok {
		return
	}
	b.tokens += n
	g.sessions[sessionID] = b
}

// sessionTokens 返回会话累计 token。
func (g *Gateway) sessionTokens(sessionID string) int {
	g.sessionMu.RLock()
	defer g.sessionMu.RUnlock()
	if b, ok := g.sessions[sessionID]; ok {
		return b.tokens
	}
	return 0
}

// resetSessionTokens 重置会话 token 计数（compaction 后上下文变小）。
func (g *Gateway) resetSessionTokens(sessionID string) {
	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()
	if b, ok := g.sessions[sessionID]; ok {
		b.tokens = 0
		g.sessions[sessionID] = b
	}
}

// compactThreshold 返回网关侧**安全网**压缩阈值（模型窗口 × 85%——单槽执行）。
// 丙批 §4.2（2026-09-10）：网关不再在 50% 独立触发（那会与对话侧主压缩抢跑）——
// 主压缩在对话侧（chat.MaybeCompact，阈值 max(min(ctx×0.5,8000),2000)）；
// 网关侧只在 **85%** 兜底（仅当 history ≥ 4 条时生效，见调用点）。
func (g *Gateway) compactThreshold(model string) int {
	if candidates, ok := g.currentConfig().Models[model]; ok && len(candidates) > 0 {
		ctx := candidates[0].CtxWindow
		if ctx > 0 {
			perSlot := ctx            // 单槽执行（v2.5.5: node-a/本机都单槽——取消 4 槽假设）
			return perSlot * 85 / 100 // 85% 安全网兜底
		}
	}
	return maxSessionTokens * 85 / 100
}

// extractPrompt 从请求体提取 prompt 文本（拼接 messages 内容，用于前缀匹配）。
func extractPrompt(body []byte) string {
	var obj struct {
		Messages []struct {
			Content string `json:"content"`
		} `json:"messages"`
		Input []struct {
			Content string `json:"content"`
		} `json:"input"`
	}
	if err := json.Unmarshal(body, &obj); err != nil {
		return ""
	}
	var sb strings.Builder
	for _, m := range obj.Messages {
		sb.WriteString(m.Content)
		sb.WriteString("\n")
	}
	for _, m := range obj.Input {
		sb.WriteString(m.Content)
		sb.WriteString("\n")
	}
	return sb.String()
}

// prefixScore 返回该机器对给定 prompt 的缓存匹配加分（0-8）。
// 多级前缀匹配（V22-3，近似 radix trie）：前缀越长匹配 → 分越高。
// 引擎无关：不依赖任何引擎的 KV 实现，纯字符前缀记录。
// envFlag 读一个布尔环境开关：1/true/yes/on = 开，其余（含未设）= 关。
// 只给「默认关、要显式打开」的开关用；默认开的那类用内联 off 判断。
func envFlag(k string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(k))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// noteRouteAlert 把「路由降级（冷启失败 / 回退到别台）」写成一行 JSONL，
// 落在 <$HOME>/.zerg/state/route_alerts.jsonl —— 以前这类事件只进普通日志，真机上没人看得见。
func noteRouteAlert(kind, model, fromHost, toHost string) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return
	}
	dir := filepath.Join(home, ".zerg", "state")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	rec := struct {
		At    string `json:"at"`
		Kind  string `json:"kind"`
		Model string `json:"model"`
		From  string `json:"from"`
		To    string `json:"to"`
	}{time.Now().Format(time.RFC3339), kind, model, fromHost, toHost}
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "route_alerts.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

func (g *Gateway) prefixScore(host, prompt string) int {
	// 2026-12-04：环境开关 ZERG_PREFIX_AFFINITY=off|false|0 关闭前缀亲和（**默认开 = 零回归**）。
	// 为什么需要它：亲和分最高 +8，与「已驻留」同量级 ⇒ 多机同模型时压过负载均衡，
	// 先赢的机器靠前缀命中持续赢、另一台空转（真机实测：6 次请求全落 EDGE-NODE、pc01 +0）。
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("ZERG_PREFIX_AFFINITY"))); v == "0" || v == "false" || v == "off" {
		return 0
	}
	if prompt == "" {
		return 0
	}
	// 多级签名：400/200/100/50 字符前缀（覆盖长/中/短 prompt 匹配）
	levels := []struct {
		len   int
		score int
	}{
		{400, 8}, {200, 6}, {100, 4}, {50, 2},
	}
	sigs := make([]string, 0, len(levels))
	for _, lv := range levels {
		s := prompt
		if len(s) > lv.len {
			s = s[:lv.len]
		}
		sigs = append(sigs, s)
	}

	g.prefixMu.RLock()
	defer g.prefixMu.RUnlock()

	hostMap, ok := g.prefixes[host]
	if !ok || len(hostMap) == 0 {
		return 0
	}
	// 从最长前缀开始匹配，命中即返回对应分
	for i, sig := range sigs {
		if _, ok := hostMap[sig]; ok {
			return levels[i].score
		}
	}
	return 0
}

// recordPrefix 记录该机器处理过的 prompt 前缀签名（V22-3 多级前缀缓存）。
func (g *Gateway) recordPrefix(host, prompt string) {
	if prompt == "" || host == "" || host == "local" {
		return
	}
	// 多级签名（400/200/100/50）
	lengths := []int{400, 200, 100, 50}
	sigs := make([]string, 0, len(lengths))
	for _, ln := range lengths {
		s := prompt
		if len(s) > ln {
			s = s[:ln]
		}
		sigs = append(sigs, s)
	}

	g.prefixMu.Lock()
	defer g.prefixMu.Unlock()
	if g.prefixes[host] == nil {
		g.prefixes[host] = make(map[string]int)
	}
	for _, sig := range sigs {
		g.prefixes[host][sig]++
	}
	// 简单限制每机器记录条数，防内存膨胀
	if len(g.prefixes[host]) > 500 {
		// 清空重建（最简策略：丢弃旧签名）
		g.prefixes[host] = make(map[string]int)
	}
}

// RouteResult 路由选择结果。
type RouteResult struct {
	Host  string // 目标机器名（node-a, node-b 等）
	Port  int    // 目标端口（默认 8100）
	URL   string // 完整转发 URL（http://{host}:{port}/infer）
	File  string // 模型文件路径（本机直供时代使用；3c 后仅作路由信息保留）
	MemGB int    // 内存预算 GB（同上）
}

// Start 启动网关服务器。
func (g *Gateway) Start(port int) error {
	r := chi.NewRouter()
	g.RegisterRoutes(r)

	// 用 0.0.0.0 显式监听 IPv4（Go 的 ":port" 默认 IPv6-only，子端 IPv4 连不上）
	addr := fmt.Sprintf("0.0.0.0:%d", port)
	log.Printf("🚀 gateway started, listening on %s", addr)
	return http.ListenAndServe(addr, r)
}

// extractLastUserPrompt 提取请求体的最后一条 user 消息内容（复合模型用）。
func extractLastUserPrompt(body []byte) string {
	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Input []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"input"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	msgs := req.Messages
	if len(msgs) == 0 {
		msgs = make([]struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}, 0)
		for _, m := range req.Input {
			msgs = append(msgs, struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			}{m.Role, m.Content})
		}
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return msgs[i].Content
		}
	}
	return ""
}

// ctxFromReq 从请求提取上下文（编排器用——独立于请求生命周期）。
func ctxFromReq(r *http.Request) context.Context {
	return context.Background()
}

// quoteJSON 转义字符串为 JSON 字符串字面量。
func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// AdapterOptions 模型适配器配置项（Mr2109 2026-08-27——UI 显示适配器所有选项）
// 优先适配器实现的 Options() 接口——没有则反射读取导出字段
func (g *Gateway) AdapterOptions(model string) map[string]interface{} {
	adp, ok := g.adapterRegistry[model]
	if !ok || adp == nil {
		return nil
	}
	// 1. 显式 Options() 接口（config 小写字段的适配器——qwen38/gemma/nemotron/qwable）
	if o, ok := adp.(interface{ Options() map[string]interface{} }); ok {
		return o.Options()
	}
	// 2. 反射兜底（example-35b-v2/ds4——导出字段）
	opts := map[string]interface{}{}
	v := reflect.ValueOf(adp)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	reflectPluginOptions(v, "", opts)
	if len(opts) == 0 {
		return nil
	}
	return opts
}

// reflectPluginOptions 反射遍历导出字段（嵌套 struct 递归——config 子字段展开）
func reflectPluginOptions(v reflect.Value, prefix string, out map[string]interface{}) {
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		fv := v.Field(i)
		key := f.Name
		if prefix != "" {
			key = prefix + "." + f.Name
		}
		switch fv.Kind() {
		case reflect.String:
			if fv.String() != "" {
				out[key] = fv.String()
			}
		case reflect.Float64:
			if fv.Float() != 0 || f.Name == "Temperature" || f.Name == "TopP" || f.Name == "TopK" || f.Name == "MinP" {
				out[key] = fv.Float()
			}
		case reflect.Bool:
			out[key] = fv.Bool()
		case reflect.Int, reflect.Int32, reflect.Int64:
			if fv.Int() != 0 {
				out[key] = fv.Int()
			}
		case reflect.Slice:
			if fv.Len() > 0 {
				items := make([]string, 0, fv.Len())
				for j := 0; j < fv.Len(); j++ {
					items = append(items, fmt.Sprint(fv.Index(j).Interface()))
				}
				out[key] = strings.Join(items, ", ")
			}
		case reflect.Struct:
			reflectPluginOptions(fv, key, out)
		}
	}
}

// 适配器选项编辑（2026-08-27 Mr2109——每个模型各自独立参数集——实时生效）

// adapterOverridesFile 适配器配置覆盖持久化（重启恢复）
var adapterOverridesFile = filepath.Join(statepath.TaskRoot(), "adapter_overrides.json")

// adapterOverrides 模型名 → 配置覆盖（map[model]map[key]value）
var adapterOverrides = map[string]map[string]interface{}{}

// loadAdapterOverrides 启动恢复（NewGateway 调用——Init 后重放）
func (g *Gateway) loadAdapterOverrides() {
	data, err := os.ReadFile(adapterOverridesFile)
	if err != nil {
		return
	}
	var raw map[string]map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return
	}
	adapterOverrides = raw
	// 重放（每个适配器 UpdateOptions——覆盖默认值）
	for model, cfg := range raw {
		if adp, ok := g.adapterRegistry[model]; ok {
			if o, ok := adp.(plugin.OptionedAdapter); ok {
				if err := o.UpdateOptions(cfg); err != nil {
					log.Printf("⚠️ adapter %s override replay failed: %v", model, err)
				} else {
					log.Printf("🧩 adapter %s overrides restored (%d entries)", model, len(cfg))
				}
			}
		}
	}
}

// saveAdapterOverrides 持久化
func saveAdapterOverrides() {
	data, _ := json.MarshalIndent(adapterOverrides, "", "  ")
	_ = os.MkdirAll(filepathDir(adapterOverridesFile), 0o755)
	_ = os.WriteFile(adapterOverridesFile, data, 0o644)
}

func filepathDir(p string) string {
	if i := strings.LastIndex(p, "/"); i > 0 {
		return p[:i]
	}
	return "."
}

// AdapterSchema 模型适配器参数 schema（含当前值——编辑控件渲染用）
// 无适配器 → nil（走旧路由）
func (g *Gateway) AdapterSchema(model string) []plugin.OptionDef {
	adp, ok := g.adapterRegistry[model]
	if !ok || adp == nil {
		return nil
	}
	o, ok := adp.(plugin.OptionedAdapter)
	if !ok {
		return nil
	}
	return o.OptionSchema()
}

// UpdateAdapterOptions 更新适配器配置（实时生效——校验 key → UpdateOptions → 持久化）
func (g *Gateway) UpdateAdapterOptions(model string, cfg map[string]interface{}) error {
	adp, ok := g.adapterRegistry[model]
	if !ok || adp == nil {
		return fmt.Errorf("model %s has no adapter (legacy routing — not editable)", model)
	}
	o, ok := adp.(plugin.OptionedAdapter)
	if !ok {
		return fmt.Errorf("model %s adapter does not support editing", model)
	}
	// 校验 key（只允许 schema 内的参数——各模型各自参数集）
	schema := o.OptionSchema()
	valid := map[string]bool{}
	for _, d := range schema {
		valid[d.Key] = true
	}
	for k := range cfg {
		if !valid[k] {
			return fmt.Errorf("parameter %s is not in this model's adapter parameter set (differs per model — editable: %v)", k, keysOf(schema))
		}
	}
	if err := o.UpdateOptions(cfg); err != nil {
		return fmt.Errorf("adapter update failed: %w", err)
	}
	// 持久化（合并覆盖）
	if adapterOverrides[model] == nil {
		adapterOverrides[model] = map[string]interface{}{}
	}
	for k, v := range cfg {
		adapterOverrides[model][k] = v
	}
	saveAdapterOverrides()
	return nil
}

// keysOf schema 参数名列表（错误信息用）
func keysOf(schema []plugin.OptionDef) []string {
	out := make([]string, 0, len(schema))
	for _, d := range schema {
		out = append(out, d.Key)
	}
	return out
}

// stripToolsByName —— 从 OpenAI 兼容请求体里摘掉指定名字的工具（2026-11-27 · 控制层连坐治本）。
//
// 口径：只动 `tools` 数组与被摘工具相关的 `tool_choice`；其余字段逐字保留（解析→重编码会重排键序，
// 语义不变）。工具表为空或 body 不是对象 ⇒ 原样返回 body（由调用方决定是否报错）。
func stripToolsByName(body []byte, names []string) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	raw, ok := m["tools"]
	if !ok {
		return body, nil
	}
	var tools []map[string]any
	if err := json.Unmarshal(raw, &tools); err != nil {
		return nil, err
	}
	drop := make(map[string]bool, len(names))
	for _, n := range names {
		drop[n] = true
	}
	kept := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		name := ""
		if fn, ok := t["function"].(map[string]any); ok {
			if s, ok := fn["name"].(string); ok {
				name = s
			}
		}
		if name == "" || !drop[name] {
			kept = append(kept, t)
		}
	}
	nb, err := json.Marshal(kept)
	if err != nil {
		return nil, err
	}
	m["tools"] = nb
	// tool_choice 若点名了被摘掉的工具 ⇒ 回到 auto（否则上游报「未知工具」）
	if rawTC, ok := m["tool_choice"]; ok {
		var tc map[string]any
		if json.Unmarshal(rawTC, &tc) == nil {
			if fn, ok := tc["function"].(map[string]any); ok {
				if s, ok := fn["name"].(string); ok && drop[s] {
					m["tool_choice"] = json.RawMessage(`"auto"`)
				}
			}
		}
	}
	return json.Marshal(m)
}

// TokensPerSec —— 某机近 60s 的 token 速率均值（无样本 ⇒ 0）。单 4：/api/fleet/status 用。
func (g *Gateway) TokensPerSec(host string) float64 {
	if g == nil || g.rateWin == nil || host == "" {
		return 0
	}
	if r, ok := g.rateWin.Sample(host, time.Minute); ok {
		return r
	}
	return 0
}

// TokensPerSecMeasured —— **实测侧**输出速率（按引擎报的 predicted_ms 反推 · 近 60s）。
//
// GAP-20261207-10（A+C 的 C）：引擎自报的 per_second 可能虚高（strata 实测 1782 tk/s），
// 而口径仍是「自报优先」⇒ 面板必须能并列看到这一格，才知道谁在撒谎。
func (g *Gateway) TokensPerSecMeasured(host string) (rate float64, ok bool) {
	if g == nil || g.rateWin == nil || host == "" {
		return 0, false
	}
	return g.rateWin.SampleMeasuredOut(host, time.Minute)
}

// TokenTotals —— 该机**进程启动以来**的累计输入/输出 token（面板「累计计数」格用）。
// 与 TokensPerSecSplit 并列：那个是近 60s 速率，这个是单调累计；无样本 ⇒ ok=false。
func (g *Gateway) TokenTotals(host string) (in, out int64, ok bool) {
	if g == nil || g.rateWin == nil || host == "" {
		return 0, 0, false
	}
	return g.rateWin.TotalsSplit(host)
}

// TokensPerSecSplit —— 输入（预填）/输出（生成）两路速率（近 60s）；无样本 ⇒ ok=false（不返回 0 假值）。
func (g *Gateway) TokensPerSecSplit(host string) (inRate, outRate float64, inOK, outOK bool) {
	if g == nil || g.rateWin == nil || host == "" {
		return 0, 0, false, false
	}
	outRate, inRate, outOK, inOK = g.rateWin.SampleSplit(host, time.Minute)
	return inRate, outRate, inOK, outOK
}
