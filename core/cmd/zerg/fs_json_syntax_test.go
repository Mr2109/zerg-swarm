// fs_json_syntax_test.go —— GAP-20261110-04 的判据（写面自检覆盖 .json）。
//
// 病：写面写后自检只覆盖 .go（go/parser），坏 JSON 能进树，只能等下游 build/运行才发现。
//
// 判据：
//  1. 坏 .json ⇒ 返回错误（拒落件）；
//  2. 好 .json ⇒ 放行（✗ 别把正常件也拦了）；
//  3. .go 行为不变：坏的仍拦、好的仍放；
//  4. 其它后缀（.md/.txt）不被误拦（它们本来就没有语法自检）。
package main

import "testing"

func TestLintWriteSyntaxJSON(t *testing.T) {
	if err := lintGoSyntaxCLI("x.json", []byte(`{"a":1`)); err == nil {
		t.Fatal("① 坏 JSON 必须被拦（现在会直接进树）")
	}
	if err := lintGoSyntaxCLI("x.json", []byte(`{"a":1}`)); err != nil {
		t.Fatalf("② 好 JSON 不该被拦：%v", err)
	}
	if err := lintGoSyntaxCLI("x.go", []byte("package main\nfunc f() {")); err == nil {
		t.Fatal("③ 坏 Go 必须仍被拦")
	}
	if err := lintGoSyntaxCLI("x.go", []byte("package main\nfunc f() {}\n")); err != nil {
		t.Fatalf("③ 好 Go 不该被拦：%v", err)
	}
	if err := lintGoSyntaxCLI("x.md", []byte("# 坏不了的 markdown {\n")); err != nil {
		t.Fatalf("④ .md 不该被判语法：%v", err)
	}
}
