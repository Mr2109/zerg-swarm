// family_task_reopen.go —— `zerg task reopen <id> --why <理由>`（GAP-20261118-04 的命令面）
//
// 服务端：POST /api/tasks/{id}/reopen?why=<理由>（done→queued·理由落 FailReason）。
// 口径同族写面（task move / task priority）：--dry-run 出计划件零副作用；真跑要 --yes（D2）。
package main

import (
	"fmt"
	"io"
	"net/url"
	"strings"
)

func cmdTaskReopen(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 || strings.TrimSpace(inv.args[0]) == "" {
		inv.setErr("usage", "missing_target", "缺任务 id")
		fmt.Fprintf(stderr, "%s: `task reopen` 要一个任务 id（先 `%s task ls`）⇒ 退码 2\n", progName, progName)
		return exitUsage
	}
	why := strings.TrimSpace(inv.flagVal("--why"))
	if why == "" {
		inv.setErr("usage", "missing_flag", "缺 --why <理由>")
		fmt.Fprintf(stderr, "%s: `task reopen` 要 `--why <理由>`—— 改判是人签动作，必须说明谁推翻、凭什么\n", progName)
		return exitUsage
	}
	id := strings.TrimSpace(inv.args[0])
	path := "/api/tasks/" + url.PathEscape(id) + "/reopen?why=" + url.QueryEscape(why)

	if inv.dryRun {
		fmt.Fprintln(stdout, schedPlanHeader)
		fmt.Fprintf(stdout, "  动作     : %s task reopen\n", progName)
		fmt.Fprintf(stdout, "  危险档   : %s（有影响但可逆 —— 再 `task done` 一次即回终态；要 --yes）\n", dangerD2)
		fmt.Fprintf(stdout, "  目标     : 任务 %s → done 改判回 queued\n", id)
		fmt.Fprintf(stdout, "  理由     : %s\n", why)
		fmt.Fprintf(stdout, "  请求     : POST %s%s\n", newClient().base, path)
		fmt.Fprintf(stdout, "  它会动   : 该任务重新进队、可能立刻被派发并占用机器\n")
		fmt.Fprintf(stdout, "  授权判据 : 真跑要 `--yes`（%s 档）—— 干跑与真跑**同一张表**：缺它 ⇒ 退码 2（不执行）\n", dangerD2)
		fmt.Fprintf(stdout, "  来源     : §三 D 族 · POST /api/tasks/{id}/reopen · 缺口 GAP-20261118-04\n")
		fmt.Fprintln(stderr, "（--dry-run：只出计划件 · 零副作用 —— 未执行、未改任何状态）")
		return exitOK
	}
	if rc := guardedControlConfirmGate(inv, stderr, id); rc != exitOK {
		return rc
	}
	status, respBody, err := postJSON(newClient(), path, "")
	if err != nil {
		kind, detail := "unreachable", "dial_failed"
		if he, ok := err.(*httpError); ok {
			status, respBody = he.status, he.body
			kind, detail = "upstream_error", fmt.Sprintf("http_%d", status)
			if status == 401 || status == 403 {
				kind, detail = "unauthenticated", fmt.Sprintf("http_%d", status)
			} else if code := errorCodeOf(respBody); code != "" {
				detail = code
			}
		}
		fmt.Fprintf(stderr, "%s: 改判失败（%s/%s）—— 主控原样响应：%s\n", progName, kind, detail, strings.TrimSpace(respBody))
		inv.setErr(kind, detail, "改判失败")
		return exitFail
	}
	fmt.Fprintf(stdout, "%s: 已把任务 %s 改判回 queued（主控 HTTP %d）· 理由：%s\n", progName, id, status, why)
	return exitOK
}
