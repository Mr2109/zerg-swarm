// scan_render_rbr_test.go — S32 判据：`M6 RBR_undo` 那一行的**渲染**两态。
//
// 为什么单测渲染：`computeRBRUndo()` 已有判据（scan_full_test.go），但「有事件 ⇒ 显示数值 /
// 无事件 ⇒ 显示 N/A」这一层从来没人验 —— 实算对了、显示错，用户看到的仍是错的。
// 注：渲染函数真实名字是 `renderScanMarkdown`（S32 子端实测纠正，任务单里写的名字是错的）。

package eval

import (
	"strings"
	"testing"
)

func rbrLine(md string) string {
	for _, ln := range strings.Split(md, "\n") {
		if strings.Contains(ln, "M6 RBR_undo") {
			return ln
		}
	}
	return ""
}

func TestRenderRBRUndoShowsRate(t *testing.T) {
	rep := &ScanReport{
		Engine: "summary",
		N:      10,
		Tiers: []TierRow{{
			Budget: 8192, Status: "ok",
			M6UndoDenom: 4, M6UndoRate: 0.25,
		}},
	}
	md := renderScanMarkdown(rep)
	line := rbrLine(md)
	if line == "" {
		t.Fatalf("渲染结果里没有 M6 RBR_undo 行；md 前 400 字=%s", clip(md, 400))
	}
	if !strings.HasPrefix(strings.TrimSpace(line), "| M6 RBR_undo |") {
		t.Fatalf("M6 行格式不对：%s", line)
	}
	if !strings.Contains(line, "0.2500") {
		t.Fatalf("有事件分母(4)时应显示数值 0.2500，实际：%s", line)
	}
	if strings.Contains(line, "N/A") {
		t.Fatalf("有事件时不该显示 N/A：%s", line)
	}
}

func TestRenderRBRUndoShowsNAP(t *testing.T) {
	rep := &ScanReport{
		Engine: "summary",
		N:      10,
		Tiers: []TierRow{{
			Budget: 8192, Status: "ok",
			M6UndoDenom: 0, M6UndoRate: 0,
		}},
	}
	md := renderScanMarkdown(rep)
	line := rbrLine(md)
	if line == "" {
		t.Fatalf("渲染结果里没有 M6 RBR_undo 行；md 前 400 字=%s", clip(md, 400))
	}
	if !strings.Contains(line, "N/A") {
		t.Fatalf("分母为 0 时应显示 N/A，实际：%s", line)
	}
}

func TestRenderRBRUndoNoPanic(t *testing.T) {
	// 空报告也不许 panic（渲染是给人看的，不是判据闸）
	md := renderScanMarkdown(&ScanReport{Engine: "summary"})
	if !strings.Contains(md, "M6 RBR_undo") {
		t.Fatalf("空报告也应渲染出 M6 行")
	}
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
