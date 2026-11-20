package write

import "testing"

// TestLintJSONSyntax —— 写后自检的 .json 分支（2026-11-21 补）。
//
// 病灶：原来 lintGoSyntax 只判 .go，非 .go 一律 return nil ⇒ 坏 JSON 直通写面
// （实测 `fs write` 写坏 json rc=0）。这里把四个边界钉死：坏 JSON 必拒 / 好 JSON 放行 /
// .go 分支不受影响 / 其它后缀照旧放行（本函数不负责它们）。
func TestLintJSONSyntax(t *testing.T) {
	cases := []struct {
		name    string
		path    string
		data    string
		wantErr bool
	}{
		{"坏 JSON：尾逗号", "x.json", `{"a":1,}`, true},
		{"坏 JSON：未闭合", "x.json", `{"a":`, true},
		{"好 JSON：对象", "x.json", `{"a":1}`, false},
		{"好 JSON：空数组", "x.json", `[]`, false},
		{"坏 Go 仍拒", "x.go", "package x\nfunc(", true},
		{"好 Go 放行", "x.go", "package x\n", false},
		{"其它后缀不管", "x.txt", "not json at all {{{", false},
	}
	for _, c := range cases {
		err := lintGoSyntax(c.path, []byte(c.data))
		if (err != nil) != c.wantErr {
			t.Fatalf("%s：期望 wantErr=%v，实得 err=%v", c.name, c.wantErr, err)
		}
	}
}
