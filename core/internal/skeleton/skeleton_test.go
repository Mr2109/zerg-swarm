package skeleton

import (
	"strings"
	"testing"
)

// 骨架的行号准不准，是整个「证据分层」方案的地基（设计稿 §4.6 P0 前提）。
// 行号偏一格，取件口 `code show <件>:<行>` 就全部错位，模型拿到的不是它要的那段。
// 本文件钉四条：
//
//	① 行号从 1 起且与源文件逐行对齐（含 CRLF / BOM）
//	② Go 方法要带接收者（Manager.doStart 而不是 doStart —— 同名方法会混）
//	③ 跨行参数列表要拼成一行完整签名（否则模型看不出它收什么、返回什么）
//	④ 截断按**符号数**且自报（Truncated / TruncatedAt / TotalSymbols / Unclassified）

func TestExtract_GoLineNumbersExact(t *testing.T) {
	src := `package demo

// Foo 注释
func Foo() {}

type Bar struct {
	X int
}

// (b *Bar) Do — 注释不是符号
func (b *Bar) Do(in string, out []int) (int, error) {
	return 0, nil
}

const (
	A = 1
	B = 2
)
`
	o := Extract("demo.go", []byte(src))

	if o.Language != "go" {
		t.Fatalf("语言应为 go，实得 %s", o.Language)
	}

	want := map[string]int{
		"Foo":    4,  // 第 4 行
		"Bar":    6,  // type Bar
		"Bar.Do": 11, // method，带接收者（第 10 行是注释，不算符号）
	}
	got := map[string]int{}
	for _, s := range o.Symbols {
		got[s.Name] = s.Line
	}
	for name, line := range want {
		if got[name] != line {
			t.Errorf("%s 应在第 %d 行，实得 %d（全部：%v）", name, line, got[name], got)
		}
	}

	// 行号必须能在源文件里逐字对上
	lines := strings.Split(src, "\n")
	for _, s := range o.Symbols {
		if s.Line < 1 || s.Line > len(lines) {
			t.Errorf("%s 行号 %d 越界（共 %d 行）", s.Name, s.Line, len(lines))
			continue
		}
		actual := lines[s.Line-1]
		if !strings.Contains(actual, strings.TrimPrefix(s.Name, "Bar.")) &&
			!strings.Contains(actual, "type") && !strings.Contains(actual, "const") {
			t.Errorf("%s 报的第 %d 行内容是 %q，对不上", s.Name, s.Line, actual)
		}
	}
}

func TestExtract_CRLFBOM(t *testing.T) {
	// BOM + CRLF：不剥 BOM 首行符号会漏抽；不剥 \r 行号会对但内容带脏字符
	src := "\xEF\xBB\xBFpackage demo\r\n\r\nfunc First() {}\r\n\r\nfunc Second() {}\r\n"
	o := Extract("x.go", []byte(src))

	if len(o.Symbols) != 2 {
		t.Fatalf("BOM+CRLF 下应抽到 2 个符号，实得 %d：%+v", len(o.Symbols), o.Symbols)
	}
	if o.Symbols[0].Name != "First" || o.Symbols[0].Line != 3 {
		t.Errorf("First 应在第 3 行，实得 %d（%s）", o.Symbols[0].Line, o.Symbols[0].Name)
	}
	if o.Symbols[1].Name != "Second" || o.Symbols[1].Line != 5 {
		t.Errorf("Second 应在第 5 行，实得 %d（%s）", o.Symbols[1].Line, o.Symbols[1].Name)
	}
	// 签名不许带 \r
	for _, s := range o.Symbols {
		if strings.Contains(s.Signature, "\r") {
			t.Errorf("%s 签名带 \\r：%q", s.Name, s.Signature)
		}
	}
}

func TestExtract_MultilineGoSignature(t *testing.T) {
	src := `package demo

func Multi(
	a int,
	b string,
) (map[string]any, error) {
	return nil, nil
}
`
	o := Extract("x.go", []byte(src))
	if len(o.Symbols) != 1 {
		t.Fatalf("应 1 个符号，实得 %d", len(o.Symbols))
	}
	sig := o.Symbols[0].Signature
	for _, want := range []string{"func Multi", "a int", "b string", "map[string]any"} {
		if !strings.Contains(sig, want) {
			t.Errorf("跨行签名拼接漏了 %q：%q", want, sig)
		}
	}
	if strings.Contains(sig, "{") {
		t.Errorf("签名不许带函数体开头：%q", sig)
	}
}

func TestExtract_TruncateBySymbolCount(t *testing.T) {
	var b strings.Builder
	b.WriteString("package demo\n\n")
	for i := 0; i < MaxSymbols+30; i++ {
		b.WriteString("func F")
		b.WriteString(strings.Repeat("x", 1))
		b.WriteString(itoa(i))
		b.WriteString("() {}\n")
	}
	o := Extract("x.go", []byte(b.String()))

	if !o.Truncated {
		t.Error("超过 MaxSymbols 必须标 Truncated")
	}
	if o.TruncatedAt != MaxSymbols {
		t.Errorf("TruncatedAt 应为 %d，实得 %d", MaxSymbols, o.TruncatedAt)
	}
	if len(o.Symbols) != MaxSymbols {
		t.Errorf("截断后应留 %d 个，实得 %d", MaxSymbols, len(o.Symbols))
	}
	if o.TotalSymbols != MaxSymbols+30 {
		t.Errorf("TotalSymbols 应报截断前真值 %d，实得 %d（清单要靠它写「共 N 个」）", MaxSymbols+30, o.TotalSymbols)
	}
}

func TestExtract_UnknownLanguage(t *testing.T) {
	o := Extract("data.bin", []byte("a\nb\n\nc\n"))
	if o.Language != "unknown" {
		t.Errorf("语言应 unknown，实得 %s", o.Language)
	}
	if len(o.Symbols) != 0 {
		t.Errorf("未知语言不该给符号，实得 %d", len(o.Symbols))
	}
	if o.Unclassified != 3 {
		t.Errorf("未归类应数非空行 3，实得 %d", o.Unclassified)
	}
}

func TestExtract_UnclassifiedCounted(t *testing.T) {
	src := "package demo\n\nfunc A() {\n\tx := 1\n\t_ = x\n}\n"
	o := Extract("x.go", []byte(src))
	// func A 占 1 行；空行 1；其余 4 行（函数体）未归类
	if o.Unclassified != 4 {
		t.Errorf("未归类应为 4（函数体 4 行），实得 %d", o.Unclassified)
	}
}

func TestExtract_Markdown(t *testing.T) {
	src := "# 一\n正文\n## 二\n正文\n### 三\n"
	o := Extract("x.md", []byte(src))
	if o.Language != "markdown" {
		t.Fatalf("语言应 markdown，实得 %s", o.Language)
	}
	if len(o.Symbols) != 3 {
		t.Fatalf("应 3 个标题，实得 %d", len(o.Symbols))
	}
	if o.Symbols[0].Line != 1 || o.Symbols[1].Line != 3 || o.Symbols[2].Line != 5 {
		t.Errorf("标题行号错：%+v", o.Symbols)
	}
}

// itoa —— 避免为测试引 strconv 之外的东西（保持本文件依赖最小）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}
