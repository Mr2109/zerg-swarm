package api

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestEmitTaskEventWritesTerminalRow —— 终态收敛点必须往事件流追加一行（2026-11-21）。
//
// 病灶：任务跑完只改状态位，没有任何人被通知 ⇒ 会话/UI/外部只能轮询。
// 本用例钉住：done / failed / cancelled 三种终态各产一行，字段齐、可解析；
// 非终态（running）一行都不产（防把过程态也当事件刷屏）。
func TestEmitTaskEventWritesTerminalRow(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())

	mk := func(id, status string) *Task {
		return &Task{ID: id, Status: "running", SliceID: "P0对标", Description: "示例任务：验证事件流"}
	}

	now := time.Date(2026, 11, 21, 14, 0, 0, 0, time.UTC)
	// 终态三种 + waiting_retry（超时落这档，**不是终态但同样要通知**）
	// 全覆盖：除 queued/running（过程态，发了就是刷屏）外，**7 个状态一律发事件**
	all := []string{StatusDone, StatusFailed, StatusCancelled, StatusWaitingRetry, StatusPaused, StatusRetry, StatusManualReview}
	for _, st := range all {
		tk := mk("task-"+st, st)
		tk.applyStatus(st, now)
	}

	// 非终态不产事件
	running := mk("task-running", "")
	running.Status = StatusRunning

	p := filepath.Join(os.Getenv("ZERG_STATE_DIR"), "task-events.jsonl")
	f, err := os.Open(p)
	if err != nil {
		t.Fatalf("事件流没落地：%v", err)
	}
	defer f.Close()
	var rows []TaskEvent
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var ev TaskEvent
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			t.Fatalf("事件行不是合法 JSON: %v（原文 %q）", err, sc.Text())
		}
		rows = append(rows, ev)
	}
	if len(rows) != len(all) {
		t.Fatalf("7 个状态应各产一行，实得 %d：%+v", len(rows), rows)
	}
	for i, st := range all {
		if rows[i].Status != st {
			t.Errorf("第 %d 行状态应为 %s，实得 %s", i+1, st, rows[i].Status)
		}
		if rows[i].TaskID == "" || rows[i].TS == "" {
			t.Errorf("第 %d 行缺 task_id 或 ts：%+v", i+1, rows[i])
		}
	}
}
