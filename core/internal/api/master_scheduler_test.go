package api

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// isolateTaskRoot 测试隔离: 把任务目录根切到 t.TempDir()。
// 任务目录根（默认 /tmp/zerg-tasks，产品侧经 statepath.TaskRoot() 读 ZERG_TASK_ROOT 可覆盖）——
// 测试若用固定 ID 建任务（如 t1 / task-flow-test-1 / task-review-test-1），任务目录会落到真机共享根，
// 与真机在跑的任务互相污染、遗留垃圾、排查时难分真假（待修补 #36——#35 同族第三处）。
// t.Setenv 在用例结束后自动严格恢复原值（不依赖手写 defer）。
func isolateTaskRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_TASK_ROOT", dir)
	return dir
}

// isolateTasksFile 测试隔离: 把包级 tasksFile 切到 t.TempDir() 下的临时文件。
// tasksFile 是主控调度器的持久化文件（默认指向真机 /tmp/zerg-tasks.json）——
// 测试若不解耦，构造 MasterScheduler（loadPersistedHistory 读）或任何落盘路径
// （saveTasksLocked 写）都会读写真机主控在用的同一文件，与真机任务互相污染（待修补 #35）。
// 返回临时路径；t.Cleanup 在用例结束后严格恢复原值（不依赖手写 defer 防漏）。
func isolateTasksFile(t *testing.T) string {
	t.Helper()
	old := tasksFile
	p := filepath.Join(t.TempDir(), "zerg-tasks-test.json")
	tasksFile = p
	t.Cleanup(func() { tasksFile = old })
	return p
}

// TestMain 包级（进程级）隔离兜底 —— 2026-09-18 修 /tmp 硬编码缺陷配套。
//
// 背景：tasks_persist.go 原写死 /tmp/zerg-tasks.json；默认落点改走统一状态目录后，
// 落点变成 ~/.zerg/state/zerg-tasks.json —— 而**真机生产主控正在读同一份文件**。
// isolateTasksFile 是「用例级」隔离，挡不住两类真实泄漏：
//   - 未调用 isolateTasksFile 的用例（构造 MasterScheduler / 触发 saveTasksLocked）；
//   - t.Cleanup 恢复默认值**之后**才写盘的后台循环（recoverWaiting/dispatch/自动重跑）——
//     实测 review 用例在 cleanup 后仍写出真机状态文件（此前写的是真机 /tmp/zerg-tasks.json）。
//
// 两类泄漏都会：① 覆盖真机主控的任务历史；② 让同一次/下一次跑的用例读回假历史（时红时绿）。
// 故在测试进程启动时把状态目录与旧路径都指到临时目录：整包测试绝不碰真机状态文件、
// 也绝不碰真机 /tmp/zerg-tasks.json（待修补 #35 的进程级兜底）。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "zerg-api-test-state")
	if err != nil {
		fmt.Fprintf(os.Stderr, "测试隔离目录创建失败: %v\n", err)
		os.Exit(1)
	}
	// os.Setenv（不是 t.Setenv）：TestMain 无 *testing.T，且必须覆盖整包。
	// 用例内仍可用 t.Setenv 覆盖（结束后自动恢复到这里的值）。
	_ = os.Setenv("ZERG_STATE_DIR", dir)
	// Linux CI: 测试把 HOME 指临时目录 ⇒ go mod cache 落 TempDir 且目录只读，TempDir 清理 unlinkat 失败。
	// -modcacherw 让模块缓存目录保持可写（只影响测试进程里的 go 命令）。
	if os.Getenv("GOFLAGS") == "" {
		_ = os.Setenv("GOFLAGS", "-modcacherw")
	} else {
		_ = os.Setenv("GOFLAGS", os.Getenv("GOFLAGS")+" -modcacherw")
	}
	// 用例把 HOME 指到 t.TempDir()；若 GOMODCACHE/GOCACHE 跟着 HOME 走，每个用例步末 `go build ./...`
	// 都要重新拉/编一遍（CI 每条约 50s ⇒ 整包 10m 超时）。这里把两个缓存钉死在进程启动时的共享绝对路径。
	for _, key := range []string{"GOMODCACHE", "GOCACHE"} {
		if out, err := exec.Command("go", "env", key).Output(); err == nil {
			if v := strings.TrimSpace(string(out)); v != "" {
				_ = os.Setenv(key, v)
			}
		}
	}
	legacyTasksFile = filepath.Join(dir, "legacy-zerg-tasks.json") // 不存在 ⇒ 用例不会读真机 /tmp
	// GAP-20261209-15：生产要求「没有任务级工作树就拒跑」；单测直接调 runTaskSteps、不带树
	// ⇒ 这里置 false（只影响测试进程，运行时恒 true）。
	stepRequireWorktree = false
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// ============ 测试时序稳健性辅助（测试专用——绝不改产品代码） ============
//
// 背景: 旧用例在固定 time.Sleep(100ms) 后立即断言「队空 + running 空」。
// 本机整链（1 次执行 + 3 次验证不过重跑 = 4 轮，Mr2109的设计不得删）实测约 37ms——100ms 够；
// 但慢机/CI 约 130ms——100ms 时第 4 轮还在跑——断言断的是「机器快慢」不是逻辑——
// 同一提交在 CI 上时红时绿。
// 改为「上限内轮询到静止」: 达到即通过；超时失败并打印当时真实状态（queue/running/任务态）供 CI 诊断。
// 断言口径一字不改（仍要求队空 + running 空），只是不再假设固定时长够快——不 skip、不放宽、不加 sleep 了事。

const (
	// schedIdleLimit 轮询上限（慢机/忙机 CI 也有充足余量——本机整链约 37ms，正常路径几乎不等待）
	schedIdleLimit = 5 * time.Second
	// schedIdlePoll 轮询间隔（小——正常路径只轮询十余次）
	schedIdlePoll = 5 * time.Millisecond
)

// schedSnapshot 调度器状态快照（轮询判定 + 超时诊断用——全部持锁读——-race 干净）
type schedSnapshot struct {
	queueLen   int
	runningLen int
	runningIDs []string
	taskStatus string
}

// read 持锁取快照（与调度器 goroutine 的字段写入互斥）
func (sn *schedSnapshot) read(s *MasterScheduler, task *Task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sn.queueLen = len(s.queue)
	sn.runningLen = len(s.running)
	sn.runningIDs = sn.runningIDs[:0]
	for id := range s.running {
		sn.runningIDs = append(sn.runningIDs, id)
	}
	sort.Strings(sn.runningIDs) // 稳定输出（诊断/日志可比对）
	if task != nil {
		sn.taskStatus = task.Status
	}
}

// idle 静止判定: 队空 + running 空（与旧断言同口径）
func (sn schedSnapshot) idle() bool { return sn.queueLen == 0 && sn.runningLen == 0 }

func (sn schedSnapshot) String() string {
	status := sn.taskStatus
	if status == "" {
		status = "<unknown>"
	}
	return fmt.Sprintf("queue=%d running=%d %v task_status=%q",
		sn.queueLen, sn.runningLen, sn.runningIDs, status)
}

// isTerminalTaskStatus 任务终态（done/failed）——确认任务真跑完而非停在中间态
func isTerminalTaskStatus(status string) bool {
	return status == "done" || status == "failed"
}

// waitSchedulerIdle 上限内轮询到静止: 队空 + running 空 +（给了 task 时）任务已达终态。
// 达到 → 返回最终快照 true；超时 → 返回最后一次快照 false（调用方打印——CI 上可诊断根因）。
// 返回轮询次数便于报告「正常路径几乎不等待」。
func waitSchedulerIdle(s *MasterScheduler, task *Task) (sn schedSnapshot, ok bool, polls int) {
	deadline := time.Now().Add(schedIdleLimit)
	for {
		polls++
		sn.read(s, task)
		if sn.idle() && (task == nil || isTerminalTaskStatus(sn.taskStatus)) {
			return sn, true, polls
		}
		if !time.Now().Before(deadline) {
			return sn, false, polls
		}
		time.Sleep(schedIdlePoll)
	}
}

// TestMasterScheduler_Priority — 外部任务优先（高优先级先出队）
func TestMasterScheduler_Priority(t *testing.T) {
	q := TaskQueue{}
	q = append(q, &Task{ID: "internal-1", Priority: PriorityInternal})
	q = append(q, &Task{ID: "external-1", Priority: PriorityExternal})
	q = append(q, &Task{ID: "internal-2", Priority: PriorityInternal})

	// 手动用 heap 验证（不启动 goroutine——只看队列顺序）
	// 这里直接用 heap 逻辑验证 Less
	if !q.Less(1, 0) {
		t.Fatal("外部任务应优先于内部任务（PriorityExternal > PriorityInternal）")
	}
	t.Log("✅ 外部任务优先级高于内部任务")
}

// TestMasterScheduler_SubmitAndQueue — 提交任务（echo 快速完成——验证状态流转不崩）
func TestMasterScheduler_SubmitAndQueue(t *testing.T) {
	// 本用例验老进程分支语义 ⇒ 用逃生门退回（默认已改走对话执行器）
	t.Setenv("ZERG_TASK_EXEC", "process")
	// v2.5.6 2026-08-28 测试隔离: 主控在跑会写 /tmp/zerg-tasks.json——测试切到临时文件（防恢复真实任务干扰）
	// 待修补 #35: 统一走 isolateTasksFile（t.Cleanup 严格恢复）——不用手写 defer
	isolateTasksFile(t)
	isolateTaskRoot(t)
	s := NewMasterScheduler("/bin/echo", 2) // 用 echo（不真跑 CA——测试流程）
	task := &Task{ID: "t1", Description: "test", Priority: PriorityInternal}
	s.Submit(task)
	// 时序稳健（2026-09-13 修）: 原为固定 time.Sleep(100ms) + 立即断言——
	// 慢机/CI 上整链（4 轮）>100ms 时第 4 轮仍在跑 → 误判失败（断时序非逻辑）。
	// 改为上限内轮询到静止: 队空 + running 空 + 任务达终态；超时打印当时真实状态。
	sn, ok, polls := waitSchedulerIdle(s, task)
	if !ok {
		t.Fatalf("scheduler did not become idle within %s (polled %d time(s) every %s) — actual state: %s",
			schedIdleLimit, polls, schedIdlePoll, sn)
	}
	t.Logf("scheduler idle after %d poll(s) every %s (limit %s): %s", polls, schedIdlePoll, schedIdleLimit, sn)
	if s.QueueLen() != 0 {
		t.Fatalf("echo 任务应快速完成——队列应空（实际 %d）", s.QueueLen())
	}
	if len(s.running) != 0 {
		t.Fatal("任务完成后 running 应清空")
	}
	t.Log("✅ 任务提交→派发→完成流程跑通（状态流转正常）")
}

// TestMasterScheduler_ConcurrentLimit — 并发限制（maxConcurrent）
func TestMasterScheduler_ConcurrentLimit(t *testing.T) {
	t.Setenv("ZERG_TASK_EXEC", "process")
	// 测试隔离（同 SubmitAndQueue）: 持久化文件切临时目录——不写/不读真机 /tmp/zerg-tasks.json
	isolateTasksFile(t)
	isolateTaskRoot(t)
	s := NewMasterScheduler("/bin/echo", 1) // 单槽
	task := &Task{ID: "t1", Description: "test1", Priority: PriorityInternal}
	s.Submit(task)
	// 时序稳健（2026-09-13 修）: 原为固定 time.Sleep(100ms) + 立即断言（旧断言 QueueLen() < 0 恒真，
	// 不构成断言）——现改为上限内轮询到静止后断言单槽任务确实跑完。慢机/CI 不再误判。
	sn, ok, polls := waitSchedulerIdle(s, task)
	if !ok {
		t.Fatalf("scheduler did not become idle within %s (polled %d time(s) every %s) — actual state: %s",
			schedIdleLimit, polls, schedIdlePoll, sn)
	}
	t.Logf("scheduler idle after %d poll(s) every %s (limit %s): %s", polls, schedIdlePoll, schedIdleLimit, sn)
	// 单槽串行: 任务跑完（含重跑）后队空 + running 空
	if s.QueueLen() != 0 {
		t.Fatalf("单槽任务应跑完——队列应空（实际 %d）", s.QueueLen())
	}
	if len(s.running) != 0 {
		t.Fatal("任务完成后 running 应清空")
	}
	t.Log("✅ 并发限制逻辑跑通（单槽——任务串行）")
}

// TestMasterScheduler_Pause — 外部任务提交——内部任务挂起重新入队（外部优先执行）
func TestMasterScheduler_Pause(t *testing.T) {
	// 待修补 #35: 构造 MasterScheduler 会 loadPersistedHistory 读 tasksFile——
	// 切临时文件，防真机 /tmp/zerg-tasks.json 的真实任务被恢复入队干扰本用例
	isolateTasksFile(t)
	isolateTaskRoot(t)
	s := NewMasterScheduler("/bin/echo", 2)
	t.Cleanup(s.Close) // GAP-20261205-05：先停常驻协程再删 TempDir
	// 2026-09-05 修: 清全局持久化残留（其他测试/真实运行写 /tmp/zerg-tasks.json——
	// NewMasterScheduler 恢复旧任务入队致 QueueLen 断言污染）——再清一次本测试入队的
	defer func() {
		s.mu.Lock()
		s.queue = s.queue[:0]
		s.mu.Unlock()
	}()
	s.mu.Lock()
	s.queue = s.queue[:0] // 清恢复入队的旧任务——只测 pause 逻辑
	s.mu.Unlock()
	// 直接构造 running 状态（不真跑——验证 pauseInternalsLocked 逻辑）
	internal := &Task{ID: "internal-1", Description: "进化", Priority: PriorityInternal, Status: "running"}
	s.running[internal.ID] = internal

	s.mu.Lock()
	s.pauseInternalsLocked() // 模拟外部提交触发
	s.mu.Unlock()

	if internal.Status != "queued" {
		t.Fatalf("内部任务应重新入队（queued）——实际 %s", internal.Status)
	}
	if _, ok := s.running[internal.ID]; ok {
		t.Fatal("内部任务应从 running 移除（挂起）")
	}
	if s.QueueLen() != 1 {
		t.Fatalf("内部任务应在队列（等待恢复）——实际 %d", s.QueueLen())
	}
	t.Log("✅ 外部任务提交——内部任务挂起重新入队（外部完恢复续接）")
}

// TestSanitizeID — 任务 ID 清洗（git 分支名合法）
func TestSanitizeID(t *testing.T) {
	if got := sanitizeID("task-1787033215947143000"); got != "task-1787033215947143000" {
		t.Fatalf("正常 ID 应保留——实际 %s", got)
	}
	if got := sanitizeID("task/foo:bar"); got != "task-foo-bar" {
		t.Fatalf("非法字符应替换——实际 %s", got)
	}
	t.Log("✅ 任务 ID 清洗正常（git 分支名合法）")
}

// TestMasterScheduler_SessionID — 复合任务（有 session_id）走 runChatTask 而非进程分支。
func TestMasterScheduler_SessionID(t *testing.T) {
	isolateTasksFile(t)
	isolateTaskRoot(t)
	s := NewMasterScheduler("/bin/echo", 2)
	t.Cleanup(s.Close) // GAP-20261205-05：先停常驻协程再删 TempDir
	task := &Task{ID: "t1", Description: "test", Priority: PriorityInternal, SessionID: "sess-1"}
	s.runTask(task)
	// T3a/T3e 后：runChatTask 建会话并置 running；本用例未注 ChatInfer ⇒ 走「无推理端 ⇒ failed」分支。
	// 语义要守的是「不进进程分支」（态不再是 queued），而非具体终态。
	if task.Status == "queued" || task.Status == "" {
		t.Fatalf("有 session_id 的任务应走 runChatTask（不得仍为 queued）——实际 %s", task.Status)
	}
	t.Log("✅ 有 session_id 的任务不进进程分支（走 runChatTask）")
}

// TestChatTaskAdmissible_SlotFull — 会话槽位满：会话任务不可派发，非会话任务可派发。
func TestChatTaskAdmissible_SlotFull(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	t.Cleanup(s.Close) // GAP-20261205-05：先停常驻协程再删 TempDir
	s.chatMaxConcurrent = 1
	s.chatInflight = 1

	sessionTask := &Task{ID: "s1", SessionID: "sess-1"}
	plainTask := &Task{ID: "p1"}

	if s.chatTaskAdmissible(sessionTask) {
		t.Fatal("槽位满时会话任务应不可派发")
	}
	if !s.chatTaskAdmissible(plainTask) {
		t.Fatal("槽位满时非会话任务应可派发")
	}
	t.Log("✅ 槽位满：会话任务 false、非会话任务 true")
}

// TestChatTaskAdmissible_SlotFree — 会话槽位空闲：会话任务可派发。
func TestChatTaskAdmissible_SlotFree(t *testing.T) {
	s := NewMasterScheduler("/bin/echo", 2)
	t.Cleanup(s.Close) // GAP-20261205-05：先停常驻协程再删 TempDir
	s.chatInflight = 0

	sessionTask := &Task{ID: "s1", SessionID: "sess-1"}

	if !s.chatTaskAdmissible(sessionTask) {
		t.Fatal("槽位空闲时会话任务应可派发")
	}
	t.Log("✅ 槽位空闲：会话任务 true")
}

// TestMasterScheduler_PartialExit — agent 退码 3（exitPartial：只跑子集且子集全绿）应判"待续"（waiting_retry），
// 不是 failed；且 retry_count 不增（Mr2109 2026-11-16）。
func TestMasterScheduler_PartialExit(t *testing.T) {
	t.Setenv("ZERG_TASK_EXEC", "process")
	isolateTasksFile(t)
	isolateTaskRoot(t)

	// 构造一个退出码 3 的可执行脚本（模拟 exitPartial）
	dir := t.TempDir()
	script := filepath.Join(dir, "exit3.sh")
	src := "#!/bin/sh\nexit 3\n"
	if err := os.WriteFile(script, []byte(src), 0o755); err != nil {
		t.Fatalf("写退出脚本: %v", err)
	}
	s := NewMasterScheduler(script, 2)
	t.Cleanup(s.Close) // GAP-20261205-05：先停常驻协程再删 TempDir

	task := &Task{ID: "partial-1", Description: "run subset"}
	s.runTask(task)

	if task.Status == "failed" {
		t.Fatalf("退码 3（exitPartial）不应判 failed——实际 %s", task.Status)
	}
	if task.Status == "done" {
		t.Fatalf("退码 3（exitPartial）应判待续（waiting_retry）非 done——实际 %s", task.Status)
	}
	if task.Status != "waiting_retry" {
		t.Fatalf("退码 3（exitPartial）应判 waiting_retry——实际 %s", task.Status)
	}
	if task.RetryCount != 0 {
		t.Fatalf("退码 3（exitPartial）不应增 retry_count——实际 %d", task.RetryCount)
	}
	t.Log("✅ 退码 3（exitPartial）⇒ 待续（waiting_retry），retry_count 不增")
}
