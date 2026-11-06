package main

import (
	"bytes"
	"regexp"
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

// ── T64 相关度排序三格（验收格：蛋实测 chat_20261106_200101_a9a5ee 的三条缺陷）──────

// 格① 改前首条是 `dev release`（D3 · 本版未开放）—— 现在「未开放」一律沉底：
// 首条必须是能跑的，且**任何开放命令都不许排在未开放命令之后**（只降权、不删）。
func TestHFFindRankedOpenBeforeClosed(t *testing.T) {
	hits := hfFindRanked(catalog(), "发布", 30)
	if len(hits) == 0 {
		t.Fatal("`发布` 零命中（命令树空了？）")
	}
	if hits[0].closed {
		t.Fatalf("首条仍是未开放命令：%s", hits[0].path)
	}
	seenClosed := false
	for _, h := range hits {
		if h.closed {
			seenClosed = true
			continue
		}
		if seenClosed {
			t.Fatalf("开放命令 `%s` 排在未开放命令之后（未开放必须沉底）", h.path)
		}
	}
	// ✗ 不删：`dev release` 仍要搜得到（它确实有「发布」词面）。
	found := false
	for _, h := range hits {
		if h.path == "dev release" {
			found = true
		}
	}
	if !found {
		t.Fatalf("未开放命令被删掉了（应只降权）：%v", hfFindHitPaths(hits))
	}
}

// 格② 改前首条是 `gap project` —— 现在族入口 `gap add` 必须置前（`缺口` ⇒ gap 族别名）。
func TestHFFindRankedEntryFirst(t *testing.T) {
	hits := hfFindRanked(catalog(), "缺口", 30)
	if len(hits) == 0 {
		t.Fatal("`缺口` 零命中")
	}
	if hits[0].path != "gap add" {
		t.Fatalf("`缺口` 首条 = %q（要 gap add）· 前 3：%v", hits[0].path, hfFindHitPaths(hits[:min(3, len(hits))]))
	}
}

// 格③ 稳定排序：同一输入跑两次结果逐条一致；全等（同档同分同入口）时**保持原序**。
func TestHFFindRankedStable(t *testing.T) {
	first := hfFindHitPaths(hfFindRanked(catalog(), "缺口", 30))
	second := hfFindHitPaths(hfFindRanked(catalog(), "缺口", 30))
	if strings.Join(first, "|") != strings.Join(second, "|") {
		t.Fatalf("两次结果不一致：\n  1) %v\n  2) %v", first, second)
	}
	// 三条夹具完全同档同分（同一句描述 · 同一长度路径）⇒ 必须按输入原序，不许被字典序改写。
	fix := []*command{
		{path: []string{"zz", "beta"}, summary: "同一条描述里的同词"},
		{path: []string{"zz", "alfa"}, summary: "同一条描述里的同词"},
		{path: []string{"zz", "gama"}, summary: "同一条描述里的同词"},
	}
	got := hfFindHitPaths(hfFindRanked(fix, "同词", 30))
	want := []string{"zz beta", "zz alfa", "zz gama"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("同分未保持原序：got %v want %v", got, want)
	}
}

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

// ── T67 行尾两字段（机读性）：每行 `… [风险=D2|D3|—] [状态=开放|未开放]` ───────────────
//
// 病（改前实读）：`help --find 删除` 4 条命中里只有 1 条带标（`task rm`，因为它的**自述**里
// 写了「危险 D3」）—— `cocoon close`（`--purge` 真删树）与 `work tmp clean`（真删）**零标**。
// 即标记只来自 summary 文本，而危险档真源是命令树的 `command.danger`；自述没写的就漏。
// 治法：两字段一律从真源现算（`hfFindFields`），每行必在场。

// hfFindFieldsRE 行尾两字段的**机器切分**形态（锚在行尾 ⇒ 切不出别的解读）。
var hfFindFieldsRE = regexp.MustCompile(`\[风险=(D2|D3|—)\] \[状态=(开放|未开放)\]$`)

// hfFindSplitFields 从一行取 (风险, 状态)；不在行尾 ⇒ ok=false。
func hfFindSplitFields(line string) (risk, state string, ok bool) {
	m := hfFindFieldsRE.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// 格① 零标命令必须带风险字段：改前 `cocoon close` 那一行零标（自述只提「`--purge` 额外删树」）。
// 现在**每一行**都带字段，且 `cocoon close` 必须在命中集里、字段可切分。
func TestHFFindFieldsEveryLineCarries(t *testing.T) {
	rc, out, errs := hfFindRun(&invocation{kv: map[string][]string{"--find": {"删除"}}})
	if rc != exitOK {
		t.Fatalf("`--find 删除` rc=%d（want 0）· stderr=%q", rc, errs)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatal("`--find 删除` 零输出")
	}
	sawCocoonClose := false
	for _, line := range lines {
		risk, state, ok := hfFindSplitFields(line)
		if !ok {
			t.Fatalf("行尾缺 `[风险=…] [状态=…]`：%q", line)
		}
		if risk != "—" && risk != dangerD2 && risk != dangerD3 {
			t.Fatalf("风险档不在闭集：%q（%q）", risk, line)
		}
		if state != "开放" && state != "未开放" {
			t.Fatalf("状态不在闭集：%q（%q）", state, line)
		}
		if strings.HasPrefix(line, progName+" cocoon close ") {
			sawCocoonClose = true
		}
	}
	if !sawCocoonClose {
		t.Fatalf("命中集里没有 `cocoon close`（改前它是零标那一条）：%v", lines)
	}
}

// 格② 状态字段只认真源：`dev release` / `task rm`（树里 `opened=false`）必须是「未开放」，
// `publish run`（无危险档、无拒执）必须是「开放」。✗ 不看自述怎么写。
func TestHFFindFieldsClosedStatusFromTree(t *testing.T) {
	rc, out, errs := hfFindRun(&invocation{kv: map[string][]string{"--find": {"发布"}, "--limit": {"40"}}})
	if rc != exitOK {
		t.Fatalf("`--find 发布` rc=%d（want 0）· stderr=%q", rc, errs)
	}
	got := map[string][2]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		risk, state, ok := hfFindSplitFields(line)
		if !ok {
			t.Fatalf("行尾缺两字段：%q", line)
		}
		rest := strings.TrimPrefix(line, progName+" ")
		if i := strings.Index(rest, " —— "); i >= 0 {
			rest = rest[:i]
		}
		got[rest] = [2]string{risk, state}
	}
	for _, want := range []struct{ path, risk, state string }{
		{"dev release", dangerD3, "未开放"},
		{"publish pending", "—", "开放"},
	} {
		g, ok := got[want.path]
		if !ok {
			t.Fatalf("命中集里没有 %q：%v", want.path, got)
		}
		if g[0] != want.risk || g[1] != want.state {
			t.Fatalf("%q 字段 = [风险=%s] [状态=%s]（want [风险=%s] [状态=%s]）",
				want.path, g[0], g[1], want.risk, want.state)
		}
	}
	// 未开放 ⇒ 一律沉底（与排序口径同源）：最后一条的「未开放」不许出现在「开放」之前。
	seenClosed := false
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		_, state, _ := hfFindSplitFields(line)
		if state == "未开放" {
			seenClosed = true
			continue
		}
		if seenClosed {
			t.Fatalf("开放行排在未开放行之后：%q", line)
		}
	}
}

// 格③ 其余面零漂移：不带 `--find` 时那两字段**一次都不许出现**（裸 `help` / `help --all` /
// `help dangerous` 三面逐面扫）—— 字段只属于 `--find` 面。
func TestHFFindFieldsOtherFacesUntouched(t *testing.T) {
	var o, e bytes.Buffer
	if rc := cmdHelp(&invocation{}, &o, &e); rc != exitOK {
		t.Fatalf("裸 help rc=%d（want 0）· stderr=%q", rc, e.String())
	}
	var ao, ae bytes.Buffer
	if rc := cmdHelp(&invocation{all: true}, &ao, &ae); rc != exitOK {
		t.Fatalf("help --all rc=%d（want 0）· stderr=%q", rc, ae.String())
	}
	for name, face := range map[string]string{
		"裸 help":         o.String(),
		"help --all":     ao.String(),
		"help dangerous": helpDangerous(),
	} {
		if strings.TrimSpace(face) == "" {
			t.Fatalf("%s 零输出（判不了）", name)
		}
		if i := strings.Index(face, "[风险="); i >= 0 {
			t.Fatalf("%s 面上出现了 `[风险=`（该字段只属 `--find`）：…%s…", name, face[i:min(i+80, len(face))])
		}
		if i := strings.Index(face, "[状态="); i >= 0 {
			t.Fatalf("%s 面上出现了 `[状态=`（该字段只属 `--find`）：…%s…", name, face[i:min(i+80, len(face))])
		}
	}
}

// ★ T78 格②：多词检索**包成一串**就能照抄（`zerg help --find 'chat show'` ⇒ rc=0 且命中 ≥1）；
// 错用（`--find chat show` ⇒ `show` 落成位置参数）仍 rc=2，但指路必须给出「把词用引号包成一串」
// 那一行**可照抄**的命令（改前实测只回「不收位置参数」，蛋不知道该换成什么写法）。
func TestHFFindQuotedMultiWordArg(t *testing.T) {
	rc, out, errs := hfFindRun(&invocation{kv: map[string][]string{"--find": {"chat show"}}})
	if rc != exitOK {
		t.Fatalf("`--find 'chat show'` rc=%d（want %d）· stderr=%q", rc, exitOK, errs)
	}
	n := 0
	for _, ln := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.HasPrefix(ln, progName+" ") {
			n++
		}
	}
	if n < 1 {
		t.Fatalf("`--find 'chat show'` 零命中（want ≥1）：%q", out)
	}
	if !strings.Contains(out, progName+" chat show ") {
		t.Fatalf("`--find 'chat show'` 首屏里没有 chat show 本行：%q", out)
	}

	// 错用：`--find chat show` ⇒ 解析面把 `show` 留成位置参数 ⇒ rc=2 ＋ 指路带照抄命令。
	rcB, outB, errB := hfFindRun(&invocation{kv: map[string][]string{"--find": {"chat"}}, args: []string{"show"}})
	if rcB != exitUsage {
		t.Fatalf("多位置参数 rc=%d（want %d）", rcB, exitUsage)
	}
	if outB != "" {
		t.Fatalf("用法错 stdout 必须零字节：%q", outB)
	}
	want := "把词用引号包成一串：" + progName + " help --find 'chat show'"
	if !strings.Contains(errB, want) {
		t.Fatalf("错用指路缺可照抄命令（want 含 %q）：%q", want, errB)
	}
}
