package main

import "testing"

// TestChatSuggestClauseParseNoClause —— 老格式：三格全空、现象原样（老格式零变化的前提）。
func TestChatSuggestClauseParseNoClause(t *testing.T) {
	sym, anc, imp, rep := chatSuggestClauseParse("修完再跑")
	if sym != "修完再跑" || anc != "" || imp != "" || rep != "" {
		t.Fatalf("老格式解析错：sym=%q anc=%q imp=%q rep=%q", sym, anc, imp, rep)
	}
}

// TestChatSuggestClauseParseFull —— 尾段三格全解析（全角与半角分隔符都认）。
func TestChatSuggestClauseParseFull(t *testing.T) {
	line := "池件读不到〔锚=core/x.go:12｜面=命令面｜复现=zerg gap idea ls〕"
	sym, anc, imp, rep := chatSuggestClauseParse(line)
	if sym != "池件读不到" {
		t.Fatalf("现象应为「池件读不到」，实际 %q", sym)
	}
	if anc != "core/x.go:12" || imp != "命令面" || rep != "zerg gap idea ls" {
		t.Fatalf("三格解析错：anc=%q imp=%q rep=%q", anc, imp, rep)
	}
	// 半角分隔符同样认
	_, anc2, imp2, _ := chatSuggestClauseParse("x〔锚=a.go:1|面=门禁面|复现=make build〕")
	if anc2 != "a.go:1" || imp2 != "门禁面" {
		t.Fatalf("半角分隔解析错：anc=%q imp=%q", anc2, imp2)
	}
}

// TestChatSuggestClauseParseBadImpact —— 面不在六值闭集 ⇒ 该格留空，其余格仍解析。
func TestChatSuggestClauseParseBadImpact(t *testing.T) {
	_, anc, imp, rep := chatSuggestClauseParse("x〔锚=a.go:1｜面=乱写｜复现=ls〕")
	if imp != "" {
		t.Fatalf("非法面值应留空，实际 %q", imp)
	}
	if anc != "a.go:1" || rep != "ls" {
		t.Fatalf("其余格不该受影响：anc=%q rep=%q", anc, rep)
	}
}

// TestChatSuggestClauseParseUnclosed —— 缺 `〕` ⇒ 视为无尾段，整行按一句话收（不丢行）。
func TestChatSuggestClauseParseUnclosed(t *testing.T) {
	sym, anc, imp, rep := chatSuggestClauseParse("现象〔锚=a.go:1")
	if sym != "现象〔锚=a.go:1" || anc != "" || imp != "" || rep != "" {
		t.Fatalf("未闭合应视为无尾段：sym=%q anc=%q imp=%q rep=%q", sym, anc, imp, rep)
	}
}
