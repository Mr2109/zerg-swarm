// chat_turns.go —— `zerg chat turns`：对话轮次只读快照（会话 / 已跑 / 最后心跳 / 状态）。
//
// ★ 本件是纯读面：只 GET /api/internal/chat/turns，把 TurnLeaseSnapshot() 的
// {turns:[{session,started_at,last_beat_s,state}]} 渲染成人能读的表格。
//
// ★ 三条硬边界（同 family_chat.go 的纪律）：
//   ① ✗ 不改租约、✗ 不取消轮次 —— 任何情况下都不发写请求（不 POST/PUT/DELETE）。
//   ② 状态只读服务端给的 state（running/stalled/dead），壳里不做二次判定、不另造词汇。
//   ③ 无租约时打印「无在飞轮次」（rc=0，不是空表）——「没在跑」与「读不到」在机器面
//      必须可分：读不到会先被 chatCallNF 拦成 rc=8，走不到这里。

package main

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// chatTurnsFields —— `--json` 可取字段（逐字对齐服务端载荷键）。
var chatTurnsFields = []string{"session", "started_at", "last_beat_s", "state", "compacting"}

// chatStateCN —— 把服务端 state 摊成中文（壳里只翻译，不判定）。
func chatStateCN(s string) string {
	switch s {
	case "running":
		return "运行中"
	case "stalled":
		return "停滞"
	case "idle":
		// ★ 2026-11-26（GAP-20261126-09 片3）：心跳在走（进程活着）但 5 分钟没有一条消息落地。
		return "空转（无产出）"
	case "compacting":
		// ★ 2026-11-25（GAP-20261125-02）：心跳停摆但后台在算摘要 —— 与真卡死分开报。
		return "压缩中"
	case "dead":
		return "已死"
	default:
		return s
	}
}

// cmdChatTurns —— `zerg chat turns`：只读快照，不取消任何轮次。
func cmdChatTurns(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	c := newClient()
	var resp jsonObj
	path := "/api/internal/chat/turns"
	if rc := chatCallNF(inv, c, http.MethodGet, path, "", &resp, stderr, exitCodeOf("blocked")); rc != exitOK {
		return rc
	}
	items := asList(resp["turns"])
	if items == nil {
		items = []any{}
	}

	rows := make([]map[string]string, 0, len(items))
	for _, it := range items {
		o := asObj(it)
		if o == nil {
			continue // 形状不对的条目跳过而不是编一行
		}
		row := map[string]string{
			"session":     cell(o["session"]),
			"started_at":  cell(o["started_at"]),
			"last_beat_s": cell(o["last_beat_s"]),
			"state":       chatStateCN(asStr(o["state"])),
			"compacting":  cell(o["compacting"]),
		}
		// 已跑时长：started_at 到现在的墙钟时长（started_at 缺失 ⇒ 空串）。
		if sa := asStr(o["started_at"]); sa != "" {
			if started, err := time.Parse(time.RFC3339, sa); err == nil {
				row["run_for"] = humanDuration(time.Since(started))
			}
		}
		rows = append(rows, row)
	}

	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintf(stderr, "%s: 无在飞轮次\n", progName)
		return exitOK
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{
			r["session"],
			r["run_for"],
			r["last_beat_s"],
			r["state"],
		})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain,
		[]string{"会话", "已跑", "最后心跳", "状态"}, table)
	return exitOK
}

// asStr —— 把载荷值摊成字符串（空值 / 非字符串一律空串）。
func asStr(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return ""
	}
}

// humanDuration —— 把时长摊成人读格式（2s / 3m / 1h2m），负值回 0s。
func humanDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int64(d.Seconds())
	if total < 60 {
		return fmt.Sprintf("%ds", total)
	}
	min := total / 60
	h := min / 60
	if h == 0 {
		return fmt.Sprintf("%dm", min)
	}
	return fmt.Sprintf("%dh%dm", h, min%60)
}
