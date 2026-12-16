// chat_recall.go —— `zerg chat recall <会话id> --grep <词> [--limit N]`（S4 · 2026-12-09）。
// 在指定会话内搜消息：复用 `GET /api/chat/search`（FTS5），按 session_id 过滤。
// 照 `chat search` 的形态（HTTP → 主控 API），不自创第三种。

package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// chatRecallFields —— `--json` 可取字段（照 `chat search` 的字段集）。
var chatRecallFields = []string{"session_id", "message_id", "role", "content", "timestamp"}

func cmdChatRecall(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}

	pos := ""
	if len(inv.args) > 0 {
		pos = inv.args[0]
	}
	sid, rc := chatSessionFromInv(inv, stderr, pos)
	if rc != exitOK {
		return rc
	}

	grep := strings.TrimSpace(inv.flagVal("--grep"))
	if grep == "" {
		return chatReportErr(inv, stderr, "usage", "missing_grep",
			fmt.Sprintf("`zerg chat recall %s --grep <词>` 缺 `--grep`（下一步：`zerg chat recall %s --grep <词> [--limit N]`）", sid, sid),
			exitCodeOf("usage"))
	}

	limit := chatListLimitDefault
	if inv.hasFlag("--limit") {
		n, err := strconv.Atoi(strings.TrimSpace(inv.flagVal("--limit")))
		if err != nil || n <= 0 {
			return chatReportErr(inv, stderr, "usage", "bad_limit",
				fmt.Sprintf("`--limit %s` 不是正整数", inv.flagVal("--limit")), exitCodeOf("usage"))
		}
		limit = n
	}

	var resp jsonObj
	searchURL := "/api/chat/search?q=" + url.QueryEscape(grep) + "&session=" + url.QueryEscape(sid)
	if rc := chatCall(inv, newClient(), http.MethodGet, searchURL, "", &resp, stderr); rc != exitOK {
		return rc
	}

	rows := []map[string]string{}
	for _, it := range asList(resp["results"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		if cell(o["session_id"]) != sid {
			continue
		}
		rows = append(rows, map[string]string{
			"session_id": cell(o["session_id"]),
			"message_id": cell(o["message_id"]),
			"role":       cell(o["role"]),
			"content":    cell(o["content"]),
			"timestamp":  chatTimeCell(o["timestamp"]),
		})
	}

	inv.metaAddJSON("total", strconv.Itoa(len(rows)))
	if len(rows) > limit {
		rows = rows[:limit]
	}

	fmt.Fprintf(stderr, "%s: 命中 %d 条（会话 %s · 服务端硬顶 50 · 本地 `--limit %d`）\n",
		progName, len(rows), sid, limit)

	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}

	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["message_id"], r["role"], r["timestamp"], chatClip(r["content"], 120)})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, []string{"message_id", "role", "timestamp", "content"}, table)
	return exitOK
}
