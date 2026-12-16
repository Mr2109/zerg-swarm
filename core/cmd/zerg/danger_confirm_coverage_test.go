// danger_confirm_coverage_test.go —— 确认档 ⟷ 危险档 覆盖闸（T68 · 2026-11-06）。
//
// 病（本单普查出来的）：`--yes` / `--confirm` 是危险档三态形状的两枚确认旗标；命令面只要**认**它们，
// 就必须在 `dangerSpec` 里登记（档位 / 目标 / 影响 / 出处 / 副作用面）—— 漏登时 `help --find` 的
// `[风险=]` 印 `—`、`help dangerous` 整条不出现 ⇒ 一条**写面 / 删件**命令在帮助面上被静默说成安全档。
// 本单普查到 10 条这类漏登（`cocoon close --purge` 的**额外删树**就是其中一条）。
//
// 判据（纯静态 · 零网络 · 零写盘 · 现读 `catalog()`）：
//
//	凡 usage 里出现 `--yes` 或 `--confirm` 的动作 ⇒ `danger` 非空，且档 ∈ {D2,D3}、
//	副作用面 ∈ 六值闭集、目标/影响/出处三格非空。不满足 ⇒ FAIL 并逐条点名。
//	★ `--yes-flag`（`gate four-states` 的旗标**名**参数）不是确认档 ⇒ 词界判据把它排除。
//	负控：合成一条 `usage: "... --yes"` 且 `danger=nil` 的命令 ⇒ 必判 1 条（判据不是恒绿）。
package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// dangerConfirmFlagRE —— 确认旗标的**词界**判据：`--yes` / `--confirm` 后必须是 `=`、空白、`]` 或行尾。
// 为什么不写 `strings.Contains(u, "--yes")`：`gate four-states` 的 `--yes-flag <旗标>` 会被误判成
// 确认档（本单首版普查就吃过这一口）⇒ 会去登记一条并不存在的危险动作。
var dangerConfirmFlagRE = regexp.MustCompile(`--(?:yes|confirm)(?:=|\s|\]|$)`)

// dangerScopeAllSet —— 副作用面闭集六值（唯一真源 = `guard.go` 的 `dangerScope*` 常量；含 `不确定`）。
var dangerScopeAllSet = map[string]bool{
	dangerScopeReadOnly: true, dangerScopeRepo: true, dangerScopeOutRepo: true,
	dangerScopeRemote: true, dangerScopeSystem: true, dangerScopeUnknown: true,
}

// dangerConfirmCoverageProblems —— 判定口（纯函数 · 正控与负控都调它 ⇒ 判据不是恒绿）。
func dangerConfirmCoverageProblems(cmds []*command) []string {
	var probs []string
	for _, c := range cmds {
		if !dangerConfirmFlagRE.MatchString(c.usage) {
			continue
		}
		name := "zerg " + strings.Join(c.path, " ")
		if c.danger == nil {
			probs = append(probs, fmt.Sprintf(
				"%s：usage 里有确认档（`--yes` / `--confirm`）却没有 `dangerSpec` ⇒ 帮助面把它印成安全档（`help --find` 的 `[风险=—]`、`help dangerous` 无此行）", name))
			continue
		}
		if c.danger.Level != dangerD2 && c.danger.Level != dangerD3 {
			probs = append(probs, fmt.Sprintf("%s：危险档 = %q（闭集只有 D2/D3）", name, c.danger.Level))
		}
		if !dangerScopeAllSet[c.danger.Scope] {
			probs = append(probs, fmt.Sprintf("%s：副作用面 = %q（闭集六值外的取值）", name, c.danger.Scope))
		}
		if strings.TrimSpace(c.danger.Target) == "" || strings.TrimSpace(c.danger.Effect) == "" || strings.TrimSpace(c.danger.Source) == "" {
			probs = append(probs, fmt.Sprintf("%s：目标/影响/出处三格必须非空（现读 %q / %q / %q）",
				name, c.danger.Target, c.danger.Effect, c.danger.Source))
		}
	}
	return probs
}

// TestDangerConfirmCoverage —— 正控（真命令树）+ 两条负控/正控夹具（牙 + 词界）。
func TestDangerConfirmCoverage(t *testing.T) {
	all := catalog()
	if len(all) < 100 {
		t.Fatalf("catalog() 只读出 %d 条命令 ⇒ 命令树没装起来，本判据不给结论", len(all))
	}
	// 覆盖面自检：带确认档的命令少于 100 条 ⇒ 词界判据被改坏（普查实测 139 条），fail-closed。
	n := 0
	for _, c := range all {
		if dangerConfirmFlagRE.MatchString(c.usage) {
			n++
		}
	}
	if n < 100 {
		t.Fatalf("带 `--yes` / `--confirm` 的命令只认出 %d 条（普查实测 139 条）⇒ 判据面被改坏，不给结论", n)
	}
	for _, p := range dangerConfirmCoverageProblems(all) {
		t.Errorf("%s", p)
	}
	// 负控（牙）：一条认 `--yes` 却没有 danger 的合成命令 ⇒ 必判 1 条并点名。
	fx := []*command{{path: []string{"合成", "yes"}, usage: "zerg 合成 yes --yes"}}
	if got := dangerConfirmCoverageProblems(fx); len(got) != 1 {
		t.Fatalf("负控：合成 {usage: --yes · danger=nil} 应判 1 条，得到 %d 条 %v", len(got), got)
	}
	// 正控（词界）：`--yes-flag` 不是确认档 ⇒ 不得误判。
	fx2 := []*command{{path: []string{"合成", "four-states"}, usage: "zerg 合成 four-states [--yes-flag <旗标>]"}}
	if got := dangerConfirmCoverageProblems(fx2); len(got) != 0 {
		t.Fatalf("正控：`--yes-flag` 被误判成确认档（%v）", got)
	}
}
