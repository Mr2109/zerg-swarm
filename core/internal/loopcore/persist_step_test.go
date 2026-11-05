package loopcore_test

// persist_step_test.go — 压缩·12 方案 B（loop 逐条落库）四组实测。
//
// ① 逐步落库：每完成一条消息（assistant 工具调用 / tool 结果）立刻落一行，
//    步骤号 1 起连续、顺序与 loop 内消息顺序一致、正文原样（不裁剪）。
// ② 中途 kill：子进程真 SIGKILL（不是超时/不是优雅退出）⇒ 已落步骤在盘上；
//    重启（**新进程**）能读回前 N 步。
// ③ ZERG_LOOP_PERSIST=off：零落库调用，run 轨迹与「无钩子（批量口径）」逐字节一致。
// ④ 落库失败：重试一次；仍失败 ⇒ 整轮失败并报错（ExitKind=persist_failed，绝不静默吞）。
//
// 说明：内核只负责「何时落、落什么、失败怎么办」，落库实现由调用方注入（api 侧写 chat store）。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/chat"
	"github.com/Mr2109/zerg-swarm/core/internal/loopcore"
)

// scriptedInfer — 按脚本发响应；脚本用尽 ⇒ 交结论（自然终止）。
func scriptedInfer(t *testing.T, script []*loopcore.Response) loopcore.Infer {
	t.Helper()
	var mu sync.Mutex
	i := 0
	return func(ctx context.Context, model, sysPrompt string, msgs []map[string]any,
		onDelta func(deltaType, text string), tools []map[string]any) (*loopcore.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		if i >= len(script) {
			return &loopcore.Response{Content: "done", Finish: "stop"}, nil
		}
		r := script[i]
		i++
		return r, nil
	}
}

// toolRound — 一轮只发一次工具调用（args 各不相同，避开重复/空参数守卫）。
func toolRound(id, name string, args map[string]any) *loopcore.Response {
	return &loopcore.Response{ToolCalls: []loopcore.ToolCall{{ID: id, Name: name, Args: args, RawArgs: `{}`}}}
}

// runLoop — 走真内核；persist 为 nil ⇒ 没有逐步落库钩子。
func runLoop(t *testing.T, infer loopcore.Infer, persist func(loopcore.PersistRecord) error, execN *int) *loopcore.Result {
	t.Helper()
	return loopcore.Run(context.Background(),
		loopcore.Config{MaxRounds: 6}, "m", "sys",
		[]map[string]any{{"role": "user", "content": "跑一步"}},
		loopcore.Deps{
			Infer: infer,
			Exec: func(ctx context.Context, name string, args map[string]any) (string, string, error) {
				if execN != nil {
					*execN = *execN + 1
				}
				return "rc=0", "5ms", nil
			},
			PersistMsg: persist,
		})
}

// ── ① 逐步落库：一条消息一步，步骤号连续且顺序对 ─────────────────────────
func TestPersistStepPerMessageOrdered(t *testing.T) {
	t.Setenv("ZERG_LOOP_PERSIST", "") // 空 = 默认开

	var mu sync.Mutex
	var recs []loopcore.PersistRecord
	infer := scriptedInfer(t, []*loopcore.Response{
		toolRound("c1", "code_show", map[string]any{"path": "a.go"}),
		toolRound("c2", "code_show", map[string]any{"path": "b.go"}),
	})
	res := runLoop(t, infer, func(rec loopcore.PersistRecord) error {
		mu.Lock()
		defer mu.Unlock()
		recs = append(recs, rec)
		return nil
	}, nil)
	if res.Err != "" {
		t.Fatalf("逐步落库成功时不该报错: %s", res.Err)
	}

	// 2 次工具调用 ⇒ 4 条消息（assistant 调用 + tool 结果 各一条）
	if len(recs) != 4 {
		t.Fatalf("2 次工具调用应落 4 行（assistant/tool 各一），实际 %d 行: %+v", len(recs), recs)
	}
	wantRoles := []string{"assistant", "tool", "assistant", "tool"}
	wantRounds := []int{1, 1, 2, 2}
	for i, rec := range recs {
		if rec.Step != i+1 {
			t.Fatalf("第 %d 行的步骤号应为 %d（1 起连续），实际 %d", i, i+1, rec.Step)
		}
		if rec.Role != wantRoles[i] {
			t.Fatalf("第 %d 行角色应为 %s，实际 %s（顺序错了）", i, wantRoles[i], rec.Role)
		}
		if rec.Round != wantRounds[i] {
			t.Fatalf("第 %d 行轮次应为 %d，实际 %d", i, wantRounds[i], rec.Round)
		}
		if rec.Content == "" {
			t.Fatalf("第 %d 行正文为空（存储面必须存原文）", i)
		}
	}
	// 原文：tool 行必须是 loop 交给模型的同一发（含工具名与 rc=0，不裁剪）
	if !strings.Contains(recs[1].Content, "<tool_response>") || !strings.Contains(recs[1].Content, "rc=0") {
		t.Fatalf("tool 行不是原文: %q", recs[1].Content)
	}
	if _, ok := recs[1].Meta["tool_call_id"]; !ok {
		t.Fatalf("tool 行缺 tool_call_id 元数据: %+v", recs[1].Meta)
	}
	steps := make([]int, len(recs))
	rtmp := make([]string, len(recs))
	for i, r := range recs {
		steps[i], rtmp[i] = r.Step, r.Role
	}
	t.Logf("实测：%d 次工具调用 ⇒ 落库 %d 行 · step=%v · role=%v", len(recs)/2, len(recs), steps, rtmp)
}

// ── ② 中途 kill：真 SIGKILL ⇒ 已落步骤留在**真 SQLite 库**里，新进程能读回 ──
const (
	crashChildEnv = "ZERG_PERSIST_CRASH_CHILD"
	crashDBEnv    = "ZERG_PERSIST_CRASH_DB"
	crashSIDFile  = "ZERG_PERSIST_CRASH_SID_FILE"
)

// TestPersistCrashChild — 父测试专用子进程。
//
//	run  = 用**真 chat store**（messages 表）逐步落库，第 2 步落完后真 SIGKILL（无 defer/无收尾）
//	read = **新进程**重新打开同一个库，按 id 顺序读回步骤号
func TestPersistCrashChild(t *testing.T) {
	mode := os.Getenv(crashChildEnv)
	dbPath := os.Getenv(crashDBEnv)
	if mode == "" || dbPath == "" {
		t.Skip("仅为 TestPersistCrashKilledProcessKeepsLandedSteps 的子进程")
	}
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("打开真库失败: %v", err)
	}
	defer st.Close()

	if mode == "read" {
		raw, err := os.ReadFile(os.Getenv(crashSIDFile))
		if err != nil {
			t.Fatalf("读会话 id 失败: %v", err)
		}
		msgs, err := st.ListMessages(strings.TrimSpace(string(raw)))
		if err != nil {
			t.Fatalf("重启读库失败: %v", err)
		}
		got := make([]string, 0, len(msgs))
		for _, m := range msgs {
			got = append(got, fmt.Sprintf("%d:%s", m.StepIndex, m.Role))
		}
		fmt.Printf("RECOVERED_STEPS=%s\n", strings.Join(got, ","))
		return
	}

	se, err := st.CreateSession("m", "desktop", "", "逐条落库 crash 实测")
	if err != nil {
		t.Fatalf("建会话失败: %v", err)
	}
	if err := os.WriteFile(os.Getenv(crashSIDFile), []byte(se.ID), 0o644); err != nil {
		t.Fatalf("写会话 id 失败: %v", err)
	}
	persist := func(rec loopcore.PersistRecord) error {
		// 真落库（AddMessage 内部 commit 后才返回）⇒ 下一步 SIGKILL 不影响已提交的行
		if _, err := st.AddMessage(&chat.Message{
			SessionID: se.ID, Role: rec.Role, Content: rec.Content,
			Model: "m", Active: true, StepIndex: rec.Step, Timestamp: float64(time.Now().Unix()),
		}); err != nil {
			return err
		}
		if rec.Step == 2 { // 第 2 步刚落完 ⇒ 模拟进程被杀
			if err := syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
				return err
			}
			time.Sleep(time.Second) // 正常不会走到（SIGKILL 立即生效）
		}
		return nil
	}
	infer := scriptedInfer(t, []*loopcore.Response{
		toolRound("c1", "code_show", map[string]any{"path": "a.go"}),
		toolRound("c2", "code_show", map[string]any{"path": "b.go"}),
	})
	runLoop(t, infer, persist, nil)
	t.Fatalf("子进程本应在第 2 步后被 SIGKILL")
}

func TestPersistCrashKilledProcessKeepsLandedSteps(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "chat.db")
	sidFile := filepath.Join(dir, "sid.txt")

	cmd := exec.Command(os.Args[0], "-test.run=^TestPersistCrashChild$", "-test.v")
	cmd.Env = append(os.Environ(),
		crashChildEnv+"=run", crashDBEnv+"="+dbPath, crashSIDFile+"="+sidFile,
		"ZERG_CHAT_DB_PATH="+dbPath, "ZERG_LOOP_PERSIST=")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("子进程应被 SIGKILL（非零退出）；输出=%s", out)
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) || !strings.Contains(ee.String(), "killed") {
		t.Fatalf("子进程不是被 SIGKILL 杀的（模拟不成立）: %v；输出=%s", err, out)
	}

	// 父进程**另开**真库读：已提交的步骤必须都在
	raw, err := os.ReadFile(sidFile)
	if err != nil {
		t.Fatalf("读会话 id 失败: %v", err)
	}
	sid := strings.TrimSpace(string(raw))
	t.Setenv("ZERG_CHAT_DB_PATH", dbPath)
	st, err := chat.OpenChatStore()
	if err != nil {
		t.Fatalf("父进程读库失败: %v", err)
	}
	defer st.Close()
	msgs, err := st.ListMessages(sid)
	if err != nil {
		t.Fatalf("读会被 kill 的会话失败: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("被 kill 前应已落 2 行，库里实际 %d 行（崩溃丢步）", len(msgs))
	}
	if msgs[0].StepIndex != 1 || msgs[1].StepIndex != 2 {
		t.Fatalf("已落步骤号应为 1,2，实际 %d,%d", msgs[0].StepIndex, msgs[1].StepIndex)
	}
	if msgs[0].Role != "assistant" || msgs[1].Role != "tool" {
		t.Fatalf("已落角色应为 assistant,tool，实际 %s,%s", msgs[0].Role, msgs[1].Role)
	}
	if !strings.Contains(msgs[1].Content, "<tool_response>") {
		t.Fatalf("已落行不是原文: %q", msgs[1].Content)
	}

	// 重启：**新进程**从同一个库读回（不是内存/不是同一进程变量）
	rd := exec.Command(os.Args[0], "-test.run=^TestPersistCrashChild$", "-test.v")
	rd.Env = append(os.Environ(),
		crashChildEnv+"=read", crashDBEnv+"="+dbPath, crashSIDFile+"="+sidFile,
		"ZERG_CHAT_DB_PATH="+dbPath)
	out2, err2 := rd.CombinedOutput()
	if err2 != nil {
		t.Fatalf("重启读回失败: %v；输出=%s", err2, out2)
	}
	if !strings.Contains(string(out2), "RECOVERED_STEPS=1:assistant,2:tool") {
		t.Fatalf("重启后应读回前 2 步，实际输出=%s", out2)
	}
	t.Logf("实测：SIGKILL 后库里 %d 行（step=%d,%d · role=%s,%s）；重启新进程读回 RECOVERED_STEPS=1:assistant,2:tool",
		len(msgs), msgs[0].StepIndex, msgs[1].StepIndex, msgs[0].Role, msgs[1].Role)
}

// ── ③ off ⇒ 回到批量：零落库调用，轨迹逐字节一致 ─────────────────────────
func TestPersistOffFallsBackToBatch(t *testing.T) {
	newInfer := func() loopcore.Infer {
		return scriptedInfer(t, []*loopcore.Response{
			toolRound("c1", "code_show", map[string]any{"path": "a.go"}),
			toolRound("c2", "code_show", map[string]any{"path": "b.go"}),
		})
	}
	t.Setenv("ZERG_LOOP_PERSIST", "off")
	calls := 0
	off := runLoop(t, newInfer(), func(loopcore.PersistRecord) error {
		calls++
		return nil
	}, nil)
	if calls != 0 {
		t.Fatalf("off 档不该调用落库钩子，实际 %d 次", calls)
	}
	batch := runLoop(t, newInfer(), nil, nil) // 无钩子 = 改前的批量口径

	a, _ := json.Marshal(off)
	b, _ := json.Marshal(batch)
	if !bytes.Equal(a, b) {
		t.Fatalf("off 档轨迹与批量口径不一致:\noff  =%s\nbatch=%s", a, b)
	}
}

// ── ④ 落库失败：重试一次；再失败 ⇒ 整轮失败并报错 ─────────────────────────
func TestPersistFailureRetriesThenFailsLoudly(t *testing.T) {
	t.Setenv("ZERG_LOOP_PERSIST", "")
	calls := 0
	execN := 0
	infer := scriptedInfer(t, []*loopcore.Response{
		toolRound("c1", "code_show", map[string]any{"path": "a.go"}),
		toolRound("c2", "code_show", map[string]any{"path": "b.go"}),
	})
	res := runLoop(t, infer, func(rec loopcore.PersistRecord) error {
		calls++
		return errors.New("disk full: 注入错")
	}, &execN)

	if calls != 2 {
		t.Fatalf("落库失败应**重试一次**（共 2 次调用），实际 %d 次", calls)
	}
	if res.ExitKind != "persist_failed" {
		t.Fatalf("ExitKind 应为 persist_failed，实际 %q", res.ExitKind)
	}
	if !strings.Contains(res.Err, "逐步落库失败") || !strings.Contains(res.Err, "disk full") {
		t.Fatalf("必须把落库错误原样报出来（不静默吞），实际 Err=%q", res.Err)
	}
	if execN != 1 {
		t.Fatalf("落库失败后应立刻停轮（不再继续执行工具），实际执行 %d 次", execN)
	}
}
