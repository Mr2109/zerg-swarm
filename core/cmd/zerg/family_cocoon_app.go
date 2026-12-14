package main

// family_cocoon_app.go — cocoon app ls / cocoon app show 命令实现。
//
// 真源 = <cocoonRoot>/apps/<app_id>/app.json（core/internal/cocoon/app.go）。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/Mr2109/zerg-swarm/core/internal/cocoon"
)

// cmdCocoonAppLs — 列出所有已登记的应用。
func cmdCocoonAppLs(inv *invocation, stdout, stderr io.Writer) int {
	root := cocoonRoot()
	apps, err := cocoon.ListApps(root)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 列应用失败：%v\n", progName, err)
		return exitFail
	}

	// --json 模式
	if inv.flagJSON {
		data, err := json.MarshalIndent(apps, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "%s: JSON 编码失败：%v\n", progName, err)
			return exitFail
		}
		fmt.Fprintln(stdout, string(data))
		return exitOK
	}

	// 表格模式
	if len(apps) == 0 {
		fmt.Fprintln(stdout, "（无已登记应用）")
		return exitOK
	}

	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "APP_ID\tTITLE\tREPO\tBRANCH\tCOMMIT\tVERSION\tIN_USE_BY")
	for _, a := range apps {
		inUse := ""
		for i, e := range a.InUseBy {
			if i > 0 {
				inUse += ","
			}
			inUse += e.CocoonID
		}
		if inUse == "" {
			inUse = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			a.AppID, a.Title, a.Repo, a.Branch,
			a.Current.Commit, a.Current.Version, inUse)
	}
	w.Flush()
	return exitOK
}

// cmdCocoonAppShow — 显示一个应用的详细信息。
func cmdCocoonAppShow(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 {
		fmt.Fprintf(stderr, "%s: 用法: zerg cocoon app show <app_id>\n", progName)
		return exitUsage
	}
	appID := inv.args[0]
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

	// --json 模式
	if inv.flagJSON {
		data, err := json.MarshalIndent(app, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "%s: JSON 编码失败：%v\n", progName, err)
			return exitFail
		}
		fmt.Fprintln(stdout, string(data))
		return exitOK
	}

	// 人类可读格式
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
