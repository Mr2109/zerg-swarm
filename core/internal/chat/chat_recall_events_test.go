// chat_recall_events_test.go — RecordRecallEvent 判据件（S19）。

package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestRecordRecallEvent_SingleCall — 断言1：调一次 ⇒ 文件多一行，四字段全对。
func TestRecordRecallEvent_SingleCall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	err := RecordRecallEvent("sess-001", "测试查询", 5)
	if err != nil {
		t.Fatalf("RecordRecallEvent 失败: %v", err)
	}

	p := filepath.Join(dir, "chat_recall_events.jsonl")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读文件失败: %v", err)
	}

	lines := splitLines(string(data))
	if len(lines) != 1 {
		t.Fatalf("期望 1 行，实际 %d 行", len(lines))
	}

	var ev recallEvent
	if err := json.Unmarshal([]byte(lines[0]), &ev); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}
	if ev.SessionID != "sess-001" {
		t.Errorf("session_id 期望 sess-001，实际 %s", ev.SessionID)
	}
	if ev.Query != "测试查询" {
		t.Errorf("query 期望 测试查询，实际 %s", ev.Query)
	}
	if ev.Hits != 5 {
		t.Errorf("hits 期望 5，实际 %d", ev.Hits)
	}
	if ev.Kind != "recall" {
		t.Errorf("kind 期望 recall，实际 %s", ev.Kind)
	}
}

// TestRecordRecallEvent_AppendThree — 断言2：连调 3 次 ⇒ 文件 3 行（追加不覆盖）。
func TestRecordRecallEvent_AppendThree(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	for i := 0; i < 3; i++ {
		err := RecordRecallEvent("sess-append", "查询", i)
		if err != nil {
			t.Fatalf("第 %d 次调用失败: %v", i+1, err)
		}
	}

	p := filepath.Join(dir, "chat_recall_events.jsonl")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读文件失败: %v", err)
	}

	lines := splitLines(string(data))
	if len(lines) != 3 {
		t.Fatalf("期望 3 行，实际 %d 行", len(lines))
	}
}

// TestRecordRecallEvent_ZeroHits — 断言3：hits=0 也要落（0 是合法读数）。
func TestRecordRecallEvent_ZeroHits(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	err := RecordRecallEvent("sess-zero", "零命中查询", 0)
	if err != nil {
		t.Fatalf("RecordRecallEvent 失败: %v", err)
	}

	p := filepath.Join(dir, "chat_recall_events.jsonl")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读文件失败: %v", err)
	}

	lines := splitLines(string(data))
	if len(lines) != 1 {
		t.Fatalf("期望 1 行，实际 %d 行", len(lines))
	}

	var ev recallEvent
	if err := json.Unmarshal([]byte(lines[0]), &ev); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}
	if ev.Hits != 0 {
		t.Errorf("hits 期望 0，实际 %d", ev.Hits)
	}
}

// TestRecordRecallEvent_UnwritableDir — 断言4：目录不可写 ⇒ 返回 error 且不 panic。
func TestRecordRecallEvent_UnwritableDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod 失败: %v", err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("RecordRecallEvent panic: %v", r)
		}
	}()

	err := RecordRecallEvent("sess-readonly", "只读目录查询", 1)
	if err == nil {
		t.Fatal("期望返回 error，实际 nil")
	}
}

// splitLines — 按换行切分，过滤空行。
func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
