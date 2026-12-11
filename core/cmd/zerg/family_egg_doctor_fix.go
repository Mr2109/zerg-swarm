// family_egg_doctor_fix.go —— `egg doctor` 本笔的两件能力（从体检正门拆出，**判据仍只有一份**）：
//
//	① **声明按需回源**（真跑但主控声明滞后）：子端 `/eggs` 实测这一枚在跑 ⇒ 主控那一格声明
//	   **同步判为「已加载」**，原声明与来源一并留痕（`declared_source` 格）。
//	   证据面与判据与网关的按需回源**同源**（`core/internal/gateway/route_resident_probe.go`：
//	   只在「声明不足」时回源一次 `/eggs`；子端说没有 / 拨不到 ⇒ **维持原判**，
//	   ✗ 绝不拿探测失败冒充「有驻留」）。✗ 不新开端点、✗ 不往主控写面伪造「已加载」。
//	② **修正建议 ＋ 计划件**：每个不一致项给**一条可照抄命令**（`fix` 格）；
//	   `--emit-fix-plan <件>` 把这 N 条原样落成**计划件**（N 行 · 一行一条）。
//	   本命令**不执行**其中任何一条：计划件里的命令一律带 `--dry-run`（照抄即预览、零副作用），
//	   要真修由人去掉它并加 `--yes`（人签归人 —— §九 M3）。
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// doctorDeclaredResourced —— `declared_source` 格的唯一前缀（回源改写后「来源」怎么写 · 人面与机器面同一串）。
const doctorDeclaredResourced = "子端 /eggs 实测（按需回源"

// doctorResyncDeclaration —— 声明按需回源：子端 `/eggs` 说在跑 ⇒ 声明判「已加载」。
//
// 只在「子端说在跑、而主控那一格**不是**已加载」时改写；其余一律不碰 —— 与网关同一条边界
// （判据已足够时零额外一跳、✗ 不拿回源去覆盖主控的真话）。
// 返回 true ⇒ 本次确实回源过（调用方必须在回执里**写明来源**，否则等于把改写说成原话）。
func doctorResyncDeclaration(dr map[string]string, live bool) bool {
	if !live || dr["declared"] == eggStateLoaded {
		return false
	}
	was := orX(strings.TrimSpace(dr["declared"]), "（未给）")
	dr["declared"] = eggStateLoaded
	dr["declared_source"] = doctorDeclaredResourced + " · 主控原话「" + was + "」 · 证据=该机 /eggs 报 port>0）"
	return true
}

// doctorFixCmd —— 一条**可照抄**的修正命令（`--dry-run` 形态：照抄即预览、零副作用、零授权）。
//
// ★ 为什么统一给 `--dry-run` 形态：本命令只出**建议**，✗ 不替人拍「要不要真清账」；
// 真跑那一步的 `--yes` 只能由人补（D2 人签，§九 M3）。
func doctorFixCmd(verb, eggID, host string) string {
	return fmt.Sprintf("%s egg %s %s --machine %s --dry-run", progName, verb, eggID, host)
}

// doctorEmitFixPlan —— 把 N 条修正命令落成计划件（**N 行** · 一行一条 · ✗ 不执行）。
//
// 行数口径：N = 本次不一致项数（`fixes` 与逐项点名表逐项对齐）；0 项 ⇒ 0 行（不写注释行
// —— 计划件要能被 `wc -l` 直接对账，掺注释就数不准）。
func doctorEmitFixPlan(inv *invocation, path string, fixes []string, stderr io.Writer) int {
	body := ""
	if len(fixes) > 0 {
		body = strings.Join(fixes, "\n") + "\n"
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		inv.setErr("failed", "fix_plan_write_failed", "计划件写不进去："+err.Error())
		fmt.Fprintf(stderr, "%s: 计划件写不进去（%s）：%v ⇒ 一条命令都没有执行（本命令**零执行**）\n", progName, path, err)
		return exitFail
	}
	fmt.Fprintf(stderr, "%s: 计划件已落 %s（%d 行 · 只为照抄执行 —— **本命令没有执行其中任何一条**）；要真修：去掉 `--dry-run` 并加 `--yes`\n",
		progName, path, len(fixes))
	return exitOK
}
