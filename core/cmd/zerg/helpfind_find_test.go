package main

import (
	"bytes"
	"strings"
	"testing"
)

// hfTestCmds 一组最小命令表（字段照真 command 结构，只填检索要用的三格）。
func hfTestCmds() []*command {
	return []*command{
		{path: []string{"chat", "ls"}, summary: "列会话（只读）", usage: "zerg chat ls [--archived]"},
		{path: []string{"chat", "send"}, summary: "发消息进一个会话", usage: "zerg chat send <提示>"},
		{path: []string{"gap", "set-state"}, summary: "改缺口状态：已解/仍缺/不做", usage: "zerg gap set-state <id> --state 已解"},
		{path: []string{"fs", "read"}, summary: "读一个文件（带行号）", usage: "zerg fs read <件>"},
		{path: []string{"fs", "write"}, summary: "写一个文件（补丁件或内联内容）", usage: "zerg fs write <件> --replace <补丁>"},
		{path: []string{"cocoon", "inspect"}, summary: "看一个茧的内部结构", usage: "zerg cocoon inspect <id>"},
		{path: []string{"model", "start"}, summary: "装载一个模型", usage: "zerg model start <名>"},
	}
}

// 中文查询要能落到正确的族（bigram 切分生效）。
func TestHFFindChinese(t *testing.T) {
	cmds := hfTestCmds()
	cases := []struct{ q, wantFamily, wantInTop string }{
		{"会话列表", "chat", "chat ls"},
		{"销案", "gap", "gap set-state"},
		{"读文件", "fs", "fs read"},
		{"装载模型", "model", "model start"},
	}
	for _, c := range cases {
		fam, _, hits := hfSearch(cmds, c.q, 5)
		if fam != c.wantFamily {
			t.Fatalf("查询 %q：族命中 %q，期望 %q", c.q, fam, c.wantFamily)
		}
		got := ""
		for _, h := range hits {
			if h.doc.path == c.wantInTop {
				got = h.doc.path
				break
			}
		}
		if got == "" {
			t.Fatalf("查询 %q：top-%d 里没有 %q（实际 %v）", c.q, len(hits), c.wantInTop, hfPaths(hits))
		}
	}
}

// 英文路径查询走「精确/前缀」第一路，直接命中。
func TestHFFindExactPath(t *testing.T) {
	fam, _, hits := hfSearch(hfTestCmds(), "cocoon inspect", 5)
	if fam != "cocoon" {
		t.Fatalf("族命中 %q，期望 cocoon", fam)
	}
	if len(hits) == 0 || hits[0].doc.path != "cocoon inspect" {
		t.Fatalf("首条应是 cocoon inspect，实际 %v", hfPaths(hits))
	}
}

// 前缀查询也应命中该族下的命令。
func TestHFFindPrefix(t *testing.T) {
	_, _, hits := hfSearch(hfTestCmds(), "chat", 5)
	if len(hits) == 0 {
		t.Fatal("前缀 chat 应命中 chat 族命令")
	}
	for _, h := range hits {
		if !strings.HasPrefix(h.doc.path, "chat") {
			t.Fatalf("前缀命中里混进了别的族：%s", h.doc.path)
		}
	}
}

// 默认取 5 条；--depth 可加深。
func TestHFFindDepth(t *testing.T) {
	cmds := hfTestCmds()
	if _, _, hits := hfSearch(cmds, "文件", 2); len(hits) > 2 {
		t.Fatalf("depth=2 返回了 %d 条", len(hits))
	}
	if _, _, hits := hfSearch(cmds, "文件", 10); len(hits) < 2 {
		t.Fatalf("depth=10 只返回 %d 条（应把 fs 两个都捞出来）", len(hits))
	}
}

// 空查询不给结果（不印空表头假装有答案）。
func TestHFFindEmptyQuery(t *testing.T) {
	if fam, n, hits := hfSearch(hfTestCmds(), "   ", 5); fam != "" || n != 0 || len(hits) != 0 {
		t.Fatalf("空查询应零结果，实际 fam=%q n=%d hits=%d", fam, n, len(hits))
	}
}

// 完全不相干的查询：不崩、不硬凑（允许零命中）。
func TestHFFindNoMatchNoPanic(t *testing.T) {
	fam, _, hits := hfSearch(hfTestCmds(), "zzzqqq", 5)
	if fam != "" || len(hits) != 0 {
		t.Fatalf("不相关查询不该命中，实际 fam=%q hits=%v", fam, hfPaths(hits))
	}
}

// bigram 切分：中文连续串按两字滑窗，单字保留。
func TestHFTokens(t *testing.T) {
	got := hfTokens("会话列表")
	want := []string{"会话", "话列", "列表"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("bigram 切分不对：%v，期望 %v", got, want)
	}
	if g := hfTokens("--json"); len(g) != 1 || g[0] != "json" {
		t.Fatalf("ASCII 切分不对：%v", g)
	}
	if g := hfTokens("卵"); len(g) != 1 || g[0] != "卵" {
		t.Fatalf("单字应保留：%v", g)
	}
}

func hfPaths(hits []hfHit) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.doc.path)
	}
	return out
}

// ── `zerg help --find`：三路检索（命令名 / 动作名 / 描述）六组判据 ───────────────

// hfFindTestCmds 三路各一条＋两条无关命令：
//
//	send                       全名/单段命令（tier 0）
//	gap send-state             动作名命中（tier 1）
//	chat peek                  描述命中（tier 2）
func hfFindTestCmds() []*command {
	return []*command{
		{path: []string{"send"}, summary: "把一件东西送出去（单段命令）"},
		{path: []string{"gap", "send-state"}, summary: "改缺口状态：已解/仍缺/不做"},
		{path: []string{"chat", "peek"}, summary: "send 过的消息再看一眼"},
		{path: []string{"fs", "read"}, summary: "读一个文件（带行号）"},
		{path: []string{"model", "start"}, summary: "装载一个模型"},
	}
}

// ① 搜命令名命中：整条命令全名 ⇒ tier 0。
func TestHFFindSubstrNameHit(t *testing.T) {
	hits := hfFindSubstr(hfFindTestCmds(), "gap send-state", 30)
	if len(hits) != 1 || hits[0].path != "gap send-state" || hits[0].tier != 0 {
		t.Fatalf("命令全名检索不对：%v", hfFindHitPaths(hits))
	}
}

// ② 搜动作名命中：只落在动作段 ⇒ tier 1（不是全名）。
func TestHFFindSubstrActionHit(t *testing.T) {
	hits := hfFindSubstr(hfFindTestCmds(), "send-state", 30)
	if len(hits) != 1 || hits[0].path != "gap send-state" || hits[0].tier != 1 {
		t.Fatalf("动作名检索不对：%v", hfFindHitPaths(hits))
	}
}

// ③ 搜描述命中：命令名/动作名都不含，只在 summary 里 ⇒ tier 2。
func TestHFFindSubstrSummaryHit(t *testing.T) {
	hits := hfFindSubstr(hfFindTestCmds(), "缺口", 30)
	if len(hits) != 1 || hits[0].path != "gap send-state" || hits[0].tier != 2 {
		t.Fatalf("描述检索不对：%v", hfFindHitPaths(hits))
	}
}

// ④ 排序正确：全名 > 动作 > 描述。
func TestHFFindSubstrTierOrder(t *testing.T) {
	hits := hfFindSubstr(hfFindTestCmds(), "send", 30)
	got := hfFindHitPaths(hits)
	want := []string{"send", "gap send-state", "chat peek"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("强度排序不对：got %v want %v", got, want)
	}
	for i, h := range hits {
		if h.tier != i {
			t.Fatalf("第 %d 条 tier=%d（want %d）：%v", i, h.tier, i, got)
		}
	}
}

// ⑤ 大小写不敏感 ＋ 中文子串（不分词）。
func TestHFFindSubstrCaseAndChinese(t *testing.T) {
	lower := hfFindHitPaths(hfFindSubstr(hfFindTestCmds(), "send", 30))
	upper := hfFindHitPaths(hfFindSubstr(hfFindTestCmds(), "SEND", 30))
	if strings.Join(lower, "|") != strings.Join(upper, "|") {
		t.Fatalf("大小写不敏感失效：lower=%v upper=%v", lower, upper)
	}
	hits := hfFindSubstr(hfFindTestCmds(), "消息", 30)
	if len(hits) != 1 || hits[0].path != "chat peek" {
		t.Fatalf("中文子串检索不对：%v", hfFindHitPaths(hits))
	}
}

// ⑥ 无命中：纯函数零结果（命令面 rc=0 ＋ 一行指路由 TestCmdHelpFindNoHit 钉）。
func TestHFFindSubstrNoMatch(t *testing.T) {
	if hits := hfFindSubstr(hfFindTestCmds(), "zzzzqqqq", 30); len(hits) != 0 {
		t.Fatalf("不相关查询不该命中：%v", hfFindHitPaths(hits))
	}
}

// ⑦ 命令面三态：无命中 rc=0 ＋ stderr 一行「未找到，试试 help --find <更短的词>」。
func TestCmdHelpFindNoHit(t *testing.T) {
	rc, out, errs := hfFindRun(&invocation{kv: map[string][]string{"--find": {"zzzzqqqq"}}})
	if rc != exitOK {
		t.Fatalf("无命中 rc=%d（want 0）", rc)
	}
	if out != "" {
		t.Fatalf("无命中 stdout 必须零字节：%q", out)
	}
	if !strings.Contains(errs, "未找到") || !strings.Contains(errs, "help --find <更短的词>") {
		t.Fatalf("无命中缺指路：%q", errs)
	}
}

// ⑧ 空词/缺参 rc=2（不给结论）。
func TestCmdHelpFindEmptyWord(t *testing.T) {
	for _, inv := range []*invocation{
		{kv: map[string][]string{"--find": {""}}},
		{kv: map[string][]string{"--find": {"   "}}},
	} {
		rc, out, errs := hfFindRun(inv)
		if rc != exitUsage {
			t.Fatalf("空词 rc=%d（want 2）", rc)
		}
		if out != "" {
			t.Fatalf("空词 stdout 必须零字节：%q", out)
		}
		if !strings.Contains(errs, "缺检索词") {
			t.Fatalf("空词缺判词：%q", errs)
		}
	}
}

// ⑨ 有命中：rc=0，每行是可直接跑的完整命令（以 `zerg ` 起）＋ 一句描述。
func TestCmdHelpFindHitLinesRunnable(t *testing.T) {
	rc, out, errs := hfFindRun(&invocation{kv: map[string][]string{"--find": {"help export"}}})
	if rc != exitOK {
		t.Fatalf("有命中 rc=%d（want 0）· stderr=%q", rc, errs)
	}
	if strings.TrimSpace(out) == "" {
		t.Fatal("有命中却零输出")
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.HasPrefix(line, progName+" ") || !strings.Contains(line, " —— ") {
			t.Fatalf("行不是「完整命令 ＋ 描述」：%q", line)
		}
	}
}

// ⑩ --limit 叠加（默认 30 · 这里显式 2）。
func TestCmdHelpFindLimit(t *testing.T) {
	hits := hfFindSubstr(hfFindTestCmds(), "send", 2)
	if len(hits) != 2 {
		t.Fatalf("limit=2 返回 %d 条", len(hits))
	}
	hits = hfFindSubstr(hfFindTestCmds(), "send", 30)
	if len(hits) != 3 {
		t.Fatalf("limit=30 返回 %d 条（want 3）", len(hits))
	}
}

func hfFindHitPaths(hits []hfFindHit) []string {
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.path)
	}
	return out
}

func hfFindRun(inv *invocation) (int, string, string) {
	var o, e bytes.Buffer
	rc := cmdHelpFind(inv, &o, &e)
	return rc, o.String(), e.String()
}
