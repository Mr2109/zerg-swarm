package api

// contract_card.go —— 片间「契约卡」（2026-12-13 治本 §15.2 第三层）
//
// 件名级的片间注入已经通了（🧩 441 字那次）。**签名级还没有**：
// 上游改了 `func Probe(m string, n int)` 的参数，下游只看到"这个件变了"，仍可能按旧签名写。
// 契约卡 = 把「导出符号签名 diff」算出来，附在片间注入块里（≤30 行），让下游不用猜。
//
// 口径：
//   · 只认**导出**符号（导出的才跨片可见）
//   · 比较对象 = 依赖片最近一次已完成任务的工作树：merge-base(HEAD, main)..HEAD 的 .go 改动
//   · 无变化 ⇒ 不输出（零通知，别拿噪声当契约）

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os/exec"
	"sort"
	"strings"
)

const contractCardMaxLines = 30

// exportedSigsFromSrc —— 解析一份 Go 源码里的导出符号签名（函数/方法/类型名）。
func exportedSigsFromSrc(src []byte) map[string]string {
	out := map[string]string{}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return out
	}
	for _, d := range f.Decls {
		switch n := d.(type) {
		case *ast.FuncDecl:
			if n.Name == nil || !n.Name.IsExported() {
				continue
			}
			name := n.Name.Name
			if n.Recv != nil && len(n.Recv.List) > 0 {
				if rt := recvTypeNameCard(n.Recv.List[0].Type); rt != "" {
					name = rt + "." + name
				}
			}
			var buf bytes.Buffer
			if err := format.Node(&buf, fset, n.Type); err != nil {
				continue
			}
			sig := strings.TrimSpace(strings.TrimPrefix(buf.String(), "func"))
			out[name] = sig
		case *ast.GenDecl:
			for _, spec := range n.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil || !ts.Name.IsExported() {
					continue
				}
				kind := "type"
				switch ts.Type.(type) {
				case *ast.StructType:
					kind = "struct"
				case *ast.InterfaceType:
					kind = "interface"
				}
				out["type "+ts.Name.Name] = kind
			}
		}
	}
	return out
}

// recvTypeNameCard —— 接收者类型名（*T / T / T[X] 都取 T）。
func recvTypeNameCard(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return recvTypeNameCard(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return recvTypeNameCard(t.X)
	case *ast.IndexListExpr:
		return recvTypeNameCard(t.X)
	}
	return ""
}

// changedGoFiles —— 该树 base..HEAD 之间改过的 .go 件（相对路径）。
func changedGoFiles(wt, base string) []string {
	out, err := exec.Command("git", "-C", wt, "diff", "--name-only", base+"..HEAD", "--", "*.go").Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, l := range strings.Split(string(out), "\n") {
		if p := strings.TrimSpace(l); strings.HasSuffix(p, ".go") {
			files = append(files, p)
		}
	}
	return files
}

// fileAtRev —— 取该树某个版本里的一份件内容（不存在 ⇒ nil）。
func fileAtRev(wt, rev, path string) []byte {
	out, err := exec.Command("git", "-C", wt, "show", rev+":"+path).Output()
	if err != nil {
		return nil
	}
	return out
}

// contractDiffLines —— 导出签名 diff（+新增 / -删除 / ~改签名），最多 max 行。
func contractDiffLines(wt string) []string {
	base := gitMergeBase(wt)
	if base == "" {
		return nil
	}
	var lines []string
	for _, f := range changedGoFiles(wt, base) {
		before := exportedSigsFromSrc(fileAtRev(wt, base, f))
		after := exportedSigsFromSrc(fileAtRev(wt, "HEAD", f))

		keys := map[string]bool{}
		for k := range before {
			keys[k] = true
		}
		for k := range after {
			keys[k] = true
		}
		var sorted []string
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)

		for _, k := range sorted {
			b, okB := before[k]
			a, okA := after[k]
			switch {
			case okA && !okB:
				lines = append(lines, fmt.Sprintf("+ %s %s  (%s)", k, a, f))
			case okB && !okA:
				lines = append(lines, fmt.Sprintf("- %s %s  (%s)", k, b, f))
			case okA && okB && a != b:
				lines = append(lines, fmt.Sprintf("~ %s %s → %s  (%s)", k, b, a, f))
			}
		}
	}
	if len(lines) > contractCardMaxLines {
		lines = append(lines[:contractCardMaxLines], fmt.Sprintf("…（共 %d 条，只列前 %d）", len(lines), contractCardMaxLines))
	}
	return lines
}

// contractCardText —— 依赖片的契约卡块（无变化 ⇒ 空串：零通知）。
func contractCardText(task *Task) string {
	if task == nil || len(task.DependsOn) == 0 {
		return ""
	}
	led := loadTasksLedger()
	var sb strings.Builder
	for _, dep := range task.DependsOn {
		dep = strings.TrimSpace(dep)
		if dep == "" {
			continue
		}
		var latest *Task
		for _, t := range led {
			if t == nil || t.SliceID != dep || t.Status != "done" || t.ID == task.ID {
				continue
			}
			if latest == nil || (t.CompletedAt.After(latest.CompletedAt)) {
				latest = t
			}
		}
		if latest == nil {
			continue
		}
		wt := strings.TrimSpace(latest.WorktreePath)
		if wt == "" || !dirExists(wt) {
			continue
		}
		lines := contractDiffLines(wt)
		if len(lines) == 0 {
			continue // 签名没变 ⇒ 不占预算
		}
		fmt.Fprintf(&sb, "- 依赖片「%s」导出签名变化（%d 条）：\n", dep, len(lines))
		for _, l := range lines {
			fmt.Fprintf(&sb, "    %s\n", l)
		}
	}
	return sb.String()
}
