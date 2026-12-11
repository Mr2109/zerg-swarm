package loopcore

import (
	"strings"
	"testing"
)

// 按文件计数的牙（2026-11-29 · 拆墙补门）。
//
// 要守住四条：
//  1. 第 1、2 次不提示（免得误伤「先读签名、再读实现」这种正常两步）
//  2. 第 3 次提示，且文案带次数与文件名
//  3. **换参数仍算同一文件** <- 本件的核心牙（`seenCalls` 做不到这条）
//  4. 写类工具不计数（改-验-再改是正常的，计了会天天误报）
func TestNoteFileRead_BasicCounting(t *testing.T) {
	counts := map[string]int{}
	args := map[string]any{"path": "a/b.go"}

	if _, n, warn := noteFileRead(counts, "read", args); n != 1 || warn {
		t.Fatalf("第 1 次要 n=1 且不提示，实得 n=%d warn=%v", n, warn)
	}
	if _, n, warn := noteFileRead(counts, "read", args); n != 2 || warn {
		t.Fatalf("第 2 次要 n=2 且不提示，实得 n=%d warn=%v", n, warn)
	}
	p, n, warn := noteFileRead(counts, "read", args)
	if n != fileSpinN || !warn {
		t.Fatalf("第 %d 次要提示，实得 n=%d warn=%v", fileSpinN, n, warn)
	}
	if p != "a/b.go" {
		t.Fatalf("路径要原样带回，实得 %q", p)
	}
	msg := fileSpinWarn(p, n)
	for _, want := range []string{"3", "a/b.go", "换了行号"} {
		if !strings.Contains(msg, want) {
			t.Errorf("提示文案缺 %q：%s", want, msg)
		}
	}
}

// 核心牙：换参数（换行号窗口）仍是同一文件。
func TestNoteFileRead_ChangeArgsStillSameFile(t *testing.T) {
	counts := map[string]int{}
	calls := []map[string]any{
		{"command": "code show", "argv": []any{"x.go:795"}},
		{"command": "code show", "argv": []any{"x.go:795", "--ctx", "16"}},
		{"command": "code show", "argv": []any{"x.go:790", "--ctx", "20"}},
	}
	warned := false
	var lastN int
	for i, a := range calls {
		_, n, warn := noteFileRead(counts, "zerg", a)
		lastN = n
		if i < fileSpinN-1 && warn {
			t.Fatalf("第 %d 次不该提示（还没到 %d）", i+1, fileSpinN)
		}
		if warn {
			warned = true
		}
	}
	if !warned {
		t.Fatalf("换了行号窗口仍是同一文件，第 %d 次必须提示（现 n=%d）—— 这就是 seenCalls 漏掉的那条路", fileSpinN, lastN)
	}
}

// 写类工具不计数。
func TestNoteFileRead_WriteToolNotCounted(t *testing.T) {
	counts := map[string]int{}
	args := map[string]any{"path": "a/b.go", "content": "x"}
	for i := 0; i < 5; i++ {
		p, n, warn := noteFileRead(counts, "write_file", args)
		if p != "" || n != 0 || warn {
			t.Fatalf("写类工具不该计数，实得 p=%q n=%d warn=%v", p, n, warn)
		}
	}
	if len(counts) != 0 {
		t.Fatalf("写类工具不该在 counts 里留痕：%v", counts)
	}
}

func TestExtractReadPath_Forms(t *testing.T) {
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"read", map[string]any{"path": "x.go"}, "x.go"},
		{"read_file", map[string]any{"path": "d/x.go"}, "d/x.go"},
		{"zerg", map[string]any{"command": "code show", "argv": []any{"x.go:795"}}, "x.go"},
		{"zerg", map[string]any{"command": "code show", "argv": []any{"x.go:795-830"}}, "x.go"},
		{"zerg", map[string]any{"command": "code show", "argv": []any{"a.go:1,b.go:2"}}, "a.go"},
		{"zerg", map[string]any{"command": "code show", "file": "f.go", "argv": []any{"--outline"}}, "f.go"},
		{"zerg", map[string]any{"command": "agent ls", "argv": []any{}}, ""},
		{"write_file", map[string]any{"path": "x.go"}, ""},
		{"read", nil, ""},
	}
	for _, c := range cases {
		if got := extractReadPath(c.tool, c.args); got != c.want {
			t.Errorf("%s %v => %q，要 %q", c.tool, c.args, got, c.want)
		}
	}
}
