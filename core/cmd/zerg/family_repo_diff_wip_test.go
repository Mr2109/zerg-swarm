// family_repo_diff_wip_test.go —— `repo diff` ＋ `repo wip ls` 的**解析面**与**四面登记面**判据。
//
// 两条命令都是只读视图（零写盘 · 写旗标一律拒 2）⇒ 判据只盯两件事：
//
//	① 解析：git 的机器面（`--name-status -z` / `--numstat -z` / `porcelain=v2 -z`）逐栏取值，
//	   二进制件的增删是 `-`（**判不了** · 不拿 0 顶替）、porcelain 里「没有这一格」的 40 个 0
//	   翻成 `(无)`（不拿空串/0 串冒充 oid）。
//	② 登记：`cmdtable_repo.go`（usage/fields）· `cmdgroups.go`（分组）· `testdata/cli-matrix.json`
//	   （每条 path ≥2 格 must-fail、全非 0）三面都在 ⇒ 门 `check-newcmd-followup` 的面②/面④
//	   不是靠「本趟刚好绿」，是靠这一件在 `go test` 里也判得出来。
//
// ★ 另钉一笔**为什么不叫 `dev wip ls`**：`dev` 被 `TestDevFamilyIsACHangedOnlyRingNoNewReadCommands`
// ＋ `stage_gate.go:devFamilyClosureForGate` 钉成「只增改环 · 读命令一条都不新增」，
// 而 WIP 清单是纯只读视图 ⇒ 挂 `repo` 族（与 `repo status` 同族）。两侧判据一条不放宽 ——
// 本件的 `TestDevWipViewLivesInRepoFamily` 就是这条决定的**可复算判据**。
package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestRepoDiffParseNameStatus(t *testing.T) {
	// 真形状：`<状态>\x00<件>\x00`（`-z` 的段之间是 NUL，不是换行）。
	out := "M\x00core/a.go\x00A\x00docs/b.md\x00D\x00old/c.go\x00"
	got := repoDiffParseNameStatus(out)
	want := map[string]string{"core/a.go": "M", "docs/b.md": "A", "old/c.go": "D"}
	if len(got) != len(want) {
		t.Fatalf("件数 %d，want %d（%v）", len(got), len(want), got)
	}
	for p, st := range want {
		if got[p] != st {
			t.Fatalf("%s 状态 = %q，want %q", p, got[p], st)
		}
	}
	// 空段 / 半段不许造出幽灵件。
	if m := repoDiffParseNameStatus("\x00\x00M\x00"); len(m) != 0 {
		t.Fatalf("半段被解出了件：%v", m)
	}
}

func TestRepoDiffParseNumstat(t *testing.T) {
	out := "12\t3\tcore/a.go\x00-\t-\timg/logo.png\x000\t0\tempty.txt\x00"
	got := repoDiffParseNumstat(out)
	if v := got["core/a.go"]; v[0] != "12" || v[1] != "3" {
		t.Fatalf("a.go = %v，want [12 3]", v)
	}
	// 二进制件：增删两格是 `-`（判不了 ⇒ 照实留 `-`，不折成 0）。
	if v := got["img/logo.png"]; v[0] != "-" || v[1] != "-" {
		t.Fatalf("二进制件 = %v，want [- -]", v)
	}
	if v, ok := got["empty.txt"]; !ok || v[0] != "0" {
		t.Fatalf("零增删件 = %v（ok=%v），want [0 0]", v, ok)
	}
}

func TestRepoDiffTotalsSeparatesBinary(t *testing.T) {
	rows := []repoDiffFile{
		{path: "a", added: "10", removed: "2"},
		{path: "b", added: "5", removed: "0"},
		{path: "bin.png", added: "-", removed: "-"},
	}
	add, del, bins := repoDiffTotals(rows)
	if add != 15 || del != 2 || bins != 1 {
		t.Fatalf("三数 = %d/%d/%d，want 15/2/1（二进制件必须单列，不许当 0 混进合计）", add, del, bins)
	}
}

func TestRepoDiffGitArgsSameScope(t *testing.T) {
	// 三面（件数 / 摘要 / 原文）同前缀 + `--no-renames` ⇒ 两跑逐字同、彼此件数对得上。
	has := func(args []string, w string) bool {
		for _, a := range args {
			if a == w {
				return true
			}
		}
		return false
	}
	def := repoDiffGitArgs(false, nil)
	if len(def) == 0 || def[0] != "diff" || !has(def, "--no-renames") {
		t.Fatalf("默认档 = %v，want 以 `diff` 起头且带 `--no-renames`（改名算删+增）", def)
	}
	staged := repoDiffGitArgs(true, []string{"a.go"})
	if len(staged) == 0 || staged[0] != "diff" || !has(staged, "--cached") || !has(staged, "--no-renames") {
		t.Fatalf("--staged = %v，want `diff` + `--cached` + `--no-renames`", staged)
	}
	// 两档**只许差 `--cached` 一处**：其余旗标逐字同 ⇒ 三面（件数/摘要/原文）同口径。
	strip := func(args []string) []string {
		out := make([]string, 0, len(args))
		for _, a := range args {
			if a != "--cached" {
				out = append(out, a)
			}
		}
		return out
	}
	if strings.Join(strip(def), " ") != strings.Join(strip(staged[:len(staged)-2]), " ") {
		t.Fatalf("两档口径分家：%v ≠ %v", strip(def), strip(staged[:len(staged)-2]))
	}
	if got := staged[len(staged)-2:]; got[0] != "--" || got[1] != "a.go" {
		t.Fatalf("--file 没落到 pathspec：%v", staged)
	}
}

func TestDevWipLsParsePorcelainV2(t *testing.T) {
	h1, h2 := strings.Repeat("1", 40), strings.Repeat("2", 40)
	out := strings.Join([]string{
		"1 .M N... 100644 100644 100644 " + h1 + " " + h2 + " core/a.go",
		"2 R. N... 100644 100644 100644 " + h1 + " " + h2 + " R100 new/name.go",
		"old/name.go", // 改名件的原路径：紧跟一段，必须被吃掉（否则下一件错位）
		"u UU N... 100644 100644 100644 100644 " + h1 + " " + h2 + " " + h1 + " conflict.txt",
		"? untracked.txt",
		"! ignored.txt", // 忽略件不进 WIP 清单
		"",
	}, "\x00")
	ents := repoWipParse(out)
	if len(ents) != 4 {
		t.Fatalf("件数 %d，want 4（1 + 改名 + 冲突 + 未跟踪；忽略件不算）：%+v", len(ents), ents)
	}
	if e := ents[0]; e.path != "core/a.go" || e.xy != ".M" || e.head != h1 {
		t.Fatalf("普通改件 = %+v", e)
	}
	if e := ents[1]; e.path != "new/name.go" || e.xy != "R." || e.head != h1 {
		t.Fatalf("改名件 = %+v（原路径应被吃掉、不出列）", e)
	}
	if e := ents[2]; e.path != "conflict.txt" || e.xy != "UU" || e.head != h1 {
		t.Fatalf("冲突件 = %+v", e)
	}
	if e := ents[3]; e.path != "untracked.txt" || e.xy != "??" || e.head != repoWipAbsent {
		t.Fatalf("未跟踪件 = %+v（HEAD oid 应为 `(无)`）", e)
	}
}

func TestDevWipLsOIDOrAbsent(t *testing.T) {
	if got := repoWipOIDOrAbsent(strings.Repeat("0", 40)); got != repoWipAbsent {
		t.Fatalf("40 个 0 ⇒ %q，want %q（不拿 0 串冒充 oid）", got, repoWipAbsent)
	}
	if got := repoWipOIDOrAbsent(""); got != repoWipAbsent {
		t.Fatalf("空格 ⇒ %q，want %q", got, repoWipAbsent)
	}
	real := "3f786850e387550fdab836ed7e6dc881de23001b"
	if got := repoWipOIDOrAbsent(real); got != real {
		t.Fatalf("真 oid 被改写了：%q", got)
	}
}

// TestRepoDiffRegistration —— 面②（cli-matrix）与 cmdtable/分组三面的登记判据。
func TestRepoDiffRegistration(t *testing.T) {
	checkRepoViewRegistration(t, "repo diff", repoDiffFields)
}

// TestDevWipLsRegistration —— 同上（WIP 清单面）。
func TestDevWipLsRegistration(t *testing.T) {
	checkRepoViewRegistration(t, "repo wip ls", repoWipFields)
}

// TestDevWipViewLivesInRepoFamily —— 「为什么不是 `dev wip ls`」的可复算判据：
// `dev` 族闭集一条读命令都不许新增（`TestDevFamilyIsACHangedOnlyRingNoNewReadCommands` 的同一条
// 纪律），WIP 清单因此挂 `repo` 族的只读组；两侧都不放宽。
func TestDevWipViewLivesInRepoFamily(t *testing.T) {
	for _, p := range CommandPathsForTest() {
		if strings.HasPrefix(p, "dev wip") {
			t.Fatalf("命令树里出现了 `%s`：dev 族被钉成只增改环、不许新增读命令（devFamilyClosure）", p)
		}
	}
	// dev 族的闭集本身由 `dev_proposal_test.go`（外部包）判 —— 本件不重复抄第二份闭集
	// （抄一份 = 两份会漂）：这里只判「树里不许出现 dev wip*」，外加 WIP 视图必须挂在 repo 只读组。
	info, ok := CommandInfoOfForTest("repo wip ls")
	if !ok {
		t.Fatal("`repo wip ls` 不在命令树里")
	}
	if strings.Contains(info.Usage, "--yes") || info.DangerLevel != "" {
		t.Fatalf("`repo wip ls` 必须是只读面：usage=%q danger=%q", info.Usage, info.DangerLevel)
	}
	g, ok := cmdGroupOf("repo wip ls")
	if !ok || g.Family != "repo" || g.Tier != "ro" {
		t.Fatalf("分组 = %+v（ok=%v），want repo / ro", g, ok)
	}
}

// checkRepoViewRegistration —— 一条只读 repo 视图的三面登记（命令树 · cmdtable · 分组 · 矩阵）。
func checkRepoViewRegistration(t *testing.T, path string, wantFields []string) {
	t.Helper()

	found := false
	for _, p := range CommandPathsForTest() {
		if p == path {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("`%s` 不在命令树里", path)
	}

	info, ok := CommandInfoOfForTest(path)
	if !ok {
		t.Fatalf("`%s` 取不到形状（CommandInfoOfForTest）", path)
	}
	if strings.Join(info.Fields, ",") != strings.Join(wantFields, ",") {
		t.Fatalf("`%s` 字段表 = %v，want %v（cmdtable 与实现件不同源）", path, info.Fields, wantFields)
	}
	if info.DangerLevel != "" {
		t.Fatalf("`%s` 是只读命令，不许有危险档（拿到 %q）", path, info.DangerLevel)
	}

	g, ok := cmdGroupOf(path)
	if !ok {
		t.Fatalf("`%s` 不在任何命令组里（cmdgroups.go 漏登记）", path)
	}
	if g.Family != "repo" || g.Tier != "ro" {
		t.Fatalf("`%s` 分组 = %s/%s，want repo/ro", path, g.Family, g.Tier)
	}
	inGroup := false
	for _, m := range g.Member {
		if m == path {
			inGroup = true
		}
	}
	if !inGroup {
		t.Fatalf("`%s` 不在组 %s 的成员里", path, g.ID)
	}

	// 面②：cli-matrix 里该 path 的格必须 ≥2 且**全非 0**（`cases[]` 是 must-fail 矩阵）。
	raw, err := os.ReadFile("testdata/cli-matrix.json")
	if err != nil {
		t.Fatalf("读 cli-matrix.json：%v", err)
	}
	var mx struct {
		Cases []struct {
			ID      string `json:"id"`
			Command string `json:"command"`
			WantRC  int    `json:"want_rc"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &mx); err != nil {
		t.Fatalf("解 cli-matrix.json：%v", err)
	}
	n := 0
	for _, c := range mx.Cases {
		if c.Command != path {
			continue
		}
		n++
		if c.WantRC == 0 {
			t.Fatalf("矩阵格 `%s` 的 want_rc = 0：`cases[]` 是 must-fail 矩阵，rc=0 的格会稀释判据", c.ID)
		}
	}
	if n < 2 {
		t.Fatalf("矩阵里 `%s` 只有 %d 格（want ≥2 格 must-fail）", path, n)
	}
}
