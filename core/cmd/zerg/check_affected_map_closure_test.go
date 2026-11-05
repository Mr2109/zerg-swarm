// check_affected_map_closure_test.go —— closure:1 机械推导边（无入边步 ⇒ 实现件）的**成对负控**。
//
// 口径（同 check_affected_map_test.go）：✗ 禁恒绿 —— 每格断言判据面（收到的边／没收的边／原因行），
// 且**正控与负控成对**：
//
//	· 正控：id 唯一命中 ⇒ 收到 1 条边，impl 精确到件；
//	· 负控①：入口在**两件**里都有定义 ⇒ 多命中 ⇒ **不收**（判不了不许猜）、並点名两件；
//	· 负控②：id 不在 inproc 表（py 转发壳）⇒ 不收、也不进 ambiguous（那是人工档，不是异常）；
//	· 负控③：id 带尾分号 / 命令不是 `zerg gate check <id>` 起头 ⇒ 不收；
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
	return root
}

func TestAFMGateIDFromCmd(t *testing.T) {
	cases := []struct {
		cmd, want string
		ok        bool
	}{
		{"zerg gate check check-doc-meta --scope formal --missing=fail", "check-doc-meta", true},
		{"   zerg gate check isolate-ro", "isolate-ro", true},
		{"zerg gate check check-doc-freshness", "check-doc-freshness", true},
		// 负控：尾分号 ⇒ id 不是纯 id（`check-zero-side-effect;` 这一类人工档）。
		{"zerg gate check check-zero-side-effect; rc=$?; if [ \"$rc\" = 8 ]; then exit 2; fi", "", false},
		// 负控：环境变量前缀 ⇒ 不机械可判。
		{"ZERG_DEVDOCS_ROOT=\"${ZERG_DEVDOCS_ROOT:-}\" zerg gate check check-doc-cmds", "", false},
		// 负控：shell 片段型（命令中段才出现 gate check）。
		{"[ -d \"${REL_D}\" ] || { echo 缺件; exit 2; }; zerg gate check pack-release --verify", "", false},
		// 负控：根本不是 gate check。
		{"n=0; for f in scripts/*.sh; do bash -n \"$f\"; done", "", false},
		{"zerg gate check ", "", false},
	}
	for _, c := range cases {
		got, ok := afmGateIDFromCmd(c.cmd)
		if ok != c.ok || got != c.want {
			t.Fatalf("afmGateIDFromCmd(%q) = (%q,%v)，期望 (%q,%v)", c.cmd, got, ok, c.want, c.ok)
		}
	}
}

func TestAFMDeriveClosureEdges(t *testing.T) {
	root := afmClosureFix(t)
	steps := []afmStep{
		{scope: "gates", name: "步-唯一命中", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check uniq-gate --scope formal"},
		{scope: "gates", name: "步-多命中", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check dup-gate"},
		{scope: "gates", name: "步-不在表", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check shard-go-test --module core"},
		{scope: "gates", name: "步-尾分号", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check shell-gate; rc=$?"},
		{scope: "gates", name: "步-已有入边", mode: "tri", dir: "${REPO_ROOT}", cmd: "zerg gate check uniq-gate"},
	}
	covered := map[string]bool{"步-已有入边": true}

	edges, amb := afmDeriveClosureEdges(root, steps, covered)

	// 正控：唯一命中 ⇒ 恰好 1 条，且 impl 精确到件（✗ 只要「有边」）。
	if len(edges) != 1 {
		t.Fatalf("收到的边数 = %d，期望 1（只有「步-唯一命中」该收到）：%+v", len(edges), edges)
	}
	e := edges[0]
	if e.step != "步-唯一命中" || e.gateID != "uniq-gate" || e.entry != "uniqGateMain" ||
		e.impl != filepath.Join("core", "cmd", "zerg", "uniq.go") {
		t.Fatalf("边内容不对：%+v", e)
	}
	// via_rule 必须写清推导链（id → 入口 → 本件），✗ 只给个 closure:1 值等于让人猜。
	rule := afmClosureViaRule(e)
	for _, want := range []string{"closure:1", "zerg gate check uniq-gate", "uniqGateMain", "唯一命中"} {
		if !strings.Contains(rule, want) {
			t.Fatalf("via_rule 缺 %q：%s", want, rule)
		}
	}

	// 负控①：多命中 ⇒ 不收 + 逐件点名（不许挑第一个）。
	if len(amb) != 1 {
		t.Fatalf("ambiguous 行数 = %d，期望 1（只该有多命中那一条）：%v", len(amb), amb)
	}
	if !strings.Contains(amb[0], "步-多命中") || !strings.Contains(amb[0], "dup_a.go") || !strings.Contains(amb[0], "dup_b.go") {
		t.Fatalf("多命中诊断没点名两件：%s", amb[0])
	}
	// 负控②③：不在表 / 尾分号 ⇒ 既不收边、也不进 ambiguous（人工档，不是异常）。
	for _, ed := range edges {
		if ed.step == "步-不在表" || ed.step == "步-尾分号" {
			t.Fatalf("不该收的步收到了边：%+v", ed)
		}
	}
	// 负控④：covered 的步一条边都不补。
	for _, ed := range edges {
		if ed.step == "步-已有入边" {
			t.Fatalf("已有入边的步被补了 closure 边（会与 direct 打架）：%+v", ed)
		}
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
