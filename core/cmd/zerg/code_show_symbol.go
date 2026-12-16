package main

// code_show_symbol.go —— `zerg code show <文件> --symbol <名>`：**按符号名取整段函数体**。
//
// 病（实测 E6d：117 条消息 / 0 个落件）：`code show` 只认 `件:行` / `件:起-止` / `件`，
// 想读一个函数就必须先猜行号或在 3600 行里搜窗口 —— 光找位置就把轮次烧光。
//
// 本件的口径：
//   - `go/parser` 解析，按名找 **func / method / type / var / const** 的顶层声明
//   - 打印 `文件:起-止` 头（可直接接续 `code show 文件:行` 读别处）+ 整段声明源码
//   - 找不到 ⇒ rc=2，并给「你是不是要」候选（同名前后缀 / 包含关系）
//   - 只读，不写盘

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// codeSymDecl —— 一处命中的声明。
type codeSymDecl struct {
	Name  string
	Kind  string // func / method / type / var / const
	Start int    // 1 起
	End   int
	Text  string
}

// codeSymIndex 解析一个文件里的全部顶层声明（含方法）。
func codeSymIndex(path string) ([]codeSymDecl, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	lineOf := func(p token.Pos) int { return fset.Position(p).Line }
	var out []codeSymDecl
	for _, d := range f.Decls {
		switch dd := d.(type) {
		case *ast.FuncDecl:
			name, kind := dd.Name.Name, "func"
			if dd.Recv != nil && len(dd.Recv.List) > 0 {
				kind = "method"
				if rn := recvTypeName(dd.Recv.List[0].Type); rn != "" {
					name = rn + "." + name
				}
			}
			out = append(out, codeSymDecl{
				Name: name, Kind: kind,
				Start: lineOf(dd.Pos()), End: lineOf(dd.End()),
				Text: sliceLines(src, lineOf(dd.Pos()), lineOf(dd.End())),
			})
		case *ast.GenDecl:
			kind := strings.ToLower(dd.Tok.String()) // type / var / const
			for _, sp := range dd.Specs {
				switch s := sp.(type) {
				case *ast.TypeSpec:
					out = append(out, codeSymDecl{
						Name: s.Name.Name, Kind: kind,
						Start: lineOf(dd.Pos()), End: lineOf(dd.End()),
						Text: sliceLines(src, lineOf(dd.Pos()), lineOf(dd.End())),
					})
				case *ast.ValueSpec:
					for _, n := range s.Names {
						out = append(out, codeSymDecl{
							Name: n.Name, Kind: kind,
							Start: lineOf(dd.Pos()), End: lineOf(dd.End()),
							Text: sliceLines(src, lineOf(dd.Pos()), lineOf(dd.End())),
						})
					}
				}
			}
		}
	}
	return out, nil
}

func recvTypeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return recvTypeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return recvTypeName(t.X)
	case *ast.IndexListExpr:
		return recvTypeName(t.X)
	}
	return ""
}

// sliceLines 取 [s,e] 行（两端含）。
func sliceLines(src []byte, s, e int) string {
	lines := strings.Split(string(src), "\n")
	if s < 1 {
		s = 1
	}
	if e > len(lines) {
		e = len(lines)
	}
	if s > e {
		return ""
	}
	return strings.Join(lines[s-1:e], "\n")
}

// codeSymCandidates 找不到时给候选：同名忽略大小写 / 前后缀 / 包含关系。
func codeSymCandidates(all []codeSymDecl, want string) []string {
	lw := strings.ToLower(want)
	var hit []string
	for _, d := range all {
		ln := strings.ToLower(d.Name)
		if ln == lw || strings.Contains(ln, lw) || strings.Contains(lw, ln) {
			hit = append(hit, fmt.Sprintf("%s（%s · 行 %d-%d）", d.Name, d.Kind, d.Start, d.End))
		}
	}
	sort.Strings(hit)
	return hit
}

// codeShowSymbolRun 实现 `code show <文件> --symbol <名>`。
func codeShowSymbolRun(inv *invocation, stdout, stderr io.Writer) int {
	want := strings.TrimSpace(inv.flagVal("--symbol"))
	if want == "" {
		inv.setErr("usage", "bad_symbol", "--symbol 值为空")
		fmt.Fprintf(stderr, "%s: `--symbol` 要给一个符号名（例：--symbol taskDoneFind）⇒ 退码 2\n", progName)
		return exitUsage
	}
	if len(inv.args) == 0 || strings.TrimSpace(inv.args[0]) == "" {
		inv.setErr("usage", "missing_target", "缺 <文件>")
		fmt.Fprintf(stderr, "%s: `--symbol` 要配一个文件：zerg code show <文件> --symbol %s ⇒ 退码 2\n", progName, want)
		return exitUsage
	}
	path := strings.TrimSpace(inv.args[0])
	if strings.Contains(path, ":") {
		inv.setErr("usage", "symbol_with_line_target", "--symbol 只配纯件名")
		fmt.Fprintf(stderr, "%s: `--symbol` 只配**纯件名**（别给 件:行）：%q ⇒ 退码 2\n", progName, path)
		return exitUsage
	}
	decs, err := codeSymIndex(path)
	if err != nil {
		inv.setErr("failed", "symbol_parse_failed", err.Error())
		fmt.Fprintf(stderr, "%s: 解析失败（不是可解析的 Go 件？）：%v ⇒ 退码 1；件要按**仓根相对完整路径写全**（带目录，如 core/internal/api/chat_turn_lease.go），只给文件名找不到 ⇒ 先用 `zerg code find <名>` 定位\n", progName, err)
		return exitFail
	}
	var hits []codeSymDecl
	for _, d := range decs {
		if d.Name == want {
			hits = append(hits, d)
		}
	}
	if len(hits) == 0 {
		cand := codeSymCandidates(decs, want)
		inv.setErr("failed", "symbol_not_found", fmt.Sprintf("%s 里没有 %q", filepath.Base(path), want))
		fmt.Fprintf(stderr, "%s: 在 %s 里没找到符号 %q ⇒ 退码 2\n", progName, path, want)
		if len(cand) > 0 {
			fmt.Fprintf(stderr, "你是不是要（照抄其中一条）：\n")
			for i, c := range cand {
				if i >= 8 {
					break
				}
				fmt.Fprintf(stderr, "  · %s\n", c)
			}
		}
		return exitUsage
	}
	for i, h := range hits {
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		fmt.Fprintf(stdout, "── %s:%d-%d · %s %s ──\n", path, h.Start, h.End, h.Kind, h.Name)
		fmt.Fprint(stdout, h.Text)
		if !strings.HasSuffix(h.Text, "\n") {
			fmt.Fprintln(stdout)
		}
	}
	return exitOK
}
