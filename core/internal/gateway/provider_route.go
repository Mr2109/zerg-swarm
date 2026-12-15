package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/gateway/adapter"
)

// providerFor 在 fleet.yaml 的 providers 段里按 id 精确匹配一条登记。
// 约定（设计稿 §6 S1）：客户端 model 写 provider.id；别名经 aliases 解析后同样落到 id。
// 未命中 ⇒ 返回 false，链路完全回到今天的行为（本地卵路由）。
func (g *Gateway) providerFor(model string) (config.ProviderConfig, bool) {
	cfg := g.currentConfig()
	if cfg == nil {
		return config.ProviderConfig{}, false
	}
	for _, pc := range cfg.Providers {
		if pc.ID == "" {
			continue
		}
		if pc.ID == model {
			return pc, true
		}
	}
	return config.ProviderConfig{}, false
}

// providerStatusFor 把失败类映射到回给客户端的 HTTP 状态。
func providerStatusFor(f Failure, fallback int) int {
	switch f.Class {
	case UpstreamThrottled:
		return http.StatusTooManyRequests
	case UpstreamTimeout:
		return http.StatusGatewayTimeout
	case ClientCancelled:
		return 499
	}
	if fallback >= 400 && fallback < 600 {
		return fallback
	}
	return http.StatusBadGateway
}

// clampProviderMaxTokens —— 把客户端请求体里的 max_tokens / max_completion_tokens 钳到 limit 以内。
// 非法 JSON / 无这两个键 ⇒ 原样返回（不破坏上游体）。
func clampProviderMaxTokens(body []byte, limit int) []byte {
	if limit <= 0 {
		return body
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return body
	}
	changed := false
	for _, k := range []string{"max_tokens", "max_completion_tokens"} {
		if v, ok := m[k]; ok {
			if f, ok := v.(float64); ok && f > float64(limit) {
				m[k] = limit
				changed = true
			}
		}
	}
	if !changed {
		return body
	}
	b, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return b
}

// normalizeProviderStreamBody —— 非流式请求去掉 stream_options（上游要求它只能与 stream=true 同现）。
// ★ 2026-12-15：虫族对话会话（SendMessage→InferStream）本就按 SSE 解析响应；实测带 tools 时
//
//	请求体却是 stream=false ⇒ 上游回非流式 JSON ⇒ SSE 解析得空结果（toolCalls=0）。
//	⇒ 带 tools 的请求强制 stream=true + stream_options.include_usage。
func normalizeProviderStreamBody(body []byte) []byte {
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return body
	}
	changed := false
	if s, _ := m["stream"].(bool); !s {
		if _, hasTools := m["tools"]; hasTools {
			m["stream"] = true
			m["stream_options"] = map[string]any{"include_usage": true}
			changed = true
		} else if _, ok := m["stream_options"]; ok {
			delete(m, "stream_options")
			changed = true
		}
	}
	if !changed {
		return body
	}
	b, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return b
}

// tryProviderRoute 网络模型直连（设计稿 §6 S1 的最小闭环）：
// model 命中 providers[].id ⇒ 直连上游 OpenAI 兼容端点，响应按客户端协议转换后透传。
// 返回 true 表示本请求已由 provider 链路处理（含错误），调用方必须 return。
//
// 本单边界（留给二期剩余项）：pin / 失败回落 / 分档计价 / 能力门槛 / 上游 usage 记账。
func (g *Gateway) tryProviderRoute(w http.ResponseWriter, r *http.Request, adp adapter.Adapter, model string, body []byte, backendPath string) bool {
	pc, ok := g.providerFor(model)
	if !ok {
		return false
	}
	// provider 只认 OpenAI chat 协议；其它后端形态（Codex Responses 透传）先显式拒绝，
	// 绝不把非 chat 的 body 发到 chat/completions。
	if backendPath != "/v1/chat/completions" {
		adp.TransformError(w, http.StatusBadRequest, "provider_protocol_unsupported",
			fmt.Sprintf("provider %q 只支持 /v1/chat/completions（当前后端路径 %s）", pc.ID, backendPath))
		return true
	}

	// 上游模型名以登记为准：客户端只负责写 provider.id。
	body = adapter.JsonSetField(body, "model", pc.Model)
	// ★ 2026-12-15：上游对 max_tokens 有硬范围（如 deepseek-flash [1,393216]）——
	//   客户端（虫族 chat，按远超此数的预算）发来的超限值会被 400 拒 ⇒ 按 provider 登记 max_output 钳位。
	if pc.MaxOutput > 0 {
		body = clampProviderMaxTokens(body, pc.MaxOutput)
	}
	// ★ 2026-12-15：上游（DeepSeek）要求 stream_options 只能与 stream=true 同现；
	//   虫族 chat 带 tools 时发 stream=false 但 body 仍带 stream_options ⇒ 400。
	//   非流式请求把 stream_options 去掉。
	body = normalizeProviderStreamBody(body)
	// 调试（2026-12-15）：看请求体里到底有没有 tools / stream
	if dbg := map[string]any{}; json.Unmarshal(body, &dbg) == nil {
		toolsN := 0
		if t, ok := dbg["tools"].([]any); ok {
			toolsN = len(t)
		}
		log.Printf("🌐 provider req: keys=%d stream=%v tools=%d", len(dbg), dbg["stream"], toolsN)
	}
	key, err := config.ResolveKeyRef(pc.KeyRef)
	if err != nil {
		log.Printf("❌ provider %s: key_ref 解析失败: %v", pc.ID, err)
		adp.TransformError(w, http.StatusServiceUnavailable, "provider_key_unavailable", err.Error())
		return true
	}
	req, err := ProviderShimBuildRequest(pc, key, body)
	if err != nil {
		log.Printf("❌ provider %s: 构造请求失败: %v", pc.ID, err)
		adp.TransformError(w, http.StatusInternalServerError, "provider_build_failed", err.Error())
		return true
	}
	req = req.WithContext(r.Context())

	start := time.Now()
	resp, err := g.client.Do(req)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		f := Classify(pc.Vendor, 0, "", "", err.Error(), r.Context().Err(), true, false)
		log.Printf("🌐 provider call: id=%s model=%s status=0 elapsed_ms=%d class=%s err=%v", pc.ID, pc.Model, elapsed, f.Class, err)
		adp.TransformError(w, providerStatusFor(f, 0), string(f.Class), fmt.Sprintf("provider %s 调用失败: %v", pc.ID, err))
		return true
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		f := Classify(pc.Vendor, resp.StatusCode, "", "", string(raw), r.Context().Err(), false, true)
		log.Printf("🌐 provider call: id=%s model=%s status=%d elapsed_ms=%d class=%s", pc.ID, pc.Model, resp.StatusCode, elapsed, f.Class)
		log.Printf("🌐 provider err body: %.400s", string(raw))
		adp.TransformError(w, providerStatusFor(f, resp.StatusCode), string(f.Class),
			fmt.Sprintf("provider %s 返回 %d（%s）", pc.ID, resp.StatusCode, f.Class))
		return true
	}

	log.Printf("🌐 provider call: id=%s model=%s status=%d elapsed_ms=%d", pc.ID, pc.Model, resp.StatusCode, elapsed)
	// 调试：非流式响应原文前 300 字（查 tool_calls 有没有被解析）
	if !strings.Contains(resp.Header.Get("Content-Type"), "event-stream") {
		if raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 256<<10)); rerr == nil {
			_ = resp.Body.Close()
			resp.Body = io.NopCloser(bytes.NewReader(raw))
			log.Printf("🌐 provider resp: %.300s", string(raw))
		}
	}
	// 响应透传交给客户端适配器：chat 走 SSE/JSON 原样透传，claude 走 chat→Anthropic 状态机。
	adp.TransformResponse(w, resp, r, body)
	return true
}
