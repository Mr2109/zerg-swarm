// transient_test.go — V4（2026-12-07）：瞬时故障分类的行为判据。
//
// 正控：429/503/504/超时/连接类 ⇒ true；404/空 ⇒ false。
// 负控（父代执行）：把 isTransient 变异回只认 500/502 ⇒ 429 这条必红。
package loopcore

import (
	"errors"
	"testing"
)

func TestIsTransientClassifies(t *testing.T) {
	yes := []string{
		"HTTP 500 internal", "HTTP 502 bad gateway", "HTTP 503 unavailable",
		"HTTP 504 gateway timeout", "HTTP 429 too many requests",
		"context deadline exceeded", "read: connection reset by peer",
		"unexpected EOF", "write: broken pipe", "上游超时",
	}
	for _, s := range yes {
		if !isTransient(errors.New(s)) {
			t.Fatalf("应判瞬时但判成永久：%q", s)
		}
	}
	no := []string{"HTTP 404 not found", "invalid argument", "permission denied", ""}
	for _, s := range no {
		if isTransient(errors.New(s)) {
			t.Fatalf("应判永久但判成瞬时：%q", s)
		}
	}
	if isTransient(nil) {
		t.Fatalf("nil 不该判瞬时")
	}
}
