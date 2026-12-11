package main

// chat_handoffs.go —— `zerg chat handoffs [<会话>]`：只读列出「接续文档」（撞墙钟时机械抽取的那份）。
//
// ★ 为什么要有查询面（2026-11-25）：接续文档落在 <状态>/chat-handoff/<会话>/<时刻>.md，
//   没有查询面时它等于不存在 —— 人和续跑都只能靠 `ls`/猜路径。这条命令是「续跑脱管」缺口的可查侧。
//
// 口径：**只读**（D1）· 不建会话 · 不改盘 · 无文档时如实报空（✗ 不编最近一条）。

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// chatHandoffRow —— 一份接续文档的摘要行。
type chatHandoffRow struct {
	Session string
	At      string
	Bytes   int
	Done    int    // ① 里有几条（粗略：以 "- `" 开头的行数）
	Suspect int    // ④ 里有几条
	Path    string // 全文路径
}

var chatHandoffFields = []string{"session", "at", "bytes", "done", "suspect", "path"}

// cmdChatHandoffs —— `zerg chat handoffs [<会话>] [--json <字段>]`。
func cmdChatHandoffs(inv *invocation, stdout, stderr io.Writer) int {
	if inv.jsonGiven && len(inv.fields) == 0 {
		return requireFields(inv, stderr)
	}
	sid := ""
	if len(inv.args) > 0 {
		sid = strings.TrimSpace(inv.args[0])
	}

	root := filepath.Join(chatHandoffDir(""), "")
	rows := []chatHandoffRow{}
	walk := func(sessions []string) {
		for _, s := range sessions {
			dir := chatHandoffDir(s)
			ents, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			names := make([]string, 0, len(ents))
			for _, e := range ents {
				if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
					names = append(names, e.Name())
				}
			}
			sort.Sort(sort.Reverse(sort.StringSlice(names))) // 新在前
			for _, n := range names {
				p := filepath.Join(dir, n)
				b, err := os.ReadFile(p)
				if err != nil {
					continue
				}
				rows = append(rows, chatHandoffRow{
					Session: s,
					At:      strings.TrimSuffix(n, ".md"),
					Bytes:   len(b),
					Done:    countSectionBullets(string(b), "## ① 已完成"),
					Suspect: countSectionBullets(string(b), "## ④ 未验证"),
					Path:    p,
				})
			}
		}
	}

	if sid != "" {
		if _, err := os.Stat(chatHandoffDir(sid)); err != nil {
			fmt.Fprintf(stderr, "%s: 会话 %s 没有接续文档（目录不存在：%s）—— 只有撞过墙钟(退码 11)的轮次才会有\n",
				progName, sid, chatHandoffDir(sid))
			return exitOK
		}
		walk([]string{sid})
	} else {
		ents, err := os.ReadDir(root)
		if err != nil {
			fmt.Fprintf(stderr, "%s: 还没有任何接续文档（%s 不存在）—— 撞过墙钟的轮次才会落\n", progName, root)
			return exitOK
		}
		sessions := make([]string, 0, len(ents))
		for _, e := range ents {
			if e.IsDir() {
				sessions = append(sessions, e.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(sessions)))
		walk(sessions)
	}

	out := make([]map[string]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]string{
			"session": r.Session,
			"at":      r.At,
			"bytes":   fmt.Sprintf("%d", r.Bytes),
			"done":    fmt.Sprintf("%d", r.Done),
			"suspect": fmt.Sprintf("%d", r.Suspect),
			"path":    r.Path,
		})
	}
	if inv.jsonGiven {
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, out)
	}
	if len(rows) == 0 {
		fmt.Fprintf(stderr, "%s: 没有接续文档\n", progName)
		return exitOK
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r.Session, r.At, fmt.Sprintf("%d", r.Bytes), fmt.Sprintf("%d", r.Done), fmt.Sprintf("%d", r.Suspect), r.Path})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain,
		[]string{"会话", "时刻", "字节", "已完成", "可疑", "路径"}, table)
	return exitOK
}

// countSectionBullets —— 数某一节里的「- 」条目（到下一个 `## ` 为止）。
func countSectionBullets(body, header string) int {
	i := strings.Index(body, header)
	if i < 0 {
		return 0
	}
	rest := body[i+len(header):]
	if j := strings.Index(rest, "\n## "); j >= 0 {
		rest = rest[:j]
	}
	n := 0
	for _, ln := range strings.Split(rest, "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "- ") {
			n++
		}
	}
	return n
}
