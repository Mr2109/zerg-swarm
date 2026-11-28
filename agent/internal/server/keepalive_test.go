package server

// keepalive_test.go —— 流式执行期保活闸的回归判据（GAP-20261127-07）。
//
// 背景：请求出队后 worker 要等引擎 prefill 完才拿到 resp.Body；26K token 的 prefill
// 在 PC01 上要 76 秒，这期间引擎连响应头都不发 ⇒ 客户端零字节 76 秒 ⇒ 判「连接不上」。
// 保活闸的作用：等待超时后先发 SSE 头 + 周期心跳帧，让链路始终有字节流动。
//
// 判据：
//  ① 快请求（结果在宽限期内到达）⇒ 完全走原路径：不写头、不置 keepaliveStarted；
//  ② 慢请求（超过宽限期）⇒ 先写 200 + text/event-stream，且置 X-Zerg-Keepalive: 1；
//  ③ 慢请求的结果到达后 ⇒ 返回 keepaliveStarted=true，正文交由调用方 copyFlush 透传；
//  ④ 保活帧是 SSE 注释帧（以 ": " 开头），不掺任何业务数据。
import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ① 快请求：结果在宽限期内到达 ⇒ 必须完全走原路径（不写头、不置标记）。
func TestKeepalive_FastResultTakesOriginalPath(t *testing.T) {
	ch := make(chan inferResult, 1)
	want := inferResult{status: 200, body: []byte(`{"ok":true}`)}
	ch <- want

	rec := httptest.NewRecorder()
	srv := &Server{}

	start := time.Now()
	got, keepaliveStarted := srv.waitResultWithKeepalive(rec, ch)
	elapsed := time.Since(start)

	if keepaliveStarted {
		t.Fatalf("快请求不得进入保活模式（那会提前写死 200，丢掉真实状态码）")
	}
	if got.status != want.status {
		t.Fatalf("结果必须原样返回：期望 status=%d，得到 %d", want.status, got.status)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("快请求不得往响应体里写任何东西（含保活帧），实际写了 %d 字节：%q",
			rec.Body.Len(), rec.Body.String())
	}
	if elapsed >= keepaliveFastPathGrace {
		t.Fatalf("快请求应当立刻返回，实际耗时 %v（≥ 宽限期 %v）", elapsed, keepaliveFastPathGrace)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "" {
		t.Fatalf("快请求不得预设 Content-Type，实际 = %q", ct)
	}
}

// ②③ 慢请求：超过宽限期 ⇒ 先发 SSE 头 + 标记，结果到达后返回 keepaliveStarted=true。
func TestKeepalive_SlowResultEntersKeepaliveMode(t *testing.T) {
	if testing.Short() {
		t.Skip("慢请求用例要等一个心跳周期，-short 下跳过")
	}
	ch := make(chan inferResult, 1)
	want := inferResult{status: 200, body: []byte(`{"later":true}`)}

	rec := httptest.NewRecorder()
	srv := &Server{}

	// 延迟到"宽限期 + 一个心跳间隔"之后再给结果，确保至少写过一帧保活。
	go func() {
		time.Sleep(keepaliveFastPathGrace + keepaliveInterval + 500*time.Millisecond)
		ch <- want
	}()

	got, keepaliveStarted := srv.waitResultWithKeepalive(rec, ch)

	if !keepaliveStarted {
		t.Fatalf("慢请求必须进入保活模式（否则客户端在这段时间内收不到任何字节）")
	}
	if got.status != want.status {
		t.Fatalf("保活模式下结果仍须原样返回：期望 status=%d，得到 %d", want.status, got.status)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("保活模式必须先写 200，实际 Code=%d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("保活模式必须置 Content-Type: text/event-stream，实际 = %q", ct)
	}
	if mark := rec.Header().Get("X-Zerg-Keepalive"); mark != "1" {
		t.Fatalf("保活模式必须置 X-Zerg-Keepalive: 1（便于排障区分真假事件），实际 = %q", mark)
	}

	// ④ 保活帧必须是 SSE 注释帧，且至少出现过一次。
	body := rec.Body.String()
	if !strings.Contains(body, ": keepalive\n\n") {
		t.Fatalf("响应里必须含有至少一帧 \": keepalive\" 注释帧，实际体：%q", body)
	}
	// 每一帧（按空行切分后的非空段）都只能是注释帧，不得夹带业务数据。
	for _, frame := range strings.Split(body, "\n\n") {
		f := strings.TrimSpace(frame)
		if f == "" {
			continue
		}
		if !strings.HasPrefix(f, ":") {
			t.Fatalf("保活期间写出的帧只能是 SSE 注释帧（以 ':' 开头），发现业务帧：%q", f)
		}
	}
}

// ⑤ 客户端断开：写保活帧失败 ⇒ 立刻返回 499，不空转。
func TestKeepalive_WriteFailureReturns499(t *testing.T) {
	if testing.Short() {
		t.Skip("需要等心跳触发写失败，-short 下跳过")
	}
	ch := make(chan inferResult, 1) // 永不投递：逼它一直走心跳分支

	fw := &failingWriter{}
	srv := &Server{}

	done := make(chan inferResult, 1)
	go func() {
		res, _ := srv.waitResultWithKeepalive(fw, ch)
		done <- res
	}()

	select {
	case res := <-done:
		if res.status != 499 {
			t.Fatalf("写保活失败（客户端已断）必须回 499，实际 status=%d", res.status)
		}
	case <-time.After(keepaliveFastPathGrace + keepaliveInterval + 3*time.Second):
		t.Fatal("写保活失败后必须立即收尾，实测仍在空转")
	}
}

// failingWriter —— 实现 http.ResponseWriter + http.Flusher，但 Write 恒定失败（模拟客户端已断开）。
type failingWriter struct {
	hdr http.Header
}

func (f *failingWriter) Header() http.Header {
	if f.hdr == nil {
		f.hdr = http.Header{}
	}
	return f.hdr
}
func (f *failingWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}
func (f *failingWriter) WriteHeader(int) {}
func (f *failingWriter) Flush()          {}
