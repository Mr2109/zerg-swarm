package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSweepTaskSuggestionsWritesPool —— 任务收口把「障碍：」落进候选池，且同 fp 不重复（IDEA-0B 后口径）。
func TestSweepTaskSuggestionsWritesPool(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", dir)

	// ★ IDEA-0B（2026-12-10 · Mr2109 拍）：采集口只认「障碍：」—— 夹具换，验证意图不变
	//   （两条真障碍仍要落两行、幂等仍要只落一次）。旧「建议N」不再收，见 gap_idea_0b_test.go。
	body := "收口正文\n障碍：某条命令太难用\n障碍：判词看不懂\n"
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
