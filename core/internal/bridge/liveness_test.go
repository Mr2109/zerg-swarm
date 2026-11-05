package bridge

// liveness_test.go —— ① 断线不丢任务 / ④ 心跳恢复即在线。
//
// 判定窗口用**注入时钟**造（30s 不真等 30s），判据是「任务态一字不动」+「日志行逐字」。

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClock —— 可推进的时钟（Monitor/Bridge 都吃它）。
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock(t *testing.T) *fakeClock {
	t.Helper()
	return &fakeClock{t: time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// logSink —— 收日志行（判逐字格式用）。
type logSink struct {
	mu    sync.Mutex
	lines []string
}

func (s *logSink) Add(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, line)
}

func (s *logSink) All() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.lines))
	copy(out, s.lines)
	return out
}

// has 判某条日志行是否**逐字**出现过（不给"包含"留口子：格式是本单的验收项）。
func (s *logSink) has(want string) bool {
	for _, l := range s.All() {
		if l == want {
			return true
		}
	}
	return false
}

// TestOffline30sKeepsTasksQueuedNotFailed —— ① 断线 30s ⇒ 排队中的任务仍 queued，
// 已派发的仍 running（在册、不丢），**没有任何一条被标 failed**。
func TestOffline30sKeepsTasksQueuedNotFailed(t *testing.T) {
	clk := newClock(t)
	sink := &logSink{}
	b := New(Config{OfflineAfter: 30 * time.Second, Now: clk.Now, Sink: sink.Add})

	b.Reg.Enqueue("task-queued")
	b.Reg.Enqueue("task-dispatched")
	if err := b.Reg.Dispatch("task-dispatched", "edge-node", clk.Now()); err != nil {
		t.Fatalf("首次派发应放行：%v", err)
	}

	b.Heartbeat("edge-node") // 断线前最后一拍
	clk.Advance(30 * time.Second)
	evs := b.Sweep()

	if len(evs) != 1 || evs[0].Kind != EventOffline || evs[0].Machine != "edge-node" {
		t.Fatalf("30s 应判离线一条：%+v", evs)
	}
	if !sink.has("🔌 bridge 断开 edge-node 已 30s") {
		t.Fatalf("断开日志行不对：%q", sink.All())
	}
	if got := b.Mon.State("edge-node", clk.Now()); got != LinkOffline {
		t.Fatalf("链路态应为 offline，实得 %s", got)
	}

	// ① 的核心：断线**不碰任务**。
	if r, _ := b.Reg.Get("task-queued"); r.Status != StatusQueued {
		t.Fatalf("排队中的任务被断线改掉了：%s（断线 ≠ 失败）", r.Status)
	}
	if r, _ := b.Reg.Get("task-dispatched"); r.Status != StatusRunning {
		t.Fatalf("已派发的任务被断线改掉了：%s（在册、不许丢）", r.Status)
	}
	if b.Reg.Len() != 2 {
		t.Fatalf("断线丢了任务：册内 %d 条（应为 2）", b.Reg.Len())
	}
	// 状态闭集里没有 failed —— 断线在结构上无法产生失败判定。
	for _, r := range b.Reg.Snapshot("") {
		if r.Status == "failed" {
			t.Fatalf("断线把 %s 标成了 failed（铁律：离线 ≠ 失败）", r.ID)
		}
	}
}

// TestOfflineWindowIsConfigurable —— X 可配：5s 档在 5s 判离线、4s 不判。
func TestOfflineWindowIsConfigurable(t *testing.T) {
	env := func(k string) string {
		if k == EnvOfflineAfter {
			return "5"
		}
		return ""
	}
	cfg := ConfigFromEnv(env)
	if cfg.OfflineAfter != 5*time.Second || cfg.Note != "" {
		t.Fatalf("环境值 5 应被采纳：%+v", cfg)
	}

	clk := newClock(t)
	m := NewMonitor(Config{OfflineAfter: cfg.OfflineAfter, Now: clk.Now, Sink: func(string) {}})
	m.Beat("edge-node", clk.Now())
	clk.Advance(4 * time.Second)
	if evs := m.Sweep(clk.Now()); len(evs) != 0 {
		t.Fatalf("4s 不该判离线（窗口 5s）：%+v", evs)
	}
	clk.Advance(time.Second)
	if evs := m.Sweep(clk.Now()); len(evs) != 1 {
		t.Fatalf("5s 应判离线：%+v", evs)
	}
}

// TestOfflineWindowRejectsGarbageEnv —— 环境值非法 ⇒ 回落默认**并留说明**（✗ 静默改语义）。
func TestOfflineWindowRejectsGarbageEnv(t *testing.T) {
	for _, raw := range []string{"abc", "0", "-3", "30s"} {
		cfg := ConfigFromEnv(func(k string) string {
			if k == EnvOfflineAfter {
				return raw
			}
			return ""
		})
		if cfg.OfflineAfter != DefaultOfflineAfter {
			t.Fatalf("%q 应回落默认 %v，实得 %v", raw, DefaultOfflineAfter, cfg.OfflineAfter)
		}
		if !strings.Contains(cfg.Note, EnvOfflineAfter) {
			t.Fatalf("%q 被拒时必须点名旋钮，实得 %q", raw, cfg.Note)
		}
	}
}

// TestHeartbeatResumeGoesOnlineWithoutManualStep —— ④ 心跳恢复即在线，无人工动作。
func TestHeartbeatResumeGoesOnlineWithoutManualStep(t *testing.T) {
	clk := newClock(t)
	sink := &logSink{}
	b := New(Config{OfflineAfter: 30 * time.Second, Now: clk.Now, Sink: sink.Add})

	b.Heartbeat("edge-node")
	clk.Advance(45 * time.Second)
	b.Sweep()
	if b.Mon.State("edge-node", clk.Now()) != LinkOffline {
		t.Fatal("前置：应已判离线")
	}

	ev, ok := b.Heartbeat("edge-node") // 只有这一拍，没有任何"人工放行"入口
	if !ok || ev.Kind != EventOnline {
		t.Fatalf("心跳恢复应产生 online 迁移：%+v ok=%v", ev, ok)
	}
	if got := b.Mon.State("edge-node", clk.Now()); got != LinkOnline {
		t.Fatalf("心跳恢复后应在线，实得 %s", got)
	}
	if !sink.has("🔗 bridge 心跳恢复 edge-node 已 45s") {
		t.Fatalf("心跳恢复行不对：%q", sink.All())
	}
}

// TestOfflineLoggedOncePerOutage —— 一次断线只报一次（重连前不刷屏）。
func TestOfflineLoggedOncePerOutage(t *testing.T) {
	clk := newClock(t)
	sink := &logSink{}
	m := NewMonitor(Config{OfflineAfter: 10 * time.Second, Now: clk.Now, Sink: sink.Add})
	m.Beat("edge-node", clk.Now())
	clk.Advance(10 * time.Second)
	m.Sweep(clk.Now())
	clk.Advance(10 * time.Second)
	if evs := m.Sweep(clk.Now()); len(evs) != 0 {
		t.Fatalf("同一轮断线不该重复报：%+v", evs)
	}
	n := 0
	for _, l := range sink.All() {
		if strings.HasPrefix(l, "🔌 bridge 断开") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("断开行应恰好 1 条，实得 %d：%q", n, sink.All())
	}
}

// TestUnknownMachineIsNotOffline —— 从没心跳过 ⇒ unknown（缺 ≠ 离线）。
func TestUnknownMachineIsNotOffline(t *testing.T) {
	clk := newClock(t)
	m := NewMonitor(Config{OfflineAfter: time.Second, Now: clk.Now, Sink: func(string) {}})
	if got := m.State("never-seen", clk.Now()); got != LinkUnknown {
		t.Fatalf("没心跳过的机器应是 unknown（缺 ≠ 离线），实得 %s", got)
	}
	if evs := m.Sweep(clk.Now()); len(evs) != 0 {
		t.Fatalf("不该替没心跳的机器造离线事件：%+v", evs)
	}
}
