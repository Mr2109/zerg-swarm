// family_egg_gc.go —— `zerg egg repo-gc`：回收蛋仓里**没有任何 ref 引用**的 blob。
//
// 为什么要有：`eggrepo.GC` 早在库层面实现（§38.3），但命令面没开 ⇒ 运维无法回收，
// 缺口 T32 只能记「库级已实现、CLI 未暴露」。本件把这条面补上。
//
// 口径（与全仓一致）：
//   - **缺省干跑**：只列会删的字节数与条数，一字节不删；
//   - `--yes` 才真删；
//   - 任何 ref（含快进链上的父提交）引用的 blob 一律保留。
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mr2109/zerg-swarm/core/internal/eggrepo"
)

// cmdEggRepoGC —— `zerg egg repo-gc [--yes]`
func cmdEggRepoGC(inv *invocation, stdout, stderr io.Writer) int {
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
	// ★ `--yes` 是**全局布尔**：`parseInvocation` 只置 `inv.yes`、不进 kv ⇒ 用 hasFlag 永远判假（实测踩过）。
	dry := !inv.yes

	// 先把「无引用 blob」算出来（干跑与真删共用同一判据）。
	orphans, err := eggrepo.OrphanBlobs(repo)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 统计未引用 blob 失败：%v\n", progName, err)
		return exitFail
	}
	var bytes int64
	for _, p := range orphans {
		if st, serr := os.Stat(p); serr == nil {
			bytes += st.Size()
		}
	}
	if dry {
		fmt.Fprintf(stdout, "干跑：可回收 %d 个未引用 blob（%s）—— 真删请加 `--yes`\n", len(orphans), humanBytes(bytes))
		names := make([]string, 0, len(orphans))
		for _, p := range orphans {
			names = append(names, filepath.Base(p))
		}
		if len(names) > 0 {
			fmt.Fprintf(stdout, "  例：%s\n", strings.Join(names[:min(len(names), 3)], ", "))
		}
		return exitOK
	}
	n, err := repo.GC(nil)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 回收失败：%v\n", progName, err)
		return exitFail
	}
	fmt.Fprintf(stdout, "已回收 %d 个未引用 blob（%s）· 仓根 %s\n", n, humanBytes(bytes), root)
	return exitOK
}
