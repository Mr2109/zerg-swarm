package eggstore

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// ─────────────────── 端点清单**从代码现读**（✗ 不硬编静态表）───────────────────
//
// 判据为什么必须现读：手写的「写端点清单」会**慢慢过期** —— 新人加一个写端点时，
// 静态表照样绿。这里的做法：`go/parser` 扫本包**非测试**源 → 建包内调用图 →
// 标出「传递可达写系统调用」的函数 → 取其中的**导出**函数/方法名。
// ⇒ 新增写端点 ⇒ 清单自动多一个名字 ⇒ `TestCASWriteEndpointCoverage` 当场红，
// 直到有人为它补一条 symlink 夹具（这才叫「盖住每一个写端点」）。

// casSinkPkg — 直接落内容/改目录项的包级符号（**读**面无：`os.Open`/`os.ReadFile` 不在内）。
var casSinkPkg = map[string]bool{
	"os.OpenFile": true, "os.Create": true, "os.CreateTemp": true, "os.WriteFile": true,
	"os.Rename": true, "os.Remove": true, "os.RemoveAll": true, "os.Link": true,
	"os.Symlink": true, "os.Mkdir": true, "os.MkdirAll": true,
	"unix.Clonefile": true, "unix.Mkdirat": true, "unix.Renameat": true,
	"unix.Unlinkat": true, "unix.Linkat": true, "unix.Fclonefileat": true,
}

// casSinkLocal — 本包的写面原语（写在 `safefs*.go` 与 `atomic.go` 里）。
var casSinkLocal = map[string]bool{
	"writeFileAtomic": true, "createTempNoFollow": true, "renameNoFollow": true,
	"linkNoFollow": true, "removeNoFollow": true, "mkdirAllNoFollow": true,
	"openWriteNoFollow": true, "guardWriteTarget": true,
}

// casEndpoint — 清单里的一条（名字 ＋ 它直接调到的写面符号，报错时点名用）。
type casEndpoint struct {
	Name  string
	Sinks []string
}

// discoverCASWriteEndpoints 现读本包源码，返回「写端点」清单（导出函数/方法，按名排序）。
func discoverCASWriteEndpoints(t *testing.T) []casEndpoint {
	t.Helper()
	dir := casPackageDir(t)
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatalf("现读源码失败（%s）：%v", dir, err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("期望恰好一个包，实读 %d 个：%s", len(pkgs), dir)
	}
	type fn struct {
		key   string
		decl  *ast.FuncDecl
		calls []string
	}
	funcs := map[string]*fn{}
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				key := fd.Name.Name
				if fd.Recv != nil && len(fd.Recv.List) > 0 {
					if recv := recvTypeName(fd.Recv.List[0].Type); recv != "" {
						key = recv + "." + fd.Name.Name
					}
				}
				funcs[key] = &fn{key: key, decl: fd, calls: callsIn(fd.Body)}
			}
		}
	}
	// 名字 → 候选实现（方法按方法名兜配：`s.Roster.SetState(...)` 的接收者类型静态不可知）。
	byName := map[string][]string{}
	for key := range funcs {
		short := key
		if i := strings.LastIndex(key, "."); i >= 0 {
			short = key[i+1:]
		}
		byName[short] = append(byName[short], key)
	}

	sinkHit := func(f *fn) []string {
		var hit []string
		for _, c := range f.calls {
			if casSinkPkg[c] || casSinkLocal[c] {
				hit = append(hit, c)
			}
		}
		return hit
	}
	// 不动点传播：f 调到 g 且 g 是写面 ⇒ f 也是写面。
	reaches := map[string][]string{}
	for k, f := range funcs {
		if h := sinkHit(f); len(h) > 0 {
			reaches[k] = h
		}
	}
	for changed := true; changed; {
		changed = false
		for k, f := range funcs {
			if _, ok := reaches[k]; ok {
				continue
			}
			for _, c := range f.calls {
				for _, target := range byName[c] {
					if h, ok := reaches[target]; ok {
						reaches[k] = append([]string{"→" + c}, h...)
						changed = true
						break
					}
				}
				if _, ok := reaches[k]; ok {
					break
				}
			}
		}
	}

	var out []casEndpoint
	for k, h := range reaches {
		short := k
		if i := strings.LastIndex(k, "."); i >= 0 {
			short = k[i+1:]
		}
		if !ast.IsExported(short) {
			continue
		}
		out = append(out, casEndpoint{Name: k, Sinks: dedupStrings(h)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// casPackageDir 本测试所在的包目录（现读源码的根）。
func casPackageDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("取工作目录失败：%v", err)
	}
	abs, err := filepath.Abs(wd)
	if err != nil {
		t.Fatalf("取绝对路径失败：%v", err)
	}
	return abs
}

// recvTypeName 接收者类型名（`*Store` ⇒ `Store`）。
func recvTypeName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.StarExpr:
		return recvTypeName(v.X)
	case *ast.Ident:
		return v.Name
	case *ast.IndexExpr:
		return recvTypeName(v.X)
	}
	return ""
}

// callsIn 收集函数体里的调用名（`pkg.Fn` 归一成 `pkg.Fn`，方法归一成方法名）。
func callsIn(body *ast.BlockStmt) []string {
	var out []string
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			out = append(out, fun.Name)
		case *ast.SelectorExpr:
			// 只归一「包名.函数」这一形；接收者变量（s / r / g / l）不认包名 ⇒ 取方法名。
			if id, ok := fun.X.(*ast.Ident); ok {
				out = append(out, id.Name+"."+fun.Sel.Name)
			}
			out = append(out, fun.Sel.Name)
		}
		return true
	})
	return out
}

// dedupStrings 去重保序。
func dedupStrings(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, x)
	}
	return out
}

// TestCASWriteEndpointInventory 只打印现读清单（人面核对面；判据在 Coverage）。
func TestCASWriteEndpointInventory(t *testing.T) {
	eps := discoverCASWriteEndpoints(t)
	for _, e := range eps {
		t.Logf("%s ← %s", e.Name, strings.Join(e.Sinks, ","))
	}
	if len(eps) == 0 {
		t.Fatal("现读清单为空 —— 解析面失效（空转假覆盖）")
	}
	fmt.Printf("现读写端点数 = %d\n", len(eps))
}
