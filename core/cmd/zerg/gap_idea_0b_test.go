package main_test

// gap_idea_0b_test.go —— IDEA-0B 片判据（2026-12-10）：采集口只认「障碍：」，「建议N」进旁路。
//
// 这一片是**兜底**，不是断源：断源在宪法人设（`chat_handlers.go` 工作流宪法 + `chat.PromptRev`），
// 兜底在采集口（这里）。两者必须都在 ——
//   · 只有断源没有兜底 ⇒ 任何一个持旧提示词的会话/旧蛋，仍能把套话灌进主池；
//   · 只有兜底没有断源 ⇒ 上游继续产垃圾，池子靠下游丢，统计上是"看不见的浪费"。
//
// 三条判据：
//  ① 「障碍：」行 ⇒ 进主池（正文取 `障碍：` 之后那句）；
//  ② 「建议N」行 ⇒ **主池 0 行**，但落旁路件 `chat-suggest-bypass-<日期>.jsonl`（可回捞、可计数）；
//  ③ 旁路件按日一件、是合法 JSONL（回捞脚本能直接读）。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIdea0B_SuggestionGoesToBypass —— 核心：只有「建议N」的一轮 ⇒ 主池空、旁路有行。
func TestIdea0B_SuggestionGoesToBypass(t *testing.T) {
	body := "先给三条建议：\n建议1：建议增加日志\n建议2：建议补测试\n建议 3：建议优化性能"
	state, _ := t61Env(t, body)
	if rc, _, errb := t61Send(t, "给三条建议"); rc != 0 {
		t.Fatalf("回合 rc=%d（want 0）· %s", rc, errb)
	}
	if rows := t61Pool(t, state); len(rows) != 0 {
		t.Fatalf("「建议N」不该进主池（IDEA-0B · 套话总闸），实得 %d 行：%v", len(rows), rows)
	}
	// 旁路件必须存在且三行（**隔离 ≠ 丢弃**：真要回捞时它是唯一凭据）
	matches, _ := filepath.Glob(filepath.Join(state, "chat-suggest-bypass-*.jsonl"))
	if len(matches) != 1 {
		t.Fatalf("应恰好一个旁路件（按日一件），实得 %d：%v", len(matches), matches)
	}
	b, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("读不了旁路件：%v", err)
	}
	lines := []string{}
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) != "" {
			lines = append(lines, ln)
		}
	}
	if len(lines) != 3 {
		t.Fatalf("旁路应有 3 行，实得 %d：%v", len(lines), lines)
	}
	var obj map[string]string
	if err := json.Unmarshal([]byte(lines[0]), &obj); err != nil {
		t.Fatalf("旁路行不是 JSON：%v · %s", err, lines[0])
	}
	if obj["raw"] == "" || obj["sid"] != t61Sid || obj["msg_id"] != t61Msg {
		t.Fatalf("旁路行该带 sid/msg_id/raw，实得 %v", obj)
	}
}

// TestIdea0B_ObstacleGoesToMainPool —— 反向：「障碍：」行必须真进主池（否则兜底成了"全丢"）。
func TestIdea0B_ObstacleGoesToMainPool(t *testing.T) {
	body := "这一轮发现两处障碍：\n障碍：`gap idea add` 缺 kind 时无法分桶\n障碍: 扫描路 35 分钟才回一条"
	state, _ := t61Env(t, body)
	if rc, _, errb := t61Send(t, "说说障碍"); rc != 0 {
		t.Fatalf("回合 rc=%d（want 0）· %s", rc, errb)
	}
	rows := t61Pool(t, state)
	if len(rows) != 2 {
		t.Fatalf("两条障碍应落 2 行，实得 %d：%v", len(rows), rows)
	}
	got := []string{}
	for _, r := range rows {
		s, _ := r["raw"].(string)
		got = append(got, s)
	}
	joined := strings.Join(got, "|")
	if !strings.Contains(joined, "缺 kind 时无法分桶") || !strings.Contains(joined, "35 分钟才回一条") {
		t.Fatalf("障碍原句没落全：%v", got)
	}
	// 旁路件不该被这两行惊动
	if m, _ := filepath.Glob(filepath.Join(state, "chat-suggest-bypass-*.jsonl")); len(m) != 0 {
		t.Fatalf("纯障碍行不该产生旁路件，实得 %v", m)
	}
}
