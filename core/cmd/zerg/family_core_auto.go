package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// 片7 auto-cli-auto：zerg core auto ls|status|run <id>。
// ls/status 直读 ~/.zerg/state/auto-behaviors.jsonl；run 调主控 POST /api/core/auto/run。
// 退码：0=ok · 1=fail|timeout · 2=usage。

func coreAutoLedgerPath() string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return ""
	}
	return filepath.Join(h, ".zerg", "state", "auto-behaviors.jsonl")
}

func coreAutoUsageErr(stderr io.Writer, msg string) int {
	fmt.Fprintf(stderr, "%s: %s（用法：zerg core auto ls|status|run <id> [--yes]）\n", progName, msg)
	return exitUsage
}

func cmdCoreAuto(inv *invocation, stdout, stderr io.Writer) int {
	if rc := dryRunYesConflict(inv, stderr); rc != exitOK {
		return rc
	}
	if len(inv.args) == 0 {
		return coreAutoUsageErr(stderr, "缺动作")
	}
	action := strings.TrimSpace(inv.args[0])
	switch action {
	case "ls", "status":
		p := coreAutoLedgerPath()
		b, err := os.ReadFile(p)
		if err != nil {
			if os.IsNotExist(err) {
				fmt.Fprintln(stdout, "（账本为空：还没有自动行为跑过）")
				return exitOK
			}
			fmt.Fprintf(stderr, "%s: 读账本失败：%v\n", progName, err)
			return exitFail
		}
		last := map[string]map[string]any{}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var row map[string]any
			if json.Unmarshal([]byte(line), &row) != nil {
				continue
			}
			id, _ := row["id"].(string)
			if id != "" {
				last[id] = row
			}
		}
		for id, row := range last {
			fmt.Fprintf(stdout, "%s\tok=%v\tresult=%v\tat=%v\n", id, row["ok"], row["result"], row["at"])
		}
		return exitOK
	case "run":
		if len(inv.args) < 2 {
			return coreAutoUsageErr(stderr, "run 缺 <id>")
		}
		id := strings.TrimSpace(inv.args[1])
		if inv.hasFlag("--dry-run") {
			fmt.Fprintf(stdout, "将 POST /api/core/auto/run {\"id\":%q}（未执行）\n", id)
			return exitOK
		}
		if !inv.hasFlag("--yes") {
			return coreAutoUsageErr(stderr, "run 需要 --yes 确认")
		}
		c := newClient()
		_, resp, err := sendJSON(c, "POST", "/api/core/auto/run", fmt.Sprintf(`{"id":%q}`, id))
		if err != nil {
			var he *httpError
			if asHTTP(err, &he) && (he.status == 401 || he.status == 403) {
				fmt.Fprintf(stderr, "%s: 未认证（http_%d）\n", progName, he.status)
				return exitAuth
			}
			fmt.Fprintf(stderr, "%s: 调主控失败：%v\n", progName, err)
			return exitFail
		}
		var out struct {
			OK     bool   `json:"ok"`
			Result string `json:"result"`
			Err    string `json:"err"`
		}
		_ = json.Unmarshal([]byte(resp), &out)
		fmt.Fprintf(stdout, "id=%s ok=%v result=%s err=%s\n", id, out.OK, out.Result, out.Err)
		if out.OK {
			return exitOK
		}
		return exitFail
	default:
		return coreAutoUsageErr(stderr, "未知动作 "+action)
	}
}
