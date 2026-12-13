package main

import "testing"

// 病1（2026-12-13）：提交面只校验"看起来是具体件"的路径，通配/占位符不算。
func TestRepoPathsIn(t *testing.T) {
	cases := []struct {
		cmd  string
		want []string
	}{
		// 474000 的真实事故：判据指向一个不存在的件
		{"grep -n MeasNanos core/internal/api/rate_window.go", []string{"core/internal/api/rate_window.go"}},
		// 通配不算具体件（不许拿它当"存在性"判据）
		{"grep -rn foo core/**/*.go", nil},
		// 多个路径保序去重
		{"grep -n x core/a.go agent/b.rs core/a.go", []string{"core/a.go", "agent/b.rs"}},
		// 不含仓内路径
		{"go test ./internal/api -run TestX", nil},
		// 占位符不算
		{"grep -n x core/<name>.go", nil},
	}
	for _, c := range cases {
		got := repoPathsIn(c.cmd)
		if len(got) != len(c.want) {
			t.Fatalf("repoPathsIn(%q) = %v, want %v", c.cmd, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("repoPathsIn(%q) = %v, want %v", c.cmd, got, c.want)
			}
		}
	}
}
