package failcodes

import "testing"

// TestSixCodesMapping 六码逐条断言 NextStep 与设计稿映射一致。
func TestSixCodesMapping(t *testing.T) {
	cases := []struct {
		code Code
		want Next
		ok   bool
	}{
		{RejectedSchema, NextFixToken, true},
		{RejectedPerm, NextHuman, true},
		{RejectedResource, NextSwitchMachine, true},
		{ExecFailed, NextRedispatch, true},
		{Timeout, NextRedispatch, true},
		{Interrupted, NextRedispatch, true},
	}
	for _, tc := range cases {
		got, ok := NextStep(tc.code)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("NextStep(%q) = (%q, %v), want (%q, %v)", tc.code, got, ok, tc.want, tc.ok)
		}
	}
}

// TestUnknownCode 未知码 / 大小写敏感。
func TestUnknownCode(t *testing.T) {
	if _, ok := NextStep("X"); ok {
		t.Fatal(`NextStep("X") ok=true, want false`)
	}
	if _, ok := Parse("timeout"); ok {
		t.Fatal(`Parse("timeout") ok=true, want false (大小写敏感)`)
	}
	if _, ok := Parse("TIMEOUT"); !ok {
		t.Fatal(`Parse("TIMEOUT") ok=false, want true`)
	}
}

// TestAllHasSixUnique All() 长度 6 且互不重复。
func TestAllHasSixUnique(t *testing.T) {
	all := All()
	if len(all) != 6 {
		t.Fatalf("All() len = %d, want 6", len(all))
	}
	seen := make(map[Code]bool, len(all))
	for _, c := range all {
		if seen[c] {
			t.Fatalf("All() 含重复 %q", c)
		}
		seen[c] = true
	}
}

// TestEveryCodeHasNext 每个码都必须映射到非空 Next（负控：不许「码存在但没映射」）。
func TestEveryCodeHasNext(t *testing.T) {
	for _, c := range All() {
		next, ok := NextStep(c)
		if !ok {
			t.Fatalf("NextStep(%q) ok=false, want true", c)
		}
		if next == "" {
			t.Fatalf("NextStep(%q) next=%q, want non-empty", c, next)
		}
	}
}
