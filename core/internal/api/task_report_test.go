package api

import (
	"strings"
	"testing"
)

func sampleInput() ReportInput {
	return ReportInput{
		TaskID:  "task-1797000000000000000",
		Goal:    "把缺口台账变成执行队列（S1 报告渲染）",
		Status:  "done",
		Machine: "pc02",
		Model:   "qwen4-35b",
		Nonce:   "0123456789abcdef0123456789abcdef",
		Rows: []ReportRow{
			{Step: 1, Do: "改 task_report.go", Check: "go build ./...", RC: 0, SHA: "aa11bb22cc33dd44ee55", Artifact: "core/internal/api/task_report.go"},
			{Step: 2, Do: "跑单测", Check: "go test ./internal/api -run TestRenderReport", RC: 0, SHA: "1234567890abffff", Artifact: "core/internal/api/task_report_test.go"},
		},
		DiffStat:   " task_report.go | 120 +++++\n 1 file changed",
		Anchors:    []string{"core/internal/api/task_report.go:32"},
		Conclusion: "报告改由账渲染，模型只填结论段。",
		NotDone:    []string{"无"},
	}
}

func TestRenderReport(t *testing.T) {
	out, err := RenderReport(sampleInput())
	if err != nil {
		t.Fatalf("渲染失败：%v", err)
	}
	s := string(out)
	for _, want := range []string{
		"task-1797000000000000000",
		"0123456789abcdef0123456789abcdef", // nonce 必须写进报告
		"rc=0",
		"sha256=",
		"core/internal/api/task_report.go:32", // 件:行 锚点
		"## 锚点",
		"## 未做项",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("报告缺 %q\n---\n%s", want, s)
		}
	}
	// 自评词禁止出现（造桩话术）
	for _, bad := range []string{"已落盘", "已完成 3381", "报告已生成"} {
		if strings.Contains(s, bad) {
			t.Fatalf("报告出现自评词 %q", bad)
		}
	}
}

func TestRenderReportRefusesWithoutNonce(t *testing.T) {
	in := sampleInput()
	in.Nonce = ""
	if _, err := RenderReport(in); err == nil {
		t.Fatal("缺 nonce 必须拒绝渲染（否则回执改名就能冒充）")
	}
}

func TestRenderReportRefusesThinAnchors(t *testing.T) {
	in := sampleInput()
	in.Anchors = nil
	in.Rows = []ReportRow{{Step: 1, Do: "什么都没做", Check: "", RC: 0}}
	if _, err := RenderReport(in); err == nil {
		t.Fatal("锚点 <3 必须拒绝渲染（否则空报告也能过）")
	}
}

func TestRenderReportRefusesEmptyNotDone(t *testing.T) {
	in := sampleInput()
	in.NotDone = nil
	if _, err := RenderReport(in); err == nil {
		t.Fatal("未做项必须显式给（允许「无」）")
	}
}

func TestNewReportNonce(t *testing.T) {
	a, b := NewReportNonce(), NewReportNonce()
	if len(a) != 32 {
		t.Fatalf("nonce 长度应为 32 hex，实得 %d", len(a))
	}
	if a == b {
		t.Fatal("两次 nonce 不应相同")
	}
}
