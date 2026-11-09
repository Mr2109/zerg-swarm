// plan_receipt_progress_test.go —— T1「过程账」的判据件（2026-11-09）。
//
// 病根（v0.3 §R01）：回执只在收尾 save 一次（旧 plan_run.go:522）⇒ 崩在半路就看不到进度。
// 改法：起稿把全部步登记为 not_run（守恒恒成立），每推进一步 save 一次。
//
// 四格：
//
//	① 每步落盘：推进一步后，盘上的回执立刻能读到该步的新状态
//	② 任一时点守恒：起稿 / 推进后 / 收口，三段之和恒等于 total
//	③ 老回执兼容：旧形状（无新字段）读得进、不报错
//	④ 凭空推进被拒：推进一个不在回执里的步 ⇒ 报错（✗ 静默新增）
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// t1StateDir —— 把状态目录指到临时目录（回执落在 <状态目录>/plan-receipts/）。
func t1StateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	return dir
}

// t1ReadReceipt —— 读回执件（真读盘，✗ 读内存里的结构体）。
func t1ReadReceipt(t *testing.T, planID string) planReceipt {
	t.Helper()
	p := filepath.Join(stateDirOf(), "plan-receipts", planReceiptFileName(planID))
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读回执失败（%s）：%v", p, err)
	}
	var r planReceipt
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatalf("回执不是合法 JSON：%v", err)
	}
	return r
}

// ① 每步落盘：起稿 → 第 1 步 done → 第 2 步 partial，盘上每次都跟得上。
func TestPlanReceiptProgress_SavesEachStep(t *testing.T) {
	t1StateDir(t)
	const pid = "PLAN-t1progress0001"

	r, err := planReceiptNewProgress(pid, "", []string{"s1", "s2", "s3"})
	if err != nil {
		t.Fatalf("起过程账失败：%v", err)
	}
	if _, err := planReceiptSave(r); err != nil {
		t.Fatalf("起稿落盘失败：%v", err)
	}
	got := t1ReadReceipt(t, pid)
	if len(got.Done) != 0 || len(got.Partial) != 0 || len(got.NotRun) != 3 {
		t.Fatalf("起稿应是 0 done / 0 partial / 3 not_run，实得 %d/%d/%d",
			len(got.Done), len(got.Partial), len(got.NotRun))
	}

	// 第 1 步跑成 ⇒ done
	if err := planReceiptMark(r, "s1", planReceiptDone, ""); err != nil {
		t.Fatalf("推进 s1 失败：%v", err)
	}
	if _, err := planReceiptSave(r); err != nil {
		t.Fatalf("落盘失败：%v", err)
	}
	got = t1ReadReceipt(t, pid)
	if len(got.Done) != 1 || got.Done[0].ID != "s1" || len(got.NotRun) != 2 {
		t.Fatalf("第 1 步后应是 done=[s1] / not_run=2，实得 %+v", got)
	}

	// 第 2 步半成 ⇒ partial（模拟「命令已起、rc 不符」）
	if err := planReceiptMark(r, "s2", planReceiptPartial, "rc=1 ≠ 期望 0"); err != nil {
		t.Fatalf("推进 s2 失败：%v", err)
	}
	if _, err := planReceiptSave(r); err != nil {
		t.Fatalf("落盘失败：%v", err)
	}
	got = t1ReadReceipt(t, pid)
	if len(got.Done) != 1 || len(got.Partial) != 1 || len(got.NotRun) != 1 {
		t.Fatalf("第 2 步后应是 1/1/1，实得 %d/%d/%d", len(got.Done), len(got.Partial), len(got.NotRun))
	}
	if got.Partial[0].Note == "" {
		t.Fatalf("partial 应带原因（note 为空）")
	}
}

// ② 任一时点守恒：起稿、每次推进后都成立（这是「随时可落盘」的前提）。
func TestPlanReceiptProgress_ConserveAtEverySave(t *testing.T) {
	t1StateDir(t)
	const pid = "PLAN-t1conserve0001"

	r, err := planReceiptNewProgress(pid, "", []string{"a", "b", "c", "d"})
	if err != nil {
		t.Fatalf("起过程账失败：%v", err)
	}
	check := func(where string) {
		t.Helper()
		if err := planReceiptConserve(r); err != nil {
			t.Fatalf("%s 处守恒不成立：%v", where, err)
		}
		if _, err := planReceiptSave(r); err != nil {
			t.Fatalf("%s 处落盘失败：%v", where, err)
		}
	}
	check("起稿")
	for _, id := range []string{"a", "b", "c", "d"} {
		if err := planReceiptMark(r, id, planReceiptDone, ""); err != nil {
			t.Fatalf("推进 %s 失败：%v", id, err)
		}
		check("推进 " + id + " 后")
	}
	if len(r.Done) != 4 {
		t.Fatalf("四步都应 done，实得 %d", len(r.Done))
	}
}

// ③ 老回执兼容：旧形状（只有 plan_id/total/done/partial/not_run、无新字段）读得进。
func TestPlanReceiptProgress_LegacyReceiptStillReads(t *testing.T) {
	dir := t1StateDir(t)
	const pid = "PLAN-t1legacy0001"
	legacy := `{"plan_id":"PLAN-t1legacy0001","total":2,"done":[{"id":"s1"}],"partial":[],"not_run":[{"id":"s2"}]}`
	rcptDir := filepath.Join(dir, "plan-receipts")
	if err := os.MkdirAll(rcptDir, 0o755); err != nil {
		t.Fatalf("建目录失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(rcptDir, planReceiptFileName(pid)), []byte(legacy), 0o644); err != nil {
		t.Fatalf("写老回执失败：%v", err)
	}
	got := t1ReadReceipt(t, pid)
	if len(got.Done) != 1 || len(got.NotRun) != 1 || got.Total != 2 {
		t.Fatalf("老回执读错：%+v", got)
	}
	if err := planReceiptConserve(&got); err != nil {
		t.Fatalf("老回执守恒应成立：%v", err)
	}
}

// ④ 凭空推进被拒：不在回执里的步 ⇒ 报错（✗ 静默新增一条）。
func TestPlanReceiptMark_RejectsUnknownStep(t *testing.T) {
	r, err := planReceiptNewProgress("PLAN-t1reject0001", "", []string{"s1"})
	if err != nil {
		t.Fatalf("起过程账失败：%v", err)
	}
	if err := planReceiptMark(r, "nope", planReceiptDone, ""); err == nil {
		t.Fatalf("推进一个不存在的步应报错，实际通过了")
	}
}
