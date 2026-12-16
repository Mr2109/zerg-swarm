package main

// family_fs_allowed_roots_test.go —— 判据 ④（`GAP-20261024-03` 收尾）：
// **读面与写面的允许根同源** —— 「同一函数产出的集合逐项相等」，并加一道**源码结构断言**
// 防将来漂移（有人在读面另抄一套根、或把两个 handler 拆成两个解析函数，本件当场红）。
//
// 为什么要有结构断言：集合相等可以靠「两个函数碰巧都返回同样三枚」蒙过去；
// 真正要钉死的是「**只有一枚**根函数、**只有一条**解析支路，两个 handler 都走它」。
// 这条判据与 `family_fs_tools_test.go:TestFsRead_SharedAllowedRoots`（行为面 ①②③⑤）互补。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fsAstCountCalls —— `fname` 函数体里（顶层 · 不含嵌套匿名函数声明）调 `callee` 的次数。
func fsAstCountCalls(t *testing.T, f *ast.File, fname, callee string) int {
	t.Helper()
	found := false
	n := 0
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || fd.Name.Name != fname {
			continue
		}
		found = true
		ast.Inspect(fd.Body, func(nd ast.Node) bool {
			ce, ok := nd.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := ce.Fun.(*ast.Ident); ok && id.Name == callee {
				n++
			}
			return true
		})
	}
	if !found {
		t.Fatalf("`family_fs_tools.go` 里没有函数 %s —— 判据件跟不上实现（改名了？）", fname)
	}
	return n
}

// TestFsAllowedRoots_SameSetBothFaces —— 判据 ④。
func TestFsAllowedRoots_SameSetBothFaces(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "Zerg")
	state := filepath.Join(base, "state")
	e1 := filepath.Join(base, "extra-write")
	e2 := filepath.Join(base, "extra-legacy")
	sib := filepath.Join(base, "Zerg-docs")
	for _, d := range []string{repo, state, e1, e2, sib} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("夹具目录建不出来 %s：%v", d, err)
		}
	}
	t.Setenv("ZERG_REPO", repo)
	t.Setenv("ZERG_STATE_DIR", state)
	t.Setenv("ZERG_FS_WRITE_EXTRA_ROOTS", e1)
	t.Setenv("ZERG_FS_EXTRA_ROOTS", e2)

	// ① 集合**逐项相等**：读面与写面调的是同一个函数（不是「两套碰巧一样」）。
	readSide := fsAllowedRoots(repo, "")
	writeSide := fsAllowedRoots(repo, "")
	if len(readSide) != len(writeSide) {
		t.Fatalf("读/写根集合长度漂移：读面 %d 项 %v · 写面 %d 项 %v", len(readSide), readSide, len(writeSide), writeSide)
	}
	for i := range readSide {
		if readSide[i] != writeSide[i] {
			t.Fatalf("读/写根集合第 %d 项漂移：读面=%q · 写面=%q（必须同源 · ✗ 各算一套）", i, readSide[i], writeSide[i])
		}
	}
	// ② 默认集 ＋ 两枚追加根（主名在前 · 兼容旧名在后）：仓根 / 状态目录 / 追加根一枚不少。
	want := []string{repo, state, e1, e2}
	if !reflect.DeepEqual(readSide, want) {
		t.Fatalf("允许根集合不对：got %v · want %v（仓根 ＋ 状态目录 ＋ 两枚追加根旋钮）", readSide, want)
	}
	// ③ 兄弟仓模式：两个面同一支（仍只开那一棵树 · 兄弟仓根进集合）。
	wantSib := []string{repo, state, sib, e1, e2}
	if got := fsAllowedRoots(repo, sib); !reflect.DeepEqual(got, wantSib) {
		t.Fatalf("兄弟仓模式允许根不对：got %v · want %v", got, wantSib)
	}
	// ④ 同一枚根给两遍只出现一次（去重 · ✗ 判词里点两次名）。
	t.Setenv("ZERG_FS_EXTRA_ROOTS", e1)
	if got := fsAllowedRoots(repo, ""); !reflect.DeepEqual(got, []string{repo, state, e1}) {
		t.Fatalf("去重不对：got %v · want %v", got, []string{repo, state, e1})
	}
	t.Setenv("ZERG_FS_EXTRA_ROOTS", e2)
	// ⑤ 系统目录**不进**默认集：多根没有把 `/etc` `/usr` 一类带进来。
	for _, r := range readSide {
		if d := fsAllowedSystemDenied(r, fsAllowedRealPath(r)); d != "" {
			t.Fatalf("允许根 %q 落在系统目录 %s 下 —— 系统目录一律不给（读/写同一条）", r, d)
		}
	}

	// ⑥ 源码结构断言（防漂移）：
	//   · 根集合产出者**唯一**（名字含 Roots 且返回 []string 的函数只有 `fsAllowedRoots` 一枚）；
	//   · `cmdFSRead` 与 `cmdFSWrite` **各自恰好一次**调 `fsToolResolveAllowedPath`，且都**不**自己算根；
	//   · 根只在 `fsToolResolveAllowedPath` 里取（同一份集合喂给两个面）。
	src, err := os.ReadFile("family_fs_tools.go")
	if err != nil {
		t.Fatalf("读不到 family_fs_tools.go（本件须在 core/cmd/zerg 包目录跑）：%v", err)
	}
	f, perr := parser.ParseFile(token.NewFileSet(), "family_fs_tools.go", src, 0)
	if perr != nil {
		t.Fatalf("family_fs_tools.go 解析失败：%v", perr)
	}
	var rootsFns []string
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || !strings.Contains(fd.Name.Name, "Roots") {
			continue
		}
		if fd.Type.Results == nil || len(fd.Type.Results.List) != 1 {
			continue
		}
		if at, ok := fd.Type.Results.List[0].Type.(*ast.ArrayType); ok {
			if el, ok := at.Elt.(*ast.Ident); ok && el.Name == "string" {
				rootsFns = append(rootsFns, fd.Name.Name)
			}
		}
	}
	if !reflect.DeepEqual(rootsFns, []string{"fsAllowedRoots"}) {
		t.Fatalf("根集合产出者必须**唯一**（`fsAllowedRoots`）：实际 %v —— ✗ 读面另抄一套根", rootsFns)
	}
	for _, fn := range []string{"cmdFSRead", "cmdFSWrite"} {
		if n := fsAstCountCalls(t, f, fn, "fsToolResolveAllowedPath"); n != 1 {
			t.Errorf("%s 必须**恰好一次**调 `fsToolResolveAllowedPath`（读/写同一个解析函数）：实际 %d 次", fn, n)
		}
		if n := fsAstCountCalls(t, f, fn, "fsAllowedRoots"); n != 0 {
			t.Errorf("%s 不许自己算根集（根只经共用解析函数取）：实际 %d 次", fn, n)
		}
	}
	if n := fsAstCountCalls(t, f, "fsToolResolveAllowedPath", "fsAllowedRoots"); n != 1 {
		t.Errorf("`fsToolResolveAllowedPath` 必须**恰好一次**从 `fsAllowedRoots` 取根：实际 %d 次", n)
	}
	// 旧的「单根解析 / 写面专用根函数」一个字都不许留（留下就是第二套根）。
	for _, dead := range []string{
		"fsWriteRoots", "fsWriteRootsNote", "fsWriteExtraRootsEnv",
		"fsToolResolvePathIn", "fsToolResolveWritePath", "func fsToolResolvePath(",
	} {
		if strings.Contains(string(src), dead) {
			t.Errorf("`%s` 仍在 family_fs_tools.go 里 —— 收尾后必须只剩一套根（✗ 第二套判据）", dead)
		}
	}
}
