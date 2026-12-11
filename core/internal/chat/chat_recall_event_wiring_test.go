// chat_recall_event_wiring_test.go — 钉住「调 RecallToolExec 确实落事件、hits 与命中数一致」（S37）。
// 三条断言：① 事件文件多一行 ② kind/query/session_id 对 ③ hits > 0

package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecallEventWiring(t *testing.T) {
	// 隔离 state 目录（事件文件落这里）
	stateDir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", stateDir)

	// 造测试库并注入 wireChatStore 单例（RecallToolExec 走 wireChatStore()）
	st := newTestStore(t)
	SetWireStore(st)

	// 造会话 + 2 条含同一关键词的消息
	sid := "wiring-test-session"
	keyword := "wiring-keyword-unique"

	// 先建会话（用 CreateSession 确保 session 存在）
	se, err := st.CreateSession("test", "test", "", "wiring-test")
	if err != nil {
		t.Fatalf("CreateSession 失败: %v", err)
	}
	sid = se.ID

	// 插入 2 条消息（含关键词）
	for i := 0; i < 2; i++ {
		m := &Message{
			SessionID: sid,
			Role:      "user",
			Content:   "hello " + keyword + " message " + strings.Repeat("x", 10),
		}
		if _, err := st.AddMessage(m); err != nil {
			t.Fatalf("AddMessage 失败: %v", err)
		}
	}

	// 记录事件文件行数（调用前）
	eventPath := filepath.Join(stateDir, "chat_recall_events.jsonl")
	beforeCount := countEventLines(eventPath)

	// 调 RecallToolExec
	args := map[string]any{
		"query":      keyword,
		"session_id": sid,
	}
	out, err := RecallToolExec(args)
	if err != nil {
		t.Fatalf("RecallToolExec 失败: %v", err)
	}

	// 断言1：事件文件多出 1 行
	afterCount := countEventLines(eventPath)
	if afterCount != beforeCount+1 {
		t.Fatalf("断言1失败：期望事件文件多1行（before=%d after=%d）", beforeCount, afterCount)
	}

	// 读最后一行事件
	data, err := os.ReadFile(eventPath)
	if err != nil {
		t.Fatalf("读事件文件失败: %v", err)
	}
	lines := splitLines(string(data))
	if len(lines) == 0 {
		t.Fatal("事件文件为空")
	}
	lastLine := lines[len(lines)-1]

	var ev recallEvent
	if err := json.Unmarshal([]byte(lastLine), &ev); err != nil {
		t.Fatalf("JSON 解析失败: %v", err)
	}

	// 断言2：kind == "recall"、query 与传入一致、session_id 与传入一致
	if ev.Kind != "recall" {
		t.Errorf("断言2失败：kind 期望 recall，实际 %s", ev.Kind)
	}
	if ev.Query != keyword {
		t.Errorf("断言2失败：query 期望 %s，实际 %s", keyword, ev.Query)
	}
	if ev.SessionID != sid {
		t.Errorf("断言2失败：session_id 期望 %s，实际 %s", sid, ev.SessionID)
	}

	// 断言3：hits > 0（有命中时不许写 0）
	if ev.Hits <= 0 {
		t.Errorf("断言3失败：hits 期望 > 0，实际 %d（out=%q）", ev.Hits, out)
	}

	// 交叉验证：hits 应等于 out 的非空行数
	outHits := 0
	for _, ln := range strings.Split(out, "\n") {
		if strings.TrimSpace(ln) != "" {
			outHits++
		}
	}
	if ev.Hits != outHits {
		t.Errorf("hits 不一致：事件记录 %d，out 非空行数 %d", ev.Hits, outHits)
	}
}

// countEventLines — 统计事件文件行数（文件不存在返回 0）
func countEventLines(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	return len(splitLines(string(data)))
}
