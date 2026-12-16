package codeopt

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckLOC(t *testing.T) {
	if !CheckLOC(100, 90).Pass {
		t.Fatal("CheckLOC(100,90) should pass")
	}
	if CheckLOC(90, 100).Pass {
		t.Fatal("CheckLOC(90,100) should fail")
	}
}

// TestErrGocognitMissing 用空 PATH + 空 HOME 制造"工具不存在"，不依赖本机有没有装。
func TestErrGocognitMissing(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("HOME", t.TempDir())
	_, _, _, err := CognitiveProfile("nonexistent.go")
	if !errors.Is(err, ErrGocognitMissing) {
		t.Fatalf("expected ErrGocognitMissing, got %v", err)
	}
}

// TestCognitiveProfileReal 本机装了 gocognit 就验真：sum > 0 且 sum == ΣperFunc。
func TestCognitiveProfileReal(t *testing.T) {
	if _, err := findGocognit(); err != nil {
		t.Skip("gocognit 未安装，跳过真实画像测试")
	}
	sum, longest, perFunc, err := CognitiveProfile("criteria.go")
	if err != nil {
		t.Fatalf("CognitiveProfile(criteria.go): %v", err)
	}
	if sum <= 0 || len(perFunc) == 0 {
		t.Fatalf("expected positive profile, got sum=%d funcs=%d", sum, len(perFunc))
	}
	if longest <= 0 {
		t.Fatalf("expected longest > 0, got %d", longest)
	}
	total := 0
	for _, v := range perFunc {
		total += v
	}
	if total != sum {
		t.Fatalf("sum mismatch: sum=%d ΣperFunc=%d", sum, total)
	}
}

func TestCheckC7(t *testing.T) {
	if CheckC7(10, 15, 5, 5).Pass {
		t.Fatal("sum increase must fail (F1)")
	}
	if CheckC7(10, 10, 5, 8).Pass {
		t.Fatal("longest increase must fail (F2)")
	}
	if !CheckC7(10, 10, 5, 5).Pass {
		t.Fatal("both ok must pass")
	}
}

func TestCheckC11(t *testing.T) {
	if CheckC11(0).Pass {
		t.Fatal("CheckC11(0) must fail")
	}
	if !CheckC11(0.5).Pass {
		t.Fatal("CheckC11(0.5) must pass")
	}
}

// TestFunctionCoverage 在**临时模块**里测，绝不对 codeopt 自己跑 go test
// （否则 go test 内再跑 go test 同一包 ⇒ 无限递归）。
func TestFunctionCoverage(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "pkg"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module tmpcov\n\ngo 1.21\n"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "pkg", "cov.go"),
		[]byte("package pkg\n\nfunc Covered() int { return 1 }\n\nfunc Untested() int { return 2 }\n"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "pkg", "cov_test.go"),
		[]byte("package pkg\n\nimport \"testing\"\n\nfunc TestCovered(t *testing.T) { if Covered() != 1 { t.Fatal(\"x\") } }\n"), 0o644))

	pct, err := FunctionCoverage(dir, "./pkg", "Covered")
	if err != nil {
		t.Fatalf("FunctionCoverage(Covered): %v", err)
	}
	if pct <= 0 {
		t.Fatalf("expected coverage > 0, got %f", pct)
	}

	if _, err := FunctionCoverage(dir, "./pkg", "NoSuchSymbol"); err == nil {
		t.Fatal("expected error for nonexistent symbol")
	}
}
