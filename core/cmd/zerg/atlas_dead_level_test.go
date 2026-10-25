package main

import "testing"

// 夹具：把 A/B/guarded 的分级口径钉住（设计稿 5.3）。
// ★ 其中两例来自实测误杀：整件扫描把兄弟函数误标 guarded（76 条）、
//
//	`bashExpandDangerScan` 这种「一行转调」的防护包装被误判成 A 级。
func TestAtlasClassifyRowLevels(t *testing.T) {
	clean := atlasFileFacts{}
	cand := atlasDeadCandidate{Key: "p|f", Pkg: "p", Name: "plainHelper", File: "x.go", Line: 10}

	cases := []struct {
		name      string
		cand      atlasDeadCandidate
		facts     atlasFileFacts
		cover     string
		guardBody bool
		want      string
		wantKR    string
	}{
		{name: "全清且有覆盖 ZERO ⇒ A", cand: cand, cover: "ZERO", want: "A"},
		{name: "全清且有覆盖 HIT ⇒ A", cand: cand, cover: "HIT", want: "A"},
		{name: "无覆盖证据 ⇒ B（缺 coverage）", cand: cand, cover: "", want: "B"},
		{name: "覆盖 ABSENT ⇒ B", cand: cand, cover: "ABSENT", want: "B"},
		{name: "名字级防护（实测假 A）⇒ guarded",
			cand:  atlasDeadCandidate{Key: "p|g", Name: "bashExpandDangerScan", File: "x.go", Line: 296},
			cover: "ZERO", want: "guarded"},
		{name: "体级防护 ⇒ guarded", cand: cand, cover: "ZERO", guardBody: true, want: "guarded"},
		{name: "K1 反射 ⇒ B", cand: cand, facts: atlasFileFacts{Reflect: true}, cover: "ZERO", want: "B", wantKR: "K1 反射"},
		{name: "K3 build tag ⇒ B", cand: cand, facts: atlasFileFacts{BuildTag: true}, cover: "ZERO", want: "B", wantKR: "K3 build tag"},
		{name: "K4 embed ⇒ B", cand: cand, facts: atlasFileFacts{Embed: true}, cover: "ZERO", want: "B", wantKR: "K4 embed"},
		{name: "K7 init ⇒ B", cand: cand, facts: atlasFileFacts{Init: true}, cover: "ZERO", want: "B", wantKR: "K7 init 副作用"},
		{name: "K8 linkname ⇒ B", cand: cand, facts: atlasFileFacts{Linkname: true}, cover: "ZERO", want: "B", wantKR: "K8 linkname/cgo"},
		{name: "K5 登记面字面量 ⇒ B",
			cand:  atlasDeadCandidate{Key: "p|l", Name: "plainHelper", File: "x.go", Line: 10, Literal: true},
			cover: "ZERO", want: "B", wantKR: "K5 登记面字面量"},
	}
	_ = clean
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := atlasClassifyRow(tc.cand, tc.facts, tc.cover, tc.guardBody)
			if got.Level != tc.want {
				t.Fatalf("级不符：want %s got %s（k=%v missing=%v）", tc.want, got.Level, got.KRules, got.Missing)
			}
			if tc.wantKR != "" {
				found := false
				for _, k := range got.KRules {
					if k == tc.wantKR {
						found = true
					}
				}
				if !found {
					t.Fatalf("K 规则未命中：want %q got %v", tc.wantKR, got.KRules)
				}
			}
			// 判红的边界：只有 A 该进「建议删除」
			if tc.want != "A" && got.Level == "A" {
				t.Fatalf("非 A 用例被误升为 A")
			}
		})
	}
}

// 名字级防护判据单测（实测拦下 bashExpandDangerScan 假 A）
func TestAtlasGuardByName(t *testing.T) {
	guard := []string{"bashExpandDangerScan", "validatePath", "checkLimit", "sanitizeInput", "verifyToken", "denyAll", "allowRule"}
	for _, n := range guard {
		if !atlasGuardByName(n) {
			t.Fatalf("%s 应判为防护性代码", n)
		}
	}
	plain := []string{"atlasLock", "joinViolations", "adeRunForTest", "cecPrintReport"}
	for _, n := range plain {
		if atlasGuardByName(n) {
			t.Fatalf("%s 不应当判为防护性代码（会被过度降级）", n)
		}
	}
}
