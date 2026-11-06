// chat_refine_wire_test.go — L9 接线面的验收（不调模型、不写记忆、不碰真机 state 目录）。
//
// 四条判据：
//  1. 9 轮不触发 / 10 轮触发（计数口径 = 库内 role='user' 且非摘要行）；
//  2. 注入的 runner 恰好被调一次，且落一行 chat_obs.jsonl（run_id 可对账、正文真的传进去了）；
//  3. runner panic 不会把调用方（AddMessage）打挂，也不会留下没释放的单飞；
//  4. 同一会话同时两次触发只跑一次（单飞），第二次数落一行 skipped_reason=in_flight。
package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// withRefineTestEnv — 每个用例独立的 state 目录 + 干净的 runner/单飞表（包级状态不互相污染）。
func withRefineTestEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	resetRefineFlightsForTest()
	SetRefineRunner(nil)
	t.Cleanup(func() {
		SetRefineRunner(nil)
		resetRefineFlightsForTest()
	})
	return dir
}

// addUserTurns — 走真实落库路径写 n 条 user 消息（触发点是 AddMessage 内部，不绕过它）。
func addUserTurns(t *testing.T, s *ChatStore, session string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := s.AddMessage(&Message{
			SessionID: session, Role: "user", Content: "第 " + fmt.Sprintf("%d", i+1) + " 句人话", Active: true,
			Timestamp: float64(time.Now().UnixNano()) / 1e9,
		}); err != nil {
			t.Fatalf("AddMessage(第 %d 条): %v", i+1, err)
		}
	}
}

// obsLines — 读 chat_obs.jsonl 里的行（文件还没出现 ⇒ 返回 nil）。
func obsLines(t *testing.T, dir string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "chat_obs.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("读 chat_obs.jsonl: %v", err)
	}
	var out []map[string]any
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("chat_obs.jsonl 行不是合法 JSON（%q）：%v", ln, err)
		}
		out = append(out, m)
	}
	return out
}

// waitObs — 等观测行达到 n 行（后台 goroutine 落盘需要时间；上限 3s，失败即红）。
// 不用固定 sleep：CI 慢机上一个 sleep 就能把正确实现判成红。
func waitObs(t *testing.T, dir string, n int) []map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got := obsLines(t, dir); len(got) >= n {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	return obsLines(t, dir)
}

// waitRefineIdle — 等单飞释放（证明 goroutine 正常收尾，不是靠 sleep 碰运气）。
func waitRefineIdle(t *testing.T, session string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !RefineInFlight(session) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("会话 %s 的回顾单飞 3s 内未释放（占位不放 = 该会话永久失效）", session)
}

// TestMaybeTriggerRefine_Threshold — 9 轮不触发 / 10 轮触发（走 AddMessage 真实落库路径）。
func TestMaybeTriggerRefine_Threshold(t *testing.T) {
	dir := withRefineTestEnv(t)
	store, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatalf("openTestStore: %v", err)
	}
	defer store.db.Close()

	var calls atomic.Int32
	SetRefineRunner(func(ctx context.Context, sessionID, transcript string) (RefineRun, error) {
		calls.Add(1)
		return RefineRun{RunID: "r-threshold"}, nil
	})

	// 纯判定面先钉边界（不依赖 goroutine 时序）。
	if MaybeTriggerRefine(context.Background(), "sess-th-9", 9, "x") {
		t.Fatalf("9 轮不应触发")
	}

	addUserTurns(t, store, "sess-th", 9)
	time.Sleep(150 * time.Millisecond) // 只给「不该发生的事」留出现窗口
	if got := calls.Load(); got != 0 {
		t.Fatalf("9 轮已触发 %d 次（期望 0）", got)
	}
	if lines := obsLines(t, dir); len(lines) != 0 {
		t.Fatalf("9 轮不应落任何回顾记录，实得 %d 行：%v", len(lines), lines)
	}

	addUserTurns(t, store, "sess-th", 1) // 第 10 轮
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && calls.Load() == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("第 10 轮应恰好触发 1 次，实得 %d", got)
	}
	waitObs(t, dir, 1)

	// 11 轮不应再触发（取模而不是「≥10」——否则第 11 轮会连发）。
	addUserTurns(t, store, "sess-th", 1)
	time.Sleep(150 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("第 11 轮不应再触发，累计 %d 次（期望 1）", got)
	}
}

// TestMaybeTriggerRefine_InjectedRunnerOnce — 假 runner 被调一次、正文到位、只落一行、字段可对账。
func TestMaybeTriggerRefine_InjectedRunnerOnce(t *testing.T) {
	dir := withRefineTestEnv(t)
	store, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatalf("openTestStore: %v", err)
	}
	defer store.db.Close()

	type seen struct {
		session    string
		transcript string
		canceled   bool
	}
	got := make(chan seen, 4)
	SetRefineRunner(func(ctx context.Context, sessionID, transcript string) (RefineRun, error) {
		got <- seen{session: sessionID, transcript: transcript, canceled: ctx.Err() != nil}
		return RefineRun{RunID: "run-fixed", TokensIn: 11, TokensOut: 7, WroteMemory: true}, nil
	})

	addUserTurns(t, store, "sess-once", 10)

	var s seen
	select {
	case s = <-got:
	case <-time.After(3 * time.Second):
		t.Fatalf("10 轮后 runner 未被调用")
	}
	if s.session != "sess-once" {
		t.Fatalf("runner 收到的会话不对：%q", s.session)
	}
	if !strings.Contains(s.transcript, "第 1 句人话") || !strings.Contains(s.transcript, "第 10 句人话") {
		t.Fatalf("正文应由落库消息拼成（含首尾），实得：%q", s.transcript)
	}
	if s.canceled {
		t.Fatalf("runner 拿到的 ctx 在启动时就被取消了")
	}

	lines := waitObs(t, dir, 1)
	waitRefineIdle(t, "sess-once")
	if len(lines) != 1 {
		t.Fatalf("应落 1 行回顾记录，实得 %d 行：%v", len(lines), lines)
	}
	rec := lines[0]
	if rec["kind"] != "refine" || rec["event_name"] != "refine_run" {
		t.Fatalf("观测流键不一致：%v", rec)
	}
	if rec["run_id"] != "run-fixed" || rec["session"] != "sess-once" {
		t.Fatalf("run_id/session 不对：%v", rec)
	}
	if rec["trigger"] != "user_turns:10" {
		t.Fatalf("trigger 应为 user_turns:10，实得 %v", rec["trigger"])
	}
	if rec["wrote_memory"] != true || rec["wrote_skill"] != false {
		t.Fatalf("wrote_* 应如实落盘：%v", rec)
	}
	if _, skipped := rec["skipped_reason"]; skipped {
		t.Fatalf("正常跑完不应带 skipped_reason：%v", rec)
	}

	// 再来 1 轮不应产生第二条记录（取模口径）。
	addUserTurns(t, store, "sess-once", 1)
	time.Sleep(150 * time.Millisecond)
	if n := len(obsLines(t, dir)); n != 1 {
		t.Fatalf("第 11 轮后又多了记录（共 %d 行）", n)
	}
}

// TestMaybeTriggerRefine_RunnerPanicDoesNotCrash — runner panic ⇒ 调用方照常返回，单飞释放，落 panic 证据。
func TestMaybeTriggerRefine_RunnerPanicDoesNotCrash(t *testing.T) {
	dir := withRefineTestEnv(t)
	store, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatalf("openTestStore: %v", err)
	}
	defer store.db.Close()

	SetRefineRunner(func(ctx context.Context, sessionID, transcript string) (RefineRun, error) {
		panic("runner 故意炸")
	})

	// 走到第 10 轮：AddMessage 必须正常返回（不 panic、不阻塞）。
	addUserTurns(t, store, "sess-panic", 10)

	lines := waitObs(t, dir, 1)
	waitRefineIdle(t, "sess-panic")
	if len(lines) != 1 {
		t.Fatalf("panic 应落 1 行证据，实得 %d 行：%v", len(lines), lines)
	}
	if lines[0]["skipped_reason"] != "panic" {
		t.Fatalf("panic 的证据行应带 skipped_reason=panic：%v", lines[0])
	}
	if lines[0]["run_id"] == "" || lines[0]["run_id"] == nil {
		t.Fatalf("panic 行也应带 run_id（可对账）：%v", lines[0])
	}

	// 崩过一次不能把该会话封死：下一轮仍能正常回顾。
	SetRefineRunner(func(ctx context.Context, sessionID, transcript string) (RefineRun, error) {
		return RefineRun{RunID: "after-panic"}, nil
	})
	addUserTurns(t, store, "sess-panic", 10) // 第 20 轮
	lines = waitObs(t, dir, 2)
	waitRefineIdle(t, "sess-panic")
	if len(lines) != 2 || lines[1]["run_id"] != "after-panic" {
		t.Fatalf("panic 后第 20 轮应能再跑一次：%v", lines)
	}
}

// TestMaybeTriggerRefine_SingleFlight — 同时两次触发只跑一次；第二次数落 in_flight 证据。
func TestMaybeTriggerRefine_SingleFlight(t *testing.T) {
	dir := withRefineTestEnv(t)

	var calls atomic.Int32
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	SetRefineRunner(func(ctx context.Context, sessionID, transcript string) (RefineRun, error) {
		calls.Add(1)
		entered <- struct{}{}
		<-release
		return RefineRun{RunID: "run-sf"}, nil
	})

	// 第一次触发（计数 10）⇒ 起 goroutine 并占住单飞。
	if !MaybeTriggerRefine(context.Background(), "sess-sf", 10, "正文") {
		t.Fatalf("首次触发应返回 true")
	}
	// 第二次同一会话 ⇒ 被单飞挡住，返回 false（不排队）。
	if MaybeTriggerRefine(context.Background(), "sess-sf", 10, "正文") {
		t.Fatalf("同会话在跑时应返回 false")
	}

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatalf("runner 未被调用")
	}
	time.Sleep(150 * time.Millisecond) // 给「误触发第二次」留出现窗口
	if got := calls.Load(); got != 1 {
		t.Fatalf("同时两次触发应只跑一次，实得 %d 次", got)
	}

	close(release)
	lines := waitObs(t, dir, 2) // in_flight 一行 + 正式一行
	waitRefineIdle(t, "sess-sf")
	if got := calls.Load(); got != 1 {
		t.Fatalf("收尾阶段 runner 被多调了：%d 次", got)
	}

	var inFlight, done int
	for _, rec := range lines {
		if rec["skipped_reason"] == "in_flight" {
			inFlight++
		} else if rec["run_id"] == "run-sf" {
			done++
		}
	}
	if inFlight != 1 || done != 1 {
		t.Fatalf("应各落 1 行（in_flight=%d done=%d），实得：%v", inFlight, done, lines)
	}
}
