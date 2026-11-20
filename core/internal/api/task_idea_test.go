package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSweepTaskSuggestionsWritesPool —— 任务收口把「建议N」落进候选池，且同 fp 不重复。
func TestSweepTaskSuggestionsWritesPool(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	body := "收口正文\n建议1：某条命令太难用\n建议2：判词看不懂\n"
	sweepTaskSuggestions(&Task{ID: "task-x"}, body)
	sweepTaskSuggestions(&Task{ID: "task-x"}, body) // 幂等：第二次不该再加行

	p := filepath.Join(dir, ideaPoolName)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("池件未生成：%v", err)
	}
	lines := 0
	for _, l := range strings.Split(string(b), "\n") {
		if l == "" {
			continue
		}
		lines++
		var r taskIdeaRow
		if json.Unmarshal([]byte(l), &r) != nil {
			t.Fatalf("池行不是合法 JSON：%q", l)
		}
		if r.Source != "task" || r.Status != "pending" || r.FP == "" || r.CID == "" {
			t.Fatalf("池行字段不全：%+v", r)
		}
	}
	if lines != 2 {
		t.Fatalf("应落 2 行（幂等），实得 %d", lines)
	}
}
