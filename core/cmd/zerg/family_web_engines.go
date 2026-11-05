// family_web_engines.go —— `zerg web engines`（联网正门 W5 · 诊断面）。
//
// 出处：设计稿 **v0.7** §3.3 · 任务单批 W5。
//
// 用途：回答「为什么这个分类搜不出东西」——把**名册**（`/config` 里哪些引擎启用、各属哪些分类）
// 与**当前分类的可用性**摆出来。★ 名册只用来**解释空**，不用来否决有结果（W1 实测教训 · 稿 §2.8 D1）。
package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/agent"
)

func cmdWebEngines(inv *invocation, stdout, stderr io.Writer) int {
	// `--categories` 只列闭集（32 个），不碰网络 ⇒ 纯本地、可当判据用
	if inv.hasFlag("--categories") {
		cats := append([]string{}, agent.SearxCategories...)
		sort.Strings(cats)
		if inv.jsonGiven {
			if rc := requireFields(inv, stderr); rc != exitOK {
				return rc
			}
			rows := make([]map[string]string, 0, len(cats))
			for _, c := range cats {
				rows = append(rows, map[string]string{"name": c})
			}
			return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
		}
		fmt.Fprintf(stderr, "%s: 分类闭集 %d 个（真源 = SearXNG /config · 2026-10-29 现读）\n", progName, len(cats))
		for _, c := range cats {
			fmt.Fprintln(stdout, c)
		}
		return exitOK
	}

	cat := strings.TrimSpace(inv.flagVal("--category"))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	list, err := agent.NewSearxClient().EngineList(ctx)
	if err != nil {
		inv.setErr("blocked", "engines_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: **读不到引擎名册**（%v）⇒ 不给结论（退码 8）\n", progName, err)
		fmt.Fprintf(stderr, "下一步：`curl -sS -m 5 \"$ZERG_SEARXNG_URL/config\" | head -c 200` 看服务原样响应；连不上就 `%s doctor`（网络/主控）\n", progName)
		return exitBlocked
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })

	rows := []map[string]string{}
	on, off := 0, 0
	for _, e := range list {
		if cat != "" {
			hit := false
			for _, c := range e.Categories {
				if c == cat {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		if e.Enabled {
			on++
		} else {
			off++
		}
		rows = append(rows, map[string]string{
			"name":       e.Name,
			"categories": strings.Join(e.Categories, "|"),
			"enabled":    map[bool]string{true: "true", false: "false"}[e.Enabled],
		})
	}

	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, rows)
	}

	label := "全部"
	if cat != "" {
		label = "分类 " + cat
	}
	fmt.Fprintf(stderr, "%s: %s · 引擎 %d 个（启用 %d · 未启用 %d）\n", progName, label, len(rows), on, off)
	if cat != "" && on == 0 {
		fmt.Fprintf(stdout, "⚠ 该分类**没有启用引擎** —— 这类空结果是配置问题，不是「网上没有」\n")
	}
	table := make([][]string, 0, len(rows))
	for _, r := range rows {
		table = append(table, []string{r["name"], r["categories"], r["enabled"]})
	}
	renderRows(stdout, stderr, inv.tty && !inv.plain, []string{"name", "categories", "enabled"}, table)
	return exitOK
}
