// check_affected_map_closure_test.go —— closure:1 机械推导边（无入边步 ⇒ 实现件）的**成对负控**。
//
// 口径（同 check_affected_map_test.go）：✗ 禁恒绿 —— 每格断言判据面（收到的边／没收的边／原因行），
// 且**正控与负控成对**：
//
//	· 正控①：id 在 inproc 表且入口唯一命中 ⇒ 收到 1 条边，impl 精确到件；
//	· 正控②：id **不在** inproc 表但 `scripts/gates/<id>.sh` 唯一在盘 ⇒ 收 1 条**转发壳**边；
//	· 正控③：`zerg gate check <id>; rc=$?`（尾分号）/ 环境变量前缀 / `[ … ] ||` 之后 ⇒
//	  都是**执行位**，必须收到边（q17 补：无条目步正是这批被旧口径放掉的）；
//	· 负控①：入口在**两件**里都有定义 ⇒ 多命中 ⇒ **不收**（判不了不许猜）、並点名两件；
//	· 负控②：id 不在表且 `scripts/gates/<id>.{sh,py}` 两件同在 ⇒ 判不了 ⇒ 不收；
//	· 负控③：`zerg gate check` 只出现在**引号里的字面量**（`echo "…"`）⇒ 不是执行位 ⇒ 不收；
//	· 负控④：已有入边的步（covered=true）⇒ 一条边都不补（direct 与 closure:1 不许打架）。
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func afmClosureFix(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "core", "cmd", "zerg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	table := `package main

import "io"

var gateCheckGoEntry = map[string]func(stdout, stderr io.Writer, argv []string) int{
	"uniq-gate":   uniqGateMain,
	"dup-gate":    dupGateMain,
	"shell-gate":  shellGateMain,
}
`
	files := map[string]string{
		"gate_inproc_table.go": table,
		"uniq.go":              "package main\n\nfunc uniqGateMain(stdout, stderr io.Writer, argv []string) int { return 0 }\n",
		// 入口在**两件**里都有定义 ⇒ 多命中 ⇒ 判不了。
		"dup_a.go":     "package main\n\nfunc dupGateMain(a, b int) int { return 0 }\n",
		"dup_b.go":     "package main\n\nfunc dupGateMain(a, b int) int { return 0 }\n",
		"shell.go":     "package main\n\nfunc shellGateMain(a, b int) int { return 0 }\n",
		"unrelated.go": "package main\n\nfunc helperNotAGate(a, b int) int { return 0 }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// M1 转发壳夹具：`shell-only-gate` 只有 .sh（唯一 ⇒ 收），`both-gate` 两件同在（⇒ 判不了）。
	gs := filepath.Join(root, "scripts", "gates")
	if err := os.MkdirAll(gs, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"shell-only-gate.sh", "both-gate.sh", "both-gate.py"} {
		if err := os.WriteFile(filepath.Join(gs, n), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestAFMGateIDsFromCmd(t *testing.T) {
	cases := []struct {
		cmd  string
		want []string
	}{
		// 旧口径：整条命令就是 `zerg gate check <id> …`。
		{"zerg gate check check-doc-meta --scope formal --missing=fail", []string{"check-doc-meta"}},
		{"   zerg gate check isolate-ro", []string{"isolate-ro"}},
		// 执行位①：尾分号（`rc=$?` 跟在后面）。
		{"zerg gate check check-zero-side-effect; rc=$?; if [ \"$rc\" = 8 ]; then exit 2; fi", []string{"check-zero-side-effect"}},
		// 执行位②：环境变量前缀。
		{"ZERG_DEVDOCS_ROOT=\"${ZERG_DEVDOCS_ROOT:-}\" zerg gate check check-doc-cmds", []string{"check-doc-cmds"}},
		// 执行位③：`||` 之后 / `{ …; }` 之内。
		{"[ -d \"${REL_D}\" ] || { echo 缺件; exit 2; }; zerg gate check pack-release --verify", []string{"pack-release"}},
		// 执行位④：`!` 前缀与 `$(…)`。
		{"if ! zerg gate check isolate-ro; then exit 1; fi", []string{"isolate-ro"}},
		{"o=$(zerg gate check check-doc-cmds)", []string{"check-doc-cmds"}},
		// 多 id（同一命令串联两门）⇒ 全收 · 去重 · 出现序。
		{"zerg gate check a-gate; zerg gate check b-gate; zerg gate check a-gate", []string{"a-gate", "b-gate"}},
		// 引号里的字面量不是执行位（✗ 把 echo 的文本当命令）。
		{"echo \"zerg gate check uniq-gate\"", nil},
		{"echo 'zerg gate check uniq-gate'", nil},
		// 根本不是 gate check。
		{"n=0; for f in scripts/*.sh; do bash -n \"$f\"; done", nil},
		{"zerg gate check ", nil},
		{"zerg gap show GAP-20261101-11", nil},
	}
	for _, c := range cases {
		got := afmGateIDsFromCmd(c.cmd)
		if len(got) != len(c.want) {
			t.Fatalf("afmGateIDsFromCmd(%q) = %v，期望 %v", c.cmd, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("afmGateIDsFromCmd(%q) = %v，期望 %v", c.cmd, got, c.want)
			}
		}
		// 旧签名必须与首个 id 同值（下游只读它）。
		id, ok := afmGateIDFromCmd(c.cmd)
		if len(c.want) == 0 {
			if ok {
				t.Fatalf("afmGateIDFromCmd(%q) 不该判出 id：%q", c.cmd, id)
			}
			continue
		}
		if !ok || id != c.want[0] {
			t.Fatalf("afmGateIDFromCmd(%q) = (%q,%v)，期望 (%q,true)", c.cmd, id, ok, c.want[0])
		}
	}
}

func TestAFMDeriveClosureEdges(t *testing.T) {
	root := afmClosureFix(t)
	steps := []afmStep{
		{scope: "gates", name: "步-唯一命中", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check uniq-gate --scope formal"},
		{scope: "gates", name: "步-多命中", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check dup-gate"},
		{scope: "gates", name: "步-转发壳", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check shell-only-gate --strict"},
		{scope: "gates", name: "步-壳两件", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check both-gate"},
		{scope: "gates", name: "步-尾分号", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check shell-gate; rc=$?"},
		{scope: "gates", name: "步-前缀赋值", mode: "tri", dir: "${REPO_ROOT}", cmd: "FOO=1 zerg gate check uniq-gate"},
		{scope: "gates", name: "步-引号字面量", mode: "tri", dir: "${REPO_ROOT}", cmd: "echo \"zerg gate check uniq-gate\""},
		{scope: "gates", name: "步-已有入边", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check uniq-gate"},
	}
	covered := map[string]bool{"步-已有入边": true}

	edges, amb := afmDeriveClosureEdges(root, steps, covered)

	byStep := map[string]afmClosureEdge{}
	for _, e := range edges {
		if _, dup := byStep[e.step]; dup {
			t.Fatalf("同一步收到两条边（会与 direct/自身打架）：%+v", edges)
		}
		byStep[e.step] = e
	}
	// 正控①：inproc 表 → 入口 → 定义件，唯一命中。
	e, ok := byStep["步-唯一命中"]
	if !ok {
		t.Fatalf("唯一命中步没收到边：%+v", edges)
	}
	if e.gateID != "uniq-gate" || e.entry != "uniqGateMain" || e.shell ||
		e.impl != filepath.Join("core", "cmd", "zerg", "uniq.go") {
		t.Fatalf("边内容不对：%+v", e)
	}
	// via_rule 必须写清推导链（id → 入口 → 本件），✗ 只给个 closure:1 值等于让人猜。
	for _, want := range []string{"closure:1", "zerg gate check uniq-gate", "uniqGateMain", "唯一命中"} {
		if !strings.Contains(afmClosureViaRule(e), want) {
			t.Fatalf("via_rule 缺 %q：%s", want, afmClosureViaRule(e))
		}
	}
	// 正控②：id 不在 inproc 表 ⇒ M1 转发壳唯一命中即实现件，且 via_rule 写明是壳。
	e, ok = byStep["步-转发壳"]
	if !ok || !e.shell || e.impl != filepath.Join("scripts", "gates", "shell-only-gate.sh") {
		t.Fatalf("转发壳边不对：%+v（在边集里=%v）", e, ok)
	}
	if !strings.Contains(afmClosureViaRule(e), "M1 脚本档判据件") {
		t.Fatalf("壳边的 via_rule 没写清是 M1 脚本档：%s", afmClosureViaRule(e))
	}
	// 正控③：尾分号 / 前缀赋值 都是执行位（q17 补的就是这批）。
	if b, ok := byStep["步-尾分号"]; !ok || b.gateID != "shell-gate" || b.entry != "shellGateMain" {
		t.Fatalf("尾分号步没按执行位收到边：%+v（在边集里=%v）", b, ok)
	}
	if b, ok := byStep["步-前缀赋值"]; !ok || b.gateID != "uniq-gate" {
		t.Fatalf("前缀赋值步没按执行位收到边：%+v（在边集里=%v）", b, ok)
	}

	// 负控①：多命中 ⇒ 不收 + 逐件点名（不许挑第一个）。
	multi := false
	for _, line := range amb {
		if strings.Contains(line, "步-多命中") {
			multi = true
			if !strings.Contains(line, "dup_a.go") || !strings.Contains(line, "dup_b.go") {
				t.Fatalf("多命中诊断没点名两件：%s", line)
			}
		}
	}
	if !multi {
		t.Fatalf("多命中没进 ambiguous：%v", amb)
	}
	// 负控②：名录里同名多件（both-gate.sh ＋ both-gate.py）⇒ 判不了、写进 ambiguous。
	dup := false
	for _, line := range amb {
		if strings.Contains(line, "步-壳两件") && strings.Contains(line, "同名多件") {
			dup = true
		}
	}
	if !dup {
		t.Fatalf("同名多件没进 ambiguous（不许挑一个）：%v", amb)
	}
	// 负控③：引号字面量 ⇒ 既不收边、也不进 ambiguous（人工档，不是异常）。
	for _, bad := range []string{"步-多命中", "步-壳两件", "步-引号字面量"} {
		if _, hit := byStep[bad]; hit {
			t.Fatalf("不该收的步收到了边：%s", bad)
		}
	}
	// 负控④：covered 的步一条边都不补。
	if _, hit := byStep["步-已有入边"]; hit {
		t.Fatalf("已有入边的步被补了 closure 边（会与 direct 打架）")
	}
	// 边集总数锁死：多一条 = 又放宽了口径。
	if len(edges) != 4 {
		t.Fatalf("边数 = %d，期望 4（唯一命中 / 转发壳 / 尾分号 / 前缀赋值）：%+v", len(edges), edges)
	}
	if len(amb) != 2 {
		t.Fatalf("ambiguous 行数 = %d，期望 2（多命中 + 同名多件）：%v", len(amb), amb)
	}
}

// TestAFMDeriveClosureEdgesNoTable —— inproc 表取不到 ⇒ 0 条边 + 一条「不猜」诊断（✗ 崩、✗ 猜）。
func TestAFMDeriveClosureEdgesNoTable(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "core", "cmd", "zerg"), 0o755); err != nil {
		t.Fatal(err)
	}
	steps := []afmStep{{scope: "gates", name: "步", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check uniq-gate"}}
	edges, amb := afmDeriveClosureEdges(root, steps, map[string]bool{})
	if len(edges) != 0 {
		t.Fatalf("没有 inproc 表还收边：%+v", edges)
	}
	if len(amb) != 1 || !strings.Contains(amb[0], "inproc 表取不到") {
		t.Fatalf("缺表该给一条「不猜」诊断：%v", amb)
	}
}

// ── GAP-20261101-11：`zerg <子命令> <动作>` ⇒ 唯一实现件（`via=closure_cli:1`）──────────
//
// 这组判据守的是 A 类的**唯一性**：路由行 → run 函数 → `func <run>(` 定义件，三步都必须唯一。
// 负控成对：缺路由 / 多件定义 / 条目缺 run（不许继承下一条的 run）/ gate 族（不属于这一档）。

// afmCliFix —— 一份最小 CLI 命令表：atlas map / atlas dead 两条路由 + 两个入口件。
func afmCliFix(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, pathCmdZergDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("cmdtable_atlas.go", `package main

var atlasCmdTable = []cliCmd{
	{path: []string{"atlas", "map"}, run: cmdAtlasMap, usage: "map"},
	{path: []string{"atlas", "dead"}, run: cmdAtlasDead, usage: "dead"},
}
`)
	write("atlas_dead.go", "package main\n\nfunc cmdAtlasDead(args []string) int { return 0 }\n")
	write("atlas_map.go", "package main\n\nfunc cmdAtlasMap(args []string) int { return 0 }\n")
	return root
}

func TestAFMCLIImplOfUnique(t *testing.T) {
	root := afmCliFix(t)
	impl, entry, table, why, ok := afmCLIImplOf(root, "zerg atlas dead --stage level")
	if !ok {
		t.Fatalf("唯一路由该抽到件，却判不了：%s", why)
	}
	if impl != filepath.ToSlash(filepath.Join(pathCmdZergDir, "atlas_dead.go")) {
		t.Fatalf("impl = %q，期望 %s/atlas_dead.go", impl, pathCmdZergDir)
	}
	if entry != "cmdAtlasDead" {
		t.Fatalf("entry = %q，期望 cmdAtlasDead", entry)
	}
	if !strings.Contains(table, "cmdtable_atlas.go") {
		t.Fatalf("via_rule 该点到路由表件，实得 %q", table)
	}
}

func TestAFMCLIImplOfNoGuess(t *testing.T) {
	cases := []struct {
		name string
		mut  func(t *testing.T, root string)
		cmd  string
		want string // 失败理由里该点到的词
	}{
		{
			name: "路由表里没有这两个词",
			cmd:  "zerg atlas nope",
			want: "取不到唯一一条",
		},
		{
			name: "不是 zerg 子命令形（gate 族归 closure:1）",
			cmd:  "zerg gate check check-affected-map",
			want: "没有 `zerg <子命令> <动作>` 形",
		},
		{
			name: "入口在**两件**里都有定义 ⇒ 多命中 ⇒ 不猜",
			mut: func(t *testing.T, root string) {
				t.Helper()
				p := filepath.Join(root, pathCmdZergDir, "atlas_dead_copy.go")
				if err := os.WriteFile(p, []byte("package main\n\nfunc cmdAtlasDead(args []string) int { return 1 }\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			cmd:  "zerg atlas dead",
			want: "不是唯一命中",
		},
		{
			name: "条目缺 run ⇒ 不许继承下一条的 run",
			mut: func(t *testing.T, root string) {
				t.Helper()
				p := filepath.Join(root, pathCmdZergDir, "cmdtable_atlas.go")
				body := `package main

var atlasCmdTable = []cliCmd{
	{path: []string{"atlas", "dead"}, usage: "缺 run"},
	{path: []string{"atlas", "map"}, run: cmdAtlasMap, usage: "map"},
}
`
				if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			cmd:  "zerg atlas dead",
			want: "取不到唯一一条",
		},
		{
			name: "词序在引号字面量里 ⇒ 不是执行位",
			cmd:  "echo 'zerg atlas dead'",
			want: "没有 `zerg <子命令> <动作>` 形",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := afmCliFix(t)
			if c.mut != nil {
				c.mut(t, root)
			}
			if _, _, _, why, ok := afmCLIImplOf(root, c.cmd); ok {
				t.Fatalf("该判不了，却抽到了件（cmd=%q）", c.cmd)
			} else if !strings.Contains(why, c.want) {
				t.Fatalf("失败理由 = %q，期望点到 %q", why, c.want)
			}
		})
	}
}

// TestAFMStepDeclsMatchRealStepTable —— 15 条声明对**真仓**步表逐字成立。
// 这是「改名/删步 ⇒ 声明过期」的第一道牙：emit 里查无的声明只进 skipped_missing（夹具步表太短，
// 硬失败会连 `--self-test` 一起打红），真正的漂移在这里 + 棘轮 U5 上红。
func TestAFMStepDeclsMatchRealStepTable(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	txt, err := afmReadText(root, afmSrcStepTbl)
	if err != nil {
		t.Fatalf("真仓步表读不到（%s）：%v", afmSrcStepTbl, err)
	}
	steps, ok := afmParseStepTable(txt)
	if !ok || len(steps) == 0 {
		t.Fatalf("真仓步表解析取不到（%s）", afmSrcStepTbl)
	}
	byName := map[string]afmStep{}
	for _, st := range steps {
		byName[st.name] = st
	}
	if len(afmStepDecls) != 17 {
		t.Fatalf("声明 %d 条，GAP-20261101-11 是 15 条 + 2026-12-16 新增 2 条四模块 build/vet 内联声明 = 17 条", len(afmStepDecls))
	}
	for _, d := range afmStepDecls {
		if _, hit := byName[d.step]; !hit {
			t.Errorf("声明步在真仓步表查无（已改名/已删）：%q", d.step)
		}
	}
	if t.Failed() {
		return
	}
	res, missing, failed := afmResolveStepDecls(root, afmStepDecls, steps, nil, map[string]bool{})
	if len(missing) > 0 {
		t.Fatalf("声明步查无：%v", missing)
	}
	if len(failed) > 0 {
		t.Fatalf("声明失准（A 抽不到件 / B 被现读反驳）：%v", failed)
	}
	aN, bN := 0, 0
	for _, d := range res {
		if d.kind == 'A' {
			aN++
			if d.edge.impl != filepath.ToSlash(filepath.Join(pathCmdZergDir, "atlas_dead.go")) {
				t.Errorf("A 类抽到的件 = %q，期望 %s/atlas_dead.go", d.edge.impl, pathCmdZergDir)
			}
			if d.edge.cli != "atlas dead" {
				t.Errorf("A 类绑定的子命令 = %q，期望 `atlas dead`", d.edge.cli)
			}
			continue
		}
		bN++
		if strings.TrimSpace(d.why) == "" {
			t.Errorf("B 类缺理由：%q", d.step)
		}
	}
	if aN != 1 || bN != 16 {
		t.Fatalf("A/B = %d/%d，期望 1/16（门137 有唯一件 · 其余 16 步纯内联：原 14 + 2026-12-16 四模块 build/vet）", aN, bN)
	}
}

// TestAFMResolveStepDeclsRejects —— 两类声明的**反面**都必须判失准（rc=2 的来源）：
// A 抽不到件不猜、B 缺理由不收、B 被现读反驳（脚本/gate id/唯一 CLI 件）不收。
func TestAFMResolveStepDeclsRejects(t *testing.T) {
	root := afmCliFix(t)
	steps := []afmStep{
		{name: "步-cli", cmd: "zerg atlas dead", dir: ".", scope: "", mode: ""},
		{name: "步-脚本", cmd: "bash scripts/gates/x.sh", dir: ".", scope: "", mode: ""},
		{name: "步-gate", cmd: "zerg gate check some-gate", dir: ".", scope: "", mode: ""},
		{name: "步-无件", cmd: "for f in a b; do bash -n \"$f\"; done", dir: ".", scope: "", mode: ""},
	}
	decls := []afmStepDecl{
		{step: "步-脚本", kind: 'B', why: "说是内联"},
		{step: "步-gate", kind: 'B', why: "说是内联"},
		{step: "步-cli", kind: 'B', why: "说是内联"},
		{step: "步-无件", kind: 'B', why: ""},
		{step: "步-不存在", kind: 'A', cli: "atlas dead"},
		{step: "步-无件", kind: 'Q'},
	}
	res, missing, failed := afmResolveStepDecls(root, decls, steps, nil, map[string]bool{})
	if len(res) != 0 {
		t.Fatalf("该全部判失准，却收了 %d 条", len(res))
	}
	if len(missing) != 1 || missing[0] != "步-不存在" {
		t.Fatalf("missing = %v，期望 [步-不存在]", missing)
	}
	joined := strings.Join(failed, " ／ ")
	for _, want := range []string{"命令执行位点到脚本", "有 gate id", "能解析出唯一实现件", "缺理由", "kind 不是 A/B"} {
		if !strings.Contains(joined, want) {
			t.Errorf("失准诊断缺 %q：%s", want, joined)
		}
	}
}
