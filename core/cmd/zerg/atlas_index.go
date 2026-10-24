package main

import (
	"fmt"
	"go/types"
	"path/filepath"
	"sort"
	"strconv"

	"golang.org/x/tools/go/packages"
)

type AtlasNode struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Pkg  string `json:"pkg"`
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
}
type AtlasEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}
type AtlasIndex struct {
	Nodes []AtlasNode `json:"nodes"`
	Edges []AtlasEdge `json:"edges"`
}

func atlasRecvName(obj types.Object) string {
	f, ok := obj.(*types.Func)
	if !ok {
		return ""
	}
	sig, ok := f.Type().(*types.Signature)
	if !ok || sig.Recv() == nil {
		return ""
	}
	t := sig.Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if named, ok := t.(*types.Named); ok {
		return named.Obj().Name()
	}
	return ""
}

func atlasSymID(pkgPath string, obj types.Object) string {
	return pkgPath + "|" + atlasRecvName(obj) + "|" + obj.Name()
}

func atlasNodeKind(obj types.Object) string {
	switch obj.(type) {
	case *types.Func:
		if atlasRecvName(obj) != "" {
			return "method"
		}
		return "func"
	case *types.TypeName:
		return "type"
	case *types.Var:
		return "var"
	case *types.Const:
		return "const"
	default:
		return ""
	}
}

func atlasRelPath(dir, file string) string {
	rel, err := filepath.Rel(dir, file)
	if err != nil {
		return file
	}
	return rel
}

// BuildAtlasIndex 加载 dir 下的 patterns，产出包/文件/符号节点与「文件→符号」uses 边。
// ★ 加载模式只用 LoadSyntax|NeedModule：LoadAllSyntax/NeedDeps 会让依赖也源码 typecheck（内存约 8 倍）。
func BuildAtlasIndex(dir string, patterns []string) (*AtlasIndex, error) {
	cfg := &packages.Config{Mode: packages.LoadSyntax | packages.NeedModule, Dir: dir, Tests: false}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("加载包: %w", err)
	}
	if n := packages.PrintErrors(pkgs); n > 0 {
		return nil, fmt.Errorf("加载有 %d 处错误", n)
	}

	idx := &AtlasIndex{}
	nodeSeen := map[string]bool{}
	edgeSeen := map[string]bool{}
	addNode := func(n AtlasNode) {
		if nodeSeen[n.ID] {
			return
		}
		nodeSeen[n.ID] = true
		idx.Nodes = append(idx.Nodes, n)
	}
	addEdge := func(from, to, kind string) {
		k := from + "\x00" + to + "\x00" + kind
		if edgeSeen[k] {
			return
		}
		edgeSeen[k] = true
		idx.Edges = append(idx.Edges, AtlasEdge{From: from, To: to, Kind: kind})
	}

	for _, pkg := range pkgs {
		if pkg == nil || pkg.Types == nil {
			continue
		}
		pkgPath := pkg.PkgPath
		addNode(AtlasNode{ID: pkgPath, Kind: "pkg", Pkg: pkgPath})

		for _, f := range pkg.Syntax {
			abs := pkg.Fset.Position(f.Pos()).Filename
			if abs == "" {
				continue
			}
			rel := atlasRelPath(dir, abs)
			addNode(AtlasNode{ID: rel, Kind: "file", Pkg: pkgPath, File: rel})
		}

		if pkg.TypesInfo == nil {
			continue
		}
		for _, obj := range pkg.TypesInfo.Defs {
			if obj == nil {
				continue
			}
			p := obj.Pkg()
			if p == nil {
				continue
			}
			kind := atlasNodeKind(obj)
			if kind == "" {
				continue
			}
			// ★ 只收**包级**符号：函数内的同名局部变量（`_`/`err`/`gate`）会撞成同一个 ID，
			// 去重保留谁取决于 map 迭代顺序 ⇒ 两跑不一致（2026-10-25 实测：同名局部变量 3 处即可翻车）。
			// 局部名本来也不是"脉络"——它的作用域由函数决定，不该成为图节点。
			if obj.Parent() != p.Scope() {
				continue
			}
			pos := pkg.Fset.Position(obj.Pos())
			id := atlasSymID(p.Path(), obj)
			// 一个包里可以有多个 `init()`（还有包级 `_`）：它们名字相同 ⇒ 单靠名字成 ID 会撞，
			// 撞了以后「去重保留谁」随 map 迭代序变，两跑就不一致（2026-10-25 实测：core/cmd/zerg 有多个 init）。
			// 这两类用 文件:行 消歧（只影响 ID，不影响 Kind/位置字段）。
			if obj.Name() == "init" || obj.Name() == "_" {
				id += "#" + atlasRelPath(dir, pos.Filename) + ":" + strconv.Itoa(pos.Line)
			}
			addNode(AtlasNode{
				ID:   id,
				Kind: kind,
				Pkg:  p.Path(),
				File: atlasRelPath(dir, pos.Filename),
				Line: pos.Line,
			})
		}
		for ident, obj := range pkg.TypesInfo.Uses {
			if obj == nil {
				continue
			}
			p := obj.Pkg()
			if p == nil || atlasNodeKind(obj) == "" {
				continue
			}
			if obj.Parent() != p.Scope() { // 局部变量不进图谱（同 ID 碰撞会让定序失效）
				continue
			}
			file := atlasRelPath(dir, pkg.Fset.Position(ident.Pos()).Filename)
			if file == "" {
				continue
			}
			addEdge(file, atlasSymID(p.Path(), obj), "uses")
		}
	}

	sort.Slice(idx.Nodes, func(i, j int) bool { return idx.Nodes[i].ID < idx.Nodes[j].ID })
	sort.Slice(idx.Edges, func(i, j int) bool {
		if idx.Edges[i].From != idx.Edges[j].From {
			return idx.Edges[i].From < idx.Edges[j].From
		}
		if idx.Edges[i].To != idx.Edges[j].To {
			return idx.Edges[i].To < idx.Edges[j].To
		}
		return idx.Edges[i].Kind < idx.Edges[j].Kind
	})
	return idx, nil
}
