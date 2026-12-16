# internal-gapsweep-20261214

## 对账口径

逐条核对 12 条缺口：「状态」列取缺口当前状态（已修 / 无任务在跟），「依据」列取可机检证据（改码行件:行），无证据的标注「无依据」。数据源 = internal-gapsweep-20261214.rows.tsv（12 行，与下表逐行对应，不新增不合并）。

| 缺口 | 状态 | 依据 |
|------|------|------|
| GAP-20261208-02 | 已修 | ui/src/app.rs:4125 |
| GAP-20261210-28 | 无任务在跟 | 无依据 |
| GAP-20261211-07 | 无任务在跟 | 无依据 |
| GAP-20261211-13 | 已修 | core/internal/api/chat_workdir.go:264 |
| GAP-20261211-14 | 已修 | 无依据 |
| GAP-20261211-02 | 已修 | core/cmd/zerg/family_repo_commit.go:524 |
| GAP-20261211-06 | 已修 | 无依据（前提不成立·热缓存不复现） |
| GAP-20261212-01 | 无任务在跟 | 无依据 |
| GAP-20261212-10 | 无任务在跟 | 无依据 |
| GAP-20261212-12 | 已修 | core/internal/gateway/rate_window.go:21 |
| GAP-20261213-01 | 已修 | core/internal/api/step_check.go:121 |

