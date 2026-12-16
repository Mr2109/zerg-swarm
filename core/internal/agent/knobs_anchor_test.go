package agent

// knobs_anchor_test.go —— 旋钮登记表的**出处锚**判据（task-…1316006000）。
//
// 背景：knobs.go 原先每条旋钮写 `Source: "件:行"`，但没有任何判据核对 ——
// 2026-10-26 实测 66 条里 **29 条行号已漂**（44%），登记表在静默说谎。
//
// 现口径（不依赖行号、不解析求值）：
//  ① 在 `File` 里按 `Symbol` 找**唯一**一处声明（const/var 的 ValueSpec）；
//     0 处 ⇒ 红（旋钮没了，或件写错了）；≥2 处 ⇒ 红（歧义，锚不唯一）。
//  ② 把该声明的右值用 go/printer **打印回文本**，空白归一后与 `Expr` 逐字比。
//     ⇒ 源码改值而表没改，也红（这一层原先完全没有）。
//
// 为什么不求值：`30 * time.Second`、`maxOutCeiling` 这类是常量表达式/别名，
// 求值要 go/types 全包类型检查；而"表达式原文一致"已足以证明表与源码同步，且零依赖。

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func knobNormWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func TestKnobsAnchorsResolve(t *testing.T) {
	// k.File 是**相对仓根**的（如 core/internal/agent/scheduler.go）；
	// 模块根 = 仓根/core（go.mod 在 core/），故再往上一层。
	repoRoot := filepath.Dir(moduleRoot(t))
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	for _, k := range knobs {
		af, ok := files[k.File]
		if !ok {
			var err error
			af, err = parser.ParseFile(fset, filepath.Join(repoRoot, k.File), nil, 0)
			if err != nil {
				t.Fatalf("旋钮 %s：解析 %s 失败：%v", k.Name, k.File, err)
			}
			files[k.File] = af
		}
		decls := 0
		got := ""
		ast.Inspect(af, func(n ast.Node) bool {
			vs, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, nm := range vs.Names {
				if nm.Name != k.Symbol {
					continue
				}
				decls++
				if i < len(vs.Values) {
					var b bytes.Buffer
					if err := printer.Fprint(&b, fset, vs.Values[i]); err == nil {
						got = knobNormWS(b.String())
					}
				}
			}
			return true
		})
		switch {
		case decls == 0:
			t.Errorf("旋钮 %s：%s 里找不到符号 %s 的声明（旋钮已删？还是件写错了？）", k.Name, k.File, k.Symbol)
			continue
		case decls > 1:
			t.Errorf("旋钮 %s：%s 里符号 %s 有 %d 处声明（锚不唯一，判不了）", k.Name, k.File, k.Symbol, decls)
			continue
		}
		if got != knobNormWS(k.Expr) {
			t.Errorf("旋钮 %s：源码表达式 %q ≠ 登记 %q（%s:%s）", k.Name, got, k.Expr, k.File, k.Symbol)
		}
	}
}
