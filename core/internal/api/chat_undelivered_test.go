// chat_undelivered_test.go — T7（2026-12-07）：对话未交付必须给父任务落一条失败事实。
//
// 用真实账本文件跑（`ZERG_STATE_DIR` 重定向到临时目录），断言三条口径：
//  1. undelivered + 有父任务 ⇒ 写一条，字段（subject/kind/basis/evidence）逐字对；
//  2. partial ⇒ **零命中**（不灌水）；
//  3. 无父任务 ⇒ **零命中**（没有消费方）。
//
// 负控（父代）：把 recordChatUndelivered 的 verdict 判断改成 `verdict == "partial"` ⇒ 本测试必红。
package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readLedgerLines(t *testing.T, dir string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "zerg-failures.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("读账本失败：%v", err)
	}
	var out []map[string]any
	for _, ln := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("账本行不是 JSON：%q", ln)
		}
		out = append(out, m)
	}
	return out
}

func TestRecordChatUndeliveredWritesFact(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	recordChatUndelivered("task-abc", "undelivered", "no_write_no_evidence")
	rows := readLedgerLines(t, dir)
	if len(rows) != 1 {
		t.Fatalf("应写 1 条，实得 %d 条", len(rows))
	}
	r := rows[0]
	if r["subject"] != "task-abc" {
		t.Fatalf("subject 期望 task-abc，实得 %v", r["subject"])
	}
	if r["kind"] != "undelivered" {
		t.Fatalf("kind 期望 undelivered，实得 %v", r["kind"])
	}
	if r["basis"] != "api/chat_handlers.go:recordChatUndelivered" {
		t.Fatalf("basis 不符：%v", r["basis"])
	}
	if r["evidence"] != "no_write_no_evidence" {
		t.Fatalf("evidence 不符：%v", r["evidence"])
	}
	if s, _ := r["at"].(string); len(s) < 19 {
		t.Fatalf("at 应是 RFC3339 时间戳，实得 %v", r["at"])
	}
}

func TestRecordChatUndeliveredPartialSilent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	recordChatUndelivered("task-abc", "partial", "wrote_one_file")
	if rows := readLedgerLines(t, dir); len(rows) != 0 {
		t.Fatalf("partial 不该入账（避免灌水），实得 %d 条", len(rows))
	}
}

func TestRecordChatUndeliveredNoParentSilent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	recordChatUndelivered("", "undelivered", "no_write_no_evidence")
	if rows := readLedgerLines(t, dir); len(rows) != 0 {
		t.Fatalf("无父任务不该入账（没有消费方），实得 %d 条", len(rows))
	}
}
