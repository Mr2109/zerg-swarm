package main

// blocked_receipt_test.go —— P0/T4 回归锁（2026-12-08）。
//
// 钉：闸没过时也落一页回执，且红步（cause/复跑）真的写进 blockers；✗ 不许伪造 commits。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteBlockedReceiptLandsWithBlockers(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_RECEIPT_DIR", dir)

	logDir := filepath.Join(t.TempDir(), "gates-run")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	side := "docs-name\tGATE_SELF_DEGRADED\t1\t索引副本无 .git\tcd /repo && zerg gate check check-doc-name\ttrue\n"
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
	if !strings.Contains(rec.What, "未落地") {
		t.Fatalf("标题要明写未落地，实得 %q", rec.What)
	}
	if len(rec.Blockers) != 1 || !strings.Contains(rec.Blockers[0], "GATE_SELF_DEGRADED") || !strings.Contains(rec.Blockers[0], "复跑:") {
		t.Fatalf("blockers 要点名 cause 与复跑命令，实得 %v", rec.Blockers)
	}
}
