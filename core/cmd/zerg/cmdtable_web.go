package main

// 命令表 · web 族（联网正门 · 2026-10-29 设计稿 v0.4 / 任务单 W1）
//
// 纪律同 `cmdtable_code.go`：本件**只放命令表条目**，实现逻辑在 `family_web.go`。
// 三态退出码见 `cmdWebSearch` 头注 —— 8 那档（搜不了）**必须**存在，否则空结果会被读成"网上没有"。
func cmdtable_web() []*command {
	return []*command{
		{
			path:    []string{"web", "search"},
			kind:    "WebSearch",
			summary: "搜网（**联网正门**｜复用 SearXNG · 三态：0 有结果 / 0 真无结果 / 8 搜不了 · 默认 10 条上限 50）",
			usage:   "zerg web search <查询> [--category <分类>] [--engine <名>] [--time-range <day|month|year>] [--lang <代号>] [--safesearch <0|1|2>] [--page <N>] [--limit <N>] [--timeout <秒>] [--faces <面>] [--json <字段>]",
			arity:   "any", // ★ 只有 any/none 两档（写 "one" 会被当"不收位置参数"）⇒ 收几个在 cmdWebSearch 里判
			args:    []string{"查询串（含空格的词用引号包住 · 只收一个位置参数）", "筛选面：`--category`（32 个闭集 · 可重复/逗号分隔）· `--engine`（可重复）· `--time-range`（day|month|year · **无 week**）· `--lang` · `--safesearch`（0/1/2）· `--page`（1..9）", "条数与超时：`--limit N`（1..50 · 缺省 10）· `--timeout 秒`（缺省 15）"},
			fields:  []string{"url", "title", "snippet", "engine", "sources", "answer", "infobox", "suggestion", "correction"},
			run:     cmdWebSearch,
		},
		{
			path:    []string{"web", "fetch"},
			kind:    "WebFetch",
			summary: "抓网页正文（**SSRF 防护**：解析后判 IP · 只 http/https · 重定向每跳复判 · 不引依赖 · 正文上限 512KB）",
			usage:   "zerg web fetch <url> [--max-bytes <N>] [--raw] [--timeout <秒>] [--json <字段>]",
			arity:   "any",
			args:    []string{"url（只收 http/https；指向内网/回环/链路本地 ⇒ rc=2 拒执）", "取多少：`--max-bytes`（缺省 512KB）· `--raw` 出原始 HTML（缺省出可读正文）· `--timeout`（缺省 20 秒）"},
			fields:  []string{"url", "title", "text", "bytes"},
			run:     cmdWebFetch,
		},
		{
			path:    []string{"web", "engines"},
			kind:    "WebEngines",
			summary: "看可用的搜索引擎清单与健康状况（以 `/config` 为准 · `--categories` 列出 32 个分类，取值只在这 32 个之内）",
			usage:   "zerg web engines [--category <分类>] [--categories] [--json <字段>]",
			arity:   "none",
			args:    []string{"筛选：`--category C` 只看该分类 · `--categories` 只列 32 个分类闭集（不碰网络）"},
			fields:  []string{"name", "categories", "enabled"},
			run:     cmdWebEngines,
		},
	}
}
