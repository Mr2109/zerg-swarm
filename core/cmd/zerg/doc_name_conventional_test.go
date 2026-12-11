package main

import "testing"

// TestDocNameConventionalCaps 钉住 N1 规则级豁免的边界：
// 文件名词干完整等于惯用名（README/LICENSE 等）⇒ 记 WARN 不判红；
// 全大写但**不在白名单**（ABC / LICENSE2）或普通词（docs）⇒ 不豁免 ⇒ 仍判红。
//
// ★ 2026-12-09 修正：原稿拿 `README-old` 当「带后缀」样本 —— 错。它含小写字母，
//
//	`cdnCapsStem`（全大写 ≥3）**根本不命中**，拿它做边界是空断言。真正的边界是
//	「命中正则但不在白名单」⇒ 必须用全大写样本（ABC / LICENSE2）。
func TestDocNameConventionalCaps(t *testing.T) {
	// 断言 1：惯用名完整同名 ⇒ 豁免
	if !cdnConventionalCaps["README"] {
		t.Errorf("cdnConventionalCaps[\"README\"] = false, want true")
	}
	if !cdnConventionalCaps["LICENSE"] {
		t.Errorf("cdnConventionalCaps[\"LICENSE\"] = false, want true")
	}

	// 断言 2：cdnCapsStem 识别「词干全大写拉丁字母 ≥3」形态
	if !cdnCapsStem.MatchString("README") {
		t.Errorf("cdnCapsStem.MatchString(\"README\") = false, want true")
	}
	if !cdnCapsStem.MatchString("ABC") {
		t.Errorf("cdnCapsStem.MatchString(\"ABC\") = false, want true")
	}
	if cdnCapsStem.MatchString("README-old") {
		t.Errorf("cdnCapsStem.MatchString(\"README-old\") = true, want false（含小写 ⇒ 不属全大写形态）")
	}

	// 断言 3（边界）：命中正则但不在白名单 ⇒ 不豁免 ⇒ 仍判红
	if cdnConventionalCaps["ABC"] {
		t.Errorf("cdnConventionalCaps[\"ABC\"] = true, want false（全大写但非惯用名 ⇒ 不豁免）")
	}
	if cdnConventionalCaps["docs"] {
		t.Errorf("cdnConventionalCaps[\"docs\"] = true, want false（普通词不豁免）")
	}
}
