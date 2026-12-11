package main

// code_show_symbol_test.go —— `code show --symbol` 的判据。
//
// 病：只认行号窗口 ⇒ 想读一个函数得先猜位置（E6d 实测 117 条消息 0 落件）。
// 判据：按名能取到**整段**声明，且头部带 文件:起-止；找不到要给候选。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const codeSymFixture = `package main

type demoThing struct{ A int }

func demoAlpha(x int) int {
	return x + 1
}

func (d *demoThing) demoMethod() int {
	return d.A
}

const demoConst = 7
`

func writeCodeSymFixture(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fixture.go")
	if err := os.WriteFile(p, []byte(codeSymFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCodeSymIndexFindsFunc(t *testing.T) {
	decs, err := codeSymIndex(writeCodeSymFixture(t))
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	var hit *codeSymDecl
	for i := range decs {
		if decs[i].Name == "demoAlpha" {
			hit = &decs[i]
		}
	}
	if hit == nil {
		t.Fatalf("没找到 demoAlpha（索引里只有 %d 条）", len(decs))
	}
	if hit.Kind != "func" {
		t.Fatalf("种类不对：%s（要 func）", hit.Kind)
	}
	if !strings.Contains(hit.Text, "return x + 1") {
		t.Fatalf("取到的不是整段函数体：%q", hit.Text)
	}
	if strings.Contains(hit.Text, "demoMethod") {
		t.Fatalf("取多了：把下一个函数也吞进来")
	}
	if hit.End <= hit.Start {
		t.Fatalf("行范围不成立：%d-%d", hit.Start, hit.End)
	}
}

func TestCodeSymIndexMethodName(t *testing.T) {
	decs, err := codeSymIndex(writeCodeSymFixture(t))
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	found := false
	for _, d := range decs {
		if d.Name == "demoThing.demoMethod" && d.Kind == "method" {
			found = true
		}
	}
	if !found {
		t.Fatalf("方法没按「接收者.名」入索引")
	}
}

func TestCodeSymCandidatesPrefix(t *testing.T) {
	decs, err := codeSymIndex(writeCodeSymFixture(t))
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	c := codeSymCandidates(decs, "demo")
	if len(c) < 3 {
		t.Fatalf("候选太少：%v（demoAlpha / demoThing.demoMethod / demoConst 都该命中）", c)
	}
}

func TestCodeSymIndexBadFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.go")
	if err := os.WriteFile(p, []byte("package main\nfunc {"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := codeSymIndex(p); err == nil {
		t.Fatalf("坏文件却解析成功（应当报错）")
	}
}
