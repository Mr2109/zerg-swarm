// check_env_knobs_test.go —— `core/cmd/zerg/check_env_knobs.go`（M2 真搬件 · py `check-env-knobs.py`）的成对负控。
//
// 目的：给 `checkEnvKnobsGateMain` 一道**带牙**的回归 —— 哑化任一条判据（A 漏登记 / B 陈旧 / C 三格不齐 /
// 空域守卫 / 退码分档）⇒ 必有一格 FAIL（`t.Fatalf` 带行号）。合成件全在 `t.TempDir()`（仓外 · 不碰真目标）。
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cenkTEntry —— 进程内取 (rc, stdout, stderr)。
func cenkTEntry(argv ...string) (int, string, string) {
	var so, se strings.Builder
	rc := checkEnvKnobsGateMain(&so, &se, argv)
	return rc, so.String(), se.String()
}

// cenkTFix —— 造一个「假仓根」夹具，回 (仓根, scripts/gates 目录)。
func cenkTFix(t *testing.T) (string, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "repo")
	g := filepath.Join(root, "scripts", "gates")
	if err := os.MkdirAll(g, 0o755); err != nil {
		t.Fatal(err)
	}
	return root, g
}

// cenkTWriteHost —— 把指定旋钮名写成 `${NAME:-/x}` 消费形态（正控用：从现行登记表逐键生成）。
func cenkTWriteHost(t *testing.T, g string, names []string) {
	t.Helper()
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "R=\"${%s:-/x}\"\n", n)
	}
	if err := os.WriteFile(filepath.Join(g, "precommit-gates.sh"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// cenkTSetKnobs —— 临时改写包级登记表，测试结束自清还原（✗ 防跨用例传染）。
func cenkTSetKnobs(t *testing.T, m map[string]cenkKnob) {
	t.Helper()
	saved := cenkKnobs
	cenkKnobs = m
	t.Cleanup(func() { cenkKnobs = saved })
}

// TestCheckEnvKnobsGatePort —— 正控 + 成对负控（带牙：哑化任一判据 ⇒ 必 FAIL 带行号）。
func TestCheckEnvKnobsGatePort(t *testing.T) {
	t.Run("正控 全登记齐 ⇒ rc=0", func(t *testing.T) {
		root, g := cenkTFix(t)
		names := make([]string, 0, len(cenkKnobs))
		for k := range cenkKnobs {
			names = append(names, k)
		}
		cenkTWriteHost(t, g, names)
		rc, out, _ := cenkTEntry("--root", root)
		if rc != 0 || !strings.Contains(out, "⇒ 全绿（rc=0）") ||
			!strings.Contains(out, fmt.Sprintf("登记表 = %d 行", len(cenkKnobs))) {
			t.Fatalf("正控失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("负控 A 漏登记 ⇒ rc=1 逐条点名", func(t *testing.T) {
		root, g := cenkTFix(t)
		names := make([]string, 0, len(cenkKnobs)+1)
		for k := range cenkKnobs {
			names = append(names, k)
		}
		names = append(names, "ZERG_BRAND_NEW")
		cenkTWriteHost(t, g, names)
		rc, out, _ := cenkTEntry("--root", root)
		if rc != 1 || !strings.Contains(out, "A 漏登记（消费面检出、登记表里没有）：1 个") ||
			!strings.Contains(out, "✗ ZERG_BRAND_NEW（读者：scripts/gates/precommit-gates.sh）") ||
			!strings.Contains(out, "⇒ 违规 1 处（rc=1）") {
			t.Fatalf("A 面失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("负控 B 登记陈旧 ⇒ rc=1", func(t *testing.T) {
		root, g := cenkTFix(t)
		cenkTWriteHost(t, g, []string{"ZERG_GATE_REPO_ROOT"})
		rc, out, _ := cenkTEntry("--root", root)
		if rc != 1 || !strings.Contains(out, "B 登记陈旧（表里点名、消费面查无）：") ||
			!strings.Contains(out, "✗ ZERG_REAL_GATES_JOBS") {
			t.Fatalf("B 面失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("负控 C 三格不齐 ⇒ rc=2(BLOCKED·stderr)", func(t *testing.T) {
		root, g := cenkTFix(t)
		cenkTWriteHost(t, g, []string{"ZERG_GATE_REPO_ROOT"})
		cenkTSetKnobs(t, map[string]cenkKnob{"ZERG_GATE_REPO_ROOT": {Readers: "", Swap: "y", Poison: "z"}})
		rc, out, errs := cenkTEntry("--root", root)
		if rc != 2 || out != "" ||
			!strings.Contains(errs, "BLOCKED —— 登记项三格不齐：ZERG_GATE_REPO_ROOT ⇒ rc=2") {
			t.Fatalf("C 面失败：rc=%d out=%q stderr=%q", rc, out, errs)
		}
	})

	t.Run("负控 空域(宿主面 0 消费) ⇒ rc=2 fail-closed", func(t *testing.T) {
		root, g := cenkTFix(t)
		if err := os.WriteFile(filepath.Join(g, "precommit-gates.sh"), []byte("# 无旋钮\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rc, out, errs := cenkTEntry("--root", root)
		if rc != 2 || out != "" ||
			!strings.Contains(errs, "BLOCKED —— 旋钮宿主面 0 消费（取不到 ≠ 无旋钮）⇒ rc=2") ||
			!strings.Contains(errs, "盘上缺：") {
			t.Fatalf("空域失败：rc=%d out=%q stderr=%q", rc, out, errs)
		}
	})

	t.Run("负控 根不存在(全 miss) ⇒ rc=2", func(t *testing.T) {
		root, _ := cenkTFix(t)
		rc, out, errs := cenkTEntry("--root", filepath.Join(root, "no-such"))
		if rc != 2 || out != "" || !strings.Contains(errs, "BLOCKED") ||
			!strings.Contains(errs, "scripts/gates/precommit-gates.sh") {
			t.Fatalf("缺件失败：rc=%d out=%q stderr=%q", rc, out, errs)
		}
	})

	t.Run("--json 机器面 A 面 ⇒ rc=1", func(t *testing.T) {
		root, g := cenkTFix(t)
		cenkTWriteHost(t, g, []string{"ZERG_BRAND_NEW"})
		rc, out, _ := cenkTEntry("--root", root, "--json")
		if rc != 1 || !strings.Contains(out, `"rc": 1`) ||
			!strings.Contains(out, `"unregistered": ["ZERG_BRAND_NEW"]`) {
			t.Fatalf("--json 失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("--json 空域 ⇒ rc=2(单行 JSON)", func(t *testing.T) {
		root, g := cenkTFix(t)
		if err := os.WriteFile(filepath.Join(g, "precommit-gates.sh"), []byte("# 无旋钮\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rc, out, _ := cenkTEntry("--root", root, "--json")
		if rc != 2 || !strings.Contains(out, `"rc": 2`) || !strings.Contains(out, `"miss": [`) {
			t.Fatalf("--json 空域失败：rc=%d out=%q", rc, out)
		}
	})

	t.Run("--self-test 5 格", func(t *testing.T) {
		rc, out, errs := cenkTEntry("--self-test")
		if rc != 0 || !strings.Contains(out, "自检 PASS（5 格）") ||
			!strings.Contains(errs, "登记项三格不齐") || !strings.Contains(errs, "旋钮宿主面 0 消费") {
			t.Fatalf("--self-test 失败：rc=%d out=%q stderr=%q", rc, out, errs)
		}
	})

	t.Run("负控 未知旗标 ⇒ rc=2", func(t *testing.T) {
		rc, _, errs := cenkTEntry("--nope")
		if rc != 2 || !strings.Contains(errs, "用法错") {
			t.Fatalf("未知旗标失败：rc=%d stderr=%q", rc, errs)
		}
	})
}

// ── 判据：`_test.go` 里禁裸 `os.Setenv`（假红温床 · task-1793011182751072000）────────────────
// 病：包内用例直接改进程 env ⇒ 同包后跑的用例读到别人留下的值（或「已被设成空串」的态）——
// 症状正是「单跑绿、整包跑红、12 路分片并发下更毒」。`t.Setenv` 把「原值 / 原本不存在」记进
// `t.Cleanup` 随用例精确还原；裸 `os.Setenv` 不还原。
// 口径（基线只许下调）：`cenkTestenvBaseline` 冻结现状 —— 基线外的件出现裸 `os.Setenv(`
// ⇒ 红；基线内的件**多于**基线数 ⇒ 红（新加的点必须走 `t.Setenv`）；少于基线 ⇒ 只提示可下调。
// 不计：注释行；`testdata/`（不是被编译的用例件）。
func TestTestFilesNoRawOsSetenv(t *testing.T) {
	needle := "os." + "Setenv(" // 拼接：本件自己不能命中
	coreDir := filepath.Join("..", "..")
	// ── 带牙负控：基线例外只给「没有 *testing.T 的函数」────────────────────────────────
	// 合成件里两处裸 os.Setenv：一处在本用例形（`func TestBad(t *testing.T)`）、一处在本例外形
	// （`TestMain` ＋ 它里面的闭包）。判据必须**只**点出前者 —— 否则「基线」就成了万能挡箭牌。
	t.Run("基线例外只给 T-less 函数（带牙负控）", func(t *testing.T) {
		dir := t.TempDir()
		call := "os." + "Setenv(" // 拼接：本件不能被自己的判据扫中
		src := "package p\n\nimport (\n	\"os\"\n	\"testing\"\n)\n\n" +
			"func TestBad(t *testing.T) {\n	_ = " + call + "\"A\", \"1\")\n}\n\n" +
			"func TestMain(m *testing.M) {\n	_ = " + call + "\"B\", \"1\")\n" +
			"	restore := func() { _ = " + call + "\"B\", \"\") }\n	restore()\n	m.Run()\n}\n"
		if err := os.WriteFile(filepath.Join(dir, "synthetic_test.go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		lines := cenkRawSetenvLinesInTFunc(t, dir, "synthetic_test.go")
		// 合成件的第 9 行（`func TestBad` 里那一枚）是唯一不合格的点；TestMain 里那两处
		// （本体 + 闭包）都属于「没有 *testing.T」的例外，不许被点。
		if len(lines) != 1 || lines[0] != 9 {
			t.Fatalf("应只点出 `TestBad(*testing.T)` 里那一处（第 9 行），实得 %v", lines)
		}
	})
	got := map[string]int{}
	scanned := 0
	err := filepath.Walk(coreDir, func(p string, info os.FileInfo, werr error) error {
		if werr != nil {
			return werr
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "vendor", "testdata", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(info.Name(), "_test.go") {
			return nil
		}
		scanned++
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		rel, rerr := filepath.Rel(coreDir, p)
		if rerr != nil {
			return rerr
		}
		n := 0
		for _, line := range strings.Split(string(b), "\n") {
			if strings.Contains(line, needle) && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				n++
			}
		}
		if n > 0 {
			got[filepath.ToSlash(rel)] = n
		}
		return nil
	})
	if err != nil {
		t.Fatalf("扫 core/ 失败：%v", err)
	}
	if scanned < 50 {
		t.Fatalf("只扫到 %d 个 _test.go（< 50）—— 分母不对说明本判据没在判（✗ 当绿）", scanned)
	}
	for f, n := range got {
		want, ok := cenkTestenvBaseline[f]
		if !ok {
			t.Errorf("%s 有 %d 处裸 os.Setenv（基线外）—— 新写法一律用 t.Setenv（t.Cleanup 自动还原）", f, n)
			continue
		}
		if n > want {
			t.Errorf("%s 裸 os.Setenv %d 处 > 基线 %d —— 新加的点必须走 t.Setenv", f, n, want)
		}
	}
	for f, want := range cenkTestenvBaseline {
		if got[f] < want {
			t.Logf("%s 已降到 %d 处（基线 %d）⇒ 可把基线那一格下调", f, got[f], want)
		}
	}
	// ★ 基线**不是免死金牌**：基线件里的裸 `os.Setenv` 只许落在**没有 `*testing.T` 的函数体**里
	// （`TestMain` / `init` 及它们的闭包 —— `t.Setenv` 在那里根本没有 `t` 可用）。
	// 谁把一个「有 `*testing.T` 的用例」的裸 `os.Setenv` 塞进基线，这条照样红：例外只给
	// 「进程级隔离」这一种形状，不给「懒得还原」开后门。
	for f := range cenkTestenvBaseline {
		for _, line := range cenkRawSetenvLinesInTFunc(t, coreDir, f) {
			t.Errorf("%s:%d 的裸 os.Setenv 落在**有 *testing.T 的函数**里 —— 基线只收「没有 *testing.T 的 TestMain/init」，用例里一律 t.Setenv", f, line)
		}
	}
	t.Logf("扫过 %d 个 _test.go · 裸 os.Setenv 剩 %d 件 / %d 处（基线冻结 · 只许下调）",
		scanned, len(got), func() int {
			s := 0
			for _, n := range got {
				s += n
			}
			return s
		}())
}

// cenkTestenvBaseline —— 裸 `os.Setenv` 存量冻结表（件 → 处数）。只许下调，不许新增件。
//
// 存量件的共同点：**全都在没有 `*testing.T` 的 TestMain/init 里**（t.Setenv 用不了；
// 进程级/包级隔离正是这些件的用途，随进程退出即止）。凡有 `*testing.T` 的点一律 t.Setenv，
// 「删掉某个 env」这态也用「t.Setenv 登记原值（Cleanup 还原）＋ os.Unsetenv 真删」表达。
// ★ 这一条由 `cenkRawSetenvLinesInTFunc` 用 AST 硬判（基线件里若出现「有 `*testing.T` 的
// 函数」内的裸 os.Setenv ⇒ 照样红）⇒ 基线只收「进程级隔离」这一种形状。
var cenkTestenvBaseline = map[string]int{
	"cmd/zerg/cli_gate_run_step_test.go":              1, // init()：分片锁域（进程级）
	"internal/chat/main_test.go":                      1, // TestMain：整包模型名册路径（T-less 例外 · 形制照 internal/agent 先例）
	"internal/api/master_scheduler_test.go":           1, // TestMain：整包状态目录
	"internal/loopcore/slice_state_isolation_test.go": 1, // TestMain：整包状态目录
	"internal/memory/memory_testmain_test.go":         3, // TestMain：整包状态目录 + 记忆根（存取成对 · 退出即还原）
	"internal/policy/slice_state_isolation_test.go":   1, // TestMain：整包状态目录
	"internal/store/zdb/migrate_test.go":              1, // TestMain：整包备份目录
	"internal/subtask/plan_cache_statepath_test.go":   1, // TestMain：整包状态目录
}

// cenkFuncTakesT —— 该函数声明/闭包的参数里有没有 `*testing.T`。
func cenkFuncTakesT(n ast.Node) bool {
	var params *ast.FieldList
	switch f := n.(type) {
	case *ast.FuncDecl:
		params = f.Type.Params
	case *ast.FuncLit:
		params = f.Type.Params
	default:
		return false
	}
	if params == nil {
		return false
	}
	for _, fld := range params.List {
		star, ok := fld.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == "testing" && sel.Sel.Name == "T" {
			return true
		}
	}
	return false
}

// cenkRawSetenvLinesInTFunc —— 解析一个基线件，返回「裸 `os.Setenv` 落在有 `*testing.T`
// 的函数体里」的那些行号（空 = 这个例外用得合规）。
//
// 判的是**词法层**的语义：沿 ast.Inspect 的祖先链看每一个 CallExpr，只要有任意一层
// （函数声明 / 闭包）带 `*testing.T` 参数，这一处就不属于「进程级隔离」的例外。
func cenkRawSetenvLinesInTFunc(t *testing.T, coreDir, rel string) []int {
	t.Helper()
	path := filepath.Join(coreDir, filepath.FromSlash(rel))
	if _, err := os.Stat(path); err != nil {
		return nil // 件没了：那只关「基线可下调」这一侧，不是本条判据的错
	}
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("基线件 %s 解析不了（判不了它是不是合法例外）：%v", rel, err)
	}
	var stack []ast.Node
	var lines []int
	ast.Inspect(af, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1] // Inspect 退出一个节点时给 nil
			return false
		}
		stack = append(stack, n)
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Setenv" {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "os" {
			return true
		}
		for _, anc := range stack {
			if cenkFuncTakesT(anc) {
				lines = append(lines, fset.Position(call.Pos()).Line)
				break
			}
		}
		return true
	})
	return lines
}
