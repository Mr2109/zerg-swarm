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
	webSearchDefaultLimit = 10
	webSearchMaxLimit     = 50
	// webSearchMaxPage —— 页号闭集上限（引擎侧实测 pageno=10 起返 0 ⇒ 收到 9）。
	webSearchMaxPage        = 9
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

	// ── 参数面（W1）：分类闭集 / 引擎 / 时间窗 / 语言 / 安全搜索 / 页号 ────────────────────
	cats, rc := webSearchCategories(inv, stderr)
	if rc != exitOK {
		return rc
	}
	engines := webSearchNonEmpty(inv.flagVals("--engine"))
	timeRange := strings.TrimSpace(inv.flagVal("--time-range"))
	if timeRange != "" {
		switch timeRange {
		case "day", "month", "year":
		case "week":
			inv.setErr("usage", "time_range_unsupported", "SearXNG 不支持 week")
			fmt.Fprintf(stderr, "%s: `--time-range week` **拒收**：SearXNG 只认 day/month/year，给 week 它**不报错也不生效**（静默当没给）⇒ 退码 2\n", progName)
			return exitUsage
		default:
			inv.setErr("usage", "bad_time_range", "只认 day/month/year")
			fmt.Fprintf(stderr, "%s: `--time-range` 只认 day/month/year（收到 %q）⇒ 退码 2\n", progName, timeRange)
			return exitUsage
		}
	}
	safeSearch := 0
	if v := strings.TrimSpace(inv.flagVal("--safesearch")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 2 {
			inv.setErr("usage", "bad_safesearch", "只认 0/1/2")
			fmt.Fprintf(stderr, "%s: `--safesearch` 只认 0/1/2（收到 %q）⇒ 退码 2\n", progName, v)
			return exitUsage
		}
		safeSearch = n
	}
	pageNo := 1
	if v := strings.TrimSpace(inv.flagVal("--page")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > webSearchMaxPage {
			inv.setErr("usage", "bad_page", "只认 1..9")
			fmt.Fprintf(stderr, "%s: `--page` 只认 1..%d（收到 %q · 引擎侧实测 pageno=10 起返 0）⇒ 退码 2\n", progName, webSearchMaxPage, v)
			return exitUsage
		}
		pageNo = n
	}
	faces, rcFaces := webSearchFaces(inv, stderr)
	if rcFaces != exitOK {
		return rcFaces
	}
	lang := strings.TrimSpace(inv.flagVal("--lang"))
	if lang == "" {
		lang = "all"
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := agent.NewSearxClient()
	resp, err := c.SearchDetailed(ctx, agent.SearxQuery{
		Query: q, Limit: limit, Lang: lang, TimeRange: timeRange,
		Categories: cats, Engines: engines, SafeSearch: safeSearch, PageNo: pageNo,
	})
	if err != nil {
		inv.setErr("blocked", "search_unreachable", err.Error())
		fmt.Fprintf(stderr, "%s: **搜不了**（服务不可达 / 响应坏）⇒ 不给结论（退码 8）：%v\n", progName, err)
		fmt.Fprintf(stderr, "下一步：`%s web engines` 探同一个服务（读得到名册 ⇒ 服务在、问题在查询侧）；仍打不到就核端点 `echo $ZERG_SEARXNG_URL` 与本机网络\n", progName)
		return exitBlocked
	}
	// ★ W1：**该分类在本机有没有引擎**——先判这一段（books/apps/shopping/cargo/movies/blogs 实测零引擎），
	//   否则 results 空 + unresponsive 空会被读成「真无结果」，那是把配置问题报成数据问题。
	if nCat, errCat := c.EngineCensus(ctx, cats); errCat == nil && nCat == 0 && len(resp.Results) == 0 {
		label := "general"
		if len(cats) > 0 {
			label = strings.Join(cats, ",")
		}
		inv.setErr("blocked", "category_without_engines", "该分类没有可用引擎："+label)
		fmt.Fprintf(stderr, "%s: **搜不了**：分类 %s 在本机**没有可用引擎**（配置问题，不是\"查不到\"）⇒ 退码 8\n", progName, label)
		fmt.Fprintf(stderr, "下一步：`%s web engines --category %s` 看该分类谁在册；急着搜就先换 `--category general`（`%s web search \"<同一条查询>\" --category general`）\n", progName, label, progName)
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
		enabled, cerr := c.EngineCensus(ctx, cats)
		switch {
		case cerr != nil:
			inv.setErr("blocked", "census_failed", "引擎名册读不到 ⇒ 判不了："+cerr.Error())
			fmt.Fprintf(stderr, "%s: **判不了**：无结果且有 %d 个引擎不可用（%s），而引擎名册读不到（%v）⇒ 退码 8\n", progName, len(resp.Unresponsive), detail, cerr)
			fmt.Fprintf(stderr, "下一步：`%s web engines` 单跑同一条 /config 读路径；仍读不到就 `curl -sS -m 5 \"$ZERG_SEARXNG_URL/config\" | head -c 200` 看服务原样响应\n", progName)
			return exitBlocked
		case len(resp.Unresponsive) >= enabled && enabled > 0:
			inv.setErr("blocked", "engines_unavailable", "全挂（"+detail+"）")
			fmt.Fprintf(stderr, "%s: **搜不了**：%d/%d 个引擎全不可用（%s）⇒ 不给结论（退码 8 · ✗ 这不是「无结果」）\n", progName, len(resp.Unresponsive), enabled, detail)
			fmt.Fprintf(stderr, "下一步：`%s web engines` 列在册引擎，再点名重试 `%s web search \"<同一条查询>\" --engine <名> --timeout 60`（限流多半等一会儿就好）\n", progName, progName)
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
				"snippet": webSearchSnippet(q, r.Content),
				"engine":  r.Engine,
				"sources": webSearchSources(r),
			})
		}
		if len(faces) > 0 {
			for _, f := range faces {
				switch f {
				case "answers":
					for _, v := range resp.Answers {
						rows = append(rows, map[string]string{"answer": v})
					}
				case "infoboxes":
					for _, v := range resp.Infoboxes {
						rows = append(rows, map[string]string{"infobox": v.Infobox + "：" + webSearchClip(v.Content)})
					}
				case "suggestions":
					for _, v := range resp.Suggestions {
						rows = append(rows, map[string]string{"suggestion": v})
					}
				case "corrections":
					for _, v := range resp.Corrections {
						rows = append(rows, map[string]string{"correction": v})
					}
				}
			}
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
	if len(faces) > 0 {
		webSearchPrintFaces(stdout, stderr, faces, resp)
	}
	if len(resp.Unresponsive) > 0 {
		names := make([]string, 0, len(resp.Unresponsive))
		for _, u := range resp.Unresponsive {
			names = append(names, u.Engine+"("+u.Reason+")")
		}
		fmt.Fprintf(stdout, "部分引擎不可用：%s\n", strings.Join(names, "、"))
	}
	return exitOK
}

// webSearchSnippet —— **与查询相关的那一段**（不是无差别截前 300 字）。
//
// 为什么：Exa 2026-10 那份行业综述的判词是「every irrelevant token adds cost」，而无差别截断
// 常常正好截到「欢迎访问本站」这种废话。做法：按句切分 → 逐句算与查询词的重合 → 取最高分句
// ± 前后各一句；**零重叠 ⇒ 回落前 300 字**（此时 stderr 会标 fallback，人面可比对）。
func webSearchSnippet(query, content string) string {
	flat := strings.Join(strings.Fields(content), " ")
	if flat == "" {
		return ""
	}
	terms := webSearchTerms(query)
	if len(terms) == 0 {
		return webSearchClip(flat)
	}
	sents := webSearchSplitSentences(flat)
	best, bestScore, bestIdx := -1, 0.0, -1
	for i, s := range sents {
		if sc := webSearchOverlap(s, terms); sc > bestScore {
			best, bestScore, bestIdx = i, sc, i
		}
	}
	if best < 0 || bestScore == 0 {
		return webSearchClip(flat) // 零重叠 ⇒ 回落
	}
	_ = best
	lo, hi := bestIdx-1, bestIdx+1
	if lo < 0 {
		lo = 0
	}
	if hi >= len(sents) {
		hi = len(sents) - 1
	}
	return webSearchClip(strings.Join(sents[lo:hi+1], " "))
}

// webSearchTerms —— 查询词切分（小写 · 去 <2 字符的碎片）。
func webSearchTerms(q string) []string {
	out := []string{}
	for _, f := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return r == ' ' || r == ',' || r == ';' || r == ':' || r == '\t'
	}) {
		if len([]rune(f)) >= 2 {
			out = append(out, f)
		}
	}
	return out
}

// webSearchSplitSentences —— 粗切句（按中文句号/问号/叹号与英文 .!? 切）。
func webSearchSplitSentences(s string) []string {
	out := []string{}
	cur := strings.Builder{}
	for _, r := range s {
		cur.WriteRune(r)
		switch r {
		case '。', '！', '？', ';', '.':
			if t := strings.TrimSpace(cur.String()); t != "" {
				out = append(out, t)
			}
			cur.Reset()
		}
	}
	if t := strings.TrimSpace(cur.String()); t != "" {
		out = append(out, t)
	}
	if len(out) == 0 {
		out = append(out, s)
	}
	return out
}

// webSearchOverlap —— 该句命中了多少个查询词。
func webSearchOverlap(sentence string, terms []string) float64 {
	low := strings.ToLower(sentence)
	n := 0.0
	for _, t := range terms {
		if strings.Contains(low, t) {
			n++
		}
	}
	return n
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

// webSearchCategories —— 分类闭集校验（多值 · 逗号或重复旗标皆可）。
func webSearchCategories(inv *invocation, stderr io.Writer) ([]string, int) {
	raw := webSearchNonEmpty(inv.flagVals("--category"))
	out := []string{}
	for _, v := range raw {
		for _, one := range strings.Split(v, ",") {
			c := strings.TrimSpace(one)
			if c == "" {
				continue
			}
			ok := false
			for _, known := range agent.SearxCategories {
				if c == known {
					ok = true
					break
				}
			}
			if !ok {
				inv.setErr("usage", "bad_category", "分类不在闭集："+c)
				fmt.Fprintf(stderr, "%s: 分类 %q 不在闭集（%d 个，见 `zerg web engines --categories`）⇒ 退码 2\n", progName, c, len(agent.SearxCategories))
				return nil, exitUsage
			}
			out = append(out, c)
		}
	}
	return out, exitOK
}

// webSearchNonEmpty —— 去掉空白项（保序 · 去重）。
func webSearchNonEmpty(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// webSearchSources —— 这条结果来自哪几家（`engines` 为空时回落 `engine`；都空 ⇒ 空串）。
func webSearchSources(r agent.SearxResult) string {
	if len(r.Engines) > 0 {
		return strings.Join(r.Engines, "|")
	}
	return r.Engine
}

// webSearchFaces —— `--faces` 闭集解析（answers/infoboxes/suggestions/corrections · 或 all）。
func webSearchFaces(inv *invocation, stderr io.Writer) ([]string, int) {
	raw := webSearchNonEmpty(inv.flagVals("--faces"))
	if len(raw) == 0 {
		return nil, exitOK
	}
	allowed := map[string]bool{"answers": true, "infoboxes": true, "suggestions": true, "corrections": true}
	out := []string{}
	for _, v := range raw {
		for _, one := range strings.Split(v, ",") {
			f := strings.TrimSpace(one)
			if f == "" {
				continue
			}
			if f == "all" {
				for _, a := range []string{"answers", "infoboxes", "suggestions", "corrections"} {
					out = append(out, a)
				}
				continue
			}
			if !allowed[f] {
				inv.setErr("usage", "bad_faces", "聚合面不在闭集："+f)
				fmt.Fprintf(stderr, "%s: `--faces` 只认 answers/infoboxes/suggestions/corrections/all（收到 %q）⇒ 退码 2\n", progName, f)
				return nil, exitUsage
			}
			out = append(out, f)
		}
	}
	return webSearchNonEmpty(out), exitOK
}

// webSearchPrintFaces —— 聚合面人面块（**单列**，✗ 不混进结果表）。
func webSearchPrintFaces(stdout, stderr io.Writer, faces []string, resp agent.SearxResponse) {
	for _, f := range faces {
		var items []string
		switch f {
		case "answers":
			items = resp.Answers
		case "suggestions":
			items = resp.Suggestions
		case "corrections":
			items = resp.Corrections
		case "infoboxes":
			for _, v := range resp.Infoboxes {
				items = append(items, v.Infobox+"："+webSearchClip(v.Content))
			}
		}
		if len(items) == 0 {
			fmt.Fprintf(stderr, "%s: 聚合面 %s：无\n", progName, f)
			continue
		}
		fmt.Fprintf(stdout, "\n[%s] %d 条\n", f, len(items))
		for i, v := range items {
			fmt.Fprintf(stdout, "  %d. %s\n", i+1, v)
		}
	}
}
