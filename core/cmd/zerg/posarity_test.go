package main

// posarity_test.go —— 多余位置参数统一拦截（`GAP-20261029-11` · `R-7` 收口）的机检。
//
// 钉四格（每格都配成对负控）：
//
//	① 多余 ⇒ 2 且**逐项点名**、stdout 0 字节（拒在起命令之前 ⇒ 零副作用）；
//	② 变长 ⇒ 不数基数（`gap regress` / `publish set` / `chat send` / `ask` 这一档）；
//	③ 声明读不到 ⇒ 8（闭集外的 arity / `any` 未落账 —— 不许猜一个数就放行）；
//	④ 棘轮 ⇒ 命令树里每条 `arity:"any"` 都必须在 posArityDecl / posArityExempt 之一落账，
//	   外加静态自检：登记的上限不得**小于** handler 真读到的下标（否则就是误杀隐患）。
//
// 跑法：cd core && go test ./cmd/zerg -run TestPosArity -count=1

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// posArityRun 跑一次当前源码（不是盘上旧制品），返回 (rc, stdout, stderr)。
func posArityRun(t *testing.T, argv ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	rc := run(argv, &out, &errb)
	return rc, out.String(), errb.String()
}

// TestPosArityExtrasRejectedAndNamed —— 本单的两组反例：修前 rc=0、静默吞；修后 rc=2、逐项点名。
func TestPosArityExtrasRejectedAndNamed(t *testing.T) {
	cases := []struct {
		name string
		argv []string
		want []string // 必须逐项出现在 stderr 首行（带引号点名）
	}{
		{
			name: "model show 多给一枚（与 GAP 正文的 chat model 同型）",
			argv: []string{"model", "show", "example-35b-v2", "EXTRA"},
			want: []string{`"EXTRA"`},
		},
		{
			name: "gap ls 多给三枚（arity:none 面的逐项点名）",
			argv: []string{"gap", "ls", "a", "b", "c"},
			want: []string{`"a"`, `"b"`, `"c"`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rc, out, errb := posArityRun(t, tc.argv...)
			if rc != exitUsage {
				t.Fatalf("rc=%d（要 2 = 用法错）· stderr=%q", rc, errb)
			}
			if out != "" {
				t.Fatalf("stdout 要 0 字节（拒在起命令之前 ⇒ 零副作用），得到 %q", out)
			}
			first := errb
			if i := strings.IndexByte(first, '\n'); i >= 0 {
				first = first[:i]
			}
			if !strings.Contains(first, "多余位置参数") {
				t.Fatalf("stderr 首行要以「多余位置参数」点名，得到 %q", first)
			}
			for _, w := range tc.want {
				if !strings.Contains(first, w) {
					t.Errorf("首行没有逐项点名 %s：%q", w, first)
				}
			}
		})
	}
}

// TestPosArityNegativeControl_NoExtrasStillRuns —— 成对负控：**正好给满**时不许被本闸拦。
func TestPosArityNegativeControl_NoExtrasStillRuns(t *testing.T) {
	// `model show <id>` 是只读面：不给 EXTRA 时照旧执行（rc 由命令自己定，不许是「多余位置参数」）。
	rc, _, errb := posArityRun(t, "model", "show", "example-35b-v2")
	if rc == exitUsage && strings.Contains(errb, "多余位置参数") {
		t.Fatalf("没给多余参数却被本闸拦下：rc=%d · stderr=%q", rc, errb)
	}
	// `help model show`：主题是两词（help 登记为变长）⇒ 同样不许报多余。
	if _, _, errb := posArityRun(t, "help", "model", "show"); strings.Contains(errb, "多余位置参数") {
		t.Fatalf("`help model show` 是合法多词主题，被误判成多余位置参数：%q", errb)
	}
}

// TestPosArityVariadicPasses —— 变长面：声明 `any` + exempt 落账 ⇒ 不数基数（既有机制）。
func TestPosArityVariadicPasses(t *testing.T) {
	for _, path := range []string{
		"gap regress", "publish set", "chat send", "chat steer", "ask", "ai chat",
		"archive hash", "gap reread", "code git-two-way", "job start", "help",
	} {
		c := posArityCommandOf(path)
		if c == nil {
			t.Fatalf("命令树里没有 %q", path)
		}
		_, variadic, ok := posArityCap(c)
		if !ok {
			t.Errorf("`%s` 的声明读不到（要的是「变长、可放行」）", path)
		}
		if !variadic {
			t.Errorf("`%s` 是真变长命令，却被登记成定长 ⇒ 会误杀多词输入", path)
		}
	}
}

// TestPosArityUndeclaredIsBlocked —— 三态之「声明读不到」⇒ 8（fail-closed，不执行）。
func TestPosArityUndeclaredIsBlocked(t *testing.T) {
	fake := &command{path: []string{"posarity", "fake"}, arity: "exact(x)"}
	inv := &invocation{
		path: []string{"posarity", "fake"},
		args: []string{"A"},
		orig: []string{"zerg", "posarity", "fake", "A"},
	}
	var out, errb bytes.Buffer
	rc, done := positionalArityGate(fake, inv, &out, &errb)
	if !done {
		t.Fatalf("声明读不到时必须收口（done=true），得到 done=false")
	}
	if rc != exitBlocked {
		t.Fatalf("rc=%d（要 8 = 不给结论）· stderr=%q", rc, errb.String())
	}
	if out.Len() != 0 {
		t.Fatalf("stdout 要 0 字节，得到 %q", out.String())
	}
	if !strings.Contains(errb.String(), "位置参数声明读不到") {
		t.Fatalf("stderr 要点名「声明读不到」，得到 %q", errb.String())
	}

	// 同一判据的负控：`any` 登记在案 ⇒ 不因「读不到」被拦。
	out.Reset()
	errb.Reset()
	ok := &command{path: []string{"gap", "regress"}, arity: arityAny}
	if rc, done := positionalArityGate(ok, &invocation{
		args: []string{"a", "b"},
		orig: []string{"zerg", "gap", "regress", "a", "b"},
	}, &out, &errb); done {
		t.Fatalf("`gap regress` 在案变长，不该被拦：rc=%d", rc)
	}
}

// TestPosArityRatchet —— 存量棘轮：每条 `arity:"any"` 的命令都要在两张表之一落账。
//
// 新增命令若只写 `arity:"any"`（= 修前那种「不数基数」的沉默），这条测试当场红 ⇒
// 要么数清基数进 decl，要么在 exempt 写明理由。判据只许收紧，不许放宽。
func TestPosArityRatchet(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range commands {
		key := strings.Join(c.path, " ")
		seen[key] = true
		// 闸外边界：`passthrough` 永不判；`danger` 则**看有没有在 decl 数出上限**
		// （`posArityGateApplies`：登记即接管）。所以危险档在 decl 里落账**不是**冒充 ——
		// 它是「本闸判这条」的登记（`TestPosArityDangerDeclaredIsLive` 真敲一遍验它还活着）；
		// 反过来，闸外的命令（透传型 / 未登记上限的危险档）谁塞进两张表，这条当场红。
		if c.passthrough {
			if _, ok := posArityDecl[key]; ok {
				t.Errorf("`%s` 是透传型（位置参数逐字转发给被包脚本），不该登记 posArityDecl", key)
			}
			if _, ok := posArityExempt[key]; ok {
				t.Errorf("`%s` 是透传型，不该登记 posArityExempt", key)
			}
			continue
		}
		if c.danger != nil && !posArityGateApplies(c) {
			if _, ok := posArityDecl[key]; ok {
				t.Errorf("`%s` 是危险档且没登记上限（闸不判），不该登记 posArityDecl", key)
			}
			if _, ok := posArityExempt[key]; ok {
				t.Errorf("`%s` 是危险档（闸外），不该登记 posArityExempt", key)
			}
			continue
		}
		if c.arity != arityAny {
			if _, inDecl := posArityDecl[key]; inDecl {
				t.Errorf("`%s` 的 arity=%q（非 any）却登记在 posArityDecl —— 两处声明打架", key, c.arity)
			}
			continue
		}
		if _, ok := posArityDecl[key]; ok {
			continue
		}
		if reason, ok := posArityExempt[key]; !ok || strings.TrimSpace(reason) == "" {
			t.Errorf("`%s` 声明 arity=any 但没落账：要么在 posArityDecl 数出上限，要么在 posArityExempt 写明理由", key)
		}
	}
	for path := range posArityDecl {
		if !seen[path] {
			t.Errorf("posArityDecl 登记了命令树里不存在的路径 %q", path)
		}
	}
	for path := range posArityExempt {
		if !seen[path] {
			t.Errorf("posArityExempt 登记了命令树里不存在的路径 %q", path)
		}
	}
}

// TestPosArityDangerDeclaredIsLive —— 危险档里登记在 decl 的命令必须**真被判**（不是死代码）。
//
// 修前：`apply` / `chat compact` / `chat model` / `cocoon close` / `gap diff` 五条登记在 decl，
// dispatch 却用 `cmd.danger == nil` 一把跳过所有危险档 ⇒ 登记是**死代码**，实测
// `zerg chat model --session <id> <模型名>` rc=0、模型没切（本闸要堵的洞没堵住）。
// 修后：判据收在 `posArityGateApplies`（decl 登记即接管）。本格给每条**两向**牙：
//
//	① dispatch 判据为真（`posArityGateApplies`）；
//	② 多给一枚 ⇒ 退 2 + 首行「多余位置参数」+ stdout 零字节；
//	③ 正好给满 ⇒ 不拦（成对负控，防误杀）。
//
// 只直接调**本闸**（不 run 命令）⇒ 零副作用：不会真停茧、真写报告件、真发请求。
func TestPosArityDangerDeclaredIsLive(t *testing.T) {
	guarded := 0
	for path, limit := range posArityDecl {
		c := posArityCommandOf(path)
		if c == nil || c.danger == nil {
			continue // 非危险档那一面归 TestPosArityRatchet / DeclCoversHandler
		}
		guarded++
		if !posArityGateApplies(c) {
			t.Errorf("`%s` 危险档 + 已登记上限 %d，dispatch 却不判（登记是死代码）", path, limit)
			continue
		}
		args := make([]string, 0, limit+1)
		for i := 0; i <= limit; i++ {
			args = append(args, "a"+strconv.Itoa(i))
		}
		orig := append([]string{"zerg"}, append(append([]string{}, c.path...), args...)...)
		var out, errb bytes.Buffer
		rc, done := positionalArityGate(c, &invocation{path: c.path, args: args, orig: orig,
			kv: map[string][]string{}}, &out, &errb)
		if !done || rc != exitUsage {
			t.Errorf("`%s` 多给一枚（上限 %d）应被本闸拦下退 2，实得 rc=%d done=%v stderr=%q",
				path, limit, rc, done, errb.String())
			continue
		}
		if out.Len() != 0 {
			t.Errorf("`%s` 拒在起命令之前 ⇒ stdout 要 0 字节，实得 %q", path, out.String())
		}
		if first := strings.SplitN(errb.String(), "\n", 2)[0]; !strings.Contains(first, "多余位置参数") {
			t.Errorf("`%s` stderr 首行要以「多余位置参数」开头，实得 %q", path, first)
		}
		// ③ 成对负控：正好给满不许拦（本闸只判「多出来的」，不是「有位置参数就拦」）。
		okArgs := append([]string{}, args[:limit]...)
		okOrig := append([]string{"zerg"}, append(append([]string{}, c.path...), okArgs...)...)
		if rc, done := positionalArityGate(c, &invocation{path: c.path, args: okArgs, orig: okOrig,
			kv: map[string][]string{}}, &out, &errb); done {
			t.Errorf("`%s` 正好给满 %d 枚却被拦：rc=%d（误杀）", path, limit, rc)
		}
	}
	if guarded == 0 {
		t.Fatal("一条「危险档 + 已登记上限」都没扫到 —— 本格没真跑（不许当绿）")
	}
	if guarded < 5 {
		t.Errorf("「危险档 + 已登记上限」只扫到 %d 条（本版 5 条：apply/chat compact/chat model/cocoon close/gap diff）"+
			" —— 登记被删了？删了就把这一格一起改小，别让它空转", guarded)
	}
	t.Logf("危险档登记面：%d 条已被本闸真判（多给 ⇒ 2 · 给满 ⇒ 放行）", guarded)
}

// TestPosArityDeclCoversHandler —— 全量静态自检（误杀面）：
// 登记的上限**不得小于** handler 真读到的下标。
//
// 只做「小于」这一侧的硬判：`max == limit` 的那几条是「handler 自己在错误文案里点多余那枚」
// （如 `agent bench` 的 `inv.args[1]`），不是误杀；`max > limit` 才是真隐患（闸会在 handler
// 还想读的位置参数上先退 2）。
func TestPosArityDeclCoversHandler(t *testing.T) {
	scanned, soft := 0, 0
	for path, limit := range posArityDecl {
		c := posArityCommandOf(path)
		if c == nil || c.run == nil {
			t.Errorf("`%s` 登记了上限但命令树里没有可执行的 run", path)
			continue
		}
		maxIdx, variadic, ok := posArityHandlerScan(c.run)
		if !ok {
			// 拿不到源码（`-trimpath` 一类）⇒ 跳过这一条，不假绿。
			t.Logf("拿不到 `%s` 的源码（跳过静态自检）", path)
			continue
		}
		scanned++
		if variadic {
			t.Errorf("`%s` 声明 exact(%d)，handler 却整段吃 `inv.args`（Join/range/切片）⇒ 会误杀", path, limit)
			continue
		}
		if maxIdx > limit {
			t.Errorf("`%s` 声明 exact(%d)，handler 真读到 `inv.args[%d]` ⇒ 闸会在 handler 还想读的位置上先退 2（误杀）",
				path, limit, maxIdx)
		} else if limit > 0 && maxIdx == limit {
			soft++
			t.Logf("注：`%s` 上限 %d，handler 在「多给了」的文案里读到 [%d]（自拒路径，非误杀）", path, limit, maxIdx)
		}
	}
	if scanned == 0 {
		t.Fatalf("一条 handler 都没扫到 —— 自检没真跑（不许当绿）")
	}
	t.Logf("全量静态自检：扫到 %d 条定长命令 · %d 条自拒路径注记 · 0 条误杀", scanned, soft)
}

// posArityCommandOf 按 "a b c" 取命令树里的那一条。
func posArityCommandOf(path string) *command {
	want := strings.Fields(path)
	for _, c := range commands {
		if len(c.path) != len(want) {
			continue
		}
		same := true
		for i := range want {
			if c.path[i] != want[i] {
				same = false
				break
			}
		}
		if same {
			return c
		}
	}
	return nil
}

// posArityHandlerScan 静态读一个 handler 的 `inv.args` 读法。
//
// 返回 (最大下标, 是否整段吃, 是否扫得到)。只认这几形：
// `inv.args[N]`、`inv.args[i:]`、`range inv.args`、`strings.Join(inv.args, …)`、
// `chatArgAt(inv, N)`。helper 里的间接读不在这一格（那份由人逐条读过 —— 见 posarity.go 的理由）。
func posArityHandlerScan(fn func(*invocation, io.Writer, io.Writer) int) (int, bool, bool) {
	if fn == nil {
		return -1, false, false
	}
	pc := runtime.FuncForPC(reflect.ValueOf(fn).Pointer())
	if pc == nil {
		return -1, false, false
	}
	// 包名是 main，但 `pc.Name()` 给的是**导入路径** + `.` + 函数名
	// （`github.com/…/cmd/zerg.cmdModelShow`）⇒ 先剥路径、再剥包名。
	name := pc.Name()
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.Index(name, "."); i >= 0 {
		if strings.Contains(name[i:], ".func") {
			return -1, false, false // 闭包壳：没有同名的 FuncDecl，这一格跳过
		}
		name = name[i+1:]
	}
	file, _ := pc.FileLine(pc.Entry())
	if file == "" {
		return -1, false, false
	}
	fset := token.NewFileSet()
	af, err := parser.ParseFile(fset, file, nil, 0)
	if err != nil {
		return -1, false, false
	}
	var body *ast.BlockStmt
	for _, d := range af.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Name.Name == name && fd.Recv == nil {
			body = fd.Body
			break
		}
	}
	if body == nil {
		return -1, false, false
	}
	isArgs := func(e ast.Expr) bool {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		return ok && id.Name == "inv" && sel.Sel.Name == "args"
	}
	maxIdx, variadic := -1, false
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.IndexExpr:
			if isArgs(x.X) {
				// 非字面下标（`inv.args[eggSignMaxArgs]` 这种常量名）不算变长：
				// 它出现在「多给了第 N 枚」的文案里，是**自拒**读数，不是整段吃。
				if bl, ok := x.Index.(*ast.BasicLit); ok && bl.Kind == token.INT {
					if v, err := strconv.Atoi(bl.Value); err == nil && v > maxIdx {
						maxIdx = v
					}
				}
			}
		case *ast.SliceExpr:
			if isArgs(x.X) {
				variadic = true
			}
		case *ast.RangeStmt:
			if isArgs(x.X) {
				variadic = true
			}
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "strings" && sel.Sel.Name == "Join" {
					for _, a := range x.Args {
						if isArgs(a) {
							variadic = true
						}
					}
				}
			}
			if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "chatArgAt" && len(x.Args) == 2 {
				if bl, ok := x.Args[1].(*ast.BasicLit); ok && bl.Kind == token.INT {
					if v, err := strconv.Atoi(bl.Value); err == nil && v > maxIdx {
						maxIdx = v
					}
				}
			}
		}
		return true
	})
	return maxIdx, variadic, true
}

// ---- `GAP-20261029-11` 的第二条路（2026-11-05 现读实据）-----------------------------------
//
// 数量闸收口后，`chat model <会话> <模型名>` 已退 2；但**同一条病**还有一路活口：
// `chat model --session <id> <模型名>` 只给一枚位置参数 ⇒ 在上限 1 眼里「正好给满」⇒ 放行；
// 命令侧 `chatSessionFromInv` 见 `--session` 就**先返回**、位置槽那一枚再没人读 ⇒ rc=0、
// `changed=false`、只印当前值、模型没切（用户以为切了，实际还在原模型上跑）。
//
// 下面三格钉住它：正控（rc=2 + 逐项点名 + 点名占槽旗标 + stdout 零字节）、
// 三条成对负控（没给 `--session` / 给了但没位置参数 / 别的命令给 `--session`）、
// 一张登记面棘轮（键必须在命令树里 · 旗标必须在 usage 里 —— 否则规则永远够不到 = 假绿）。

// TestPosAritySelectorFlagOccupiesSlot —— 槽被 `--session` 占掉后，位置参数 ⇒ 2 且点名。
func TestPosAritySelectorFlagOccupiesSlot(t *testing.T) {
	const sid = "chat_20261105_180945_ad4b1d"
	rc, out, errb := posArityRun(t, "chat", "model", "--session", sid, "Qwen3.8-27B")
	if rc != exitUsage {
		t.Fatalf("rc=%d（要 2 = 用法错）· stderr=%q", rc, errb)
	}
	if out != "" {
		t.Fatalf("stdout 要 0 字节（拒在起命令之前 ⇒ 零副作用），得到 %q", out)
	}
	first := errb
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	for _, want := range []string{"多余位置参数", `"Qwen3.8-27B"`, "--session", "--model"} {
		if !strings.Contains(first, want) {
			t.Fatalf("首行缺 %s（要逐项点名 + 点名占槽旗标 + 点名正确写入口）：%q", want, first)
		}
	}
	// 判词不许退化成数量形：那样读起来像「用户给多了」，而真相是这一枚**根本没入口**。
	if strings.Contains(first, "只收 1 个位置参数") {
		t.Fatalf("判词退化成数量形（会把「值没人读」读成「给多了」）：%q", first)
	}
}

// TestPosAritySlotTakenNegativeControls —— 成对负控：本表只管登记过的那一格。
func TestPosAritySlotTakenNegativeControls(t *testing.T) {
	const (
		sid   = "chat_20261105_180945_ad4b1d"
		model = "Qwen3.8-27B"
	)
	gateOf := func(c *command, inv *invocation) (int, bool) {
		var out, errb bytes.Buffer
		return positionalArityGate(c, inv, &out, &errb)
	}
	cm := posArityCommandOf("chat model")
	if cm == nil {
		t.Fatal("命令树里没有 `chat model`")
	}
	// ① 没给 `--session`：位置槽照旧（1 枚 = 会话 id，合法）⇒ 不拦。
	if rc, done := gateOf(cm, &invocation{path: []string{"chat", "model"}, args: []string{sid},
		orig: []string{"zerg", "chat", "model", sid}, kv: map[string][]string{}}); done {
		t.Fatalf("没给 `--session` 却在位置槽上被拦：rc=%d", rc)
	}
	// ② 给了 `--session` 但**没有**位置参数：这是 help 里的主用法 ⇒ 不拦。
	if rc, done := gateOf(cm, &invocation{path: []string{"chat", "model"},
		orig: []string{"zerg", "chat", "model", "--session", sid},
		kv:   map[string][]string{"--session": {sid}}}); done {
		t.Fatalf("`chat model --session <id>`（只读面）被拦：rc=%d", rc)
	}
	// ③ `--last` **不**在占槽表里：它的位置参数在命令侧就先被当 id 读（形状不合法 ⇒ 已有 rc=2），
	//    不属静默吞 ⇒ 本闸不许劫持它的判词（此处只钉「闸没拦」）。
	invLast := &invocation{path: []string{"chat", "model"}, args: []string{model},
		orig: []string{"zerg", "chat", "model", "--last", model}, kv: map[string][]string{}}
	invLast.last = true
	if rc, done := gateOf(cm, invLast); done {
		t.Fatalf("`--last` 不在占槽表里，却被本闸拦：rc=%d", rc)
	}
	// ④ 别的命令给 `--session` 不受本表影响（表按命令路径逐条登记）。
	if show := posArityCommandOf("chat show"); show != nil {
		if rc, done := gateOf(show, &invocation{path: []string{"chat", "show"}, args: []string{sid},
			orig: []string{"zerg", "chat", "show", sid}, kv: map[string][]string{"--session": {sid}}}); done {
			t.Fatalf("`chat show --session <id> <id>` 被 `chat model` 的规则连坐：rc=%d", rc)
		}
	}
}

// TestPosAritySlotTakenIsKnown —— 登记面棘轮：键必须在命令树里、旗标必须在 usage 里。
//
// 旗标没在 usage 里 ⇒ 真给会先退 2「未知旗标」，占槽规则**永远够不到**（= 假绿）；所以两处必须同名同形。
func TestPosAritySlotTakenIsKnown(t *testing.T) {
	for path, rule := range posAritySlotTaken {
		c := posArityCommandOf(path)
		if c == nil {
			t.Errorf("posAritySlotTaken 登记了命令树里不存在的路径 %q", path)
			continue
		}
		if len(rule.Flags) == 0 {
			t.Errorf("`%s` 的占槽规则没登记旗标（空表 ⇒ 规则永远不触发）", path)
		}
		if strings.TrimSpace(rule.Reason) == "" {
			t.Errorf("`%s` 的占槽规则没写理由", path)
		}
		for _, f := range rule.Flags {
			if !usageDeclaresFlag(c, f) {
				t.Errorf("`%s` 的 usage 没列 %s ⇒ 真给先退 2「未知旗标」，占槽规则永远够不到", path, f)
			}
		}
	}
}
