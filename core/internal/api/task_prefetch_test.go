package api

import (
	"strings"
	"testing"
)

// TestTaskPrefetchFindsAnchors —— 系统预检索要真能给出「件:行」清单（治本：让系统先找好）。
func TestTaskPrefetchFindsAnchors(t *testing.T) {
	out := taskPrefetch("v2.5.16-清单体系",
		[]TaskStep{{Kind: "do", Text: "改 `runChatTask` 的收口"}},
		[]string{"settleChatStatusLocked 必须出 running"})
	if out2 := taskPrefetch("纯中文片名", []TaskStep{{Kind: "do", Text: "读文档"}}, []string{"写得清楚"}); out2 != "" {
		t.Fatalf("没有标识符时不该注入（方案 A：不猜自然语言），实得：%s", out2)
	}
	if strings.TrimSpace(out) == "" {
		t.Fatal("预检索没命中任何位置——检查 detectRepoRoot / 关键词抽取")
	}
	if !strings.Contains(out, ".go:") {
		t.Fatalf("预检索输出不含「件:行」形状：%s", out)
	}
	t.Logf("预检索输出（前 400 字）：\n%.400s", out)
}
