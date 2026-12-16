# 虫茧升级单测报告（TestRunUpgrade|TestPrecheck）

- 任务：task-1797342971068846000 · 步 1/2
- 日期：2026-12-15
- 判据命令：`cd core && go test ./internal/cocoon -run 'TestRunUpgrade|TestPrecheck' -count=1`
- 实跑命令：`zerg work run --test --pkg ./internal/cocoon --run 'TestRunUpgrade|TestPrecheck'`（固定 core/ 模块根，等价判据）
- 执行凭据：EXEC x-fcfd979e · rc=0

## 结果

**通过 3 个用例 · 失败 0 个用例**（zerg: 通过（跑了 3 个用例 · --run TestRunUpgrade|TestPrecheck））

| 用例 | 位置 | 结果 |
|---|---|---|
| TestRunUpgradeSixSteps | core/internal/cocoon/upgrade_test.go:11 | PASS |
| TestPrecheckDiskInsufficient | core/internal/cocoon/upgrade_test.go:57 | PASS |
| TestPrecheckMigrationsNoSnapshot | core/internal/cocoon/upgrade_test.go:76 | PASS |

## 用例覆盖要点

- TestRunUpgradeSixSteps：RunUpgrade 全链跑通后核对事件链——VerifyEvents 计 6 条，且 kind 顺序逐条等于 DeployRequested→Started→Probed→Swapped→Drained→Stopped。
- TestPrecheckDiskInsufficient：磁盘不足时 Precheck 拒绝。
- TestPrecheckMigrationsNoSnapshot：有 migrations/ 无 snapshot/ 时 Precheck 恰好报 1 条快照错误；补齐 snapshot/ 后 0 错误通过。

## 结论

判据命令全绿，3/3 通过，无失败用例。

