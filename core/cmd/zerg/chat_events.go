package main

// chat_events.go —— `zerg chat events [<会话>]`：**事件面只读查询**（缺口 GAP-20261125-01）。
//
// 病：压缩判定原因（`below_threshold` / `forced_answer` / `compression_exhausted` 次数）
// 只能手读 `~/.zerg/state/chat_obs.jsonl` —— 那条命令不存在，人就只能去翻 2500 行 JSON。
//
// 本命令只做三件事：读件、按会话/类型收窄、把每条摊成「时刻 · 类型 · 会话 · 摘要」。
// ✗ 不新增埋点、✗ 不改观测件、✗ 空数据不许编（没事件就如实说没有）。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

var chatEventsFields = []string{"ts", "kind", "session", "summary", "rc", "duration_ms", "end_reason"}

// chatEventSummaryKeys —— 摘要里优先展示的键（先命中先显示，最多 3 个）。
//
// ★ 2026-12-07（T2 收尾）：把终局与收尾原因提到最前 —— 记录顶层本来就有
// `zerg.terminal`（completed/failed/cancelled/incomplete）与 `end_reason`，
// 之前摘要只看 round ⇒ 「零交付」在 events 里看不出来（GAP-20261207-11）。
var chatEventSummaryKeys = []string{
	"zerg.terminal", "end_reason", "zerg.verdict",
	"reason", "decision", "rc", "tokens_used", "tokens_avail", "threshold",
	"round", "tool", "queued_ms", "first_byte_ms", "total_ms", "output_tokens",
}

func chatEventsPath() string { return statepath.File("chat_obs.jsonl") }

// cmdChatEvents —— `zerg chat events [<会话>] [--kind <类型>] [--limit <N>] [--json <字段>]`。
func cmdChatEvents(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	sid := ""
	if len(inv.args) > 0 {
		sid = strings.TrimSpace(inv.args[0])
	}
	kind := ""
	if v := inv.flagVals("--kind"); len(v) > 0 {
		kind = strings.TrimSpace(v[0])
	}
	limit := 20
	if v := inv.flagVals("--limit"); len(v) > 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(v[0])); err == nil && n > 0 {
			limit = n
		}
	}

	b, err := os.ReadFile(chatEventsPath())
	if err != nil {
		fmt.Fprintf(stderr, "%s: 没有事件件（%s）—— 只有真跑过对话轮次才会有\n", progName, chatEventsPath())
		return exitOK
	}

	rows := make([]map[string]string, 0, limit)
	total := 0
	var bad int
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var o map[string]any
		if json.Unmarshal([]byte(ln), &o); err != nil {
			bad++
			continue
		}
		gotSid := cell(o["session"])
		gotKind := cell(o["kind"])
		if sid != "" && !strings.Contains(gotSid, sid) {
			continue
		}
		if kind != "" && gotKind != kind {
			continue
		}
		total++
		row := map[string]string{
			"ts":      cell(o["ts"]),
			"kind":    gotKind,
			"session": gotSid,
			"summary": chatEventSummary(o),
		}
		// 摊平 turn 子对象字段到顶层（缺就不写）。
		if turn, ok := o["turn"].(map[string]any); ok {
			if v := cell(turn["rc"]); v != "" {
				row["rc"] = v
			}
			// 优先级：duration_ms 优先，total_ms 兜底（取到即停）。
			for _, key := range []string{"duration_ms", "total_ms"} {
				if v := cell(turn[key]); v != "" {
					row["duration_ms"] = v
					break
				}
			}
			if v := cell(turn["end_reason"]); v != "" {
				row["end_reason"] = v
			}
		}
		rows = append(rows, row)
	}
	// 只保留最后 limit 条（事件件是追加式，最新的在末尾）
	if len(rows) > limit {
		rows = rows[len(rows)-limit:]
	}

	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintf(stderr, "%s: 没有匹配的事件（会话=%q 类型=%q · 扫了 %d 条坏行 %d）\n",
			progName, sid, kind, total, bad)
		return exitOK
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["ts"], r["kind"], r["session"], r["summary"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain,
		[]string{"时刻", "类型", "会话", "摘要"}, table)
	if total > len(rows) {
		fmt.Fprintf(stderr, "%s: 命中 %d 条 · 这里只列最后 %d 条（`--limit` 可调大）\n", progName, total, len(rows))
	}
	if bad > 0 {
		fmt.Fprintf(stderr, "%s: ⚠ 有 %d 行解析不了（已跳过）\n", progName, bad)
	}
	return exitOK
}

// chatEventSummary —— 从一条事件里挑最多 3 个有信息量的键，摊成 `k=v · k=v`。
// 挑不到任何键 ⇒ 给事件类型本身（✗ 不编内容）。
func chatEventSummary(o map[string]any) string {
	parts := make([]string, 0, 3)
	for _, k := range chatEventSummaryKeys {
		if len(parts) >= 3 {
			break
		}
		if v, ok := o[k]; ok {
			s := cell(v)
			if s == "" || s == "0" {
				continue
			}
			parts = append(parts, k+"="+s)
		}
	}
	if len(parts) == 0 {
		keys := make([]string, 0, len(o))
		for k := range o {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return "(" + strings.Join(keys, ",") + ")"
	}
	return strings.Join(parts, " · ")
}
