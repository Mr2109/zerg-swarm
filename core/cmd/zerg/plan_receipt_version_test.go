// plan_receipt_version_test.go —— 回执按版本分文件（2026-11-09 · T5 端到端验收实证）。
//
// 病（端到端真跑读出来的，不是推演）：回执原来只按 `plan_id` 命名 ⇒ `flow append` 长出 r2 后，
// r2 读到 r1 的回执（2 步 vs 3 步）⇒ 被判「过程账与本次计划的步对不上」直接拒跑。
// 三格：
//
//	① 两个版本各落各的文件，互不覆盖
//	② 回执里带 revision（可追到是哪一版）
//	③ 同版本重复落盘仍是同一个文件（✗ 越落越多）
package main

import (
	"os"
	"testing"
)

func TestPlanReceipt_SeparatedByRevision(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	const pid = "PLAN-revsep0001"

	r1, err := planReceiptNewProgress(pid, "r1", []string{"s1", "s2"})
	if err != nil {
		t.Fatalf("起 r1 过程账失败：%v", err)
	}
	p1, err := planReceiptSave(r1)
	if err != nil {
		t.Fatalf("r1 落盘失败：%v", err)
	}

	r2, err := planReceiptNewProgress(pid, "r2", []string{"s1", "s2", "s3"})
	if err != nil {
		t.Fatalf("起 r2 过程账失败：%v", err)
	}
	p2, err := planReceiptSave(r2)
	if err != nil {
		t.Fatalf("r2 落盘失败：%v", err)
	}

	// ① 两个版本各落各的
	if p1 == p2 {
		t.Fatalf("两版回执落成了同一个文件：%s", p1)
	}
	if _, err := os.Stat(p1); err != nil {
		t.Fatalf("r1 回执不见了：%v", err)
	}
	if _, err := os.Stat(p2); err != nil {
		t.Fatalf("r2 回执不见了：%v", err)
	}

	// ② 各自带版本位
	g1, err := planReceiptLoad(pid, "r1")
	if err != nil || g1 == nil {
		t.Fatalf("读 r1 回执失败：%v", err)
	}
	if g1.Revision != "r1" || len(g1.NotRun) != 2 {
		t.Fatalf("r1 回执读错：revision=%q not_run=%d", g1.Revision, len(g1.NotRun))
	}
	g2, err := planReceiptLoad(pid, "r2")
	if err != nil || g2 == nil {
		t.Fatalf("读 r2 回执失败：%v", err)
	}
	if g2.Revision != "r2" || len(g2.NotRun) != 3 {
		t.Fatalf("r2 回执读错：revision=%q not_run=%d", g2.Revision, len(g2.NotRun))
	}

	// ③ 同版本重复落盘 ⇒ 仍是同一件（原地覆盖）
	again, err := planReceiptSave(r2)
	if err != nil {
		t.Fatalf("r2 再落一次失败：%v", err)
	}
	if again != p2 {
		t.Fatalf("同版本该落回原文件：原 %s · 现 %s", p2, again)
	}
}
