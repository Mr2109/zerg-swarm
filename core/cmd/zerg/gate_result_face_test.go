package main

// gate_result_face_test.go —— R2 探针（2026-12-08）。
//
// 钉：cause=UNCLASSIFIED 且 why/repro 缺失时，blockers 仍要点名 UNCLASSIFIED。
// 加固版：现有 TestWriteBlockedReceiptLandsWithBlockers 有 why+repro；本用例把两者抽掉，
// 验证 writeBlockedReceipt 不因缺失就跳过该步。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGateResultFaceUnclassified(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_RECEIPT_DIR", dir)

	logDir := filepath.Join(t.TempDir(), "gates-run")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// TSV 六列：step\tcause\trc\twhy\trepro\textra
	// why 与 repro 用 "-" 占位（模拟缺失）
	side := "gate-check\tUNCLASSIFIED\t2\t-\t-\ttrue\n"
	if err := os.WriteFile(filepath.Join(logDir, "results.cause.tsv"), []byte(side), 0o644); err != nil {
		t.Fatal(err)
	}

	var sb strings.Builder
	writeBlockedReceipt("测试题", "only", []string{"a/b.go"}, logDir, 2, &sb)

	ents, err := os.ReadDir(dir)
	if err != nil || len(ents) == 0 {
		t.Fatalf("应有回执页，实得 %v %v", ents, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ents[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	var rec receiptRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("回执必须是合法 JSON：%v", err)
	}
	if len(rec.Commits) != 0 {
		t.Fatalf("未落地回执不许写 commits，实得 %v", rec.Commits)
	}
	// 核心断言：blockers 里必须含 UNCLASSIFIED
	found := false
	for _, bl := range rec.Blockers {
		if strings.Contains(bl, "UNCLASSIFIED") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("blockers 须点名 UNCLASSIFIED，实得 %v", rec.Blockers)
	}
	// 加固断言：why/repro 缺失时 blockers 不应为空（不能因缺失就跳过该步）
	if len(rec.Blockers) == 0 {
		t.Fatal("why/repro 缺失时 blockers 不应为空")
	}
}
