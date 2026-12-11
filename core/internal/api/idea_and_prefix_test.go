package api

import "testing"

// 候选池指纹 ideaSinkFP —— 确定性 / 内容敏感 / hex 长度。

func TestIdeaSinkFP_Deterministic(t *testing.T) {
	a := ideaSinkFP("同一个想法")
	b := ideaSinkFP("同一个想法")
	if a != b {
		t.Fatalf("ideaSinkFP 不确定：两次调用结果不同 %q != %q", a, b)
	}
}

func TestIdeaSinkFP_DifferentContent(t *testing.T) {
	if ideaSinkFP("想法A") == ideaSinkFP("想法B") {
		t.Fatalf("不同内容的指纹相同：%q", ideaSinkFP("想法A"))
	}
}

func TestIdeaSinkFP_HexLen(t *testing.T) {
	if got := len(ideaSinkFP("x")); got != 64 {
		t.Fatalf("指纹长度 = %d，期望 64（sha256 hex）", got)
	}
}

// 按字符截断 compactPrefix —— 省略号 / 按 rune / 不足 n 不加省略号。

func TestCompactPrefix_Ellipsis(t *testing.T) {
	if got := compactPrefix("abcdef", 3); got != "abc…" {
		t.Fatalf("compactPrefix(\"abcdef\", 3) = %q，期望 %q", got, "abc…")
	}
}

func TestCompactPrefix_RuneAndShort(t *testing.T) {
	if got := compactPrefix("中文字", 2); got != "中文…" {
		t.Fatalf("compactPrefix(\"中文字\", 2) = %q，期望 %q（应按字符截断）", got, "中文…")
	}
	if got := compactPrefix("ab", 5); got != "ab" {
		t.Fatalf("compactPrefix(\"ab\", 5) = %q，期望 %q（不足 n 不加省略号）", got, "ab")
	}
}
