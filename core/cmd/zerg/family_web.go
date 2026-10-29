// family_web.go —— `zerg web` 族（**联网正门** 一期：search）。
//
// 出处：`~/.zerg/state/设计稿-联网正门-v0.1-20261029.md` **v0.4** · 任务单 W1。
// 底座：`core/internal/agent/searx_client.go`（`ZERG_SEARXNG_URL`，默认 127.0.0.1:8888）—— ✗ 不新造第二个客户端。
//
// # 三态（设计 §③ 实测定的，不是想出来的）
//
//	有结果                ⇒ 0
//	真无结果（有引擎应答）  ⇒ 0  人面明写「无结果（服务可达）」
//	搜不了（引擎全挂/限流/超时）⇒ 8  不给结论 —— ✗ **不许**报成「无结果」
//	用法错                ⇒ 2
//
// ★ 为什么非要分第三态：本机实测 SearXNG 曾 HTTP 200 但 brave/ddg/google/wikipedia 全挂 ⇒
// `results` 空。若把空一律当「无结果」，对话会理直气壮地说「网上没有」，而其实是它根本没搜成。
// 判尺就是 SearXNG 自己的 `unresponsive_engines`（三态原则：没有东西可判 ≠ 判过了没问题）。
package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

const (
	webSearchDefaultLimit   = 10
	webSearchMaxLimit       = 50
	webSearchDefaultTimeout = 15 * time.Second
	// webSearchSnippetMax —— 片断截断字数（设计 L14：防搜索结果撑爆对话上下文）。
	webSearchSnippetMax = 300
)

func cmdWebSearch(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 || strings.TrimSpace(inv.args[0]) == "" {
		inv.setErr("usage", "bad_arity", "`web search` 只收一个查询串")
		fmt.Fprintf(stderr, "%s: `web search` 要**一个**查询串（收到 %d 枚）⇒ 退码 2\n", progName, len(inv.args))
		fmt.Fprintf(stderr, "用法：%s web search <查询> [--limit N] [--timeout 秒] [--json url,title,snippet]\n", progName)
		return exitUsage
	}
	q := strings.TrimSpace(inv.args[0])

	limit := webSearchDefaultLimit
	if v := strings.TrimSpace(inv.flagVal("--limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 || n > webSearchMaxLimit {
			inv.setErr("usage", "bad_limit", "--limit 只收正整数且不超过上限")
			fmt.Fprintf(stderr, "%s: --limit 只收 1..%d 的整数（收到 %q）⇒ 退码 2\n", progName, webSearchMaxLimit, v)
			return exitUsage
		}
		limit = n
	}
	timeout := webSearchDefaultTimeout
	if v := strings.TrimSpace(inv.flagVal("--timeout")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			inv.setErr("usage", "bad_timeout", "--timeout 只收正整数秒")
			fmt.Fprintf(stderr, "%s: --timeout 只收正整数秒（收到 %q）⇒ 退码 2\n", progName, v)
			return exitUsage
		}
		timeout = time.Duration(n) * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := agent.NewSearxClient()
	resp, err := c.SearchDetailed(ctx, agent.SearxQuery{Query: q, Limit: limit})
	if err != nil {
		inv.setErr("blocked", "search_unreachable", err.Error())
		fmt.Fprintf(stderr, "%s: **搜不了**（服务不可达 / 响应坏）⇒ 不给结论（退码 8）：%v\n", progName, err)
		return exitBlocked
	}
	// ★ 三态的第三档只在**全部引擎都没成**时成立：`unresponsive` 非空 ≠ 全挂
	//   （实测：3 个限流、别的引擎照样应答）。分母取 `/config` 里启用的 general 引擎数。
	if len(resp.Results) == 0 && len(resp.Unresponsive) > 0 {
		names := make([]string, 0, len(resp.Unresponsive))
		for _, u := range resp.Unresponsive {
			names = append(names, u.Engine+"("+u.Reason+")")
		}
		detail := strings.Join(names, "、")
		enabled, cerr := c.EngineCensus(ctx)
		switch {
		case cerr != nil:
			inv.setErr("blocked", "census_failed", "引擎名册读不到 ⇒ 判不了："+cerr.Error())
			fmt.Fprintf(stderr, "%s: **判不了**：无结果且有 %d 个引擎不可用（%s），而引擎名册读不到（%v）⇒ 退码 8\n", progName, len(resp.Unresponsive), detail, cerr)
			return exitBlocked
		case len(resp.Unresponsive) >= enabled && enabled > 0:
			inv.setErr("blocked", "engines_unavailable", "全挂（"+detail+"）")
			fmt.Fprintf(stderr, "%s: **搜不了**：%d/%d 个引擎全不可用（%s）⇒ 不给结论（退码 8 · ✗ 这不是「无结果」）\n", progName, len(resp.Unresponsive), enabled, detail)
			return exitBlocked
		default:
			fmt.Fprintf(stderr, "%s: 无结果（服务可达 · %d/%d 个引擎应答过 · 其中 %d 个不可用：%s）\n", progName, enabled-len(resp.Unresponsive), enabled, len(resp.Unresponsive), detail)
		}
	}

	// 到这里 = 服务可达且至少有一个引擎应答 ⇒ 空就是**真无结果**。
	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		rows := make([]map[string]string, 0, len(resp.Results))
		for _, r := range resp.Results {
			rows = append(rows, map[string]string{
				"url":     r.URL,
				"title":   r.Title,
				"snippet": webSearchClip(r.Content),
			})
		}
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}

	fmt.Fprintf(stderr, "%s: 搜「%s」· 命中 %d 条 · 引擎不可用 %d 个\n", progName, q, len(resp.Results), len(resp.Unresponsive))
	if len(resp.Results) == 0 {
		fmt.Fprintf(stdout, "无结果（服务可达 · 有引擎应答）\n")
		return exitOK
	}
	table := make([][]string, 0, len(resp.Results))
	for i, r := range resp.Results {
		table = append(table, []string{strconv.Itoa(i + 1), r.Title, r.URL})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, []string{"#", "title", "url"}, table)
	if len(resp.Unresponsive) > 0 {
		names := make([]string, 0, len(resp.Unresponsive))
		for _, u := range resp.Unresponsive {
			names = append(names, u.Engine+"("+u.Reason+")")
		}
		fmt.Fprintf(stdout, "部分引擎不可用：%s\n", strings.Join(names, "、"))
	}
	return exitOK
}

// webSearchClip —— 片断截断（折叠空白 + 按**字符**截断，不按字节切坏多字节）。
func webSearchClip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= webSearchSnippetMax {
		return s
	}
	return string(r[:webSearchSnippetMax]) + "…"
}
