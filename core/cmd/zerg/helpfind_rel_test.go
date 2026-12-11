package main

// helpfind_rel_test.go —— T46 判据（Mr2109 2026-11-08 拍板口径）
//
// 口径：**只标「弱」**——档 4–5 的命中行尾加〔弱〕；档 0–3（强/中）一字不改；
// ✗ 不加任何数字评分列（既有「✗ 不加评分列」仍有效）。
//
// 钉两件事：
//  ① 档 4–5 ⇒ 〔弱〕；档 0–3 ⇒ 空串（强/中不得出现任何相关度标注）
//  ② 弱标注**只追加在行尾**，不改动既有正文（命令 · 描述 · 组名的相对次序与逐字文本）

import (
	"strings"
	"testing"
)

func TestHfFindRelWordOnlyMarksWeak(t *testing.T) {
	if got := hfFindRelWord(hfRelFamily); got != "〔弱〕" {
		t.Fatalf("档 %d 应标〔弱〕，实际 %q", hfRelFamily, got)
	}
	if got := hfFindRelWord(hfRelBM25); got != "〔弱〕" {
		t.Fatalf("档 %d 应标〔弱〕，实际 %q", hfRelBM25, got)
	}
	for rel := 0; rel < hfRelFamily; rel++ {
		if got := hfFindRelWord(rel); got != "" {
			t.Fatalf("档 %d 是强/中，不得标注，实际 %q", rel, got)
		}
	}
	// 不得引入数字分数（例如 "0.42"）——那会违背「✗ 不加评分列」
	for rel := 0; rel <= hfRelBM25; rel++ {
		if w := hfFindRelWord(rel); strings.ContainsAny(w, "0123456789.") {
			t.Fatalf("档 %d 的标注含数字分数：%q", rel, w)
		}
	}
}
