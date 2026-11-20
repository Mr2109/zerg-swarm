package api

import (
	"strings"
	"testing"
)

// TestDefaultStepsHaveNoVacuousChecks —— 系统兜底步不许带恒真判据。
func TestDefaultStepsHaveNoVacuousChecks(t *testing.T) {
	// 夹具要用**非恒真**判据：`go test -run X` 不带 -v|grep 已被 G14 判恒真。
	acc := []string{"go build ./..."}
	task := &Task{ID: "task-default", Description: "x", Acceptance: &acc}
	for _, st := range defaultStepsFor(task) {
		if strings.TrimSpace(st.Check) != "" && stepCheckVacuous(st.Check) {
			t.Fatalf("兜底步 N=%d 判据恒真：%q", st.N, st.Check)
		}
	}
	noAcc := &Task{ID: "task-default2", Description: "x"}
	for _, st := range defaultStepsFor(noAcc) {
		if strings.TrimSpace(st.Check) != "" {
			t.Fatalf("无验收不该造判据：N=%d %q", st.N, st.Check)
		}
	}
}
