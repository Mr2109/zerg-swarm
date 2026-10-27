// ai_client.go —— 茧内 `zerg ai chat` 的**传输层**：一次一条连接、socket 优先、令牌只出占位符。
//
// 为什么单独一件：茧内客户端要能在**两种传输**上跑同一套语义 ——
//
//	① unix socket（`ZERG_AI_SOCKET`，`net=none` 档唯一能用的那条，见 broker_ai_unix.go）；
//	② 回环 TCP（`ZERG_AI_BASE`，`net=host` 档 / 本机调试）。
//
// 这一层只做四件事，每件都有判据：
//
//	① **选定传输**：socket 有值 ⇒ 用它，绝不因为"TCP 也通"而换过去（否则断网档的
//	   可用性就是运气）；socket 空 ⇒ 用 base，并在没有 base 时**明确报错**（✗ 编一个地址）。
//	② **令牌只从占位符件读**：`ZERG_AI_TOKEN_FILE` 的内容恒为 `zerg-broker`
//	   （`AITokenPlaceholder`）；本层不做"读不到就免认证"的兜底 —— 那等于给茧内一条免票通道。
//	③ **一次一条连接**（Q-B）：`MaxIdleConns=1`；批量档靠同一进程内**复用**这一条连接
//	   来省握手（`Stats()` 报 dialed / reused，批量档的收益因此是可数的，不是感觉）。
//	④ **不改写请求体**：除 `model` / `messages` / `stream:false` 外不加字段（v3 §六：
//	   改写请求体会让前缀缓存命中率归零）。
package cocoon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	// aiChatPathClient — 与 broker 面同一条路径（`aiChatPath`；此处再写一次是为了让
	// 客户端不依赖服务端常量被导出，值由判据件断言相等）。
	aiChatPathClient = "/v1/chat/completions"
	// aiHealthPathClient — `/health`（模型/上游的现读来源）。
	aiHealthPathClient = "/health"
	// aiChatTimeout — 单次对话的上限（推理可能慢；但必须有上限）。
	aiChatTimeout = 120 * time.Second
	// aiClientMaxBody — 客户端读响应的上限（与 broker 的 8 MiB 同量级）。
	aiClientMaxBody = 8 << 20
	// aiUnixURLHost — unix 传输下 URL 里的假 host（真拨号地址由 DialContext 决定）。
	aiUnixURLHost = "unix"
)

var (
	// ErrAIClientNoEndpoint — 既没有 socket 也没有 base：明确报错（✗ 编一个回环地址）。
	ErrAIClientNoEndpoint = errors.New("cocoon: AI 面没有可用端点（ZERG_AI_SOCKET / ZERG_AI_BASE 都没给）")
	// ErrAIClientNoToken — 没有令牌面（既没有占位符件路径、也没有显式令牌）。
	ErrAIClientNoToken = errors.New("cocoon: AI 面没有令牌面（ZERG_AI_TOKEN_FILE 未给；茧内必须走占位符件）")
	// ErrAIClientUpstream — 上游/网关回了非 2xx。
	ErrAIClientUpstream = errors.New("cocoon: AI 面回了非 2xx")
)

// ChatMessage — OpenAI 兼容面的一条消息（只带 role/content：v1 不碰 tool_calls）。
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest — 一次对话的输入。
type ChatRequest struct {
	Model     string        `json:"model"`
	Messages  []ChatMessage `json:"messages"`
	MaxTokens int           `json:"max_tokens,omitempty"`
	// Stream 固定 false（v1）：流式在 CLI 面另开一档，见 README「未做」。
	Stream bool `json:"stream"`
}

// Timing — 一次请求的**逐跳**耗时（毫秒）。前三个由本端量，后三个由 broker 报（0004 起）。
//
// ★ 为什么要逐跳而不是只报总时长：v3 §3.1 的结论是"跳数不是主瓶颈（2.2%）"，
// 但那是有数的结论 —— 没有逐跳读数就只能靠转述。据此才好在 920 ms 的握手成本与
// 11.4 s 的解码之间判断"批量档值不值"。
type Timing struct {
	// DialMs — 建连（unix connect / TCP connect）。
	DialMs float64 `json:"dial_ms"`
	// FirstByteMs — 从发出请求到收到响应头（含上游首字节）。
	FirstByteMs float64 `json:"first_byte_ms"`
	// TotalMs — 到响应体读完。
	TotalMs float64 `json:"total_ms"`
	// BrokerUpstreamMs — broker 拨上游到收到上游响应头（broker 侧量，经响应头回传）。
	BrokerUpstreamMs float64 `json:"broker_upstream_ms,omitempty"`
	// BrokerReadMs — broker 读上游响应体的耗时。
	BrokerReadMs float64 `json:"broker_read_ms,omitempty"`
	// BrokerTotalMs — broker 处理这一条的总耗时。
	BrokerTotalMs float64 `json:"broker_total_ms,omitempty"`
}

// ChatResult — 一次对话的结果。
type ChatResult struct {
	Content string `json:"content"`
	Model   string `json:"model"`
	Timing  Timing `json:"timing"`
	Status  int    `json:"status"`
	Reused  bool   `json:"reused_conn"`
	Err     error  `json:"-"`
}

// AIClientStats — 连接面的读数（批量档"省了几次握手"必须可数）。
type AIClientStats struct {
	Requests int
	Dialed   int
	Reused   int
}

// AIClient — 茧内 AI 面的客户端。
type AIClient struct {
	// Socket — unix socket 路径（茧内路径）。非空 ⇒ **首选**，且不回退 TCP。
	Socket string
	// Base — 回环 TCP base（`http://127.0.0.1:8092`）。Socket 为空时才用。
	Base string
	// Token — 占位符（茧内恒为 `AITokenPlaceholder`；宿主侧可能是真令牌，本层不区分）。
	Token string
	// Model — 请求里带的模型 id（空 ⇒ 由 ChatModel 现读 /health 或配置解析）。
	Model string
	// ModelSource — 这个模型 id 是谁给的（option / env:… / live:… / builtin）。
	ModelSource string
	// HTTP — 注入的客户端（测试用；nil ⇒ 按 Socket/Base 自建）。
	HTTP *http.Client

	once  sync.Once
	doer  *http.Client
	build error

	mu   sync.Mutex
	stat AIClientStats

	// now — 时钟（测试注入；nil ⇒ time.Now）。
	now func() time.Time
}

// NewAIClientFromEnv — 从茧内 env 组装（`ZERG_AI_SOCKET` ＞ `ZERG_AI_BASE`）。
//
// 令牌：`ZERG_AI_TOKEN_FILE` 指向只读占位符件，本函数**读它一次**并 trim；
// 读不到 / 为空 ⇒ `ErrAIClientNoToken`（✗ 不兜底成"免认证"）。
func NewAIClientFromEnv() (*AIClient, error) {
	c := &AIClient{
		Socket: strings.TrimSpace(os.Getenv(EnvAISocket)),
		Base:   strings.TrimSuffix(strings.TrimSpace(os.Getenv(EnvAIBase)), "/"),
		Model:  strings.TrimSpace(os.Getenv(EnvAIModel)),
	}
	if c.Model != "" {
		c.ModelSource = AISourceEnvModel
	}
	tok, err := readAITokenFromEnv()
	if err != nil {
		return nil, err
	}
	c.Token = tok
	if c.Socket == "" && c.Base == "" {
		return nil, ErrAIClientNoEndpoint
	}
	return c, nil
}

// readAITokenFromEnv — 令牌面的唯一读点（占位符件 ＞ 显式 env）。
//
// ★ 为什么允许 `ZERG_AI_UPSTREAM_TOKEN` 这一档：宿主侧（本机调试 / 自检）常常没有茧目录，
//
//	 于是没有占位符件；此时用真令牌是**宿主**的行为，不是茧内的行为。茧内根本看不到这个 env
//	（`BuildAIEnv` 只注入 Base/Model/TokenFile/Socket 四项）。
func readAITokenFromEnv() (string, error) {
	if p := strings.TrimSpace(os.Getenv(EnvAITokenFile)); p != "" {
		raw, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("cocoon: 读令牌占位符件 %s 失败: %w", p, err)
		}
		v := strings.TrimSpace(string(raw))
		if v == "" {
			return "", fmt.Errorf("%w: %s 是空件", ErrAIClientNoToken, p)
		}
		return v, nil
	}
	if v := strings.TrimSpace(os.Getenv("ZERG_AI_UPSTREAM_TOKEN")); v != "" {
		return v, nil
	}
	return "", ErrAIClientNoToken
}

// Endpoint — 这一轮实际用的传输（人面/机器面都要报：`unix:<path>` 或 `tcp:<base>`）。
func (c *AIClient) Endpoint() string {
	if c == nil {
		return ""
	}
	if c.Socket != "" {
		return "unix:" + c.Socket
	}
	return "tcp:" + c.Base
}

// EndpointKind — `unix` / `tcp`（闭集两值，给机器面）。
func (c *AIClient) EndpointKind() string {
	if c != nil && c.Socket != "" {
		return "unix"
	}
	return "tcp"
}

// Stats — 连接面读数（线程安全）。
func (c *AIClient) Stats() AIClientStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stat
}

func (c *AIClient) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// client — 自建客户端（一次；`Socket` 非空 ⇒ 所有拨号都指向那个 socket）。
func (c *AIClient) client() (*http.Client, error) {
	c.once.Do(func() {
		if c.HTTP != nil {
			c.doer = c.HTTP
			return
		}
		tr := &http.Transport{
			// ★ Proxy=nil：茧内的请求不许交给环境里的代理（那会把占位符送到第三方）。
			Proxy: nil,
			// ★ 一次一条连接（Q-B）：池深 1，且 keep-alive 复用 —— 批量档的"省握手"就是这一条。
			MaxIdleConns:        1,
			MaxIdleConnsPerHost: 1,
			IdleConnTimeout:     90 * time.Second,
			DisableCompression:  true,
		}
		if c.Socket != "" {
			sock := c.Socket
			tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			}
		}
		c.doer = &http.Client{Transport: tr, Timeout: aiChatTimeout}
	})
	if c.build != nil {
		return nil, c.build
	}
	if c.doer == nil {
		c.build = ErrAIClientNoEndpoint
		return nil, c.build
	}
	return c.doer, nil
}

// urlFor — 请求 URL（unix 传输下 host 是假名，真地址由 DialContext 决定）。
func (c *AIClient) urlFor(path string) (string, error) {
	if c.Socket != "" {
		return "http://" + aiUnixURLHost + path, nil
	}
	if c.Base == "" {
		return "", ErrAIClientNoEndpoint
	}
	return c.Base + path, nil
}

// Health — 现读 broker 的 `/health`（模型 id 与上游的**服务端真值**）。
//
// ★ 用途：茧内 shell 没有 `ZERG_AI_MODEL` 时，"该用哪个模型"最可靠的来源是正在服务的那一面
// 自己（`/health` 由 broker 按 `ResolveAI` 解析，来源随 `model_source` 一起回）。
func (c *AIClient) Health(ctx context.Context) (AIHealth, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var h AIHealth
	url, err := c.urlFor(aiHealthPathClient)
	if err != nil {
		return h, err
	}
	cl, err := c.client()
	if err != nil {
		return h, err
	}
	req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if rerr != nil {
		return h, rerr
	}
	resp, derr := cl.Do(req)
	if derr != nil {
		return h, derr
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return h, fmt.Errorf("%w: /health 回了 %d", ErrAIClientUpstream, resp.StatusCode)
	}
	if jerr := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&h); jerr != nil {
		return h, fmt.Errorf("%w: /health 不是可解 JSON：%v", ErrAIClientUpstream, jerr)
	}
	return h, nil
}

// AIHealth — `/health` 的读数（与 broker_http.go 的响应字段同名同义）。
type AIHealth struct {
	OK          bool     `json:"ok"`
	Backend     string   `json:"backend"`
	Model       string   `json:"model"`
	ModelSource string   `json:"model_source"`
	Upstream    string   `json:"upstream"`
	TokenMode   string   `json:"token_mode"`
	Advisories  []string `json:"advisories,omitempty"`
}

// Chat — 发一条对话。返回值里带逐跳耗时与"这条连接是不是复用的"。
//
// 错误分类（判据件按这三档打）：
//
//	建连/传输失败 ⇒ 原样包一层（人面能看到 dial 错的是哪个 socket）；
//	非 2xx       ⇒ `ErrAIClientUpstream` + 状态码（✗ 把 502 当成功）；
//	2xx 但无内容 ⇒ 返回空 content 且不报错（上游可能只回了 reasoning，调用方自己判）。
func (c *AIClient) Chat(ctx context.Context, req ChatRequest) (ChatResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var out ChatResult
	url, err := c.urlFor(aiChatPathClient)
	if err != nil {
		return out, err
	}
	if strings.TrimSpace(c.Token) == "" {
		return out, ErrAIClientNoToken
	}
	if req.Model == "" {
		req.Model = c.Model
	}
	body, merr := json.Marshal(req)
	if merr != nil {
		return out, merr
	}
	cl, cerr := c.client()
	if cerr != nil {
		return out, cerr
	}
	httpReq, rerr := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if rerr != nil {
		return out, rerr
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.Token)
	httpReq.Header.Set("X-Zerg-Inst", "ai-chat-cli")

	// ── 逐跳计时（本端）──────────────────────────────────────────────
	var (
		dialStart, dialDone time.Time
		firstByte           time.Time
		reused              bool
	)
	start := c.clock()
	trace := &httptrace.ClientTrace{
		ConnectStart: func(_, _ string) { dialStart = time.Now() },
		ConnectDone: func(_, _ string, _ error) {
			if !dialStart.IsZero() {
				dialDone = time.Now()
			}
		},
		GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused },
		GotFirstResponseByte: func() {
			if firstByte.IsZero() {
				firstByte = time.Now()
			}
		},
	}
	httpReq = httpReq.WithContext(httptrace.WithClientTrace(httpReq.Context(), trace))

	resp, derr := cl.Do(httpReq)
	if derr != nil {
		return out, fmt.Errorf("cocoon: AI 请求失败（%s）：%w", c.Endpoint(), derr)
	}
	defer resp.Body.Close()
	raw, berr := io.ReadAll(io.LimitReader(resp.Body, aiClientMaxBody+1))
	if berr != nil {
		return out, fmt.Errorf("cocoon: 读 AI 响应失败（%s）：%w", c.Endpoint(), berr)
	}
	end := c.clock()

	out.Status = resp.StatusCode
	out.Reused = reused
	out.Timing = Timing{
		DialMs:      msBetween(dialStart, dialDone),
		FirstByteMs: msBetween(start, firstByte),
		TotalMs:     msBetween(start, end),
		// broker 侧的三个数（0004 起由 broker 回填响应头；缺 ⇒ 0，人面报「—」）。
		BrokerUpstreamMs: headerMs(resp.Header.Get("X-Zerg-Hop-Upstream-Ms")),
		BrokerReadMs:     headerMs(resp.Header.Get("X-Zerg-Hop-Read-Ms")),
		BrokerTotalMs:    headerMs(resp.Header.Get("X-Zerg-Hop-Total-Ms")),
	}

	c.mu.Lock()
	c.stat.Requests++
	if reused {
		c.stat.Reused++
	} else {
		c.stat.Dialed++
	}
	c.mu.Unlock()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// 错误体只取一行（broker 的错体是 `{ok:false,code}`），✗ 不回显整个 body。
		line := strings.TrimSpace(string(raw))
		if len(line) > 300 {
			line = line[:300] + "…"
		}
		return out, fmt.Errorf("%w: %d %s", ErrAIClientUpstream, resp.StatusCode, line)
	}

	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				Reasoning string `json:"reasoning"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if jerr := json.Unmarshal(raw, &parsed); jerr != nil {
		return out, fmt.Errorf("%w: 响应不是可解 JSON：%v", ErrAIClientUpstream, jerr)
	}
	out.Model = parsed.Model
	if out.Model == "" {
		out.Model = req.Model
	}
	if len(parsed.Choices) > 0 {
		out.Content = parsed.Choices[0].Message.Content
	}
	return out, nil
}

func msBetween(a, b time.Time) float64 {
	if a.IsZero() || b.IsZero() || b.Before(a) {
		return 0
	}
	return float64(b.Sub(a).Microseconds()) / 1000.0
}

// headerMs — 响应头里的毫秒数（缺/坏 ⇒ 0："没报"与"0 ms"不许混为一谈，
// 人面按 0 显示为「—」）。
func headerMs(v string) float64 {
	s := strings.TrimSpace(v)
	if s == "" {
		return 0
	}
	var f float64
	if _, err := fmt.Sscanf(s, "%f", &f); err != nil || f < 0 {
		return 0
	}
	return f
}
