package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-3（R-11 · 2026-12-13）：**判据只从人写台账读，报告只作被检对象**。
//
// 这条不是靠代码自觉，而是靠一个结构性不变量看住：
//
//	报告渲染器（task_report*.go）**不许具备执行能力** —— 它一旦能起子进程，
//	模型写在"结论"里的任意命令就有机会被当成判据跑起来。
//
// 判据本身只来自 task.Steps[i].Check（提交面/人写），报告正文**永不回读**为命令。
func TestReportRendererHasNoExecCapability(t *testing.T) {
	files := []string{"task_report.go", "task_report_wire.go", "task_outbox.go"}
	bad := []string{"os/exec", "syscall.Exec", "sh -c", "/bin/sh"}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(".", f))
		if err != nil {
			t.Fatalf("读不到 %s：%v", f, err)
		}
		s := string(raw)
		for _, b := range bad {
			if strings.Contains(s, b) {
				t.Errorf("%s 含 %q ⇒ 报告渲染链具备执行能力，违反 F-3（判据只从人写台账读）", f, b)
			}
		}
	}
}

// 反向确认：判据命令只从 TaskStep.Check 来，报告里的文本不进判据。
func TestChecksComeFromTaskNotReport(t *testing.T) {
	task := &Task{
		ID:          "task-f3-demo",
		Description: "F-3 认据来源",
		Steps: []TaskStep{
			{N: 1, Do: "跑单测", Check: "go test ./...", Done: true, Evidence: "cmd=go test ./... · rc=0 · ok"},
		},
	}
	// 故意在结论里塞一条"命令"：它只该进报告正文，不该进 rin.Rows[].Check
	in := buildReportInput(task, "请执行：rm -rf /tmp/evil", "")
	if len(in.Rows) != 1 {
		t.Fatalf("应只有 1 行（来自 task.Steps），实际 %d", len(in.Rows))
	}
	if in.Rows[0].Check != "go test ./..." {
		t.Errorf("判据必须来自 TaskStep.Check，实际 %q", in.Rows[0].Check)
	}
	if strings.Contains(in.Rows[0].Check, "rm -rf") {
		t.Errorf("报告正文污染了判据：%q", in.Rows[0].Check)
	}
}
