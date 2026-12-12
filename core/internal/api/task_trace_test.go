package api

// task_trace_test.go —— 任务轨迹的判据（P0 · 2026-12-12 · GAP-20261212-06）。
//
// 钉四件：① 一行一 JSON 且字段齐 ② 参数里只取 path ③ 坏行要报错（✗ 静默当空）
// ④ 件不存在 ⇒ 空切片 + nil（表示「无轨迹记录」，与「轨迹坏」区分）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskTraceAppendAndRead(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	AppendTaskTrace(TaskTraceFromPayload("chat_t1", "tool_start",
		`{"name":"zerg","args":{"path":"core/internal/api/x.go","command":"zerg code show"}}`))
	AppendTaskTrace(TaskTraceFromPayload("chat_t1", "tool",
		`{"name":"zerg","args":{"path":"core/internal/api/x.go"},"rc":0}`))

	evs, err := ReadTaskTrace("chat_t1")
	if err != nil {
		t.Fatalf("读轨迹失败：%v", err)
	}
	if len(evs) != 2 {
		t.Fatalf("应有 2 条，实得 %d", len(evs))
	}
	if evs[0].Event != "tool_start" || evs[0].Tool != "zerg" || evs[0].Path != "core/internal/api/x.go" {
		t.Fatalf("第 1 条字段不对：%+v", evs[0])
	}
	if evs[0].At == "" || evs[0].SessionID != "chat_t1" {
		t.Fatalf("at/session_id 必填：%+v", evs[0])
	}
	if evs[1].RC == nil || *evs[1].RC != 0 || evs[1].OK == nil || !*evs[1].OK {
		t.Fatalf("第 2 条 rc/ok 不对：%+v", evs[1])
	}
	// 参数里没有 path 类键 ⇒ Path 留空（✗ 编一个）
	AppendTaskTrace(TaskTraceFromPayload("chat_t1", "tool", `{"name":"bash","args":{"command":"ls"}}`))
	evs, _ = ReadTaskTrace("chat_t1")
	if evs[2].Path != "" {
		t.Fatalf("无 path 键时应留空，实得 %q", evs[2].Path)
	}
}

func TestTaskTraceNoFileAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	// ① 件不存在 ⇒ 空 + nil（「无轨迹记录」不是错）
	if evs, err := ReadTaskTrace("chat_absent"); err != nil || len(evs) != 0 {
		t.Fatalf("缺件应回空+nil，实得 %d 条 / err=%v", len(evs), err)
	}

	// ② 坏行 ⇒ 报错（✗ 静默当空）
	p := TaskTracePath("chat_bad")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{not json}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTaskTrace("chat_bad"); err == nil || !strings.Contains(err.Error(), "第 1 行") {
		t.Fatalf("坏行必须报错并点行号，实得 err=%v", err)
	}
}

func TestTaskTraceSanitizeID(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	// 路径穿越字符必须被剥掉（✗ 落到 task-trace 目录外）
	p := TaskTracePath("../../etc/passwd")
	if strings.Contains(p, "..") {
		t.Fatalf("会话 id 里的 .. 必须被剥掉，实得 %q", p)
	}
}
