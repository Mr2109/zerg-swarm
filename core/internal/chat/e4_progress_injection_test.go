package chat

// e4_progress_injection_test.go — w5（E4 进度注入判据）。
//
// 判据三条（缺一条都不算过）：
//   ① 抬头逐字在：`# 进度（系统注入 · 只读，别改）`
//   ② 上限硬：长内容必须截断到 800 字以内（按码点），且截断**必须可见**
//      （`<progress truncated: showed N/M>` —— 静默截断等于让模型以为自己看到了全部）
//   ③ 只注入决策最小集：最多 8 条，多的不进（防止进度块自己把上下文吃满）

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func e4WriteProgress(t *testing.T, items []map[string]any) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	b, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "chat-progress.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestE4ProgressInjectionTruncationVisible(t *testing.T) {
	items := make([]map[string]any, 0, 20)
	for i := 0; i < 20; i++ {
		items = append(items, map[string]any{
			"category":    "c",
			"description": strings.Repeat("进度项内容", 20),
			"passes":      i%2 == 0,
		})
	}
	e4WriteProgress(t, items)

	out := buildProgressInjection("s1")
	if out == "" {
		t.Fatal("注入为空（夹具 20 条，不该空）")
	}
	if !strings.HasPrefix(out, "# 进度（系统注入 · 只读，别改）") {
		if len(out) > 60 {
			out = out[:60]
		}
		t.Fatalf("抬头不对：%q", out)
	}
	marker := "<progress truncated: showed 8/20>"
	if !strings.Contains(out, marker) {
		t.Fatalf("截断不可见（缺 %q）—— 静默截断=模型以为自己看全了", marker)
	}
	n := len([]rune(out))
	if n > 800+len([]rune("\n"+marker+"\n")) {
		t.Fatalf("超上限：%d 字（800+标记之外的不许有）", n)
	}
}

func TestE4ProgressInjectionShortNoTruncation(t *testing.T) {
	e4WriteProgress(t, []map[string]any{
		{"category": "c", "description": "短项", "passes": true},
		{"category": "c", "description": "另一项", "passes": false},
	})
	out := buildProgressInjection("s1")
	if strings.Contains(out, "truncated") {
		t.Fatalf("短内容不该截断：%q", out)
	}
	if !strings.Contains(out, "[已过] 短项") || !strings.Contains(out, "[未过] 另一项") {
		t.Fatalf("标记/正文不对：%q", out)
	}
}

func TestE4ProgressInjectionNoFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)
	if out := buildProgressInjection("s1"); out != "" {
		t.Fatalf("无进度件应注入空串（只读失败不影响对话），实得 %q", out)
	}
}
