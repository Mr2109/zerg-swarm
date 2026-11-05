// package gateway - 转发逻辑：将请求转发到子端 :8100/infer。
//
// 转发规则：
//   - POST http://{host}:8100/infer
//   - body = 原请求体 + "_path" 字段（值为原始端点路径如 /v1/responses）
//   - 认证头透传（Authorization / X-Auth-Token / x-api-key）
//   - 响应透传（非流式完整返回 / 流式逐 chunk）
//
// v1 血泪教训：
//   - 大 body 支持：按 Content-Length 循环读，>64KB 不截断
//   - SSE 流式逐 chunk 转发，不能缓冲完整响应再发（v1 教训：大响应缓冲导致 Codex 超时）

package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/gateway/adapter"
	"github.com/Mr2109/zerg-swarm/core/internal/tracectx"
)

// forwardToBackend 转发请求到子端 :8100/infer。
//
// 参数：
//   - route: 路由结果（host + port）
//   - originalPath: 原始端点路径（如 /v1/responses）
//   - body: 原始请求体
//   - headers: 需要透传的认证头
//   - required: 本次请求的必需能力（待修补 #38 ②）——本函数内的换机 failover 会重新选路，
//     required 必须一并透传给 pickFallbackRoute，保证换机后的目标引擎重新过能力门槛。
//     没有必需能力的调用点（压缩/摘要等纯文本内部请求）显式传 nil。
//
// 返回：
//   - 子端响应（直接透传，不做格式转换）
func (g *Gateway) forwardToBackend(
	ctx context.Context,
	route *RouteResult,
	originalPath string,
	body []byte,
	headers http.Header,
	required []string,
) (*http.Response, error) {
	// 构造转发 URL：直接用 pickRoute 算好的 URL（已含 IP + 端口）
	forwardURL := route.URL
	log.Printf("🔄 forwarding to agent: %s", forwardURL)

	// 添加 "_path" 字段到请求体
	// v1 Python agent 根据 _path 转发到后端对应端点
	var reqMap map[string]interface{}
	if err := json.Unmarshal(body, &reqMap); err != nil {
		return nil, fmt.Errorf("failed to parse request body: %w", err)
	}

	// 添加 _path 字段
	reqMap["_path"] = originalPath

	// 重新序列化为 JSON
	forwardBody, err := json.Marshal(reqMap)
	if err != nil {
		return nil, fmt.Errorf("failed to serialize request body: %w", err)
	}

	// 创建转发请求（用独立超时 context，不跟客户端 context 走）
	// v1 教训：客户端断开/超时不应中断后端推理（DS4 冷加载 60-90s）
	// 治本（2026-08-12）：不移除 defer cancel——但 cancel 不能在返回时执行！
	// 根因：defer cancel() 在函数返回时取消 forwardCtx → resp.Body 的 context 被取消
	// → 网关 io.Copy 读响应中途 context canceled（EOF 根因——读到 ~3902 截断）
	// 修复：cancel 延迟到响应体读完才调用（用 Once + 响应体包装）
	// ★ 2026-10-25 改：原先固定用 context.Background()（"不跟客户端走"），实测代价是**孤儿请求**——
	//   CLI 墙钟放弃后控制器仍替它等满 10 分钟，子端队列里这一项还活着，后续请求排队 3.7 分钟才开工
	//   （edge-node /slots 现读：slot3 长时间 is_processing=True；agent 侧单 worker 被堵死）。
	//   改为跟随入参 ctx：客户端一断，上游立刻取消，孤儿不再产生。冷加载被打断的代价有界（最多白装一次），
	//   而排队堵死的代价是**所有会话**一起等 —— 权衡后取前者。
	forwardCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	forwardReq, err := http.NewRequestWithContext(forwardCtx, "POST", forwardURL, bytes.NewBuffer(forwardBody))
	if err != nil {
		// v2.5.6 修复（2026-08-29 q2 go vet）: 提前 return 必须 cancel——防 context 泄漏（10min 定时器挂着）
		cancel()
		return nil, fmt.Errorf("failed to create forward request: %w", err)
	}

	// 设置 Content-Type（保持原请求的 Content-Type）
	if contentType := headers.Get("Content-Type"); contentType != "" {
		forwardReq.Header.Set("Content-Type", contentType)
	} else {
		forwardReq.Header.Set("Content-Type", "application/json")
	}

	// 认证透传：统一转成子端认的 X-Auth-Token
	// 客户端可能用三种认证（X-Auth-Token / Bearer / x-api-key），子端只认 X-Auth-Token
	token := adapter.ExtractAuthToken(headers)
	if token != "" {
		forwardReq.Header.Set("X-Auth-Token", token)
		log.Printf("🔐 passing through auth header: X-Auth-Token")
	}

	// 透传其他重要头（可选）
	//
	// X-Zerg-Class（queue-class）：档位必须原样到子端 —— 子端等待队列按它排序（引擎侧做不了
	// 请求级优先）。★ 只在客户端**带了**时透传：网关**不补缺省**（缺省档是子端的权，Q-F；
	// 网关一补就把「没说」变成「说了 cocoon」，两处口径从此分家）。闭集校验也在子端入站面
	// （那里能回 400 点名），网关不做归一化、不做改写。
	for _, header := range []string{"User-Agent", "Accept", "X-Zerg-Class"} {
		if value := headers.Get(header); value != "" {
			forwardReq.Header.Set(header, value)
		}
	}

	// ── T1.6 传播：出站到子端必须带上 W3C traceparent + baggage ──
	// 目的（设计稿 v1.2 B16）：跨进程/跨节点这条链要能拼上 —— 主控这侧的事件、子端那侧的日志
	// 靠同一个 trace_id 对账。三档来源（见 tracectx.SetOutbound）：① 上游请求头 ② 本会话入站已采纳的
	// trace ③ 本侧新生成 root；三档都不动业务语义（拿不到随机源 ⇒ 一个字都不写，绝不拦转发）。
	traceSession := extractSessionID(body)
	traceOut := tracectx.SetOutbound(forwardReq.Header, headers, traceSession, tracectx.ReplayMarked())
	ObsTrace(ObsTraceFact{
		Dir: "out", Session: traceSession, Model: modelName(reqMap),
		PeerHost: route.Host, PeerPath: "/infer",
		TraceID:      traceOut.Trace.TraceID,
		SpanID:       traceOut.Trace.SpanID,
		ParentSpanID: traceOut.ParentSpanID,
		ParentSource: traceOut.ParentSource,
		Traceparent:  traceOut.Traceparent,
		Baggage:      traceOut.BaggageHeader,
		Root:         traceOut.Root,
		Upstream:     traceOut.Upstream,
		RejectReason: traceErrText(traceOut.Err),
	})
	if traceOut.BaggageErr != nil {
		log.Printf("⚠️ 传播: baggage 未带上（%v）——traceparent 照常", traceOut.BaggageErr)
	}
	if traceOut.Err != nil {
		log.Printf("⚠️ 传播: 本轮未写传播头（%v）——不影响转发", traceOut.Err)
	}

	// 发起转发请求（v2.5.4.10 模型超时覆盖——适配器声明 timeout_sec）
	log.Printf("📤 sending forward request to %s", forwardURL)
	var resp *http.Response
	// 模型级超时覆盖（适配器声明——Qwen3.8 120s/Nemotron 60s——覆盖全局 90s）
	// v2.5.6 故障自愈（Mr2109 2026-08-28）: 语义修正——适配器 timeout_sec 注释是"首 token 超时"
	// 之前实现覆盖整个请求 context → 长生成（13万token 思考模型）永远 120s 被杀 → 熔断风暴根因
	// 修正: timeout_sec 只作用于首字节等待（ResponseHeaderTimeout）——总超时放宽给长生成
	if override := g.getRequestTimeout(modelName(reqMap)); override > 0 {
		overrideClient := &http.Client{
			Timeout: 45 * time.Minute, // 长生成总超时（13万token思考模型 27B ~75tok/s ≈ 29min——留余量）
			Transport: &http.Transport{
				Proxy:                 nil,
				DisableKeepAlives:     true,
				ResponseHeaderTimeout: time.Duration(override) * time.Second, // 首 token 超时（适配器声明）
			},
		}
		resp, err = overrideClient.Do(forwardReq)
	} else {
		resp, err = g.client.Do(forwardReq)
	}
	// 乙-2：读子端自报的排队时长（响应头；best-effort，缺失就是不写，不编造 0）
	if resp != nil {
		if v := resp.Header.Get("X-Zerg-Queued-Ms"); v != "" {
			if n, perr := strconv.ParseInt(v, 10, 64); perr == nil {
				ObsQueued(route.Host, modelName(reqMap), n)
			}
		}
	}
	if err != nil {
		// v2.5.6 修复（2026-08-29 q2 go vet）: 请求失败提前 return 必须 cancel——防 context 泄漏
		cancel()
		// v2.5.4.9 C failover：转发失败（超时/连接错误——卡死检测）→ 换机器重试 1 次
		// 场景: node-a 单槽卡死——ResponseHeaderTimeout 60s 触发——换本机/其他候选
		// reason 传真实错误原文：failover 会涨失败/熔断计数，计数必须带原因（快照 last_error 可见）
		// required 透传（待修补 #38 ②）：换机是重新选路，新目标引擎必须重新过按引擎的能力门槛。
		// ★ 客户端取消 / 上游 ctx 已死 ⇒ 不是机器故障：不记失败、不换机（换到哪台都一样，
		//   调用方已经不在了），把「这是取消」如实上抛，交给上层按 499 收尾。
		if isClientCancel(ctx, err) {
			log.Printf("⏸ client canceled while forwarding to %s — no failure count, no failover (%v)", route.Host, err)
			return nil, fmt.Errorf("client canceled: %w", err)
		}
		if failoverRoute, ferr := g.pickFallbackRoute(route, modelName(reqMap), fmt.Sprintf("backend %s forward failed: %v", route.Host, err), required); ferr == nil {
			log.Printf("🔄 C failover: %s forward failed (%v) — switching to %s", route.Host, err, failoverRoute.Host)
			// 丁：把「回落给谁、为什么」落进观测（不再只活在日志里；best-effort，不影响转发）
			ObsFailover(route.Host, failoverRoute.Host, err.Error(), modelName(reqMap))
			return g.forwardToBackend(ctx, failoverRoute, originalPath, body, headers, required)
		} else {
			// 换机被能力硬门槛拦下（待修补 #38 ②）：把门槛错误**原样上抛**，保住统一原因码
			// （capability_unavailable/400）。不这样处理，真实原因会被下面的 transport 错误
			// 盖成 502 upstream_fail——拦截是对的，但原因丢了就不是「同一套原因码」。
			var ge *CapabilityGateError
			if errors.As(ferr, &ge) {
				return nil, ferr
			}
		}
		// 诊断（2026-09-14）：主控自身进程拨号失败时，做三层对照以定位层级
		// 背景：同机其它进程（终端/launchd/同签名身份）都能拨通本地址，唯独主控不行。
		g.logDialDiagnostics(forwardURL, err)
		return nil, fmt.Errorf("forward request failed: %w", err)
	}

	// ★ 诊断（2026-10-25 · K2b）：`ZERG_DUMP_UPSTREAM=<前缀>` ⇒ 把上游**原文**落盘，
	//   用来判断 reasoning_content 是在上游就没有、还是我们这层丢的。默认关闭、零行为改变。
	dumpPrefix := os.Getenv("ZERG_DUMP_UPSTREAM")
	if dumpPrefix == "" {
		if _, statErr := os.Stat("/tmp/zerg_sse_dump_on"); statErr == nil {
			dumpPrefix = "/tmp/zerg_sse"
		}
	}
	if dumpPrefix != "" && resp != nil && resp.Body != nil {
		digest := fmt.Sprintf("%s-%d", dumpPrefix, time.Now().UnixNano())
		if f, ferr := os.Create(digest + ".req.json"); ferr == nil {
			f.Write(forwardBody)
			f.Close()
		}
		if strings.Contains(resp.Header.Get("Content-Type"), "event-stream") {
			if f, ferr := os.Create(digest + ".sse"); ferr == nil {
				resp.Body = &dumpReadCloser{Reader: io.TeeReader(resp.Body, f), Closer: resp.Body, file: f}
				log.Printf("🧪 upstream dump: %s.sse", digest)
			}
		} else {
			b, rerr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if rerr == nil {
				os.WriteFile(digest+".json", b, 0o600)
				resp.Body = io.NopCloser(bytes.NewReader(b))
				log.Printf("🧪 upstream dump: %s.json", digest)
			}
		}
	}
	// v2.5.4.9 reasoning 兜底：思考模型（Nemotron/Qwen3.8）content 空时拼 reasoning_content
	// 读 body → content 空 → 用 reasoning_content 填充 → 重新构造 resp
	resp = g.applyReasoningFallback(resp)
	if resp == nil {
		// v2.5.6 修复（2026-08-29 q2 go vet）: 响应处理失败也要 cancel——防 context 泄漏
		cancel()
		return nil, fmt.Errorf("failed to handle forward response")
	}

	// 治本（2026-08-12）：cancel 绑定到响应体——读完才取消 context
	// （不能在函数返回时 defer cancel——resp.Body 的 context 会立即取消导致读取截断）
	resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancel}

	// 缺口 ⑤（2026-09-19 Mr2109「开工」）：冷卵自动孵。
	// 只在该机**真的**回了 5xx「model not available」之后才孵，然后**原地重发一次**——
	// 热路径零侵入（2xx 一个字节都不多读），只重发一次（不掩盖真故障）。
	// 第一版"转发前预探测"被既有 trace 用例证伪（每次转发多打一跳），故不用。
	if !eggRetryDone(ctx) && peekModelNotAvailable(resp) {
		if g.hatchEgg(modelName(reqMap), route.Host) {
			log.Printf("🥚 cold egg hatched — retrying %s once (model=%s)", route.Host, modelName(reqMap))
			_ = resp.Body.Close()
			cancel()
			return g.forwardToBackend(withEggRetry(ctx), route, originalPath, body, headers, required)
		}
	}

	return resp, nil
}

// cancelOnCloseBody 包装响应体——关闭时取消 context（响应读完/出错才 cancel）。
type cancelOnCloseBody struct {
	io.ReadCloser
	cancel func()
	once   sync.Once
}

func (b *cancelOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.cancel)
	return err
}

// dumpReadCloser —— 诊断用：读上游流的同时把原文写盘（ZERG_DUMP_UPSTREAM 才启用）。
type dumpReadCloser struct {
	io.Reader
	Closer io.Closer
	file   *os.File
}

func (d *dumpReadCloser) Close() error {
	err := d.Closer.Close()
	if d.file != nil {
		d.file.Close()
	}
	return err
}

// Class 一次上游失败的归类。**只有前四类进 provider 故障率**。
type Class string

const (
	// UpstreamThrottled 真限流 ⇒ 退避重试（Retry-After 是下界 + jitter）。
	UpstreamThrottled Class = "upstream_throttled"
	// UpstreamTimeout 上游读超时 ⇒ 可重试。
	UpstreamTimeout Class = "upstream_timeout"
	// UpstreamTruncated 流断 / 无 [DONE] ⇒ 可重试，且必须预扣对账。
	UpstreamTruncated Class = "upstream_truncated"
	// UpstreamUnavailable 5xx / 欠费 / 鉴权失效 / 套餐到期 ⇒ **不重试，报错停下**。
	// 缺这一类的话，「欠费」会被当成超时而重试到天亮（调研 A1）。
	UpstreamUnavailable Class = "upstream_unavailable"
	// ClientContextOverflow 超上下文 ⇒ 绝不重试。
	ClientContextOverflow Class = "client_context_overflow"
	// ClientCancelled 客户端主动取消 ⇒ **不计故障、不熔断、不换机器**。
	ClientCancelled Class = "client_cancelled"
	// GatewayError 其余（参数错等）⇒ 不重试。
	GatewayError Class = "gateway_error"
)

// Retryable 该类是否允许重试。
func (c Class) Retryable() bool {
	switch c {
	case UpstreamThrottled, UpstreamTimeout, UpstreamTruncated:
		return true
	}
	return false
}

// CountsTowardHealth 该类是否计入 provider 故障率（决定熔断）。
// 取消与上下文超限是**客户端侧**的事，绝不能算到 provider 头上——
// 否则就是「客户端取消 → 误计 → 连环熔断」。
func (c Class) CountsTowardHealth() bool {
	switch c {
	case UpstreamThrottled, UpstreamTimeout, UpstreamTruncated, UpstreamUnavailable:
		return true
	}
	return false
}

// Failure 一次失败的完整现场（供记账）。
type Failure struct {
	Class      Class
	StatusCode int
	Code       string // error.code
	Type       string // error.type（OpenAI 官方从未发布完整枚举，只当提示）
	Detail     string
}

// rule 一条厂商规则。
type rule struct {
	provider string   // "openai" / "glm" / "dashscope" / "deepseek" / "kimi" / "*"
	codes    []string // 命中任一即可（小写比较）
	class    Class
}

// rules 代码表。命中顺序：先厂商专属，再 * 通配。
// 维护口径：新增厂商只加行，不改逻辑；每行都要有来源（见设计稿 §10.1）。
var rules = []rule{
	// ── OpenAI ─────────────────────────────────────────────
	{"openai", []string{"credit_balance_exhausted", "organization_spend_limit_exceeded",
		"project_spend_limit_exceeded", "organization_usage_limit_exceeded"}, UpstreamUnavailable},
	{"openai", []string{"insufficient_quota"}, UpstreamUnavailable},
	{"openai", []string{"context_length_exceeded"}, ClientContextOverflow},
	{"openai", []string{"invalid_api_key", "account_deactivated"}, UpstreamUnavailable},

	// ── 智谱 GLM：429 里只有 1302 是真限流 ────────────────────
	{"glm", []string{"1302"}, UpstreamThrottled},
	{"glm", []string{"1113", "1309", "1310", "1308", "1316", "1317", "1318", "1319", "1320", "1321"}, UpstreamUnavailable},
	{"glm", []string{"1261"}, ClientContextOverflow},

	// ── 阿里云百炼：★ 最大的坑 ───────────────────────────────
	// 429 + insufficient_quota + "Allocated quota exceeded" 其实是 **TPS/TPM 限流**（官方原文），
	// 有真实 issue 证明它被误判成 billing 并禁用 key 24h；而真欠费 Arrearage 反而是 400。
	{"dashscope", []string{"insufficient_quota"}, UpstreamThrottled},
	{"dashscope", []string{"prepaidbilloverdue", "postpaidbilloverdue", "budgetlimitexceeded", "commoditynotpurchased"}, UpstreamUnavailable},
	{"dashscope", []string{"arrearage"}, UpstreamUnavailable},

	// ── DeepSeek：欠费走 402（由状态码兜住），无上下文码 ──────
	{"deepseek", []string{"insufficient_balance"}, UpstreamUnavailable},

	// ── Kimi ───────────────────────────────────────────────
	{"kimi", []string{"exceeded_current_quota_error"}, UpstreamUnavailable},

	// ── 通配 ───────────────────────────────────────────────
	{"*", []string{"rate_limit_exceeded", "rate_limit_error", "too_many_requests"}, UpstreamThrottled},
	{"*", []string{"unauthorized", "invalid_authentication", "authentication_error"}, UpstreamUnavailable},
}

// 上下文超限的文本兜底（有些厂商不给码，只给 message）。
var ctxOverflowMarkers = []string{
	"context_length_exceeded",
	"maximum context length is",
	"range of input length",
	"input token length too long",
	"model_context_window_exceeded",
}

// Classify 按设计稿 §10.1 的 eval_order 判类。
//   - ctxErr 传请求自身的 context 错误（用于识别客户端取消）
//   - streamStarted && !streamClosed 表示流已开但没正常收尾
func Classify(provider string, status int, code, typ, detail string, ctxErr error, streamStarted, streamClosed bool) Failure {
	f := Failure{StatusCode: status, Code: code, Type: typ, Detail: detail}
	low := strings.ToLower(code)

	// ① 客户端取消（最优先：它绝不能算到 provider 头上）
	if errors.Is(ctxErr, context.Canceled) {
		f.Class = ClientCancelled
		return f
	}
	// ② 连不上 / 读超时
	if status == 0 {
		f.Class = UpstreamTimeout
		return f
	}
	// ③ 上下文超限：先看码表，再看文本兜底
	if matched, c := matchRule(provider, low); matched {
		if c == ClientContextOverflow {
			f.Class = c
			return f
		}
	}
	dlow := strings.ToLower(detail)
	for _, m := range ctxOverflowMarkers {
		if strings.Contains(dlow, m) {
			f.Class = ClientContextOverflow
			return f
		}
	}
	// ④ 厂商规则（欠费/鉴权/限流/套餐）
	if matched, c := matchRule(provider, low); matched {
		f.Class = c
		return f
	}
	// ⑤ 状态码兜底
	switch {
	case status == 402: // DeepSeek 欠费
		f.Class = UpstreamUnavailable
	case status == 401 || status == 403:
		f.Class = UpstreamUnavailable
	case status == 429:
		f.Class = UpstreamThrottled
	case status >= 500:
		f.Class = UpstreamUnavailable
	case status >= 400:
		f.Class = GatewayError
	}
	// ⑥ 流断
	if f.Class == "" && streamStarted && !streamClosed {
		f.Class = UpstreamTruncated
	}
	if f.Class == "" {
		f.Class = GatewayError
	}
	return f
}

// matchRule 先厂商专属，再 '*'。返回 (是否命中, 类)。
func matchRule(provider, lowCode string) (bool, Class) {
	if lowCode == "" {
		return false, ""
	}
	for _, r := range rules {
		if r.provider != provider {
			continue
		}
		for _, c := range r.codes {
			if lowCode == c {
				return true, r.class
			}
		}
	}
	for _, r := range rules {
		if r.provider != "*" {
			continue
		}
		for _, c := range r.codes {
			if lowCode == c {
				return true, r.class
			}
		}
	}
	return false, ""
}

// ── 网络模型接入 T3：出站通道（openai-compatible · 一期）─────────────────
//
// 设计稿：~/.zerg/state/设计-网络模型接入-20261103.md §3.1 / §10.2
//
// 三件事：
//  ① 按 ProviderConfig 组装出站请求（密钥经 ResolveKeyRef 取，**永不回显**）
//  ② 流式 usage 双形态解析（独立 choices:[] 尾 chunk / 挂在最后内容 chunk）
//  ③ 失败交 Classify 归类（单2 已落）

// ProviderShimBuildRequest 组装一次出站 chat/completions 请求。
// key 由调用方从 ResolveKeyRef 取后传入；本函数**不读盘、不落盘、不打印**密钥。
func ProviderShimBuildRequest(pc config.ProviderConfig, key string, body []byte) (*http.Request, error) {
	if pc.BaseURL == "" {
		return nil, errors.New("provider base_url 为空")
	}
	if key == "" {
		return nil, errors.New("provider 密钥为空（key_ref 解析失败？）")
	}
	u := strings.TrimRight(pc.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	return req, nil
}

// ProviderShimUsage 一次调用的 token 用量。
type ProviderShimUsage struct {
	PromptTokens     int
	CompletionTokens int
	Found            bool
}

// ProviderShimParseUsage 解析一行 SSE data。
//
// ★ 必须同时吃两种形态（调研实测）：
//   - OpenAI / 百炼：需 stream_options.include_usage，**末尾独立 chunk**，choices 为 []，带 usage
//   - DeepSeek：**没有独立 usage chunk**，usage 挂在最后一个**内容** chunk 上
//
// 只认「choices 为空」的解析器在 DeepSeek 上永久拿不到 usage —— 这就是本函数存在的理由。
func ProviderShimParseUsage(line []byte) ProviderShimUsage {
	line = bytes.TrimSpace(line)
	if !bytes.HasPrefix(line, []byte("data:")) {
		return ProviderShimUsage{}
	}
	payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
	if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
		return ProviderShimUsage{}
	}
	var chunk struct {
		Choices []json.RawMessage `json:"choices"`
		Usage   *struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(payload, &chunk); err != nil {
		return ProviderShimUsage{}
	}
	if chunk.Usage == nil {
		return ProviderShimUsage{}
	}
	// 不区分「独立 chunk」与「挂在内容 chunk 上」—— 只要有 usage 就取。
	return ProviderShimUsage{
		PromptTokens:     chunk.Usage.PromptTokens,
		CompletionTokens: chunk.Usage.CompletionTokens,
		Found:            true,
	}
}

// ProviderShimDo 发出一次非流式请求，返回原始响应体。
// 调用方负责关闭 body。失败时返回的 Failure 已由 Classify 归类。
func ProviderShimDo(ctx context.Context, client *http.Client, pc config.ProviderConfig, key string, body []byte) ([]byte, Failure, error) {
	req, err := ProviderShimBuildRequest(pc, key, body)
	if err != nil {
		return nil, Failure{Class: GatewayError, Detail: err.Error()}, err
	}
	req = req.WithContext(ctx)
	resp, err := client.Do(req)
	if err != nil {
		// 连不上 / 客户端取消：Classify 会区分（取消不计 provider 故障率）
		return nil, Classify(pc.Vendor, 0, "", "", err.Error(), ctx.Err(), false, false), err
	}
	defer resp.Body.Close()
	raw, rerr := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		f := Classify(pc.Vendor, resp.StatusCode, "", "", string(raw), ctx.Err(), false, true)
		return raw, f, fmt.Errorf("provider %s 返回 %d（%s）", pc.ID, resp.StatusCode, f.Class)
	}
	if rerr != nil {
		f := Classify(pc.Vendor, 0, "", "", rerr.Error(), ctx.Err(), true, false)
		return raw, f, rerr
	}
	return raw, Failure{Class: ""}, nil
}

// ── T4：两个硬上限（一期最便宜的烧钱闸）───────────────────────────────
//
// 设计稿 §6 决定 3：完整预算闸放三期，一期先要两个硬上限 —— 单次 max_output + 每日调用次数。
// 两个都是 fail-closed：配了就必须守，超了拒跑并如实报，不静默截断。

// ProviderShimCapError 超过硬上限。
type ProviderShimCapError struct {
	Reason string
	Limit  int
	Actual int
}

func (e *ProviderShimCapError) Error() string {
	return fmt.Sprintf("provider 硬上限拦截：%s（上限 %d，实际 %d）", e.Reason, e.Limit, e.Actual)
}

// ProviderShimCheckCaps 请求前的硬上限检查。
//   - maxTokens 是本轮要用的 max_tokens（0 表示不限制）
//   - callsToday 是今天该 provider 已调用次数（调用方自己数，本函数不落盘）
//
// 两条规则都只在该字段非 0 时生效 —— 0 = 不额外限制（配置面明确约定）。
func ProviderShimCheckCaps(pc config.ProviderConfig, maxTokens, callsToday int) error {
	if pc.MaxOutput > 0 && maxTokens > pc.MaxOutput {
		return &ProviderShimCapError{Reason: "单次 max_tokens 超上限", Limit: pc.MaxOutput, Actual: maxTokens}
	}
	if pc.DailyCalls > 0 && callsToday >= pc.DailyCalls {
		return &ProviderShimCapError{Reason: "每日调用次数已达上限", Limit: pc.DailyCalls, Actual: callsToday}
	}
	return nil
}

// ProviderShimEstimateCost 按配置单价估算费用（元）。单价为 0 表示未配，返回 0。
// 口径：分档计价在多期做，一期只做 in/out 两档线性（够用来兜「跑飞烧钱」）。
func ProviderShimEstimateCost(pc config.ProviderConfig, promptTokens, completionTokens int) float64 {
	if pc.Pricing == nil {
		return 0
	}
	return float64(promptTokens)/1e6*pc.Pricing.InPerMTok +
		float64(completionTokens)/1e6*pc.Pricing.OutPerMTok
}

// ── T5：provider 健康与熔断判定 ──────────────────────────────────────
//
// 一条硬规则：只有 CountsTowardHealth() 为真的失败才进熔断计数。
// client_cancelled 与 client_context_overflow 是**客户端侧**的事 ——
// 把它们算进 provider 健康度，就会「客户端一取消 → 误计 → 连环熔断」。
// 公开同型案例：Istio #17556（客户端取消在 Prometheus 里被报成 500）、
// Envoy 默认 split_external_local_origin_errors=false（本地错误与上游错误同桶）。

// ProviderShimShouldTrip 判断这一笔失败是否应触发熔断。
//   - consecutive 是**此前**已累计的连续失败数（不含本笔）
//   - threshold 是熔断阈值，<=0 表示不启用熔断
//
// 返回 false 的两种情况都**绝不能**落地成故障：类不计健康度、或阈值未启用。
func ProviderShimShouldTrip(f Class, consecutive, threshold int) bool {
	if !f.CountsTowardHealth() {
		return false
	}
	if threshold <= 0 {
		return false
	}
	return consecutive+1 >= threshold
}

// ── T6：数据出境白名单（按任务片 · 默认拒绝）──────────────────────────
//
// 为什么按 slice 不按目录：目录级管控在 agent 形态会失效 —— 子端会自己读文件拼进 prompt，
// 目录白名单挡不住。GitHub Copilot 的 content exclusion 官方承认 CLI 与 Agent 模式不支持，
// 同一类坑。可审计的边界是「哪一类任务被允许出境」，不是「哪个目录」。

// ProviderShimEgressError 出境被拒。
type ProviderShimEgressError struct {
	Slice  string
	Reason string
}

func (e *ProviderShimEgressError) Error() string {
	if e.Slice == "" {
		return "provider 出境被拒：" + e.Reason
	}
	return fmt.Sprintf("provider 出境被拒（slice=%s）：%s", e.Slice, e.Reason)
}

// ProviderShimEgressAllowed 判定某个任务片是否允许把数据发给外部 provider。
// 默认拒绝：白名单为空 ⇒ 全拒；slice 不在名单 ⇒ 拒；空 slice ⇒ 拒（无法审计的请求不放行）。
func ProviderShimEgressAllowed(allow []string, slice string) error {
	if len(allow) == 0 {
		return &ProviderShimEgressError{Slice: slice, Reason: "出境白名单为空（默认拒绝）"}
	}
	if slice == "" {
		return &ProviderShimEgressError{Reason: "请求未带任务片，无法审计出境范围"}
	}
	for _, a := range allow {
		if a == slice {
			return nil
		}
	}
	return &ProviderShimEgressError{Slice: slice, Reason: "该任务片不在出境白名单内"}
}

// ── T4（下半）：每次调用落一行记账 ────────────────────────────────────
//
// 口径（设计稿 §3.3）：provider / model / 两档 token / 费用 / 耗时 / 归类 / slice。
// 一行一次调用，append-only；**不写密钥、不写 prompt 正文**。

// ProviderShimObsRecord 一次外部 provider 调用的记账行。
type ProviderShimObsRecord struct {
	TS               string  `json:"ts"`
	Provider         string  `json:"provider"`
	Model            string  `json:"model"`
	Slice            string  `json:"slice,omitempty"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CostYuan         float64 `json:"cost_yuan"`
	LatencyMs        int64   `json:"latency_ms"`
	Class            string  `json:"class,omitempty"`
}

// ProviderShimAppendObs 追加一行记账到 path（append-only · 0600 · 失败不掩盖调用结果）。
// 调用方拿到 err 应**只记日志不抛出** —— 记账失败不该让一次成功的推理变成失败。
func ProviderShimAppendObs(path string, rec ProviderShimObsRecord) error {
	if path == "" {
		return errors.New("provider obs 路径为空")
	}
	if rec.TS == "" {
		rec.TS = time.Now().UTC().Format(time.RFC3339)
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	return f.Sync()
}

// ── T7：服务端路由（客户端只发别名 · provider 由服务端定）────────────────
//
// 调研推翻了「客户端用请求头指定上游」的设计：四家网关（LiteLLM / Higress / APISIX / one-api）
// 一致做法是客户端只发 model alias，provider 与凭证全是服务端配置；越权由 key/team 的
// models 白名单拦截。请求头指定上游有三个洞：客户端自选计费主体、头会被原样转发给上游、
// 与「默认拒绝」的出境策略冲突。

// ProviderShimSelect 按服务端配置挑一个 provider。
//   - pinned 来自 route_pins.json 或任务片绑定；空表示不钉
//   - 返回顺序即 fleet.yaml 里的声明顺序（不排序、不做隐式比价）
func ProviderShimSelect(providers []config.ProviderConfig, pinned string) (config.ProviderConfig, error) {
	if len(providers) == 0 {
		return config.ProviderConfig{}, errors.New("未配置任何外部 provider（走本地卵）")
	}
	if pinned == "" {
		return providers[0], nil
	}
	for _, p := range providers {
		if p.ID == pinned {
			return p, nil
		}
	}
	return config.ProviderConfig{}, fmt.Errorf("钉住的 provider %q 不在配置里", pinned)
}

// ── T8：分档计价（四档）──────────────────────────────────────────────
//
// 调研口径：计费必须分四档 —— 未命中输入 / 命中缓存输入（通常打折）/ 写入缓存（通常加价）/ 输出。
// 只按 in/out 两档算，命中缓存时会系统性高估（有的厂商命中价是 0.1 倍）。

// ProviderShimEstimateCostTiered 四档计价（元）。
//   - cacheHitTokens 是命中缓存的输入 token（含在 promptTokens 里）
//   - cacheWriteTokens 是写入缓存的 token（含在 promptTokens 里）
//
// 缺失的档位按未命中价回落（fail-open 计费更保守：宁可高估不低估）。
func ProviderShimEstimateCostTiered(pc config.ProviderConfig, promptTokens, cacheHitTokens, cacheWriteTokens, completionTokens int) float64 {
	if pc.Pricing == nil {
		return 0
	}
	p := pc.Pricing
	hit := p.CacheHitInPerMTok
	if hit == 0 {
		hit = p.InPerMTok
	}
	write := p.CacheWriteInPerMTok
	if write == 0 {
		write = p.InPerMTok
	}
	miss := promptTokens - cacheHitTokens - cacheWriteTokens
	if miss < 0 {
		miss = 0
	}
	return float64(miss)/1e6*p.InPerMTok +
		float64(cacheHitTokens)/1e6*hit +
		float64(cacheWriteTokens)/1e6*write +
		float64(completionTokens)/1e6*p.OutPerMTok
}

// ── T9：计量接到真实调用点 ────────────────────────────────────────────
//
// ProviderShimDoRecorded 是 ProviderShimDo 的记账版：调用后无论成败都落一行，
// 但**记账失败不影响调用结果**（记账坏了不该让一次成功的推理变成失败）。

// ProviderShimDoRecorded 出站 + 记账。obsPath 为空则只记日志不落盘（本地卵路径不记账）。
func ProviderShimDoRecorded(ctx context.Context, client *http.Client, pc config.ProviderConfig, key string, body []byte, obsPath, slice string) ([]byte, Failure, error) {
	t0 := time.Now()
	raw, f, err := ProviderShimDo(ctx, client, pc, key, body)
	if obsPath == "" {
		return raw, f, err
	}
	rec := ProviderShimObsRecord{
		Provider:  pc.ID,
		Model:     pc.Model,
		Slice:     slice,
		LatencyMs: time.Since(t0).Milliseconds(),
		Class:     string(f.Class),
	}
	if err2 := ProviderShimAppendObs(obsPath, rec); err2 != nil {
		log.Printf("[provider] 记账失败（不影响本次调用）：%v", err2)
	}
	return raw, f, err
}
