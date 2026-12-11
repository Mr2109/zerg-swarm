package gateway

// breaker_log_test.go — 待修补 #20：熔断失败日志的阈值必须引用真实常量 circuitFailThreshold。
//
// 历史缺陷：markFailure 里写死过 "threshold 3" / "(%d/3)"，真实阈值是 circuitFailThreshold=8，
// 日志与判定不符会误导运维。本测试不锚定日志文案字面量，而是断言「格式化输出与常量一致」，
// 因此将来任何把阈值写死的改动都会在此暴露。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
)

// 日志阈值位必须由 circuitFailThreshold 决定（不是任何硬编码数字）。
func TestBreakerFailLogLine_UsesCircuitFailThreshold(t *testing.T) {
	const failCount = 3 // 刻意取一个历史硬编码出现过的计数值
	line := breakerFailLogLine("node-a", failCount)

	// 断言：输出里的阈值位 == 常量（用常量拼出期望，而非写死数字）。
	want := fmt.Sprintf("(%d/%d)", failCount, circuitFailThreshold)
	if !strings.Contains(line, want) {
		t.Fatalf("熔断日志阈值位必须取自 circuitFailThreshold：期望包含 %q，实际 %q", want, line)
	}

	// 回归防护：真实阈值不是 3 时，输出里不得再出现 "(3/3)" 这种历史漂移写法。
	if circuitFailThreshold != 3 && strings.Contains(line, fmt.Sprintf("(%d/%d)", failCount, 3)) {
		t.Fatalf("熔断日志阈值位出现硬编码 3（历史漂移，真实阈值 %d）：%q", circuitFailThreshold, line)
	}
}

// 改变计数值时，阈值位恒定等于 circuitFailThreshold（证明阈值来自常量而非随计数变化）。
func TestBreakerFailLogLine_ThresholdIndependentOfCount(t *testing.T) {
	suffix := fmt.Sprintf("/%d); exceeding threshold will demote", circuitFailThreshold)
	for _, cnt := range []int{1, 3, 8, 100} {
		line := breakerFailLogLine("node-a", cnt)
		if !strings.HasSuffix(line, suffix) {
			t.Fatalf("count=%d 时日志必须以 /%d 收口：%q", cnt, circuitFailThreshold, line)
		}
	}
}

// TestClassifyProviderTraps 守设计稿 §10.1 逐家实证出来的坑。
// 每条断言都对应一个「只按状态码就会判错」的真实场景。
func TestClassifyProviderTraps(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		status   int
		code     string
		detail   string
		want     Class
	}{
		// 智谱：429 里只有 1302 是真限流
		{"GLM 1302 真限流", "glm", 429, "1302", "", UpstreamThrottled},
		{"GLM 1113 欠费", "glm", 429, "1113", "", UpstreamUnavailable},
		{"GLM 1309 套餐到期", "glm", 429, "1309", "", UpstreamUnavailable},
		{"GLM 1317 五小时限额", "glm", 429, "1317", "", UpstreamUnavailable},
		{"GLM 1261 超上下文", "glm", 400, "1261", "", ClientContextOverflow},

		// 阿里云百炼：insufficient_quota 是 TPS/TPM 限流，不是欠费
		{"百炼 insufficient_quota 是限流", "dashscope", 429, "insufficient_quota", "Allocated quota exceeded", UpstreamThrottled},
		{"百炼 PrepaidBillOverdue 欠费", "dashscope", 429, "PrepaidBillOverdue", "", UpstreamUnavailable},
		{"百炼 Arrearage 是 400", "dashscope", 400, "Arrearage", "", UpstreamUnavailable},

		// OpenAI：429 覆盖五种，欠费类必须判停
		{"OpenAI 余额耗尽", "openai", 429, "credit_balance_exhausted", "", UpstreamUnavailable},
		{"OpenAI 项目额度", "openai", 429, "project_spend_limit_exceeded", "", UpstreamUnavailable},
		{"OpenAI 真限流", "openai", 429, "rate_limit_exceeded", "", UpstreamThrottled},
		{"OpenAI 超上下文", "openai", 400, "context_length_exceeded", "", ClientContextOverflow},

		// DeepSeek：欠费走 402，且上下文超限没有码，只给文本
		{"DeepSeek 402 欠费", "deepseek", 402, "", "", UpstreamUnavailable},
		{"DeepSeek 文本兜底判超上下文", "deepseek", 400, "", "This model maximum context length is 65536 tokens", ClientContextOverflow},

		// 通用
		{"连不上", "openai", 0, "", "", UpstreamTimeout},
		{"5xx 不可用", "openai", 503, "", "", UpstreamUnavailable},
		{"参数错", "openai", 400, "invalid_request_error", "", GatewayError},
	}
	for _, tc := range cases {
		got := Classify(tc.provider, tc.status, tc.code, "", tc.detail, nil, false, true)
		if got.Class != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got.Class, tc.want)
		}
	}
}

// TestClassifyCancelNeverBillsProvider 守「客户端取消绝不能计成 provider 故障」。
// 这是今天 B 修的那个坑的同型：取消 → 误计 → 连环熔断。
func TestClassifyCancelNeverBillsProvider(t *testing.T) {
	f := Classify("openai", 0, "", "", "", context.Canceled, false, false)
	if f.Class != ClientCancelled {
		t.Fatalf("取消应判 client_cancelled，实得 %q", f.Class)
	}
	if f.Class.CountsTowardHealth() {
		t.Fatalf("取消绝不能计入 provider 故障率")
	}
	if f.Class.Retryable() {
		t.Fatalf("取消不应重试")
	}
	// 反过来：真 5xx 必须计入
	if !UpstreamUnavailable.CountsTowardHealth() {
		t.Fatalf("5xx 必须计入故障率")
	}
	// 超上下文是客户端的事，不计
	if ClientContextOverflow.CountsTowardHealth() {
		t.Fatalf("超上下文是客户端侧问题，不该计入 provider 故障率")
	}
}

// TestClassifyStreamTruncated 流已开但没正常收尾 ⇒ truncated（可重试，但要预扣对账）。
func TestClassifyStreamTruncated(t *testing.T) {
	f := Classify("openai", 200, "", "", "", nil, true, false)
	if f.Class != UpstreamTruncated {
		t.Fatalf("流断应判 upstream_truncated，实得 %q", f.Class)
	}
	if !f.Class.Retryable() {
		t.Fatalf("流断应可重试")
	}
}

// ── T3 判据：出站通道（假 provider 两态 + usage 双形态）──────────────────

// TestProviderShimBuildRequest 请求真的打到外部 URL，且带 Authorization（密钥来自 key_ref）。
func TestProviderShimBuildRequest(t *testing.T) {
	pc := config.ProviderConfig{ID: "fake", BaseURL: "https://api.example.com/v1/", Model: "m"}
	req, err := ProviderShimBuildRequest(pc, "sk-secret", []byte(`{"model":"m"}`))
	if err != nil {
		t.Fatalf("组装失败: %v", err)
	}
	if got := req.URL.String(); got != "https://api.example.com/v1/chat/completions" {
		t.Fatalf("URL 不对: %s", got)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer sk-secret" {
		t.Fatalf("Authorization 不对: %q", got)
	}
	// 负控：空密钥必须拒
	if _, err := ProviderShimBuildRequest(pc, "", nil); err == nil {
		t.Fatalf("空密钥必须拒")
	}
}

// TestProviderShimParseUsageTwoShapes 守 usage 的两种形态。
// 只认「choices 为空」的解析器在 DeepSeek 上永久拿不到 usage —— 本测试即其反例。
func TestProviderShimParseUsageTwoShapes(t *testing.T) {
	// 形态一：OpenAI / 百炼 —— 末尾独立 chunk，choices 为 []
	openai := []byte(`data: {"choices":[],"usage":{"prompt_tokens":11,"completion_tokens":22}}`)
	if u := ProviderShimParseUsage(openai); !u.Found || u.PromptTokens != 11 || u.CompletionTokens != 22 {
		t.Fatalf("独立 usage chunk 解析失败: %+v", u)
	}
	// 形态二：DeepSeek —— 没有独立 chunk，usage 挂在最后一个内容 chunk 上
	deepseek := []byte(`data: {"choices":[{"delta":{"content":"好"},"finish_reason":"stop"}],"usage":{"prompt_tokens":33,"completion_tokens":44}}`)
	if u := ProviderShimParseUsage(deepseek); !u.Found || u.PromptTokens != 33 || u.CompletionTokens != 44 {
		t.Fatalf("挂在内容 chunk 上的 usage 解析失败（这正是要守的回归）: %+v", u)
	}
	// 负控：[DONE] 与无 usage 的普通 chunk 都不算
	if u := ProviderShimParseUsage([]byte(`data: [DONE]`)); u.Found {
		t.Fatalf("[DONE] 不该产出 usage")
	}
	if u := ProviderShimParseUsage([]byte(`data: {"choices":[{"delta":{"content":"x"}}]}`)); u.Found {
		t.Fatalf("无 usage 的 chunk 不该产出 usage")
	}
}

// TestProviderShimCheckCaps 守一期两个硬上限（fail-closed）+ 零值=不限制。
func TestProviderShimCheckCaps(t *testing.T) {
	pc := config.ProviderConfig{ID: "p", MaxOutput: 100, DailyCalls: 5}

	// 单次上限：超了必拒，等于上限可过
	if err := ProviderShimCheckCaps(pc, 200, 0); err == nil {
		t.Fatalf("max_tokens 200 > 上限 100，必须拒")
	}
	if err := ProviderShimCheckCaps(pc, 100, 0); err != nil {
		t.Fatalf("等于上限应放行，实得 %v", err)
	}

	// 每日次数：达到上限必拒，差一个可过
	if err := ProviderShimCheckCaps(pc, 10, 5); err == nil {
		t.Fatalf("今日已 5 次 = 上限 5，必须拒")
	}
	if err := ProviderShimCheckCaps(pc, 10, 4); err != nil {
		t.Fatalf("今日 4 次 < 上限 5，应放行，实得 %v", err)
	}

	// 零值 = 不限制（配置面约定），一条都不能拦
	open := config.ProviderConfig{ID: "p"}
	if err := ProviderShimCheckCaps(open, 1<<20, 1<<20); err != nil {
		t.Fatalf("未配上限时不该拦，实得 %v", err)
	}
}

// TestProviderShimEstimateCost 两档线性计价；未配单价返回 0。
func TestProviderShimEstimateCost(t *testing.T) {
	pc := config.ProviderConfig{ID: "p", Pricing: &config.ProviderPricing{InPerMTok: 1, OutPerMTok: 2}}
	if got := ProviderShimEstimateCost(pc, 1_000_000, 1_000_000); got != 3 {
		t.Fatalf("1M in + 1M out = 3 元，实得 %v", got)
	}
	if got := ProviderShimEstimateCost(config.ProviderConfig{ID: "p"}, 1<<20, 1<<20); got != 0 {
		t.Fatalf("未配单价应为 0，实得 %v", got)
	}
}

// TestProviderShimShouldTrip 守「取消不计故障」这条硬线。
func TestProviderShimShouldTrip(t *testing.T) {
	// 取消：无论累计多少次都不熔断
	for _, n := range []int{0, 1, 7, 99} {
		if ProviderShimShouldTrip(ClientCancelled, n, 3) {
			t.Fatalf("client_cancelled 累计 %d 次也不该熔断", n)
		}
	}
	// 超上下文同理（客户端侧问题）
	if ProviderShimShouldTrip(ClientContextOverflow, 99, 3) {
		t.Fatalf("client_context_overflow 不该计入熔断")
	}
	// 真上游故障：到阈值就熔断
	if !ProviderShimShouldTrip(UpstreamUnavailable, 2, 3) {
		t.Fatalf("连续第 3 次 unavailable 应触发熔断")
	}
	if ProviderShimShouldTrip(UpstreamUnavailable, 1, 3) {
		t.Fatalf("才第 2 次不该熔断")
	}
	// 阈值未启用（<=0）：永不熔断
	if ProviderShimShouldTrip(UpstreamUnavailable, 99, 0) {
		t.Fatalf("阈值 0 表示不启用熔断")
	}
}

// TestProviderShimEgressAllowed 守「默认拒绝 + 按 slice」。
func TestProviderShimEgressAllowed(t *testing.T) {
	// 白名单空 ⇒ 全拒（默认拒绝）
	if err := ProviderShimEgressAllowed(nil, "net-provider-t6"); err == nil {
		t.Fatalf("白名单为空必须全拒")
	}
	// 无 slice ⇒ 拒（无法审计）
	if err := ProviderShimEgressAllowed([]string{"a"}, ""); err == nil {
		t.Fatalf("空 slice 必须拒")
	}
	// 不在名单 ⇒ 拒
	if err := ProviderShimEgressAllowed([]string{"a", "b"}, "c"); err == nil {
		t.Fatalf("不在白名单必须拒")
	}
	// 在名单 ⇒ 放行
	if err := ProviderShimEgressAllowed([]string{"a", "b"}, "b"); err != nil {
		t.Fatalf("白名单内应放行，实得 %v", err)
	}
}

// TestProviderShimAppendObs 一行一次调用 · 0600 · 可回读且字段齐。
func TestProviderShimAppendObs(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "provider_obs.jsonl")
	if err := ProviderShimAppendObs(p, ProviderShimObsRecord{Provider: "openai", Model: "m", PromptTokens: 11, CompletionTokens: 22, CostYuan: 0.5, LatencyMs: 120, Class: "upstream_throttled"}); err != nil {
		t.Fatalf("第一行写入失败: %v", err)
	}
	if err := ProviderShimAppendObs(p, ProviderShimObsRecord{Provider: "deepseek", Model: "n", PromptTokens: 1, CompletionTokens: 2}); err != nil {
		t.Fatalf("第二行写入失败: %v", err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 {
		t.Fatalf("两次调用应落两行，实得 %d", len(lines))
	}
	var first ProviderShimObsRecord
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if first.Provider != "openai" || first.PromptTokens != 11 || first.Class != "upstream_throttled" {
		t.Fatalf("字段回读不对: %+v", first)
	}
	if first.TS == "" {
		t.Fatalf("TS 必须自动填")
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("记账件权限应为 600，实得 %04o", fi.Mode().Perm())
	}
	if err := ProviderShimAppendObs("", ProviderShimObsRecord{}); err == nil {
		t.Fatalf("空路径必须拒")
	}
}

// TestProviderShimSelect 服务端路由：不钉走第一个 · 钉了按 ID 找 · 钉不到报错 · 空配置报错。
func TestProviderShimSelect(t *testing.T) {
	ps := []config.ProviderConfig{{ID: "a"}, {ID: "b"}}
	if p, err := ProviderShimSelect(ps, ""); err != nil || p.ID != "a" {
		t.Fatalf("不钉应取第一个，实得 %v %v", p.ID, err)
	}
	if p, err := ProviderShimSelect(ps, "b"); err != nil || p.ID != "b" {
		t.Fatalf("钉 b 应得 b，实得 %v %v", p.ID, err)
	}
	if _, err := ProviderShimSelect(ps, "zzz"); err == nil {
		t.Fatalf("钉不存在的 provider 必须报错（不静默回落）")
	}
	if _, err := ProviderShimSelect(nil, ""); err == nil {
		t.Fatalf("没有 provider 时必须报错")
	}
}

// TestProviderShimEstimateCostTiered 四档计价：命中打折、写入加价、缺失档按未命中回落。
func TestProviderShimEstimateCostTiered(t *testing.T) {
	pc := config.ProviderConfig{ID: "p", Pricing: &config.ProviderPricing{
		InPerMTok: 10, OutPerMTok: 20, CacheHitInPerMTok: 1, CacheWriteInPerMTok: 12.5,
	}}
	// 1M 输入全命中 + 1M 输出 ⇒ 1 + 20 = 21
	if got := ProviderShimEstimateCostTiered(pc, 1_000_000, 1_000_000, 0, 1_000_000); got != 21 {
		t.Fatalf("全命中应为 21，实得 %v", got)
	}
	// 未配命中价 ⇒ 按未命中价回落（保守：不低估）
	noHit := config.ProviderConfig{ID: "p", Pricing: &config.ProviderPricing{InPerMTok: 10, OutPerMTok: 20}}
	if got := ProviderShimEstimateCostTiered(noHit, 1_000_000, 1_000_000, 0, 0); got != 10 {
		t.Fatalf("未配命中价应按 10 算，实得 %v", got)
	}
	// 三档混算：miss 500k×10 + hit 300k×1 + write 200k×12.5 + out 100k×20 = 5+0.3+2.5+2 = 9.8
	if got := ProviderShimEstimateCostTiered(pc, 1_000_000, 300_000, 200_000, 100_000); got != 9.8 {
		t.Fatalf("混算应为 9.8，实得 %v", got)
	}
}

// TestProviderShimDoRecorded 无论成败都落一行；记账失败不影响调用结果。
func TestProviderShimDoRecorded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	obs := filepath.Join(dir, "provider_obs.jsonl")
	pc := config.ProviderConfig{ID: "fake", BaseURL: srv.URL, Model: "m"}
	if _, _, err := ProviderShimDoRecorded(context.Background(), srv.Client(), pc, "k", []byte(`{}`), obs, "slice-a"); err != nil {
		t.Fatalf("调用应成功: %v", err)
	}
	b, err := os.ReadFile(obs)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 1 {
		t.Fatalf("应落一行，实得 %d", len(lines))
	}
	var rec ProviderShimObsRecord
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Provider != "fake" || rec.Slice != "slice-a" {
		t.Fatalf("字段不对: %+v", rec)
	}
	// 失败也要落一行（归类非空）
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer bad.Close()
	pc2 := config.ProviderConfig{ID: "bad", BaseURL: bad.URL, Model: "m"}
	obs2 := filepath.Join(dir, "b.jsonl")
	if _, f, err := ProviderShimDoRecorded(context.Background(), bad.Client(), pc2, "k", []byte(`{}`), obs2, "s"); err == nil {
		t.Fatalf("503 应返回错误")
	} else if f.Class != UpstreamUnavailable {
		t.Fatalf("503 应判 unavailable，实得 %q", f.Class)
	}
	if bb, _ := os.ReadFile(obs2); len(bb) == 0 {
		t.Fatalf("失败也必须有记账行")
	}
}
