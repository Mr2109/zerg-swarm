package api

import (
	"strings"
	"testing"
)

// TestTaskPrefetchFindsAnchors —— 系统预检索要真能给出「件:行」清单（治本：让系统先找好）。
func TestTaskPrefetchFindsAnchors(t *testing.T) {
	out := taskPrefetch("清单体系 L15：定期跑缺口 verify-cmd，转绿的标 ready；涉及 runChatTask 与 settleChatStatusLocked")
	if strings.TrimSpace(out) == "" {
		t.Fatal("预检索没命中任何位置——检查 detectRepoRoot / 关键词抽取")
	}
	if !strings.Contains(out, ".go:") {
		t.Fatalf("预检索输出不含「件:行」形状：%s", out)
	}
	t.Logf("预检索输出（前 400 字）：\n%.400s", out)
}
