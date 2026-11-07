package chat

import (
	"strings"
	"testing"
)

// TestTruncRunes 回归：中文行长于 n 字节但短于 n rune —— 旧码在此必崩。
func TestTruncRunes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		// ★ 事故原形：60 个汉字 = 180 字节，rune 数 60 < 150 ⇒ 不该截、更不该崩
		{"中文60字180字节", strings.Repeat("虫", 60), 150, strings.Repeat("虫", 60)},
		// 恰好 150 rune（450 字节）——边界不应截
		{"中文恰好150字", strings.Repeat("虫", 150), 150, strings.Repeat("虫", 150)},
		// 151 rune ⇒ 截 150 + 省略号
		{"中文151字", strings.Repeat("虫", 151), 150, strings.Repeat("虫", 150) + "…"},
		{"ASCII 200 字", strings.Repeat("a", 200), 150, strings.Repeat("a", 150) + "…"},
		{"短串不动", "短", 150, "短"},
		{"空串", "", 150, ""},
		{"n=0 返回空", "abc", 0, ""},
		// emoji（4 字节）也不许切半
		{"emoji", strings.Repeat("🐛", 10), 5, strings.Repeat("🐛", 5) + "…"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := truncRunes(c.in, c.n, "…"); got != c.want {
				t.Fatalf("want %q got %q", c.want, got)
			}
			if c.in != "" && c.n > 0 {
				if !strings.HasPrefix(c.in, strings.TrimSuffix(truncRunes(c.in, c.n, "…"), "…")) {
					t.Fatalf("截断结果不是原文前缀")
				}
			}
		})
	}
}

// TestTruncRunes_NoPanicOnCJKBoundary —— 不 panic 才是核心判据（旧码在此 panic）。
func TestTruncRunes_NoPanicOnCJKBoundary(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("截断中文时 panic：%v", r)
		}
	}()
	for _, n := range []int{1, 50, 99, 100, 149, 150, 151, 1000} {
		for _, s := range []string{
			strings.Repeat("虫族对话", 40), // 160 rune / 480 字节
			strings.Repeat("虫", 128),   // 128 rune（事故栈里的 capacity 数）
			strings.Repeat("虫", 129),
			"混杂 ASCII 与 中文 abc " + strings.Repeat("字", 200),
		} {
			_ = truncRunes(s, n, "…")
		}
	}
}
