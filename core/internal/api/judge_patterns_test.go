package api

import "testing"

// TestJudgePatternsRegistry —— 模式库结构完整：至少 5 条、id 唯一、五列都不空。
func TestJudgePatternsRegistry(t *testing.T) {
	if len(judgePatterns) < 5 {
		t.Fatalf("模式库至少 5 条，实得 %d", len(judgePatterns))
	}
	seen := map[string]bool{}
	for _, p := range judgePatterns {
		if p.ID == "" || p.Match == "" || p.Action == "" || p.Since == "" || p.Evidence == "" {
			t.Fatalf("规则五列有空的：%+v", p)
		}
		if seen[p.ID] {
			t.Fatalf("id 重复：%s", p.ID)
		}
		seen[p.ID] = true
	}
	if _, ok := JudgePatternByID("test-not-run"); !ok {
		t.Fatalf("按 id 取不到 test-not-run")
	}
	if _, ok := JudgePatternByID("不存在"); ok {
		t.Fatalf("不存在的 id 不该取到")
	}
}

