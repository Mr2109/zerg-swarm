package main

// closure_exec:1 回归牙（R3/q16）—— 脚本 ⇒ 脚本**一跳**引用，源与目标都只认可执行位。
// 文件名保留历史名（script ← script_ref）；内容已换成 closure_exec 判据面。
//
// 口径（同本件头）：每格断言**判据面**，正控与负控成对：
//
//	· 正控：步命令 `bash A` ＋ A 命令位 `bash B` ⇒ 恰 1 条边，impl 精确到 B；
//	· 负控①（R3 主症）：`zerg gate check who-references A` —— A 是**查询参数**、没被执行
//	  ⇒ 一条边都不收（上一版 script_ref 正是在这里白送 6 条假边）；
//	· 负控②（夹具陷阱）：`cat > "${t}/scripts/…"` —— ${t} 是临时目录，✗ 当仓根解析；
//	· 负控③：B 只出现在注释 / 数据串里 ⇒ 不收，且进 rejected 账（✗ 静默删）；
//	· 继承：同面三个步里只有两个执行 A ⇒ 边只带这两个步（✗ 并全族 face）；
//	· 三态：A 或 B 不存在 ⇒ 0 边 0 诊断；A 读不出 ⇒ 该步 unexpanded、其余步照常。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func afmClosureExecFix(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	g := filepath.Join(root, "scripts", "gates")
	if err := os.MkdirAll(g, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "core"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 步表：两个步执行 a.sh（同面），一个步只是**查询** a.sh，一个步执行 c.sh。
	steps := "add_step gates \"步-A\" tri \"${REPO_ROOT}\" \"bash scripts/gates/a.sh\"\n" +
		"add_step gates \"步-B\" tri \"${REPO_ROOT}\" \"bash scripts/gates/a.sh\"\n" +
		"add_step gates \"步-Q\" tri \"${REPO_ROOT}\" \"zerg gate check who-references scripts/gates/a.sh --json\"\n" +
		"add_step gates \"步-C\" tri \"${REPO_ROOT}\" \"bash scripts/gates/c.sh\"\n"
	write := func(rel, body string) {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("scripts/gates/precommit-gates.sh", steps)
	write("scripts/gates/gate-coverage.config.json",
		`{"scan":{"script_globs":["scripts/gates/*.sh"]},"exclude":{"path_components":[".git"],"prefixes":[]},"whitelist":{"scripts":[]}}`)
	write("scripts/gates/newcmd-paths-baseline.json", `{"count":0}`)
	write("core/a.go", "package main\n")
	// A：命令位执行 b.sh；注释里的 c/d、数据串里的 e、临时目录夹具、不存在的 not-there.sh。
	write("scripts/gates/a.sh", "#!/usr/bin/env bash\n"+
		"bash scripts/gates/b.sh --fast\n"+
		"# bash scripts/gates/c.sh\n"+
		"echo ok  # 旧写法：python3 scripts/gates/d.sh\n"+
		"echo \"python3 scripts/gates/e.sh\"\n"+
		"cat > \"${t}/scripts/gates/b.sh\" <<'FIX'\n"+
		"bash scripts/gates/b.sh\n"+
		"FIX\n"+
		"bash scripts/gates/not-there.sh\n")
	write("scripts/gates/b.sh", "#!/usr/bin/env bash\nexit 0\n")
	write("scripts/gates/c.sh", "#!/usr/bin/env bash\nexit 0\n")
	write("scripts/gates/d.sh", "#!/usr/bin/env bash\nexit 0\n")
	write("scripts/gates/e.sh", "#!/usr/bin/env bash\nexit 0\n")
	return root
}

// TestAFMExecScriptsOnlyCommandPosition —— 可执行位判定（正控 5 · 负控 4）。
func TestAFMExecScriptsOnlyCommandPosition(t *testing.T) {
	cases := []struct {
		name, text string
		want       []string
	}{
		{"解释器+脚本", "bash scripts/gates/a.sh --fast", []string{"scripts/gates/a.sh"}},
		{"python3", "python3 scripts/gates/b.py --json", []string{"scripts/gates/b.py"}},
		{"直接执行", "scripts/gates/c.sh", []string{"scripts/gates/c.sh"}},
		{"仓根变量", `bash "${root}/scripts/gates/a.sh" --list`, []string{"scripts/gates/a.sh"}},
		{"命令替换", `_o="$(bash "${root}/scripts/gates/a.sh" --list --plain 2>&1)"`,
			[]string{"scripts/gates/a.sh"}},
		{"local 间接引用", "local g=\"${root}/scripts/gates/a.sh\"\nif bash \"${g}\" --list; then :; fi",
			[]string{"scripts/gates/a.sh"}},
		{"local 字面量", "local g=scripts/gates/a.sh; bash \"$g\" -h", []string{"scripts/gates/a.sh"}},
		{"查询参数（R3 主症）", "zerg gate check who-references scripts/gates/a.sh --json", nil},
		{"数据串（echo）", `echo "bash scripts/gates/a.sh"`, nil},
		{"注释", "# bash scripts/gates/a.sh", nil},
		{"临时目录夹具", `cat > "${t}/scripts/gates/a.sh" <<'FIX'`, nil},
	}
	for _, c := range cases {
		got := afmExecScripts(c.text)
		if len(got) != len(c.want) {
			t.Fatalf("[%s] 收 %v，期望 %v", c.name, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("[%s] 收 %v，期望 %v", c.name, got, c.want)
			}
		}
	}
}

// TestAFMDeriveClosureExecEdges —— 正控 + 注释/数据串负控 + rejected 账 + 只继承执行步。
func TestAFMDeriveClosureExecEdges(t *testing.T) {
	root := afmClosureExecFix(t)
	stepText, err := afmReadText(root, afmSrcStepTbl)
	if err != nil {
		t.Fatal(err)
	}
	steps, okp := afmParseStepTable(stepText)
	if !okp {
		t.Fatal("步表解析失败")
	}
	loose := map[string][]string{}
	for _, st := range steps {
		for _, sc := range afmCollectNamedScripts(st.cmd) {
			loose[sc] = append(loose[sc], st.name)
		}
	}
	edges, rejected, unexp := afmDeriveClosureExecEdges(root, steps, loose)
	if len(unexp) != 0 {
		t.Fatalf("正常夹具不该有 unexpanded：%v", unexp)
	}
	// 正控：b.sh 恰 2 条边（步-A / 步-B），✗ 步-Q（查询不算）/ ✗ 步-C（同面但不执行 A）。
	got := map[string]bool{}
	for _, e := range edges {
		if e.from != "scripts/gates/a.sh" || e.impl != "scripts/gates/b.sh" {
			t.Fatalf("非预期边：%+v", e)
		}
		got[e.step] = true
	}
	if len(edges) != 2 || !got["步-A"] || !got["步-B"] {
		t.Fatalf("边 = %+v，期望恰 步-A/步-B 两条（✗ 并全族 face、✗ 查询步）", edges)
	}
	if got["步-Q"] || got["步-C"] {
		t.Fatalf("闭包伸到了不该到的步：%+v", edges)
	}
	// 注释里的 c/d、数据串里的 e 一条都不收。
	for _, e := range edges {
		if e.impl == "scripts/gates/c.sh" || e.impl == "scripts/gates/d.sh" || e.impl == "scripts/gates/e.sh" {
			t.Fatalf("注释/数据串里的件被收成边：%+v", e)
		}
	}
	// rejected 账：e.sh（数据串）每条受影响步都必须留痕且注明「目标非可执行位」。
	if len(rejected) != 3 {
		t.Fatalf("rejected 账不对（期望 3 条 = 步-A/步-B/步-Q × e.sh）：%v", rejected)
	}
	for _, ln := range rejected {
		if !strings.Contains(ln, "scripts/gates/e.sh") || !strings.Contains(ln, "目标非可执行位") {
			t.Fatalf("rejected 行缺件名/理由：%s", ln)
		}
	}
	rule := afmClosureExecViaRule(edges[0])
	for _, want := range []string{"closure_exec:1", "scripts/gates/a.sh", "可执行位", "只一跳"} {
		if !strings.Contains(rule, want) {
			t.Fatalf("via_rule 缺 %q：%s", want, rule)
		}
	}
}

// TestAFMDeriveClosureExecEdgesMissingAndUnreadable —— 三态：不存在静默、读不出只影响该步。
func TestAFMDeriveClosureExecEdgesMissingAndUnreadable(t *testing.T) {
	root := afmClosureExecFix(t)
	edges, _, unexp := afmDeriveClosureExecEdges(root, []afmStep{
		{name: "步-缺", cmd: "bash scripts/gates/no-such.sh"},
		{name: "步-A", cmd: "bash scripts/gates/a.sh"},
	}, map[string][]string{"scripts/gates/no-such.sh": {"步-缺"}})
	if len(unexp) != 0 {
		t.Fatalf("不存在的脚本该静默忽略：%v", unexp)
	}
	if len(edges) != 1 || edges[0].impl != "scripts/gates/b.sh" || edges[0].step != "步-A" {
		t.Fatalf("正常步必须照常收边：%+v", edges)
	}

	if err := os.WriteFile(filepath.Join(root, "scripts", "gates", "bad.sh"), []byte{0xff, 0xfe, 0x00, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	edges, _, unexp = afmDeriveClosureExecEdges(root, []afmStep{
		{name: "步-读不出", cmd: "bash scripts/gates/bad.sh"},
		{name: "步-A", cmd: "bash scripts/gates/a.sh"},
	}, map[string][]string{"scripts/gates/bad.sh": {"步-读不出"}})
	if len(unexp) != 1 || !strings.Contains(unexp[0], "步-读不出") || !strings.Contains(unexp[0], "未展开") {
		t.Fatalf("读不出的脚本该给且只给该步一条「未展开」：%v", unexp)
	}
	if len(edges) != 1 || edges[0].impl != "scripts/gates/b.sh" || edges[0].step != "步-A" {
		t.Fatalf("读不出只影响该步，其余步必须照常收边：%+v", edges)
	}
}

// TestAFMBuildMapClosureExec —— 端到端：via=closure_exec；查询步不收；`_closure_exec` 读数块在。
func TestAFMBuildMapClosureExec(t *testing.T) {
	root := afmClosureExecFix(t)
	live, ok := afmBuildMap(root)
	if !ok {
		t.Fatal("afmBuildMap 在夹具上取不到")
	}
	files, okf := live.get(afmK("files"))
	if !okf || files.kind != 'a' {
		t.Fatal("现算表缺 files")
	}
	find := func(pat string) (afmJV, bool) {
		for _, e := range files.arr {
			if pv, okp := e.get(afmK("pattern")); okp && pv.pyStr() == pat {
				return e, true
			}
		}
		return afmJV{}, false
	}
	be, okb := find("scripts/gates/b.sh")
	if !okb {
		t.Fatal("b.sh 没进声明表 ⇒ 改 B 仍选不中该步（漏报未修）")
	}
	stepSet := map[string]string{}
	ruleSet := map[string]string{}
	if sv, oks := be.get(afmK("steps")); oks && sv.kind == 'a' {
		for _, el := range sv.arr {
			nv, _ := el.get(afmK("step"))
			vv, _ := el.get(afmK("via"))
			rv, _ := el.get(afmK("via_rule"))
			stepSet[nv.pyStr()] = vv.pyStr()
			ruleSet[nv.pyStr()] = rv.pyStr()
		}
	}
	if len(stepSet) != 2 || stepSet["步-A"] != "closure_exec" || stepSet["步-B"] != "closure_exec" {
		t.Fatalf("b.sh 的步集/via 不对（期望 步-A/步-B 均 closure_exec）：%v", stepSet)
	}
	if _, hit := stepSet["步-Q"]; hit {
		t.Fatalf("查询步（who-references 参数）被算成受影响：%v", stepSet)
	}
	if !strings.Contains(ruleSet["步-A"], "scripts/gates/a.sh") || !strings.Contains(ruleSet["步-A"], "closure_exec:1") {
		t.Fatalf("via_rule 没写清上游脚本：%q", ruleSet["步-A"])
	}
	// 负控：注释/数据串/不存在的件**一步都不带**（允许以 0 步的扫描条目存在）。
	stepsOf := func(pat string) []string {
		out := []string{}
		e, hit := find(pat)
		if !hit {
			return out
		}
		if sv, oks := e.get(afmK("steps")); oks && sv.kind == 'a' {
			for _, el := range sv.arr {
				nv, _ := el.get(afmK("step"))
				out = append(out, nv.pyStr())
			}
		}
		return out
	}
	if got := stepsOf("scripts/gates/d.sh"); len(got) != 0 {
		t.Fatalf("注释里的 d.sh 被收成受影响：%v", got)
	}
	if got := stepsOf("scripts/gates/e.sh"); len(got) != 0 {
		t.Fatalf("数据串里的 e.sh 被收成受影响：%v", got)
	}
	if got := stepsOf("scripts/gates/not-there.sh"); len(got) != 0 {
		t.Fatalf("不存在的脚本被收成受影响：%v", got)
	}
	// 正控（对照）：c.sh 只由「执行它」的步-C 认出（direct），不是从 a.sh 的注释里来的。
	if got := stepsOf("scripts/gates/c.sh"); len(got) != 1 || got[0] != "步-C" {
		t.Fatalf("c.sh 的步集不对（期望恰 步-C · direct）：%v", got)
	}
	// 零回归：A 本身仍是 literal/direct。
	ae, oka := find("scripts/gates/a.sh")
	if !oka {
		t.Fatal("A 的 literal 条目丢了（现规则回归）")
	}
	if sv, oks := ae.get(afmK("steps")); oks && sv.kind == 'a' && len(sv.arr) == 3 {
		for _, el := range sv.arr {
			if vv, _ := el.get(afmK("via")); vv.pyStr() != "direct" {
				t.Fatalf("A 的 literal 边被新逻辑改了：%+v", el)
			}
		}
	} else {
		t.Fatalf("A 的 literal 步集不对（期望 3 步 = 步-A/步-B/步-Q）：%+v", sv)
	}
	// 三态：`_closure_exec` 读数块在，count=2。
	ce, okce := live.get(afmK("_closure_exec"))
	if !okce || ce.kind != 'o' {
		t.Fatal("现算表缺 `_closure_exec` 读数块")
	}
	if cv, okc := ce.get(afmK("count")); !okc || cv.num != "2" {
		t.Fatalf("_closure_exec.count 不等于 2：%+v", cv)
	}
	if uv, oku := ce.get(afmK("unexpanded")); !oku || uv.kind != 'a' || len(uv.arr) != 0 {
		t.Fatalf("正常夹具不该有未展开行：%+v", uv)
	}
	if rv, okr := ce.get(afmK("rejected")); !okr || rv.kind != 'a' || len(rv.arr) != 3 {
		t.Fatalf("rejected 账应恰 3 条（步-A/步-B/步-Q × e.sh 数据串）：%+v", rv)
	}
}
