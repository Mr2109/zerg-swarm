package main

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

// ledger 族实现（待签账 CLI）：add / list —— 只接 core/internal/agent 的
// pending_decision_ledger.go（AppendPendingDecision / ListPendingDecisions / OverduePendingDecisions）。

// ledgerDueSortKey — 把 Due（RFC3339 或 YYYY-MM-DD）解析成可排序字符串；解析失败回退空串。
func ledgerDueSortKey(due string) string {
	if t, err := time.Parse(time.RFC3339, due); err == nil {
		return t.Format("20060102150405")
	}
	if t, err := time.Parse("2006-01-02", due); err == nil {
		return t.Format("20060102000000")
	}
	return ""
}

// ledgerIsOverdue — 与库层 OverduePendingDecisions 同口径：pending 且 Due 早于 now。
func ledgerIsOverdue(p agent.PendingDecision, now time.Time) bool {
	if p.State != "" && p.State != "pending" {
		return false
	}
	due, err := time.Parse(time.RFC3339, p.Due)
	if err != nil {
		due, err = time.Parse("2006-01-02", p.Due)
		if err != nil {
			return false
		}
	}
	return due.Before(now)
}

// ledgerJSONPick — 按命令树 `fields` 的闭集过滤 `--json`（与 atlasJSONPick 同口径）。
func ledgerJSONPick(inv *invocation, allowed []string) ([]string, string) {
	if len(inv.fields) == 0 {
		return nil, ""
	}
	allow := map[string]bool{}
	for _, a := range allowed {
		allow[a] = true
	}
	var out []string
	for _, raw := range inv.fields {
		f := strings.TrimSpace(raw)
		if f == "" {
			continue
		}
		if !allow[f] {
			return nil, fmt.Sprintf("字段 %q 不在闭集内（可用：%s）", f, strings.Join(allowed, " · "))
		}
		out = append(out, f)
	}
	return out, ""
}

// ledgerEmitJSON — 只写被选中的字段（全量时按键字典序）。
func ledgerEmitJSON(w io.Writer, m map[string]any, fields []string) error {
	picked := map[string]any{}
	order := fields
	if len(order) == 0 {
		for k := range m {
			order = append(order, k)
		}
		sort.Strings(order)
	}
	for _, k := range order {
		picked[k] = m[k]
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(picked)
}

// cmdLedgerAdd — `zerg ledger add --need … --how … --blocks … --due … [--id …] [--json <字段>]`。
func cmdLedgerAdd(inv *invocation, stdout, stderr io.Writer) int {
	need := strings.TrimSpace(inv.flagVal("--need"))
	how := strings.TrimSpace(inv.flagVal("--how"))
	blocks := strings.TrimSpace(inv.flagVal("--blocks"))
	due := strings.TrimSpace(inv.flagVal("--due"))
	id := strings.TrimSpace(inv.flagVal("--id"))

	if need == "" || how == "" || blocks == "" || due == "" {
		fmt.Fprintln(stderr, "用法：zerg ledger add --need <句> --how <句> --blocks <句> --due <日期> [--id <id>] [--json <字段>]")
		return 2
	}
	if id == "" {
		id = "pd-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}

	p := &agent.PendingDecision{
		ID:     id,
		Need:   need,
		How:    how,
		Blocks: blocks,
		Due:    due,
	}
	if err := agent.AppendPendingDecision(p); err != nil {
		fmt.Fprintf(stderr, "zerg ledger add：%v\n", err)
		return 2
	}

	fields := []string{"id", "need", "how", "blocks", "due", "state", "signed_by", "at"}
	picked, msg := ledgerJSONPick(inv, fields)
	if msg != "" {
		fmt.Fprintf(stderr, "zerg ledger add：%s\n", msg)
		return 2
	}
	if len(picked) > 0 {
		payload := map[string]any{
			"id":        p.ID,
			"need":      p.Need,
			"how":       p.How,
			"blocks":    p.Blocks,
			"due":       p.Due,
			"state":     p.State,
			"signed_by": p.SignedBy,
			"at":        p.At,
		}
		if err := ledgerEmitJSON(stdout, payload, picked); err != nil {
			fmt.Fprintf(stderr, "zerg ledger add：写出失败：%v\n", err)
			return 2
		}
		return 0
	}
	fmt.Fprintf(stdout, "已记账 %s\n", p.ID)
	return 0
}

// cmdLedgerList — `zerg ledger list [--overdue] [--json <字段>]`。默认按 Due 升序。
func cmdLedgerList(inv *invocation, stdout, stderr io.Writer) int {
	overdueOnly := inv.flagVal("--overdue") != ""

	var items []agent.PendingDecision
	var err error
	if overdueOnly {
		items, err = agent.OverduePendingDecisions(time.Now())
	} else {
		items, err = agent.ListPendingDecisions()
	}
	if err != nil {
		fmt.Fprintf(stderr, "zerg ledger list：%v\n", err)
		return 2
	}
	if items == nil {
		items = []agent.PendingDecision{}
	}

	// 默认按 Due 升序（解析不了日期回退到最前）。
	sort.SliceStable(items, func(i, j int) bool {
		k1, k2 := ledgerDueSortKey(items[i].Due), ledgerDueSortKey(items[j].Due)
		if k1 == k2 {
			return items[i].ID < items[j].ID
		}
		if k1 == "" {
			return true
		}
		if k2 == "" {
			return false
		}
		return k1 < k2
	})

	allowed := []string{"id", "need", "how", "blocks", "due", "state", "signed_by", "at", "overdue"}
	picked, msg := ledgerJSONPick(inv, allowed)
	if msg != "" {
		fmt.Fprintf(stderr, "zerg ledger list：%s\n", msg)
		return 2
	}
	if len(picked) > 0 {
		now := time.Now()
		records := make([]map[string]any, 0, len(items))
		for _, p := range items {
			records = append(records, map[string]any{
				"id":        p.ID,
				"need":      p.Need,
				"how":       p.How,
				"blocks":    p.Blocks,
				"due":       p.Due,
				"state":     p.State,
				"signed_by": p.SignedBy,
				"at":        p.At,
				"overdue":   ledgerIsOverdue(p, now),
			})
		}
		if err := ledgerEmitJSON(stdout, map[string]any{"items": records}, picked); err != nil {
			fmt.Fprintf(stderr, "zerg ledger list：写出失败：%v\n", err)
			return 2
		}
		return 0
	}

	// 表格输出（无 --json）：默认按 Due 升序；过期项在 state 列旁标「逾期」。
	type row struct {
		id, need, how, blocks, due, state string
		overdue                           bool
	}
	now := time.Now()
	rows := make([]row, 0, len(items))
	for _, p := range items {
		rows = append(rows, row{id: p.ID, need: p.Need, how: p.How, blocks: p.Blocks, due: p.Due, state: p.State, overdue: ledgerIsOverdue(p, now)})
	}
	if len(rows) == 0 {
		fmt.Fprintln(stdout, "（账空）")
		return 0
	}
	stateWord := func(r row) string {
		st := r.state
		if st == "" {
			st = "pending"
		}
		if r.overdue {
			return st + " 逾期"
		}
		return st
	}
	// 列宽计算
	widths := map[string]int{"id": 0, "need": 0, "how": 0, "blocks": 0, "due": 0, "state": 0}
	header := map[string]string{"id": "ID", "need": "需要", "how": "怎么做", "blocks": "阻塞", "due": "到期", "state": "状态"}
	cell := func(k string, r row) string {
		switch k {
		case "id":
			return r.id
		case "need":
			return r.need
		case "how":
			return r.how
		case "blocks":
			return r.blocks
		case "due":
			return r.due
		case "state":
			return stateWord(r)
		}
		return ""
	}
	for _, k := range []string{"id", "need", "how", "blocks", "due", "state"} {
		widths[k] = len(header[k])
		for _, r := range rows {
			if n := len(cell(k, r)); n > widths[k] {
				widths[k] = n
			}
		}
	}
	printRow := func(vals ...string) {
		var sb strings.Builder
		for i, v := range vals {
			if i > 0 {
				sb.WriteByte(' ')
			}
			sb.WriteString(v)
			if i < len(vals)-1 {
				for n := len(v); n < widths[[]string{"id", "need", "how", "blocks", "due", "state"}[i]]; n++ {
					sb.WriteByte(' ')
				}
			}
		}
		fmt.Fprintln(stdout, strings.TrimRight(sb.String(), " "))
	}
	printRow(header["id"], header["need"], header["how"], header["blocks"], header["due"], header["state"])
	for _, r := range rows {
		printRow(cell("id", r), cell("need", r), cell("how", r), cell("blocks", r), cell("due", r), cell("state", r))
	}
	return 0
}
