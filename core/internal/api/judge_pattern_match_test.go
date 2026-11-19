package api

import "testing"

// TestJudgePatternViolation —— 每条规则都有命中样本，且 id 必须是注册表里的。
func TestJudgePatternViolation(t *testing.T) {
	cases := map[string]string{
		"git diff -- core/x.go":                                   "vacuous-list",
		"test -s /tmp/x.json":                                     "bad-target-tmp",
		"cd core && go test ./internal/api -run TestFoo -count=1":  "test-not-run",
		"go build ./...":                                          "proxy-metric",
	}
	for cmd, want := range cases {
		got, hit := JudgePatternViolation(cmd)
		if !hit {
			t.Fatalf("应命中规则：%q", cmd)
		}
		if got != want {
			t.Fatalf("规则 id 不对：%q got=%s want=%s", cmd, got, want)
		}
		if _, ok := JudgePatternByID(got); !ok {
			t.Fatalf("命中 id 不在注册表里：%s", got)
		}
	}

	// 有判别力的判据不该命中
	if id, hit := JudgePatternViolation("cd core && go test ./internal/api -run '^TestFoo$' -count=1 -v 2>&1 | grep -q -- '--- PASS'"); hit {
		t.Fatalf("带 -v|grep 的判据不该命中，得到 %s", id)
	}
}

