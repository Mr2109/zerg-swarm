// chat_progress_gap02_test.go — GAP-20261026-02 验收（2026-11-04 本单）。
//
// 病：聊天走长任务时（① 上游 120s 零事件才超时；② 断点后客户端还空等 151s；③ 中断/墙钟出口
// 把 `res.Content` 的空串写进 messages 表 ⇒ 稳定产出 content="" 的空气泡；④ 收尾轮 1220 个 chunk
// 到了服务端却被 NoopDelta 丢掉）。本单只做传输层两件：进度事件（round/hb）+ 超时保留已产出。
//
// 本件咬四条（对应任务书「必带测试」）：
//
//	① 超时后 DB 里不再出现 content="" 的 assistant 行 ......... TestChatInterruptTimeoutLeavesNoEmptyRow
//	② 中断行带「已中断 · 停在第 N 轮」标记 .................... TestChatInterruptTimeoutLeavesNoEmptyRow
//	③ round 事件按轮发（1..N 连续、字段可判） ................. TestChatProgressRoundPerRound + 上面的 e2e
//	④ hb 不进入 loopcore 的事件流（静态断言） ................. TestLoopcoreHasNoProgressEventNames
//
// 隔离纪律：ZERG_CHAT_DB_PATH / ZERG_STATE_DIR 一律切到 t.TempDir()，绝不碰真机 ~/.zerg-chat。
package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
)

// g02Frame — 收到的一帧 SSE。
type g02Frame struct {
	Ev   string
	Data string
}

// g02Collect — 线程安全的帧收集器。
type g02Collect struct {
	mu     sync.Mutex
	frames []g02Frame
}

func (c *g02Collect) add(ev, data string) {
	c.mu.Lock()
	c.frames = append(c.frames, g02Frame{Ev: ev, Data: data})
	c.mu.Unlock()
}

func (c *g02Collect) snapshot() []g02Frame {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]g02Frame, len(c.frames))
	copy(out, c.frames)
	return out
}

// TestChatProgressRoundPerRound — 每一轮模型请求边界恰好一帧 round，轮号 1..N 连续。
func TestChatProgressRoundPerRound(t *testing.T) {
	c := &g02Collect{}
	p := newChatTurnProgress(c.add)
	defer p.stop()

	for i := 1; i <= 3; i++ {
		if got := p.nextRound(); got != i {
			t.Fatalf("第 %d 次 nextRound 返回 %d（应等于轮号本身）", i, got)
		}
		p.noteDelta("output", "字") // 本轮吐 1 个字：下一帧 round 的 out_chars 必须看见它
	}
	rounds := 0
	for _, f := range c.snapshot() {
		if f.Ev != chatEvRound {
			continue
		}
		var body struct {
			Round    int   `json:"round"`
			TurnMS   int64 `json:"turn_ms"`
			OutChars int   `json:"out_chars"`
		}
		if err := json.Unmarshal([]byte(f.Data), &body); err != nil {
			t.Fatalf("round 帧不是合法 JSON：%q (%v)", f.Data, err)
		}
		if body.Round != rounds+1 {
			t.Fatalf("round 帧轮号跳号：第 %d 帧 round=%d", rounds+1, body.Round)
		}
		if body.OutChars != rounds { // 该轮开始时，前几轮各吐了 1 个字
			t.Fatalf("round=%d 的 out_chars=%d（应为 %d）", body.Round, body.OutChars, rounds)
		}
		if body.TurnMS < 0 {
			t.Fatalf("round=%d 的 turn_ms=%d（不许为负）", body.Round, body.TurnMS)
		}
		rounds++
	}
	if rounds != 3 {
		t.Fatalf("三轮只发了 %d 帧 round", rounds)
	}
}

// TestChatProgressHeartbeatFacts — hb 字段全是可判事实；工具期让位；>90s 必须能标出 stalled。
func TestChatProgressHeartbeatFacts(t *testing.T) {
	oldEvery := chatHeartbeatEvery
	chatHeartbeatEvery = 5 * time.Millisecond
	defer func() { chatHeartbeatEvery = oldEvery }()

	c := &g02Collect{}
	p := newChatTurnProgress(c.add)
	defer p.stop()

	// 时钟前拨 100s（不真睡 90 秒）：上次进展仍是构造时刻 ⇒ progress_age_ms ≥ 90000。
	base := time.Now()
	p.mu.Lock()
	p.now = func() time.Time { return base.Add(100 * time.Second) }
	p.mu.Unlock()
	p.nextRound() // 轮号 1，且把进展计时拨回「现在」

	hb := waitFor(t, c, func(f g02Frame) bool { return f.Ev == chatEvHeartbeat }, 2*time.Second)
	var body map[string]any
	if err := json.Unmarshal([]byte(hb.Data), &body); err != nil {
		t.Fatalf("hb 帧不是合法 JSON：%q", hb.Data)
	}
	for _, k := range []string{"phase", "turn_ms", "progress_age_ms", "out_chars", "stalled", "round", "last_event"} {
		if _, ok := body[k]; !ok {
			t.Fatalf("hb 缺字段 %q：%s", k, hb.Data)
		}
	}
	if body["phase"] != "model" {
		t.Fatalf("phase 应为 model，实得 %v", body["phase"])
	}
	if _, ok := body["progress_age_ms"].(float64); !ok {
		t.Fatalf("progress_age_ms 不是数字：%v", body["progress_age_ms"])
	}

	// 工具期：hb 不许发（让位既有 tool_ping）。
	p.setPhase("tool")
	n0 := len(c.snapshot())
	time.Sleep(40 * time.Millisecond)
	if n1 := len(c.snapshot()); n1 != n0 {
		t.Fatalf("工具期仍发了 %d 帧（hb 必须让位 tool_ping）", n1-n0)
	}

	// 切回 model：先停到 >「该 phase 的阈值」无进展，再等一帧 ⇒ stalled=true。
	// ★ 2026-12-07（T6）：阈值已按 phase 分档（round=450 s / tool=1200 s）⇒
	//   这里不再写死 91 s，改为从 chatStallMSFor 取，调档时测试自动跟随。
	stallMS := chatStallMSFor("model")
	idle := time.Duration(stallMS+1000) * time.Millisecond
	p.mu.Lock()
	p.lastProgress = base.Add(-idle)
	p.mu.Unlock()
	p.setPhase("between")
	p.setPhase("model")
	p.mu.Lock()
	p.lastProgress = base.Add(-idle)
	p.mu.Unlock()
	stalled := waitFor(t, c, func(f g02Frame) bool {
		var b map[string]any
		if f.Ev != chatEvHeartbeat || json.Unmarshal([]byte(f.Data), &b) != nil {
			return false
		}
		v, _ := b["stalled"].(bool)
		return v
	}, 2*time.Second)
	var sb map[string]any
	_ = json.Unmarshal([]byte(stalled.Data), &sb)
	if age, _ := sb["progress_age_ms"].(float64); age < float64(stallMS) {
		t.Fatalf("stalled=true 但 progress_age_ms=%v（< %d）", sb["progress_age_ms"], stallMS)
	}
}

// waitFor — 等第一帧满足条件的 SSE（超时即失败）。
func waitFor(t *testing.T, c *g02Collect, ok func(g02Frame) bool, d time.Duration) g02Frame {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		for _, f := range c.snapshot() {
			if ok(f) {
				return f
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("%v 内没等到期望的帧；已收到 %d 帧", d, len(c.snapshot()))
	return g02Frame{}
}

// openG02Store — 隔离的对话库（绝不碰真机 ~/.zerg-chat/chat.db）。
func openG02Store(t *testing.T) *chat.ChatStore {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "chat.db")
	stateDir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatalf("建观测目录失败：%v", err)
	}
	t.Setenv("ZERG_CHAT_DB_PATH", dbPath)
	t.Setenv("ZERG_STATE_DIR", stateDir)
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开对话库失败：%v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// TestChatFillEmptyContentNeverEmpty — 出口补齐的三态：有正文原样、有草稿带草稿、全空只落标记。
func TestChatFillEmptyContentNeverEmpty(t *testing.T) {
	if got := chatFillEmptyContent("结论正文。", "草稿", 3, 2, true); got != "结论正文。" {
		t.Fatalf("有正文时不许改动：%q", got)
	}

	withDraft := chatFillEmptyContent("", "  我已经算到第 3 步。  ", 3, 2, true)
	if strings.TrimSpace(withDraft) == "" {
		t.Fatal("有草稿时落库内容为空串")
	}
	if !strings.Contains(withDraft, "我已经算到第 3 步。") {
		t.Fatalf("草稿丢了：%q", withDraft)
	}
	if !strings.Contains(withDraft, "已中断 · 停在第 3 轮") || !strings.Contains(withDraft, "已执行 2 次工具") {
		t.Fatalf("标记不对：%q", withDraft)
	}

	bare := chatFillEmptyContent("", "", 1, 0, true)
	if strings.TrimSpace(bare) == "" {
		t.Fatal("无草稿时落库内容为空串（又回到空气泡）")
	}
	if !strings.Contains(bare, "已中断 · 停在第 1 轮") {
		t.Fatalf("标记不对：%q", bare)
	}

	// 未成稿（内核自然收尾但零正文）：标记不得谎称「已中断」。
	unfinished := chatFillEmptyContent("", "", 2, 1, false)
	if strings.Contains(unfinished, "已中断") {
		t.Fatalf("自然收尾零正文不该报「已中断」：%q", unfinished)
	}
	if !strings.Contains(unfinished, "未成稿 · 停在第 2 轮") {
		t.Fatalf("标记不对：%q", unfinished)
	}
}

// g02Upstream — 假上游：第 1 轮吐正文 + 一个工具调用并正常收盘；第 2 轮吐正文后**不收盘**
// （模拟上游卡死，由客户端取消收场 —— 与实测 chat_20261104_183022_637e50 的形状一致）。
func g02Upstream(t *testing.T, calls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, ok := w.(http.Flusher)
		if !ok {
			t.Errorf("假上游拿不到 Flusher")
			return
		}
		send := func(chunk string) {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			fl.Flush()
		}
		switch atomic.AddInt32(calls, 1) {
		case 1:
			send(`{"choices":[{"delta":{"content":"第一轮：我先查一下工具。"}}]}`)
			send(`{"choices":[{"delta":{"tool_calls":[{"id":"gap02-c1","type":"function","function":{"name":"no_such_tool_gap02","arguments":"{}"}}]}}]}`)
			send(`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`)
			send(`[DONE]`)
		default:
			// 慢上游：先静默 120ms（这段空窗正是 hb 要覆盖的），再吐字然后卡住。
			time.Sleep(120 * time.Millisecond)
			send(`{"choices":[{"delta":{"content":"第二轮：正在形成结论，但上游卡住了。"}}]}`)
			<-r.Context().Done() // 卡住：不收盘、不结束
		}
	}))
}

// TestChatInterruptTimeoutLeavesNoEmptyRow — 端到端：真 handler + 真 loopcore + 假上游卡死。
//
// 咬 ①：超时中断后 messages 表里不再有 content="" 的 assistant 行；
//
//	②：中断行带「已中断 · 停在第 2 轮」+「已执行 1 次工具」；
//	③：round 帧 1..2 按轮发（且第 2 轮那帧之后才有第 2 轮正文）；
//	另外：hb 帧在流里（round/hb 都是传输层事件）。
func TestChatInterruptTimeoutLeavesNoEmptyRow(t *testing.T) {
	oldEvery := chatHeartbeatEvery
	chatHeartbeatEvery = 5 * time.Millisecond
	defer func() { chatHeartbeatEvery = oldEvery }()

	store := openG02Store(t)
	se, err := store.CreateSession("test-model", "api", "", "gap02")
	if err != nil {
		t.Fatalf("建会话失败：%v", err)
	}

	var calls int32
	up := g02Upstream(t, &calls)
	defer up.Close()

	h := NewChatHandlers(store, chat.NewChatInfer(up.URL, ""))
	rt := chi.NewRouter()
	h.RegisterChatRoutes(rt)
	srv := httptest.NewServer(rt)
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		srv.URL+"/api/chat/sessions/"+se.ID+"/send", strings.NewReader(`{"content":"给我一个长任务结论"}`))
	if err != nil {
		t.Fatalf("构造请求失败：%v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态码 %d（应 200 SSE）", resp.StatusCode)
	}

	// 读流：看到「第 2 轮 + 第 2 轮正文」就掐断（等价于客户端放弃 / 网络断）。
	var frames []g02Frame
	var roundSeen []int
	var delta2 bool
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	var ev string
	deadline := time.After(30 * time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				ev = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				data := strings.TrimPrefix(line, "data: ")
				frames = append(frames, g02Frame{Ev: ev, Data: data})
				if ev == chatEvRound {
					var b struct {
						Round int `json:"round"`
					}
					if json.Unmarshal([]byte(data), &b) == nil {
						roundSeen = append(roundSeen, b.Round)
					}
				}
				if ev == "delta" && strings.Contains(data, "第二轮") {
					delta2 = true
				}
				if delta2 && len(roundSeen) >= 2 {
					cancel() // 客户端掐断
					return
				}
			}
		}
	}()
	select {
	case <-done:
	case <-deadline:
		cancel()
		t.Fatalf("30s 内没读到第 2 轮的 round+delta；frames=%d rounds=%v", len(frames), roundSeen)
	}

	// 等 handler 收尾落库（取消后还要走中断出口）。
	var assistant []*chat.Message
	for i := 0; i < 200; i++ {
		msgs, lerr := store.ListMessages(se.ID)
		if lerr == nil {
			assistant = assistant[:0]
			for _, m := range msgs {
				if m.Role == "assistant" {
					assistant = append(assistant, m)
				}
			}
			if len(assistant) > 0 && strings.Contains(assistant[len(assistant)-1].Content, "已中断") {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(assistant) == 0 {
		t.Fatalf("中断后 DB 里一条 assistant 行都没有（已产出被丢了）")
	}
	for _, m := range assistant {
		if strings.TrimSpace(m.Content) == "" {
			t.Fatalf("DB 里出现 content=\"\" 的 assistant 行（id=%d）", m.ID)
		}
	}
	last := assistant[len(assistant)-1]
	if !strings.Contains(last.Content, "第二轮：正在形成结论") {
		t.Fatalf("客户端已看见的第二轮正文没落库：%q", last.Content)
	}
	if !strings.Contains(last.Content, "已中断 · 停在第 2 轮") {
		t.Fatalf("中断行缺标记：%q", last.Content)
	}
	if !strings.Contains(last.Content, "已执行 1 次工具") {
		t.Fatalf("中断行工具次数不对：%q", last.Content)
	}

	// ③ round 按轮发：1..2，不跳号。
	if len(roundSeen) < 2 || roundSeen[0] != 1 || roundSeen[1] != 2 {
		t.Fatalf("round 帧不是按轮发的：%v", roundSeen)
	}
	// round/hb 都是传输层事件，且 hb 帧里字段齐全。
	var hbSeen int
	for _, f := range frames {
		if f.Ev == chatEvHeartbeat {
			hbSeen++
			var b map[string]any
			if json.Unmarshal([]byte(f.Data), &b) != nil {
				t.Fatalf("hb 帧非法：%q", f.Data)
			}
			for _, k := range []string{"phase", "turn_ms", "progress_age_ms", "out_chars"} {
				if _, ok := b[k]; !ok {
					t.Fatalf("hb 缺字段 %q：%s", k, f.Data)
				}
			}
		}
	}
	if hbSeen == 0 {
		t.Fatal("全程没收到 hb 帧")
	}
}

// TestLoopcoreHasNoProgressEventNames — ④ 静态断言：hb/round 是传输层事件，内核里**一个引用都不许有**
// （「心跳不进 loopcore、不进 d.Events、不进 msgs/checkpoint」这条硬约束的机器判据）。
func TestLoopcoreHasNoProgressEventNames(t *testing.T) {
	_, self, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("拿不到测试文件路径")
	}
	dir := filepath.Join(filepath.Dir(self), "..", "loopcore")
	entries, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(entries) == 0 {
		t.Fatalf("找不到 loopcore 源文件（%s）：%v", dir, err)
	}
	banned := []string{`"hb"`, `chatEvHeartbeat`, `chatEvRound`, `emit("hb"`, `emit("round"`,
		`"progress_age_ms"`, `"out_chars"`, `"stalled":`}
	for _, f := range entries {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("读 %s 失败：%v", f, err)
		}
		src := string(raw)
		for _, b := range banned {
			if strings.Contains(src, b) {
				t.Fatalf("loopcore/%s 引用了传输层事件名 %q —— 心跳/轮次事件不许进内核", filepath.Base(f), b)
			}
		}
	}
}

// TestChatEmptyExitStoresMarkedRowNotBlank — 零正文出口的落库判据（真 ChatStore + 真传输层草稿）。
//
// 这条走的是与 handler 出口**同一份**代码：草稿来自 chatTurnProgress（由真实 output 分片喂），
// 组装走 chatFillEmptyContent，落库走 store.AddMessage；因此能在 DB 层面钉死：
//
//	① assistant 行 content 不为空串（旧实现这里必写 content="" —— 11 条空气泡的来历）；
//	② 行里带「已中断 · 停在第 N 轮 · 已执行 K 次工具」；
//	③ 草稿内容确实是客户端收到过的那几段，且标明「不是结论」。
func TestChatEmptyExitStoresMarkedRowNotBlank(t *testing.T) {
	store := openG02Store(t)
	se, err := store.CreateSession("test-model", "api", "", "gap02-empty")
	if err != nil {
		t.Fatalf("建会话失败：%v", err)
	}

	// 真进度账本：三轮 output 分片（客户端逐帧都看见了）+ 一次工具。
	prog := newChatTurnProgress(nil)
	prog.nextRound()
	prog.noteDelta("output", "第 1 步：数清了 11 条空气泡。")
	prog.nextRound()
	prog.noteDelta("output", "第 2 步：定位到墙钟出口无条件 AddMessage。")
	prog.setPhase("tool")
	prog.setPhase("between")
	prog.nextRound()
	prog.noteDelta("output", "第 3 步：正在收尾，上游这时掐了线。")

	// 内核这一程零正文（Content==""，正文只在 Reasoning/传输层）⇒ 出口补齐。
	final := chatFillEmptyContent("", prog.draftText(), prog.rounds(), 1, true)
	if _, err := store.AddMessage(&chat.Message{
		SessionID: se.ID, Role: "assistant", Content: final,
		Reasoning: "（过程推理）", Model: "test-model", Active: true, Timestamp: chatNow(),
	}); err != nil {
		t.Fatalf("落库失败：%v", err)
	}

	msgs, err := store.ListMessages(se.ID)
	if err != nil {
		t.Fatalf("读库失败：%v", err)
	}
	var assistant []*chat.Message
	for _, m := range msgs {
		if m.Role == "assistant" {
			assistant = append(assistant, m)
		}
	}
	if len(assistant) != 1 {
		t.Fatalf("assistant 行数=%d（应 1）", len(assistant))
	}
	got := assistant[0]
	if strings.TrimSpace(got.Content) == "" {
		t.Fatalf("DB 里出现 content=\"\" 的 assistant 行（id=%d）—— 空气泡又回来了", got.ID)
	}
	if !strings.Contains(got.Content, "已中断 · 停在第 3 轮 · 已执行 1 次工具") {
		t.Fatalf("中断标记不对：%q", got.Content)
	}
	if !strings.Contains(got.Content, "第 2 步：定位到墙钟出口无条件 AddMessage。") {
		t.Fatalf("客户端已看见的草稿没落库：%q", got.Content)
	}
	if !strings.Contains(got.Content, "以上为过程草稿，不是结论") {
		t.Fatalf("草稿没标明「不是结论」：%q", got.Content)
	}
}
