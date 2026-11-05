package api

// bridge_wiring_test.go —— `internal/bridge` 接线判据（v2.5.10 · 四组必带测试）。
//
// 为什么这四组: 包本身 16 用例全绿 ≠ 线上生效。本件专判「接上线之后」的四条硬线:
//
//	① 心跳超时 30s ⇒ 链路 offline，但任务仍 queued（离线 ✗ 不许变 failed）
//	② 子端上报 running=2 ⇒ 主控认领为 running ⇒ 不重派、不 failed
//	③ 离线后一次上报/心跳 ⇒ 自动在线（无需人工放行）
//	④ 同一任务号重复派发/重复上报 ⇒ 仍只跑一次（Attempts 不涨、不改终态）
//
// 口径: 链路判决只在 bridge 包（本文件不造假绿）；HTTP 面走真 chi 路由 + 真 handler。
// 时钟: 用注入时钟造「断线 31s」，不真等 30 秒。

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/bridge"
	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/store"
	"github.com/go-chi/chi/v5"
)

// wiringClock 注入时钟（造 30s 断线而不真等）。
type wiringClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *wiringClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *wiringClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

// newWiringFixture 装配「真路由 + 真 Handlers + 真 bridge + 不启动的调度器」。
// 并发上限 0 ⇒ Submit 只入队不 spawn（判据只看状态，不真跑任务）。
func newWiringFixture(t *testing.T) (*Handlers, *MasterScheduler, *wiringClock, http.Handler) {
	t.Helper()
	isolateTasksFile(t)
	isolateTaskRoot(t)

	clk := &wiringClock{at: time.Date(2026, 11, 5, 2, 0, 0, 0, time.UTC)}
	b := bridge.New(bridge.Config{
		OfflineAfter: 30 * time.Second,
		Now:          clk.Now,
		// 真日志行同时进 t.Log（`-v` 能看到）与非空断言用的缓冲。
		Sink: func(line string) { t.Logf("bridge| %s", line) },
	})
	sched := NewMasterScheduler("/bin/echo", 0)
	sched.AttachBridge(b)

	h := &Handlers{
		Config:          &config.FleetConfig{Fleet: map[string]config.FleetNode{}},
		Store:           store.NewStore(),
		HeartbeatLogger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Scheduler:       sched,
		Bridge:          b,
	}
	r := chi.NewRouter()
	r.Post("/api/fleet/heartbeat", h.HeartbeatHandler)
	r.Get("/api/fleet/status", h.StatusHandler)
	r.Post("/api/agents/{id}/report", h.AgentReportHandler)
	return h, sched, clk, r
}

// doWiring 发一条请求并解出 JSON 体（decode 失败直接 fatal —— 读数面坏掉不许静默）。
func doWiring(t *testing.T, h http.Handler, method, path, body string) (int, map[string]interface{}) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	out := map[string]interface{}{}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s 回体不是 JSON: %v（原文 %q）", method, path, err, w.Body.String())
		}
	}
	return w.Code, out
}

// queueTask 取队列里的某条任务（找不到 ⇒ fatal）。
func queueTask(t *testing.T, s *MasterScheduler, id string) *Task {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, task := range s.queue {
		if task.ID == id {
			return task
		}
	}
	t.Fatalf("任务 %s 不在 queue 里（QueueLen=%d）", id, len(s.queue))
	return nil
}

// TestBridgeWiring1HeartbeatTimeoutStaysQueued —— ① 30s 超时: 链路 offline，任务仍 queued。
func TestBridgeWiring1HeartbeatTimeoutStaysQueued(t *testing.T) {
	_, sched, clk, r := newWiringFixture(t)

	if code, _ := doWiring(t, r, http.MethodPost, "/api/fleet/heartbeat", `{"schema":"zerg/v1","machine":"node-a","healthy":true}`); code != http.StatusOK {
		t.Fatalf("心跳应 200，实际 %d", code)
	}

	// 一条真任务进队（并发 0 ⇒ 只 queued，不派发）。
	sched.Submit(&Task{ID: "wiring-queued-1", Description: "链路超时不得动它", Type: "external", Status: StatusQueued, Priority: PriorityInternal})
	if got := sched.QueueLen(); got != 1 {
		t.Fatalf("入队后 QueueLen 应为 1，实际 %d", got)
	}

	// 31s 后判一轮离线（生产由 30s 循环调；这里直接调同一个函数）。
	clk.Advance(31 * time.Second)
	events := sched.sweepBridge()
	if len(events) != 1 || events[0].Kind != bridge.EventOffline {
		t.Fatalf("31s 后应产生 1 条 offline 迁移，实际 %+v", events)
	}

	// 读数面: agent ls 同源的 /api/fleet/status ⇒ link=offline。
	code, status := doWiring(t, r, http.MethodGet, "/api/fleet/status", "")
	if code != http.StatusOK {
		t.Fatalf("status 应 200，实际 %d", code)
	}
	machines, _ := status["machines"].(map[string]interface{})
	row, _ := machines["node-a"].(map[string]interface{})
	if got, _ := row["link"].(string); got != string(bridge.LinkOffline) {
		t.Fatalf("node-a 的 link 应为 offline（agent ls 读的就是这格），实际 %q · row=%v", got, row)
	}

	// ★ 离线不得导致 failed: 任务原样留在队列、status 逐字仍是 queued。
	task := queueTask(t, sched, "wiring-queued-1")
	if task.Status != StatusQueued {
		t.Fatalf("心跳超时后任务应仍为 queued（离线 ≠ failed），实际 %q", task.Status)
	}
	if sched.QueueLen() != 1 || sched.RunningCount() != 0 {
		t.Fatalf("离线不该移动任务: queued=%d running=%d", sched.QueueLen(), sched.RunningCount())
	}
	sched.mu.Lock()
	for id, done := range sched.history {
		if done.Status == StatusFailed {
			t.Errorf("离线把任务 %s 判成了 failed —— 违反「离线不得 failed」", id)
		}
	}
	sched.mu.Unlock()
}

// TestBridgeWiring2ReportRunningTwoNoRedispatch —— ② 上报 running=2 ⇒ 认领、不重派、不 failed。
func TestBridgeWiring2ReportRunningTwoNoRedispatch(t *testing.T) {
	h, _, clk, r := newWiringFixture(t)
	h.Bridge.Reg.Enqueue("wiring-run-1")
	h.Bridge.Reg.Enqueue("wiring-run-2")

	code, resp := doWiring(t, r, http.MethodPost, "/api/agents/node-a/report",
		`{"schema":"zerg/v1","running":["wiring-run-1","wiring-run-2"],"pending":[]}`)
	if code != http.StatusOK {
		t.Fatalf("上报应 200，实际 %d · %v", code, resp)
	}
	if got, _ := resp["corrected"].(float64); got != 2 {
		t.Fatalf("两条 queued 都应被认领（corrected=2），实际 %v · %v", resp["corrected"], resp)
	}
	for _, id := range []string{"wiring-run-1", "wiring-run-2"} {
		rec, ok := h.Bridge.Reg.Get(id)
		if !ok || rec.Status != bridge.StatusRunning || rec.Machine != "node-a" {
			t.Fatalf("%s 应被认领为 node-a/running，实际 %+v ok=%v", id, rec, ok)
		}
		if rec.Attempts != 1 {
			t.Fatalf("%s 的 Attempts 应为 1（认领不是再派一次），实际 %d", id, rec.Attempts)
		}
		// 纠偏后主控再派一次 ⇒ 必须被幂等闸拒（不重派）。
		if err := h.Bridge.Reg.Dispatch(id, "node-a", clk.Now()); !errors.Is(err, bridge.ErrAlreadyDispatched) {
			t.Fatalf("%s 纠偏后重复派发应被拒（ErrAlreadyDispatched），实际 err=%v", id, err)
		}
		// 不 failed: 登记册没有 failed 这一态，且状态仍是 running。
		if rec.Status == "failed" {
			t.Fatalf("%s 被上报判成了 failed —— 违反「离线/重连不得 failed」", id)
		}
	}

	// 同一份事实再报一次 ⇒ 零纠偏（幂等）。
	code, resp2 := doWiring(t, r, http.MethodPost, "/api/agents/node-a/report",
		`{"schema":"zerg/v1","running":["wiring-run-1","wiring-run-2"],"pending":[]}`)
	if code != http.StatusOK {
		t.Fatalf("重复上报应 200，实际 %d", code)
	}
	if got, _ := resp2["corrected"].(float64); got != 0 {
		t.Fatalf("同一事实重复上报 corrected 应为 0，实际 %v · %v", resp2["corrected"], resp2)
	}
}

// TestBridgeWiring3OfflineRecoversAutomatically —— ③ 离线后一次上报 ⇒ 自动在线（无人工入口）。
func TestBridgeWiring3OfflineRecoversAutomatically(t *testing.T) {
	h, sched, clk, r := newWiringFixture(t)
	doWiring(t, r, http.MethodPost, "/api/fleet/heartbeat", `{"schema":"zerg/v1","machine":"node-a"}`)

	clk.Advance(31 * time.Second)
	if evs := sched.sweepBridge(); len(evs) != 1 {
		t.Fatalf("应先判离线，实际 %+v", evs)
	}
	if st := h.Bridge.State("node-a"); st != bridge.LinkOffline {
		t.Fatalf("离线后 State 应为 offline，实际 %q", st)
	}

	// 恢复路径 A（最常见）: 心跳回来 ⇒ 自动 online，无需人工放行。
	if code, _ := doWiring(t, r, http.MethodPost, "/api/fleet/heartbeat", `{"schema":"zerg/v1","machine":"node-a"}`); code != http.StatusOK {
		t.Fatalf("恢复心跳应 200，实际 %d", code)
	}
	if st := h.Bridge.State("node-a"); st != bridge.LinkOnline {
		t.Fatalf("心跳回来后应自动 online，实际 %q", st)
	}

	// 恢复路径 B: 再断一次，改由上报恢复（上报同时是对账，也是活着的证据）。
	clk.Advance(31 * time.Second)
	if evs := sched.sweepBridge(); len(evs) != 1 {
		t.Fatalf("第二轮也应判离线，实际 %+v", evs)
	}
	code, _ := doWiring(t, r, http.MethodPost, "/api/agents/node-a/report", `{"schema":"zerg/v1","running":[],"pending":[]}`)
	if code != http.StatusOK {
		t.Fatalf("恢复上报应 200，实际 %d", code)
	}
	if st := h.Bridge.State("node-a"); st != bridge.LinkOnline {
		t.Fatalf("一次上报后应自动回到 online（无需人工放行），实际 %q", st)
	}

	// 投影面同步: agent ls 读到的 link 也是 online。
	_, status := doWiring(t, r, http.MethodGet, "/api/fleet/status", "")
	machines, _ := status["machines"].(map[string]interface{})
	row, _ := machines["node-a"].(map[string]interface{})
	if got, _ := row["link"].(string); got != string(bridge.LinkOnline) {
		t.Fatalf("恢复后 status 的 link 应为 online，实际 %q", got)
	}
}

// TestBridgeWiring4SameTaskNeverRunsTwice —— ④ 同一任务号不重跑（派发与服务端上报两条路径）。
func TestBridgeWiring4SameTaskNeverRunsTwice(t *testing.T) {
	h, _, clk, r := newWiringFixture(t)
	h.Bridge.Reg.Enqueue("wiring-once-1")

	if err := h.Bridge.Reg.Dispatch("wiring-once-1", "node-a", clk.Now()); err != nil {
		t.Fatalf("首次派发应成功，实际 %v", err)
	}
	err := h.Bridge.Reg.Dispatch("wiring-once-1", "node-a", clk.Now())
	if !errors.Is(err, bridge.ErrAlreadyDispatched) {
		t.Fatalf("第二次派发应被幂等闸拒，实际 %v", err)
	}
	rec, _ := h.Bridge.Reg.Get("wiring-once-1")
	if rec.Attempts != 1 {
		t.Fatalf("重复派发不得涨 Attempts（应 1），实际 %d", rec.Attempts)
	}

	// 上报也说它在跑 ⇒ 仍只算一次，且不新建条目/不改代。
	for i := 0; i < 2; i++ {
		if code, _ := doWiring(t, r, http.MethodPost, "/api/agents/node-a/report",
			`{"schema":"zerg/v1","running":["wiring-once-1"],"pending":[]}`); code != http.StatusOK {
			t.Fatalf("第 %d 次上报应 200，实际 %d", i+1, code)
		}
	}
	rec, _ = h.Bridge.Reg.Get("wiring-once-1")
	if rec.Attempts != 1 || rec.Status != bridge.StatusRunning {
		t.Fatalf("上报后仍应 attempts=1/running，实际 %+v", rec)
	}
	if got := h.Bridge.Reg.Len(); got != 1 {
		t.Fatalf("同一任务号重复上报不得新建条目（Len 应 1），实际 %d", got)
	}
}
