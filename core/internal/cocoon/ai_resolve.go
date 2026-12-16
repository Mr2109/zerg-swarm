// ai_resolve.go —— 「模型 id / 上游端点」的**唯一**解析口：
//
//	现读配置（参数 ＞ env）＞ 现读上游（`/v1/models`）＞ **明告**降级到内置缺省。
//
// 为什么要有这一件（P2 · 模型通道）：
//
//	模型名与端点此前是**静态表**：`DefaultCocoonAIModel`（spec.go:73）与
//	`DefaultAIUpstream`（broker_http.go:73）被各调用点直接读（`broker_http.go:161`、
//	`cmd/zerg/family_cocoon_broker.go:317`、`internal/api/chat_default_model.go:19`）。
//	静态表的病不在"有个缺省"，而在**读者无法分辨"这就是上游真在跑的模型"与"这是
//	某年某天写死的名字"** —— 换模型只改 env 的场景下，`/health`、`inspect`、审计
//	三处都会报一个不再存在的名字，且**一声不响**。
//
// 本件的三条判据（测试逐条打）：
//
//	① 有配置（参数/env）⇒ 用它，来源如实报（option / env:…），零降级明告。
//	② 没配置 ⇒ **现读**上游 `<upstream>/v1/models`：恰好一个模型 ⇒ 用它（来源 live:…）；
//	   多个模型 ⇒ **拒**（`ErrAIModelAmbiguous`，列出候选）：猜一个等于替运维拍板，
//	   而这个名字会进审计与配额账 ⇒ 猜错是**记错了账**，不是"稍微不准"。
//	③ 读不到（探测失败 / 空表 / 跳过探测）⇒ 回落内置缺省，**必发一条明告**（含原因）。
//	   静默回落是本件要消灭的那一格。
//
// ★ 内置常量仍留在原处（spec.go / broker_http.go），但**只许本件读**：读者若在
// 别处再读一次，就等于给自己留了一条"不探测也能拿到名字"的后门。静态守卫件
// `ai_resolve_test.go: TestAISourceIsSingleReader` 钉住这一点。
package cocoon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	// AISourceOption — 来源 = 调用方给的参数（契约 `[茧.ai].model` / 旗标 / 显式 opts）。
	AISourceOption = "option"
	// AISourceEnvModel — 来源 = env `ZERG_AI_MODEL`（与茧内注入同一口径，见 inject.go）。
	AISourceEnvModel = "env:" + EnvAIModel
	// AISourceEnvUpstream — 来源 = env `ZERG_AI_UPSTREAM`。
	AISourceEnvUpstream = "env:" + EnvAIUpstream
	// AISourceBuiltin — 来源 = 内置缺省（**只许在明告之后出现**）。
	AISourceBuiltin = "builtin"
	// AISourceLivePrefix — 来源 = 现读上游的模型表：`live:<upstream>/v1/models`。
	AISourceLivePrefix = "live:"

	// aiModelsPath — OpenAI 兼容面的模型表路径（网关 / llama-server 都有）。
	aiModelsPath = "/v1/models"
	// DefaultAIProbeTimeout — 现读模型表的超时（本机回环，3 s 足够；不设上限会让
	// 一个卡死的上游把 `broker start` / `cocoon open` 一起拖住）。
	DefaultAIProbeTimeout = 3 * time.Second
	// DefaultAIUpstream — 缺省真上游（本机模型服务）。★ P2 从 broker_http.go 迁到这里：
	// 静态表**只许一个读者**（本文件），别处一律经 `ResolveAI` / `BuiltinAIUpstream()`。
	DefaultAIUpstream = "http://127.0.0.1:9400"
	// aiWarnPrefix — 降级明告的统一前缀（人面/日志面同一句话，便于 grep）。
	aiWarnPrefix = "警告：AI 解析降级 —— "
)

var (
	// ErrAIModelAmbiguous — 上游报了多个模型且没有配置指定。**拒**，不猜。
	ErrAIModelAmbiguous = errors.New("cocoon: 上游报了多个模型且未配置指定（不猜：模型 id 会进审计与配额账）")
	// ErrAIModelUnresolved — 解析不出模型（形态非法等）。
	ErrAIModelUnresolved = errors.New("cocoon: 模型 id 解析不出来")
)

// BuiltinAIModel / BuiltinAIUpstream —— 内置缺省的两个值，**只给"降级明告"与自检用**。
//
// ★ 为什么要包一层：`DefaultCocoonAIModel` / `DefaultAIUpstream` 是静态表，本仓的纪律是
// "模型名与端点不许从静态表读"。包成函数后，**读者只有一个**（本文件），而调用方拿到的是
// "内置值 + 一条明告"这对东西 —— 想静默用内置值就得多写一行 `ResolveAI(SkipLive)`，
// 而那一行必然带明告。静态守卫件 `TestAISourceIsSingleReader` 把它钉在编译期之外。
func BuiltinAIModel() string { return DefaultCocoonAIModel }

// BuiltinAIUpstream — 见 `BuiltinAIModel`。
func BuiltinAIUpstream() string { return DefaultAIUpstream }

// AIResolveRequest — 解析的输入：**只有显式参数**，其余从 env / 上游现读。
type AIResolveRequest struct {
	// Model — 显式模型 id（空 = 未给）。
	Model string
	// Upstream — 显式上游 base（空 = 未给）。给与不给都过 `resolveAIUpstream` 形态校验。
	Upstream string
	// SkipLive — 不探上游（`--dry-run` / 单测用）。
	//
	// ★ 跳过探测**不是**静默档：它仍会产出一条降级明告（"本次不探上游"），
	// 否则调用方就能用 SkipLive 拿到"看起来没降级"的内置名。
	SkipLive bool
	// Timeout — 探测超时（0 ⇒ `DefaultAIProbeTimeout`）。
	Timeout time.Duration
	// HTTPClient — 探测用客户端（nil ⇒ 内置：Proxy=nil + 超时由 Timeout 管）。
	HTTPClient *http.Client
}

// AIResolved — 解析结果：**每个值都带来源**（这是本件存在的理由）。
type AIResolved struct {
	Model          string
	ModelSource    string
	Upstream       string
	UpstreamSource string
	// Advisories — 降级明告（逐条，人面可直接打印；已由 ResolveAI 按 warn 输出过一遍）。
	Advisories []string
}

// Degraded — 是否有任何一格走到了内置缺省（调用方据此在 --json 里报 degraded=true）。
func (r AIResolved) Degraded() bool {
	return r.ModelSource == AISourceBuiltin || r.UpstreamSource == AISourceBuiltin
}

// ResolveAI — 一次算全（上游端点 + 模型 id），逐格带来源，降级必明告。
//
// `warn` 非 nil ⇒ 每条降级明告写一行（**恰好一行一条**，便于判据件数行）；
// nil ⇒ 不写，但 `Advisories` 仍原样返回（调用方不许因此当作"没降级"）。
func ResolveAI(ctx context.Context, req AIResolveRequest, warn io.Writer) (AIResolved, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var out AIResolved

	// ── ① 上游端点 ────────────────────────────────────────────────────
	switch up := strings.TrimSpace(req.Upstream); {
	case up != "":
		out.Upstream, out.UpstreamSource = up, AISourceOption
	default:
		if env := strings.TrimSpace(os.Getenv(EnvAIUpstream)); env != "" {
			out.Upstream, out.UpstreamSource = env, AISourceEnvUpstream
		} else {
			out.Upstream, out.UpstreamSource = DefaultAIUpstream, AISourceBuiltin
			out.Advisories = append(out.Advisories, fmt.Sprintf(
				"上游端点未配置（无参数、无 %s）⇒ 回落内置 %s（静态缺省，仅供本机开箱可用）",
				EnvAIUpstream, DefaultAIUpstream))
		}
	}
	up, err := resolveAIUpstream(out.Upstream)
	if err != nil {
		return AIResolved{}, fmt.Errorf("%w（来源 %s）", err, out.UpstreamSource)
	}
	out.Upstream = up

	// ── ② 模型 id ─────────────────────────────────────────────────────
	model := strings.TrimSpace(req.Model)
	switch {
	case model != "":
		out.Model, out.ModelSource = model, AISourceOption
	case strings.TrimSpace(os.Getenv(EnvAIModel)) != "":
		out.Model, out.ModelSource = strings.TrimSpace(os.Getenv(EnvAIModel)), AISourceEnvModel
	case req.SkipLive:
		out.Model, out.ModelSource = DefaultCocoonAIModel, AISourceBuiltin
		out.Advisories = append(out.Advisories, fmt.Sprintf(
			"模型 id 未配置且本次跳过上游探测 ⇒ 回落内置 %s（要确定值请设 %s）",
			DefaultCocoonAIModel, EnvAIModel))
	default:
		ids, perr := ProbeAIModels(ctx, req.HTTPClient, out.Upstream, probeTimeout(req.Timeout))
		switch {
		case perr != nil:
			out.Model, out.ModelSource = DefaultCocoonAIModel, AISourceBuiltin
			out.Advisories = append(out.Advisories, fmt.Sprintf(
				"模型 id 未配置，上游 %s%s 读不到（%v）⇒ 回落内置 %s（要确定值请设 %s）",
				out.Upstream, aiModelsPath, perr, DefaultCocoonAIModel, EnvAIModel))
		case len(ids) == 0:
			out.Model, out.ModelSource = DefaultCocoonAIModel, AISourceBuiltin
			out.Advisories = append(out.Advisories, fmt.Sprintf(
				"模型 id 未配置，上游 %s%s 没报任何模型 ⇒ 回落内置 %s（要确定值请设 %s）",
				out.Upstream, aiModelsPath, DefaultCocoonAIModel, EnvAIModel))
		case len(ids) == 1:
			out.Model, out.ModelSource = ids[0], AISourceLivePrefix+out.Upstream+aiModelsPath
		default:
			sorted := append([]string{}, ids...)
			sort.Strings(sorted)
			out.Model, out.ModelSource = "", ""
			out.Advisories = append(out.Advisories, fmt.Sprintf(
				"模型 id 未配置，上游 %s%s 报了 %d 个模型（%s）⇒ 拒：请设 %s 指定其一",
				out.Upstream, aiModelsPath, len(sorted), strings.Join(sorted, ", "), EnvAIModel))
			out.emit(warn)
			return out, fmt.Errorf("%w: %s", ErrAIModelAmbiguous, strings.Join(sorted, ", "))
		}
	}
	if hasEnvBreak(out.Model) {
		return AIResolved{}, fmt.Errorf("%w: %q 含空白或控制字符", ErrAIModelUnresolved, out.Model)
	}
	out.emit(warn)
	return out, nil
}

// emit — 把降级明告写到 warn（nil ⇒ 只留在 Advisories 里）。
func (r AIResolved) emit(warn io.Writer) {
	if warn == nil {
		return
	}
	for _, a := range r.Advisories {
		fmt.Fprintf(warn, "%s%s\n", aiWarnPrefix, a)
	}
}

// AdvisoryLines — 人面/日志面要打的那几行（带统一前缀；调用方自己决定往哪写）。
func (r AIResolved) AdvisoryLines() []string {
	out := make([]string, 0, len(r.Advisories))
	for _, a := range r.Advisories {
		out = append(out, aiWarnPrefix+a)
	}
	return out
}

func probeTimeout(d time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return DefaultAIProbeTimeout
}

// ProbeAIModels — 现读 `<upstream>/v1/models`，返回模型 id 列表（按上游给出顺序，**不排序**：
// 排序会让"上游把哪个排前面"这条信息消失，而它正是人拍板时唯一的线索）。
//
// 任何形态问题（非 http、非 2xx、JSON 解不出、没有任何 id）都当**读不到**返回 error ——
// 由调用方降级并明告；本函数不替调用方编一个模型名。
func ProbeAIModels(ctx context.Context, client *http.Client, upstream string, timeout time.Duration) ([]string, error) {
	base := strings.TrimSuffix(strings.TrimSpace(upstream), "/")
	if base == "" {
		return nil, errors.New("cocoon: 探测模型表时上游为空")
	}
	u, err := resolveAIUpstream(base)
	if err != nil {
		return nil, err
	}
	to := probeTimeout(timeout)
	cctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	if client == nil {
		client = &http.Client{
			Timeout: to,
			Transport: &http.Transport{
				// ★ 同 broker 的口径：Proxy=nil（探测也不许把请求交给环境里的代理）。
				Proxy:       nil,
				DialContext: (&net.Dialer{Timeout: to}).DialContext,
			},
		}
	}
	req, rerr := http.NewRequestWithContext(cctx, http.MethodGet, u+aiModelsPath, nil)
	if rerr != nil {
		return nil, rerr
	}
	resp, derr := client.Do(req)
	if derr != nil {
		return nil, derr
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s 回了 %d", aiModelsPath, resp.StatusCode)
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		// 少数实现把模型表放在 `models: [{id}]`（llama-server 两种都给）—— 一并收下。
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if jerr := dec.Decode(&body); jerr != nil {
		return nil, fmt.Errorf("%s 不是可解的 JSON：%v", aiModelsPath, jerr)
	}
	seen := map[string]bool{}
	var ids []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	for _, d := range body.Data {
		add(d.ID)
	}
	for _, m := range body.Models {
		add(m.ID)
	}
	return ids, nil
}
