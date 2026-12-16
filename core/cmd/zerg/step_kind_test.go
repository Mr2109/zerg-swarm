package main

import "testing"

// TestStepKindParsed —— D18 判据①：`--step "kind=…: …"` 要把 output_kind 带进请求体。
func TestStepKindParsed(t *testing.T) {
	cases := []struct {
		raw      string
		wantKind string
		wantOut  string
		wantText string
	}{
		{"kind=check: test -f a.txt", "check", "check", "test -f a.txt"},
		{"kind=doc: 写一份报告", "do", "doc", "写一份报告"},
		{"kind=code: 改 core/x.go", "do", "code", "改 core/x.go"},
		{"do: 普通步", "do", "", "普通步"},
		{"check: test 1 -eq 1", "check", "", "test 1 -eq 1"},
	}
	for _, c := range cases {
		inv := &invocation{steps: []string{c.raw}, stepsDeclared: true}
		body, err := taskSubmitBody(inv)
		if err != nil {
			t.Fatalf("%q 组装请求体失败：%v", c.raw, err)
		}
		if !containsSub(body, `"kind":"`+c.wantKind+`"`) {
			t.Fatalf("%q ⇒ kind 应为 %s，body=%s", c.raw, c.wantKind, body)
		}
		if c.wantOut != "" && !containsSub(body, `"output_kind":"`+c.wantOut+`"`) {
			t.Fatalf("%q ⇒ output_kind 应为 %s，body=%s", c.raw, c.wantOut, body)
		}
		if c.wantOut == "" && containsSub(body, "output_kind") {
			t.Fatalf("%q ⇒ 未声明时不该带 output_kind，body=%s", c.raw, body)
		}
		if !containsSub(body, c.wantText) {
			t.Fatalf("%q ⇒ 文本应为 %q，body=%s", c.raw, c.wantText, body)
		}
	}
}

func containsSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
