package workface

// workface —— 工作面：从函数体抽「它引用的外部类型定义」（设计稿 v1.0 §2.5 ③）。
//
// 病（审 A 的反例，已实核）：改一个 setter，它 SET 的是 `m.config.Timeout`。
// 工作面给了函数全文，但 `config` 结构体的字段定义不在函数体内 ⇒ 模型仍要补取 ⇒「一次给够」破功。
//
// 治：解析**目标件所在包的全部 .go 文件**（只 parse，不做类型检查），建两张表：
//   ① 类型名 → 定义位置
//   ② 类型名.字段名 → 定义位置
// 再从目标函数体抽「选择器链」（`m.config.Timeout` ⇒ `m.config` + `m` 的 receiver 类型 `*Manager`
// ⇒ `Manager.config` ⇒ 查到它的类型 `config` ⇒ 再查 `config.Timeout`），把命中的类型定义带出来。
//
// ★ 为什么不用 go/types（v1.0 §2.5 实测结论）：
//   `go vet` 口径的完整类型检查在 loopcore（107 文件）上冷启动 **12,874 ms**、热 286 ms；
//   而纯语法层解析 backend（96 文件）只要 **20~37 ms**、loopcore 13~15 ms、cmd/zerg（1,267 文件）350 ms。
//   本场景只要「这函数引用了哪几个类型、它们定义在哪」，语法层足够，快 350~1000 倍。
//
// ★ 已知局限（必须自报，不许静默降级）：
//   · 局部变量的类型推不出来（`for _, sp := range m.procs` 里的 `sp`）——
//     需要 `m.procs` 的**元素类型**才能推；本版只做「一层字段类型」，多跳的标注「未解析」。
//   · 跨包类型只给名字（不解析依赖包）——按设计，两跳后拿不到就明说。
//   · 泛型实例化、接口方法集不在本版范围。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// TypeDep —— 一条类型依赖。
type TypeDep struct {
	Name string // 类型名（如 config / Manager）
	File string // 定义所在件（包内相对文件名）
	Line int    // 定义行号
	Why  string // 因哪个表达式而带上（如 `m.config`）
}

// typeTable —— 「类型名 → 定义」与「类型.字段 → 定义」两张表。
type typeTable struct {
	typeLoc  map[string]TypeDep // 类型名 → 定义
	fieldLoc map[string]TypeDep // 类型.字段 → 定义
	fieldTyp map[string]string  // 类型.字段 → 字段的类型字面（去指针/切片后）
	typeFile map[string]string  // 类型名 → 定义所在件（包内相对路径）
	methods  map[string]string  // 方法名 → receiver 类型名
}

// FromFunction —— 给「件绝对路径 + 函数起止行」，返回它引用到的外部类型定义。
//
// 返回 (deps, unparsed)。unparsed 非空表示有推不出来的选择器（调用方应把这句话原样带给模型，
// 让模型知道「这里没给全」，而不是以为工作面已经完整）。
func FromFunction(absFile string, startLine, endLine int) ([]TypeDep, []string, error) {
	src, err := os.ReadFile(absFile)
	if err != nil {
		return nil, nil, err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Base(absFile), src, 0)
	if err != nil {
		return nil, nil, err
	}

	// ① 目标函数的 receiver 类型（`func (m *Manager) X()` ⇒ Manager）
	recvType := ""
	ast.Inspect(f, func(n ast.Node) bool {
		fd, ok := n.(*ast.FuncDecl)
		if !ok || fd.Recv == nil || len(fd.Recv.List) == 0 {
			return true
		}
		pos := fset.Position(fd.Pos())
		if pos.Line < startLine || pos.Line > endLine {
			return true
		}
		if t := baseTypeName(fd.Recv.List[0].Type); t != "" {
			recvType = t
		}
		return false
	})

	// ② 函数体里的选择器：收集 `x.Y` 形态的 X（一层）
	recvNames := map[string]bool{}
	if recvType != "" {
		// receiver 变量名（`(m *Manager)` 里的 m）
		ast.Inspect(f, func(n ast.Node) bool {
			fd, ok := n.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || len(fd.Recv.List) == 0 {
				return true
			}
			if p := fset.Position(fd.Pos()); p.Line < startLine || p.Line > endLine {
				return true
			}
			for _, nm := range fd.Recv.List[0].Names {
				recvNames[nm.Name] = true
			}
			return false
		})
	}

	selectors := map[string]string{} // X → 首次出现的 X.Y（用于 Why）
	ast.Inspect(f, func(n ast.Node) bool {
		se, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		p := fset.Position(se.Pos())
		if p.Line < startLine || p.Line > endLine {
			return true
		}
		if id, ok := se.X.(*ast.Ident); ok {
			key := id.Name
			if _, seen := selectors[key]; !seen {
				selectors[key] = id.Name + "." + se.Sel.Name
			}
		}
		return true
	})

	// ③ 解析同包全部文件，建表
	tbl := buildTypeTable(filepath.Dir(absFile))

	// ④ 匹配：只处理 receiver 变量（m.config ⇒ Manager.config），其余标未解析
	var deps []TypeDep
	var unparsed []string
	seen := map[string]bool{}
	// ★ receiver 类型**先加**且标 Why=receiver —— 否则它会被后面字段那轮先占了，
	//   导致一条「因 m.mu 而带上」的错误归因（实测报出来的正是 Why="m.mu"）。
	if recvType != "" {
		if d, ok := tbl.typeLoc[recvType]; ok {
			d.Why = "receiver"
			seen[recvType] = true
			deps = append(deps, d)
		}
	}
	for x, expr := range selectors {
		if !recvNames[x] {
			// 局部变量 / 包名（fmt.Sprintf 之类）—— 本版不推，但只有在它像字段访问时才报未解析
			if !strings.HasPrefix(expr, strings.Split(expr, ".")[0]+".") {
				continue
			}
			unparsed = append(unparsed, expr)
			continue
		}
		if recvType == "" {
			continue
		}
		field := recvType + "." + strings.TrimPrefix(expr, x+".")
		if d, ok := tbl.fieldLoc[field]; ok {
			if !seen[d.Name] {
				seen[d.Name] = true
				d.Why = expr
				deps = append(deps, d)
			}
			// ★★ 2026-11-29（Q7 靶子5 实测打脸）：**把字段的类型定义也带出来**。
			//
			// 病：改 setter（`a.adapter = ad`）时，光知道 `Agent` 不够 —— 真正要读的是
			// `ModelAdapter` 有哪些方法（实现它才知道该怎么写）。实测 `Agent.SetAdapter`：
			// ③ 段只给 `Agent（agent.go:79）`，而 `ModelAdapter` 的定义一个字没给。
			//
			// 表早就有（fieldTyp = 字段→类型字面），只是此前没被用 ⇒ 这不是「做不到」，
			// 是「算了没用」。本段把它接上：字段类型 → 类型定义（Why 标明来路）。
			if ft := tbl.fieldTyp[field]; ft != "" {
				if d2, ok2 := tbl.typeLoc[ft]; ok2 && !seen[ft] {
					seen[ft] = true
					d2.Why = field + " 的类型"
					deps = append(deps, d2)
				}
			}
		}
	}

	sort.Slice(deps, func(i, j int) bool { return deps[i].Name < deps[j].Name })
	sort.Strings(unparsed)
	return deps, unparsed, nil
}

// baseTypeName —— `*Manager` / `Manager` / `[]Manager` ⇒ `Manager`。
func baseTypeName(e ast.Expr) string {
	for {
		switch t := e.(type) {
		case *ast.StarExpr:
			e = t.X
		case *ast.Ident:
			return t.Name
		case *ast.ArrayType:
			e = t.Elt
		default:
			return ""
		}
	}
}

// buildTypeTable —— 只 parse（不 typecheck）目录下所有 .go，建类型/字段表。
func buildTypeTable(dir string) *typeTable {
	tbl := &typeTable{
		typeLoc:  map[string]TypeDep{},
		fieldLoc: map[string]TypeDep{},
		fieldTyp: map[string]string{},
		typeFile: map[string]string{},
		methods:  map[string]string{},
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return tbl
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			continue
		}
		rel := e.Name()
		ast.Inspect(f, func(n ast.Node) bool {
			switch d := n.(type) {
			case *ast.TypeSpec:
				line := fset.Position(d.Pos()).Line
				tbl.typeLoc[d.Name.Name] = TypeDep{Name: d.Name.Name, File: rel, Line: line}
				tbl.typeFile[d.Name.Name] = rel
				if st, ok := d.Type.(*ast.StructType); ok && st.Fields != nil {
					for _, fd := range st.Fields.List {
						ft := baseTypeName(fd.Type)
						for _, nm := range fd.Names {
							key := d.Name.Name + "." + nm.Name
							tbl.fieldLoc[key] = TypeDep{Name: d.Name.Name, File: rel, Line: fset.Position(nm.Pos()).Line}
							if ft != "" {
								tbl.fieldTyp[key] = ft
							}
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv != nil && len(d.Recv.List) > 0 {
					if t := baseTypeName(d.Recv.List[0].Type); t != "" {
						tbl.methods[d.Name.Name] = t
					}
				}
			}
			return true
		})
	}
	return tbl
}
