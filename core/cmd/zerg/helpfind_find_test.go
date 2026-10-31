package main

import (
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
