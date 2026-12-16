// chat_refine_model.go — 「回顾」的 ModelCall **生产实现**：OpenAI 兼容 HTTP 调一次。
//
// 分工（与三件已有件的关系，改本件前先读）：
//   - chat_refine_exec.go        ModelCall 类型 + SetRefineModelCall 注入点 + 解析/落盘；
//   - chat_refine_prompt.go      提示词（本件只把 prompt 原样发出去，✗ 改写）；
//   - 本件                        只负责「一次调用怎么发、错怎么报」，不碰解析与落盘。
//
// 形制照仓内既有实现（internal/compress/summarizer_http.go · internal/agent/agent.go）：
// `POST {base}/v1/chat/completions`、`Authorization: Bearer <t>` + `X-Auth-Token: <t>`
// （前者给 OpenAI 面、后者给网关面）、ctx 上再压一道 deadline（✗ 只靠 client.Timeout）。
//
// 四条硬口径：
//  1. **令牌只从文件读**（TokenFile）：✗ 进 argv、✗ 进日志（本件一行日志都不打）、
//     ✗ 进错误串。每次调用重读 ⇒ 换令牌不必重启进程（闸门换票是常有的事）。
//     读失败只报粗粒度原因：`*os.PathError` 自带完整路径，直接 %w 出去就等于把路径写进错误串。
//  2. **失败一律不拿 prompt 顶**：空 content / 坏 JSON / 非 2xx 都是 error，调用方记
//     skipped_reason=error —— 半懂不懂地拿输入当输出，会把提示词写进长期记忆。
//  3. **错误串里的上游响应体截到 ≤200 字且先脱敏**：上游 5xx 常把请求体（含 prompt、含令牌）
//     原样回显，不截不抹就是一次凭据外泄。
//  4. **并发可复用**：返回值里没有任何可变字段（令牌是每次调用的局部量），
//     回顾是后台单飞的、但注入后可能被别的流程复用。
package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	// DefaultRefineModelTimeout — 单次回顾调用的默认超时。
	// 180s 的依据：回顾是一次「读全文 → 结构化重写」，比一轮对话短得多；而 16384 token
	// @ ~17t/s 的口径（chat_infer.go）在 180s 里能出 ~3000 token，够一份回顾产出。
	DefaultRefineModelTimeout = 180 * time.Second

	// refineModelDefaultMaxTokens — 未指定时的单次输出预算。回顾产出是若干条事实 + 至多一篇技能，
	// 8192 已是这些内容的好几倍；再大只会让「思考型模型把预算吃在思考上」更晚暴露。
	refineModelDefaultMaxTokens = 8192

	// refineModelErrSnippetRunes — 错误串里最多带多少字的上游响应体（先脱敏后截断）。
	refineModelErrSnippetRunes = 200

	// refineModelMaxRespBytes — 响应体读入上限，防上游吐巨物把内存打穿（超出即视为坏响应）。
	refineModelMaxRespBytes = 8 << 20

	// refineModelChatPath — 仓内统一的对话口径（chat_infer.go / agent.go / gateway 同一条面）。
	refineModelChatPath = "/v1/chat/completions"

	// refineModelTemperature — 回顾是「复述 + 结构化」，不是创作：低温度让
	// `USER:/MEMORY:/SKILL:` 三个前缀的输出形态稳定，解析面才不必赌。
	refineModelTemperature = 0.2
)

// ModelCallOptions — NewHTTPModelCall 的全部输入（纯值，装配方给；本件不读 env）。
type ModelCallOptions struct {
	// BaseURL 端点基址或完整 URL：`http://127.0.0.1:8100` ⇒ 自动补 `/v1/chat/completions`；
	// 以 `/v1` 结尾 ⇒ 补 `/chat/completions`；已带完整路径 ⇒ 原样使用。
	// query / fragment 会被丢掉（凭据放 query 会被上游日志、代理、错误串各抄一份）。
	BaseURL string
	// Model 必填：空 ⇒ 每次调用都报错（不猜默认模型——猜错了烧的是真钱且错得无声）。
	Model string
	// TokenFile 令牌文件路径（必填）。内容按原样 trim 后使用；容忍 `Bearer ` 前缀与行尾换行。
	// ★ 本路径**只会**出现在本注释里：不进错误串、不进日志。
	TokenFile string
	// MaxTokens 单次输出预算；≤0 ⇒ refineModelDefaultMaxTokens。
	MaxTokens int
	// Timeout 单次调用超时；≤0 ⇒ DefaultRefineModelTimeout(180s)。
	Timeout time.Duration
	// HTTPClient 可注入（测试用 httptest 的 client）；nil ⇒ 新建带 Timeout 的默认 client。
	// 注入了也仍受 Timeout 约束（ctx 上另有一道 deadline）。
	HTTPClient *http.Client
}

// 请求 / 响应 wire — 与 summarizerRequest、chat.CompactRequest、gateway 的
// /v1/chat/completions 同形（多一个字段就多一个不兼容面，故只带这几个）。
type refineModelMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type refineModelRequest struct {
	Model       string               `json:"model"`
	Messages    []refineModelMessage `json:"messages"`
	MaxTokens   int                  `json:"max_tokens"`
	Temperature float64              `json:"temperature"`
	Stream      bool                 `json:"stream"`
}

type refineModelResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// refineHTTPCall — ModelCall 的实现体（构造后字段只读 ⇒ 并发安全）。
type refineHTTPCall struct {
	endpoint  string // 已归一化的完整 URL（只用于建请求）
	model     string
	tokenFile string
	maxTokens int
	timeout   time.Duration
	client    *http.Client
	initErr   error // 装配期就定死的配置错：调用时原样回给调用方
}

// NewHTTPModelCall — 造一个喂给 NewRefineRunner / SetRefineModelCall 的 ModelCall。
//
// 配置错（缺 model / 缺令牌文件 / 端点不合法的 http(s)）不 panic、不在这里返回 error
// （签名是 ModelCall ⇒ 只能晚一步报），而是记进 initErr，第一次调用时原样返回。
func NewHTTPModelCall(opts ModelCallOptions) ModelCall {
	c := &refineHTTPCall{
		model:     strings.TrimSpace(opts.Model),
		tokenFile: strings.TrimSpace(opts.TokenFile),
		maxTokens: opts.MaxTokens,
		timeout:   opts.Timeout,
		client:    opts.HTTPClient,
	}
	if c.maxTokens <= 0 {
		c.maxTokens = refineModelDefaultMaxTokens
	}
	if c.timeout <= 0 {
		c.timeout = DefaultRefineModelTimeout
	}
	if c.client == nil {
		c.client = &http.Client{Timeout: c.timeout}
	}
	ep, err := normalizeRefineModelEndpoint(opts.BaseURL)
	switch {
	case err != nil:
		c.initErr = err
	case c.model == "":
		c.initErr = errors.New("chat: 回顾模型调用缺少 model")
	case c.tokenFile == "":
		c.initErr = errors.New("chat: 回顾模型调用缺少令牌文件（TokenFile 为空）")
	}
	c.endpoint = ep
	return c.call
}

// call — 一次完整调用：读令牌 → 建请求 → 发 → 校验 → 取 content。
func (c *refineHTTPCall) call(ctx context.Context, prompt string) (string, error) {
	if c.initErr != nil {
		return "", c.initErr
	}
	if ctx == nil {
		ctx = context.Background()
	}

	token, err := readRefineModelToken(c.tokenFile)
	if err != nil {
		return "", err // 已是「无路径、无内容」的粗粒度文案
	}

	payload, err := json.Marshal(refineModelRequest{
		Model:       c.model,
		Messages:    []refineModelMessage{{Role: "user", Content: prompt}},
		MaxTokens:   c.maxTokens,
		Temperature: refineModelTemperature,
		Stream:      false, // 回顾要的是整段产出，流式只会多一层聚合
	})
	if err != nil {
		return "", fmt.Errorf("chat: 回顾模型调用请求编码失败：%v", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		// *url.Error 会把完整 URL 写进文案 ⇒ 过脱敏再造串（URL 里可能带凭据）。
		return "", fmt.Errorf("chat: 回顾模型调用请求构造失败：%s", redactRefineModelToken(err.Error(), token))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token) // OpenAI 面
	req.Header.Set("X-Auth-Token", token)            // 网关面（chat_infer.go 同形）

	resp, err := c.client.Do(req)
	if err != nil {
		// ★ 不 wrap 原始 err：*url.Error 自带「Post "http://…"」全文（可能含 query 凭据）。
		//   只保留脱敏文本 + ctx 的哨兵错误（errors.Is(err, context.DeadlineExceeded) 仍可用）。
		var ne net.Error
		if reqCtx.Err() == context.DeadlineExceeded || (errors.As(err, &ne) && ne.Timeout()) {
			return "", fmt.Errorf("chat: 回顾模型调用超时（>%s）：%w", c.timeout, context.DeadlineExceeded)
		}
		if cerr := reqCtx.Err(); cerr != nil {
			return "", fmt.Errorf("chat: 回顾模型调用取消：%w", cerr)
		}
		return "", fmt.Errorf("chat: 回顾模型调用失败：%s", redactRefineModelToken(err.Error(), token))
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, refineModelMaxRespBytes))
	if readErr != nil {
		return "", fmt.Errorf("chat: 回顾模型调用响应读取失败：%s", redactRefineModelToken(readErr.Error(), token))
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// 上游 5xx 常把请求体（= prompt / 令牌）回显进错误体 ⇒ 先脱敏、再截到 ≤200 字。
		snippet := redactRefineModelToken(refineModelSnippet(string(body)), token)
		if snippet == "" {
			return "", fmt.Errorf("chat: 回顾模型端点返回 HTTP %d", resp.StatusCode)
		}
		return "", fmt.Errorf("chat: 回顾模型端点返回 HTTP %d：%s", resp.StatusCode, snippet)
	}

	var out refineModelResponse
	if err := json.Unmarshal(body, &out); err != nil {
		// ✗ dump 响应体：坏 JSON 常常是上游把请求原样吐回（含 prompt 与令牌）。
		return "", fmt.Errorf("chat: 回顾模型响应不是合法 JSON（%d 字节）", len(body))
	}
	if out.Error != nil && strings.TrimSpace(out.Error.Message) != "" {
		return "", fmt.Errorf("chat: 回顾模型端点报错：%s",
			redactRefineModelToken(refineModelSnippet(strings.TrimSpace(out.Error.Message)), token))
	}
	if len(out.Choices) == 0 {
		return "", errors.New("chat: 回顾模型响应没有 choices")
	}

	text := strings.TrimSpace(out.Choices[0].Message.Content)
	if text == "" {
		// 口径 ②：空内容按失败处理，绝不拿 prompt 顶上（否则提示词会被解析成事实写进记忆）。
		reason := strings.TrimSpace(out.Choices[0].FinishReason)
		if reason == "" {
			reason = "未给"
		}
		return "", fmt.Errorf("chat: 回顾模型返回空内容（finish_reason=%s，不以上下文兜底）", reason)
	}
	return text, nil
}

// readRefineModelToken — 从文件读令牌。返回的 error **不含路径、不含内容**。
//
// 为什么不用 os.ReadFile 的原始 error：`*os.PathError` 的文案是
// `open /Users/…/token: permission denied` —— 路径与权限细节一起进了错误串，
// 而错误串会进 chat.db / 日志 / 汇报。
func readRefineModelToken(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return "", errors.New("chat: 回顾模型调用读不到令牌文件（文件不存在）")
		case errors.Is(err, os.ErrPermission):
			return "", errors.New("chat: 回顾模型调用读不到令牌文件（权限不足）")
		default:
			return "", fmt.Errorf("chat: 回顾模型调用读不到令牌文件（%s）", refineModelErrKind(err))
		}
	}
	t := strings.TrimSpace(string(b))
	// 容忍手抄的 `Bearer xxx` 与行尾换行：令牌文件是给人写给人改的，
	// 前缀重复一次就会得到 `Authorization: Bearer Bearer xxx`（401，且错得莫名其妙）。
	if len(t) >= 7 && strings.EqualFold(t[:7], "bearer ") {
		t = strings.TrimSpace(t[7:])
	}
	if t == "" {
		return "", errors.New("chat: 回顾模型调用的令牌文件是空的")
	}
	return t, nil
}

// refineModelErrKind — 把错误折成一个**不带路径**的粗类名（syscall 名或错误类型）。
func refineModelErrKind(err error) string {
	var se *os.SyscallError
	if errors.As(err, &se) && se.Syscall != "" {
		return se.Syscall
	}
	return "读取失败"
}

// redactRefineModelToken — 抹掉令牌与 `Bearer <t>` 形态。错误串 / 响应片段出厂前必过这一道。
// 令牌是每次调用的局部量（✗ 存进 struct），所以这里显式收参 ⇒ 复用本调用体也不会串票。
func redactRefineModelToken(s, token string) string {
	if token == "" || s == "" {
		return s
	}
	s = strings.ReplaceAll(s, "Bearer "+token, "Bearer ***")
	return strings.ReplaceAll(s, token, "***")
}

// refineModelSnippet — 上游响应体的错误化：按 rune 硬截到 ≤ refineModelErrSnippetRunes
// （含省略号在内），并折成一行（换行会把日志/表格打散）。
//
// ✗ 用 truncateRunes：那个函数会在超限时追加「（已截断 N 字符）」，总长度反而超出上限。
func refineModelSnippet(s string) string {
	s = strings.TrimSpace(refineModelOneLine(s))
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= refineModelErrSnippetRunes {
		return s
	}
	return string(r[:refineModelErrSnippetRunes-1]) + "…"
}

// refineModelOneLine — 折掉换行/制表（错误串与日志都要单行）。
func refineModelOneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// normalizeRefineModelEndpoint — 归一化端点：基址补 /v1/chat/completions，已带路径则原样。
// 错误文案里**不带**原始 URL（URL 里可能带凭据）。
func normalizeRefineModelEndpoint(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("chat: 回顾模型调用缺少 BaseURL")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("chat: 回顾模型调用的 BaseURL 不是合法地址")
	}
	// 先判协议再判 host：`file:///tmp/x` 这类 URL 的 host 本来就是空的，
	// 先判 host 会把它报成「不是合法地址」，掩盖真正的错因（协议不对）。
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("chat: 回顾模型调用的 BaseURL 只支持 http/https")
	}
	if u.Host == "" {
		return "", errors.New("chat: 回顾模型调用的 BaseURL 缺少主机名")
	}
	// 凭据放 query ⇒ 被上游日志/代理/错误串各抄一份，故丢掉；fragment/RawPath 一并清掉。
	u.RawQuery, u.Fragment, u.RawPath = "", "", ""
	p := u.Path
	switch {
	case strings.HasSuffix(p, refineModelChatPath), strings.HasSuffix(p, "/chat/completions"):
		// 调用方已给完整路径：原样用（信任装配方，不二次拼）
	case p == "" || p == "/":
		u.Path = refineModelChatPath
	case strings.HasSuffix(p, "/v1"):
		u.Path = strings.TrimSuffix(p, "/v1") + refineModelChatPath
	default:
		u.Path = strings.TrimSuffix(p, "/") + refineModelChatPath
	}
	return u.String(), nil
}
