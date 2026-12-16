# Cocoon Rollback 单测报告

**时间**: 2026-12-15
**判据**: `go test ./internal/cocoon -run 'Rollback' -count=1`
**实际执行**: `zerg work run --pkg ./internal/cocoon --run Rollback`

## 结果

| 项目 | 数值 |
|------|------|
| 通过用例 | 2 |
| 失败用例 | 0 |
| 总用例 | 2 |

## 通过用例清单

1. `TestProbeFailAutoRollback` — probe 失败 ⇒ 自动回滚成功（rolled_back + pre_state）
2. `TestRollbackIncompleteUnrecovered` — 恢复不全 ⇒ rollback_incomplete + 列出未恢复项

## 判定

rc=0（通过）—— 2 个用例全绿。

