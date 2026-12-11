// family_egg_repo.go —— 蛋仓同步面（`egg repo-export` / `egg repo-import`）。
//
// 设计依据：设计稿 §32（蛋仓归虫族）、§31.4（snapshot / history 包 / 仓 三种形态可互转）、
// §38.3（先拉后推 · 冲突拒合）。命令面只做两件事：把仓的元数据导成一个可搬移的包；
// 把包并进本仓（**不覆盖**已有 ref，冲突即拒）。
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/eggrepo"
)

// eggRepoRootFor —— 仓根：`$ZERG_EGG_REPO` > `~/.zerg/egg-repo`。
// （本版不加 `--repo` 旗标：旗标要进登记表并被对拍门检查，等同步面稳定后再开。）
func eggRepoRootFor(_ *invocation) (string, error) {
	if p := strings.TrimSpace(os.Getenv("ZERG_EGG_REPO")); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("算不出蛋仓根（无 HOME）")
	}
	return home + "/.zerg/egg-repo", nil
}

// cmdEggRepoExport —— `zerg egg repo-export <目标包> [--repo <仓>] [--with-blobs] [--ref <名>]…`
func cmdEggRepoExport(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 {
		eggUsageErr(inv, stderr, "要且只要一个目标包路径（例：`zerg egg repo-export /data/sync/eggs.bundle`）")
		return exitUsage
	}
	root, err := eggRepoRootFor(inv)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		return exitFail
	}
	repo, err := eggrepo.Open(root)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 打开蛋仓失败（%s）：%v\n", progName, root, err)
		return exitFail
	}
	// 本版：仅元数据（refs/commits/snapshots），不带 blob —— 90G 权重不走同步包。
	n, err := repo.ExportBundle(inv.args[0], eggrepo.BundleOptions{})
	if err != nil {
		fmt.Fprintf(stderr, "%s: 导出失败：%v\n", progName, err)
		return exitFail
	}
	fmt.Fprintf(stdout, "已导出 %d 条记录 → %s（仓根 %s · 仅元数据）\n", n, inv.args[0], root)
	return exitOK
}

// cmdEggRepoImport —— `zerg egg repo-import <包> [--repo <仓>]`
func cmdEggRepoImport(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 {
		eggUsageErr(inv, stderr, "要且只要一个包路径（例：`zerg egg repo-import /data/sync/eggs.bundle`）")
		return exitUsage
	}
	root, err := eggRepoRootFor(inv)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", progName, err)
		return exitFail
	}
	repo, err := eggrepo.Open(root)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 打开蛋仓失败（%s）：%v\n", progName, root, err)
		return exitFail
	}
	n, err := repo.ImportBundle(inv.args[0])
	if err != nil {
		if err == eggrepo.ErrRefConflict {
			fmt.Fprintf(stderr, "%s: 拒绝合并：包里的 ref 与本仓不一致（先拉后推 · 不覆盖）\n", progName)
			return exitFail
		}
		fmt.Fprintf(stderr, "%s: 导入失败：%v\n", progName, err)
		return exitFail
	}
	fmt.Fprintf(stdout, "已导入 %d 条记录 → 仓根 %s\n", n, root)
	return exitOK
}
