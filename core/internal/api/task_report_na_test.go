package api

import (
	"strings"
	"testing"
)

// F-5（2026-12-13）：步声明「不适用」必须带原因并渲染可见，且**不出 rc 锚点**。
func TestRenderReportNARow(t *testing.T) {
	in := ReportInput{
		TaskID:  "task-na-demo",
		Goal:    "验证 na 行渲染",
		Status:  "done",
		Nonce:   NewReportNonce(),
		NotDone: []string{"无"},
		Rows: []ReportRow{
			{Step: 1, Do: "跑 GPU 压测", NA: "本机无 GPU"}, // 不适用
			{Step: 2, Do: "跑单测", Check: "go test ./...", RC: 0, SHA: "abcdef1234567890"},
			{Step: 3, Do: "统计改动", Check: "git diff --stat", RC: 2, SHA: "fedcba0987654321"},
		},
	}
	body, err := RenderReport(in)
	if err != nil {
		t.Fatalf("带 na 行应能渲染，实际拒绝：%v", err)
	}
	s := string(body)
	if !strings.Contains(s, "na：本机无 GPU") {
		t.Errorf("报告里应可见 na 原因，实际：\n%s", s)
	}
	// na 行不许出 rc 锚点（否则等于把"没跑"算成"通过"）
	anchors := reportAnchors(in)
	if len(anchors) == 0 {
		t.Fatalf("另外两步应有锚点")
	}
	for _, a := range anchors {
		if a == "rc=-1" {
			t.Errorf("na 行不该产出 rc 锚点（也不许出现 rc=-1）：%v", anchors)
		}
	}
}
