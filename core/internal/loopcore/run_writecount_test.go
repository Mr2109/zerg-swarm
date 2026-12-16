package loopcore

import "testing"

func TestIsWriteSubcommandCall(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want bool
	}{
		// ★ 2026-12-10：处置意见 = 状态写（实测 4 条 cid 真变 expired，却曾判 tool写=0）
		{"zerg", map[string]any{"command": "zerg gap idea discard CAND-20261207-116 --yes"}, true},
		{"zerg", map[string]any{"argv": []any{"gap", "idea", "promote", "CAND-x", "--symptom", "s"}}, true},
		{"zerg", map[string]any{"command": "zerg gap add --symptom x --handmade y"}, true},
		{"zerg", map[string]any{"command": "zerg task submit --desc x --slice-id OPT-1"}, true},
		{"zerg", map[string]any{"command": "zerg gap idea ls --limit 5"}, false},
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
