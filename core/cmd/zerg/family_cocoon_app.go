// family_cocoon_app.go — 虫茧应用（App）的命令面：ls / show。
//
//	zerg cocoon app ls    [--json <字段>]
//	zerg cocoon app show  <app_id> [--json <字段>]
//
// 真源 = cocoons/apps/<id>/events.jsonl（见 cocoon/events.go）。
// App 是事件流的内存视图：加载后 Events 是完整事件列表，Cache 是聚合统计（从事件流重建）。
//
// 退码闭集 0/1/2（与 family_cocoon_broker.go 同一口径）。

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Mr2109/zerg-core/internal/cocoon"
)

// cocoonAppRoot — 应用根目录：<ZERG_COCOON_ROOT|cocoons>/apps/。
func cocoonAppRoot() string {
	root := os.Getenv("ZERG_COCOON_ROOT")
	if root == "" {
		root = "cocoons"
	}
	return filepath.Join(root, "apps")
}

// cmdCocoonAppLs — 列所有应用（读 apps/ 下各子目录，逐个 LoadApp 取 cache 摘要）。
func cmdCocoonAppLs(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 0 {
		inv.setErr("usage", "app_ls_needs_no_args", "`cocoon app ls` 不带参数")
		fmt.Fprintf(stderr, "%s: `cocoon app ls` 不带参数（只读：列出所有应用）\n", progName)
		return exitUsage
	}

	root := cocoonAppRoot()
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stdout, "(no apps — %s does not exist)\n", root)
			return 0
		}
		inv.setErr("read", "app_ls_read_failed", err.Error())
		return 1
	}

	type appRow struct {
		ID    string         `json:"id"`
		Name  string         `json:"name"`
		Total int            `json:"total"`
		Kinds map[string]int `json:"kinds"`
	}

	rows := []appRow{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		app, err := cocoon.LoadApp(e.Name(), e.Name(), dir)
		if err != nil {
			// 跳过无法加载的目录（可能是残留）。
			continue
		}
		kinds := make(map[string]int)
		for k, v := range app.Cache.Kinds {
			kinds[string(k)] = v
		}
		rows = append(rows, appRow{
			ID:    app.ID,
			Name:  app.Name,
			Total: app.Cache.Total,
			Kinds: kinds,
		})
	}

	if inv.jsonField != "" && inv.jsonField != "*" {
		// 单字段输出（如 --json id）。
		for _, r := range rows {
			fmt.Fprintf(stdout, "%s\n", lookupJSONField(r, inv.jsonField))
		}
		return 0
	}

	if len(rows) == 0 {
		fmt.Fprintf(stdout, "(no apps — %s is empty)\n", root)
		return 0
	}

	fmt.Fprintf(stdout, "id\tname\ttotal\tkinds\n")
	for _, r := range rows {
		fmt.Fprintf(stdout, "%s\t%s\t%d\t%v\n", r.ID, r.Name, r.Total, r.Kinds)
	}
	return 0
}

// cmdCocoonAppShow — 显示单个应用（事件流 + cache 摘要）。
func cmdCocoonAppShow(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 {
		inv.setErr("usage", "app_show_needs_app_id", "`cocoon app show` 要且只要一个 app_id")
		fmt.Fprintf(stderr, "%s: `cocoon app show <app_id>` — 要一个应用 id（照 `cocoon app ls` 的 id 那一格）\n", progName)
		return exitUsage
	}

	appID := inv.args[0]
	dir := filepath.Join(cocoonAppRoot(), appID)

	if _, err := os.Stat(dir); err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stderr, "%s: app %q not found under %s\n", progName, appID, cocoonAppRoot())
			return 1
		}
		inv.setErr("read", "app_show_stat_failed", err.Error())
		return 1
	}

	app, err := cocoon.LoadApp(appID, appID, dir)
	if err != nil {
		inv.setErr("read", "app_show_load_failed", err.Error())
		return 1
	}

	// JSON 输出（整件）。
	if inv.jsonField == "*" {
		b, _ := json.MarshalIndent(app, "", "\t")
		fmt.Fprintf(stdout, "%s\n", string(b))
		return 0
	}

	// TSV：缓存摘要 + 逐条事件。
	fmt.Fprintf(stdout, "app_id\tname\ttotal\n")
	fmt.Fprintf(stdout, "%s\t%s\t%d\n", app.ID, app.Name, app.Cache.Total)
	fmt.Fprintf(stdout, "\n")

	for _, ev := range app.Events {
		fmt.Fprintf(stdout, "seq=%d kind=%s at=%s deployment=%s\n",
			ev.Seq, string(ev.Kind), ev.At, ev.DeploymentID)
	}

	return 0
}

