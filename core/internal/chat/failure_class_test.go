package chat

import "testing"

// TestClassifyFailure：表驱动，覆盖 rc=0、瞬态三例、系统态多例、
// 混合档（系统态优先）、普通 panic 文本 ⇒ 致命。
func TestClassifyFailure(t *testing.T) {
	cases := []struct {
		name string
		text string
		rc   int
		want FailureClass
	}{
		{"rc0 success", "all good", 0, ""},
		{"rc0 empty", "", 0, ""},

		{"timeout", "operation timeout after 30s", 1, FailureTransient},
		{"connection refused", "connect: connection refused", 1, FailureTransient},
		{"429", "status 429 too many requests", 1, FailureTransient},
		{"503", "503 service unavailable, try again", 1, FailureTransient},
		{"context canceled", "context canceled", 1, FailureTransient},
		{"eof", "read: eof", 1, FailureTransient},

		{"no such file", "open /x: no such file or directory", 1, FailureSystemic},
		{"permission denied", "open /etc: permission denied", 1, FailureSystemic},
		{"capability gate", "capability gate denied", 1, FailureSystemic},
		{"delivery_verdict partial", "delivery_verdict=partial", 1, FailureSystemic},
		{"missing required", "missing required field", 1, FailureSystemic},

		{"mixed timeout+perm => systemic", "timeout: permission denied", 1, FailureSystemic},
		{"mixed timeout+schema => systemic", "context canceled: schema invalid", 1, FailureSystemic},

		{"panic fatal", "panic: runtime error: index out of range", 2, FailureFatal},
		{"plain fatal", "exit status 1", 1, FailureFatal},

		{"case insensitive", "TIMEOUT exceeded", 1, FailureTransient},
		{"case insensitive systemic", "PERMISSION DENIED", 1, FailureSystemic},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ClassifyFailure(c.text, c.rc); got != c.want {
				t.Fatalf("ClassifyFailure(%q, %d)=%q 期望 %q", c.text, c.rc, got, c.want)
			}
		})
	}
}

// TestShouldRetry：只有瞬态返回 true。
func TestShouldRetry(t *testing.T) {
	if !ShouldRetry(FailureTransient) {
		t.Fatal("瞬态应可重试")
	}
	if ShouldRetry(FailureSystemic) {
		t.Fatal("系统态不应可重试")
	}
	if ShouldRetry(FailureFatal) {
		t.Fatal("致命不应可重试")
	}
}
