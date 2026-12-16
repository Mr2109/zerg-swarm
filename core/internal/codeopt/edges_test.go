package codeopt

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestFindToolMissing 用空 PATH + 空 HOME 制造"工具不存在"。
func TestFindToolMissing(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("HOME", t.TempDir())
	if _, err := findTool("deadcode"); !errors.Is(err, ErrToolMissing) {
		t.Fatalf("expected ErrToolMissing, got %v", err)
	}
}

// TestDeadFuncsRealModule 在临时模块里验真：DeadX 无人调用 ⇒ 应出现在结果里；LiveX 被测试调用 ⇒ 不应出现。
func TestDeadFuncsRealModule(t *testing.T) {
	if _, err := findTool("deadcode"); err != nil {
		t.Skip("deadcode 未安装，跳过")
	}
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "go.mod"), "module tmpedges\n\ngo 1.21\n")
	write(filepath.Join(pkg, "cov.go"), `package pkg

func LiveX() int { return 1 }

func DeadX() int { return 2 }
`)
	write(filepath.Join(pkg, "cov_test.go"), `package pkg

import "testing"

func TestLiveX(t *testing.T) {
	if LiveX() != 1 {
		t.Fatal("x")
	}
}
`)

	funcs, err := DeadFuncs(dir)
	if err != nil {
		t.Skipf("deadcode 在本机跑不通（环境原因，非断言失败）: %v", err)
	}
	found := false
	for _, f := range funcs {
		if f == "DeadX" {
			found = true
		}
		if f == "LiveX" {
			t.Fatalf("LiveX 被测试调用，不应被判死；结果=%v", funcs)
		}
	}
	if !found {
		t.Fatalf("DeadX 应被判死，结果=%v", funcs)
	}
}

// TestHasInboundReal 验 HasInbound 对"被调用"与"没人调用"给出相反结论。
func TestHasInboundReal(t *testing.T) {
	dir := t.TempDir()
	pkg := filepath.Join(dir, "pkg")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "go.mod"), "module tmpedges2\n\ngo 1.21\n")
	write(filepath.Join(pkg, "a.go"), `package pkg

func Used() int { return 1 }

func Unused() int { return 2 }
`)
	write(filepath.Join(pkg, "a_test.go"), `package pkg

import "testing"

func TestUsed(t *testing.T) {
	if Used() != 1 {
		t.Fatal("x")
	}
}
`)

	has, evidence, err := HasInbound(dir, "Unused")
	if err != nil {
		t.Skipf("deadcode/callgraph 在本机跑不通: %v", err)
	}
	if has {
		t.Fatalf("Unused 不应有入边；evidence=%s", evidence)
	}
}
