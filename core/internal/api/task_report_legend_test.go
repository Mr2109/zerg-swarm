package api

import (
	"strings"
	"testing"
)

// 真任务8（report-legend）人工收口：报告要有「rc 列 — 是什么」的图例。
// 模型自己写的版本测不过 —— 那是它把测试写错了（字段名/渲染入口都不对），实现没问题，图例确实该加。
func TestReportLegend(t *testing.T) {
	in := ReportInput{
		TaskID:  "task-legend-demo",
		Goal:    "验证图例渲染",
		Status:  "done",
		Nonce:   NewReportNonce(),
		NotDone: []string{"无"},
		Rows: []ReportRow{
			{Step: 1, Do: "跑 GPU 压测", NA: "本机无 GPU"},
			{Step: 2, Do: "跑单测", Check: "go test ./...", RC: 0, SHA: "abcdef1234567890"},
			{Step: 3, Do: "统计改动", Check: "git diff --stat", RC: 2, SHA: "fedcba0987654321"},
		},
	}
	body, err := RenderReport(in)
	if err != nil {
		t.Fatalf("应能渲染：%v", err)
	}
	out := string(body)
	if !strings.Contains(out, "图例：") {
		t.Fatalf("缺图例行：\n%s", out)
	}
	if !strings.Contains(out, "na：") {
		t.Fatalf("图例没解释 na：\n%s", out)
	}
	// 图例必须真的解释 rc 列的空值，而不是一句空话
	if !strings.Contains(out, "rc 列「—」") {
		t.Fatalf("图例没点到 rc 列的「—」：\n%s", out)
	}
}
