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
	for _, header := range []string{"User-Agent", "Accept"} {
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
