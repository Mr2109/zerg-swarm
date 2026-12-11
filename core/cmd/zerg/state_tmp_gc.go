package main

// state_tmp_gc.go —— 启动面挂载点（缺口 `GAP-20261102-05` · P2）。
//
// 状态目录里超龄 `.tmp-*` 的回收**全部**落在 `internal/stategc`：命名判据（只认 `.tmp-` 前缀）、
// 出根防护（`os.OpenRoot`）、年龄门槛（缺省 24h · `ZERG_STATE_TMP_MAX_AGE` 可改）、
// 节流（`ZERG_STATE_TMP_GC_INTERVAL`）、逐件日志与计数（`tmp-gc.log` / `tmp-gc.json`）都在包里。
//
// 这里只留挂载：`main.go` 的 `run()` 首行一行调用 —— 命令面一起手就扫一次；扫不动 / 删不掉
// 一律只记不报（卫生不是命令的前置条件）。

import "github.com/Mr2109/zerg-swarm/core/internal/stategc"

// sweepStateTmpOnStartup —— `run()` 首行调用（一行挂载 · 口径全在 stategc）。
func sweepStateTmpOnStartup() { stategc.SweepOnStartup() }
