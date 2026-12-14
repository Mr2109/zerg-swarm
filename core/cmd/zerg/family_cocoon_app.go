package main

// family_cocoon_app.go — cocoon app ls / cocoon app show 命令实现。
//
// 真源 = <cocoonRoot>/apps/<app_id>/app.json（core/internal/cocoon/app.go）。
// 参数面沿 cocoonTreeArgs 的口径：读 inv.orig 去掉 inv.path 的尾巴（--json <字段…> 支持逗号）。

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

var cocoonAppFields = []string{"app_id", "title", "repo", "branch", "current", "in_use_by", "keep_versions"}

// cocoonAppTail —— 命令名之后的尾巴参数。
func cocoonAppTail(inv *invocation) []string {
	if len(inv.path) < len(inv.orig) {
		return inv.orig[len(inv.path):]
	}
	return inv.orig
}

// cocoonAppParse —— 解析尾巴：返回位置参数、--json 选中的字段集合、rc（非 0 即退）。
func cocoonAppParse(inv *invocation, stderr io.Writer) ([]string, map[string]bool, int) {
	tail := cocoonAppTail(inv)
	var pos []string
	sel := map[string]bool{}
	for i := 0; i < len(tail); i++ {
		a := tail[i]
		if a == "--json" {
			if i+1 >= len(tail) {
				fmt.Fprintf(stderr, "✗ --json 缺字段名（本命令只认：%s）\n", strings.Join(cocoonAppFields, ","))
				return nil, nil, exitUsage
			}
			i++
			for _, f := range strings.Split(tail[i], ",") {
				f = strings.TrimSpace(f)
				ok := false
				for _, w := range cocoonAppFields {
					if w == f {
						ok = true
						break
					}
				}
				if !ok {
					fmt.Fprintf(stderr, "✗ 未知 --json 字段 %q（本命令只认：%s）\n", f, strings.Join(cocoonAppFields, ","))
					return nil, nil, exitUsage
				}
				sel[f] = true
			}
			continue
		}
		if strings.HasPrefix(a, "-") {
			fmt.Fprintf(stderr, "✗ 未知参数: %s\n", a)
			return nil, nil, exitUsage
		}
		pos = append(pos, a)
	}
	return pos, sel, exitOK
}

// cmdCocoonAppLs — 列出所有已登记的应用。
func cmdCocoonAppLs(inv *invocation, stdout, stderr io.Writer) int {
	pos, sel, rc := cocoonAppParse(inv, stderr)
	if rc != exitOK {
		return rc
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "✗ cocoon app ls 不收位置参数（又给了 %q）⇒ 退码 2\n", pos[0])
		return exitUsage
	}
	root := cocoonRoot()
	apps, err := cocoon.ListApps(root)
	if err != nil {
		inv.setErr("failed", "cocoon_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 列应用失败：%v\n", progName, err)
		return exitFail
	}

	if len(sel) > 0 {
		rows := make([]map[string]any, 0, len(apps))
		for _, a := range apps {
			rows = append(rows, cocoonAppRow(a, sel))
		}
		out := map[string]any{"command": "cocoon app ls", "items": rows, "count": len(rows)}
		data, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return exitOK
	}

	if len(apps) == 0 {
		fmt.Fprintln(stdout, "（无已登记应用）")
		return exitOK
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "APP_ID\tTITLE\tREPO\tBRANCH\tCOMMIT\tVERSION\tIN_USE_BY")
	for _, a := range apps {
		var ids []string
		for _, e := range a.InUseBy {
			ids = append(ids, e.CocoonID)
		}
		inUse := "-"
		if len(ids) > 0 {
			inUse = strings.Join(ids, ",")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			a.AppID, a.Title, a.Repo, a.Branch, a.Current.Commit, a.Current.Version, inUse)
	}
	_ = w.Flush()
	return exitOK
}

// cmdCocoonAppShow — 显示一个应用的详细信息。
func cmdCocoonAppShow(inv *invocation, stdout, stderr io.Writer) int {
	pos, sel, rc := cocoonAppParse(inv, stderr)
	if rc != exitOK {
		return rc
	}
	if len(pos) != 1 {
		fmt.Fprintf(stderr, "%s: 用法: zerg cocoon app show <app_id> [--json <字段>]\n", progName)
		return exitUsage
	}
	appID := pos[0]
	if !cocoon.ValidAppID(appID) {
		fmt.Fprintf(stderr, "%s: 应用 id 不合法：%q（只许 [a-z0-9-]）\n", progName, appID)
		return exitUsage
	}
	root := cocoonRoot()
	app, err := cocoon.LoadApp(root, appID)
	if err != nil {
		if err == cocoon.ErrNotFound {
			fmt.Fprintf(stderr, "%s: 应用 %q 未登记\n", progName, appID)
			return exitFail
		}
		fmt.Fprintf(stderr, "%s: 读应用失败：%v\n", progName, err)
		return exitFail
	}

	if len(sel) > 0 {
		data, _ := json.MarshalIndent(cocoonAppRow(app, sel), "", "  ")
		fmt.Fprintln(stdout, string(data))
		return exitOK
	}

	fmt.Fprintf(stdout, "应用: %s\n", app.AppID)
	fmt.Fprintf(stdout, "标题: %s\n", app.Title)
	fmt.Fprintf(stdout, "仓库: %s\n", app.Repo)
	fmt.Fprintf(stdout, "分支: %s\n", app.Branch)
	fmt.Fprintf(stdout, "当前 commit: %s\n", app.Current.Commit)
	fmt.Fprintf(stdout, "当前版本: %s\n", app.Current.Version)
	fmt.Fprintf(stdout, "保留版本数: %d\n", app.KeepVersions)
	if len(app.InUseBy) == 0 {
		fmt.Fprintf(stdout, "使用中: （无）\n")
	} else {
		fmt.Fprintf(stdout, "使用中:\n")
		for _, e := range app.InUseBy {
			fmt.Fprintf(stdout, "  - 茧 %s @ %s (%s)\n", e.CocoonID, e.Commit, e.Version)
		}
	}
	return exitOK
}

// cocoonAppRow — --json 的字段投影（按 sel 取；未选 = 全字段）。
func cocoonAppRow(a *cocoon.App, sel map[string]bool) map[string]any {
	all := map[string]any{
		"app_id":        a.AppID,
		"title":         a.Title,
		"repo":          a.Repo,
		"branch":        a.Branch,
		"current":       map[string]any{"commit": a.Current.Commit, "version": a.Current.Version},
		"in_use_by":     a.InUseBy,
		"keep_versions": a.KeepVersions,
	}
	if len(sel) == 0 {
		return all
	}
	out := map[string]any{}
	for k := range sel {
		if v, ok := all[k]; ok {
			out[k] = v
		}
	}
	return out
}
