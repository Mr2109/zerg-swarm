package main

import (
	"strings"
	"testing"
)

// chat_autoresume_edge_test.go —— resumeBanner 三条边角（非超时 / 阻断 / 撞墙钟）。
//
// ★ 本件只补用例：✗ 不改 chat_autoresume.go，✗ 不 commit。

// TestResumeBannerEdge —— ① rc=0（非超时）⇒ 空串；② rc=8（阻断）⇒ 空串；③ rc=11（撞墙钟）⇒ 非空且含会话 id。
func TestResumeBannerEdge(t *testing.T) {
	// ① rc=0（非超时）⇒ 空串。
	if got := resumeBanner(0, "sid-edge"); got != "" {
		t.Fatalf("rc=0 应返回空串，实得 %q", got)
	}
	// ② rc=8（阻断）⇒ 空串。
	if got := resumeBanner(exitBlocked, "sid-edge"); got != "" {
		t.Fatalf("rc=8 应返回空串，实得 %q", got)
	}
	// ③ rc=11（撞墙钟）⇒ 非空且含会话 id。
	got := resumeBanner(exitTimeout, "sid-edge")
	if got == "" {
		t.Fatalf("rc=11 应返回非空，实得 %q", got)
	}
	if !strings.Contains(got, "sid-edge") {
		t.Fatalf("rc=11 结果应含会话 id，实得 %q", got)
	}
}
