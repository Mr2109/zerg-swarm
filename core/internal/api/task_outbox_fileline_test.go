package api

import (
	"strings"
	"testing"
)

// task_outbox_fileline_test.go —— 摘要里「件:行」明细的截断与空锚点行为（F-21 摘要同源）。
//
// 判据两格：
//  1. 锚点多于 3 个「件:行」⇒ 明细只列前 3，且补一行「…(共N个)」；
//  2. 一个「件:行」锚点都没有 ⇒ 摘要末尾**不**追加明细行（避免空「件:行明细：」噪声）。

func TestSummaryListsFileLineAnchors(t *testing.T) {
	t.Run("多于3个锚点只列前3并标总数", func(t *testing.T) {
		anchors := []string{
			"core/internal/api/task_outbox.go:46",
			"core/internal/api/task_outbox.go:96",
			"core/internal/api/task_outbox.go:104",
			"core/internal/api/task_outbox_test.go:12",
			"docs/outbox.md:3",
		}
		got := renderReportSummary("task-x", "done", "mac", "model", true, false, anchors, nil)

		if !strings.Contains(got, "件:行明细：") {
			t.Fatalf("摘要缺件:行明细行；got=\n%s", got)
		}
		if !strings.Contains(got, "· …(共5个)") {
			t.Fatalf("5 个锚点应标总数「共5」；got=\n%s", got)
		}
		// 前 3 个按锚点原序入列，第 4/5 个不许出现。
		if !strings.Contains(got, "core/internal/api/task_outbox.go:46；"+
			"core/internal/api/task_outbox.go:96；"+
			"core/internal/api/task_outbox.go:104") {
			t.Fatalf("明细未按原序列出前 3 个锚点；got=\n%s", got)
		}
		for _, extra := range []string{"task_outbox_test.go:12", "docs/outbox.md:3"} {
			if strings.Contains(got, extra) {
				t.Fatalf("第 4/5 个锚点 %s 不该进摘要；got=\n%s", extra, got)
			}
		}
		if !strings.Contains(got, "件:行 5") {
			t.Fatalf("锚点计数行应报 件:行 5；got=\n%s", got)
		}
	})

	t.Run("无锚点不追加明细", func(t *testing.T) {
		got := renderReportSummary("task-y", "done", "mac", "model", true, false, nil, nil)

		if strings.Contains(got, "件:行明细") {
			t.Fatalf("0 个锚点不该出现明细行；got=\n%s", got)
		}
		if strings.Contains(got, "共") {
			t.Fatalf("0 个锚点不该出现「共N个」；got=\n%s", got)
		}
		if !strings.Contains(got, "· 锚点：0（件:行 0）") {
			t.Fatalf("锚点计数行应报 0；got=\n%s", got)
		}
	})
}
