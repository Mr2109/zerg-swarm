package chat

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestCompactToolResultsSpillsFullText(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	long := strings.Repeat("端口清单行 ", 1200) // ~6000 字
	msgs := []map[string]any{{"role": "system", "content": "sys"}}
	for i := 0; i < 10; i++ {
		msgs = append(msgs, map[string]any{
			"role":         "tool",
			"tool_call_id": fmt.Sprintf("call_%d", i),
			"content":      long,
		})
	}
	out := CompactToolResults(msgs, 2)
	found := false
	for _, m := range out {
		s, _ := m["content"].(string)
		if strings.Contains(s, "<persisted-output>") && strings.Contains(s, "完整结果已落盘") {
			found = true
			if !strings.Contains(s, "spillover") {
				t.Fatalf("预览里应带落盘路径，得到 %q", s[:200])
			}
			break
		}
	}
	if !found {
		t.Fatal("未产生 persisted-output 预览（应落盘 + 预览 + 路径）")
	}
	ents, err := os.ReadDir(dir + "/spillover")
	if err != nil || len(ents) == 0 {
		t.Fatalf("spillover 目录应有落盘件：%v %d", err, len(ents))
	}
}
