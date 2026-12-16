package main

// 二期减负（O7 · 2026-11-05）：单测步**只认显式标记**，✗ 不按步名子串猜。
//
// 病（改前）：识别判据 = `strings.Contains(步名, "go test ./...")` —— 步名一改（加前缀 /
// 统一措辞）就漏筛，而漏筛是**静默**的：单测步要么被当成普通阻断步计入提交档，
// 要么从全量档的「单测步」格里消失，两档口径随之漂移，谁都看不出哪一步被认成了什么。
//
// 治法：标记的真源落在**门脚本步表**上（`STEP_KIND` 第 7 列 ⇒ `--list --json` 的 `kind` 格），
// 本文件只做「现读 + 判定」。读不到 `kind` 格 ⇒ 认不出 ⇒ **不给结论**（fail-closed，
// ✗ 不退回步名猜 —— 那正是要治的病）。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// gateUnitTestKind —— 单测步的显式标记值（与 `scripts/gates/precommit-gates.sh` 里
// `add_step … "" unit-test` 的取值**逐字同源**；✗ 两边各写一套名字）。
const gateUnitTestKind = "unit-test"

// gateUnitTestSteps —— 口径②的右半：从现读步表里挑出 `kind == unit-test` 的步名（保序）。
// 判据只认标记：**改步名不影响识别**（用例 `TestGateUnitTestStepsByKindNotName`）。
func gateUnitTestSteps(steps []pgsStep) []string {
	out := []string{}
	for _, s := range steps {
		if s.kind == gateUnitTestKind && s.Name != "" {
			out = append(out, s.Name)
		}
	}
	return out
}

// gateFullStepRows —— 全量档口径②：**门件自己现读的完整步表（带 `kind` 格）**。
//
// 与 `gateFullStepNames` 同源同口径（`bash <脚本> --list --json` · ✗ 不另造第二套解析），
// 区别只在「保留 kind」—— 认单测步必须有它。失败面全部 fail-closed（调用方 rc=8）：
// 门件不在 / 跑不动 / 没有机读面 / 形状坏 / 一条都读不出 / **任一缺失 `kind` 格**。
func gateFullStepRows(root string) ([]pgsStep, error) {
	script := filepath.Join(root, gateScriptRel)
	if _, err := os.Stat(script); err != nil {
		return nil, fmt.Errorf("门禁最小入口不在（%s）", gateScriptRel)
	}
	cmd := armChildGroup(exec.Command("bash", script, "--list", "--json"))
	runningChild = cmd
	defer func() { runningChild = nil }()
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("`%s --list --json` 跑不动：%v", gateScriptRel, err)
	}
	steps, _, isM, perr := pgsParseListJSON(string(out))
	if !isM {
		return nil, fmt.Errorf("`%s --list --json` 没有机读面 ⇒ 认不出单测步（✗ 不退回步名猜）", gateScriptRel)
	}
	if perr != "" {
		return nil, fmt.Errorf("步表机读面（`%s --list --json`）形状坏：%s ⇒ **不给结论**（✗ 不退回人面）", gateScriptRel, perr)
	}
	rows := []pgsStep{}
	for _, s := range steps {
		if s.Name == "" {
			continue
		}
		if !s.kindOK {
			return nil, fmt.Errorf("步表机读面缺 `kind` 格（步 %q）⇒ 认不出单测步 ⇒ **不给结论**（修法：门脚本步表补 `STEP_KIND` 列）", s.Name)
		}
		rows = append(rows, s)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("`%s --list --json` 机读面一条步骤都没读出来 ⇒ **不给结论**", gateScriptRel)
	}
	return rows, nil
}
