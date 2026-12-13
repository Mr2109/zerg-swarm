package api

import "testing"

// 2026-12-13：末步无判据 ⇒ 继承任务验收判据的最后一条非空。
// 实测真任务 6 第 4 步判据为空，改码步无改动 ⇒ 判无产物 ⇒ 任务卡死在同一处重派两次。
func TestLastAcceptanceCheck(t *testing.T) {
	if got := lastAcceptanceCheck(nil); got != "" {
		t.Fatalf("nil 任务应返回空，得 %q", got)
	}
	if got := lastAcceptanceCheck(&Task{}); got != "" {
		t.Fatalf("无验收判据应返回空，得 %q", got)
	}
	acc := []string{"test -f a", "  ", "go test ./internal/api -run TestProbeTTLFromEnv -count=1"}
	task := &Task{Acceptance: &acc}
	if got := lastAcceptanceCheck(task); got != "go test ./internal/api -run TestProbeTTLFromEnv -count=1" {
		t.Fatalf("应取最后一条非空，得 %q", got)
	}
	// 尾部空串要跳过
	acc2 := []string{"test -f a", ""}
	task2 := &Task{Acceptance: &acc2}
	if got := lastAcceptanceCheck(task2); got != "test -f a" {
		t.Fatalf("应跳过空串，得 %q", got)
	}
}
