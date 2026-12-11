// exportnames —— 读两套导出数据（`go list -export` 产出的 Export 文件），打印**导出名集合**与差异。
//
// 为什么存在（任务表 T6.3 / 设计稿 §〇 A5）
// ----------------------------------------
// 在 debug 变体里多写一个导出符号，**两个构建都会成功** —— 编译器抓不到「多」，
// 它只对「缺符号」（undefined: X）报错 ⇒ 导出面是否一致必须**单独校验**。
// 判据：对同一包分别在「默认 tag」与「-tags=debug」下取导出数据，读出的导出名集合必须**逐名相同**。
//
// 只用标准库（go/importer + go/types）：本目录自带 go.mod，独立于仓内三个业务模块，
// 因此不会被 `go build ./...` 编到任何制品里，也不需要任何第三方依赖（无网可跑）。
//
// 用法
// ----
//
//	echo '{"targets":[{"pkg":"<导入路径>","a":"<默认tag导出文件>","b":"<debug导出文件>"}]}' \
//	  | (cd scripts/exportnames && go run .)
//
// 输出：单行 JSON ——
//
//	  {"ok":true,"results":[{"pkg":…,"err":"","n_a":N,"n_b":N,"only_a":[…],"only_b":[…]}]}
//	· only_a / only_b = 只在一侧出现的导出名（空 = 该包导出面一致）
//	· err 非空 = 该包的导出数据读不出来（**判不了**，调用方不得当成「一致」）
//
// 退出码：0 全部读成功 / 1 有目标读不出来（判不了）/ 2 用法或输入错误
package main

import (
	"encoding/json"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"sort"
)

type targetIn struct {
	Pkg string `json:"pkg"` // 导入路径（go list 的 ImportPath）
	A   string `json:"a"`   // 默认 tag 下的导出数据文件
	B   string `json:"b"`   // -tags=debug 下的导出数据文件
}

type input struct {
	Targets []targetIn `json:"targets"`
}

type resultOut struct {
	Pkg   string   `json:"pkg"`
	Err   string   `json:"err"`
	NA    int      `json:"n_a"`
	NB    int      `json:"n_b"`
	OnlyA []string `json:"only_a"`
	OnlyB []string `json:"only_b"`
}

type output struct {
	OK      bool        `json:"ok"`
	Results []resultOut `json:"results"`
}

// exportedNames 读一个导出数据文件，返回该包的导出名集合。
// 集合内容 = 顶层导出声明（const/var/type/func）+ 导出类型上的导出方法（名去重）。
// 为什么把方法也算进来：A5 的原话包含「接口断言补上未导出方法集那半」——
// 导出类型的方法集变了，接口断言与实现关系就可能在不同构建里分叉。
func exportedNames(pkgPath, exportFile string) (map[string]bool, error) {
	fset := token.NewFileSet()
	lookup := func(path string) (io.ReadCloser, error) {
		// 导出数据只覆盖本包：向别的路径要数据说明路径记错了（宁可口报，不许静默返回本包数据）
		if path != pkgPath {
			return nil, fmt.Errorf("请求了非目标包 %q（本文件只覆盖 %q）", path, pkgPath)
		}
		return os.Open(exportFile)
	}
	imp := importer.ForCompiler(fset, "gc", lookup)
	pkg, err := imp.Import(pkgPath)
	if err != nil {
		return nil, fmt.Errorf("读导出数据失败（%s）: %v", exportFile, err)
	}
	names := map[string]bool{}
	scope := pkg.Scope()
	for _, n := range scope.Names() {
		if !token.IsExported(n) {
			continue
		}
		names[n] = true
		tn, ok := scope.Lookup(n).(*types.TypeName)
		if !ok {
			continue
		}
		named, ok := tn.Type().(*types.Named)
		if !ok {
			continue
		}
		// 值方法集与指针方法集的并集（同名去重）
		for _, t := range []types.Type{named, types.NewPointer(named)} {
			ms := types.NewMethodSet(t)
			for i := 0; i < ms.Len(); i++ {
				fn, ok := ms.At(i).Obj().(*types.Func)
				if !ok {
					continue
				}
				if token.IsExported(fn.Name()) {
					names[n+"."+fn.Name()] = true
				}
			}
		}
	}
	return names, nil
}

func diff(a, b map[string]bool) (onlyA, onlyB []string) {
	for k := range a {
		if !b[k] {
			onlyA = append(onlyA, k)
		}
	}
	for k := range b {
		if !a[k] {
			onlyB = append(onlyB, k)
		}
	}
	sort.Strings(onlyA)
	sort.Strings(onlyB)
	return onlyA, onlyB
}

func main() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "读 stdin 失败: %v\n", err)
		os.Exit(2)
	}
	var in input
	if err := json.Unmarshal(raw, &in); err != nil {
		fmt.Fprintf(os.Stderr, "输入不是合法 JSON: %v\n", err)
		os.Exit(2)
	}
	if len(in.Targets) == 0 {
		fmt.Fprintln(os.Stderr, "输入里没有任何 target")
		os.Exit(2)
	}
	out := output{OK: true}
	bad := 0
	for _, t := range in.Targets {
		r := resultOut{Pkg: t.Pkg}
		na, ea := exportedNames(t.Pkg, t.A)
		nb, eb := exportedNames(t.Pkg, t.B)
		if ea != nil || eb != nil {
			// 判不了：如实报，绝不把「读不出来」当成「一致」
			switch {
			case ea != nil && eb != nil:
				r.Err = ea.Error() + " ｜ " + eb.Error()
			case ea != nil:
				r.Err = ea.Error()
			default:
				r.Err = eb.Error()
			}
			out.OK = false
			bad++
			out.Results = append(out.Results, r)
			continue
		}
		r.NA, r.NB = len(na), len(nb)
		r.OnlyA, r.OnlyB = diff(na, nb)
		if len(r.OnlyA) > 0 || len(r.OnlyB) > 0 {
			out.OK = false
		}
		out.Results = append(out.Results, r)
	}
	buf, err := json.Marshal(out)
	if err != nil {
		fmt.Fprintf(os.Stderr, "序列化输出失败: %v\n", err)
		os.Exit(2)
	}
	fmt.Println(string(buf))
	if bad > 0 {
		os.Exit(1) // 判不了 ⇒ 调用方不得下「一致」结论
	}
	os.Exit(0)
}
