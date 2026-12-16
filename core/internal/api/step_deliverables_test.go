package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 2026-12-13（T9/T10 空壳交付）：`grep -q <模式>` 不给文件 = 在全树/管道里搜 ⇒ 恒真风险。
func TestGrepQWithoutFile(t *testing.T) {
	cases := []struct {
		cmd  string
		want bool
	}{
		{"grep -q report_rendered", true},                  // 没文件 ⇒ 恒真
		{"zerg code find x | grep -q probeTTL", false},     // 管道喂入有确定输入源 ⇒ 能真判（2026-12-13）
		{"grep -q probeTTL core/internal/api/x.go", false}, // 有文件 ⇒ 正当断言
		{"grep -rq 'stuck' core/cmd/zerg/family_task.go", false},
		{"grep -q 'func main' main.go", false},
		{"go test ./x -run TestY", false}, // 不是 grep
	}
	for _, c := range cases {
		if got := grepQWithoutFile(c.cmd); got != c.want {
			t.Errorf("grepQWithoutFile(%q)=%v, want %v", c.cmd, got, c.want)
		}
	}
}

// 恒真判据过滤器必须把「无文件 grep -q」当成无判据。
func TestStepCheckVacuousBareGrep(t *testing.T) {
	if !stepCheckVacuous("grep -q stuck") {
		t.Fatal("无文件的 grep -q 应判恒真（实测 T9 的 `grep -q stuck` 天然为真）")
	}
	if stepCheckVacuous("grep -q probeTTL core/internal/api/x.go") {
		t.Fatal("带文件的 grep -q 是正当断言，不该判恒真")
	}
}

// 期望交付件：件不存在 / 无提交 ⇒ 缺失；有提交 ⇒ 通过。
func TestMissingDeliverables(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "done.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	// 未提交的件
	if err := os.WriteFile(filepath.Join(dir, "loose.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	task := &Task{WorktreePath: dir, ExpectedFiles: []string{"done.go", "loose.go", "ghost.go"}}
	miss := missingDeliverables(task)
	// 期望：loose.go（无提交）+ ghost.go（不存在）
	if len(miss) != 2 {
		t.Fatalf("应报 2 条缺失，实得 %v", miss)
	}
	joined := miss[0] + miss[1]
	if !strings.Contains(joined, "loose.go") || !strings.Contains(joined, "ghost.go") {
		t.Fatalf("缺失清单不对：%v", miss)
	}

	// 没声明 ⇒ 不适用
	if got := missingDeliverables(&Task{WorktreePath: dir}); got != nil {
		t.Fatalf("未声明期望件时不该判：%v", got)
	}
}
