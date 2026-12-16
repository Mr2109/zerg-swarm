// fakebackend.go — 可编程假引擎（OpenAI 兼容 /v1/chat/completions）。
//
// 为什么有它：一批用例各自手搓 `httptest` 假上游（固定回一条 JSON、或回一条 SSE），
// 形态覆盖不全（没有坏 JSON / 中途断开 / 429），也查不到「到底发了什么」。
// 本件把应答收成一张**脚本**：
//
//	序列里每格 = 一次应答（状态码 / 非流式体 / SSE 帧 / 延迟 / 中途断开）；
//	请求按到达顺序取下一格（用完重复最后一格）；
//	跑完用 Requests() / LastRequest() 查收到的请求体（原样字节 + 解析后的 JSON）。
//
// 五种必测形态（`internal/chat/fakebackend_forms_test.go` 各一条）：
//
//	① 正常 200（JSON 与 SSE 两条口）② 空 content ③ 坏 JSON ④ SSE 中途断开 ⑤ 429 限流
//
// 纪律：这是**测试支持件**，生产代码不得 import。假后端只能证明「客户端如何应对某种应答」，
// 不能证明「真引擎真这么回」—— 真引擎那一段仍归 ZERG_LIVE=1 的活体用例，且必须 Skip 带理由。
package testutil

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeBackendPath — 假引擎认的端点（与生产 ChatInfer 的可执行路径逐字一致）。
const fakeBackendPath = "/v1/chat/completions"

// abortDeclaredBytes — 中途断开时**声明**却**写不出**的字节数。
// 客户端按 Content-Length 读，读到这里必然得到 `unexpected EOF`（= 真截断，不是「流正常结束」）。
const abortDeclaredBytes = 1 << 20

// Reply — 响应序列里的一格（一次应答）。
//
// 只给 Body ⇒ 非流式（application/json）；给 SSE ⇒ 流式（text/event-stream）。
// Abort ⇒ 写完已给的字节后强行断开（Content-Length 声明大于实写）。
type Reply struct {
	Status int               // HTTP 状态码；0 ⇒ 200
	Body   string            // 非流式响应体（原样写出：坏 JSON 就直接给坏串）
	SSE    []string          // 流式帧（每条按 `data: <帧>\n\n` 写出；"[DONE]" 也要显式给）
	Delay  time.Duration     // 写出前的延迟（模拟慢轮）
	Abort  bool              // 写完后中途断开
	Header map[string]string // 额外响应头（如 429 的 Retry-After）
}

// Request — 假后端收到的一次请求（原样留证）。
type Request struct {
	Method string
	Path   string
	Header http.Header
	Raw    []byte         // 请求体原字节
	JSON   map[string]any // 解析结果；解析不出 ⇒ nil（不抛、不猜）
}

// FakeBackend — 脚本驱动的假引擎。并发安全（同一进程内多轮/多 goroutine 都可用）。
type FakeBackend struct {
	// Path — 认的端点；须在**发起请求前**设置，默认 /v1/chat/completions。
	Path string

	mu       sync.Mutex
	replies  []Reply
	idx      int
	requests []Request
	srv      *httptest.Server
}

// NewFakeBackend — 起一个假引擎（httptest 随机端口，不碰生产 8082），t.Cleanup 自动关。
//
// 不给任何 Reply ⇒ 回 200 + 空体（只用来验「请求发了什么」）。
func NewFakeBackend(t testing.TB, replies ...Reply) *FakeBackend {
	t.Helper()
	f := &FakeBackend{Path: fakeBackendPath, replies: replies}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

// NewFakeBackendBare — 不给 testing.TB 时的形态（自行 Close；非测试场景兜底用）。
func NewFakeBackendBare(replies ...Reply) *FakeBackend {
	f := &FakeBackend{Path: fakeBackendPath, replies: replies}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// URL — 基址（交给 NewChatInfer 等客户端；不带端点后缀）。
func (f *FakeBackend) URL() string { return f.srv.URL }

// Close — 停服务（幂等）。
func (f *FakeBackend) Close() {
	if f.srv != nil {
		f.srv.Close()
	}
}

// Requests — 已收到的请求（按到达顺序；副本，调用方可随意改）。
func (f *FakeBackend) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Request, len(f.requests))
	copy(out, f.requests)
	return out
}

// RequestCount — 收到几次请求。
func (f *FakeBackend) RequestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

// LastRequest — 最后一次请求；(零值, false) ⇒ 一次都没收到（调用方据此判定，别拿零值当证据）。
func (f *FakeBackend) LastRequest() (Request, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return Request{}, false
	}
	return f.requests[len(f.requests)-1], true
}

// Remaining — 序列里还没被取走的格数（0 ⇒ 之后都重复最后一格）。
func (f *FakeBackend) Remaining() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.idx >= len(f.replies) {
		return 0
	}
	return len(f.replies) - f.idx
}

// next — 取下一格；用完重复最后一格。
func (f *FakeBackend) next() (Reply, bool) {
	if len(f.replies) == 0 {
		return Reply{}, false
	}
	if f.idx < len(f.replies) {
		r := f.replies[f.idx]
		f.idx++
		return r, true
	}
	return f.replies[len(f.replies)-1], true
}

func (f *FakeBackend) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	req := Request{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Raw: raw}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		req.JSON = m
	}

	f.mu.Lock()
	f.requests = append(f.requests, req)
	rep, has := f.next()
	f.mu.Unlock()

	if r.URL.Path != f.Path {
		http.Error(w, "fakebackend: 只认 "+f.Path, http.StatusNotFound)
		return
	}
	if !has {
		// 无脚本 ⇒ 200 + 空体（别编造 choices：让用例自己决定要不要解析失败）
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		return
	}
	if rep.Delay > 0 {
		select {
		case <-time.After(rep.Delay):
		case <-r.Context().Done():
			return
		}
	}
	status := rep.Status
	if status == 0 {
		status = http.StatusOK
	}
	for k, v := range rep.Header {
		w.Header().Set(k, v)
	}
	if len(rep.SSE) > 0 {
		w.Header().Set("Content-Type", "text/event-stream")
	} else if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}

	payload := replyPayload(rep)
	if rep.Abort {
		if abortConn(w, rep, status, payload) {
			return
		}
		// 拿不到 Hijacker（极少数）⇒ 退成「短写 + 声明更长」，客户端读到的仍是截断
		w.Header().Set("Content-Length", fmt.Sprint(abortDeclaredBytes))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, payload)
		return
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, payload)
	if fl, ok := w.(http.Flusher); ok && len(rep.SSE) > 0 {
		fl.Flush()
	}
}

// abortConn — 手写状态行后立刻关连接（声明长度 > 实写 ⇒ 对端 ReadAll/Scanner 得到 unexpected EOF）。
func abortConn(w http.ResponseWriter, rep Reply, status int, payload string) bool {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return false
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return false
	}
	defer conn.Close()
	ct := "application/json"
	if len(rep.SSE) > 0 {
		ct = "text/event-stream"
	}
	if v := rep.Header["Content-Type"]; v != "" {
		ct = v
	}
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP/1.1 %d %s\r\n", status, http.StatusText(status))
	fmt.Fprintf(&b, "Content-Type: %s\r\n", ct)
	fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n", abortDeclaredBytes)
	b.WriteString(payload)
	_, _ = brw.WriteString(b.String())
	_ = brw.Flush()
	return true
}

// replyPayload — 按形态摊平成要写出的字节。
func replyPayload(rep Reply) string {
	if len(rep.SSE) == 0 {
		return rep.Body
	}
	var b strings.Builder
	for _, frame := range rep.SSE {
		b.WriteString("data: ")
		b.WriteString(frame)
		b.WriteString("\n\n")
	}
	return b.String()
}

// ── 预设：五种形态各一枚（用例直接拿去用，别各写一遍字面量）────────────────────

// ReplyOK — 正常 200 非流式：正文 content。
func ReplyOK(content string) Reply {
	b, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{
			"message":       map[string]any{"role": "assistant", "content": content},
			"finish_reason": "stop",
		}},
		"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": len([]rune(content))},
	})
	return Reply{Body: string(b)}
}

// ReplyOKReasoning — 正常 200：思考与正文两条通道各一份（验分账/两通道不合并）。
func ReplyOKReasoning(content, reasoning string) Reply {
	b, _ := json.Marshal(map[string]any{
		"choices": []map[string]any{{
			"message":       map[string]any{"role": "assistant", "content": content, "reasoning_content": reasoning},
			"finish_reason": "stop",
		}},
		"usage": map[string]any{"completion_tokens": 9},
	})
	return Reply{Body: string(b)}
}

// ReplyEmptyContent — 形态②：200 但 content 是空串（不是 null、不是缺字段 —— 合法应答、零正文）。
func ReplyEmptyContent() Reply {
	return Reply{Body: `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"stop"}],` +
		`"usage":{"prompt_tokens":10,"completion_tokens":0}}`}
}

// ReplyBadJSON — 形态③：200 但响应体是坏的（截断在 choices 中间）。
func ReplyBadJSON() Reply {
	return Reply{Body: `{"choices": [`}
}

// ReplySSE — 正常 200 流式：一段正文 + 收尾块 + [DONE]。
func ReplySSE(content string) Reply {
	esc, _ := json.Marshal(content)
	return Reply{SSE: []string{
		`{"choices":[{"delta":{"role":"assistant","content":` + string(esc) + `},"finish_reason":null}]}`,
		`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
		"[DONE]",
	}}
}

// ReplySSEFrames — 自定义流式帧（逐字给，不补 [DONE]）。
func ReplySSEFrames(frames ...string) Reply { return Reply{SSE: frames} }

// ReplySSETruncated — 形态④：只吐出已生成的那一段正文，然后**连接中途断掉**
// （不给 finish_reason、不给 [DONE]）⇒ 客户端必须报「流读取失败」而不是「流正常结束」。
func ReplySSETruncated(partial string) Reply {
	esc, _ := json.Marshal(partial)
	return Reply{
		SSE:   []string{`{"choices":[{"delta":{"role":"assistant","content":` + string(esc) + `},"finish_reason":null}]}`},
		Abort: true,
	}
}

// ReplyLengthCapped — 200 + 正文，但 finish_reason=length：上游撞到单轮上限、话被截在半句。
// 用来钉「已截断必须在正文里可见」—— 不需要真模型也能守（loopcore 那层会补 TruncatedMark）。
func ReplyLengthCapped(content string) Reply {
	esc, _ := json.Marshal(content)
	return Reply{SSE: []string{
		`{"choices":[{"delta":{"role":"assistant","content":` + string(esc) + `},"finish_reason":null}]}`,
		`{"choices":[{"delta":{},"finish_reason":"length"}]}`,
		"[DONE]",
	}}
}

// ReplyRateLimited — 形态⑤：429 限流（带 Retry-After，像真网关那样）。
func ReplyRateLimited() Reply {
	return Reply{
		Status: http.StatusTooManyRequests,
		Body:   `{"error":{"message":"rate limited","type":"rate_limit_exceeded"}}`,
		Header: map[string]string{"Retry-After": "1", "Content-Type": "application/json"},
	}
}

// ReplyStatus — 任意状态码 + 响应体。
func ReplyStatus(code int, body string) Reply {
	return Reply{Status: code, Body: body}
}

// ReplySlow — 延迟 d 后回 200（验「慢轮不该被客户端写死上限掐死」）。
func ReplySlow(d time.Duration, content string) Reply {
	r := ReplyOK(content)
	r.Delay = d
	return r
}
