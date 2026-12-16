// help_terms_test.go —— 「术语一句话」的成对判据（CAND-20261106-12 · task-1793974024175581000）。
//
// 为什么有这件：帮助里天天出现「必需集合未核」「8 不给结论」这类判据词，却从没有一处给过一句人话
// （用户原话：「看不懂判据到底怎么算」）。本件钉三格，全部**现跑**取（不写死整段帮助文本）：
//
//	① 四个术语都在术语面里（术语面 = `zerg help exit-codes` 的「术语一句话」一节，✗ 另建第二张表）；
//	② 每个术语**自己那一行**上就有解释（只有词、解释在别处 ⇒ 等于没解释）；
//	③ 首屏有入口：裸 `zerg help` 里能看见「看不懂术语…→ `zerg help exit-codes`」。
//
// 负控：抹掉某个术语 / 把术语那行截成只剩词 ⇒ 判据本体必须判红（证明它不是恒绿空转）。
package main

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// htTerm —— 一个必须被解释的术语：行首词 + 该行解释的**最短**人话长度（rune）。
// 三态是块状（一行标题 + 三条子行），单独按 htTriStates 判。
var htTerm = []struct {
	name string
	min  int
}{
	{"必需集合未核", 40},
	{"8 不给结论", 30},
	{"2 与 8 的区别", 40},
}

// htTriStates —— 「三态」标题行 + 三条子行各自的词（每条都要有自己的解释）。
var htTriStates = []string{"阻断", "只报告", "不给结论"}

// htTermFaceLine 找「以该词起头」的那一行（缩进最多四格）；找不到 ⇒ ""。
func htTermFaceLine(face, term string) string {
	for _, ln := range strings.Split(face, "\n") {
		t := strings.TrimLeft(ln, " ")
		if strings.HasPrefix(t, term) && len(ln)-len(t) <= 4 {
			return ln
		}
	}
	return ""
}

// htJudge 判一份「术语面」是否合格；bad 返回每一处不合格（空 ⇒ 合格）。
// 它同时被负控用（喂被改坏的文本 ⇒ 必须非空）。
func htJudge(face string) []string {
	var bad []string
	if !strings.Contains(face, "术语一句话") {
		bad = append(bad, "缺「术语一句话」一节")
	}
	for _, tc := range htTerm {
		ln := htTermFaceLine(face, tc.name)
		if ln == "" {
			bad = append(bad, tc.name+"：整行缺失")
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimLeft(ln, " "), tc.name))
		if utf8.RuneCountInString(rest) < tc.min {
			bad = append(bad, tc.name+"：只有词、没有解释句")
			continue
		}
		if !strings.Contains(rest, "⇒") && !strings.Contains(rest, "=") {
			bad = append(bad, tc.name+"：解释句里没有「⇒」/「=」，说不清怎么算")
		}
	}
	if htTermFaceLine(face, "三态") == "" {
		bad = append(bad, "三态：标题行缺失")
	}
	for _, st := range htTriStates {
		ln := htTermFaceLine(face, st)
		if ln == "" {
			bad = append(bad, "三态·"+st+"：缺这一条")
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimLeft(ln, " "), st))
		if utf8.RuneCountInString(rest) < 10 {
			bad = append(bad, "三态·"+st+"：只有词、没有解释句")
		}
	}
	return bad
}

// TestHelpTermsExplained ①+②：术语面里四个术语都在，且每条自己那一行就有解释。
func TestHelpTermsExplained(t *testing.T) {
	face := helpExitCodes()
	if bad := htJudge(face); len(bad) > 0 {
		t.Fatalf("`help exit-codes` 的术语面不合格，%d 处：\n  - %s", len(bad), strings.Join(bad, "\n  - "))
	}
}

// TestHelpTermsEntryOnFirstScreen ③：裸 `zerg help` 首屏露入口（✗ 只写文档不入口）。
func TestHelpTermsEntryOnFirstScreen(t *testing.T) {
	first := helpText(false)
	if !strings.Contains(first, "看不懂术语") ||
		!strings.Contains(first, "`zerg help exit-codes`") {
		t.Fatalf("裸 `zerg help` 首屏没有术语入口行（应含「看不懂术语…→ `zerg help exit-codes`」）")
	}
	// 入口指向的那一面必须真能解释（指路不能指向空气）。
	if bad := htJudge(helpExitCodes()); len(bad) > 0 {
		t.Fatalf("首屏指到 `help exit-codes`，但那一面不合格：%v", bad)
	}
}

// TestHelpTermsNegativeControl 负控：改坏术语面 ⇒ 判据必须判红（三格：删词 / 截句 / 删三态子条）。
func TestHelpTermsNegativeControl(t *testing.T) {
	face := helpExitCodes()
	cases := []struct {
		name string
		mut  func(string) string
	}{
		{"删掉「必需集合未核」整行", func(s string) string {
			return strings.Replace(s, htTermFaceLine(s, "必需集合未核")+"\n", "", 1)
		}},
		{"把「8 不给结论」截成只剩词", func(s string) string {
			ln := htTermFaceLine(s, "8 不给结论")
			return strings.Replace(s, ln, "  8 不给结论\n", 1)
		}},
		{"删掉三态里的「只报告」", func(s string) string {
			return strings.Replace(s, htTermFaceLine(s, "只报告")+"\n", "", 1)
		}},
	}
	for _, c := range cases {
		mut := c.mut(face)
		if mut == face {
			t.Fatalf("负控「%s」没改到面上（改法失效）", c.name)
		}
		if bad := htJudge(mut); len(bad) == 0 {
			t.Fatalf("负控「%s」：改坏了却仍判合格 —— 判据是恒绿空转", c.name)
		}
	}
}
