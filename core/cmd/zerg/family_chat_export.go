// family_chat_export.go —— `zerg chat export`（D14 · 只读导出）。
//
// 三件钉死：
//
//	① 两份档：默认 `md`（标题 / 时间 / 角色分段，人可读）· `--format json`（逐条 {id,role,ts,content}）；
//	② `--out <件>` 落盘并回**回执**（路径 + 字节数 + sha256 前 16）· 缺 `--out` 写 stdout；
//	③ 只读 + 不编：只发 GET、不碰会话库；会话不存在 ⇒ 2 点名 · 库读不到 ⇒ 8 不给结论。
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// chatExportFields —— `--json` 可取字段（与 json 档逐条键同名同值）。
var chatExportFields = []string{"id", "role", "ts", "content"}

const (
	chatExportFormatMD   = "md"
	chatExportFormatJSON = "json"
)

// cmdChatExport —— `zerg chat export <会话id> [--out <件>] [--format md|json] [--json <字段>]`。
func cmdChatExport(inv *invocation, stdout, stderr io.Writer) int {
	format := chatExportFormatMD
	if inv.hasFlag("--format") {
		format = strings.ToLower(strings.TrimSpace(inv.flagVal("--format")))
		if format != chatExportFormatMD && format != chatExportFormatJSON {
			return chatReportErr(inv, stderr, "usage", "bad_format",
				fmt.Sprintf("`--format %s` 不认（只认 md|json：md = 人可读分段 · json = 逐条 {id,role,ts,content}）", inv.flagVal("--format")),
				exitCodeOf("usage"))
		}
	}
	if inv.jsonGiven {
		if inv.hasFlag("--format") && format != chatExportFormatJSON {
			return chatReportErr(inv, stderr, "usage", "bad_combo",
				"`--json <字段>` 只配 `--format json`（要人可读 md 就别给 --json）", exitCodeOf("usage"))
		}
		format = chatExportFormatJSON
		if len(inv.fields) == 0 {
			return requireFields(inv, stderr)
		}
		if rc := validateSelected(inv, stderr, inv.path, inv.fields); rc != exitOK {
			return rc
		}
	}
	pos := ""
	if len(inv.args) > 0 {
		pos = inv.args[0]
	}
	sid, rc := chatSessionFromInv(inv, stderr, pos)
	if rc != exitOK {
		return rc
	}
	resp, rc := chatExportRead(inv, sid, stderr)
	if rc != exitOK {
		return rc
	}
	rows := chatExportRows(resp)
	data, err := chatExportRender(resp, rows, sid, format, inv)
	if err != nil {
		return chatReportErr(inv, stderr, "failed", "render_failed",
			fmt.Sprintf("导出件生成失败：%v", err), exitCodeOf("failed"))
	}
	outPath := strings.TrimSpace(inv.flagVal("--out"))
	if outPath == "" {
		if _, err := stdout.Write(data); err != nil {
			return chatReportErr(inv, stderr, "failed", "write_failed",
				fmt.Sprintf("写 stdout 失败：%v", err), exitCodeOf("failed"))
		}
		return exitOK
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return chatReportErr(inv, stderr, "failed", "out_write_failed",
			fmt.Sprintf("`--out %s` 写不了：%v（导出件没落 ⇒ ✗ 不报成功）", outPath, err), exitCodeOf("failed"))
	}
	sum := sha256.Sum256(data)
	sha16 := hex.EncodeToString(sum[:])[:16]
	fmt.Fprintf(stdout, "%s\t%d bytes\tsha256:%s\n", outPath, len(data), sha16)
	fmt.Fprintf(stderr, "%s: 已落盘 %s（%d 字节 · sha256 %s…）\n", progName, outPath, len(data), sha16)
	return exitOK
}

// chatExportRead —— 只发一条 GET；三档退码：200 ⇒ 0 · 404 ⇒ 2（点名）· 其余读不到 ⇒ 8（不编）。
func chatExportRead(inv *invocation, sid string, stderr io.Writer) (jsonObj, int) {
	ep := "/api/chat/sessions/" + sid
	status, body, err := sendJSON(newClient(), http.MethodGet, ep, "")
	if err != nil {
		var he *httpError
		if !asHTTP(err, &he) {
			return nil, chatReportErr(inv, stderr, "blocked", "store_unreadable",
				fmt.Sprintf("打不到主控 %s：%v ⇒ 会话库读不到，不给结论（退码 %d）\n下一步：`zerg doctor` 查主控/网络；主控起来后 `zerg chat ls` 核会话 id", ep, err, exitCodeOf("blocked")),
				exitCodeOf("blocked"))
		}
		status, body = he.status, he.body
	}
	switch {
	case status == http.StatusNotFound:
		return nil, chatReportErr(inv, stderr, "usage", "session_not_found",
			fmt.Sprintf("会话 %s 不存在（GET %s 回 http_404）⇒ 用 `zerg chat ls` 核 id", sid, ep),
			exitCodeOf("usage"))
	case status != http.StatusOK:
		return nil, chatReportErr(inv, stderr, "blocked", "store_unreadable",
			fmt.Sprintf("会话库读不到：GET %s 回 http_%d · %s ⇒ 不给结论（退码 %d）\n下一步：`zerg doctor` 查主控；仍非 200 就看主控侧日志，或 `zerg chat ls` 核这面是否一样坏", ep, status,
				firstLine(strings.TrimSpace(body)), exitCodeOf("blocked")),
			exitCodeOf("blocked"))
	}
	var resp jsonObj
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		return nil, chatReportErr(inv, stderr, "blocked", "store_unreadable",
			fmt.Sprintf("会话库读不到：GET %s 的响应解析不了（%v）⇒ 不给结论（退码 %d）\n下一步：原样响应即上方所贴；非 JSON 多半是网关错页 ⇒ 看日志 `zerg doctor`，仍解不开请联系维护（本面未提供自助方式）", ep, err, exitCodeOf("blocked")),
			exitCodeOf("blocked"))
	}
	if _, ok := resp["messages"]; !ok {
		return nil, chatReportErr(inv, stderr, "blocked", "response_shape_unexpected",
			fmt.Sprintf("会话 %s 的响应里没有 messages 数组 ⇒ 不给结论（退码 %d）\n下一步：`zerg chat show %s` 核会话内容；仍无 messages 字段请联系维护（本面未提供自助方式）", sid, exitCodeOf("blocked"), sid),
			exitCodeOf("blocked"))
	}
	return resp, exitOK
}

// chatExportTime —— 时间面：整秒 / 小数秒（`1793898451.308`）/ 毫秒都归一成同一读法。
func chatExportTime(v any) string {
	s := cell(v)
	if s == "" {
		return ""
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
		if f > 1e12 {
			f /= 1000
		}
		return time.Unix(int64(f), 0).Format("2006-01-02 15:04:05")
	}
	return chatTimeCell(v)
}

// chatExportRows —— 逐条取 {id,role,ts,content}（缺键不编值）。
func chatExportRows(resp jsonObj) []map[string]string {
	rows := []map[string]string{}
	for _, it := range asList(resp["messages"]) {
		o := asObj(it)
		if o == nil {
			continue
		}
		rows = append(rows, map[string]string{
			"id":      cell(o["id"]),
			"role":    cell(o["role"]),
			"ts":      chatExportTime(o["timestamp"]),
			"content": cell(o["content"]),
		})
	}
	return rows
}

// chatExportRender —— md（标题 / 时间 / 角色分段）或 json（逐条 + 包封）。
func chatExportRender(resp jsonObj, rows []map[string]string, sid, format string, inv *invocation) ([]byte, error) {
	se := asObj(resp["session"])
	if se == nil {
		se = jsonObj{}
	}
	if format == chatExportFormatJSON {
		return chatExportJSON(se, rows, sid, inv)
	}
	title := strings.TrimSpace(cell(se["title"]))
	if title == "" {
		title = "(无标题)"
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "- 会话 id：`%s`\n", sid)
	fmt.Fprintf(&b, "- 消息数：%d\n", len(rows))
	if created := chatExportTime(se["created_at"]); created != "" && created != "—" {
		fmt.Fprintf(&b, "- 创建：%s\n", created)
	}
	for i, r := range rows {
		fmt.Fprintf(&b, "\n## %d. %s · %s\n\n", i+1, orDash(r["role"]), orDash(r["ts"]))
		content := r["content"]
		if strings.TrimSpace(content) == "" {
			content = "(无正文)"
		}
		b.WriteString(strings.TrimRight(content, "\n"))
		b.WriteString("\n")
	}
	return b.Bytes(), nil
}

// chatExportJSON —— 包封 `{schema,kind,items,meta}`；`--json <字段>` 逐条投影。
func chatExportJSON(se jsonObj, rows []map[string]string, sid string, inv *invocation) ([]byte, error) {
	fields := chatExportFields
	if inv != nil && inv.jsonGiven && len(inv.fields) > 0 {
		fields = inv.fields
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		m := map[string]any{}
		for _, f := range fields {
			m[f] = r[f]
		}
		items = append(items, m)
	}
	env := map[string]any{
		"schema": "zerg/v1",
		"kind":   "ChatExport",
		"items":  items,
		"meta":   map[string]any{"count": len(rows), "session_id": sid, "title": cell(se["title"])},
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(env); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
