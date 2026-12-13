package api

import (
	"strings"
	"testing"
)

// F-21（2026-12-13）：摘要与详细版**同源** —— 摘要里的锚点数/件:行 数/未做项
// 必须与 report.md 用的是同一批事实（同一函数、同一输入），✗ 不许投递侧另写一套。
func TestReportSummarySameSource(t *testing.T) {
	in := ReportInput{
		TaskID:  "task-f21-demo",
		Goal:    "F-21 同源",
		Status:  "done",
		Nonce:   NewReportNonce(),
		NotDone: []string{"无"},
		Rows: []ReportRow{
			{Step: 1, Do: "读文件", Check: "grep -n func core/x.go", RC: 0, SHA: "abcdef1234567890"},
			{Step: 2, Do: "改文件", Check: "git diff --stat", RC: 0, SHA: "fedcba0987654321"},
		},
	}
	anchors := reportAnchors(in)
	if len(anchors) < 3 {
		t.Fatalf("示例应有 ≥3 锚点，实际 %d：%v", len(anchors), anchors)
	}
	sum := renderReportSummary(in.TaskID, in.Status, "pc01", "qwen38", true, false, anchors, in.NotDone)

	if !strings.Contains(sum, in.TaskID) {
		t.Errorf("摘要缺任务 id：%s", sum)
	}
	// 锚点数必须与同一批事实一致
	wantN := "锚点：" + itoaSmall(len(anchors))
	if !strings.Contains(sum, wantN) {
		t.Errorf("摘要锚点数与账不一致（want %q）：%s", wantN, sum)
	}
	// 件:行 计数同源
	if !strings.Contains(sum, "件:行 "+itoaSmall(countFileLineAnchors(anchors))) {
		t.Errorf("摘要里的 件:行 数与账不一致：%s", sum)
	}
	// 未做项同源
	if !strings.Contains(sum, "未做项：无") {
		t.Errorf("摘要未做项与账不一致：%s", sum)
	}
}

// 无证据（降级）时摘要必须写清"不算交付"，✗ 让接手的人以为成了。
func TestReportSummaryMarksNoEvidence(t *testing.T) {
	sum := renderReportSummary("task-x", "partial", "edge-node", "qwen38", false, true, nil, []string{"第1步无进展"})
	if !strings.Contains(sum, "否（无证据）") {
		t.Errorf("无证据必须标出：%s", sum)
	}
	if !strings.Contains(sum, "第1步无进展") {
		t.Errorf("未做项要透传：%s", sum)
	}
}
