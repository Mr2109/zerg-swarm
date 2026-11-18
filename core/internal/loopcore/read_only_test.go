package loopcore

import "testing"

func TestIsReadOnlyToolCall(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want bool
	}{
		// 写类工具名（IsWriteTool 为真的那个名字）⇒ false
		{"write", map[string]any{"path": "a.go"}, false},
		{"fs_write", map[string]any{"path": "a.go"}, false},
		// zerg fs write … 这种子命令写法 ⇒ false
		{"zerg", map[string]any{"command": "zerg fs write a.go --content x --yes"}, false},
		{"zerg", map[string]any{"argv": []any{"zerg", "fs", "write", "a.go", "--yes"}}, false},
		// zerg code show … ⇒ true
		{"zerg", map[string]any{"command": "zerg code show a.go"}, true},
		{"zerg", map[string]any{"argv": []any{"zerg", "code", "show", "a.go"}}, true},
		// 中文 / 空参不要 panic
		{"只读工具", map[string]any{}, true},
		{"zerg", nil, true},
		{"", map[string]any{}, true},
	}
	for i, c := range cases {
		if got := isReadOnlyToolCall(c.name, c.args); got != c.want {
			t.Fatalf("第 %d 例：got=%v want=%v（name=%q）", i+1, got, c.want, c.name)
		}
	}
}
