package sliceguard

import (
	"strings"
	"testing"
)

// J9 判据：子对话越出 slice 的写入被回执标红。
func TestCheck(t *testing.T) {
	dirScope := Scope{SliceID: "s-agent", Paths: []string{"core/internal/agent"}}
	fileScope := Scope{SliceID: "s-one", Paths: []string{"core/cmd/zerg/x.go"}}

	t.Run("in_scope_file", func(t *testing.T) {
		v := Check(dirScope, "core/internal/agent/exec.go")
		if !v.Allowed || v.RedMark {
			t.Fatalf("应允许且不标红，实得 %+v", v)
		}
	})

	t.Run("out_of_scope_red_marked", func(t *testing.T) {
		v := Check(dirScope, "core/internal/api/handlers.go")
		if v.Allowed || !v.RedMark {
			t.Fatalf("越界必须标红，实得 %+v", v)
		}
		if !strings.Contains(v.Reason, "s-agent") || !strings.Contains(v.Reason, "handlers.go") {
			t.Fatalf("Reason 应含 slice id 与路径，实得 %q", v.Reason)
		}
	})

	t.Run("exact_file_scope", func(t *testing.T) {
		if v := Check(fileScope, "core/cmd/zerg/x.go"); !v.Allowed {
			t.Fatalf("精确件同件应允许，实得 %+v", v)
		}
		if v := Check(fileScope, "core/cmd/zerg/y.go"); v.Allowed || !v.RedMark {
			t.Fatalf("同目录其它件必须标红，实得 %+v", v)
		}
	})

	t.Run("traversal_red_marked", func(t *testing.T) {
		v := Check(dirScope, "core/internal/agent/../../etc/passwd")
		if v.Allowed || !v.RedMark {
			t.Fatalf("含 .. 必须标红，实得 %+v", v)
		}
		if !strings.Contains(v.Reason, "越界路径") {
			t.Fatalf("Reason 应含「越界路径」，实得 %q", v.Reason)
		}
	})

	t.Run("absolute_path_red_marked", func(t *testing.T) {
		v := Check(dirScope, "/etc/passwd")
		if v.Allowed || !v.RedMark {
			t.Fatalf("绝对路径必须标红，实得 %+v", v)
		}
	})

	t.Run("dot_slash_normalized", func(t *testing.T) {
		if v := Check(dirScope, "./core/internal/agent/exec.go"); !v.Allowed {
			t.Fatalf("./ 前缀应被规范化后允许，实得 %+v", v)
		}
	})
}

// J9 同名判据（§16 逐字名）：子对话越出 slice 的写入被回执标红。
func TestSliceBoundary(t *testing.T) {
	s := Scope{SliceID: "s-1", Paths: []string{"core/internal/agent"}}
	if v := Check(s, "core/internal/agent/exec.go"); !v.Allowed {
		t.Fatalf("范围内写入应放行，实得 %+v", v)
	}
	v := Check(s, "core/internal/api/chat_handlers.go")
	if v.Allowed || !v.RedMark {
		t.Fatalf("越界写入必须被标红，实得 %+v", v)
	}
	if v.Reason == "" {
		t.Fatal("标红必须带原因（回执要能引用）")
	}
}
