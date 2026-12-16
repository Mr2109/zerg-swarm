package api

import (
	"context"
	"strings"
	"testing"
)

// TestParseRefineSteps —— 细分子步解析：要 2–3 个、每个都要 do+check。
func TestParseRefineSteps(t *testing.T) {
	ok := "```json\n{\"steps\":[{\"do\":\"改A\",\"check\":\"go build ./...\"},{\"do\":\"改B\",\"check\":\"git status\"}]}\n```"
	kids, err := parseRefineSteps(ok)
	if err != nil {
		t.Fatalf("应解析成功：%v", err)
	}
	if len(kids) != 2 || kids[0].Check == "" {
		t.Fatalf("解析结果不对：%+v", kids)
	}
	for _, bad := range []string{
		`{"steps":[]}`,
		`{"steps":[{"do":"x","check":"go build ./..."}]}`,
		`{"steps":[{"do":"a","check":"go build"},{"do":"b"},{"do":"c","check":"git status"},{"do":"d","check":"git status"}]}`,
		`not json`,
	} {
		if _, err := parseRefineSteps(bad); err == nil {
			t.Errorf("应拒绝：%q", bad)
		}
	}
}

// TestRefineStepBoundaries —— 深度与总步数的边界必须挡住（防无限拆）。
func TestRefineStepBoundaries(t *testing.T) {
	s := &MasterScheduler{}

	// 深度到顶
	task := &Task{Steps: []TaskStep{{N: 1, Do: "x", Check: "go build ./...", Depth: refineMaxDepth}}}
	if ok, err := s.refineStep(context.Background(), task, &task.Steps[0]); ok || err == nil {
		t.Fatal("深度到上限应拒绝")
	}

	// 总步数到顶
	many := make([]TaskStep, 0, refineMaxSteps)
	for i := 0; i < refineMaxSteps; i++ {
		many = append(many, TaskStep{N: i + 1, Do: "x", Check: "go build ./..."})
	}
	task2 := &Task{Steps: many}
	ok2, err2 := s.refineStep(context.Background(), task2, &task2.Steps[0])
	if ok2 || err2 == nil {
		t.Fatal("步数到上限应拒绝")
	}
	if !strings.Contains(err2.Error(), "上限") {
		t.Fatalf("错误信息应说明边界：%v", err2)
	}
}

// TestLadderPartialIsContinue —— 有产出 ⇒ 记 continue（续跑），不是 empty（细分候选）。
func TestLadderPartialIsContinue(t *testing.T) {
	s := stepLoopFixture(t) // 隔离状态目录：否则幂等键会从上一次跑留下（实测 task t-ladder 键=done）
	// 判据故意不过：测的是「零产出 + 判据不过 ⇒ FailKind=empty，首次不细分」。
	// （判据要是过的，按新语义就是验证型步直接 done —— 那是 TestStepNoArtifactButCheckPasses 的事）
	task := &Task{ID: "t-ladder", Steps: []TaskStep{
		{N: 1, Do: "第一步", Check: "test 1 -eq 2"},
	}}
	// 有正文但没写 artifact 的 run：系统代落盘会救它 ⇒ 走到 done。
	// 这里测"零产出"那一侧：content 为空 ⇒ FailKind=empty，且第一次不细分。
	kind, _, _, _, _ := s.runTaskSteps(context.Background(), task, fakeRun(""))
	if kind != "partial" {
		t.Fatalf("应 partial：%q", kind)
	}
	if task.Steps[0].FailKind != "empty" {
		t.Fatalf("零产出应记 empty：%q", task.Steps[0].FailKind)
	}
	if task.Steps[0].FailCount != 1 {
		t.Fatalf("第一次不该细分，FailCount 应为 1：%d", task.Steps[0].FailCount)
	}
}
