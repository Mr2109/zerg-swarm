package api

import (
	"strings"
	"testing"
)

// TestDoneEvidenceGate —— 94 判据（单元层）：
// 「有没有证据」必须按三格判（cmd/rc/reading + anchor），✗ 不许空结构算有；
// 判官 pass 代为补的证据必须**可查**（命令形 + 任务 id），不是一句「已完成」。
func TestDoneEvidenceGate(t *testing.T) {
	if hasDoneEvidence(nil) {
		t.Fatal("nil 证据应判无")
	}
	if hasDoneEvidence(&Task{}) {
		t.Fatal("没有 DoneEvidence 应判无")
	}
	empty := &Task{DoneEvidence: &DoneEvidence{}}
	if hasDoneEvidence(empty) {
		t.Fatal("空结构应判无（这正是 task-1795175904153461000 的形状：done 而证据空）")
	}
	ok := &Task{DoneEvidence: &DoneEvidence{
		Kind:   "judge",
		Anchor: "judge:settle_gate · task-x",
		After:  DoneReading{Cmd: "judge:settle_gate", RC: 0, Reading: "判官 pass"},
	}}
	if !hasDoneEvidence(ok) {
		t.Fatal("三格齐全应判有")
	}

	// 判官代为补证据
	ev := evidenceFromJudgePass(&Task{ID: "task-x", Notes: []string{"1 条验收判据全绿"}})
	if ev == nil {
		t.Fatal("判官 pass 应能补出证据")
	}
	if !strings.Contains(ev.After.Cmd, "judge") {
		t.Fatalf("证据命令应是判官形，实得 %q", ev.After.Cmd)
	}
	if !strings.Contains(ev.Anchor, "task-x") {
		t.Fatalf("锚必须含任务 id（否则查不回），实得 %q", ev.Anchor)
	}
	if !strings.Contains(ev.After.Reading, "1 条验收判据全绿") {
		t.Fatalf("读数应带判决明细，实得 %q", ev.After.Reading)
	}
}
