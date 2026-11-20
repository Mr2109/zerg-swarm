package chat

import "testing"

// 短指令约束（无标记词，但带动词/「一下」）判定——验收 TestConstraintShortImperative。
func TestConstraintShortImperative(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		// 四条例句：动词开头 → 真
		{"这个改成双路", true},
		{"按 A 走", true},
		{"先别动 ui", true},
		{"换 merge", true},
		// 两条例外：判 false（「读一下这个文件的功能」虽含「一下」但以「读」开头，读∉动词清单）
		{"今天天气不错", false},
		{"读一下这个文件的功能", false},
	}
	for _, c := range cases {
		got := isShortImperative(c.in)
		if got != c.want {
			t.Errorf("isShortImperative(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

