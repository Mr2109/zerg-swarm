package loopcore

import "testing"

func TestIsWriteSubcommandCall(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want bool
	}{
		{"zerg", map[string]any{"command": "zerg fs write a.go --content x --yes"}, true},
		{"zerg", map[string]any{"argv": []any{"zerg", "fs", "write", "a.go", "--yes"}}, true},
		{"zerg", map[string]any{"command": "zerg dev edit --file a.go --from b.go"}, true},
		{"zerg", map[string]any{"command": "zerg fs read a.go"}, false},
		{"zerg", map[string]any{"command": "zerg fs run -- make test"}, false},
		{"zerg", map[string]any{"command": "zerg task ls"}, false},
		{"write", map[string]any{"path": "a.go"}, false}, // 其它工具名不该被这条判据认
		{"zerg", nil, false},
	}
	for i, c := range cases {
		if got := isWriteSubcommandCall(c.name, c.args); got != c.want {
			t.Fatalf("第 %d 例：got=%v want=%v（args=%v）", i+1, got, c.want, c.args)
		}
	}
}
