package api

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// stepLoopFixture —— 隔离环境：HOME 与对话库都落临时目录（不碰真实状态）。
func stepLoopFixture(t *testing.T) *MasterScheduler {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZERG_CHAT_DB_PATH", filepath.Join(home, "chat.db"))
	t.Setenv("ZERG_STEP_DRIVEN", "on")
	return &MasterScheduler{}
}

var artifactRE = regexp.MustCompile(`产物写 (\S+?)（`)

// fakeRun —— 假执行体：按 prompt 里的产物路径写文件（内容由 body 决定；body 为空则不写）。
func fakeRun(body string) func(context.Context, string, string, string) (string, bool, string, bool, error) {
	return func(_ context.Context, _, _, prompt string) (string, bool, string, bool, error) {
		if m := artifactRE.FindStringSubmatch(prompt); len(m) == 2 && body != "" {
			_ = os.MkdirAll(filepath.Dir(m[1]), 0o755)
			_ = os.WriteFile(m[1], []byte(body), 0o644)
		}
		// ★ 2026-11-19：系统会在「模型没写产物」时用正文代落盘 ⇒ body 为空时正文也必须为空，
		// 否则测试桩的 "ok" 会被当产物写进去，"缺产物停步"的用例就测不到了。
		content := "ok"
		if body == "" {
			content = ""
		}
		return "natural", true, content, false, nil
	}
}

// TestRunTaskStepsAllPass —— 两步都过：全 done、kind=natural、产物落盘。
func TestRunTaskStepsAllPass(t *testing.T) {
	s := stepLoopFixture(t)
	task := &Task{ID: "task-test-pass", Description: "两步都过", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "第一步", Check: "test 1 -eq 1"},
		{N: 2, Kind: "check", Do: "第二步", Check: "test 1 -eq 1"},
	}}
	kind, delivered, _, _, err := s.runTaskSteps(context.Background(), task, fakeRun("步骤产物内容"))
	if err != nil {
		t.Fatal(err)
	}
	if kind != "natural" || !delivered {
		t.Fatalf("应 natural+delivered：kind=%q delivered=%v", kind, delivered)
	}
	if task.StopStep != 0 {
		t.Fatalf("不应停步：StopStep=%d", task.StopStep)
	}
	for i, st := range task.Steps {
		if !st.Done || st.Degraded {
			t.Errorf("第 %d 步应 done 且非 degraded：%+v", i+1, st)
		}
		if st.ArtifactSHA == "" {
			t.Errorf("第 %d 步缺 ArtifactSHA", i+1)
		}
	}
	if len(task.StepSessions) != 2 {
		t.Errorf("每步应各建一个会话：实际 %d", len(task.StepSessions))
	}
}

// TestRunTaskStepsClearsStaleStopStep —— 上一轮失败留下的 StopStep/FailKind 在全过后必须清零。
func TestRunTaskStepsClearsStaleStopStep(t *testing.T) {
	s := stepLoopFixture(t)
	task := &Task{ID: "task-test-stale-stop", Description: "清陈旧标记", StopStep: 3, Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "一", Check: "test 1 -eq 1", FailKind: "exec"},
		{N: 2, Kind: "do", Do: "二", Check: "test 1 -eq 1"},
	}}
	if kind, _, _, _, _ := s.runTaskSteps(context.Background(), task, fakeRun("产物")); kind != "natural" {
		t.Fatalf("应全过：%q", kind)
	}
	if task.StopStep != 0 {
		t.Fatalf("全过后 StopStep 应为 0，实际 %d", task.StopStep)
	}
	for i, st := range task.Steps {
		if st.FailKind != "" {
			t.Errorf("第 %d 步 FailKind 未清：%q", i+1, st.FailKind)
		}
	}
}

// TestRunTaskStepsNoArtifactStops —— 不写产物 ⇒ 停在第 1 步、kind=partial、FailCount++。
func TestRunTaskStepsNoArtifactStops(t *testing.T) {
	s := stepLoopFixture(t)
	// 判据故意不过：本用例测的是「缺产物 + 判据不过 ⇒ 停步」。
	// （判据要是过的，按新语义就是「验证型步」直接结算 done，见 TestStepNoArtifactButCheckPasses）
	task := &Task{ID: "task-test-noart", Description: "不写产物", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "第一步", Check: "test 1 -eq 2"},
		{N: 2, Kind: "check", Do: "第二步", Check: "test 1 -eq 2"},
	}}
	kind, delivered, _, _, _ := s.runTaskSteps(context.Background(), task, fakeRun(""))
	if kind != "partial" || delivered {
		t.Fatalf("缺产物应 partial：kind=%q delivered=%v", kind, delivered)
	}
	if task.StopStep != 1 {
		t.Fatalf("应停在第 1 步：%d", task.StopStep)
	}
	// FailKind=empty：阶梯第二档（零产出首次 ⇒ 原样重试）；有产出的那种记 "continue"。
	if task.Steps[0].FailCount != 1 || task.Steps[0].FailKind != "empty" {
		t.Fatalf("失败应计数：%+v", task.Steps[0])
	}
	if task.Steps[1].Done {
		t.Fatal("第 2 步不该被执行")
	}
}

// TestRunTaskStepsCheckFails —— 产物在但判据不过 ⇒ 停本步、记 exec 失败。
func TestRunTaskStepsCheckFails(t *testing.T) {
	s := stepLoopFixture(t)
	task := &Task{ID: "task-test-checkfail", Description: "判据不过", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "第一步", Check: "test 1 -eq 2"},
	}}
	kind, _, _, _, _ := s.runTaskSteps(context.Background(), task, fakeRun("有产物但判据不过"))
	if kind != "partial" || task.StopStep != 1 || task.Steps[0].Done {
		t.Fatalf("判据不过应停在 1 步且不 done：kind=%q stop=%d done=%v", kind, task.StopStep, task.Steps[0].Done)
	}
}

// TestRunTaskStepsNoCheckDegrades —— 无判据 ⇒ 只算 degraded，不算真通过。
func TestRunTaskStepsNoCheckDegrades(t *testing.T) {
	s := stepLoopFixture(t)
	task := &Task{ID: "task-test-degraded", Description: "无判据", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "第一步", Doc: true},
	}}
	kind, _, _, _, _ := s.runTaskSteps(context.Background(), task, fakeRun("有产物"))
	if kind != "natural" || !task.Steps[0].Done || !task.Steps[0].Degraded {
		t.Fatalf("无判据应 done+degraded：kind=%q step=%+v", kind, task.Steps[0])
	}
	if task.DegradedSteps != 1 || !task.TailDegraded {
		t.Fatalf("末步降级应记 DegradedSteps=1 且 TailDegraded：%d/%v", task.DegradedSteps, task.TailDegraded)
	}
}

// TestRunTaskStepsResumesFromFirstUndone —— 已 done 的步不重跑（断点续跑幂等）。
func TestRunTaskStepsResumesFromFirstUndone(t *testing.T) {
	s := stepLoopFixture(t)
	task := &Task{ID: "task-test-resume", Description: "续跑", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "已做", Check: "test 1 -eq 1", Done: true},
		{N: 2, Kind: "do", Do: "没做", Check: "test 1 -eq 1"},
	}}
	calls := 0
	base := fakeRun("续跑产物")
	run := func(c context.Context, a, b, d string) (string, bool, string, bool, error) {
		calls++
		return base(c, a, b, d)
	}
	kind, _, _, _, _ := s.runTaskSteps(context.Background(), task, run)
	if kind != "natural" || calls != 1 {
		t.Fatalf("只应跑第 2 步一次：kind=%q calls=%d", kind, calls)
	}
}

// TestRunTaskStepsRetryRerunsFailedStep —— 失败步在重试时必须重跑（幂等键 pending ≠ done）。
//
// 历史 bug：!take 一律当 done ⇒ 缺产物的步在第二次尝试被静默跳过，任务"看起来通过"实则没跑。
func TestRunTaskStepsRetryRerunsFailedStep(t *testing.T) {
	s := stepLoopFixture(t)
	// 判据故意不过（同上去测重跑语义）
	task := &Task{ID: "task-test-retry-rerun", Description: "重试重跑", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "第一步", Check: "test 1 -eq 2", Doc: true},
	}}

	// 第一次：不写产物 ⇒ 失败停步（同时把幂等键写回 pending）
	if kind, _, _, _, _ := s.runTaskSteps(context.Background(), task, fakeRun("")); kind != "partial" {
		t.Fatalf("第一次应 partial：%q", kind)
	}
	if task.StopStep != 1 {
		t.Fatalf("应停在第 1 步：%d", task.StopStep)
	}

	// 第二次：产物 + 判据改为通过 ⇒ 必须真的再跑一次并通过（不能被幂等键跳过）
	// （判据得能过，否则测到的是「判据不过」而不是「重跑」）
	task.Steps[0].Check = "test 1 -eq 1"
	calls := 0
	base := fakeRun("第二次的产物")
	run := func(c context.Context, a, b, d string) (string, bool, string, bool, error) {
		calls++
		return base(c, a, b, d)
	}
	kind, _, _, _, _ := s.runTaskSteps(context.Background(), task, run)
	if calls != 1 {
		t.Fatalf("失败步重试必须重跑：实际调用 %d 次", calls)
	}
	if kind != "natural" || !task.Steps[0].Done {
		t.Fatalf("重跑后应通过：kind=%q done=%v", kind, task.Steps[0].Done)
	}
}

// TestWriteStepReportIfNeeded —— 报告闸：缺失/空都判否。
func TestWriteStepReportIfNeeded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	task := &Task{ID: "task-test-report"}
	dir := filepath.Join(taskWorkRoot(), task.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if writeStepReportIfNeeded(task) {
		t.Fatal("缺 report 应判否")
	}
	if err := os.WriteFile(filepath.Join(dir, chatTaskReportName), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if writeStepReportIfNeeded(task) {
		t.Fatal("空 report 应判否")
	}
	if err := os.WriteFile(filepath.Join(dir, chatTaskReportName), []byte(strings.Repeat("内容", 10)), 0o644); err != nil {
		t.Fatal(err)
	}
	if !writeStepReportIfNeeded(task) {
		t.Fatal("非空 report 应判是")
	}
}

// TestStepNoArtifactButCheckPasses —— 验证型步（只跑命令不产文件）不该被判「没产物」。
//
// 实测病：tempdir 任务第 3 步是 go build/cargo test，永远写不出 step-3.md ⇒ 被判没产物、
// 卡死重试。正确语义：判据 rc=0 即这步做成，产物只是旁证。
func TestStepNoArtifactButCheckPasses(t *testing.T) {
	s := &MasterScheduler{}
	task := &Task{ID: "t-verify-step", Steps: []TaskStep{
		{N: 1, Kind: "do", Do: "跑验证命令", Check: "test 1 -eq 1"},
	}}
	kind, delivered, _, _, _ := s.runTaskSteps(context.Background(), task, fakeRun(""))
	if kind != "natural" || !delivered {
		t.Fatalf("判据过应结算成 natural/delivered：kind=%q delivered=%v", kind, delivered)
	}
	if !task.Steps[0].Done {
		t.Fatalf("该步应 done：%+v", task.Steps[0])
	}
}
