# 虫茧单测报告 · Approval 批准闸（task-1797342970195043000 · step 1/2）

- 日期：2026-12-15
- 判据命令：`cd core && go test ./internal/cocoon -run 'Approval' -count=1`
- 实际执行：`zerg work run --test --pkg ./internal/cocoon --run Approval`（固定 core/ 模块根，与判据等价；exec x-0951e8c7）
- 结果：**rc=0 · 通过 3 · 失败 0**（跑了 3 个用例）

## 用例清单（core/internal/cocoon/approval_test.go · 65 行）

| 用例 | 覆盖规则 | 结果 |
|---|---|---|
| TestApprovalRequiredRejectsRun（:16） | fail-closed：无 approved 事件 ⇒ RunUpgrade 返 ErrApprovalRequired | PASS |
| TestApprovalCommitChangedRejected（:31） | 批准后 commit 变作废：原 commit 通过、改 head2 ⇒ ErrApprovalMismatch（CheckUpgradeApproval 与 RunUpgrade 双验） | PASS |
| TestApprovalRejectsSelfApproval（:54） | 发起者≠批准者：ApproveUpgrade(appDir, "zerg")（发起人=zerg）⇒ ErrApprovalMismatch | PASS |

三个函数名均含 `Approval`，满足 `-run 'Approval'` 过滤（非 0 用例）。

## 结论

批准闸三条规则（fail-closed / 批准后 commit 作废 / 发起者≠批准者）单测覆盖齐全，3/3 全绿。

