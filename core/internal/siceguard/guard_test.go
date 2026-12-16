package sliceguard

import (
	"strings"
	"testing"
)

func TestInScopeFile(t *testing.T) {
	s := Scope{SliceID: "agent", Paths: []string{"core/internal/agent"}}
	v := Check(s, "core/internal/agent/exec.go")
	if !v.Allowed || v.RedMark {
		t.Fatalf("期望允许且不标红，得到 Allowed=%v RedMark=%v Reason=%q", v.Allowed, v.RedMark, v.Reason)
	}
}

func TestOutOfScopeRedMarked(t *testing.T) {
	s := Scope{SliceID: "agent", Paths: []string{"core/internal/agent"}}
	v := Check(s, "core/internal/api/handlers.go")
	if v.Allowed || !v.RedMark {
		t.Fatalf("期望不允许且标红，得到 Allowed=%v RedMark=%v Reason=%q", v.Allowed, v.RedMark, v.Reason)
	}
	if !strings.Contains(v.Reason, "agent") {
		t.Fatalf("Reason 须含 slice id，得到 %q", v.Reason)
	}
	if !strings.Contains(v.Reason, "core/internal/api/handlers.go") {
		t.Fatalf("Reason 须含写入路径，得到 %q", v.Reason)
	}
}

func TestExactFileScope(t *testing.T) {
	// scope 只允许单文件：同目录其它件应被标红（证明不是按目录放行）
	s := Scope{SliceID: "core", Paths: []string{"core/internal/agent/exec.go"}}
	v := Check(s, "core/internal/agent/other.go")
	if v.Allowed || !v.RedMark {
		t.Fatalf("期望同目录其它件被标红，得到 Allowed=%v RedMark=%v Reason=%q", v.Allowed, v.RedMark, v.Reason)
	}
	// 同名的精确文件本身仍允许
	v = Check(s, "core/internal/agent/exec.go")
	if !v.Allowed || v.RedMark {
		t.Fatalf("期望精确文件允许，得到 Allowed=%v RedMark=%v Reason=%q", v.Allowed, v.RedMark, v.Reason)
	}
}

func TestTraversalRedMarked(t *testing.T) {
	s := Scope{SliceID: "agent", Paths: []string{"core/internal/agent"}}
	v := Check(s, "core/internal/agent/../../etc/passwd")
	if v.Allowed || !v.RedMark {
		t.Fatalf("期望标红，得到 Allowed=%v RedMark=%v Reason=%q", v.Allowed, v.RedMark, v.Reason)
	}
	if !strings.Contains(v.Reason, "越界路径") {
		t.Fatalf("Reason 须含「越界路径」，得到 %q", v.Reason)
	}
}

func TestAbsolutePathRedMarked(t *testing.T) {
	s := Scope{SliceID: "agent", Paths: []string{"core/internal/agent"}}
	v := Check(s, "/etc/passwd")
	if v.Allowed || !v.RedMark {
		t.Fatalf("期望标红，得到 Allowed=%v RedMark=%v Reason=%q", v.Allowed, v.RedMark, v.Reason)
	}
	if !strings.Contains(v.Reason, "越界路径") {
		t.Fatalf("Reason 须含「越界路径」，得到 %q", v.Reason)
	}
}

func TestDotSlashNormalized(t *testing.T) {
	s := Scope{SliceID: "agent", Paths: []string{"core/internal/agent"}}
	v := Check(s, "./core/internal/agent/exec.go")
	if !v.Allowed || v.RedMark {
		t.Fatalf("期望规范化后允许，得到 Allowed=%v RedMark=%v Reason=%q", v.Allowed, v.RedMark, v.Reason)
	}
}
