package chat

import (
	"strings"
	"testing"
)

// TestClassifyToolResult — 三种形态各一条断言（ok / partial / failed）。
func TestClassifyToolResult(t *testing.T) {
	// ok：无失败标记
	if got := classifyToolResult("rc=0 已读 x.go · 12 行 · 340 字节"); got != "ok" {
		t.Fatalf("ok 形态判成 %q", got)
	}
	// partial：失败标记 + 成功片段并存
	if got := classifyToolResult("3 件成功 · 1 件失败: rc=2 拒执"); got != "partial" {
		t.Fatalf("partial 形态判成 %q", got)
	}
	// failed：只有失败标记
	if got := classifyToolResult("error: 连接超时"); got != "failed" {
		t.Fatalf("failed 形态判成 %q", got)
	}
}

// TestAnnotateToolResult — 并入对话前的标注：partial/failed 追加分类行，ok 原样。
func TestAnnotateToolResult(t *testing.T) {
	// ok：原样返回
	in := "rc=0 已读 x.go"
	if got := annotateToolResult(in); got != in {
		t.Fatalf("ok 结果被改动: %q", got)
	}
	// partial：尾部追加分类行
	got := annotateToolResult("2 件成功 · 1 件失败")
	if !strings.HasSuffix(got, "\n[分类：partial · 原因：失败]") {
		t.Fatalf("partial 标注缺失: %q", got)
	}
	// failed：尾部追加分类行
	got = annotateToolResult("error: 连接超时")
	if !strings.HasSuffix(got, "\n[分类：failed · 原因：error]") {
		t.Fatalf("failed 标注缺失: %q", got)
	}
}

