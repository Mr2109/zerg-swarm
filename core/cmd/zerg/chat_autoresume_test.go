package main

import (
	"reflect"
	"strings"
	"testing"
)

// chat_autoresume_test.go —— 两个纯函数各两条（正例 / 反例各一）。

// TestResumeArgsOnce —— 正例：拼出的参数与约定逐字对齐。
func TestResumeArgsOnce(t *testing.T) {
	got := resumeArgsOnce("sid-123", "600")
	want := []string{"chat", "send", "--session", "sid-123", "--resume", "--timeout", "600"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resumeArgsOnce 实得 %v，want %v", got, want)
	}
}

// TestResumeArgsOnceNoHost —— 反例：结果里不冒 --host（host 由调用方另外拼）。
func TestResumeArgsOnceNoHost(t *testing.T) {
	got := resumeArgsOnce("sid-999", "300")
	for _, a := range got {
		if a == "--host" {
			t.Fatalf("resumeArgsOnce 不该含 --host（由调用方另外拼）：%v", got)
		}
	}
}

// TestResumeBannerOnTimeout —— 正例：撞墙钟（exit 11）⇒ 一行「自动续跑」含会话 id。
func TestResumeBannerOnTimeout(t *testing.T) {
	got := resumeBanner(exitTimeout, "sid-abc")
	if !strings.Contains(got, "【自动续跑】") {
		t.Fatalf("撞墙钟应冒「自动续跑」提示，实得 %q", got)
	}
	if !strings.Contains(got, "sid-abc") {
		t.Fatalf("提示应含会话 id，实得 %q", got)
	}
}

// TestResumeBannerNoTimeout —— 反例：非超时退码 ⇒ 空串。
func TestResumeBannerNoTimeout(t *testing.T) {
	got := resumeBanner(0, "sid-abc")
	if got != "" {
		t.Fatalf("非超时退码应返回空串，实得 %q", got)
	}
}
