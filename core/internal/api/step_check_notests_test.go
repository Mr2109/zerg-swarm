package api

import "testing"

// GAP-20261213-01：`go test -run <名>` 在测试不存在时 rc=0（"no tests to run"）⇒ 判据恒真。
// 这里钉住「什么才算零测试」这条判据，避免以后被改回去。
func TestNoTestsRan(t *testing.T) {
	cases := []struct {
		cmd, out string
		want     bool
	}{
		{"go test ./internal/api -run TestX -count=1", "ok  \tgithub.com/x/y\t2.5s [no tests to run]", true},
		{"go test ./cmd/zerg -run TestY", "testing: warning: no tests to run\nPASS", true},
		// 真跑了测试（哪怕全过）⇒ 不算零测试
		{"go test ./internal/api -run TestX -count=1", "=== RUN   TestX\n--- PASS: TestX (0.00s)\nok  \tx/y\t0.7s", false},
		// 不带 -run（整包跑）⇒ 这条守卫不管
		{"go test ./internal/api", "ok  \tx/y\t0.7s [no tests to run]", false},
		// 不是 go test 的命令 ⇒ 不管
		{"grep -q foo bar.txt", "no tests to run", false},
	}
	for _, c := range cases {
		if got := noTestsRan(c.cmd, c.out); got != c.want {
			t.Errorf("noTestsRan(%q, %q) = %v, want %v", c.cmd, c.out, got, c.want)
		}
	}
}
