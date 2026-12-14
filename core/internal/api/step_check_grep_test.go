package api

import "testing"

// TestStepCheckVacuousGrepVariants —— `grep -E/-F/-n` 带具体件的判据必须算「真判据」。
//
// 实测事故（2026-12-14 · idea-…-58 / idea-…-30）：判据写成
//
//	grep -Eq '^verdict: (holds|rejected|needs_decision)$' reports/xxx.md
//
// 它不在断言白名单（只认 grep -q / grep -c）里 ⇒ 被判「无判据」⇒ 步永不收口，
// 任务空转 80–110 次 CLI 调用后仍不收口。这条用例锁死该口径。
func TestStepCheckVacuousGrepVariants(t *testing.T) {
	cases := []struct {
		cmd  string
		want bool // true = 判为无判据（恒真）
	}{
		{"grep -Eq '^verdict: (holds|rejected|needs_decision)$' reports/a.md", false},
		{"grep -q 'verdict: holds' reports/a.md", false},
		{"grep -c 'x' reports/a.md", false},
		{"grep -F 'old name' reports/a.md", false},
		// 裸搜（不带件）仍须判恒真 —— 这是 2026-12-13 就定下的口径，不能被本次放宽吃掉
		{"grep -q stuck", true},
		{"grep -Eq 'needs_decision'", true},
	}
	for _, c := range cases {
		if got := stepCheckVacuous(c.cmd); got != c.want {
			t.Fatalf("%q：应得 vacuous=%v，实得 %v", c.cmd, c.want, got)
		}
	}
}

// TestStepCheckAllowedGrep —— 判据白名单必须收 grep（带件的断言是常态写法）。
// 实测事故（2026-12-14）：`grep -Eq '^verdict: …' reports/x.md` 被判"不在白名单"⇒ rc=-1
// ⇒ 步永不收口，两条任务各空转 80/110 次。
func TestStepCheckAllowedGrep(t *testing.T) {
	ok, why := stepCheckAllowed("grep -Eq '^verdict: (holds|rejected|needs_decision)$' reports/a.md")
	if !ok {
		t.Fatalf("grep 判据应被放行，实际被拒：%s", why)
	}
	if ok, _ := stepCheckAllowed("curl http://example.com"); ok {
		t.Fatal("curl 不该在白名单里")
	}
	if ok, _ := stepCheckAllowed(""); ok {
		t.Fatal("空判据不该放行")
	}
}
