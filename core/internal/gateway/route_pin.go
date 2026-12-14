// route_pin.go —— 选机前那道**「查显式指定」的门**（单独定制 > 路由默认规则 · 2026-09-24）。
//
// 病灶（现读可证的现场）：子代理没法把模型钉到指定机器 —— 网关择优**默认挑本机**，
// 请求落在 node-local 的 `llama-server`（物证 `ps`：`llama-server -m /Users/<user>/models/example-35b-v2-Q4_K_M.gguf`），
// 而人要的是 node-a 那枚；当时只有「手工 `POST /api/control/unload {"machine":"node-local"}` 绕路」这一条路。
//
// 本件落地的是**优先级写死的四级**（评审铁律，逐条可测）：
//
//	① 请求头 `X-Zerg-Machine: <机器>` —— **一次性**（只作用于本次请求）· **零落盘**（一个字节都不写）
//	② 覆盖表 `<状态目录>/route_pins.json` —— 带 **TTL**（`expires_at`，过期即不再命中）· 由 `zerg route pin|unpin` 写
//	③ 命中 ①/② ⇒ **命中即用**（不去打分、不做轮询）
//	④ 都没命中 ⇒ **逐字走 pickRoute 原有逻辑**（本文件一个字都不参与）——这是「默认规则不变」的可验证形式
//
// 命中即用时**不豁免**的两条（照既有红线）：
//
//	· **目标机必须是该模型的候选**：不是 ⇒ 缺省 fail-closed（`model X has no candidate on host Y`），
//	  **绝不悄悄回默认择优** —— 那正好是「钉住等于没钉」的静默降级。★ 唯一的例外是**显式**
//	  `--on-missing fallback`（本轮请求头 `X-Zerg-Pin-Missing: fallback`）且别处确有 resident 证据：
//	  那条路会换机并在日志/回执里点名「因何换机」；缺省仍是 fail-closed。
//	· **能力硬门照走**（`gateRoute`）：与 DS4 让位那条强制本机路径**同一口径**
//	  （「绝不因让位而静默降级」的原文见 `capability_gate.go` 文件头）。
//
// 命中即用时**不适用**的两条（这就是「命中即用」的含义，如实写在日志里，不装作没这回事）：
//
//	· 熔断（T7）与活性过滤**不参与判决** —— 人点名的那台就是那台（否则钉住会被择优悄悄改道）；
//	  两枚信号（是否熔断 / 有没有心跳快照）照打日志，**看得见**，不静默。
//	· 轮询/账本/cache-aware 打分**不参与**（没有候选可比 ⇒ 没有择优可言）。
//
// ★ 只读：本文件**没有任何写盘调用**（0 个 `os.WriteFile` / `os.Create` / `os.OpenFile` /
//
//	`os.Rename` / `os.Remove` / `os.MkdirAll` —— 由 `route_pin_test.go` 的源码级断言钉住）。
//	写口只有一个：命令面 `zerg route pin|unpin`（人签的那一侧）。
package gateway

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/routepin"
)

// machineHeaderName —— 请求侧那一枚**零落盘**的一次性指定。
//
// 为什么用头而不是参数：头是**请求级**的（同一条连接上的下一次请求不会继承别人的意图），
// 且**不碰任何配置文件、不落任何盘** ⇒ 「偶尔的要求」天然是「偶尔的」。
const machineHeaderName = "X-Zerg-Machine"

// pinMissingHeaderName —— 「钉住的机器没有该模型时怎么办」这一枚**本轮**意图（零落盘）。
//
// 取值闭集：空（= 缺省 fail-closed）/ `fail` / `fallback`。它只在与 `X-Zerg-Machine` 同时出现时
// 有意义（没有钉机就无所谓"钉住那台缺模型"）。命令面写它的是 `chat send --on-missing fallback`。
const pinMissingHeaderName = "X-Zerg-Pin-Missing"

// routePinStore —— 覆盖表的**只读**视图，按 (`mtime`, `size`) **热读**。
//
// 为什么要热读：钉/撒是命令面写的另一件进程 ⇒ 主控若只在启动时读一次，
// 「改完主控还得为每一次钉/撒重启」就成了新的绕路。热读让**钉/撒即时生效**
// （主控只要跑着带这道门的版本；那一次换件另说，见回执「需重启才生效」那一节）。
type routePinStore struct {
	mu    sync.Mutex
	path  string
	seen  bool
	mtime time.Time
	size  int64
	table *routepin.Table
}

// reloadIfChanged —— 盘面变过才重读（没变 ⇒ 直接用上次那份；变过 ⇒ 重读并**记下新形状**）。
// 读不出来（坏件/权限）⇒ 视图置空表（**不命中**，回默认择优）+ 一行日志：不静默、也不壮胆。
func (s *routePinStore) reloadIfChanged() *routepin.Table {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		s.path = routepin.Path()
	}
	var mtime time.Time
	var size int64 = -1
	if st, err := os.Stat(s.path); err == nil {
		mtime, size = st.ModTime(), st.Size()
	}
	if s.seen && mtime.Equal(s.mtime) && size == s.size {
		return s.table
	}
	t, err := routepin.Load(s.path)
	s.seen, s.mtime, s.size = true, mtime, size
	if err != nil {
		// 读不到 ≠ 没有覆盖：不猜、不静默 —— 这一轮不命中，日志点名件与原因。
		s.table = &routepin.Table{ID: routepin.TableID}
		log.Printf("⚠️ 显式指定机器：覆盖表读不出来（%s）：%v ⇒ 这一轮不命中（回默认择优）", s.path, err)
		return s.table
	}
	s.table = t
	return s.table
}

// hostFor —— 该模型**当前生效**的显式指定机器（只读覆盖表那一档）。
func (s *routePinStore) hostFor(model string, now time.Time) (string, bool) {
	t := s.reloadIfChanged()
	p, ok := t.HostFor(model, now)
	if !ok {
		return "", false
	}
	return p.Machine, true
}

// pinStore —— Gateway 侧的懒建入口（**零值 Gateway 也能用** ⇒ 既有测试的构造面一字未动）。
func (g *Gateway) pinStore() *routePinStore {
	g.pinMu.Lock()
	defer g.pinMu.Unlock()
	if g.pinCache == nil {
		g.pinCache = &routePinStore{path: routepin.Path()}
	}
	return g.pinCache
}

// pinnedHostFor —— 覆盖表那一档 ⇒ (机器, 来源说明)。没命中 ⇒ ("", "")。
func (g *Gateway) pinnedHostFor(model string) (string, string) {
	s := g.pinStore()
	if h, ok := s.hostFor(model, time.Now()); ok {
		return h, "覆盖表 " + s.path
	}
	return "", ""
}

// machineHeaderOf —— 请求侧那一枚（零落盘的一次性路径）。没有 ⇒ 空串。
func machineHeaderOf(r *http.Request) string {
	if r == nil {
		return ""
	}
	return strings.TrimSpace(r.Header.Get(machineHeaderName))
}

// pinMissingOf —— 本轮「钉机缺模型怎么办」的显式意图。只有逐字 `fallback` 才生效，
// 其余（含空、`fail`、拼错的值）一律按缺省 fail-closed —— 服务端**不猜**调用方想不想换机。
// 为什么不在这一层对坏值报错：坏值在命令面就退 2（`--on-missing` 只认 fail|fallback），
// 走到网关的请求已经过那一关；这里再报错只会把「旧客户端/别的调用方」的请求打成 500。
func pinMissingOf(r *http.Request) string {
	if r == nil {
		return ""
	}
	if v := strings.ToLower(strings.TrimSpace(r.Header.Get(pinMissingHeaderName))); v == "fallback" {
		return "fallback"
	}
	return ""
}

// pickRouteForRequest —— 带**请求头**那一档的唯一入口。
//
// 头不给（99.9% 的请求）⇒ **逐字**走 `pickRoute`（于是「不钉时行为与今天逐字一致」这条铁律
// 在这一层就已经成立：多出来的只是一次字符串为空判断）。
// 头给了 ⇒ 命中即用（先于覆盖表 —— 「本次请求的意图」比「表里的长期意图」更具体）。
func (g *Gateway) pickRouteForRequest(model, headerMachine, sessionID, prompt string, required ...string) (*RouteResult, error) {
	return g.pickRouteForRequestMode(model, headerMachine, "", sessionID, prompt, required...)
}

// pickRouteForRequestMode —— 同上，外加**本轮**的「钉机缺模型怎么办」（空 = 缺省 fail-closed）。
// 旧入口原样保留（签名一字未动）：不带这一枚意图的调用面行为逐字不变。
func (g *Gateway) pickRouteForRequestMode(model, headerMachine, missingMode, sessionID, prompt string, required ...string) (*RouteResult, error) {
	if m := strings.TrimSpace(headerMachine); m != "" {
		return g.routeToPinned(model, m, "请求头 "+machineHeaderName, missingMode, required)
	}
	// 默认规则那一档：**补一行落点日志**（2026-09-25）。
	//
	// 为什么要有：既有 `📍 routed to: host:port` 只记「落哪台」，不记「凭什么落的」——
	// 于是「同一会话在两台间间隔着跑」（缓存每次全丢 ⇒ 单次 10 分钟级延迟）这一类
	// 现象，事后只能靠缓存命中率反推，判不清是换机还是机器忙。这一行同时打出
	// **来源（默认规则）** 与 **会话号**，让「同一会话是否在跳机」一眼可证。
	// 只加日志、不动判决：本行之后的返回与改动前逐字一致。
	r, err := g.pickRoute(model, sessionID, prompt, required...)
	if err == nil && r != nil {
		sid := strings.TrimSpace(sessionID)
		if len(sid) > 8 {
			sid = sid[:8]
		}
		log.Printf("🎯 默认分配（来源 默认规则 · 无显式指定）：model=%s → %s（会话 %s）", model, r.Host, sid)
	}
	return r, err
}

// routeToPinned —— **命中即用**那一段（两条入口共用：请求头 / 覆盖表）。
//
// 步骤与取舍都写在这里，读的人不必去别处拼：
//
//	① 别名解析一次（与 `pickRoute` 同口径）—— 「钉的是标准名、请求用别名」不该落空；
//	② 目标机必须是该模型的候选 —— 不是 ⇒ fail-closed（不回默认择优）；
//	③ 能力硬门照走 —— 拦下 ⇒ fail-closed（**不豁免**）；
//	④ 组装 RouteResult（URL/端口取自 `fleetNode`，与既有的会话粘性那条同形）；
//	⑤ 熔断/心跳两枚信号**只记不判**（命中即用的代价，写在日志里让它看得见）。
func (g *Gateway) routeToPinned(model, machine, source, missingMode string, required []string) (*RouteResult, error) {
	canon := model
	if g.currentConfig() != nil {
		if _, ok := g.currentConfig().Models[canon]; !ok {
			if c, ok2 := g.currentConfig().Aliases[canon]; ok2 {
				canon = c
			}
		}
	}
	// 本轮「缺模型怎么办」：显式 `--on-missing fallback` 或进程级 env 任一成立即放行回落。
	// 判定放在最前面 —— 「该机连候选都没有」与「声明有但没驻留」两条路走同一套口径。
	fallbackOn, fallbackWhy := pinFallbackAllowed(missingMode)
	candidates, ok := g.currentConfig().Models[canon]
	if !ok {
		return nil, fmt.Errorf("显式指定机器（%s）：模型 %s 不在路由表里 ⇒ 不给结论也不换机器", source, model)
	}
	var cand *ModelCandidateView
	for i := range candidates {
		if candidates[i].Host == machine {
			cand = &ModelCandidateView{File: candidates[i].File, MemGb: int(candidates[i].MemGb)}
			break
		}
	}
	if !lockAllows(canon, machine) {
		return nil, fmt.Errorf("显式指定机器（%s）：%s 已锁定给其它模型 ⇒ 拒执（先解锁或改指一台）", source, machine)
	}
	if cand == nil {
		// ★ 2026-11-05（任务「--host 缺模型时自动回落没做」）：`--host` 点名的那台**压根不是**
		//   这个模型的候选时，旧行为是一律 fail-closed（连"别处有没有"都不看）。显式 fallback 档下
		//   改成「只看实测驻留」：别处确有 resident 证据 ⇒ 落到那台并点名原因；没有 ⇒ 仍 fail-closed。
		if fallbackOn {
			if warmHost, warmWhy := g.warmCandidateFor(canon, machine); warmHost != "" {
				log.Printf("↩️ route_pin: model=%s pin=%s 该机无此模型（不是候选）⇒ 按 %s 回落到 %s（%s）",
					canon, machine, fallbackWhy, warmHost, warmWhy)
				return g.routeToWarmCandidate(canon, warmHost, source, required)
			}
		}
		return nil, fmt.Errorf("显式指定机器（%s）：模型 %s 在 %s 上没有候选 ⇒ **不悄悄回默认择优**（要么改指一台候选机，要么撒掉这条）",
			source, canon, machine)
	}

	// ★ 2026-11-04 跨机同名模型：**pin 命中 ≠ 该机有这个模型**。
	// 心跳的 models 是声明清单（edge-node 声明 Qwen3.8-27B 却 503 1131 次；Mr2109 声明 8 条、eggs 0、
	// 驻留全 vanished），命中即用不能再无条件直打。判据一律取**心跳里读得出的证据**：
	//   evResident（resident[] 实测驻留）      ⇒ 放行（真值）
	//   evDeclared 且机群里没有更热的候选      ⇒ 放行（允许冷启，与旧行为一致）
	//   evDeclared 且别处有驻留                ⇒ 默认 fail-closed；显式 fallback（本轮头 / env）才回落
	//   evAbsent（心跳里根本没这个模型）        ⇒ 默认 fail-closed；显式 fallback 且有驻留 ⇒ 回落
	//   evUnknown（没心跳快照，判不了）         ⇒ 放行（不拿"不知道"当"没有"，旧行为）
	ev, why := modelEvidenceOf(g.snapshotFor(machine), canon, cand.File)
	// ★ 2026-11-06（子端已 ready、主控账未刷新 ⇒ chat 503）：心跳账最多滞后一个周期（5s），
	//   而 `model start` 只把 /load 转给子端就回 200（不改 store）。判据不足（declared/absent）时
	//   按需回源一次子端 /eggs —— 它说在服务就以它为准；说没有/探测失败 ⇒ 维持下面原来的 fail-closed。
	if ev != evResident {
		if st, live := g.liveResidentState(canon, machine); live {
			log.Printf("📡 route_pin: model=%s pin=%s 心跳账未刷新（%s：%s）⇒ 按需回源 /eggs 实测 state=%s（按驻留放行）",
				canon, machine, ev, why, st)
			ev, why = evResident, fmt.Sprintf("子端 /eggs 实测 state=%s（心跳账尚未刷新）", st)
		}
	}
	// ★ 按设备派（Mr2109 2026-12-14 定 · GAP-20261214-02）：
	//   pin 到某台、但该机**没有请求的那枚模型**，而它**驻留着别的模型** ⇒ 就用那台现挂的。
	//   规矩是"设备是什么模型，就用什么模型做"，不是让调用方反查设备挂什么模型。
	//   以前这里直接 fail-closed，于是 `zerg chat ask --machine pc01` 恒 503
	//   （对话默认模型 qwen4-35b，而 pc01 驻留 qwen38-strata）。
	//   探不到任何驻留 ⇒ 维持下面原来的 fail-closed，语义一字节不变。
	if alt, ok := g.residentModelOn(machine, canon); ok && alt != canon {
		log.Printf("🎯 route_pin: model=%s pin=%s 上没这枚、但驻留着 %s ⇒ 按设备派，改跑 %s", canon, machine, alt, alt)
		return g.routeToPinned(alt, machine, source, "", required)
	}
	warmHost, warmWhy := g.warmCandidateFor(canon, machine)
	switch ev {
	case evAbsent:
		// ★ 2026-11-09（Mr2109 P80「按需自动装载」）：本机那枚卵只是**冷**，不是没有 ——
		//   先按需孵一次（幂等、成功后复核 ready），孵起来就照原 pin 走；
		//   孵不动（不是卵 / 失败 / 超时）⇒ 维持下面原来的 fail-closed，语义一字节不变。
		if g.autoHatchOnPin(canon, machine) {
			log.Printf("🥚 route_pin: model=%s pin=%s evidence=absent（%s）⇒ 按需孵蛋到 ready，照 pin 放行", canon, machine, why)
			break
		}
		if fallbackOn && warmHost != "" {
			log.Printf("↩️ route_pin: model=%s pin=%s evidence=absent（%s）⇒ 按 %s 回落到 %s（%s）",
				canon, machine, why, fallbackWhy, warmHost, warmWhy)
			return g.routeToWarmCandidate(canon, warmHost, source, required)
		}
		log.Printf("⛔ route_pin: model=%s pin=%s evidence=%s reason=%s ⇒ fail-closed（不直打）", canon, machine, ev, why)
		return nil, &PinModelUnavailableError{Model: canon, Machine: machine, Source: source, Evidence: why, WarmHost: warmHost}
	case evDeclared:
		if warmHost != "" {
			if !fallbackOn {
				// ★ 2026-11-09（P80 真机那一格）：pin 到 Mr2109 时它的卵是冷的、而 edge-node 那枚热着 ⇒
				//   旧行为一律 fail-closed「可改钉那台」，人看到的就是「每次做任务都要先手工 egg run」。
				//   先按需孵本机那枚；孵到 ready 就照原 pin 走，孵不动才照旧 fail-closed。
				if g.autoHatchOnPin(canon, machine) {
					log.Printf("🥚 route_pin: model=%s pin=%s evidence=declared（%s）且别处有驻留 ⇒ 按需孵本机成功，照 pin 放行", canon, machine, why)
					break
				}
				log.Printf("⛔ route_pin: model=%s pin=%s evidence=declared（%s）但 %s 有驻留（%s）⇒ fail-closed（缺省 fail；要回落给 `--on-missing fallback` 或设 %s=fallback）",
					canon, machine, why, warmHost, warmWhy, pinUnavailableEnv)
				return nil, &PinModelUnavailableError{Model: canon, Machine: machine, Source: source, Evidence: why, WarmHost: warmHost}
			}
			log.Printf("↩️ route_pin: model=%s pin=%s evidence=declared 未驻留，按 %s 回落到 %s（%s）",
				canon, machine, fallbackWhy, warmHost, warmWhy)
			return g.routeToWarmCandidate(canon, warmHost, source, required)
		}
		log.Printf("🔒 route_pin: model=%s pin=%s evidence=declared（%s）—— 机群内无更热候选 ⇒ 允许冷启（旧行为）",
			canon, machine, why)
	case evResident:
		log.Printf("🔒 route_pin: model=%s pin=%s evidence=resident（%s）", canon, machine, why)
	default:
		log.Printf("⚠️ route_pin: model=%s pin=%s 无心跳快照 ⇒ 判不了，维持命中即用", canon, machine)
	}

	if gerr := g.gateRoute(canon, machine, required); gerr != nil {
		return nil, fmt.Errorf("显式指定机器（%s）：模型 %s 在 %s 上被能力硬门拦下（**不豁免**）⇒ %w",
			source, canon, machine, gerr)
	}
	ip, port := g.fleetNode(machine)
	log.Printf("🔒 显式指定机器（来源 %s）：model=%s → %s（命中即用 —— 熔断/活性/轮询打分不参与判决）",
		source, canon, machine)
	if g.isTripped(machine) {
		log.Printf("⚠️ 显式指定机器：%s 当前**在熔断计数里**（T7）—— 命中即用照落，这一行只是把信号打出来", machine)
	}
	if g.snapshotFor(machine) == nil {
		log.Printf("⚠️ 显式指定机器：%s 当前**没有心跳快照** —— 命中即用照落（活性过滤不参与），这一行只是把信号打出来", machine)
	}
	return &RouteResult{
		Host:  machine,
		Port:  port,
		URL:   fmt.Sprintf("http://%s:%d/infer", ip, port),
		File:  cand.File,
		MemGB: cand.MemGb,
	}, nil
}

// ModelCandidateView —— 本件只从候选上取两格（文件 + 内存预算）。
//
// 为什么不直接持 `config.ModelCandidate`：本件对候选的必要信息就是这两格，
// 把整个结构体搬进来会让「本件依赖了候选的哪几格」变得不可见。
type ModelCandidateView struct {
	File  string
	MemGb int
}

// ── 跨机同名模型：pin 命中但该机实际没有这个模型（2026-11-04）───────────────
//
// 为什么需要一枚**独立的错误类型**：这条路以前是把请求原样转发给一台没有模型的机器，
// 由上游吐 `503 model not available`——那和"机器真的坏了"同码、同文案，调用方分不清，
// 于是重试带着同一枚 X-Zerg-Machine 头又回到同一台（线上实证 457/457 次跨机 0 次）。
// 现在选路层直接拒绝，码是 `route_pin_model_unavailable`（503），并点名：
// 钉的是哪台、模型是哪个、证据是什么、机群里哪台有驻留可换。
type PinModelUnavailableError struct {
	Model    string
	Machine  string
	Source   string // 钉的来源：请求头 X-Zerg-Machine / 覆盖表路径
	Evidence string // 实测证据（如「heartbeat 的 resident[]/models 均无此模型」）
	WarmHost string // 机群里确有驻留的另一台（可执行的替代；没有则空）
}

func (e *PinModelUnavailableError) Error() string {
	msg := fmt.Sprintf("显式指定机器（%s）：模型 %s 在 %s 上**实际没有**（%s）⇒ 不直打",
		e.Source, e.Model, e.Machine, e.Evidence)
	if e.WarmHost != "" {
		msg += fmt.Sprintf("；机群里 %s 有驻留，可改钉那台", e.WarmHost)
	}
	return msg
}

// Code 给调度器/调用方一个稳定判据（与 classifyRouteError 返回的 code 一致）。
func (e *PinModelUnavailableError) Code() string { return "route_pin_model_unavailable" }

// pinUnavailableEnv —— pin 目标机没有模型时的**进程级**处置开关（命令行还有**本轮**那一枚
// `chat send --on-missing fallback`，两者同义、同一判词 `pinFallbackAllowed`）。
//
//	缺省 / fail  ⇒ fail-closed：返回 route_pin_model_unavailable（503），绝不静默换机
//	fallback     ⇒ 仅当目标机缺该模型、且**别处确有驻留**时回落到那台（并打日志点名原因）
//
// 硬拒绝（evAbsent：心跳里根本没这个模型）**也**受这一判词约束：只有显式 fallback 且别处确有
// resident 时才回落；缺省仍 fail-closed（不拿"别处也许行"当理由）。
const pinUnavailableEnv = "ZERG_ROUTE_PIN_UNAVAILABLE"

func pinUnavailableFallbackEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(pinUnavailableEnv))) {
	case "fallback", "open", "1", "true", "yes", "on":
		return true
	}
	return false
}

// pinFallbackAllowed —— 两条来源合成的唯一判词：本轮头（`--on-missing fallback`）优先，
// 其次进程级 env。返回「是否回落」与「凭什么回落」（回显/日志逐字用它，不写"开关"糊过去）。
//
// ★ 缺省（两者都没给）⇒ (false, "") ⇒ fail-closed —— 这是本条的负控面，测试钉死。
func pinFallbackAllowed(missingMode string) (bool, string) {
	if strings.EqualFold(strings.TrimSpace(missingMode), "fallback") {
		return true, "`--on-missing fallback`"
	}
	if pinUnavailableFallbackEnabled() {
		return true, pinUnavailableEnv + "=fallback"
	}
	return false, ""
}

// routeToWarmCandidate —— 开关打开时的回落：落到**确有驻留**的那台（能力硬门照走）。
func (g *Gateway) routeToWarmCandidate(model, host, source string, required []string) (*RouteResult, error) {
	if gerr := g.gateRoute(model, host, required); gerr != nil {
		return nil, fmt.Errorf("显式指定机器（%s）：回落目标 %s 被能力硬门拦下（**不豁免**）⇒ %w", source, host, gerr)
	}
	for _, c := range g.currentConfig().Models[model] {
		if c.Host != host {
			continue
		}
		ip, port := g.fleetNode(host)
		return &RouteResult{
			Host:  host,
			Port:  port,
			URL:   fmt.Sprintf("http://%s:%d/infer", ip, port),
			File:  c.File,
			MemGB: int(c.MemGb),
		}, nil
	}
	return nil, fmt.Errorf("显式指定机器（%s）：模型 %s 在回落目标 %s 上没有候选", source, model, host)
}
